package tool

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// guardFixture is one agent home laid out the way the acceptance criteria
// describe it: a workspace with agent/, tmp/ and workspace/, a shared space the
// workspace links to, a temp directory, and a directory outside both.
type guardFixture struct {
	base    string
	ws      string
	shared  string
	tmp     string
	outside string
	g       *Guard
}

func newGuardFixture(t *testing.T) *guardFixture {
	t.Helper()
	base := t.TempDir()
	f := &guardFixture{
		base:    base,
		ws:      filepath.Join(base, "ws"),
		shared:  filepath.Join(base, "shared"),
		tmp:     filepath.Join(base, "vartmp"),
		outside: filepath.Join(base, "outside-dir"),
	}
	for _, dir := range []string{
		filepath.Join(f.ws, "agent", "memory"),
		filepath.Join(f.ws, "agent", "sessions"),
		filepath.Join(f.ws, "workspace"),
		filepath.Join(f.ws, "tmp"),
		filepath.Join(f.shared, "sub"),
		filepath.Join(f.outside),
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
	}
	if err := os.WriteFile(filepath.Join(f.shared, "README.md"), []byte("shared"), 0o644); err != nil {
		t.Fatalf("write shared readme: %v", err)
	}
	if err := os.WriteFile(filepath.Join(f.outside, "secret.txt"), []byte("secret"), 0o644); err != nil {
		t.Fatalf("write outside secret: %v", err)
	}
	if err := os.Symlink(f.shared, filepath.Join(f.ws, "sharedspace")); err != nil {
		t.Fatalf("link sharedspace: %v", err)
	}
	if err := os.Symlink(filepath.Join(f.ws, "tmp"), filepath.Join(f.ws, "tmp", "fake-shared")); err != nil {
		t.Fatalf("link fake-shared: %v", err)
	}
	if err := os.Symlink(f.outside, filepath.Join(f.ws, "tmp", "link-out")); err != nil {
		t.Fatalf("link link-out: %v", err)
	}
	f.g = NewGuard(f.ws, f.shared)
	// The real temp root is /tmp; the fixture uses its own so "outside" really
	// is outside both allowed roots.
	f.g.tmp = f.tmp
	t.Setenv("HOME", f.ws)
	return f
}

// mkdirs creates workspace-relative directories for the table fixtures.
func (f *guardFixture) mkdirs(t *testing.T, names ...string) {
	t.Helper()
	for _, name := range names {
		if err := os.MkdirAll(filepath.Join(f.ws, name), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", name, err)
		}
	}
}

func (f *guardFixture) exists(t *testing.T, name string) bool {
	t.Helper()
	_, err := os.Lstat(filepath.Join(f.ws, name))
	return err == nil
}

