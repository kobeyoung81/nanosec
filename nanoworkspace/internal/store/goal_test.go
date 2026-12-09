package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/url"
	"os"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/kobeyoung81/nanosec/nanoworkspace/internal/goal"
)

// testStore opens a throwaway database and applies the manifests.
//
// Like nanoartifacts' store tests, this is skipped unless the URI is exported:
// the unit suite must run without a database, and the integration run gets one
// by setting NANOSEC_WORKSPACE_MONGO_URI.
func testStore(t *testing.T) *Store {
	t.Helper()
	uri := os.Getenv("NANOSEC_WORKSPACE_MONGO_URI")
	if uri == "" {
		t.Skip("NANOSEC_WORKSPACE_MONGO_URI not set")
	}
	u, err := url.Parse(uri)
	if err != nil {
		t.Fatalf("parse uri: %v", err)
	}
	var b [6]byte
	_, _ = rand.Read(b[:])
	u.Path = "/workspace_test_" + hex.EncodeToString(b[:])

	st, err := Open(context.Background(), u.String())
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() {
		_ = st.DB().Drop(context.Background())
		_ = st.Close(context.Background())
	})
	manifests, err := manifestsForTest()
	if err != nil {
		t.Fatalf("manifests: %v", err)
	}
	if _, err := st.Migrate(manifests); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return st
}

func newGoal(userID, id string) *Goal {
	return &Goal{
		ID:         id,
		UserID:     userID,
		AgentID:    "architect-83540114",
		Channel:    "web",
		ChatID:     "chat-1",
		SessionKey: "web:chat-1",
		Origin:     "manual",
		Title:      "migrate auth",
		Condition:  "no OldToken left",
		Constraints: []string{
			"do not change public signatures",
		},
		Mode:      "build",
		Status:    goal.Draft,
		MaxRounds: 40,
	}
}

// TestCreate_GetAndDuplicate covers the create/read pair and the uniqueness the
// short id depends on.
func TestCreate_GetAndDuplicate(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()

	g := newGoal("u1", "g_1")
	if err := st.Create(ctx, g); err != nil {
		t.Fatalf("create: %v", err)
	}
	got, err := st.Get(ctx, "u1", "g_1")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Condition != g.Condition || got.Status != goal.Draft {
		t.Errorf("round trip lost fields: %+v", got)
	}

	if err := st.Create(ctx, newGoal("u1", "g_1")); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("duplicate create = %v, want ErrDuplicate", err)
	}
	// Another user may reuse the short id: uniqueness is per user.
	if err := st.Create(ctx, newGoal("u2", "g_1")); err != nil {
		t.Fatalf("second user create: %v", err)
	}

	// A goal belonging to someone else is missing, not forbidden.
	if _, err := st.Get(ctx, "u2", "nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown goal = %v, want ErrNotFound", err)
	}
}

// TestClaimFilter_AcceptsTheVerificationRound pins the state a round may start
// from. The verification round runs while the goal is Verifying; claiming only
// from Running parked every goal the judge called "met" in that state for good.
func TestClaimFilter_AcceptsTheVerificationRound(t *testing.T) {
	now := time.Now().UTC()
	filter := claimFilter("u1", "g_1", 3, now, 5*time.Minute)

	var statuses []string
	var round int
	for _, e := range filter {
		switch e.Key {
		case "status":
			in, ok := e.Value.(bson.D)
			if !ok || len(in) != 1 || in[0].Key != "$in" {
				t.Fatalf("status clause is not an $in: %#v", e.Value)
			}
			for _, v := range in[0].Value.(bson.A) {
				statuses = append(statuses, v.(string))
			}
		case "round":
			round = e.Value.(int)
		}
	}
	if round != 3 {
		t.Errorf("round clause = %d, want 3", round)
	}
	want := []string{string(goal.Running), string(goal.Verifying)}
	if len(statuses) != len(want) || statuses[0] != want[0] || statuses[1] != want[1] {
		t.Errorf("claimable statuses = %v, want %v", statuses, want)
	}
}

