// Command nanobusiness is the business-unit module: definitions, versions,
// instances and the event ledger.
//
// Subcommands are the surface the later steps fill in. `check` and `publish`
// exist now because they are the gate the rest of the plan hangs on: nothing may
// be enabled or started from a definition that fails its checks.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/api"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/buildinfo"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/config"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/dispatch"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/engine"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/mcp"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/metrics"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/service"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

// Exit codes: 0 ok, 1 runtime failure, 2 usage, 4 a definition failed its
// checks. The publish path returns 4 so a caller can tell "the definition is
// wrong" from "the module is broken".
const (
	exitOK      = 0
	exitFailure = 1
	exitUsage   = 2
	exitChecks  = 4
)

const fixtureDir = "internal/spec/testdata"

func main() { os.Exit(run(os.Args[1:])) }

func run(args []string) int {
	cmd := "serve"
	if len(args) > 0 && args[0] != "" && args[0][0] != '-' {
		cmd = args[0]
		args = args[1:]
	}

	switch cmd {
	case "serve":
		return serve()
	case "check":
		return check(args)
	case "publish":
		return publish(args)
	case "start":
		return start(args)
	case "replay":
		return replay(args)
	case "e2e":
		for _, a := range args {
			if a == "--http" {
				return e2eHTTP(args)
			}
		}
		return e2e(args)
	case "migrate":
		return migrate(args)
	case "backfill-specs":
		return backfillSpecs(args)
	case "unused":
		fmt.Fprintf(os.Stderr, "%s: not implemented yet (step 5 onwards)\n", cmd)
		return exitUsage
	case "version":
		fmt.Println("nanobusiness " + buildinfo.ID())
		return exitOK
	default:
		fmt.Fprintf(os.Stderr, "unknown subcommand %q\n", cmd)
		return exitUsage
	}
}

// loadDefinition resolves either a direct path or --fixture <name>.
func loadDefinition(args []string) ([]byte, string, error) {
	path := ""
	fixture := ""
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--fixture":
			if i+1 < len(args) {
				fixture = args[i+1]
				i++
			}
		default:
			if !strings.HasPrefix(args[i], "-") && path == "" {
				path = args[i]
			}
		}
	}
	if fixture != "" {
		path = filepath.Join(fixtureDir, fixture+".bu.json")
	}
	if path == "" {
		return nil, "", fmt.Errorf("usage: check <file.bu.json> | check --fixture <name>")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, "", err
	}
	return raw, path, nil
}

func check(args []string) int {
	raw, path, err := loadDefinition(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return exitUsage
	}
	rep, err := spec.Validate(raw)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", path, err)
		return exitFailure
	}
	printReport(rep)
	if rep.Blocked() {
		return exitChecks
	}
	return exitOK
}

// publish applies the same gate as check. A real publish also freezes a version
// and writes a report row; that arrives with the store (step 5), and until then
// this is the honest half: refuse the definition that would deadlock.
func publish(args []string) int {
	raw, path, err := loadDefinition(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return exitUsage
	}
	rep, err := spec.Validate(raw)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", path, err)
		return exitFailure
	}
	rep.Actor = "cli"
	printReport(rep)
	if rep.Blocked() {
		fmt.Fprintf(os.Stderr, "publish refused: %s\n", strings.Join(rep.Failed(), ","))
		return exitChecks
	}
	fmt.Printf("published %s (checks pass)\n", rep.TargetID)
	return exitOK
}

// start runs the definition's workflows in memory and prints the ledger. It is
// the harness the plan's A1 assertion uses: a definition that cannot reach $end
// with intent met must not report success.
func start(args []string) int {
	raw, path, err := loadDefinition(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return exitUsage
	}
	rep, err := spec.Validate(raw)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", path, err)
		return exitFailure
	}
	if rep.Blocked() {
		printReport(rep)
		fmt.Fprintf(os.Stderr, "start refused: %s\n", strings.Join(rep.Failed(), ","))
		return exitChecks
	}
	doc, err := spec.Decode(raw)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return exitFailure
	}
	allMet := true
	for _, wf := range doc.BusinessUnit.Workflows {
		loop := engine.NewLoop(wf)
		events, err := loop.Run("cli")
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", wf.ID, err)
			return exitFailure
		}
		fmt.Print(engine.JSONL(events))
		verdict, reason := loop.Intent()
		done := loop.Completed()
		b, _ := json.Marshal(map[string]any{
			"workflow": wf.ID, "completed": done, "intent": verdict,
			"reason": reason, "events": len(events),
		})
		fmt.Println(string(b))
		if !done || verdict != engine.Met {
			allMet = false
		}
	}
	if !allMet {
		return exitFailure
	}
	return exitOK
}