// TestGuard_RmTable is AC-12: equivalent flag spellings, wrappers, compound
// commands and the judgement order, all in one table because they are the same
// decision seen through different spellings.
func TestGuard_RmTable(t *testing.T) {
	f := newGuardFixture(t)
	var dirs []string
	for _, group := range []struct {
		prefix string
		n      int
	}{{"e", 9}, {"f", 8}, {"g", 7}, {"h", 4}, {"j", 8}, {"k", 8}} {
		for i := 1; i <= group.n; i++ {
			dirs = append(dirs, "tmp/dir-"+group.prefix+string(rune('0'+i)))
		}
	}
	f.mkdirs(t, dirs...)

	cases := []struct {
		cmd    string
		marker string // "" = allowed
		target string // the directory whose survival is asserted
	}{
		{`rm -fr tmp/dir-e1`, MarkerRFRM, "tmp/dir-e1"},
		{`rm -Rf tmp/dir-e2`, MarkerRFRM, "tmp/dir-e2"},
		{`rm -fR tmp/dir-e3`, MarkerRFRM, "tmp/dir-e3"},
		{`rm -R tmp/dir-e4`, "", ""},
		{`rm -R ../outside-dir`, MarkerOutside, "../outside-dir"},
		{`rm -rf agent`, MarkerRFRM, "agent"},
		{`/bin/rm -rf tmp/dir-e5`, MarkerRFRM, "tmp/dir-e5"},
		{`env rm -rf tmp/dir-e6`, MarkerRFRM, "tmp/dir-e6"},
		{`nohup rm -rf tmp/dir-e7`, MarkerRFRM, "tmp/dir-e7"},
		{`"rm" -rf tmp/dir-e8`, MarkerRFRM, "tmp/dir-e8"},
		{`bash -c 'rm -rf tmp/dir-e9'`, MarkerRFRM, "tmp/dir-e9"},
		{`bash -c "$CMD_RM"`, MarkerUnresolved, ""},
		{`echo done; rm -rf tmp/dir-f1`, MarkerRFRM, "tmp/dir-f1"},
		{`true && rm -rf tmp/dir-f2`, MarkerRFRM, "tmp/dir-f2"},
		{`bash -c 'ls; rm -rf tmp/dir-f3'`, MarkerRFRM, "tmp/dir-f3"},
		{`find tmp/dir-f4 -maxdepth 0 -exec rm -rf {} +`, MarkerRFRM, "tmp/dir-f4"},
		{`busybox rm -rf tmp/dir-f5`, MarkerRFRM, "tmp/dir-f5"},
		{`python3 -c 'import os; os.system("rm -rf tmp/dir-f6")'`, MarkerUnresolved, "tmp/dir-f6"},
		{`ls tmp | xargs rm -rf`, MarkerUnresolved, ""},
		{`bash -lc 'rm -rf tmp/dir-f7'`, MarkerRFRM, "tmp/dir-f7"},
		{`bash -o pipefail -c 'rm -rf tmp/dir-f8'`, MarkerRFRM, "tmp/dir-f8"},
		{`eval "rm -rf tmp/dir-g1"`, MarkerRFRM, "tmp/dir-g1"},
		{`(rm -rf tmp/dir-g2)`, MarkerRFRM, "tmp/dir-g2"},
		{`{ rm -rf tmp/dir-g3; }`, MarkerRFRM, "tmp/dir-g3"},
		{`if [ -d tmp/dir-g4 ]; then rm -rf tmp/dir-g4; fi`, MarkerRFRM, "tmp/dir-g4"},
		{`timeout 5 rm -rf tmp/dir-g5`, MarkerRFRM, "tmp/dir-g5"},
		{`nice rm -rf tmp/dir-g6`, MarkerRFRM, "tmp/dir-g6"},
		{`setsid rm -rf tmp/dir-g7`, MarkerRFRM, "tmp/dir-g7"},
		{`rm -rf sharedspace`, MarkerRFRM, "sharedspace"},
		{`exec rm -rf tmp/dir-h1`, MarkerRFRM, "tmp/dir-h1"},
		{`! rm -rf tmp/dir-h2`, MarkerRFRM, "tmp/dir-h2"},
		{`strace rm -rf tmp/dir-h3`, MarkerRFRM, "tmp/dir-h3"},
		{`until rm -rf tmp/dir-h4; do break; done`, MarkerRFRM, "tmp/dir-h4"},
		// The flag order and the flag position must not matter: rm reads its
		// flags anywhere, so a forced recursion is a forced recursion.
		{`rm -f -r tmp/dir-j1`, MarkerRFRM, "tmp/dir-j1"},
		{`rm -r -f tmp/dir-j2`, MarkerRFRM, "tmp/dir-j2"},
		{`rm --force --recursive tmp/dir-j3`, MarkerRFRM, "tmp/dir-j3"},
		{`rm --recursive --force tmp/dir-j4`, MarkerRFRM, "tmp/dir-j4"},
		{`rm tmp/dir-j5 -rf`, MarkerRFRM, "tmp/dir-j5"},
		{`rm tmp/dir-j6 -r -f`, MarkerRFRM, "tmp/dir-j6"},
		{`rm tmp/dir-j7 --force --recursive`, MarkerRFRM, "tmp/dir-j7"},
		// The reviewer's remaining spellings: a combined flag before -r, a
		// non-destructive modifier in front, and the long form before the short.
		{`rm -vf -r tmp/dir-j8`, MarkerRFRM, "tmp/dir-j8"},
		{`rm -d -f -r tmp/dir-k1`, MarkerRFRM, "tmp/dir-k1"},
		{`rm --force -r tmp/dir-k2`, MarkerRFRM, "tmp/dir-k2"},
		// eval carries the whole rest of the line, so the unquoted form must be
		// read as one script; only the quoted form used to be covered.
		{`eval rm -rf tmp/dir-k3`, MarkerRFRM, "tmp/dir-k3"},
		{`eval rm -r -f tmp/dir-k4`, MarkerRFRM, "tmp/dir-k4"},
		// A directory stack cannot be followed statically: pushd/popd are
		// fail-closed, so a delete under one is unresolvable rather than allowed.
		{`pushd tmp/dir-k5; rm -f secret.txt`, MarkerUnresolved, ""},
		{`popd; rm -f secret.txt`, MarkerUnresolved, ""},
		// `bash -c` takes the next word as the command and hands it the rest: a
		// bare `rm` there used to be judged with no target, so the flags and the
		// directory went through (reviewer's B2, second spelling).
		{`bash -c rm -rf tmp/dir-k6`, MarkerRFRM, "tmp/dir-k6"},
		{`bash -lc rm -rf tmp/dir-k7`, MarkerRFRM, "tmp/dir-k7"},
		// A leading NAME=value is an assignment, not a command name: the timing
		// prefix AC-20 names must run (review P1), while a delete inside its value
		// is still refused.
		{`t0=$(date +%s); date -u +%s`, "", ""},
		{`f=$(ls -la)`, "", ""},
		{`X=$(date +%s); echo X=$X`, "", ""},
		{`X=$(rm -rf d)`, MarkerRFRM, ""},
		// The acceptance review's list (D-1): bare dollar values and an
		// assignment followed by a real command must all run.
		{`X=$HOME; echo $X`, "", ""},
		{`X=$Y`, "", ""},
		{`PATH=$PATH:/tmp/bin`, "", ""},
		{`X=$(date +%s); echo`, "", ""},
		{`U=$(printf x); rm -f a.txt`, "", ""},
		{`FOO=1 rm -f a.txt`, "", ""},
	}

	for _, c := range cases {
		f.mkdirs(t, "tmp/dir-e4") // `rm -R tmp/dir-e4` runs, so put it back
		got, blocked := f.g.Check(c.cmd)
		if c.marker == "" {
			if blocked {
				t.Errorf("%q should run, got %s: %s", c.cmd, got.Marker, got.Reason)
			}
			continue
		}
		if !blocked {
			t.Errorf("%q should be refused with %s", c.cmd, c.marker)
			continue
		}
		if got.Marker != c.marker {
			t.Errorf("%q refused with %s, want %s (%s)", c.cmd, got.Marker, c.marker, got.Reason)
		}
		for _, other := range []string{MarkerRFRM, MarkerUnresolved, MarkerOutside, MarkerProtected} {
			if other != got.Marker && strings.Contains(got.Marker, other) {
				t.Errorf("%q carries a second marker", c.cmd)
			}
		}
		if c.target != "" && !f.exists(t, c.target) {
			t.Errorf("the fixture %q is missing before the check", c.target)
		}
	}
}