// TestClaimRound_SecondClaimLoses is the idempotency the scheduler relies on:
// the same round can only be dispatched once while the claim is live, and
// becomes claimable again when it expires.
func TestClaimRound_SecondClaimLoses(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()

	g := newGoal("u1", "g_1")
	g.Status = goal.Running
	g.Round = 3
	if err := st.Create(ctx, g); err != nil {
		t.Fatalf("create: %v", err)
	}

	now := time.Now().UTC()
	ok, err := st.ClaimRound(ctx, "u1", "g_1", 3, now, time.Minute)
	if err != nil || !ok {
		t.Fatalf("first claim = %v, %v; want true", ok, err)
	}
	ok, err = st.ClaimRound(ctx, "u1", "g_1", 3, now.Add(time.Second), time.Minute)
	if err != nil {
		t.Fatalf("second claim: %v", err)
	}
	if ok {
		t.Fatal("a live claim must not be taken twice")
	}
	// A stale claim is taken over: the first dispatcher died.
	ok, err = st.ClaimRound(ctx, "u1", "g_1", 3, now.Add(2*time.Minute), time.Minute)
	if err != nil || !ok {
		t.Fatalf("expired claim = %v, %v; want true", ok, err)
	}
	// Another round is a different claim.
	ok, err = st.ClaimRound(ctx, "u1", "g_1", 4, now, time.Minute)
	if err != nil {
		t.Fatalf("wrong-round claim: %v", err)
	}
	if ok {
		t.Fatal("round 4 must not be claimable while the goal is at round 3")
	}
}

// TestSetStatus_GuardsTheTable pins that the store refuses what the state
// machine refuses, and that a lost race is reported as a conflict.
func TestSetStatus_GuardsTheTable(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()

	g := newGoal("u1", "g_1")
	g.Status = goal.Running
	if err := st.Create(ctx, g); err != nil {
		t.Fatalf("create: %v", err)
	}

	err := st.SetStatus(ctx, "u1", "g_1", []goal.Status{goal.Running}, goal.Paused, goal.PauseUser, "user paused", time.Now().UTC())
	if err != nil {
		t.Fatalf("pause: %v", err)
	}
	got, _ := st.Get(ctx, "u1", "g_1")
	if got.Status != goal.Paused || got.NextRoundAt != nil {
		t.Fatalf("pause did not stop the schedule: %+v", got)
	}

	// The same transition again no longer matches: the goal is paused, not
	// running, so the caller sees a conflict rather than a silent no-op.
	err = st.SetStatus(ctx, "u1", "g_1", []goal.Status{goal.Running}, goal.Cancelling, "", "", time.Now().UTC())
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("stale transition = %v, want ErrConflict", err)
	}
	// An edge the table does not contain is refused before the database.
	err = st.SetStatus(ctx, "u1", "g_1", []goal.Status{goal.Paused}, goal.Achieved, "", "", time.Now().UTC())
	if !errors.Is(err, goal.ErrIllegalTransition) {
		t.Fatalf("paused → achieved = %v, want ErrIllegalTransition", err)
	}
	// A pause without a reason is refused as well. The source must be one the
	// table actually allows into paused: paused → paused is an illegal edge,
	// which Validate rejects before the reason is ever looked at.
	err = st.SetStatus(ctx, "u1", "g_1", []goal.Status{goal.Running}, goal.Paused, "", "", time.Now().UTC())
	if !errors.Is(err, goal.ErrPauseReason) {
		t.Fatalf("pause without a reason = %v, want ErrPauseReason", err)
	}
}

// TestAppendRound_KeepsTheSummaryAndClearsTheClaim covers the write that ends a
// round: the summary is stored, and the claim is released in the same write.
func TestAppendRound_KeepsTheSummaryAndClearsTheClaim(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()

	g := newGoal("u1", "g_1")
	g.Status = goal.Running
	g.Round = 1
	if err := st.Create(ctx, g); err != nil {
		t.Fatalf("create: %v", err)
	}
	now := time.Now().UTC()
	if ok, err := st.ClaimRound(ctx, "u1", "g_1", 1, now, time.Minute); err != nil || !ok {
		t.Fatalf("claim: %v", err)
	}
	err := st.AppendRound(ctx, "u1", "g_1",
		Round{N: 1, Verdict: "not_yet", Files: 2, At: now},
		"not_yet", "four call sites left", now)
	if err != nil {
		t.Fatalf("append: %v", err)
	}
	got, _ := st.Get(ctx, "u1", "g_1")
	if len(got.Rounds) != 1 || got.Rounds[0].Verdict != "not_yet" {
		t.Fatalf("round summary missing: %+v", got.Rounds)
	}
	if got.LastVerdict != "not_yet" || got.LastReason != "four call sites left" {
		t.Errorf("verdict not recorded: %+v", got)
	}
	if got.ClaimedAt != nil {
		t.Error("the claim must be released by the same write")
	}
}

