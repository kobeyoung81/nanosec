package tool

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// TestRead_UnderTheBudgetIsVerbatim is AC-28: 1 KiB, 60 KiB and 64 KiB come back
// whole, with neither a truncation marker nor a paging footer.
func TestRead_UnderTheBudgetIsVerbatim(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name string
		size int
	}{
		{"1 KiB", 1 << 10},
		{"60 KiB", 60 << 10},
		{"64 KiB", 64 << 10},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			// 64 bytes per line, so the 64 KiB case stays under 2000 lines.
			var b strings.Builder
			for b.Len() < c.size {
				b.WriteString(strings.Repeat("k", 63) + "\n")
			}
			src := b.String()
			writeFixture(t, dir, "size.txt", []byte(src))

			out := readFile(t, dir, "size.txt", nil)
			if out != src {
				t.Errorf("read returned %d bytes, want the file verbatim (%d)", len(out), len(src))
			}
			if strings.Contains(out, "[truncated]") {
				t.Error("a body that fits must not carry a truncation marker")
			}
			if strings.Contains(out, "[window:") || strings.Contains(out, "[end of file:") {
				t.Error("a file that fits in one window must not carry a paging footer")
			}
		})
	}
}

// TestRead_PagingIsNotTruncation is AC-30: a 200 KiB file pages, and joining
// the pages is the source byte for byte. A 48 KiB file reads in one call.
func TestRead_PagingIsNotTruncation(t *testing.T) {
	dir := t.TempDir()
	var b strings.Builder
	for i := 1; i <= 4000; i++ {
		fmt.Fprintf(&b, "line %05d %s\n", i, strings.Repeat("p", 40))
	}
	src := b.String()
	writeFixture(t, dir, "big.txt", []byte(src))

	var joined strings.Builder
	offset := 1
	for page := 0; page < 20; page++ {
		out := readFile(t, dir, "big.txt", map[string]any{"offset": offset})
		if strings.Contains(out, "[truncated]") {
			t.Fatalf("paged reads must not be marked truncated: %q", tailOf(out, 120))
		}
		// The body never carries a line that starts with '['. Everything from
		// the first such line on is the footer.
		body := out
		if idx := strings.Index(out, "\n["); idx >= 0 {
			body = out[:idx+1]
		}
		joined.WriteString(body)
		if !strings.Contains(out, "continue with offset=") {
			break
		}
		rest := out[strings.LastIndex(out, "continue with offset=")+len("continue with offset="):]
		if _, err := fmt.Sscanf(rest, "%d", &offset); err != nil {
			t.Fatalf("cannot parse the next offset from %q: %v", rest, err)
		}
	}
	if joined.String() != src {
		t.Errorf("the pages join to %d bytes, the source is %d", joined.Len(), len(src))
	}

	var small strings.Builder
	for i := 1; i <= 1500; i++ {
		fmt.Fprintf(&small, "line %04d %s\n", i, strings.Repeat("s", 22))
	}
	writeFixture(t, dir, "small.txt", []byte(small.String()))
	out := readFile(t, dir, "small.txt", nil)
	if out != small.String() {
		t.Errorf("a 48 KiB file should read in one call, got %d bytes", len(out))
	}
}