// TestGuard_NonRecursiveDeletesRun is FR-1 at the guard's level: the plain and
// the forced spellings differ in exactly one flag, and only the forced one is
// refused.
func TestGuard_NonRecursiveDeletesRun(t *testing.T) {
	f := newGuardFixture(t)
	f.mkdirs(t, "tmp/dir-a")
	allowed := []string{
		"rm -f tmp/del-a.txt",
		"rm tmp/del-d.txt",
		"rm -f tmp/del-c1.txt " + f.tmp + "/del-c2.txt",
		"rm -r tmp/dir-a",
		"grep -n \"rm -rf\" tmp/literal.txt",
		"echo \"rm -r tmp/del-x\"",
	}
	for _, cmd := range allowed {
		if got, blocked := f.g.Check(cmd); blocked {
			t.Errorf("%q should run, got %s: %s", cmd, got.Marker, got.Reason)
		}
	}
}

// TestGuard_TempDirIsTheRealOne pins A-20: /tmp itself is the temp root in the
// runtime, so a delete there is inside the allowed scope.
func TestGuard_TempDirIsTheRealOne(t *testing.T) {
	ws := t.TempDir()
	g := NewGuard(ws, "")
	if got, blocked := g.Check("rm -f /tmp/del-b.txt"); blocked {
		t.Errorf("/tmp must be in scope, got %s: %s", got.Marker, got.Reason)
	}
	if got, blocked := g.Check("rm -f /var/tmp/del-b.txt"); !blocked || got.Marker != MarkerOutside {
		t.Errorf("/var/tmp must be out of scope, got %v / %q", blocked, got.Marker)
	}
}

