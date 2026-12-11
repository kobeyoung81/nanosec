package main

import (
	"testing"
	"time"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/config"
)

// The sweep used to be a five-second constant while NANOSEC_BUSINESS_TICK was
// read and only logged: a deployment that set the receipt window to five
// seconds still waited on a sweep that could be a full tick late, and the
// configured value did nothing. The period comes from the config.
func TestSweepPeriodFollowsTheConfiguredTick(t *testing.T) {
	cfg := config.Defaults()
	if got := sweepPeriod(cfg); got != time.Second {
		t.Fatalf("default sweep = %v, want 1s", got)
	}
	cfg.Tick = 3 * time.Second
	if got := sweepPeriod(cfg); got != 3*time.Second {
		t.Fatalf("sweep = %v, want the configured 3s", got)
	}
	// Zero (a config file that failed to parse a duration) keeps the engine
	// running instead of spinning.
	cfg.Tick = 0
	if got := sweepPeriod(cfg); got != time.Second {
		t.Fatalf("zero tick became %v, want 1s", got)
	}
}

// TestSweepLoopUsesTheConfiguredTick is the wiring half: with a 20ms tick a
// sweep must arrive quickly, which a hard-coded 5s period cannot do.
func TestSweepLoopUsesTheConfiguredTick(t *testing.T) {
	cfg := config.Defaults()
	cfg.Tick = 20 * time.Millisecond
	stop := make(chan struct{})
	ticks := make(chan struct{}, 8)
	go sweepLoop(stop, cfg, func() {
		select {
		case ticks <- struct{}{}:
		default:
		}
	})
	defer close(stop)

	select {
	case <-ticks:
	case <-time.After(time.Second):
		t.Fatal("no sweep within 1s with a 20ms tick")
	}
}
