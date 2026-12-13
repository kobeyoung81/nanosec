package tool

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"testing"
)

// These tests pin what an atomic replace must preserve and what it must refuse.
// The permission case needs a non-root uid: root ignores the mode bits, so the
// fixtures would pass there for the wrong reason.

func editFixture(t *testing.T, dir, name, content string, mode os.FileMode) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatalf("write fixture %s: %v", name, err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatalf("chmod fixture %s: %v", name, err)
	}
	return path
}

func readFixture(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

func listDir(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read dir %s: %v", dir, err)
	}
	names := make([]string, len(entries))
	for i, e := range entries {
		names[i] = e.Name()
	}
	sort.Strings(names)
	return names
}

func requireMutableDir(t *testing.T) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root ignores the directory and file mode bits")
	}
}

func TestAtomicReplace_PreservesMode(t *testing.T) {
	for _, mode := range []os.FileMode{0o600, 0o755} {
		dir := t.TempDir()
		path := editFixture(t, dir, "perm.txt", "old", mode)

		if err := atomicReplace(path, []byte("new"), mode); err != nil {
			t.Fatalf("mode %v: atomicReplace: %v", mode, err)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("stat after replace: %v", err)
		}
		if info.Mode().Perm() != mode.Perm() {
			t.Errorf("mode after replace = %v, want %v", info.Mode().Perm(), mode.Perm())
		}
		if got := readFixture(t, path); got != "new" {
			t.Errorf("content after replace = %q, want %q", got, "new")
		}
	}
}

// TestAtomicReplace_PreservesOwner is a guard rather than a proof: with one uid
// in the container the owner cannot change, but the check fails loudly the day
// the implementation starts calling chown or writing through another user.
func TestAtomicReplace_PreservesOwner(t *testing.T) {
	dir := t.TempDir()
	path := editFixture(t, dir, "owner.txt", "old", 0o644)

	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := atomicReplace(path, []byte("new"), before.Mode()); err != nil {
		t.Fatalf("atomicReplace: %v", err)
	}
	after, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	bs, okBefore := before.Sys().(*syscall.Stat_t)
	as, okAfter := after.Sys().(*syscall.Stat_t)
	if !okBefore || !okAfter {
		t.Skip("no syscall.Stat_t on this platform")
	}
	if bs.Uid != as.Uid || bs.Gid != as.Gid {
		t.Errorf("owner changed: %d:%d -> %d:%d", bs.Uid, bs.Gid, as.Uid, as.Gid)
	}
}

// TestEditFileTool_DirNotWritable is AC-42: the file itself is writable, but an
// atomic replace cannot create its temporary file beside it, so the edit is
// refused instead of silently falling back to an in-place write.
func TestEditFileTool_DirNotWritable(t *testing.T) {
	requireMutableDir(t)
	dir := t.TempDir()
	path := editFixture(t, dir, "inside.txt", "hello world", 0o644)
	before := listDir(t, dir)

	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatalf("chmod dir: %v", err)
	}
	defer func() { _ = os.Chmod(dir, 0o755) }()

	tool := &EditFileTool{Workspace: dir}
	_, err := tool.Execute(context.Background(), map[string]any{
		"path": path, "old_text": "world", "new_text": "Go",
	})
	if err == nil {
		t.Fatal("expected the edit to be refused")
	}
	if !strings.Contains(err.Error(), markerTargetNotWritable) {
		t.Errorf("error lacks %s: %v", markerTargetNotWritable, err)
	}
	if got := readFixture(t, path); got != "hello world" {
		t.Errorf("content changed to %q", got)
	}
	if got := listDir(t, dir); len(got) != len(before) {
		t.Errorf("directory changed: %v -> %v", before, got)
	}
}

// TestEditFileTool_FileNotWritable is AC-43: the file's own mode refuses the
// write, and the answer says so rather than blaming the read.
func TestEditFileTool_FileNotWritable(t *testing.T) {
	requireMutableDir(t)
	dir := t.TempDir()
	path := editFixture(t, dir, "readonly.txt", "hello world", 0o444)

	tool := &EditFileTool{Workspace: dir}
	_, err := tool.Execute(context.Background(), map[string]any{
		"path": path, "old_text": "world", "new_text": "Go",
	})
	if err == nil {
		t.Fatal("expected the edit to be refused")
	}
	if !strings.Contains(err.Error(), markerTargetNotWritable) {
		t.Errorf("error lacks %s: %v", markerTargetNotWritable, err)
	}
	if strings.Contains(err.Error(), markerReadFailed) {
		t.Errorf("error carries both %s and %s: %v", markerTargetNotWritable, markerReadFailed, err)
	}
	if got := readFixture(t, path); got != "hello world" {
		t.Errorf("content changed to %q", got)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o444 {
		t.Errorf("mode changed to %v, want 0444", info.Mode().Perm())
	}
}

// TestEditFileTool_SymlinkTarget is AC-44: the bytes land in the file the link
// points at and the link itself survives as a link.
func TestEditFileTool_SymlinkTarget(t *testing.T) {
	dir := t.TempDir()
	editFixture(t, dir, "target.txt", "hello world", 0o644)
	link := filepath.Join(dir, "link.txt")
	if err := os.Symlink("target.txt", link); err != nil {
		t.Fatalf("symlink: %v", err)
	}

	tool := &EditFileTool{Workspace: dir}
	if _, err := tool.Execute(context.Background(), map[string]any{
		"path": link, "old_text": "world", "new_text": "Go",
	}); err != nil {
		t.Fatalf("edit through a symlink: %v", err)
	}

	if got := readFixture(t, filepath.Join(dir, "target.txt")); got != "hello Go" {
		t.Errorf("target content = %q, want %q", got, "hello Go")
	}
	info, err := os.Lstat(link)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("link was replaced by a regular file")
	}
	if dest, err := os.Readlink(link); err != nil || dest != "target.txt" {
		t.Errorf("link now points at %q (err %v), want target.txt", dest, err)
	}
}