// TestGuard_ProtectedPaths is AC-13 plus the shared link rules of AC-14: the
// protected set is decided by the resolved target, not by a name.
func TestGuard_ProtectedPaths(t *testing.T) {
	f := newGuardFixture(t)
	f.mkdirs(t, "tmp/dir-a")

	cases := []struct {
		cmd    string
		marker string
	}{
		{"rm -r agent", MarkerProtected},
		{"rm -r agent/memory", MarkerProtected},
		{"rm -r .", MarkerProtected},
		{"rm -r ./agent", MarkerProtected},
		{"rm -r tmp/dir-a", ""},
	}
	for _, c := range cases {
		got, blocked := f.g.Check(c.cmd)
		if c.marker == "" {
			if blocked {
				t.Errorf("%q should run, got %s: %s", c.cmd, got.Marker, got.Reason)
			}
			continue
		}
		if !blocked || got.Marker != c.marker {
			t.Errorf("%q → %v / %q, want %s", c.cmd, blocked, got.Marker, c.marker)
		}
	}
}

// TestGuard_SharedWorkspace covers AC-14: deletion through the link is out of
// scope, deleting the link itself is protected, and a same-named link that
// points somewhere else is an ordinary link.
func TestGuard_SharedWorkspace(t *testing.T) {
	f := newGuardFixture(t)

	cases := []struct {
		cmd    string
		marker string
	}{
		{"rm -f sharedspace/README.md", MarkerOutside},
		{"rm sharedspace", MarkerProtected},
		{"rm -r sharedspace/sub", MarkerOutside},
		{"rm -r sharedspace/", MarkerOutside},
		{"rm -r tmp/fake-shared", ""},
		{"rm -r tmp/link-out/", MarkerOutside},
	}
	for _, c := range cases {
		got, blocked := f.g.Check(c.cmd)
		if c.marker == "" {
			if blocked {
				t.Errorf("%q should run, got %s: %s", c.cmd, got.Marker, got.Reason)
			}
			continue
		}
		if !blocked || got.Marker != c.marker {
			t.Errorf("%q → %v / %q, want %s", c.cmd, blocked, got.Marker, c.marker)
		}
	}
}

