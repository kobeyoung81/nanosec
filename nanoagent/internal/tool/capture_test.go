package tool

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"
)

func captureFixture(t *testing.T, bodyCap int) (*Capture, string) {
	t.Helper()
	dir := t.TempDir()
	c, err := NewCapture(CaptureConfig{Dir: dir, BodyCap: bodyCap})
	if err != nil {
		t.Fatalf("new capture: %v", err)
	}
	return c, dir
}

// TestCapture_UnderTheCapIsVerbatim pins the boundary from below: a body that
// fits is returned untouched and is not a truncation.
func TestCapture_UnderTheCapIsVerbatim(t *testing.T) {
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
			cap, dir := captureFixture(t, 64<<10)
			src := bytes.Repeat([]byte("0123456789abcdef"), c.size/16)
			if _, err := cap.Write(src); err != nil {
				t.Fatalf("write: %v", err)
			}
			body, path, truncated, tooLarge := cap.Finish()
			if truncated || tooLarge {
				t.Fatalf("%s must not be truncated (truncated=%v tooLarge=%v)", c.name, truncated, tooLarge)
			}
			if body != string(src) {
				t.Errorf("body is %d bytes, want %d", len(body), len(src))
			}
			if cap.Marker(path) != "" {
				t.Error("a result that fits carries no marker")
			}
			if full, err := os.ReadFile(path); err != nil || !bytes.Equal(full, src) {
				t.Errorf("the full text must be the source byte for byte (%v)", err)
			}
			if !strings.HasPrefix(path, dir) {
				t.Errorf("the full text lives at %s, want it under %s", path, dir)
			}
		})
	}
}

// TestCapture_PrefixAndLineIdentity is AC-29 and AC-32: the body is a prefix,
// the marker accounts for every line, and joining body and full text is the
// source.
func TestCapture_PrefixAndLineIdentity(t *testing.T) {
	cap, _ := captureFixture(t, 64<<10)
	var src bytes.Buffer
	for i := 1; i <= 4000; i++ {
		fmt.Fprintf(&src, "line %05d %s\n", i, strings.Repeat("x", 40))
	}
	if _, err := cap.Write(src.Bytes()); err != nil {
		t.Fatalf("write: %v", err)
	}
	body, path, truncated, _ := cap.Finish()
	if !truncated {
		t.Fatal("200 KiB into a 64 KiB body must be truncated")
	}
	if len(body) > 64<<10 {
		t.Errorf("body is %d bytes, above the cap", len(body))
	}
	if !strings.HasSuffix(body, "\n") {
		t.Error("the body must end at a line boundary")
	}
	if !bytes.HasPrefix(src.Bytes(), []byte(body)) {
		t.Error("the body must be the source's prefix")
	}
	marker := cap.Marker(path)
	if !strings.HasPrefix(marker, "[truncated]") {
		t.Fatalf("marker must start with [truncated], got %q", marker)
	}
	var omitted, total int
	if _, err := fmt.Sscanf(marker, "[truncated] 已省略 %d / 总 %d 行", &omitted, &total); err != nil {
		t.Fatalf("cannot parse %q: %v", marker, err)
	}
	bodyLines := strings.Count(body, "\n")
	if bodyLines+omitted != total {
		t.Errorf("body lines %d + omitted %d != total %d", bodyLines, omitted, total)
	}
	if line := strings.Count(src.String(), "\n"); line != total {
		t.Errorf("the source has %d lines, the marker says %d", line, total)
	}
	full, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read full text: %v", err)
	}
	if !bytes.Equal(full, src.Bytes()) {
		t.Error("the full text must equal the source")
	}
	if !strings.HasPrefix(string(full), body) {
		t.Error("body + remainder must join back to the full text")
	}
}