// TestRead_CRLFPagesJoinBack pins A-7's encoding rule: \r is line content, not
// a separator. Trimming it made paged reads of a CRLF file join to something
// that is not the source (AC-30/AC-32 compare byte for byte).
func TestRead_CRLFPagesJoinBack(t *testing.T) {
	dir := t.TempDir()
	var b strings.Builder
	for i := 1; i <= 3000; i++ {
		fmt.Fprintf(&b, "line %05d %s\r\n", i, strings.Repeat("w", 40))
	}
	src := b.String()
	writeFixture(t, dir, "crlf.txt", []byte(src))

	var joined strings.Builder
	offset := 1
	for page := 0; page < 20; page++ {
		out := readFile(t, dir, "crlf.txt", map[string]any{"offset": offset})
		body := out
		if idx := strings.Index(out, "\n["); idx >= 0 {
			body = out[:idx+1]
		}
		joined.WriteString(body)
		if !strings.Contains(out, "continue with offset=") {
			break
		}
		rest := out[strings.LastIndex(out, "continue with offset=")+len("continue with offset="):]
		if _, err := fmt.Sscanf(rest, "%d", &offset); err != nil {
			t.Fatalf("cannot parse the next offset from %q: %v", rest, err)
		}
	}
	if joined.String() != src {
		t.Errorf("the pages join to %d bytes, the source is %d (CRLF must survive)", joined.Len(), len(src))
	}
}

// TestRead_FooterSurvivesANearlyFullBody is AC-31's third case: a page whose
// body is close to the cap still carries its complete paging footer, so the
// caller can continue.
func TestRead_FooterSurvivesANearlyFullBody(t *testing.T) {
	dir := t.TempDir()
	var b strings.Builder
	for i := 1; i <= 2005; i++ {
		fmt.Fprintf(&b, "line %04d %s\n", i, strings.Repeat("q", 21))
	}
	writeFixture(t, dir, "near.txt", []byte(b.String()))

	out := readFile(t, dir, "near.txt", nil)
	if len(out) > defaultReadWindowBytes+1024 {
		t.Errorf("page is %d bytes, above body + footer reserve", len(out))
	}
	if !strings.Contains(out, "[window: lines 1-2000 of 2005") {
		t.Fatalf("the paging footer must survive, got: %q", tailOf(out, 200))
	}
	if !strings.Contains(out, "continue with offset=2001") {
		t.Errorf("the footer must give the continuation, got: %q", tailOf(out, 200))
	}
	if strings.Contains(out, "[truncated]") {
		t.Error("a continuable page is not a truncation")
	}
	if !utf8.ValidString(out) {
		t.Error("the page must be valid UTF-8")
	}
}

// TestRead_LongLineInlineMarkerReportsBytes is AC-31's single-line case at the
// read tool: the body stops on a character boundary and the marker's two
// numbers are the returned bytes and the file size.
func TestRead_LongLineInlineMarkerReportsBytes(t *testing.T) {
	dir := t.TempDir()
	src := strings.Repeat("字", 90_000) // 270 KB in one line, no newline
	writeFixture(t, dir, "one-line.txt", []byte(src))

	out := readFile(t, dir, "one-line.txt", nil)
	if len(out) > defaultReadWindowBytes+1024 {
		t.Errorf("page is %d bytes, above the budget", len(out))
	}
	marker := out[strings.LastIndex(out, "[truncated]"):]
	var returned, total int
	if _, err := fmt.Sscanf(marker, "[truncated] 行内截断；已返回 %d / 总 %d 字节", &returned, &total); err != nil {
		t.Fatalf("cannot parse %q: %v", marker, err)
	}
	if total != len(src) {
		t.Errorf("marker total is %d, the file is %d bytes", total, len(src))
	}
	if returned <= 0 || returned > len(src) {
		t.Errorf("marker returned is %d", returned)
	}
	if want := fmt.Sprintf("已省略 %d 字节", len(src)-returned); !strings.Contains(marker, want) {
		t.Errorf("the marker must name the omitted bytes (%s), got %q", want, marker)
	}
	body := out[:strings.LastIndex(out, "[truncated]")]
	body = strings.TrimRight(body, "\n")
	if !utf8.ValidString(body) {
		t.Error("the body must not split a UTF-8 character")
	}
	if !strings.HasPrefix(src, body) {
		t.Error("the body must be the file's prefix")
	}
}

