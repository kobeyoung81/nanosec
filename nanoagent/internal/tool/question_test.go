package tool

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/kobeyoung81/nanosec/nanoagent/internal/question"
)

// The question card is a form the user has to fill in, so the guidance the model
// gets (schema caps, description) and the parse of what it actually sent are
// pinned here: the prompt tells the model the caps, and the tool keeps an
// oversized call readable instead of silently trimming it.

func TestParseQuestions_KeepsFlagsAndTrimsHeader(t *testing.T) {
	req, ok := ParseQuestions("q-1", `{"questions":[{"question":"Pick one","header":"  Choice  ",`+
		`"options":[{"label":"A","description":"first"}],"multiple":true,"custom":true}]}`)
	if !ok {
		t.Fatal("ParseQuestions reported failure")
	}
	if req.ID != "q-1" {
		t.Errorf("id = %q, want q-1", req.ID)
	}
	if len(req.Questions) != 1 {
		t.Fatalf("questions = %d, want 1", len(req.Questions))
	}
	q := req.Questions[0]
	if q.Header != "Choice" {
		t.Errorf("header = %q, want the trimmed label", q.Header)
	}
	if !q.Multiple || !q.Custom {
		t.Errorf("multiple/custom = %v/%v, want both true", q.Multiple, q.Custom)
	}
	if len(q.Options) != 1 || q.Options[0].Description != "first" {
		t.Errorf("options = %+v, want the label and its description", q.Options)
	}
}

func TestParseQuestions_RejectsWhatItCannotPresent(t *testing.T) {
	for _, args := range []string{`{}`, `{"questions":[]}`, `{"questions":"nope"}`, `not json`} {
		if _, ok := ParseQuestions("q-1", args); ok {
			t.Errorf("ParseQuestions(%s) = ok, want failure", args)
		}
	}
}

func TestRawParameters_CarriesTheGuidanceCaps(t *testing.T) {
	var doc struct {
		Properties struct {
			Questions struct {
				MaxItems int `json:"maxItems"`
				Items    struct {
					Properties struct {
						Options struct {
							MaxItems int `json:"maxItems"`
						} `json:"options"`
					} `json:"properties"`
				} `json:"items"`
			} `json:"questions"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(new(QuestionTool).RawParameters(), &doc); err != nil {
		t.Fatalf("raw parameters are not valid JSON: %v", err)
	}
	if doc.Properties.Questions.MaxItems != MaxQuestionsPerCall {
		t.Errorf("questions maxItems = %d, want %d", doc.Properties.Questions.MaxItems, MaxQuestionsPerCall)
	}
	if got := doc.Properties.Questions.Items.Properties.Options.MaxItems; got != MaxOptionsPerQuestion {
		t.Errorf("options maxItems = %d, want %d", got, MaxOptionsPerQuestion)
	}
}

func TestParameterSchemasByNameTheCaps(t *testing.T) {
	// The provider-facing schema and the verbatim one are separate literals; a
	// test that reads both is what catches an edit applied to only one of them.
	description := new(QuestionTool).Parameters().Properties["questions"].Description
	if !strings.Contains(description, "at most 5") || !strings.Contains(description, "8 options") {
		t.Errorf("questions description = %q, want the caps named", description)
	}
	toolDescription := new(QuestionTool).Description()
	if !strings.Contains(toolDescription, "at most 5 questions") || !strings.Contains(toolDescription, "8 options") {
		t.Errorf("tool description = %q, want the caps named", toolDescription)
	}
}

func TestExceedsGuidanceCaps(t *testing.T) {
	answer := func(n int) question.Request {
		req := question.Request{ID: "q"}
		for i := 0; i < n; i++ {
			req.Questions = append(req.Questions, question.Question{Question: "q", Options: []question.Option{{Label: "A"}}})
		}
		return req
	}
	if ExceedsGuidanceCaps(answer(MaxQuestionsPerCall)) {
		t.Error("a call at the cap must not be reported")
	}
	if !ExceedsGuidanceCaps(answer(MaxQuestionsPerCall + 1)) {
		t.Error("too many questions must be reported")
	}

	wide := answer(1)
	wide.Questions[0].Options = make([]question.Option, MaxOptionsPerQuestion+1)
	if !ExceedsGuidanceCaps(wide) {
		t.Error("too many options must be reported")
	}
}

// headlessWaiter fails the test if the tool ever waits: a headless question has
// nobody to answer it, so waiting is exactly the bug this guards against.
type headlessWaiter struct{ t *testing.T }

func (w headlessWaiter) Wait(context.Context, string, string) ([]string, error) {
	w.t.Helper()
	w.t.Error("a headless question must not wait for an answer")
	return nil, nil
}

type answeringWaiter struct{ answers []string }

func (w answeringWaiter) Wait(context.Context, string, string) ([]string, error) {
	return w.answers, nil
}

func TestUnattendedQuestionResult_NamesTheDeliverableForBusinessUnits(t *testing.T) {
	out := UnattendedQuestionResult("bu")
	var got struct {
		Answered bool   `json:"answered"`
		Reason   string `json:"reason"`
		Guidance string `json:"guidance"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("result is not JSON: %v (%s)", err, out)
	}
	if got.Answered || got.Reason != "unattended" {
		t.Errorf("answered/reason = %v/%q, want false/unattended", got.Answered, got.Reason)
	}
	if !strings.Contains(got.Guidance, "business unit") || !strings.Contains(got.Guidance, "deliverable") {
		t.Errorf("guidance = %q, want the deliverable named", got.Guidance)
	}
}

func TestUnattendedQuestionResult_ScheduledRunKeepsItsInstruction(t *testing.T) {
	out := UnattendedQuestionResult("cron")
	if !strings.Contains(out, "No one is watching this run") {
		t.Errorf("result = %s, want the scheduled instruction", out)
	}
	if strings.Contains(out, "business unit") {
		t.Error("a scheduled run must not be told about a deliverable it does not have")
	}
}

func TestExecute_HeadlessReturnsResultWithoutWaiting(t *testing.T) {
	qt := NewQuestionTool(headlessWaiter{t: t})
	qt.SetHeadless(true)
	qt.SetSessionContext("bu:wf-1:task-1", "bu", "bu:task-1")

	out, err := qt.Execute(context.Background(), map[string]any{
		"questions": []any{map[string]any{"question": "which commit?"}},
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !strings.Contains(out, `"answered":false`) {
		t.Errorf("output = %q, want the structured unanswered result", out)
	}
}

func TestExecute_InteractiveChannelStillWaitsForTheAnswer(t *testing.T) {
	qt := NewQuestionTool(answeringWaiter{answers: []string{"A"}})
	qt.SetSessionContext("web:chat-1", "web", "chat-1")

	ctx := question.WithQuestionID(context.Background(), "q-1")
	out, err := qt.Execute(ctx, map[string]any{
		"questions": []any{map[string]any{"question": "pick one"}},
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !strings.Contains(out, `"A"`) {
		t.Errorf("output = %q, want the answer", out)
	}
}
