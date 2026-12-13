package tool

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// The deletion guard decides, before a process starts, whether a command may
// delete something. It is a policy layer: it does not run anything, it only
// reads the command line. The rule is enumeration-proof ("反枚举"): every
// segment of the command line is inspected, and a standalone `rm` word anywhere
// in it enters judgement — a wrappper list would be open-ended (`env`, `!`,
// `exec`, `strace`, `until`, … are only today's examples), so the exception is
// the small closed set of pure-text commands instead.
const (
	// MarkerRFRM refuses a forced recursive delete (`rm -rf` and its spellings).
	MarkerRFRM = "rm_rf_blocked"
	// MarkerUnresolved refuses a target the guard cannot resolve statically.
	MarkerUnresolved = "rm_unresolved_target"
	// MarkerOutside refuses a target outside the workspace and the temp dir.
	MarkerOutside = "rm_outside_scope"
	// MarkerProtected refuses a target inside a protected path.
	MarkerProtected = "rm_protected_path"

	// guardMaxDepth bounds how many nested `-c`/`eval` strings are parsed.
	guardMaxDepth = 4
	// guardTempDir is the only temp root: $TMPDIR is not consulted.
	guardTempDir = "/tmp"
)

// Guard judges deletion commands for one agent home.
type Guard struct {
	workspace  string // the agent home; "" means "no workspace root, only /tmp"
	sharedRoot string // resolved shared workspace root; "" when unknown
	tmp        string
}

// NewGuard builds a guard. workspace is the agent home (empty when the runtime
// does not restrict work to it), sharedRoot the resolved shared workspace.
func NewGuard(workspace, sharedRoot string) *Guard {
	return &Guard{workspace: guardRoot(workspace), sharedRoot: guardRoot(sharedRoot), tmp: guardTempDir}
}

// guardRoot normalizes a root to an absolute, symlink-free path.
func guardRoot(p string) string {
	if p == "" {
		return ""
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return resolved
	}
	return filepath.Clean(abs)
}

// Finding is one refusal: the closed-set marker and the human-readable reason.
// The marker is what a caller greps; the reason names the flag spelling, the
// target or the protected path that triggered it.
type Finding struct {
	Marker string
	Reason string
}

// Error renders the finding the way a tool result shows it.
func (f Finding) Error() string { return f.Marker + ": " + f.Reason }

// Check reports whether cmd deletes something it may not. The second result is
// false when the command either does not delete or deletes only inside the
// allowed roots.
func (g *Guard) Check(cmd string) (Finding, bool) {
	return g.check(cmd, 0)
}

func (g *Guard) check(cmd string, depth int) (Finding, bool) {
	if depth > guardMaxDepth {
		return Finding{MarkerUnresolved, fmt.Sprintf(
			"the script nested in this command is deeper than %d levels, so its targets cannot be resolved statically", guardMaxDepth)}, true
	}
	cwd := g.workspace
	cwdBroken := false
	for _, seg := range guardSegments(cmd) {
		words := stripGuardReserved(splitSegmentFields(seg))
		if len(words) == 0 {
			continue
		}
		if words[0] == "cd" {
			var ok bool
			cwd, ok = g.changeDir(cwd, words)
			if !ok {
				cwdBroken = true
			}
			continue
		}
		if words[0] == "pushd" || words[0] == "popd" {
			// A directory stack cannot be followed statically. `pushd` also
			// changes the working directory, so judging a later delete against
			// the old one would be a guess in the wrong direction (reviewer's
			// B3: pushd into an outside directory then delete was allowed).
			cwdBroken = true
			continue
		}
		if f, blocked := g.judgeSegment(words, cwd, cwdBroken, depth); blocked {
			return f, true
		}
	}
	return Finding{}, false
}

// changeDir tracks a leading `cd` so the targets that follow resolve against
// the directory it selects. The second result is false when the directory
// cannot be read: a later delete is then unresolvable rather than guessed.
func (g *Guard) changeDir(cwd string, words []string) (string, bool) {
	if len(words) != 2 || cwd == "" {
		return "", false
	}
	dir := words[1]
	if strings.ContainsAny(dir, "`") {
		return "", false
	}
	if dir == "~" || strings.HasPrefix(dir, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", false
		}
		dir = filepath.Join(home, strings.TrimPrefix(strings.TrimPrefix(dir, "~"), "/"))
	} else if dir == "$HOME" || dir == "${HOME}" {
		dir = os.Getenv("HOME")
	} else if strings.Contains(dir, "$") {
		// Any other expansion leaves the directory unknown, and an unknown
		// working directory makes a later delete unresolvable.
		return "", false
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(cwd, dir)
	}
	return filepath.Clean(dir), true
}

