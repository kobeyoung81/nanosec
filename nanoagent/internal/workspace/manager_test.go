package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestManager_Paths(t *testing.T) {
	root := t.TempDir()
	m := New("agent-1", root)

	if got := m.AgentWorkspace(); got != filepath.Join(root, "agents", "agent-1") {
		t.Errorf("AgentWorkspace = %q", got)
	}
	if got := m.SharedWorkspace(); got != filepath.Join(root, "sharedspace") {
		t.Errorf("SharedWorkspace = %q", got)
	}

	if err := m.EnsureDirs(); err != nil {
		t.Fatalf("EnsureDirs: %v", err)
	}
	for _, dir := range []string{m.AgentWorkspace(), m.SharedWorkspace()} {
		if _, err := os.Stat(dir); err != nil {
			t.Errorf("expected dir %q to exist: %v", dir, err)
		}
	}
}

func TestManager_Resolve_WithinAgent(t *testing.T) {
	root := t.TempDir()
	m := New("agent-1", root)
	_ = m.EnsureDirs()

	got, err := m.Resolve("notes.md")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	want := filepath.Join(m.AgentWorkspace(), "notes.md")
	if got != want {
		t.Errorf("Resolve = %q, want %q", got, want)
	}
}

func TestManager_Resolve_WithinShared(t *testing.T) {
	root := t.TempDir()
	m := New("agent-1", root)
	_ = m.EnsureDirs()

	got, err := m.Resolve(m.SharedWorkspace())
	if err != nil {
		t.Fatalf("Resolve shared: %v", err)
	}
	if got != m.SharedWorkspace() {
		t.Errorf("Resolve shared = %q", got)
	}
}

func TestManager_Resolve_RejectsEscape(t *testing.T) {
	root := t.TempDir()
	m := New("agent-1", root)
	_ = m.EnsureDirs()

	escape := filepath.Join(root, "..", "secret")
	if _, err := m.Resolve(escape); err == nil {
		t.Fatalf("expected escape path %q to be rejected", escape)
	}
}

func TestManager_Resolve_RejectsSymlinkEscape(t *testing.T) {
	root := t.TempDir()
	m := New("agent-1", root)
	_ = m.EnsureDirs()

	outside := filepath.Join(root, "outside")
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(m.AgentWorkspace(), "escape")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}

	if _, err := m.Resolve(filepath.Join(link, "secret.txt")); err == nil {
		t.Fatal("expected symlink escape to be rejected")
	}
}

func TestManager_Resolve_AllowsSharedspaceSymlink(t *testing.T) {
	root := t.TempDir()
	m := New("agent-1", root)
	_ = m.EnsureDirs()

	link := filepath.Join(m.AgentWorkspace(), "sharedspace")
	if err := os.Symlink(m.SharedWorkspace(), link); err != nil {
		t.Fatal(err)
	}

	if _, err := m.Resolve(filepath.Join(link, "file.txt")); err != nil {
		t.Fatalf("expected sharedspace symlink path allowed: %v", err)
	}
}

func TestManager_Resolve_EmptyPath(t *testing.T) {
	root := t.TempDir()
	m := New("agent-1", root)
	got, err := m.Resolve("")
	if err != nil {
		t.Fatalf("Resolve empty: %v", err)
	}
	if got != m.AgentWorkspace() {
		t.Errorf("Resolve empty = %q, want agent workspace", got)
	}
}

func TestResolveUser(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "agents", "a"), 0o755); err != nil {
		t.Fatal(err)
	}

	got, err := ResolveUser(root, "")
	if err != nil {
		t.Fatalf("ResolveUser empty: %v", err)
	}
	if got != root {
		t.Errorf("ResolveUser empty = %q, want %q", got, root)
	}

	got, err = ResolveUser(root, "agents/a")
	if err != nil {
		t.Fatalf("ResolveUser agents/a: %v", err)
	}
	if want := filepath.Join(root, "agents", "a"); got != want {
		t.Errorf("ResolveUser agents/a = %q, want %q", got, want)
	}

	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "agents", "a", "escape")); err != nil {
		t.Fatal(err)
	}
	for name, rel := range map[string]string{
		"dotdot":          "../x",
		"absolute escape": outside,
		"symlink escape":  filepath.Join("agents", "a", "escape", "secret.txt"),
	} {
		if _, err := ResolveUser(root, rel); err == nil {
			t.Errorf("%s: expected %q to be rejected", name, rel)
		} else if !strings.Contains(err.Error(), "outside the data root") {
			t.Errorf("%s: error %q does not name the data root", name, err)
		}
	}
}

func TestIsProtectedUser(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{
		"agents/a/agent/sessions",
		"agents/a/agent/media",
		"agents/a/workspace/agent",
		"sharedspace/sub",
	} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range []string{
		"agents/.homes.json",
		"agents/.hidden-user-file",
		"agents/a/marker-a.txt",
		"agents/a/agent/cron.json",
		"agents/a/agent/AGENT.md",
	} {
		if err := os.WriteFile(filepath.Join(root, file), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(root, "sharedspace"), filepath.Join(root, "agents", "a", "sharedspace")); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		rel  string
		want bool
	}{
		{"agents", true},
		{"sharedspace", true},
		{"agents/.homes.json", true},
		{"agents/a", true},
		{"agents/a/agent", true},
		{"agents/a/agent/sessions", true},
		{"agents/a/agent/media", true},
		{"agents/a/agent/cron.json", true},
		{"agents/a/sharedspace", true}, // symlink canonicalises to <root>/sharedspace
		{"agents/a/workspace", false},
		{"agents/a/workspace/agent", false},
		{"agents/a/marker-a.txt", false},
		{"agents/a/agent/AGENT.md", false},
		{"agents/.hidden-user-file", false},
		{"media", false},
	}
	for _, tc := range cases {
		got := IsProtectedUser(root, filepath.Join(root, tc.rel))
		if got != tc.want {
			t.Errorf("IsProtectedUser(%q) = %v, want %v", tc.rel, got, tc.want)
		}
	}
}
