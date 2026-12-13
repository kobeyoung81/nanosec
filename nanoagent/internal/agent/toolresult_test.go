package agent

import (
	"errors"
	"strings"
	"testing"
)

// TestCapToolResult_ReservesRoomForTheMarker is A-18 at the loop level: the
// body budget is not the whole result, so a result one reserve above the budget
// survives untouched and only a larger one is cut.
func TestCapToolResult_ReservesRoomForTheMarker(t *testing.T) {
	const body = 64
	fits := strings.Repeat("a", body+toolResultFooterReserve)
	if got := capToolResult(fits, body); got != fits {
		t.Errorf("a result inside body+reserve was cut: %d bytes", len(got))
	}

	long := strings.Repeat("b", body+toolResultFooterReserve+50)
	got := capToolResult(long, body)
	if !strings.Contains(got, "[...truncated 50 characters]") {
		t.Errorf("expected the truncation note, got tail %q", got[len(got)-60:])
	}
	if want := body + toolResultFooterReserve + len("\n\n[...truncated 50 characters]"); len(got) != want {
		t.Errorf("result is %d bytes, want %d", len(got), want)
	}

	// No budget means no cap.
	if got := capToolResult(long, 0); got != long {
		t.Error("a zero budget must leave the result alone")
	}
}

// TestToolResultForError_KeepsWhatTheToolSaid is FR-5/AC-24: a failed call keeps
// its output and appends the error, and only a silent failure becomes "Error:".
func TestToolResultForError_KeepsWhatTheToolSaid(t *testing.T) {
	err := errors.New("command timed out after 3m0s")

	got := toolResultForError("before\n[timeout] 已终止\n", err)
	if !strings.Contains(got, "before") || !strings.Contains(got, "[timeout] 已终止") {
		t.Errorf("the output must survive, got %q", got)
	}
	if !strings.Contains(got, "[exit: command timed out after 3m0s]") {
		t.Errorf("the error must be appended, got %q", got)
	}

	if got := toolResultForError("", err); got != "Error: command timed out after 3m0s" {
		t.Errorf("a silent failure keeps the Error: form, got %q", got)
	}
	if got := toolResultForError("   \n", err); !strings.HasPrefix(got, "Error: ") {
		t.Errorf("whitespace is not output, got %q", got)
	}
	if got := toolResultForError("ok", nil); got != "ok" {
		t.Errorf("a successful call is unchanged, got %q", got)
	}
}
