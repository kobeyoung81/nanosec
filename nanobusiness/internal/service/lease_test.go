package service

import (
	"context"
	"testing"
	"time"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

// AC-5/AC-6: NANOSEC_BUSINESS_WORK_LEASE must actually bound the silence window.
// Both places that write it are pinned here: the acknowledgement and the renewal
// an asset write performs. Without these two, swapping s.workLease() back to the
// constant leaves the package green.
func TestWorkLease_BoundsAckAndRenewal(t *testing.T) {
	f := newAckFixture(t)
	f.svc.WorkLease = 5 * time.Second
	if _, err := f.st.Assign("wf_1:T1", "agent:a", f.svc.ackLease()); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Ack(context.Background(), "u:1", "wf_1:T1", "agent:a"); err != nil {
		t.Fatal(err)
	}
	got := stateOf(t, f)
	if got.LeaseUntil == nil || got.LeaseUntil.Sub(f.now) != 5*time.Second {
		t.Fatalf("ack lease = %v, want 5s from the configured window", got.LeaseUntil)
	}

	// Five seconds later the sweep must see a silent task. A constant 2h would
	// leave it in progress.
	later := f.now.Add(6 * time.Second)
	f.svc.Now = func() time.Time { return later }
	f.svc.Store.WithClock(func() time.Time { return later })
	f.svc.releaseExpired(context.Background())
	got = stateOf(t, f)
	if !got.Stalled {
		t.Fatalf("a task silent past the configured 5s was not marked stalled")
	}
	if got.Assignee != "agent:a" {
		t.Fatalf("stalling took the task away from its owner: %q", got.Assignee)
	}

	// The renewal path uses the same accessor: an asset write that fails after
	// the defer is registered still renews the lease with the configured window.
	f2 := newAckFixture(t)
	f2.svc.WorkLease = time.Hour
	if _, err := f2.st.Assign("wf_1:T1", "agent:a", f2.svc.ackLease()); err != nil {
		t.Fatal(err)
	}
	if _, err := f2.svc.Ack(context.Background(), "u:1", "wf_1:T1", "agent:a"); err != nil {
		t.Fatal(err)
	}
	// An empty inline delivery is refused, after the renewal is deferred.
	if _, err := f2.svc.PutAsset(context.Background(), "u:1", "wf_1:T1", "out", "", nil, "", "agent:a"); err == nil {
		t.Fatal("an empty delivery was accepted")
	}
	got = stateOf(t, f2)
	if got.LeaseUntil == nil || got.LeaseUntil.Sub(f2.now) != time.Hour {
		t.Fatalf("renewal lease = %v, want 1h from the configured window", got.LeaseUntil)
	}
	if got.LastActivityAt == nil || !got.LastActivityAt.Equal(f2.now) {
		t.Fatalf("asset write last_activity_at = %v, want %v", got.LastActivityAt, f2.now)
	}
}

// AC-6: a window change must not move a task that was already dispatched. The
// deadline is written on the row when it is handed out.
func TestWorkLease_ChangeDoesNotMoveAnExistingDeadline(t *testing.T) {
	f := newAckFixture(t)
	f.svc.WorkLease = 5 * time.Second
	if _, err := f.st.Assign("wf_1:T1", "agent:a", f.svc.ackLease()); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Ack(context.Background(), "u:1", "wf_1:T1", "agent:a"); err != nil {
		t.Fatal(err)
	}
	before := *stateOf(t, f).LeaseUntil

	f.svc.WorkLease = time.Hour
	if after := *stateOf(t, f).LeaseUntil; !after.Equal(before) {
		t.Fatalf("changing the config rewrote a live deadline: %v -> %v", before, after)
	}
}

// T-B4: every inner time is copied, not only the one a test happens to touch.
func TestRounds_CloneCopiesEveryInnerTime(t *testing.T) {
	f := newAckFixture(t)
	bus := &fakeBus{}
	f.svc.Bus = bus
	f.svc.maybeDispatch(context.Background(), f.wf, "T1")
	if _, err := f.svc.Ack(context.Background(), "u:1", "wf_1:T1", "agent:a"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SubmitTask(context.Background(), "u:1", "wf_1:T1", "agent:a",
		store.OutcomeDone, nil, "", ""); err != nil {
		t.Fatal(err)
	}
	got := stateOf(t, f)
	r := got.Rounds[0]
	if r.DispatchedAt == nil || r.AckedAt == nil || r.DeliveredAt == nil {
		t.Fatalf("the round is missing a time: %+v", r)
	}
	*r.DispatchedAt = f.now.Add(24 * time.Hour)
	*r.AckedAt = f.now.Add(25 * time.Hour)
	*r.DeliveredAt = f.now.Add(26 * time.Hour)
	again := stateOf(t, f).Rounds[0]
	if again.DispatchedAt.After(f.now) || again.AckedAt.After(f.now) || again.DeliveredAt.After(f.now) {
		t.Fatalf("a stored round changed through a loaded copy: %+v", again)
	}
}
