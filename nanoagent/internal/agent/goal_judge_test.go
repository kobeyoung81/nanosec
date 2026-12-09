package agent

import (
	"testing"

	"github.com/kobeyoung81/nanosec/nanoagent/internal/tool"
)

// TestJudgeSessionID pins the per-round session: the same goal's work round and
// verification differ, and two goals never share one.
func TestJudgeSessionID(t *testing.T) {
	work := judgeSessionID(tool.JudgeMeta{GoalID: "g_1", Round: 2})
	verify := judgeSessionID(tool.JudgeMeta{GoalID: "g_1", Round: 2, Verify: true})
	next := judgeSessionID(tool.JudgeMeta{GoalID: "g_1", Round: 3})
	other := judgeSessionID(tool.JudgeMeta{GoalID: "g_2", Round: 2})
	if work != "goal-judge:g_1:3" {
		t.Errorf("work round session = %q", work)
	}
	if verify != "goal-judge:g_1:3:v" {
		t.Errorf("verification session = %q", verify)
	}
	seen := map[string]bool{work: true, verify: true, next: true, other: true}
	if len(seen) != 4 {
		t.Errorf("sessions collide: %q %q %q %q", work, verify, next, other)
	}
	if work == "goal-judge" || verify == work {
		t.Error("a judgement still shares the old constant session")
	}
}

// TestJudgeVerdict reads the one field the log line carries.
func TestJudgeVerdict(t *testing.T) {
	cases := map[string]string{
		`{"verdict":"met","reason":"ok"}`:         "met",
		"```json\n{\"verdict\":\"not_yet\"}\n```": "not_yet",
		"no json here":                 "",
		`{"reason":"missing verdict"}`: "",
	}
	for raw, want := range cases {
		if got := judgeVerdict(raw); got != want {
			t.Errorf("judgeVerdict(%q) = %q, want %q", raw, got, want)
		}
	}
}

// TestGoalHistoryOf_CarriesTheSummary keeps the last piece of the chain intact:
// the scheduler sends the agent's own summary, and the judge gets it.
func TestGoalHistoryOf_CarriesTheSummary(t *testing.T) {
	notes := goalHistoryOf(map[string]any{
		"goal_history": []any{
			map[string]any{"n": float64(1), "verdict": "not_yet", "reason": "x", "summary": "did y"},
		},
	})
	if len(notes) != 1 || notes[0].Summary != "did y" || notes[0].N != 1 {
		t.Fatalf("notes = %+v", notes)
	}
}
