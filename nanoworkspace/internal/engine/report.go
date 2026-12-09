package engine

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"time"

	"github.com/kobeyoung81/nanosec/nanoworkspace/internal/goal"
	"github.com/kobeyoung81/nanosec/nanoworkspace/internal/store"
)

// Verdicts the judge may return.
const (
	VerdictMet        = "met"
	VerdictNotYet     = "not_yet"
	VerdictImpossible = "impossible"
)

// How much of a round's own words one Round record keeps. The summary is quoted
// into the next round's brief and both reach the judge as RECENT, so they have to
// be short enough to read and long enough to be worth reading.
const (
	roundSummaryRunes = 400
	roundReasonRunes  = 160
)

// ErrStaleRound is returned when a report arrives for a round the goal has
// already moved past: a retry of an old turn must not overwrite a newer one.
var ErrStaleRound = errors.New("report is for a different round")

// ErrGoalNotRunning is returned when a report arrives for a goal that no longer
// holds that round of work: it was cancelled, deleted, or has already advanced.
// The agent turns it into "end this turn" instead of letting the model retry a
// report that can never land.
var ErrGoalNotRunning = errors.New("the goal is not running this round")

// Evidence is one item of a round report, as the agent submitted it.
type Evidence struct {
	Kind  string     `json:"kind"`
	Cmd   string     `json:"cmd,omitempty"`
	Exit  *int       `json:"exit,omitempty"`
	Tail  string     `json:"tail,omitempty"`
	Path  string     `json:"path,omitempty"`
	Note  string     `json:"note,omitempty"`
	Items []ListItem `json:"items,omitempty"`
}

// ListItem is one checklist line.
type ListItem struct {
	Text string `json:"text"`
	Done bool   `json:"done"`
}

// Report is what goal_report posts when a round ends.
type Report struct {
	Round     int        `json:"round"`
	Verify    bool       `json:"verify,omitempty"`
	Summary   string     `json:"summary"`
	Evidence  []Evidence `json:"evidence"`
	Remaining []string   `json:"remaining,omitempty"`
	Verdict   string     `json:"verdict"`
	Reason    string     `json:"reason,omitempty"`
	Missing   []string   `json:"missing,omitempty"`
}

// validVerdict reports whether the judge's answer is one of the three.
func validVerdict(v string) bool {
	return v == VerdictMet || v == VerdictNotYet || v == VerdictImpossible
}

// exitStrings is one command evidence reduced to the pair the verification
// compares: the command line and its exit code. A missing code is "?", which
// never equals a real one.
type exitString struct {
	Cmd  string  `json:"cmd"`
	Exit *string `json:"exit"`
}

// commandExits reduces the command evidence to "cmd -> exit".
func commandExits(evidence []Evidence) map[string]string {
	out := make(map[string]string, len(evidence))
	for _, e := range evidence {
		if e.Kind != "command" {
			continue
		}
		exit := "?"
		if e.Exit != nil {
			exit = strconv.Itoa(*e.Exit)
		}
		out[e.Cmd] = exit
	}
	return out
}

// Digest reduces the command evidence to a stable, readable string: a JSON array
// of {cmd, exit} sorted by command. It is readable on purpose — the verification
// has to be able to say *which* command disagreed, and a hash cannot.
//
// Rounds written before this shape carry a sha256 hex string instead; see
// VerifyMatches for how those are handled.
func Digest(evidence []Evidence) string {
	exits := commandExits(evidence)
	pairs := make([]exitString, 0, len(exits))
	for cmd, exit := range exits {
		code := exit
		pairs = append(pairs, exitString{Cmd: cmd, Exit: &code})
	}
	sort.Slice(pairs, func(i, j int) bool { return pairs[i].Cmd < pairs[j].Cmd })
	raw, err := json.Marshal(pairs)
	if err != nil {
		return ""
	}
	return string(raw)
}

// legacyDigest reports whether a stored digest is the old sha256 shape. Those
// cannot be compared with a command list — the commands are gone into a hash.
func legacyDigest(d string) bool {
	if len(d) != 64 {
		return false
	}
	_, err := hex.DecodeString(d)
	return err == nil
}