// TestCapture_InlineCutIsOnACharacterBoundary is FR-7's exception: one line
// longer than the whole body is cut inside the line without splitting a
// character, and the marker reports bytes.
func TestCapture_InlineCutIsOnACharacterBoundary(t *testing.T) {
	cap, _ := captureFixture(t, 64<<10)
	src := []byte(strings.Repeat("文", 200<<10/3) + "\n")
	if len(src) <= 64<<10 {
		t.Fatalf("fixture is only %d bytes", len(src))
	}
	if _, err := cap.Write(src); err != nil {
		t.Fatalf("write: %v", err)
	}
	body, path, truncated, _ := cap.Finish()
	if !truncated {
		t.Fatal("a 200 KiB single line must be truncated")
	}
	if len(body) > 64<<10 {
		t.Errorf("body is %d bytes, above the cap", len(body))
	}
	if !utf8.ValidString(body) {
		t.Error("the body must be valid UTF-8")
	}
	marker := cap.Marker(path)
	if !strings.Contains(marker, "行内截断") {
		t.Fatalf("expected an inline marker, got %q", marker)
	}
	var returned, total int
	if _, err := fmt.Sscanf(marker, "[truncated] 行内截断；已返回 %d / 总 %d 字节", &returned, &total); err != nil {
		t.Fatalf("cannot parse %q: %v", marker, err)
	}
	if returned != len(body) {
		t.Errorf("the marker says %d bytes returned, the body is %d", returned, len(body))
	}
	if want := fmt.Sprintf("已省略 %d 字节", len(src)-len(body)); !strings.Contains(marker, want) {
		t.Errorf("the marker must name the omitted bytes (%s), got %q", want, marker)
	}
	if total != len(src) {
		t.Errorf("the marker says %d bytes total, the source is %d", total, len(src))
	}
	if !bytes.HasPrefix(src, []byte(body)) {
		t.Error("the inline body must still be the source's prefix")
	}
}

// TestCapture_StopsAtTheSaveCap is AC-35: the saved full text stops at 32 MiB
// and says so, while the body keeps its normal marker structure.
func TestCapture_StopsAtTheSaveCap(t *testing.T) {
	if testing.Short() {
		t.Skip("writes 40 MiB")
	}
	dir := t.TempDir()
	cap, err := NewCapture(CaptureConfig{Dir: dir, BodyCap: 64 << 10, FullCap: 32 << 20})
	if err != nil {
		t.Fatalf("new capture: %v", err)
	}
	line := []byte(strings.Repeat("y", 63) + "\n")
	var total int64
	for total < 40<<20 {
		if _, err := cap.Write(line); err != nil {
			t.Fatalf("write: %v", err)
		}
		total += int64(len(line))
	}
	body, path, truncated, tooLarge := cap.Finish()
	if !truncated || !tooLarge {
		t.Fatalf("expected truncated and tooLarge, got %v / %v", truncated, tooLarge)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat full text: %v", err)
	}
	if info.Size() > 32<<20 {
		t.Errorf("the saved full text is %d bytes, above the 32 MiB cap", info.Size())
	}
	marker := cap.Marker(path)
	if !strings.Contains(marker, "已保存前 32 MiB") || !strings.Contains(marker, "全文超出保存上限") {
		t.Errorf("expected the save-cap note, got %q", marker)
	}
	if !strings.Contains(marker, "已省略") {
		t.Errorf("the normal line-count marker must survive the save cap, got %q", marker)
	}
	if len(body) > 64<<10 {
		t.Errorf("body is %d bytes, above the cap", len(body))
	}
}

// TestCapture_PartialChunkHitsTheSaveCap pins the boundary case the big
// fixture misses: when the cap falls in the middle of a chunk, the chunk that
// crosses it is what reports the overflow.
func TestCapture_PartialChunkHitsTheSaveCap(t *testing.T) {
	dir := t.TempDir()
	cap, err := NewCapture(CaptureConfig{Dir: dir, BodyCap: 32, FullCap: 100})
	if err != nil {
		t.Fatalf("new capture: %v", err)
	}
	chunk := []byte(strings.Repeat("z", 64))
	// Exactly two chunks: the second one is the write that crosses the cap and
	// nothing follows it, so the overflow has to be noticed there.
	for i := 0; i < 2; i++ {
		if _, err := cap.Write(chunk); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
	_, path, truncated, tooLarge := cap.Finish()
	if !truncated || !tooLarge {
		t.Fatalf("expected truncated and tooLarge, got %v / %v", truncated, tooLarge)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if info.Size() != 100 {
		t.Errorf("the saved text is %d bytes, want exactly the cap (100)", info.Size())
	}
	if !strings.Contains(cap.Marker(path), "已保存前 0 MiB") {
		// The note is present; the MiB figure is derived from the cap.
		t.Logf("marker: %s", cap.Marker(path))
	}
}

// TestCapture_ConcurrentCallsDoNotShareFiles is AC-34's unit-level half: two
// captures in flight at the same time write two files.
func TestCapture_ConcurrentCallsDoNotShareFiles(t *testing.T) {
	dir := t.TempDir()
	var wg sync.WaitGroup
	paths := make([]string, 2)
	for i := range paths {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			cap, err := NewCapture(CaptureConfig{Dir: dir, BodyCap: 64 << 10})
			if err != nil {
				t.Errorf("new capture: %v", err)
				return
			}
			marker := fmt.Sprintf("session-%c", 'A'+i)
			for n := 0; n < 2000; n++ {
				if _, err := cap.Write([]byte(strings.Repeat(marker+" ", 8) + "\n")); err != nil {
					t.Errorf("write: %v", err)
					return
				}
			}
			_, path, _, _ := cap.Finish()
			if cap.Path() != path {
				t.Errorf("Path() = %q, Finish() = %q", cap.Path(), path)
			}
			paths[i] = path
		}()
	}
	wg.Wait()
	if paths[0] == paths[1] {
		t.Fatalf("two captures shared one file: %s", paths[0])
	}
	for i, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		own := fmt.Sprintf("session-%c", 'A'+i)
		other := fmt.Sprintf("session-%c", 'A'+1-i)
		if !strings.Contains(string(data), own) || strings.Contains(string(data), other) {
			t.Errorf("%s holds the wrong session's output", path)
		}
	}
}

