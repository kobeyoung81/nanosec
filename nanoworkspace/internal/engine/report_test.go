package engine

import (
	"errors"
	"testing"
	"time"

	"github.com/kobeyoung81/nanosec/nanoworkspace/internal/goal"
	"github.com/kobeyoung81/nanosec/nanoworkspace/internal/store"
)

func runningGoal() *store.Goal {
	started := time.Now().UTC().Add(-30 * time.Minute)
	return &store.Goal{
		ID: "g_1", UserID: "u1", AgentID: "a1",
		Status: goal.Running, Round: 3, MaxRounds: 40,
		StartedAt: &started,
	}
}

func cmdEvidence(cmd string, exit int) []Evidence {
	return []Evidence{{Kind: "command", Cmd: cmd, Exit: &exit}}
}

// TestDecide_NotYetAdvancesTheRound is the ordinary round-to-round step.
func TestDecide_NotYetAdvancesTheRound(t *testing.T) {
	g := runningGoal()
	now := time.Now().UTC()
	out, err := Decide(g, Report{
		Round: 3, Verdict: VerdictNotYet, Reason: "还差 4 处",
		Evidence: cmdEvidence("go build ./...", 1), Missing: []string{"refresh.go"},
	}, now, true)
	if err != nil {
		t.Fatalf("decide: %v", err)
	}
	if out.Status != goal.Running || out.Round == nil || *out.Round != 4 {
		t.Fatalf("not_yet should advance to round 4, got %+v", out)
	}
	if out.NextRoundAt == nil {
		t.Error("the next round needs a time, or the scheduler never picks it up")
	}
	if out.Missing == nil || len(*out.Missing) != 1 {
		t.Error("the remaining list did not reach the goal")
	}
	if out.Summary == nil || out.Summary.Verdict != VerdictNotYet {
		t.Error("the round summary is missing")
	}
}

// TestDecide_MetStartsVerification pins that a "met" verdict is proven before it
// is believed: the goal moves to verifying and does not advance the round.
func TestDecide_MetStartsVerification(t *testing.T) {
	g := runningGoal()
	out, err := Decide(g, Report{
		Round: 3, Verdict: VerdictMet, Reason: "全部通过",
		Evidence: cmdEvidence("go build ./...", 0),
	}, time.Now().UTC(), true)
	if err != nil {
		t.Fatalf("decide: %v", err)
	}
	if out.Status != goal.Verifying {
		t.Fatalf("status = %s, want verifying", out.Status)
	}
	if out.Round != nil {
		t.Error("the verification round must not spend a round number")
	}
	if out.VerifyResult == nil || *out.VerifyResult != "pending" {
		t.Error("verification was not marked pending")
	}
}

// TestDecide_MetWithoutVerifyAchieves covers the switch being off.
func TestDecide_MetWithoutVerifyAchieves(t *testing.T) {
	out, err := Decide(runningGoal(), Report{
		Round: 3, Verdict: VerdictMet, Evidence: cmdEvidence("go build ./...", 0),
	}, time.Now().UTC(), false)
	if err != nil {
		t.Fatalf("decide: %v", err)
	}
	if out.Status != goal.Achieved || out.Result == nil {
		t.Fatalf("status = %s, want achieved with a result", out.Status)
	}
}

// TestDecide_VerificationAgrees is the happy ending: same commands, same codes.
func TestDecide_VerificationAgrees(t *testing.T) {
	g := runningGoal()
	g.Status = goal.Verifying
	g.VerifyResult = "pending"
	g.EvidenceDigest = Digest(cmdEvidence("go build ./...", 0))
	out, err := Decide(g, Report{
		Round: 3, Verify: true, Verdict: VerdictMet,
		Evidence: cmdEvidence("go build ./...", 0),
	}, time.Now().UTC(), true)
	if err != nil {
		t.Fatalf("decide: %v", err)
	}
	if out.Status != goal.Achieved {
		t.Fatalf("status = %s, want achieved", out.Status)
	}
}

