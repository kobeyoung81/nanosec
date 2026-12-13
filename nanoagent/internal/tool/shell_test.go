package tool

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestShellTool_BoundsHugeOutput pins the memory guard and the truncation
// contract: a command that prints a lot comes back as a bounded prefix, a
// marker naming how many lines were omitted, and a path to the full text that
// is that same prefix continued (FR-7, FR-8).
func TestShellTool_BoundsHugeOutput(t *testing.T) {
	dir := t.TempDir()
	st := NewShellTool(Runtime{
		Timeout: 30 * time.Second,
		Capture: CaptureConfig{Dir: dir, BodyCap: 64 << 10},
	})
	out, err := st.Execute(context.Background(), map[string]any{
		"command": "yes abcdefghij | head -n 20000",
	})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if len(out) > (64<<10)+1024 {
		t.Errorf("output is %d bytes — not bounded", len(out))
	}
	if !strings.HasPrefix(out, "abcdefghij") {
		t.Errorf("the head should be kept, got: %q", out[:min(40, len(out))])
	}
	if !strings.Contains(out, "[truncated] 已省略 ") || !strings.Contains(out, "总 20000 行") {
		t.Fatalf("expected a line-count marker, got: %q", tailOf(out, 200))
	}
	marker := out[strings.LastIndex(out, "[truncated]"):]
	var omitted, total int
	if _, err := fmt.Sscanf(marker, "[truncated] 已省略 %d / 总 %d 行", &omitted, &total); err != nil {
		t.Fatalf("cannot parse the marker %q: %v", marker, err)
	}
	body := out[:strings.LastIndex(out, "[truncated]")]
	if got := strings.Count(body, "\n") + omitted; got != total {
		t.Errorf("body lines (%d) + omitted (%d) = %d, want %d", strings.Count(body, "\n"), omitted, got, total)
	}
	full := strings.TrimSpace(marker[strings.Index(marker, "全文：")+len("全文："):])
	data, err := os.ReadFile(full)
	if err != nil {
		t.Fatalf("read the full text at %s: %v", full, err)
	}
	if !strings.HasPrefix(string(data), body) {
		t.Error("the body must be a prefix of the saved full text")
	}
	if lines := strings.Count(string(data), "\n"); lines != total {
		t.Errorf("the full text has %d lines, the marker says %d", lines, total)
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// TestDefaultDenyPatterns_BlocksSharedspaceRemoval pins the split the guard
// introduced: an rm of the shared workspace is refused by the guard (with its
// own marker), while the non-rm spellings stay in the denylist — they are out
// of this batch's scope and keep their existing refusal.
func TestDefaultDenyPatterns_BlocksSharedspaceRemoval(t *testing.T) {
	ws := t.TempDir()
	guard := NewGuard(ws, filepath.Join(ws, "sharedspace"))
	removals := []string{
		"rm -rf sharedspace",
		"rm -rf ~/sharedspace",
		"rm -rf /root/.nanosec/sharedspace",
	}
	for _, cmd := range removals {
		f, blocked := guard.Check(cmd)
		if !blocked {
			t.Errorf("the guard should refuse %q", cmd)
			continue
		}
		if f.Marker == "" {
			t.Errorf("the refusal of %q must carry a marker, got %+v", cmd, f)
		}
	}

	cases := []string{
		"rmdir sharedspace",
		"unlink sharedspace",
		"mv sharedspace /tmp",
	}
	for _, cmd := range cases {
		blocked := false
		for _, dp := range defaultDenyPatterns {
			if dp.Pattern.MatchString(cmd) {
				blocked = true
				break
			}
		}
		if !blocked {
			t.Errorf("expected command to be blocked by deny patterns: %q", cmd)
		}
	}
}

// TestDefaultDenyPatterns_FormatIsNotAFalsePositive pins the boundary of the
// disk-format pattern: a display flag that merely contains the word (--format=,
// --pretty=format:) is a normal read-only invocation, while a real format
// command word is still blocked.
func TestDefaultDenyPatterns_FormatIsNotAFalsePositive(t *testing.T) {
	allowed := []string{
		"git log --format=%h",
		"git log --pretty=format:'%h %s'",
		"git for-each-ref --format='%(refname)'",
		"go test -run TestFormat ./...",
	}
	for _, cmd := range allowed {
		for _, dp := range defaultDenyPatterns {
			if dp.Pattern.MatchString(cmd) {
				t.Errorf("command should not be blocked by %q: %q", dp.Name, cmd)
			}
		}
	}

	blocked := []string{
		"format C:",
		"mkfs /dev/sda1",
		"mkfs.ext4 /dev/sda1",
		"diskpart",
		"sudo format C:",
		`bash -c "format C:"`,
		// Residual (pre-existing) false positive: the word standing alone as an
		// argument is indistinguishable from a command word here. readonly_bash
		// has no denylist, so a search for the literal still has a route.
		"grep -rn format .",
	}
	for _, cmd := range blocked {
		matched := false
		for _, dp := range defaultDenyPatterns {
			if dp.Pattern.MatchString(cmd) {
				matched = true
				break
			}
		}
		if !matched {
			t.Errorf("expected command to be blocked by deny patterns: %q", cmd)
		}
	}
}

func TestDefaultDenyPatterns_AllowsLegitCommands(t *testing.T) {
	cases := []string{
		"ls -la",
		"cat file.txt",
		"mkdir -p project/sharedspace-cache",
		"cp -r sharedspace notes.md",
	}
	for _, cmd := range cases {
		for _, dp := range defaultDenyPatterns {
			if dp.Pattern.MatchString(cmd) {
				t.Errorf("command should not be blocked by %q: %q", dp.Name, cmd)
			}
		}
	}
}
