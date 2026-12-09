package service

import (
	"errors"
	"reflect"
	"testing"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
)

// decls is the shape every template uses: one required string plus one optional
// enum. The table below walks each rule once.
func decls() []spec.Parameter {
	return []spec.Parameter{
		{ID: "goal", Type: "string", Required: true},
		{ID: "priority", Type: "string", Required: false, Default: "normal", Enum: []any{"low", "normal", "high"}},
		{ID: "count", Type: "number", Required: false},
		{ID: "dry_run", Type: "boolean", Required: false},
	}
}

func TestValidateAgainst_Rules(t *testing.T) {
	cases := []struct {
		name string
		in   map[string]any
		want map[string]any
		err  bool
	}{
		{
			name: "required supplied, default filled",
			in:   map[string]any{"goal": "ship it"},
			want: map[string]any{"goal": "ship it", "priority": "normal"},
		},
		{
			name: "missing required",
			in:   map[string]any{},
			err:  true,
		},
		{
			name: "empty string is not a value",
			in:   map[string]any{"goal": ""},
			err:  true,
		},
		{
			name: "unknown parameter",
			in:   map[string]any{"goal": "x", "colour": "red"},
			err:  true,
		},
		{
			name: "enum miss",
			in:   map[string]any{"goal": "x", "priority": "urgent"},
			err:  true,
		},
		{
			name: "enum hit",
			in:   map[string]any{"goal": "x", "priority": "high"},
			want: map[string]any{"goal": "x", "priority": "high"},
		},
		{
			name: "wrong type",
			in:   map[string]any{"goal": 7},
			err:  true,
		},
		{
			name: "number accepted",
			in:   map[string]any{"goal": "x", "count": float64(3)},
			want: map[string]any{"goal": "x", "priority": "normal", "count": float64(3)},
		},
		{
			name: "boolean accepted",
			in:   map[string]any{"goal": "x", "dry_run": true},
			want: map[string]any{"goal": "x", "priority": "normal", "dry_run": true},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := validateAgainst(decls(), tc.in)
			if tc.err {
				if err == nil || !errors.Is(err, ErrBadParameter) {
					t.Fatalf("want ErrBadParameter, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

// TestValidateAgainst_NoDeclarationsIsNotAnError pins the empty-unit case: a
// definition that declares no parameters accepts an empty map and rejects a
// supplied one.
func TestValidateAgainst_NoDeclarationsIsNotAnError(t *testing.T) {
	got, err := validateAgainst(nil, map[string]any{})
	if err != nil || len(got) != 0 {
		t.Fatalf("empty declarations: got %v, %v", got, err)
	}
	if _, err := validateAgainst(nil, map[string]any{"x": "1"}); !errors.Is(err, ErrBadParameter) {
		t.Fatalf("want ErrBadParameter for an undeclared value, got %v", err)
	}
}