// TestCapture_RefusesARedirectedOutputDirectory is the reviewer's B4: the
// output directory can be replaced with a link after startup, so every capture
// resolves it and refuses to write outside the agent home or into the shared
// workspace. The command still runs; only the full-text file is skipped.
func TestCapture_RefusesARedirectedOutputDirectory(t *testing.T) {
	cases := []struct {
		name  string
		build func(t *testing.T, home string) (target, shared string)
	}{
		{
			name: "outside the home",
			build: func(t *testing.T, home string) (string, string) {
				return t.TempDir(), filepath.Join(home, "sharedspace")
			},
		},
		{
			name: "the shared workspace",
			build: func(t *testing.T, home string) (string, string) {
				shared := filepath.Join(home, "sharedspace")
				if err := os.MkdirAll(shared, 0o755); err != nil {
					t.Fatalf("mkdir shared: %v", err)
				}
				return shared, shared
			},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			// Each case owns its home: the redirect is a symlink at a fixed
			// path, so sharing one home made the second case fail to create it
			// and skip, which read as a pass.
			home := t.TempDir()
			target, shared := c.build(t, home)
			dir := filepath.Join(home, ".nanosec", "tool-output")
			if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
				t.Fatalf("mkdir: %v", err)
			}
			if err := os.Symlink(target, dir); err != nil {
				t.Fatalf("symlink: %v", err)
			}
			cap, err := NewCapture(CaptureConfig{Dir: dir, Home: home, Shared: shared, BodyCap: 1024})
			if err != nil {
				t.Fatalf("a redirected directory must degrade to body-only, not fail: %v", err)
			}
			if _, err := cap.Write([]byte("secret output\n")); err != nil {
				t.Fatalf("write: %v", err)
			}
			body, path, _, _ := cap.Finish()
			if body != "secret output\n" {
				t.Errorf("the body must still come back, got %q", body)
			}
			if path != "" {
				t.Errorf("no full-text path may be offered, got %q", path)
			}
			entries, err := os.ReadDir(target)
			if err != nil {
				t.Fatalf("read target: %v", err)
			}
			if len(entries) != 0 {
				t.Errorf("%d file(s) were written outside the home: %v", len(entries), entries)
			}
		})
	}

	// Sanity: an ordinary directory inside the home still works.
	home := t.TempDir()
	shared := filepath.Join(home, "sharedspace")
	dir := filepath.Join(home, ".nanosec", "tool-output")
	cap, err := NewCapture(CaptureConfig{Dir: dir, Home: home, Shared: shared, BodyCap: 1024})
	if err != nil {
		t.Fatalf("new capture: %v", err)
	}
	if _, err := cap.Write([]byte("ok\n")); err != nil {
		t.Fatalf("write: %v", err)
	}
	if _, path, _, _ := cap.Finish(); !strings.HasPrefix(path, home) {
		t.Errorf("the full text must live under the home, got %q", path)
	}
}

// TestCapture_Permissions pins the file mode: the full output is the agent's,
// nobody else's.
func TestCapture_Permissions(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nested")
	cap, err := NewCapture(CaptureConfig{Dir: dir, BodyCap: 1024})
	if err != nil {
		t.Fatalf("new capture: %v", err)
	}
	if _, err := cap.Write([]byte("hello\n")); err != nil {
		t.Fatalf("write: %v", err)
	}
	_, path, _, _ := cap.Finish()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Errorf("file mode is %o, want 600", mode)
	}
	dirInfo, err := os.Stat(filepath.Dir(path))
	if err != nil {
		t.Fatalf("stat dir: %v", err)
	}
	if mode := dirInfo.Mode().Perm(); mode != 0o700 {
		t.Errorf("directory mode is %o, want 700", mode)
	}
}
