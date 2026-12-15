package todo

import (
	"errors"
	"testing"
)

func TestRequiredFields(t *testing.T) {
	cases := []struct {
		a    Action
		want []Field
	}{
		{ActionDefer, []Field{FieldReason, FieldReviewCondition}},
		{ActionDecline, []Field{FieldReason}},
		{ActionReopen, []Field{FieldReason}},
		{ActionClose, []Field{FieldReason}},
		{ActionBatchAdd, []Field{FieldBatch}},
		{ActionReturn, []Field{FieldReason}},
		{ActionTransfer, []Field{FieldReason, FieldUnit}},
		{ActionMerge, []Field{FieldTarget}},
		{ActionCandidate, []Field{FieldTarget}},
		{ActionSuggest, []Field{FieldEvidence}},
		{ActionSchedule, nil},
	}
	for _, c := range cases {
		got := RequiredFields(c.a)
		if len(got) != len(c.want) {
			t.Fatalf("%s wants %v, got %v", c.a, c.want, got)
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Fatalf("%s field %d = %s, want %s", c.a, i, got[i], c.want[i])
			}
		}
	}
}

func TestValidate_NamesTheFirstMissingField(t *testing.T) {
	cases := []struct {
		name  string
		a     Action
		in    Input
		field Field
		code  error
	}{
		{"defer without reason", ActionDefer, Input{ReviewCondition: "when Q3 budget lands"}, FieldReason, ErrReasonRequired},
		{"defer without condition", ActionDefer, Input{Reason: "not now"}, FieldReviewCondition, ErrReasonRequired},
		{"decline blank", ActionDecline, Input{Reason: "   "}, FieldReason, ErrReasonRequired},
		{"close blank", ActionClose, Input{Reason: "   "}, FieldReason, ErrReasonRequired},
		{"batch_add blank", ActionBatchAdd, Input{}, FieldBatch, ErrFieldRequired},
		{"merge without target", ActionMerge, Input{}, FieldTarget, ErrFieldRequired},
		{"transfer without unit", ActionTransfer, Input{Reason: "wrong team"}, FieldUnit, ErrFieldRequired},
		{"suggest without evidence", ActionSuggest, Input{Rationale: "dup"}, FieldEvidence, ErrFieldRequired},
		{"schedule is free", ActionSchedule, Input{}, "", nil},
	}
	for _, c := range cases {
		field, err := Validate(c.a, c.in)
		if c.code == nil {
			if err != nil {
				t.Fatalf("%s: unexpected %v", c.name, err)
			}
			continue
		}
		if !errors.Is(err, c.code) || field != c.field {
			t.Fatalf("%s: (%s,%v), want (%s,%v)", c.name, field, err, c.field, c.code)
		}
	}
	if _, err := Validate(ActionSuggest, Input{Evidence: []Evidence{{Ref: "  "}, {Ref: "https://x"}}}); err != nil {
		t.Fatalf("one real evidence must pass: %v", err)
	}
}