// assignmentName returns NAME for a word that is a `NAME=value` assignment, or
// "" when the word is not one.
func assignmentName(word string) string {
	eq := strings.IndexByte(word, '=')
	if eq <= 0 {
		return ""
	}
	for i := 0; i < eq; i++ {
		c := word[i]
		switch {
		case c == '_':
		case c >= 'a' && c <= 'z':
		case c >= 'A' && c <= 'Z':
		case c >= '0' && c <= '9' && i > 0:
		default:
			return ""
		}
	}
	return word[:eq]
}

// guardBalancedSpan reads one substitution that starts at the beginning of s and
// returns the script inside it plus how many bytes of s it consumed.
func guardBalancedSpan(s, open, close string) (string, int) {
	if !strings.HasPrefix(s, open) {
		return "", 0
	}
	if open == close {
		if end := strings.Index(s[len(open):], close); end >= 0 {
			return s[len(open) : len(open)+end], len(open) + end + len(close)
		}
		return s[len(open):], len(s)
	}
	depth := 0
	for i := 0; i+len(open) <= len(s); i++ {
		switch {
		case strings.HasPrefix(s[i:], open):
			depth++
			i += len(open) - 1
		case strings.HasPrefix(s[i:], close):
			depth--
			if depth == 0 {
				return s[len(open):i], i + len(close)
			}
			i += len(close) - 1
		}
	}
	return s[len(open):], len(s)
}

// leadingAssignments strips the `NAME=value` prefixes of a segment and judges
// every command substitution or backtick span in their values as a nested
// script. It returns the words that remain (the actual command), or a finding
// when the value deletes something the guard refuses.
func (g *Guard) leadingAssignments(words []string, depth int) ([]string, Finding, bool) {
	for len(words) > 0 && assignmentName(words[0]) != "" {
		text := strings.Join(words, " ")
		eq := strings.IndexByte(text, '=')
		value := text[eq+1:]
		inner, consumed := "", 0
		switch {
		case strings.HasPrefix(value, "$("):
			inner, consumed = guardBalancedSpan(value, "$(", ")")
		case strings.HasPrefix(value, "`"):
			inner, consumed = guardBalancedSpan(value, "`", "`")
		}
		if consumed > 0 {
			if f, blocked := g.check(inner, depth+1); blocked {
				return nil, f, true
			}
			words = strings.Fields(text[eq+1+consumed:])
			continue
		}
		// `NAME=word`: the assignment ends at the first blank.
		rest := value
		if i := strings.IndexAny(rest, " \t\n"); i >= 0 {
			rest = rest[i:]
		} else {
			rest = ""
		}
		words = strings.Fields(rest)
	}
	return words, Finding{}, false
}

// judgeSegment decides one shell segment. Precedence inside the segment:
// a pure-text command is exempt, a nested `-c`/`eval` script is parsed one
// level down, an inline interpreter script that names rm is unresolvable, and
// otherwise the first standalone `rm` word is judged.
func (g *Guard) judgeSegment(words []string, cwd string, cwdBroken bool, depth int) (Finding, bool) {
	if pureTextCommand(words) {
		return Finding{}, false
	}
	// A leading `NAME=value` prefix is not the command name. Treating one as a
	// runtime-expanded command refused `t0=$(date +%s); date -u +%s` whole, with a
	// message about the assignment and no rm in sight (AC-20, review P1). The
	// value is still judged: `X=$(rm -f f)` deletes, and bash -c "$CMD_RM" still
	// fails closed one level down because there the expansion IS the command.
	rest, prefixFinding, prefixBlocked := g.leadingAssignments(words, depth)
	if prefixBlocked {
		return prefixFinding, true
	}
	if len(rest) == 0 {
		return Finding{}, false
	}
	words = rest
	// A command whose own name is a runtime expansion cannot be read at all
	// (AC-12's `bash -c "$CMD_RM"`): fail closed rather than assume it is
	// harmless.
	if guardDynamicWord(words[0]) {
		return Finding{MarkerUnresolved, fmt.Sprintf(
			"the command %s is a runtime expansion, so what it runs cannot be resolved statically", words[0])}, true
	}
	if script, ok := guardNestedScript(words); ok {
		return g.check(script, depth+1)
	}
	if name, ok := guardInterpreterMentionsRm(words); ok {
		return Finding{MarkerUnresolved, fmt.Sprintf(
			"%s runs an inline script that names rm, so the targets it deletes cannot be resolved statically", name)}, true
	}
	rm := guardRmIndex(words)
	if rm < 0 {
		return Finding{}, false
	}
	if cwdBroken {
		return Finding{MarkerUnresolved, fmt.Sprintf(
			"the working directory of %s cannot be resolved statically, so what this delete targets is unknown", strings.Join(words, " "))}, true
	}
	// `xargs rm` takes its targets from stdin: recognition itself fails before
	// any flag is looked at, so it is reported as unresolvable.
	for _, w := range words[:rm] {
		if guardWord(w) == "xargs" {
			return Finding{MarkerUnresolved,
				"xargs feeds rm from standard input, so the targets cannot be resolved statically"}, true
		}
	}
	return g.judgeRm(words, rm, cwd)
}

