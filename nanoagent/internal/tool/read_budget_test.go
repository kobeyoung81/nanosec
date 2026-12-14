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

// readFileWithCap reads through a tool carrying the agent's body budget, the way
// main.go wires it (window 64 KiB, body cap = max_tool_result_chars).
func readFileWithCap(t *testing.T, dir, name string, bodyCap int, params map[string]any) string {
	t.Helper()
	tool := &ReadFileTool{Workspace: dir, MaxBytes: 64 << 10, BodyCap: bodyCap}
	p := map[string]any{"path": name}
	for k, v := range params {
		p[k] = v
	}
	out, err := tool.Execute(context.Background(), p)
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return out
}

// TestRead_BodyBudgetBoundsThePage is the reviewer's round-5 blocker: with
// max_tool_result_chars = 16 000 the read tool still delivered a 64 KiB page, so
// the loop's safety net cut the read's own footer off and replaced a page (or an
// inline-truncation marker) with a byte count that names neither. The delivered
// page must fit inside bodyCap + the 1 KiB reserve.
func TestRead_BodyBudgetBoundsThePage(t *testing.T) {
	const bodyCap = 16000
	dir := t.TempDir()

	// Single line, 204 800 bytes: the inline cut must report the file's own size.
	oneLine := strings.Repeat("字", 204800/3)
	writeFixture(t, dir, "oneline.txt", []byte(oneLine+strings.Repeat("x", 204800-len(oneLine))))

	out := readFileWithCap(t, dir, "oneline.txt", bodyCap, nil)
	if len(out) > bodyCap+1024 {
		t.Errorf("delivered %d bytes, above bodyCap+1 KiB (%d)", len(out), bodyCap+1024)
	}
	if !strings.Contains(out, "[truncated] 行内截断") {
		t.Fatalf("expected the inline marker, got %q", tailOf(out, 200))
	}
	var returned, total int
	marker := out[strings.LastIndex(out, "[truncated]"):]
	if _, err := fmt.Sscanf(marker, "[truncated] 行内截断；已返回 %d / 总 %d 字节", &returned, &total); err != nil {
		t.Fatalf("cannot parse %q: %v", marker, err)
	}
	if total != 204800 {
		t.Errorf("the marker must report the file's size (204800), got %d", total)
	}
	if returned > bodyCap {
		t.Errorf("returned %d bytes of body, above the %d budget", returned, bodyCap)
	}
	if want := fmt.Sprintf("已省略 %d 字节", 204800-returned); !strings.Contains(marker, want) {
		t.Errorf("the marker must name the omitted bytes (%s), got %q", want, marker)
	}

	// 2 200 lines: a page, not a truncation, and the pages join back exactly.
	var b strings.Builder
	for i := 1; i <= 2200; i++ {
		fmt.Fprintf(&b, "line %04d %s\n", i, strings.Repeat("m", 36))
	}
	src := b.String()
	writeFixture(t, dir, "manylines.txt", []byte(src))

	first := readFileWithCap(t, dir, "manylines.txt", bodyCap, nil)
	if len(first) > bodyCap+1024 {
		t.Errorf("first page is %d bytes, above bodyCap+1 KiB", len(first))
	}
	if strings.Contains(first, "[truncated]") {
		t.Errorf("a page that can continue is not a truncation: %q", tailOf(first, 160))
	}
	if !strings.Contains(first, "[window: lines 1-") || !strings.Contains(first, "continue with offset=") {
		t.Fatalf("the paging footer must survive, got %q", tailOf(first, 200))
	}

	var joined strings.Builder
	offset := 1
	for page := 0; page < 60; page++ {
		out := readFileWithCap(t, dir, "manylines.txt", bodyCap, map[string]any{"offset": offset})
		if len(out) > bodyCap+1024 {
			t.Fatalf("page at offset %d is %d bytes, above bodyCap+1 KiB", offset, len(out))
		}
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
}

// TestRead_DefaultBudgetsDoNotRegress keeps the 64 KiB configuration exactly as
// it was: a 64 KiB file reads verbatim, and a bigger one pages without a marker.
func TestRead_DefaultBudgetsDoNotRegress(t *testing.T) {
	dir := t.TempDir()
	verbatim := strings.Repeat("v", 63) + "\n"
	for strings.Count(verbatim, "\n") < (64<<10)/64 {
		verbatim += strings.Repeat("v", 63) + "\n"
	}
	writeFixture(t, dir, "at-cap.txt", []byte(verbatim))
	if out := readFileWithCap(t, dir, "at-cap.txt", 64<<10, nil); out != verbatim {
		t.Errorf("a 64 KiB file must read verbatim, got %d bytes", len(out))
	}

	big := strings.Repeat("b", 63) + "\n"
	for strings.Count(big, "\n") < 4000 {
		big += strings.Repeat("b", 63) + "\n"
	}
	writeFixture(t, dir, "big.txt", []byte(big))
	out := readFileWithCap(t, dir, "big.txt", 64<<10, nil)
	if strings.Contains(out, "[truncated]") {
		t.Errorf("a continuable page is not a truncation: %q", tailOf(out, 160))
	}
	if !strings.Contains(out, "continue with offset=") {
		t.Errorf("the paging footer must survive at the default budget, got %q", tailOf(out, 160))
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