// TestListByUser_NewestFirst covers the panel's first page.
func TestListByUser_NewestFirst(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()

	for _, id := range []string{"g_1", "g_2"} {
		if err := st.Create(ctx, newGoal("u1", id)); err != nil {
			t.Fatalf("create %s: %v", id, err)
		}
		time.Sleep(2 * time.Millisecond)
	}
	if err := st.Create(ctx, newGoal("u2", "g_9")); err != nil {
		t.Fatalf("create other user: %v", err)
	}

	goals, err := st.ListByUser(ctx, "u1", 10)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(goals) != 2 {
		t.Fatalf("listed %d goals for u1, want 2", len(goals))
	}
	if goals[0].ID != "g_2" {
		t.Errorf("newest first: got %s first", goals[0].ID)
	}
}

// TestApplyOutcome_OnAGoalWithoutRounds covers the first report: a document
// whose rounds array was never initialised must accept its first summary
// instead of failing the whole write.
func TestApplyOutcome_OnAGoalWithoutRounds(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()

	g := newGoal("u1", "g_1")
	g.Status = goal.Running
	g.Rounds = nil
	if err := st.Create(ctx, g); err != nil {
		t.Fatalf("create: %v", err)
	}
	// Simulate a document written by an earlier binary.
	if _, err := st.DB().Collection(goalsCollection).UpdateOne(ctx,
		bson.D{{Key: "id", Value: "g_1"}},
		bson.D{{Key: "$set", Value: bson.D{{Key: "rounds", Value: nil}}}}); err != nil {
		t.Fatalf("null rounds: %v", err)
	}

	now := time.Now().UTC()
	out := Outcome{
		From: []goal.Status{goal.Running}, ExpectRound: 0,
		Status: goal.Running, Summary: &Round{N: 0, Verdict: "not_yet", At: now},
	}
	if err := st.ApplyOutcome(ctx, "u1", "g_1", out, now); err != nil {
		t.Fatalf("apply outcome: %v", err)
	}
	got, _ := st.Get(ctx, "u1", "g_1")
	if len(got.Rounds) != 1 {
		t.Fatalf("rounds = %+v, want one summary", got.Rounds)
	}
}