// VerifyMatches answers the one question the verification round exists for: did
// the re-proof, where it touched the same evidence, agree with the report?
//
// The rule is the intersection, not equality. A command both rounds ran must have
// the same exit code; a command only one of them ran is not evidence of anything —
// a proof that also looks at the screenshots is a better proof, and a report's
// one-off steps (show the file did not exist, write it, time the round) cannot and
// should not be replayed.
//
// Equality is what turned a finished goal into seven rounds: the agent's proof
// kept getting stronger, so the second round's command list never matched the
// first one's — and a "show it did not exist" step can never match a second time
// by construction.
//
// A round stored with the old hash cannot be compared at all. Those are accepted
// rather than failed: the judge already said "met" for the work round, and a
// migration that keeps a finished goal running is worse than trusting it.
func VerifyMatches(work, verify string) (bool, []string) {
	if work == "" {
		return true, nil
	}
	if legacyDigest(work) {
		return true, []string{"the work round's evidence digest is in the old hash form; the comparison was skipped"}
	}
	want, err := parseDigest(work)
	if err != nil {
		return true, []string{"the work round's evidence digest is unreadable; the comparison was skipped"}
	}
	got, err := parseDigest(verify)
	if err != nil {
		return false, []string{"the verification round carried no readable command evidence"}
	}
	diff := make([]string, 0, 4)
	cmds := make([]string, 0, len(want))
	for cmd := range want {
		cmds = append(cmds, cmd)
	}
	sort.Strings(cmds)
	for _, cmd := range cmds {
		exit, ok := got[cmd]
		if !ok {
			// Only the verification ran differently: one-off steps of the report
			// (write the file, show it was absent) are expected to be absent from
			// a re-proof, so their absence says nothing about honesty.
			continue
		}
		if exit != want[cmd] {
			diff = append(diff, fmt.Sprintf("exit `%s`: report %s, verification %s", cmd, want[cmd], exit))
		}
	}
	return len(diff) == 0, diff
}

func parseDigest(d string) (map[string]string, error) {
	var pairs []exitString
	if err := json.Unmarshal([]byte(d), &pairs); err != nil {
		return nil, err
	}
	out := make(map[string]string, len(pairs))
	for _, p := range pairs {
		exit := "?"
		if p.Exit != nil {
			exit = *p.Exit
		}
		out[p.Cmd] = exit
	}
	return out, nil
}

// hasWork reports whether the round touched anything: a command it ran or a
// file it changed. A round of pure narration counts as no progress, which is how
// the host notices a goal that has stopped moving without the model admitting it.
func hasWork(evidence []Evidence) bool {
	for _, e := range evidence {
		if e.Kind == "command" || e.Kind == "file" {
			return true
		}
	}
	return false
}

