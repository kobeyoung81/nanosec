package tool

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/kobeyoung81/nanosec/nanoagent/internal/provider"
)

// defaultShellTimeout is what a command gets when the runtime does not say
// otherwise: three minutes, so installing a dependency or running a test suite
// finishes instead of being cut at a minute (FR-4).
const defaultShellTimeout = 180 * time.Second

// denyPattern pairs a compiled regexp with a human-readable name.
type denyPattern struct {
	Name    string
	Pattern *regexp.Regexp
}

// defaultDenyPatterns contains patterns that block dangerous shell commands.
// Deletion is not judged here: the Guard owns every `rm`, so a refusal carries
// one of its four markers instead of this list's wording (FR-2, FR-9). What
// stays is everything else the list protected — disk formatting, power, the
// shared workspace, and the non-rm removal commands the guard does not cover
// (`rmdir`, `unlink`, `mv`).
var defaultDenyPatterns = []denyPattern{
	{"del /f or /q", regexp.MustCompile(`(?i)\bdel\s+/[fq]\b`)},
	{"rmdir /s", regexp.MustCompile(`(?i)\brmdir\s+/s\b`)},
	// The command word must stand on its own — `--format=%h` and
	// `--pretty=format:%h` are display flags, not a disk format — while the
	// mkfs.<fstype> spelling (mkfs.ext4) stays covered. The leading class covers
	// the start of the line, a shell separator, whitespace and a quote.
	{"disk format", regexp.MustCompile(`(?i)(^|[\s;&|"'])(format|diskpart|mkfs(\.[a-z0-9]+)?)([\s;]|$)`)},
	{"dd raw write", regexp.MustCompile(`(?i)\bdd\s+if=`)},
	{"block device redirect", regexp.MustCompile(`>\s*/dev/sd`)},
	{"system power", regexp.MustCompile(`(?i)\b(shutdown|reboot|poweroff)\b`)},
	{"fork bomb", regexp.MustCompile(`:\(\)\s*\{.*\};\s*:`)},
	{"find delete from root", regexp.MustCompile(`(?i)\bfind\s+/\s+[^;&|]*\s+-delete\b`)},
	{"shred", regexp.MustCompile(`(?i)\bshred\b`)},
	{"recursive chmod of root", regexp.MustCompile(`(?i)\bchmod\s+-R\s+777\s+/\b`)},
	{"recursive chown of root", regexp.MustCompile(`(?i)\bchown\s+-R\s+\S+\s+/\b`)},
	{"move root", regexp.MustCompile(`(?i)\bmv\s+/\s`)},
	{"proc sys redirect", regexp.MustCompile(`>\s*/proc/sys`)},
	{"etc credential write", regexp.MustCompile(`>\s*/etc/(passwd|shadow|sudoers)`)},
	{"remove sharedspace link", regexp.MustCompile(`(?i)\b(rmdir|unlink)\s+-?[rfd]*\s*(~/)?sharedspace\b`)},
	{"remove sharedspace dir", regexp.MustCompile(`(?i)\brmdir\s+-?[rfd]*\s*[^;\n]*\b/root/\.nanosec/sharedspace\b`)},
	{"move sharedspace", regexp.MustCompile(`(?i)\bmv\s+[^;\n]*\bsharedspace\b`)},
}

// Runtime is what one shell tool needs from its environment: where commands
// run, how long they may run, who judges deletion, and where output is kept.
type Runtime struct {
	Workspace string
	Shared    string
	Timeout   time.Duration
	Guard     *Guard
	Capture   CaptureConfig
}

// ShellTool allows executing shell commands.
type ShellTool struct {
	Timeout         time.Duration
	Workspace       string
	SharedWorkspace string
	DenyPatterns    []denyPattern
	Guard           *Guard
	Capture         CaptureConfig
}

// NewShellTool builds the command tool. A zero Timeout means the 180-second
// default.
func NewShellTool(rt Runtime) *ShellTool {
	timeout := rt.Timeout
	if timeout == 0 {
		timeout = defaultShellTimeout
	}
	guard := rt.Guard
	if guard == nil {
		// A shell without a guard is not a configuration this tool offers:
		// forgetting to pass one would silently restore the old behaviour, so
		// the default is the strict one.
		guard = NewGuard(rt.Workspace, rt.Shared)
	}
	return &ShellTool{
		Timeout:         timeout,
		Workspace:       rt.Workspace,
		SharedWorkspace: rt.Shared,
		DenyPatterns:    defaultDenyPatterns,
		Guard:           guard,
		Capture:         rt.Capture,
	}
}