// TestUpdateDraft_WritesApproachNotTitle keeps the two apart: the card's "怎么走"
// used to be written into title, which put plan text where a name belongs.
func TestUpdateDraft_WritesApproachNotTitle(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()

	g := newGoal("u1", "g_approach")
	if err := st.Create(ctx, g); err != nil {
		t.Fatalf("create: %v", err)
	}
	approach := "先换 token 入口，再处理 refresh 与中间件"
	if err := st.UpdateDraft(ctx, "u1", g.ID, DraftPatch{Approach: &approach}); err != nil {
		t.Fatalf("update draft: %v", err)
	}
	got, err := st.Get(ctx, "u1", g.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Approach != approach {
		t.Errorf("approach = %q, want %q", got.Approach, approach)
	}
	if got.Title != g.Title {
		t.Errorf("title changed to %q, want %q", got.Title, g.Title)
	}
}

// A claim whose process died must go back to the queue: otherwise the goal sits
// at queue_state="running" forever and Tick never dispatches it again.
func TestReclaimStale_ReturnsExpiredClaimToTheQueue(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	now := time.Now().UTC()

	g := newGoal("u1", "g_stale")
	g.Status = goal.Running
	g.QueueState = "running"
	claimed := now.Add(-10 * time.Minute)
	g.ClaimedAt = &claimed
	next := now.Add(-time.Minute)
	g.NextRoundAt = &next
	if err := st.Create(ctx, g); err != nil {
		t.Fatalf("create: %v", err)
	}

	n, err := st.ReclaimStale(ctx, now, 5*time.Minute)
	if err != nil {
		t.Fatalf("reclaim: %v", err)
	}
	if n != 1 {
		t.Fatalf("reclaimed = %d, want 1", n)
	}
	got, err := st.Get(ctx, "u1", "g_stale")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.QueueState != "idle" || got.ClaimedAt != nil {
		t.Fatalf("claim not released: queue_state=%q claimed_at=%v", got.QueueState, got.ClaimedAt)
	}
	// MongoDB stores milliseconds, so compare with a second of slack.
	if got.NextRoundAt == nil || got.NextRoundAt.Before(now.Add(-time.Second)) {
		t.Fatalf("next_round_at not moved to now: %v (now=%v)", got.NextRoundAt, now)
	}
}

// A claim inside the lease is still being worked on: leave it alone.
func TestReclaimStale_KeepsFreshClaim(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	now := time.Now().UTC()

	g := newGoal("u1", "g_fresh")
	g.Status = goal.Running
	g.QueueState = "running"
	claimed := now.Add(-time.Minute)
	g.ClaimedAt = &claimed
	next := now.Add(-time.Minute)
	g.NextRoundAt = &next
	if err := st.Create(ctx, g); err != nil {
		t.Fatalf("create: %v", err)
	}

	n, err := st.ReclaimStale(ctx, now, 5*time.Minute)
	if err != nil {
		t.Fatalf("reclaim: %v", err)
	}
	if n != 0 {
		t.Fatalf("reclaimed = %d, want 0", n)
	}
}

// A failed round leaves the goal running, the queue idle and the counter bumped.
func TestApplyOutcome_RecordsRoundFailure(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	now := time.Now().UTC()

	g := newGoal("u1", "g_fail")
	g.Status = goal.Running
	g.QueueState = "running"
	g.Round = 2
	claimed := now.Add(-time.Minute)
	g.ClaimedAt = &claimed
	next := now
	g.NextRoundAt = &next
	if err := st.Create(ctx, g); err != nil {
		t.Fatalf("create: %v", err)
	}

	failures := 1
	category := "provider_timeout"
	idle := "idle"
	after := now.Add(30 * time.Second)
	out := Outcome{
		From:        []goal.Status{goal.Running},
		ExpectRound: 2,
		Status:      goal.Running,
		Failures:    &failures,
		LastError:   &category,
		QueueState:  &idle,
		NextRoundAt: &after,
	}
	if err := st.ApplyOutcome(ctx, "u1", "g_fail", out, now); err != nil {
		t.Fatalf("apply: %v", err)
	}
	got, err := st.Get(ctx, "u1", "g_fail")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Failures != 1 || got.LastError != category {
		t.Fatalf("failure not recorded: failures=%d last_error=%q", got.Failures, got.LastError)
	}
	if got.QueueState != "idle" || got.ClaimedAt != nil {
		t.Fatalf("queue not released: %q / %v", got.QueueState, got.ClaimedAt)
	}
	if got.Status != goal.Running {
		t.Fatalf("status = %q, want running", got.Status)
	}
}

// Deleting a live goal left the session and the agent with no owner; only a
// finished goal may be removed.
func TestDeleteGoal_RefusesAnActiveGoal(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()

	g := newGoal("u1", "g_active")
	g.Status = goal.Running
	if err := st.Create(ctx, g); err != nil {
		t.Fatalf("create: %v", err)
	}

	if err := st.DeleteGoal(ctx, "u1", "g_active"); !errors.Is(err, ErrGoalActive) {
		t.Fatalf("delete active = %v, want ErrGoalActive", err)
	}
	if _, err := st.Get(ctx, "u1", "g_active"); err != nil {
		t.Fatalf("active goal disappeared: %v", err)
	}
}

func TestDeleteGoal_RemovesAFinishedGoal(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()

	g := newGoal("u1", "g_done")
	g.Status = goal.Cancelled
	if err := st.Create(ctx, g); err != nil {
		t.Fatalf("create: %v", err)
	}

	if err := st.DeleteGoal(ctx, "u1", "g_done"); err != nil {
		t.Fatalf("delete finished: %v", err)
	}
	if _, err := st.Get(ctx, "u1", "g_done"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("get after delete = %v, want ErrNotFound", err)
	}
}

func TestDeleteGoal_UnknownIsNotFound(t *testing.T) {
	st := testStore(t)
	if err := st.DeleteGoal(context.Background(), "u1", "g_missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete missing = %v, want ErrNotFound", err)
	}
}

