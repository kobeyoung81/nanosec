// Command nanoworkspace serves the agent workspace surface: the file browser,
// previews, the git panel, the conversation ledger and the scheduled tasks.
//
// The bytes live in the agent container's volume, the agent rows belong to the
// portal, and the conversation socket to that container is terminated by the
// provisioner; this service verifies the caller, asks who owns the agent, and
// puts the request on the tunnel. The data it owns itself is workspace_conv_*
// and workspace_cron_tasks: both must survive a restart of this service and of
// the agent container.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/kobeyoung81/nanosec/nanoworkspace/internal/admincfg"
	"github.com/kobeyoung81/nanosec/nanoworkspace/internal/agents"
	"github.com/kobeyoung81/nanosec/nanoworkspace/internal/auth"
	"github.com/kobeyoung81/nanosec/nanoworkspace/internal/bus"
	"github.com/kobeyoung81/nanosec/nanoworkspace/internal/config"
	"github.com/kobeyoung81/nanosec/nanoworkspace/internal/cron"
	"github.com/kobeyoung81/nanosec/nanoworkspace/internal/server"
	"github.com/kobeyoung81/nanosec/nanoworkspace/internal/store"
	"github.com/kobeyoung81/nanosec/nanoworkspace/internal/tunnel"
	"github.com/kobeyoung81/nanosec/nanoworkspace/migrations"
)

// version is stamped at build time (see Dockerfile).
var version = "dev"

func main() {
	server.Version = version
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "version":
			fmt.Println(version)
			return
		case "migrate":
			if len(os.Args) < 3 || os.Args[2] != "up" {
				usage()
			}
			if err := migrate(); err != nil {
				slog.Error("migrate failed", "error", err)
				os.Exit(1)
			}
			return
		case "conv":
			if len(os.Args) < 3 {
				usage()
			}
			if os.Args[2] != "sweep" {
				usage()
			}
			if err := convSweep(os.Args[3:]); err != nil {
				slog.Error("conv sweep failed", "error", err)
				os.Exit(1)
			}
			return
		case "goals":
			if len(os.Args) < 3 || os.Args[2] != "purge" {
				usage()
			}
			if err := goalsPurge(os.Args[3:]); err != nil {
				slog.Error("goals purge failed", "error", err)
				os.Exit(1)
			}
			return
		case "cron":
			if len(os.Args) < 3 || os.Args[2] != "import" {
				usage()
			}
			if err := cronImport(os.Args[3:]); err != nil {
				slog.Error("cron import failed", "error", err)
				os.Exit(1)
			}
			return
		case "serve":
		default:
			usage()
		}
	}

	if err := serve(); err != nil {
		slog.Error("nanoworkspace stopped", "error", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintf(os.Stderr, "usage: nanoworkspace [serve|migrate up|conv sweep|goals purge|cron import|version]\n")
	os.Exit(2)
}

// openStore connects and applies pending manifests. Both entry points call it:
// there is no init container for this database, and a missing index must not be
// a runtime surprise on the first scheduler tick.
func openStore(ctx context.Context, cfg config.Config) (*store.Store, error) {
	if cfg.MongoURI == "" {
		return nil, fmt.Errorf("NANOSEC_WORKSPACE_MONGO_URI is required")
	}
	st, err := store.Open(ctx, cfg.MongoURI)
	if err != nil {
		return nil, err
	}
	manifests, err := migrations.Manifests()
	if err != nil {
		_ = st.Close(context.Background())
		return nil, fmt.Errorf("read manifests: %w", err)
	}
	ran, err := st.Migrate(manifests)
	if err != nil {
		_ = st.Close(context.Background())
		return nil, fmt.Errorf("migrate: %w", err)
	}
	if len(ran) > 0 {
		slog.Info("migrations applied", "count", len(ran), "names", ran)
	}
	return st, nil
}

func migrate() error {
	cfg := config.Load()
	ctx := context.Background()
	st, err := openStore(ctx, cfg)
	if err != nil {
		return err
	}
	return st.Close(ctx)
}

func serve() error {
	cfg := config.Load()
	ctx := context.Background()

	st, err := openStore(ctx, cfg)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close(context.Background()) }()

	slog.Info("starting nanoworkspace", "addr", cfg.Addr, "portal", cfg.PortalURL, "provisioner", cfg.ProvisionerURL)

	tunnels := tunnel.New(cfg.ProvisionerURL, cfg.BusURL, cfg.InternalToken)
	agentsClient := agents.New(cfg.PortalURL, cfg.InternalToken)
	srv := server.New(
		cfg.Addr,
		auth.NewValidator(cfg.JWKSURL),
		agentsClient,
		tunnels,
		cfg.UIDir,
	)
	// The same bus client serves the conversation delivery and the scheduled
	// task dispatcher.
	busClient := bus.New(cfg.BusURL, cfg.InternalToken)
	// The conversation domain: this module owns the ledger, the bus is the pipe
	// it delivers through (POST /api/v1/inbound).
	srv.SetConv(st, busClient, cfg.InternalToken)

	// Scheduled tasks: the rows live in workspace_cron_tasks and the dispatcher
	// is the only writer of a trigger point. Every replica runs the loop; the
	// conditional advance keeps a trigger point to one delivery.
	cronRepo := cron.NewMongoRepo(st.DB())
	srv.SetCron(cronRepo, cfg.InternalToken, agentsClient, busClient)
	sched := cron.NewScheduler(cronRepo, busClient, agentsClient)
	runCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go sched.Run(runCtx)
	// The conversation sweeper: a turn whose container died never sends its
	// completion, and without this the "replying" marker would stay on the row
	// forever. Its windows come from admin_config (workspace component), read
	// afresh every pass.
	sweepSource := admincfg.New(cfg.AdminURL, cfg.InternalToken)
	srv.SetConvSweep(sweepSource)
	go store.RunConvSweeper(runCtx, st, sweepSource)

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		sig := <-sigCh
		slog.Info("shutting down", "signal", sig)
		cancel()
		_ = srv.Shutdown()
	}()

	slog.Info("nanoworkspace listening", "addr", cfg.Addr, "version", version)
	return srv.ListenAndServe()
}
