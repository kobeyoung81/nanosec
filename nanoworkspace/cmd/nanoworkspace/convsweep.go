package main

import (
	"context"
	"flag"
	"fmt"
	"time"

	"github.com/kobeyoung81/nanosec/nanoworkspace/internal/admincfg"
	"github.com/kobeyoung81/nanosec/nanoworkspace/internal/config"
	"github.com/kobeyoung81/nanosec/nanoworkspace/internal/store"
)

// convSweep is the one-shot form of the background sweeper: give up on turns
// that stopped making progress. --dry-run is the operator's look before writing.
func convSweep(args []string) error {
	fs := flag.NewFlagSet("conv sweep", flag.ContinueOnError)
	older := fs.Duration("older-than", 0, "override the configured pending window (e.g. 15m); 0 = use admin_config")
	dry := fs.Bool("dry-run", false, "report what would change without writing")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg := config.Load()
	ctx := context.Background()
	st, err := openStore(ctx, cfg)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close(context.Background()) }()

	conf := admincfg.New(cfg.AdminURL, cfg.InternalToken).ConvSweep(ctx)
	if *older > 0 {
		conf.PendingTTL = *older
	}
	now := time.Now().UTC()
	var rep store.SweepReport
	if *dry {
		rep, err = st.CountAll(ctx, now, conf)
	} else {
		rep, err = st.SweepAll(ctx, now, conf)
	}
	if err != nil {
		return err
	}
	fmt.Printf("conv sweep: stale_pending=%d closed_threads=%d system_rows=%d tool_results=%d private_threads=%d trimmed_rows=%d dry_run=%v pending=%s tool_result=%s private_thread=%s interval=%s\n",
		rep.StalePending, rep.ClosedThreads, rep.SystemRows, rep.ToolResults, rep.Threads, rep.TrimmedRows, *dry,
		conf.PendingTTL, conf.ToolResultTTL, conf.PrivateThreadTTL, conf.Interval)
	return nil
}