// TestShellTool_TimeoutKeepsWhatItPrinted is FR-5: a timeout names the limit,
// says the command was terminated, keeps the output produced before the kill,
// and hands back a path to the full text.
func TestShellTool_TimeoutKeepsWhatItPrinted(t *testing.T) {
	dir := t.TempDir()
	st := NewShellTool(Runtime{Timeout: 300 * time.Millisecond, Capture: CaptureConfig{Dir: dir}})
	out, err := st.Execute(context.Background(), map[string]any{
		"command": "echo before; sleep 10; echo after",
	})
	if err == nil {
		t.Fatal("a command past its limit must not report success")
	}
	if !strings.Contains(out, "before") {
		t.Errorf("the output produced before the kill must survive, got %q", out)
	}
	if strings.Contains(out, "after") {
		t.Errorf("the terminated command must not print its tail, got %q", out)
	}
	// The limit reads in whole seconds rounded up, so a 300 ms test limit is
	// "1s" — a sub-second limit must not claim "0s" (reviewer's N5).
	for _, want := range []string{"[timeout]", "1s", "已终止", "全文："} {
		if !strings.Contains(out, want) {
			t.Errorf("timeout result is missing %q: %q", want, out)
		}
	}
	path := out[strings.Index(out, "全文：")+len("全文："):]
	path = strings.TrimSpace(path)
	if data, err := os.ReadFile(path); err != nil || !strings.Contains(string(data), "before") {
		t.Errorf("the full text at %s must hold the partial output (%v)", path, err)
	}
	if !strings.HasPrefix(path, dir) {
		t.Errorf("the full text lives at %s, want it under %s", path, dir)
	}

	// A later command in the same tool is unaffected.
	next, err := st.Execute(context.Background(), map[string]any{"command": "echo next"})
	if err != nil || !strings.Contains(next, "next") || strings.Contains(next, "[timeout]") {
		t.Errorf("a command after a timeout must just run, got %q / %v", next, err)
	}
}

// TestShellTool_FailedCommandKeepsItsOutput pins the other half of the same
// rule: a non-zero exit hands back stdout instead of discarding it.
func TestShellTool_FailedCommandKeepsItsOutput(t *testing.T) {
	st := NewShellTool(Runtime{Timeout: 5 * time.Second, Capture: CaptureConfig{Dir: t.TempDir()}})
	out, err := st.Execute(context.Background(), map[string]any{
		"command": "echo partial; exit 3",
	})
	if err == nil {
		t.Fatal("exit 3 must report an error")
	}
	if !strings.Contains(out, "partial") {
		t.Errorf("stdout of a failed command must survive, got %q", out)
	}
}

// TestShellTool_TimeoutMarkerIsNotInASuccessfulRun pins the negative: a command
// that finishes inside the limit carries no timeout marker.
func TestShellTool_TimeoutMarkerIsNotInASuccessfulRun(t *testing.T) {
	st := NewShellTool(Runtime{Timeout: 5 * time.Second, Capture: CaptureConfig{Dir: t.TempDir()}})
	out, err := st.Execute(context.Background(), map[string]any{"command": "echo ok"})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if strings.Contains(out, "[timeout]") || strings.Contains(out, "[truncated]") {
		t.Errorf("a short successful command carries no marker, got %q", out)
	}
}

// TestCaptureDefaultDirIsTheAgentsOwn guards FR-8's placement rule at the
// package level: the caller passes the agent home, and the capture creates the
// directory under it (main.go passes <agent home>/.nanosec/tool-output).
func TestCaptureDefaultDirIsTheAgentsOwn(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".nanosec", "tool-output")
	cap, err := NewCapture(CaptureConfig{Dir: dir, BodyCap: 1024})
	if err != nil {
		t.Fatalf("new capture: %v", err)
	}
	if _, err := cap.Write([]byte("x\n")); err != nil {
		t.Fatalf("write: %v", err)
	}
	_, path, _, _ := cap.Finish()
	if !strings.HasPrefix(path, home) {
		t.Errorf("the full text %s is outside the agent home %s", path, home)
	}
}