// rmArgs is what `rm` was given: its flags and the targets that follow them.
type rmArgs struct {
	flags     []string
	targets   []string
	force     bool
	recursive bool
	forced    bool
	badFlag   string
}

// parseRmArgs reads rm's own arguments. Only rm's documented flags are
// understood; anything else keeps the command unresolvable instead of being
// passed over.
func parseRmArgs(args []string) rmArgs {
	var a rmArgs
	// rm accepts its flags in any position - before, between and after the
	// targets - so every word is read before the verdict is formed. Stopping at
	// the first target turned `rm dir -rf` into a delete of a file called "-rf"
	// and let the forced flag through; computing `forced` while scanning did the
	// same for `rm -f -r`, because recursive was still false when -f was seen.
	for i := 0; i < len(args); i++ {
		w := args[i]
		if w == "--" {
			a.targets = append(a.targets, args[i+1:]...)
			break
		}
		if len(w) > 1 && strings.HasPrefix(w, "-") {
			if strings.HasPrefix(w, "--") {
				switch w {
				case "--recursive":
					a.recursive = true
				case "--force":
					a.force = true
				default:
					if a.badFlag == "" {
						a.badFlag = w
					}
				}
				a.flags = append(a.flags, w)
				continue
			}
			for _, c := range w[1:] {
				switch c {
				case 'r', 'R':
					a.recursive = true
				case 'f':
					a.force = true
				case 'd', 'v', 'i', 'I':
					// Non-destructive modifiers: they change interaction, not
					// what gets deleted.
				default:
					if a.badFlag == "" {
						a.badFlag = w
					}
				}
			}
			a.flags = append(a.flags, w)
			continue
		}
		a.targets = append(a.targets, w)
	}
	a.forced = a.force && a.recursive
	return a
}

// guardTarget is one target of a delete, before and after resolution.
type guardTarget struct {
	Raw  string
	Path string
}

// judgeRm applies FR-2's order to one rm invocation: forced recursion, then an
// unreadable flag or target, then scope, then the protected paths. Only the
// first hit is reported (FR-3).
func (g *Guard) judgeRm(words []string, rm int, cwd string) (Finding, bool) {
	a := parseRmArgs(words[rm+1:])
	if a.forced {
		return Finding{MarkerRFRM, fmt.Sprintf("forced recursive delete (%s) of %s is not allowed: run rm without -f, or delete the files inside it one by one",
			strings.Join(a.flags, " "), guardTargetsText(a.targets))}, true
	}
	if a.badFlag != "" {
		return Finding{MarkerUnresolved, fmt.Sprintf("rm flag %s cannot be resolved statically (%s)", a.badFlag, strings.Join(words, " "))}, true
	}
	if len(a.targets) == 0 {
		return Finding{}, false
	}
	targets, f, blocked := g.resolveTargets(cwd, a.targets)
	if blocked {
		return f, true
	}
	for _, t := range targets {
		if !g.inScope(t.Path) {
			return Finding{MarkerOutside, fmt.Sprintf(
				"target %s resolves to %s, which is outside the workspace and %s", t.Raw, t.Path, g.tmp)}, true
		}
	}
	for _, t := range targets {
		if hit, ok := g.protectedBy(t); ok {
			return Finding{MarkerProtected, fmt.Sprintf(
				"target %s is the protected path %s (agent identity/state or the shared workspace link)", t.Raw, hit)}, true
		}
	}
	return Finding{}, false
}