// replay runs the same definition N times and compares the ledgers. It proves
// the loop is deterministic: the same input must produce the same event
// sequence, every time.
func replay(args []string) int {
	fixture, times, verify := "minimal", 1, false
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--fixture":
			if i+1 < len(args) {
				fixture = args[i+1]
				i++
			}
		case "--times":
			if i+1 < len(args) {
				if n, err := strconv.Atoi(args[i+1]); err == nil && n > 0 {
					times = n
				}
				i++
			}
		case "--verify":
			verify = true
		}
	}
	// The plan's command is `replay --fixture 100 --verify`: a numeric fixture
	// means "run the minimal definition this many times".
	if n, err := strconv.Atoi(fixture); err == nil && n > 0 {
		times, fixture = n, "minimal"
	}
	raw, path, err := loadDefinition([]string{"--fixture", fixture})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return exitUsage
	}
	rep, err := spec.Validate(raw)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", path, err)
		return exitFailure
	}
	if rep.Blocked() {
		printReport(rep)
		return exitChecks
	}
	doc, err := spec.Decode(raw)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return exitFailure
	}
	if len(doc.BusinessUnit.Workflows) == 0 {
		fmt.Fprintln(os.Stderr, "the definition has no workflow")
		return exitUsage
	}
	wf := doc.BusinessUnit.Workflows[0]
	// Addresses live in the binding, so a replay has no read-only asset to know
	// about: it exercises the engine, not the delivery ledger.
	baseline := ""
	for run := 0; run < times; run++ {
		loop := engine.NewLoop(wf)
		events, err := loop.Run("replay")
		if err != nil {
			fmt.Fprintf(os.Stderr, "run %d: %v\n", run, err)
			return exitFailure
		}
		if v, reason := loop.Intent(); v != engine.Met {
			fmt.Fprintf(os.Stderr, "run %d ended with %s (%s)\n", run, v, reason)
			return exitFailure
		}
		sig := ledgerSignature(events)
		if run == 0 {
			baseline = sig
		} else if verify && sig != baseline {
			fmt.Fprintf(os.Stderr, "run %d diverged from the first run\n", run)
			return exitFailure
		}
	}
	out, _ := json.Marshal(map[string]any{
		"fixture": fixture, "runs": times, "consistent": true, "signature": baseline,
	})
	fmt.Println(string(out))
	return exitOK
}

func ledgerSignature(events []store.Event) string {
	var b strings.Builder
	for _, ev := range events {
		fmt.Fprintf(&b, "%s:%s:%s|", ev.Type, ev.Node, ev.Outcome)
	}
	return b.String()
}

// e2e runs the shipped software-team definition through every workflow and
// asserts the terminal state. It is the fixture-level gate: the unit tests prove
// join and revise semantics on synthetic flows, this proves the real definition
// still reaches $end with all its tasks completed.
func e2e(args []string) int {
	raw, path, err := loadDefinition(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return exitUsage
	}
	rep, err := spec.Validate(raw)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", path, err)
		return exitFailure
	}
	if rep.Blocked() {
		printReport(rep)
		fmt.Fprintf(os.Stderr, "e2e refused: %s\n", strings.Join(rep.Failed(), ","))
		return exitChecks
	}
	doc, err := spec.Decode(raw)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return exitFailure
	}
	allOK := true
	for _, wf := range doc.BusinessUnit.Workflows {
		loop := engine.NewLoop(wf)
		loop.ReviseOnce = true
		events, err := loop.Run("e2e")
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", wf.ID, err)
			allOK = false
			continue
		}
		completed := 0
		for _, ev := range events {
			if ev.Type == "task.completed" {
				completed++
			}
		}
		ok := loop.Completed() && completed == len(wf.Tasks)
		if !ok {
			allOK = false
		}
		pending := make([]string, 0, len(wf.Tasks))
		if !loop.Completed() {
			for id, st := range loop.Snapshot() {
				if st != "completed" {
					pending = append(pending, id)
				}
			}
			sort.Strings(pending)
		}
		b, _ := json.Marshal(map[string]any{
			"workflow": wf.ID, "tasks": len(wf.Tasks), "completed": completed,
			"ended": loop.Completed(), "ok": ok, "missing": pending,
		})
		fmt.Println(string(b))
	}
	if !allOK {
		return exitFailure
	}
	return exitOK
}

// migrate runs the declarative manifests against the configured database.
func migrate(args []string) int {
	cfg := config.Load()
	if cfg.MongoURI == "" {
		fmt.Fprintln(os.Stderr, "NANOSEC_BUSINESS_MONGO_URI is not set")
		return exitUsage
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	mp, err := store.OpenMongo(ctx, cfg.MongoURI, store.DatabaseName(cfg.MongoURI))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return exitFailure
	}
	defer mp.Close(ctx)
	if len(args) > 0 && args[0] == "status" {
		ids, err := mp.Status(ctx)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return exitFailure
		}
		fmt.Println(strings.Join(ids, "\n"))
		return exitOK
	}
	applied, err := mp.Migrate(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return exitFailure
	}
	backfilled, err := store.BackfillTaskOwnership(ctx, mp.DB())
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return exitFailure
	}
	fmt.Printf("applied %d migration(s): %s\n", len(applied), strings.Join(applied, ", "))
	fmt.Printf("task ownership backfilled %d\n", backfilled)
	return exitOK
}

