package agent

// The tool refresh exists because a deployment can add an MCP tool without
// changing any binding: nothing emits a config change, so the capability reload
// never fires. These tests pin the three properties that keep it safe — it waits
// for an idle agent, it runs on the configured cadence, and zero means off.

import (
	"context"
	"errors"
	"testing"
	"time"
)

func countingRefresher(calls *int, err error) func(context.Context) error {
	return func(context.Context) error {
		*calls++
		return err
	}
}

// TestToolRefreshDeferredWhileBusy: a pass never runs mid-turn; the tick leaves
// a pending mark and the turn end consumes it.
func TestToolRefreshDeferredWhileBusy(t *testing.T) {
	calls := 0
	a := &Agent{}
	a.SetToolRefresher(countingRefresher(&calls, nil))
	a.inFlight.Store(1)

	if err := a.RefreshMcpTools(context.Background()); err != nil {
		t.Fatalf("refresh while busy returned %v", err)
	}
	if calls != 0 {
		t.Fatalf("refresher ran %d times while a turn was in flight", calls)
	}
	if !a.pendingTools.Load() {
		t.Fatal("a deferred tick did not leave a pending mark")
	}

	a.inFlight.Store(0)
	a.tryApplyToolRefresh(context.Background())
	if calls != 1 {
		t.Fatalf("turn end ran the refresher %d times, want 1", calls)
	}
	if a.pendingTools.Load() {
		t.Fatal("the pending mark survived the pass that consumed it")
	}
}

// TestToolRefreshDueAtTurnEnd: the interval is measured from the last pass, and
// an interval that has not elapsed does nothing.
func TestToolRefreshDueAtTurnEnd(t *testing.T) {
	calls := 0
	now := time.Unix(1700000000, 0)
	a := &Agent{}
	a.nowFn = func() time.Time { return now }
	a.SetToolRefresher(countingRefresher(&calls, nil))
	a.SetMcpRefreshInterval(60 * time.Second)
	a.lastRefresh.Store(now.UnixNano())

	now = now.Add(30 * time.Second)
	a.tryApplyToolRefresh(context.Background())
	if calls != 0 {
		t.Fatalf("refresh ran %d times before the interval elapsed", calls)
	}

	now = now.Add(31 * time.Second)
	a.tryApplyToolRefresh(context.Background())
	if calls != 1 {
		t.Fatalf("refresh ran %d times after the interval, want 1", calls)
	}
}

// TestToolRefreshIntervalZeroDisables: zero keeps the ticker away but leaves the
// explicit call usable.
func TestToolRefreshIntervalZeroDisables(t *testing.T) {
	calls := 0
	a := &Agent{}
	a.SetToolRefresher(countingRefresher(&calls, nil))
	a.SetMcpRefreshInterval(0)
	if got := a.refreshInterval(); got != 0 {
		t.Fatalf("refreshInterval() = %v, want 0", got)
	}
	a.tryApplyToolRefresh(context.Background())
	if calls != 0 {
		t.Fatalf("a zero interval still ran the refresher %d times", calls)
	}
	if err := a.RefreshMcpTools(context.Background()); err != nil || calls != 1 {
		t.Fatalf("explicit refresh: err=%v calls=%d", err, calls)
	}

	a.SetMcpRefreshInterval(-time.Second)
	if got := a.refreshInterval(); got != 0 {
		t.Fatalf("a negative interval became %v, want 0", got)
	}
}

// TestToolRefreshRecordsLastRun: failure also advances the clock, so a broken
// server logs once per interval instead of once per turn.
func TestToolRefreshRecordsLastRun(t *testing.T) {
	calls := 0
	now := time.Unix(1700000000, 0)
	a := &Agent{}
	a.nowFn = func() time.Time { return now }
	a.SetToolRefresher(countingRefresher(&calls, errors.New("boom")))

	if err := a.RefreshMcpTools(context.Background()); err == nil {
		t.Fatal("a failing refresher returned nil")
	}
	if got := a.lastRefresh.Load(); got != now.UnixNano() {
		t.Fatalf("lastRefresh after failure = %d, want %d", got, now.UnixNano())
	}

	now = now.Add(time.Minute)
	if err := a.RefreshMcpTools(context.Background()); err == nil {
		t.Fatal("a failing refresher returned nil on the second pass")
	}
	if calls != 2 {
		t.Fatalf("refresher ran %d times, want 2", calls)
	}
}