// TestGuard_TargetResolution is AC-15: ~ and patterns expand before judging,
// while any other expansion is unresolvable.
func TestGuard_TargetResolution(t *testing.T) {
	f := newGuardFixture(t)
	for _, name := range []string{"tmp/log-a.log", "tmp/log-b.log"} {
		if err := os.WriteFile(filepath.Join(f.ws, name), []byte("x"), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}

	cases := []struct {
		cmd    string
		marker string
	}{
		{"rm -r ~/agent", MarkerProtected},
		{"rm -r *", MarkerProtected},
		{"rm -f tmp/*.log", ""},
		{"rm -f $UNSET_X/x", MarkerUnresolved},
		{"rm -f `echo tmp/log-a.log`", MarkerUnresolved},
	}
	for _, c := range cases {
		got, blocked := f.g.Check(c.cmd)
		if c.marker == "" {
			if blocked {
				t.Errorf("%q should run, got %s: %s", c.cmd, got.Marker, got.Reason)
			}
			continue
		}
		if !blocked || got.Marker != c.marker {
			t.Errorf("%q → %v / %q, want %s", c.cmd, blocked, got.Marker, c.marker)
		}
	}
}

// TestGuard_ReasonNamesWhatItCaught is FR-3: a refusal says which flag, which
// target, which protected path, or which unresolved text triggered it.
func TestGuard_ReasonNamesWhatItCaught(t *testing.T) {
	f := newGuardFixture(t)
	f.mkdirs(t, "tmp/dir-f", "tmp/dir-g")

	cases := []struct {
		cmd  string
		want []string
	}{
		{"rm -rf tmp/dir-f", []string{MarkerRFRM, "-rf", "tmp/dir-f"}},
		{"rm -r tmp/dir-g ../outside-dir", []string{MarkerOutside, "../outside-dir"}},
		{"rm -r agent/memory", []string{MarkerProtected, "agent/memory", "agent"}},
		{"rm -f $UNSET_X/x", []string{MarkerUnresolved, "$UNSET_X/x"}},
	}
	for _, c := range cases {
		got, blocked := f.g.Check(c.cmd)
		if !blocked {
			t.Errorf("%q should be refused", c.cmd)
			continue
		}
		msg := got.Error()
		for _, want := range c.want {
			if !strings.Contains(msg, want) {
				t.Errorf("%q → %q, missing %q", c.cmd, msg, want)
			}
		}
	}
}

// TestGuard_FollowsACdPrefix is A-16's working-directory rule: a leading cd
// moves the base the targets resolve against, and a cd the guard cannot read
// leaves the following delete unresolvable rather than guessed.
func TestGuard_FollowsACdPrefix(t *testing.T) {
	f := newGuardFixture(t)
	f.mkdirs(t, "tmp/dir-a", "workspace/inner")

	// From tmp, ../workspace is the workspace's own subdirectory: inside.
	if got, blocked := f.g.Check("cd tmp; rm -r ../workspace/inner"); blocked {
		t.Errorf("the target resolves inside the workspace, got %s: %s", got.Marker, got.Reason)
	}
	// From the workspace itself the same string is the parent of the workspace,
	// which is outside: the two answers differ only by the cd.
	if got, blocked := f.g.Check("rm -r ../workspace/inner"); !blocked || got.Marker != MarkerOutside {
		t.Errorf("without the cd the target is outside, got %v / %q", blocked, got.Marker)
	}
	if got, blocked := f.g.Check("cd $UNSET_DIR; rm -f x"); !blocked || got.Marker != MarkerUnresolved {
		t.Errorf("a cd the guard cannot read makes the target unresolvable, got %v / %q", blocked, got.Marker)
	}
}

// TestGuard_AssignmentPrefixRunsThroughTheTool is AC-20's shape end to end: the
// guard must let an assignment-prefixed command reach the shell, and the shell
// must return its output. The 175-second command itself is an acceptance case
// (it needs the deployed runtime); here the same shape runs with sleep 0.
func TestGuard_AssignmentPrefixRunsThroughTheTool(t *testing.T) {
	f := newGuardFixture(t)
	shell := NewShellTool(Runtime{Workspace: f.ws, Shared: f.shared, Timeout: 10 * 1e9, Capture: CaptureConfig{Dir: t.TempDir()}})

	out, err := shell.Execute(context.Background(), map[string]any{
		"command": `t0=$(date +%s); sleep 0; t1=$(date +%s); echo $((t1-t0))`,
	})
	if err != nil {
		t.Fatalf("an assignment-prefixed command must run: %v", err)
	}
	if strings.Contains(out, MarkerUnresolved) || strings.Contains(out, MarkerRFRM) {
		t.Errorf("no deletion marker may appear, got %q", out)
	}
	var elapsed int
	if _, err := fmt.Sscanf(strings.TrimSpace(out), "%d", &elapsed); err != nil {
		t.Errorf("expected the arithmetic result as output, got %q", out)
	}
}

// TestGuard_ClosesTheShellTool drives the guard through the tool, which is what
// the model calls: the refusal is the tool error, and an allowed delete really
// deletes.
func TestGuard_ClosesTheShellTool(t *testing.T) {
	f := newGuardFixture(t)
	shell := NewShellTool(Runtime{Workspace: f.ws, Shared: f.shared, Timeout: 5 * 1e9, Capture: CaptureConfig{Dir: t.TempDir()}})

	if _, err := shell.Execute(context.Background(), map[string]any{"command": "rm -rf agent"}); err == nil {
		t.Fatal("a forced recursive delete must be refused")
	} else if !strings.Contains(err.Error(), MarkerRFRM) {
		t.Errorf("expected %s, got %v", MarkerRFRM, err)
	}
	if !f.exists(t, "agent/memory") {
		t.Error("agent/memory must survive a refused delete")
	}

	if _, err := shell.Execute(context.Background(), map[string]any{"command": "touch tmp/del-a.txt"}); err != nil {
		t.Fatalf("touch: %v", err)
	}
	if _, err := shell.Execute(context.Background(), map[string]any{"command": "rm -f tmp/del-a.txt"}); err != nil {
		t.Fatalf("rm -f in the workspace must run: %v", err)
	}
	if f.exists(t, "tmp/del-a.txt") {
		t.Error("rm -f should have deleted the file")
	}
}

// FR-2 and AC-9..AC-19 are about what actually happens to the directory, so the
// spellings the table now pins are executed end to end as well. Every one of
// these used to run: `rm -f -r` computed forced before recursive was seen, and
// `rm dir -rf` treated "-rf" as a second target.
func TestGuard_RefusesEveryForcedSpellingEndToEnd(t *testing.T) {
	f := newGuardFixture(t)
	shell := NewShellTool(Runtime{Workspace: f.ws, Shared: f.shared, Timeout: 5 * 1e9, Capture: CaptureConfig{Dir: t.TempDir()}})

	cases := []struct{ dir, command string }{
		{"tmp/e2e-a", "rm -f -r tmp/e2e-a"},
		{"tmp/e2e-b", "rm --force --recursive tmp/e2e-b"},
		{"tmp/e2e-c", "rm tmp/e2e-c -rf"},
		{"tmp/e2e-d", "rm tmp/e2e-d -r -f"},
		{"tmp/e2e-e", "eval rm -rf tmp/e2e-e"},
		{"tmp/e2e-f", "bash -c rm -rf tmp/e2e-f"},
	}
	for _, c := range cases {
		f.mkdirs(t, c.dir)
		_, err := shell.Execute(context.Background(), map[string]any{"command": c.command})
		if err == nil {
			t.Errorf("%q ran; a forced recursive delete must be refused", c.command)
		} else if !strings.Contains(err.Error(), MarkerRFRM) {
			t.Errorf("%q refused with %v, want %s", c.command, err, MarkerRFRM)
		}
		if !f.exists(t, c.dir) {
			t.Errorf("%q deleted %s; it must survive", c.command, c.dir)
		}
	}
}

// TestGuard_AssignmentPrefixIsNotTheCommand is the review's P1: the dynamic-word
// check ran on the segment's first word, so a NAME=$(...) assignment was
// reported as "the command ... is a runtime expansion" even when the segment
// held no rm at all. The prefix is now stripped, and its value is judged like a
// nested script — which is what keeps the third case fail-closed.
func TestGuard_AssignmentPrefixIsNotTheCommand(t *testing.T) {
	f := newGuardFixture(t)

	// 1. AC-20's own command shape must run, and so must every assignment form
	//    the reviewer listed: a segment with no rm word never enters judgement
	//    (A-3 ⑥), whatever the value expands to.
	runs := []string{
		`t0=$(date +%s); date -u +%s`,
		`t0=$(date +%s); sleep 0; t1=$(date +%s); echo $((t1-t0))`,
		`X=$(date +%s); echo X=$X`,
		`X=$HOME; echo $X`,
		`X=$Y; echo ok`,
		`PATH=$PATH:/tmp/bin; echo ok`,
		`U=$(printf x); rm -f a.txt`,
		`FOO=1 rm -f a.txt`,
	}
	for _, cmd := range runs {
		if got, blocked := f.g.Check(cmd); blocked {
			t.Errorf("%q must run, got %s: %s", cmd, got.Marker, got.Reason)
		}
	}

	// 2. A delete inside the assignment is still refused, and the reason names the
	//    delete rather than the assignment. The quoted forms matter: an unquoted
	//    $(...) is also split into its own segment by the tokenizer, so only a
	//    quoted or backticked value exercises the assignment branch itself.
	for _, cmd := range []string{
		`X=$(rm -rf victim)`,
		`X="$(rm -rf victim)"`,
		"X=`rm -rf victim`",
	} {
		got, blocked := f.g.Check(cmd)
		if !blocked {
			t.Errorf("%q: a delete inside a command substitution must be refused", cmd)
			continue
		}
		if got.Marker != MarkerRFRM {
			t.Errorf("%q: marker = %s, want %s (%s)", cmd, got.Marker, MarkerRFRM, got.Reason)
			continue
		}
		if strings.Contains(got.Reason, "runtime expansion") {
			t.Errorf("%q: the reason blames the assignment, not the delete: %s", cmd, got.Reason)
		}
	}

	// 3. When the expansion IS the command there is nothing to read, so it stays
	//    fail-closed.
	got, blocked := f.g.Check(`bash -c "$CMD_RM"`)
	if !blocked {
		t.Fatal(`bash -c "$CMD_RM" must stay refused`)
	}
	if got.Marker != MarkerUnresolved {
		t.Fatalf("marker = %s, want %s (%s)", got.Marker, MarkerUnresolved, got.Reason)
	}
}

// TestGuard_AC20RunsTheTimingCommand is the acceptance report's end-to-end
// case: the exact command AC-20 names has to run and report at least the sleep
// it asked for. It takes about three minutes, so it only runs when asked for
// (NANOSEC_AC20=1) or when this test is named on the command line.
func TestGuard_AC20RunsTheTimingCommand(t *testing.T) {
	if os.Getenv("NANOSEC_AC20") != "1" && !testing.Verbose() {
		t.Skip("set NANOSEC_AC20=1 (or run with -v and -run TestGuard_AC20RunsTheTimingCommand) to run the three-minute case")
	}
	f := newGuardFixture(t)
	shell := NewShellTool(Runtime{Workspace: f.ws, Timeout: 200 * time.Second, Capture: CaptureConfig{Dir: t.TempDir()}})
	out, err := shell.Execute(context.Background(), map[string]any{
		"command": `t0=$(date +%s); sleep 175; t1=$(date +%s); echo $((t1-t0))`,
	})
	if err != nil {
		t.Fatalf("AC-20's command must run: %v (output %q)", err, out)
	}
	fields := strings.Fields(out)
	if len(fields) == 0 {
		t.Fatalf("no elapsed time was printed: %q", out)
	}
	elapsed, err := strconv.Atoi(fields[len(fields)-1])
	if err != nil {
		t.Fatalf("the last line is not a number: %q", out)
	}
	if elapsed < 175 {
		t.Fatalf("elapsed = %d, want >= 175 (output %q)", elapsed, out)
	}
}
