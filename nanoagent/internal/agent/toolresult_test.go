package agent

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/kobeyoung81/nanosec/nanoagent/internal/tool"
)

// TestCapToolResult_ReservesRoomForTheMarker is A-18 at the loop level: the
// body budget is not the whole result, so a result one reserve above the budget
// survives untouched and only a larger one is cut.
func TestCapToolResult_ReservesRoomForTheMarker(t *testing.T) {
	const body = 64
	// The reserve is asserted as a literal: using the constant on both sides
	// would keep the test green if the constant itself drifted (reviewer's N3).
	if toolResultFooterReserve < 1024 {
		t.Fatalf("footer reserve is %d, want at least 1024", toolResultFooterReserve)
	}
	dir := t.TempDir()
	capture := tool.CaptureConfig{Dir: dir}

	fits := strings.Repeat("a", body+1024)
	if got := capToolResult(fits, body, capture); got != fits {
		t.Errorf("a result inside body+reserve was cut: %d bytes", len(got))
	}

	long := strings.Repeat("b", body+1024+50)
	got := capToolResult(long, body, capture)
	if !strings.Contains(got, "[truncated] 已省略 50 / 总 ") {
		t.Errorf("expected the closed-set marker, got tail %q", got[len(got)-120:])
	}
	if strings.Contains(got, "[...truncated") {
		t.Errorf("the old character marker must be gone: %q", got[len(got)-120:])
	}
	// The cut text is saved and named, so the rest is reachable.
	line := got[strings.LastIndex(got, "全文："):]
	path := strings.TrimSpace(line[len("全文："):])
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read the saved text at %q: %v", path, err)
	}
	if string(data) != long {
		t.Errorf("the saved text is %d bytes, want the whole %d", len(data), len(long))
	}

	// No budget means no cap.
	if got := capToolResult(long, 0, capture); got != long {
		t.Error("a zero budget must leave the result alone")
	}
}

// TestCapToolResult_WithoutADirectoryStillSaysSo pins the degraded path: when
// nothing can be saved, the marker still reports the amount and says the full
// text was not kept, instead of pointing at a path that does not exist.
func TestCapToolResult_WithoutADirectoryStillSaysSo(t *testing.T) {
	long := strings.Repeat("c", 4096)
	got := capToolResult(long, 64, tool.CaptureConfig{})
	if !strings.Contains(got, "[truncated] 已省略 ") || !strings.Contains(got, "未保存全文") {
		t.Errorf("expected a marker that admits nothing was saved, got tail %q", got[len(got)-120:])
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