// TestEditFileTool_HardlinkNamedEntryOnly is AC-45: a hard link has more than
// one name, and the edit changes only the name it was given. The other name
// keeps the old inode, so the edit is not refused for "having several links".
func TestEditFileTool_HardlinkNamedEntryOnly(t *testing.T) {
	dir := t.TempDir()
	a := editFixture(t, dir, "a.txt", "hello world", 0o644)
	b := filepath.Join(dir, "b.txt")
	if err := os.Link(a, b); err != nil {
		t.Fatalf("hard link: %v", err)
	}

	tool := &EditFileTool{Workspace: dir}
	if _, err := tool.Execute(context.Background(), map[string]any{
		"path": a, "old_text": "world", "new_text": "Go",
	}); err != nil {
		t.Fatalf("edit a hard-linked file: %v", err)
	}

	if got := readFixture(t, a); got != "hello Go" {
		t.Errorf("a.txt = %q, want %q", got, "hello Go")
	}
	if got := readFixture(t, b); got != "hello world" {
		t.Errorf("b.txt = %q, want the old content", got)
	}
	info, err := os.Stat(a)
	if err != nil {
		t.Fatal(err)
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		t.Skip("no syscall.Stat_t on this platform")
	}
	if stat.Nlink != 1 {
		t.Errorf("a.txt has %d links, want 1 (the new inode has one name)", stat.Nlink)
	}
}

// TestProbeWritableDir_NoResidue is AC-22: the probe leaves the directory as it
// found it, including when it fails.
func TestProbeWritableDir_NoResidue(t *testing.T) {
	dir := t.TempDir()
	editFixture(t, dir, "keep.txt", "x", 0o644)
	before := listDir(t, dir)

	if err := probeWritableDir(dir); err != nil {
		t.Fatalf("probe: %v", err)
	}
	if got := listDir(t, dir); strings.Join(got, ",") != strings.Join(before, ",") {
		t.Errorf("probe left residue: %v -> %v", before, got)
	}

	if os.Geteuid() != 0 {
		if err := os.Chmod(dir, 0o555); err != nil {
			t.Fatal(err)
		}
		if err := probeWritableDir(dir); err == nil {
			t.Error("probe succeeded on a directory that cannot take a new entry")
		}
		if err := os.Chmod(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if got := listDir(t, dir); strings.Join(got, ",") != strings.Join(before, ",") {
			t.Errorf("failed probe left residue: %v -> %v", before, got)
		}
	}
}

// TestAtomicReplace_ErrorKeepsOriginal is FR-9: a replace that cannot write its
// temporary file leaves the original bytes and no leftover name.
func TestAtomicReplace_ErrorKeepsOriginal(t *testing.T) {
	requireMutableDir(t)
	dir := t.TempDir()
	path := editFixture(t, dir, "keep.txt", "original", 0o644)
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(dir, 0o755) }()

	if err := atomicReplace(path, []byte("replacement"), 0o644); err == nil {
		t.Fatal("expected the replace to fail in a read-only directory")
	}
	if got := readFixture(t, path); got != "original" {
		t.Errorf("content = %q, want the original", got)
	}
	names := listDir(t, dir)
	if len(names) != 1 || names[0] != "keep.txt" {
		t.Errorf("directory has %v, want only keep.txt", names)
	}
}

// TestCommitFiles_StopsAtTheFirstFailure pins the write stage's contract: the
// files before the failure keep their new content, the one that failed and
// everything after it do not. There is no rollback and no later attempt.
func TestCommitFiles_StopsAtTheFirstFailure(t *testing.T) {
	requireMutableDir(t)
	first, second, third := t.TempDir(), t.TempDir(), t.TempDir()
	a := editFixture(t, first, "a.txt", "old-a", 0o644)
	b := editFixture(t, second, "b.txt", "old-b", 0o644)
	c := editFixture(t, third, "c.txt", "old-c", 0o644)

	files := []*targetFile{
		{requested: "a.txt", resolved: a, mode: 0o644, content: "new-a"},
		{requested: "b.txt", resolved: b, mode: 0o644, content: "new-b"},
		{requested: "c.txt", resolved: c, mode: 0o644, content: "new-c"},
	}
	if err := os.Chmod(second, 0o555); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(second, 0o755) }()

	fails := commitFiles(files)
	if len(fails) != 3 {
		t.Fatalf("got %d outcomes, want one per file", len(fails))
	}
	if fails[0] != nil {
		t.Errorf("the first file failed: %+v", fails[0])
	}
	if fails[1] == nil {
		t.Error("the file in the read-only directory reported success")
	}
	// The file after the failure was never attempted. It must not come back as
	// nil: upstream that reads as success, and the report would claim a file it
	// never wrote is in place.
	if fails[2] == nil {
		t.Error("the skipped file reported success")
	} else if !strings.Contains(fails[2].msg, "not attempted") {
		t.Errorf("the skipped file's message = %q, want it to say the write was never attempted", fails[2].msg)
	}
	if got := readFixture(t, a); got != "new-a" {
		t.Errorf("a.txt = %q, want the new content", got)
	}
	if got := readFixture(t, b); got != "old-b" {
		t.Errorf("b.txt = %q, want the old content", got)
	}
	if got := readFixture(t, c); got != "old-c" {
		t.Errorf("c.txt = %q, want the old content (the batch stopped at b.txt)", got)
	}
}