// TestDecide_VerificationDisagrees is assertion #8: a report whose evidence the
// verification round cannot reproduce sends the goal back to running, and the
// next injection says so.
func TestDecide_VerificationDisagrees(t *testing.T) {
	g := runningGoal()
	g.Status = goal.Verifying
	g.VerifyResult = "pending"
	g.EvidenceDigest = Digest(cmdEvidence("go build ./...", 0))
	out, err := Decide(g, Report{
		Round: 3, Verify: true, Verdict: VerdictMet,
		Evidence: cmdEvidence("go build ./...", 1),
	}, time.Now().UTC(), true)
	if err != nil {
		t.Fatalf("decide: %v", err)
	}
	if out.Status != goal.Running {
		t.Fatalf("status = %s, want running: a mismatch is not a completion", out.Status)
	}
	if out.VerifyResult == nil || *out.VerifyResult != "mismatch" {
		t.Error("the mismatch was not recorded")
	}
	if out.Round == nil || *out.Round != 4 {
		t.Error("the goal must continue with the next round")
	}

	// The next injection states the disagreement.
	text := Build(Input{Goal: g, Mismatch: out.VerifyResult != nil && *out.VerifyResult == "mismatch"}, DefaultLimits())
	if !contains(text, "不符") {
		t.Error("the next round does not mention the mismatch")
	}
}

// TestDecide_ImpossibleFails covers the one verdict that ends a goal.
func TestDecide_ImpossibleFails(t *testing.T) {
	out, err := Decide(runningGoal(), Report{
		Round: 3, Verdict: VerdictImpossible, Reason: "判据自相矛盾",
		Evidence: []Evidence{{Kind: "list", Items: []ListItem{{Text: "x", Done: false}}}},
	}, time.Now().UTC(), true)
	if err != nil {
		t.Fatalf("decide: %v", err)
	}
	if out.Status != goal.Failed || out.Result == nil {
		t.Fatalf("status = %s, want failed", out.Status)
	}
}

// TestDecide_BudgetPausesInsteadOfFailing pins the product rule: the last round
// pauses the goal so a human can raise the budget; it does not fail it.
func TestDecide_BudgetPausesInsteadOfFailing(t *testing.T) {
	g := runningGoal()
	g.Round = 39
	g.MaxRounds = 40
	out, err := Decide(g, Report{
		Round: 39, Verdict: VerdictNotYet,
		Evidence: cmdEvidence("go build ./...", 1),
	}, time.Now().UTC(), true)
	if err != nil {
		t.Fatalf("decide: %v", err)
	}
	if out.Status != goal.Paused {
		t.Fatalf("status = %s, want paused", out.Status)
	}
	if out.PauseReason != goal.PauseBudget {
		t.Errorf("pause reason = %q, want budget", out.PauseReason)
	}
	if out.Result != nil {
		t.Error("a paused goal is not over: it must not carry a result")
	}
}

// TestDecide_NoWorkCountsAsNoProgress covers the host-side signal: a round that
// ran no command and changed no file adds to the stuck counter, and real work
// resets it.
func TestDecide_NoWorkCountsAsNoProgress(t *testing.T) {
	g := runningGoal()
	g.NoProgressRounds = 2
	out, err := Decide(g, Report{
		Round: 3, Verdict: VerdictNotYet,
		Evidence: []Evidence{{Kind: "list", Items: []ListItem{{Text: "think", Done: true}}}},
	}, time.Now().UTC(), true)
	if err != nil {
		t.Fatalf("decide: %v", err)
	}
	if out.NoProgress == nil || *out.NoProgress != 3 {
		t.Fatalf("no_progress = %v, want 3", out.NoProgress)
	}

	out, err = Decide(g, Report{
		Round: 3, Verdict: VerdictNotYet, Evidence: cmdEvidence("go build ./...", 1),
	}, time.Now().UTC(), true)
	if err != nil {
		t.Fatalf("decide: %v", err)
	}
	if out.NoProgress == nil || *out.NoProgress != 0 {
		t.Fatalf("no_progress = %v, want 0 after real work", out.NoProgress)
	}
}

// TestDecide_StaleRoundIsRefused keeps a retried old report from overwriting a
// newer round.
func TestDecide_StaleRoundIsRefused(t *testing.T) {
	_, err := Decide(runningGoal(), Report{Round: 2, Verdict: VerdictNotYet}, time.Now().UTC(), true)
	if !errors.Is(err, ErrStaleRound) {
		t.Fatalf("err = %v, want ErrStaleRound", err)
	}
}