// TestHeartbeat_KeepsALiveRoundClaimed is the fix for "one round became many":
// the scheduler reclaims a claim it has not heard about within the lease, and a
// round slower than the lease was re-dispatched again and again. The heartbeat is
// the agent's proof of life.
func TestHeartbeat_KeepsALiveRoundClaimed(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()

	old := time.Now().UTC().Add(-9 * time.Minute)
	g := newGoal("u1", "g_beat")
	g.Status = goal.Running
	g.Round = 2
	g.ClaimedAt = &old
	g.QueueState = "running"
	if err := st.Create(ctx, g); err != nil {
		t.Fatalf("create: %v", err)
	}

	now := time.Now().UTC()
	status, err := st.Heartbeat(ctx, "g_beat", 2, now)
	if err != nil {
		t.Fatalf("heartbeat: %v", err)
	}
	if status != goal.Running {
		t.Fatalf("status = %s, want running", status)
	}
	got, err := st.GetByID(ctx, "g_beat")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.ClaimedAt == nil || got.ClaimedAt.Before(now.Add(-time.Second)) {
		t.Fatalf("claimed_at = %v, want refreshed to about %v", got.ClaimedAt, now)
	}
	if got.QueueState != "running" {
		t.Fatalf("queue_state = %q, want running", got.QueueState)
	}
}

// A heartbeat that arrives after a reclaim takes the claim back instead of being
// refused: the round is alive, and the reclaim was the mistake.
func TestHeartbeat_ReclaimsAfterAReclaim(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()

	g := newGoal("u1", "g_reclaim")
	g.Status = goal.Running
	g.Round = 1
	g.QueueState = "idle"
	if err := st.Create(ctx, g); err != nil {
		t.Fatalf("create: %v", err)
	}

	now := time.Now().UTC()
	if status, err := st.Heartbeat(ctx, "g_reclaim", 1, now); err != nil || status != goal.Running {
		t.Fatalf("heartbeat = (%s, %v), want (running, nil)", status, err)
	}
	got, err := st.GetByID(ctx, "g_reclaim")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.ClaimedAt == nil || got.QueueState != "running" {
		t.Fatalf("claim not taken back: claimed_at=%v queue_state=%q", got.ClaimedAt, got.QueueState)
	}
}

// Paused means "this round may finish, the next one will not start": the
// heartbeat answers with the status and does not cancel the turn.
func TestHeartbeat_PausedIsNotAStop(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()

	g := newGoal("u1", "g_paused")
	g.Status = goal.Paused
	g.Round = 3
	if err := st.Create(ctx, g); err != nil {
		t.Fatalf("create: %v", err)
	}
	status, err := st.Heartbeat(ctx, "g_paused", 3, time.Now().UTC())
	if err != nil {
		t.Fatalf("heartbeat: %v", err)
	}
	if status != goal.Paused {
		t.Fatalf("status = %s, want paused", status)
	}
	got, err := st.GetByID(ctx, "g_paused")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.ClaimedAt != nil {
		t.Fatalf("a paused goal must not be claimed again: claimed_at = %v", got.ClaimedAt)
	}
}

// A cancelled goal, or one that moved to another round, is stale: the heartbeat
// reports the status so the agent can end the turn.
func TestHeartbeat_ReportsAStaleRound(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()

	done := newGoal("u1", "g_done")
	done.Status = goal.Cancelled
	done.Round = 2
	if err := st.Create(ctx, done); err != nil {
		t.Fatalf("create: %v", err)
	}
	if status, err := st.Heartbeat(ctx, "g_done", 2, time.Now().UTC()); err != nil || status != goal.Cancelled {
		t.Fatalf("cancelled goal heartbeat = (%s, %v), want (cancelled, nil)", status, err)
	}

	moved := newGoal("u1", "g_moved")
	moved.Status = goal.Running
	moved.Round = 4
	if err := st.Create(ctx, moved); err != nil {
		t.Fatalf("create: %v", err)
	}
	if status, err := st.Heartbeat(ctx, "g_moved", 3, time.Now().UTC()); err != nil || status != goal.Running {
		t.Fatalf("stale round heartbeat = (%s, %v), want (running, nil)", status, err)
	}
	got, err := st.GetByID(ctx, "g_moved")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.ClaimedAt != nil {
		t.Fatal("a stale round must not be claimed by the heartbeat")
	}
}