func guardTargetsText(targets []string) string {
	if len(targets) == 0 {
		return "(no target)"
	}
	return strings.Join(targets, " ")
}

// resolveTargets turns rm's target words into real paths. A target carrying a
// runtime expansion the guard cannot evaluate is refused as a whole: deleting
// part of a command's targets would leave an unexplainable state (A-5).
func (g *Guard) resolveTargets(cwd string, raws []string) ([]guardTarget, Finding, bool) {
	var out []guardTarget
	for _, raw := range raws {
		if raw == "" {
			continue
		}
		if strings.Contains(raw, "<<") {
			return nil, Finding{MarkerUnresolved, fmt.Sprintf(
				"target %s comes from a here-document, which cannot be resolved statically", raw)}, true
		}
		expanded, ok := guardExpandHome(raw)
		if !ok {
			return nil, Finding{MarkerUnresolved, fmt.Sprintf(
				"target %s contains a runtime expansion that cannot be resolved statically (only $HOME and ~ are expanded)", raw)}, true
		}
		if cwd == "" && !filepath.IsAbs(expanded) {
			return nil, Finding{MarkerUnresolved, fmt.Sprintf(
				"target %s depends on a working directory this command changes in a way that cannot be resolved statically", raw)}, true
		}
		paths := []string{expanded}
		if guardHasGlob(expanded) {
			pattern := expanded
			if !filepath.IsAbs(pattern) {
				pattern = filepath.Join(cwd, pattern)
			}
			matches, err := filepath.Glob(pattern)
			if err != nil {
				return nil, Finding{MarkerUnresolved, fmt.Sprintf("target %s is a pattern that cannot be expanded (%v)", raw, err)}, true
			}
			if len(matches) == 0 {
				// rm with a pattern that matches nothing deletes nothing: not a
				// refusal (FR-2's "展开结果为空时按命令本身的语义处理").
				continue
			}
			paths = paths[:0]
			for _, m := range matches {
				if filepath.IsAbs(expanded) {
					paths = append(paths, m)
					continue
				}
				if rel, err := filepath.Rel(cwd, m); err == nil {
					paths = append(paths, rel)
				}
			}
		}
		for _, p := range paths {
			out = append(out, guardTarget{Raw: raw, Path: g.resolveOne(cwd, p, expanded)})
		}
	}
	return out, Finding{}, false
}

// resolveOne resolves one target path: relative paths against the command's
// working directory, a trailing slash against the directory it points at (so a
// link out of the workspace cannot be deleted through), an intermediate link
// against its real location, and a link target itself against where the link
// sits (deleting a link deletes the link, not what it points at).
func (g *Guard) resolveOne(cwd, p, original string) string {
	trailing := strings.HasSuffix(original, "/")
	if !filepath.IsAbs(p) {
		p = filepath.Join(cwd, p)
	}
	p = filepath.Clean(p)
	if trailing {
		if real, err := filepath.EvalSymlinks(p); err == nil {
			return real
		}
		return p
	}
	dir, base := filepath.Split(p)
	if realDir, err := canonical(filepath.Clean(dir)); err == nil {
		return filepath.Join(realDir, base)
	}
	return p
}

// guardExpandHome expands the one expansion the guard understands: ~ and
// $HOME/${HOME}. Any other `$` or a backtick leaves the target unresolved.
func guardExpandHome(raw string) (string, bool) {
	if strings.Contains(raw, "`") || strings.Contains(raw, "$(") {
		return "", false
	}
	home := os.Getenv("HOME")
	if raw == "~" {
		return home, home != ""
	}
	if strings.HasPrefix(raw, "~/") {
		return filepath.Join(home, raw[2:]), home != ""
	}
	if strings.Contains(raw, "$HOME") || strings.Contains(raw, "${HOME}") {
		out := strings.ReplaceAll(raw, "${HOME}", home)
		out = strings.ReplaceAll(out, "$HOME", home)
		if strings.Contains(out, "$") {
			return "", false
		}
		return out, true
	}
	if strings.Contains(raw, "$") {
		return "", false
	}
	return raw, true
}

// guardHasGlob reports whether a target asks the shell to expand a pattern.
func guardHasGlob(p string) bool {
	return strings.ContainsAny(p, "*?[")
}