func (t *ShellTool) Name() string {
	return "bash"
}

func (t *ShellTool) Description() string {
	return "Execute a bash command. Use this for system operations, file manipulation, or running scripts. The command runs in a non-interactive shell."
}

func (t *ShellTool) Parameters() provider.ParameterSchema {
	return provider.ParameterSchema{
		Type: "object",
		Properties: map[string]provider.PropertySchema{
			"command": {
				Type:        "string",
				Description: "The bash command to execute (e.g., 'ls -la', 'cat file.txt')",
			},
		},
		Required: []string{"command"},
	}
}

func (t *ShellTool) Execute(ctx context.Context, params map[string]any) (string, error) {
	cmdStr, ok := params["command"].(string)
	if !ok {
		return "", fmt.Errorf("missing or invalid 'command' parameter")
	}

	// Deletion is policy and comes first: the guard answers with a stable
	// marker, and only an allowed delete reaches the denylist below.
	if t.Guard != nil {
		if f, blocked := t.Guard.Check(cmdStr); blocked {
			return "", f
		}
	}

	// Check command against deny patterns
	for _, dp := range t.DenyPatterns {
		if dp.Pattern.MatchString(cmdStr) {
			return "", fmt.Errorf("command blocked: matches dangerous pattern '%s'", dp.Name)
		}
	}

	return execShell(ctx, cmdStr, t.Workspace, t.Timeout, t.Capture)
}

// execShell runs one bash command with the given timeout. The command runs in
// its own process group so the timeout can kill the whole tree: killing only
// the direct child (bash) leaves grandchildren (e.g. apk, tail) alive, and they
// keep the output pipe open, which makes Wait() block forever and the agent
// loop hang. Policy checks (guard, denylist or read-only whitelist) belong to
// the calling tool and must run before this.
//
// Output goes through a Capture: the whole text is saved in the agent home, the
// result carries its prefix, and a timeout keeps whatever the command produced
// instead of discarding it.
func execShell(ctx context.Context, cmdStr, workspace string, timeout time.Duration, cap CaptureConfig) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, "bash", "-c", cmdStr)
	if timeout > 0 {
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	}

	if workspace != "" {
		absWorkspace, err := filepath.Abs(workspace)
		if err != nil {
			return "", fmt.Errorf("invalid workspace path: %w", err)
		}
		cmd.Dir = absWorkspace
	}

	sink, err := NewCapture(cap)
	if err != nil {
		// An unusable output directory must not fail the command itself: the
		// prefix still comes back, only the full-text path is missing.
		bodyOnly := cap
		bodyOnly.Dir = ""
		sink, _ = NewCapture(bodyOnly)
	}
	cmd.Stdout = sink
	cmd.Stderr = sink

	if err := cmd.Start(); err != nil {
		return "", fmt.Errorf("start command: %w", err)
	}

	// Watchdog: when the context deadline fires, SIGKILL the entire process
	// group (children included) so Wait() returns instead of blocking forever.
	done := make(chan struct{})
	if timeout > 0 {
		go func() {
			select {
			case <-ctx.Done():
				if cmd.Process != nil {
					_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
				}
			case <-done:
			}
		}()
	}

	err = cmd.Wait()
	close(done)

	body, fullPath, _, _ := sink.Finish()
	out := body
	if out != "" && !strings.HasSuffix(out, "\n") {
		out += "\n"
	}
	out += sink.Marker(fullPath)

	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return out + timeoutNote(timeout, fullPath), fmt.Errorf("command timed out after %s", timeout)
		}
		return out, fmt.Errorf("command failed: %w", err)
	}

	return out, nil
}

// timeoutSeconds renders a limit the way the marker must read: whole seconds,
// rounded up, so a sub-second test limit is "1s" rather than "0s" (N5).
func timeoutSeconds(timeout time.Duration) int {
	if timeout <= 0 {
		return 0
	}
	return int((timeout + time.Second - 1) / time.Second)
}

// timeoutNote is the second half of a timeout result: the limit that fired,
// that the command is not running any more, and where its full output lives —
// the three things a caller needs to tell "timed out" from "finished".
func timeoutNote(timeout time.Duration, fullPath string) string {
	where := fullPath
	if where == "" {
		where = "(本次调用未保存全文)"
	}
	return fmt.Sprintf("[timeout] 命令超过 %ds 上限，已终止；已产生的输出保留在上面；全文：%s\n",
		timeoutSeconds(timeout), where)
}