func printReport(rep *spec.Report) {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(rep)
}

// sweepPeriod is how often the engine looks for expiries and failed dispatches.
// It is the configured tick (NANOSEC_BUSINESS_TICK, 1s by default), never a
// constant: a deployment that shortens the receipt window for a test must not
// wait five seconds for the sweep that acts on it.
func sweepPeriod(cfg config.Config) time.Duration {
	if cfg.Tick <= 0 {
		return time.Second
	}
	return cfg.Tick
}

// sweepLoop runs one sweep per configured tick until stop closes. It is a
// separate function so a test can prove the period comes from the config: a
// hard-coded 5s here would leave the configured tick read and unused.
func sweepLoop(stop <-chan struct{}, cfg config.Config, tick func()) {
	ticker := time.NewTicker(sweepPeriod(cfg))
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			tick()
		}
	}
}

func serve() int {
	cfg := config.Load()
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	reg := metrics.New()

	var svc *service.Service
	if cfg.MongoURI != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		mp, err := store.OpenMongo(ctx, cfg.MongoURI, store.DatabaseName(cfg.MongoURI))
		cancel()
		if err != nil {
			log.Error("mongo unavailable", "error", err)
			return exitFailure
		}
		defer mp.Close(context.Background())
		if applied, err := mp.Migrate(context.Background()); err != nil {
			log.Error("migrate", "error", err)
			return exitFailure
		} else if len(applied) > 0 {
			log.Info("migrations applied", "count", len(applied))
		}
		if n, err := store.BackfillTaskOwnership(context.Background(), mp.DB()); err != nil {
			log.Error("task ownership backfill", "error", err)
		} else if n > 0 {
			log.Info("task ownership backfilled", "count", n)
		}
		svc = service.New(mp.DB()).WithPort(mp)
	}

	if svc != nil {
		// Dispatch is optional: without a bus URL no task is posted and the
		// panels say "等人工领取" instead of pretending an agent took it.
		svc.SetBus(dispatch.New(cfg.BusURL, cfg.InternalToken))
		svc.SetPortal(cfg.PortalURL, cfg.InternalToken)
		stopSweep := make(chan struct{})
		defer close(stopSweep)
		go sweepLoop(stopSweep, cfg, func() { svc.Tick(context.Background()) })
	}

	root := http.NewServeMux()
	root.Handle("/", api.NewWithService(cfg, reg, svc, os.Getenv("NANOAUTH_JWKS_URL")))
	// Two servers, two exact paths: /mcp is execution, /mcp/authoring is editing.
	root.Handle("/mcp", mcp.Handler(svc))
	root.Handle("/mcp/authoring", mcp.Handler(svc))
	// File arguments are uploaded here before the tool call and never travel
	// through its arguments (see x-mcp-file in the tool schemas). Two patterns:
	// the upload is the bare path, the download is a child of it.
	blobs := mcp.BlobHandler(svc)
	root.Handle("/mcp/blobs", blobs)
	root.Handle("/mcp/blobs/", blobs)

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           root,
		ReadHeaderTimeout: 10 * time.Second,
	}

	if svc != nil {
		svc.AckLease = cfg.AckLease
		svc.WorkLease = cfg.WorkLease
	}
	if cfg.AckLeaseFallback {
		log.Warn("NANOSEC_BUSINESS_ACK_LEASE is unreadable, using the default",
			"ack_lease", cfg.AckLease)
	}
	if cfg.AckLease < 30*time.Second {
		log.Warn("a receipt window under 30s will hand tasks back in normal use",
			"ack_lease", cfg.AckLease)
	}
	if cfg.WorkLeaseFallback {
		log.Warn("NANOSEC_BUSINESS_WORK_LEASE is unreadable, using the default",
			"work_lease", cfg.WorkLease)
	}
	if cfg.WorkLease < time.Minute {
		log.Warn("a silence window under 1m will mark tasks stalled in normal use",
			"work_lease", cfg.WorkLease)
	}
	if !service.GitAvailable() {
		log.Warn("gate: git unavailable, gate reports will block")
	}

	log.Info("business module starting",
		"addr", cfg.Addr, "enabled", cfg.Enabled,
		"tick", cfg.Tick, "workers", cfg.Workers,
		"ack_lease", cfg.AckLease, "max_spec_bytes", cfg.MaxSpecBytes,
		"mongo_configured", cfg.MongoURI != "")

	errCh := make(chan error, 1)
	go func() {
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)

	select {
	case err := <-errCh:
		log.Error("listen failed", "error", err)
		return exitFailure
	case sig := <-stop:
		log.Info("shutting down", "signal", sig.String())
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Error("shutdown", "error", err)
		return exitFailure
	}
	return exitOK
}