// inScope reports whether a resolved target sits inside the workspace (agent
// home) or the temp directory.
func (g *Guard) inScope(p string) bool {
	if g.workspace != "" && within(p, g.workspace) {
		return true
	}
	return within(p, g.tmp)
}

// protectedBy reports the protected path a target hits, if any. Protection is
// decided by the resolved target, not by its name: the agent directory and its
// ancestors, and the real shared workspace root.
func (g *Guard) protectedBy(t guardTarget) (string, bool) {
	real := t.Path
	if resolved, err := filepath.EvalSymlinks(t.Path); err == nil {
		real = resolved
	}
	if g.sharedRoot != "" && filepath.Clean(real) == g.sharedRoot {
		return g.sharedRoot, true
	}
	if g.workspace == "" {
		// Nothing to compare against: fall back to the link's own name so a
		// delete of sharedspace still fails closed.
		if g.sharedRoot == "" && filepath.Base(real) == "sharedspace" {
			return "sharedspace", true
		}
		return "", false
	}
	agentDir := filepath.Join(g.workspace, "agent")
	if within(real, agentDir) || within(agentDir, real) {
		return agentDir, true
	}
	return "", false
}

// guardReservedWords are the shell's control words: they name a position, not a
// command, so they are stripped from the front of a segment before the command
// word is read. The list is a convenience for readable reasons — judgement is
// enumeration-proof and does not depend on it being complete.
var guardReservedWords = map[string]bool{
	"if": true, "then": true, "else": true, "elif": true, "while": true,
	"do": true, "done": true, "for": true, "in": true, "case": true,
	"esac": true, "function": true, "!": true, "until": true, "select": true,
	"coproc": true, "time": true, "exec": true, "builtin": true, "command": true,
}

// guardPureTextCommands is the only exemption from judgement: commands that
// print, search or inspect. A `rm` inside their arguments is text they were
// asked to show or search for.
var guardPureTextCommands = map[string]bool{
	"echo": true, "printf": true, "grep": true, "ls": true, "cat": true,
	"head": true, "tail": true, "wc": true, "stat": true, "file": true,
	"pwd": true, "date": true,
}

// guardShells run a script handed to them as a string: that string is parsed
// one level down with the same rules.
var guardShells = map[string]bool{
	"bash": true, "sh": true, "zsh": true, "dash": true, "ksh": true, "ash": true,
}

// guardInlineInterpreters take their program on the command line (-c/-e), so a
// rm word in their arguments cannot be evaluated statically.
var guardInlineInterpreters = map[string]bool{
	"python": true, "python2": true, "python3": true, "node": true, "nodejs": true,
	"perl": true, "ruby": true, "awk": true, "gawk": true, "mawk": true, "nawk": true,
	"sed": true,
}

// stripGuardReserved removes leading control words.
func stripGuardReserved(words []string) []string {
	for len(words) > 0 && guardReservedWords[words[0]] {
		words = words[1:]
	}
	return words
}

// guardWord normalizes a command word: it drops the directory part, so
// /bin/rm and ./rm are rm.
func guardWord(w string) string {
	if i := strings.LastIndexByte(w, '/'); i >= 0 {
		return w[i+1:]
	}
	return w
}

// guardRmIndex is the first position of a standalone rm word, or -1.
func guardRmIndex(words []string) int {
	for i, w := range words {
		if guardWord(w) == "rm" {
			return i
		}
	}
	return -1
}

// pureTextCommand reports whether the segment only displays or searches text,
// which is the single exemption from judgement (A-3 ④). A command substitution
// that names rm is not text: it runs.
func pureTextCommand(words []string) bool {
	if len(words) == 0 || !guardPureTextCommands[guardWord(words[0])] {
		return false
	}
	if _, ok := guardSubstitutionMentionsRm(words); ok {
		return false
	}
	return true
}

// guardSubstitutionMentionsRm reports a command substitution or backtick span
// that names rm: the shell runs it, but the guard cannot see its targets.
func guardSubstitutionMentionsRm(words []string) (Finding, bool) {
	for _, w := range words {
		if !strings.Contains(w, "`") && !strings.Contains(w, "$(") {
			continue
		}
		if guardMentionsRm(w) {
			return Finding{MarkerUnresolved, fmt.Sprintf(
				"%s runs a command substitution that names rm, so its targets cannot be resolved statically", w)}, true
		}
	}
	return Finding{}, false
}