// TestDecide_VerifyNeedsTheVerifyingStatus keeps a work-shaped report from
// driving the verification branch (and vice versa).
func TestDecide_VerifyNeedsTheVerifyingStatus(t *testing.T) {
	if _, err := Decide(runningGoal(), Report{Round: 3, Verify: true, Verdict: VerdictMet}, time.Now().UTC(), true); err == nil {
		t.Fatal("a verification report on a running goal must be refused")
	}
	g := runningGoal()
	g.Status = goal.Verifying
	if _, err := Decide(g, Report{Round: 3, Verdict: VerdictNotYet}, time.Now().UTC(), true); err == nil {
		t.Fatal("a work report on a verifying goal must be refused")
	}
}

func contains(s, sub string) bool {
	return len(sub) == 0 || (len(s) >= len(sub) && indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

// ---- verification matching (the seven-round incident) ---------------------

// TestVerifyMatches_AcceptASuperset is the fix for the incident: the agent's
// proof got stronger every round, so the verification legitimately ran *more*
// commands than the work round — and equality then failed a goal that was done.
func TestVerifyMatches_AcceptASuperset(t *testing.T) {
	work := Digest([]Evidence{
		{Kind: "command", Cmd: "npm run build", Exit: intPtr(0)},
		{Kind: "command", Cmd: "npm test", Exit: intPtr(0)},
		{Kind: "command", Cmd: "npm run shot", Exit: intPtr(0)},
	})
	verify := Digest([]Evidence{
		{Kind: "command", Cmd: "npm run build", Exit: intPtr(0)},
		{Kind: "command", Cmd: "npm test", Exit: intPtr(0)},
		{Kind: "command", Cmd: "npm run shot", Exit: intPtr(0)},
		{Kind: "command", Cmd: "npm run check:visual", Exit: intPtr(0)},
	})
	ok, diff := VerifyMatches(work, verify)
	if !ok || len(diff) != 0 {
		t.Fatalf("a stronger re-proof was rejected: ok=%v diff=%v", ok, diff)
	}
}

// TestVerifyMatches_IgnoresOneOffSteps is the rule that matters most: a report's
// "show the file did not exist" step can never be replayed (it does exist now),
// and its absence from the re-proof is not a disagreement.
func TestVerifyMatches_IgnoresOneOffSteps(t *testing.T) {
	work := Digest([]Evidence{
		{Kind: "command", Cmd: "test ! -e out.txt", Exit: intPtr(0)},
		{Kind: "command", Cmd: "printf ok > out.txt", Exit: intPtr(0)},
		{Kind: "command", Cmd: "cat out.txt", Exit: intPtr(0)},
	})
	verify := Digest([]Evidence{
		{Kind: "command", Cmd: "cat out.txt", Exit: intPtr(0)},
		{Kind: "command", Cmd: "od -An -tx1 out.txt", Exit: intPtr(0)},
	})
	ok, diff := VerifyMatches(work, verify)
	if !ok || len(diff) != 0 {
		t.Fatalf("one-off steps counted against the re-proof: ok=%v diff=%v", ok, diff)
	}
}

// TestVerifyMatches_NamesTheExitCodeDifference covers the other disagreement.
func TestVerifyMatches_NamesTheExitCodeDifference(t *testing.T) {
	work := Digest([]Evidence{{Kind: "command", Cmd: "npm test", Exit: intPtr(0)}})
	verify := Digest([]Evidence{{Kind: "command", Cmd: "npm test", Exit: intPtr(1)}})
	ok, diff := VerifyMatches(work, verify)
	if ok || len(diff) != 1 || !contains(diff[0], "report 0, verification 1") {
		t.Fatalf("ok=%v diff=%v", ok, diff)
	}
}

// TestVerifyMatches_LegacyDigestIsAccepted is the migration rule: a goal stored
// before this change carries a hash, which cannot be compared with a command
// list. Trust the judge's "met" rather than keep a finished goal running.
func TestVerifyMatches_LegacyDigestIsAccepted(t *testing.T) {
	legacy := "9f2c1e0d4b6a8c0e2f4a6b8c0d2e4f6a8b0c2d4e6f8a0b2c4d6e8f0a2b4c6d8e"
	ok, diff := VerifyMatches(legacy, Digest([]Evidence{{Kind: "command", Cmd: "npm test", Exit: intPtr(0)}}))
	if !ok {
		t.Fatalf("a legacy digest was not accepted: %v", diff)
	}
	if len(diff) != 1 || !contains(diff[0], "old hash form") {
		t.Fatalf("diff = %v, want a note about the legacy digest", diff)
	}
}

// TestVerifyMatches_NewRoundWithoutCommands covers a goal whose evidence is
// files only: there is nothing to re-run, so there is nothing to disagree about.
func TestVerifyMatches_NewRoundWithoutCommands(t *testing.T) {
	work := Digest([]Evidence{{Kind: "file", Path: "a.go"}})
	if ok, diff := VerifyMatches(work, Digest([]Evidence{{Kind: "file", Path: "a.go"}})); !ok {
		t.Fatalf("a file-only goal was rejected: %v", diff)
	}
}

// TestVerifyMatches_UnreadableVerify covers a verification digest that is not
// the JSON shape: it cannot back the claim.
func TestVerifyMatches_UnreadableVerify(t *testing.T) {
	work := Digest(cmdEvidence("npm test", 0))
	ok, diff := VerifyMatches(work, "not-a-digest")
	if ok {
		t.Fatal("an unreadable verification digest must not match")
	}
	if len(diff) != 1 || !contains(diff[0], "no readable command evidence") {
		t.Fatalf("diff = %v", diff)
	}
}

// TestDigest_IsReadable pins the shape: sorted JSON with string exit codes.
func TestDigest_IsReadable(t *testing.T) {
	d := Digest([]Evidence{
		{Kind: "command", Cmd: "b", Exit: intPtr(1)},
		{Kind: "command", Cmd: "a", Exit: intPtr(0)},
		{Kind: "file", Path: "x.go"},
	})
	if !contains(d, `[{"cmd":"a","exit":"0"},{"cmd":"b","exit":"1"}]`) {
		t.Fatalf("digest = %s", d)
	}
}

// TestDecide_VerificationAcceptsASuperset is the incident end to end: the same
// three commands plus one more must finish the goal, not start another round.
func TestDecide_VerificationAcceptsASuperset(t *testing.T) {
	g := runningGoal()
	g.Status = goal.Verifying
	g.VerifyResult = "pending"
	g.EvidenceDigest = Digest([]Evidence{
		{Kind: "command", Cmd: "npm run build", Exit: intPtr(0)},
		{Kind: "command", Cmd: "npm test", Exit: intPtr(0)},
	})
	out, err := Decide(g, Report{
		Round: 3, Verify: true, Verdict: VerdictMet,
		Evidence: []Evidence{
			{Kind: "command", Cmd: "npm run build", Exit: intPtr(0)},
			{Kind: "command", Cmd: "npm test", Exit: intPtr(0)},
			{Kind: "command", Cmd: "npm run check:visual", Exit: intPtr(0)},
		},
	}, time.Now().UTC(), true)
	if err != nil {
		t.Fatalf("decide: %v", err)
	}
	if out.Status != goal.Achieved {
		t.Fatalf("status = %s, want achieved: a stronger proof must not fail verification", out.Status)
	}
}

// TestDecide_MismatchCarriesTheDifference keeps the names on the outcome, so the
// next round's brief can quote them.
func TestDecide_MismatchCarriesTheDifference(t *testing.T) {
	g := runningGoal()
	g.Status = goal.Verifying
	g.VerifyResult = "pending"
	g.EvidenceDigest = Digest([]Evidence{{Kind: "command", Cmd: "npm run shot", Exit: intPtr(0)}})
	out, err := Decide(g, Report{
		Round: 3, Verify: true, Verdict: VerdictMet,
		// The same command, a different exit code: the one kind of disagreement
		// that still counts.
		Evidence: cmdEvidence("npm run shot", 2),
	}, time.Now().UTC(), true)
	if err != nil {
		t.Fatalf("decide: %v", err)
	}
	if out.Status != goal.Running || len(out.Mismatch) == 0 {
		t.Fatalf("status = %s mismatch = %v", out.Status, out.Mismatch)
	}
	text := Build(Input{
		Goal: g, LastVerdict: "verify_met", Mismatch: true, MismatchItems: out.Mismatch,
	}, DefaultLimits())
	if !contains(text, "exit `npm run shot`: report 0, verification 2") {
		t.Errorf("the brief does not name the difference:\n%s", text)
	}
}

func intPtr(n int) *int { return &n }