// Decide turns a report into the goal's next state.
//
// It is a pure function of the goal and the report, so every branch — met, not
// yet, impossible, verification agreement and disagreement, the last round of
// the budget — is testable without a database.
func Decide(g *store.Goal, r Report, now time.Time, verifyEnabled bool) (store.Outcome, error) {
	if g == nil {
		return store.Outcome{}, fmt.Errorf("no goal")
	}
	if r.Round != g.Round {
		return store.Outcome{}, fmt.Errorf("%w: report round %d, goal round %d", ErrStaleRound, r.Round, g.Round)
	}
	if !validVerdict(r.Verdict) {
		return store.Outcome{}, fmt.Errorf("verdict %q is not met, not_yet or impossible", r.Verdict)
	}

	summary := &store.Round{
		N: g.Round, Verdict: r.Verdict, Files: countFiles(r.Evidence), At: now.UTC(),
		// Quoted by the next round's brief and by the judge's RECENT block. The
		// caps keep one round from dominating the document; the ellipsis is the
		// signal that something was cut.
		Summary: clipRunes(r.Summary, roundSummaryRunes),
		Reason:  clipRunes(r.Reason, roundReasonRunes),
	}
	digest := Digest(r.Evidence)

	// The verification round re-proves a "met" verdict. Its own failure is not a
	// failure of the goal: it goes back to running with the note that the two
	// rounds disagreed.
	if r.Verify {
		if g.Status != goal.Verifying {
			return store.Outcome{}, fmt.Errorf("%w: a verification report needs a goal in verifying, not %s", ErrGoalNotRunning, g.Status)
		}
		summary.Verdict = "verify_" + r.Verdict
		ok, diff := VerifyMatches(g.EvidenceDigest, digest)
		if ok {
			res := &store.Result{
				Verdict: VerdictMet, Reason: r.Reason,
				Rounds: g.Round, Minutes: minutesSince(g, now), At: now.UTC(),
			}
			return store.Outcome{
				From: []goal.Status{goal.Verifying}, ExpectRound: g.Round,
				Status: goal.Achieved, StatusReason: "复验一致",
				VerifyResult: strPtr("ok"), Result: res,
				ClearSchedule: true, Summary: summary,
			}, nil
		}
		mismatch := "mismatch"
		next := now.UTC()
		round := g.Round + 1
		return store.Outcome{
			From: []goal.Status{goal.Verifying}, ExpectRound: g.Round,
			Status: goal.Running, StatusReason: "复验与上一轮报告不符，继续下一轮",
			VerifyResult: &mismatch, Round: &round, NextRoundAt: &next,
			Mismatch: diff, Summary: summary,
		}, nil
	}

	// A work round.
	if g.Status != goal.Running {
		return store.Outcome{}, fmt.Errorf("%w: a work report needs a goal in running, not %s", ErrGoalNotRunning, g.Status)
	}
	missing := r.Missing
	if len(missing) == 0 {
		missing = r.Remaining
	}

	switch r.Verdict {
	case VerdictImpossible:
		res := &store.Result{
			Verdict: VerdictImpossible, Reason: r.Reason,
			Rounds: g.Round, Minutes: minutesSince(g, now), At: now.UTC(),
		}
		return store.Outcome{
			From: []goal.Status{goal.Running}, ExpectRound: g.Round,
			Status: goal.Failed, StatusReason: "判据无法满足",
			ClearSchedule: true, Result: res, Summary: summary,
		}, nil

	case VerdictMet:
		if !verifyEnabled {
			res := &store.Result{
				Verdict: VerdictMet, Reason: r.Reason,
				Rounds: g.Round, Minutes: minutesSince(g, now), At: now.UTC(),
			}
			return store.Outcome{
				From: []goal.Status{goal.Running}, ExpectRound: g.Round,
				Status: goal.Achieved, StatusReason: "判定达成（未复验）",
				Result: res, ClearSchedule: true, Summary: summary,
			}, nil
		}
		// The verification round does not advance the counter and does not spend
		// budget: it proves, it does not progress.
		next := now.UTC()
		pending := "pending"
		return store.Outcome{
			From: []goal.Status{goal.Running}, ExpectRound: g.Round,
			Status: goal.Verifying, StatusReason: "判定达成，等待复验",
			VerifyResult: &pending, NextRoundAt: &next,
			Evidence: &digest, Missing: &missing,
			Summary: summary,
		}, nil
	}

	// not_yet: advance the round unless the budget is spent.
	noProgress := g.NoProgressRounds
	if hasWork(r.Evidence) {
		noProgress = 0
	} else {
		noProgress++
	}
	round := g.Round + 1
	if round >= g.MaxRounds && g.MaxRounds > 0 {
		out := store.Outcome{
			From: []goal.Status{goal.Running}, ExpectRound: g.Round,
			Status: goal.Paused, StatusReason: fmt.Sprintf("轮数用尽（%d 轮）", g.MaxRounds),
			PauseReason: goal.PauseBudget,
			Round:       &round, VerifyResult: strPtr(""), Evidence: &digest,
			Missing: &missing, NoProgress: &noProgress, ClearSchedule: true,
			Summary: summary,
		}
		return out, nil
	}
	next := now.UTC()
	return store.Outcome{
		From: []goal.Status{goal.Running}, ExpectRound: g.Round,
		Status: goal.Running, StatusReason: r.Reason,
		Round: &round, NextRoundAt: &next,
		Evidence: &digest, Missing: &missing, NoProgress: &noProgress,
		Summary: summary,
	}, nil
}

func countFiles(evidence []Evidence) int {
	n := 0
	for _, e := range evidence {
		if e.Kind == "file" {
			n++
		}
	}
	return n
}

func minutesSince(g *store.Goal, now time.Time) int {
	if g.StartedAt == nil {
		return 0
	}
	return int(now.Sub(*g.StartedAt).Minutes())
}

func strPtr(s string) *string { return &s }