// guardNestedScript returns the script a shell/eval word carries. Everything
// after the script word belongs to the script: `eval rm -rf x` evaluates three
// words, and reading only the first one judged `rm` as a delete with no target
// and let the other two through (reviewer's B2). The same holds for `bash -c rm
// -rf x`, where the shell takes the next word as the command and hands the rest
// to it as arguments — fail closed rather than guess which word was meant.
func guardNestedScript(words []string) (string, bool) {
	for i, w := range words {
		base := guardWord(w)
		switch {
		case base == "eval":
			if i+1 < len(words) {
				return strings.Join(words[i+1:], " "), true
			}
			return "", false
		case guardShells[base]:
			for j := i + 1; j < len(words); j++ {
				t := words[j]
				if t == "--" {
					break
				}
				if strings.HasPrefix(t, "-") && (t == "-c" || (!strings.HasPrefix(t, "--") && strings.ContainsRune(t[1:], 'c'))) {
					if j+1 < len(words) {
						return strings.Join(words[j+1:], " "), true
					}
					return "", false
				}
			}
		}
	}
	return "", false
}

// guardInterpreterMentionsRm reports an interpreter whose inline program names
// rm: the program text is a string, not the shell's words, so nothing inside it
// can be resolved.
func guardInterpreterMentionsRm(words []string) (string, bool) {
	if len(words) == 0 {
		return "", false
	}
	name := guardWord(words[0])
	if !guardInlineInterpreters[name] {
		return "", false
	}
	for _, w := range words[1:] {
		if guardMentionsRm(w) {
			return name, true
		}
	}
	return "", false
}

// guardDynamicWord reports a word whose value only exists at runtime.
func guardDynamicWord(w string) bool {
	if strings.ContainsAny(w, "`") || strings.Contains(w, "$(") {
		return true
	}
	return strings.Contains(w, "$")
}

// guardMentionsRm reports whether s contains rm as a word of its own (so
// "charm" and "format" do not count).
func guardMentionsRm(s string) bool {
	for i := 0; i+1 < len(s); i++ {
		if s[i] != 'r' || s[i+1] != 'm' {
			continue
		}
		if i > 0 && guardWordByte(s[i-1]) {
			continue
		}
		if i+2 < len(s) && guardWordByte(s[i+2]) {
			continue
		}
		return true
	}
	return false
}

func guardWordByte(c byte) bool {
	switch {
	case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		return true
	case c == '_' || c == '-':
		return true
	}
	return false
}

// guardSegments splits a command line the way the shell separates simple
// commands: on ; & && | || newline, and on sub-shell, brace and command
// substitution brackets. Quotes and escapes protect their contents, and a
// ${...} expansion is one token rather than a brace group.
func guardSegments(cmd string) []string {
	var (
		segs    []string
		cur     strings.Builder
		quote   byte
		escaped bool
		inParam bool
	)
	flush := func() {
		segs = append(segs, cur.String())
		cur.Reset()
	}
	for i := 0; i < len(cmd); i++ {
		c := cmd[i]
		if inParam {
			cur.WriteByte(c)
			if c == '}' {
				inParam = false
			}
			continue
		}
		if escaped {
			cur.WriteByte(c)
			escaped = false
			continue
		}
		if quote == '\'' {
			cur.WriteByte(c)
			if c == '\'' {
				quote = 0
			}
			continue
		}
		if quote == '"' {
			cur.WriteByte(c)
			if c == '\\' {
				escaped = true
			} else if c == '"' {
				quote = 0
			}
			continue
		}
		switch c {
		case '\'', '"':
			quote = c
			cur.WriteByte(c)
		case '\\':
			escaped = true
			cur.WriteByte(c)
		case '\n', ';', '(', ')':
			flush()
		case '{':
			if i > 0 && cmd[i-1] == '$' {
				cur.WriteByte(c)
				inParam = true
				continue
			}
			flush()
		case '}':
			flush()
		case '&':
			flush()
			if i+1 < len(cmd) && cmd[i+1] == '&' {
				i++
			}
		case '|':
			flush()
			if i+1 < len(cmd) && (cmd[i+1] == '|' || cmd[i+1] == '&') {
				i++
			}
		default:
			cur.WriteByte(c)
		}
	}
	flush()
	return segs
}
