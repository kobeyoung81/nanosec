package tool

import (
	"sort"
	"strconv"
	"strings"
)

// This file answers the two questions a failed edit has to answer: where does
// the anchor occur (for an ambiguous match) and where was it probably meant to
// be (for a miss). Both are line-based because that is what the caller needs to
// act: a line number and the text around it.

// candidateTextLimit bounds one echoed line so a single long line cannot eat
// the tool-result budget. The marker and line numbers still survive.
const candidateTextLimit = 200

// lineIndex returns the start offset of every line in content. The first line
// starts at 0; a trailing newline does not produce an extra empty line.
func lineIndex(content string) []int {
	starts := []int{0}
	for i := 0; i < len(content); i++ {
		if content[i] == '\n' && i+1 < len(content) {
			starts = append(starts, i+1)
		}
	}
	return starts
}

// lineOf turns an offset into a 1-based line number, clamping to the file.
func lineOf(starts []int, off int) int {
	if len(starts) == 0 {
		return 1
	}
	idx := sort.Search(len(starts), func(i int) bool { return starts[i] > off }) - 1
	if idx < 0 {
		idx = 0
	}
	return idx + 1
}

// matchLines lists every line that starts an occurrence of anchor, ascending
// and de-duplicated. Occurrences do not overlap, matching strings.Count: a
// repeated single character is counted the way the tool already counts it, so
// the ambiguity report and the refusal agree.
func matchLines(content, anchor string) []int {
	if anchor == "" {
		return nil
	}
	starts := lineIndex(content)
	var lines []int
	seen := make(map[int]bool)
	for off := 0; off <= len(content); {
		i := strings.Index(content[off:], anchor)
		if i < 0 {
			break
		}
		line := lineOf(starts, off+i)
		if !seen[line] {
			seen[line] = true
			lines = append(lines, line)
		}
		next := off + i + len(anchor)
		if next <= off {
			break
		}
		off = next
	}
	sort.Ints(lines)
	return lines
}

// candidate is one "did you mean this line" entry: the line, its number, and
// the lines around it so the difference is visible without opening the file.
type candidate struct {
	line      int
	text      string
	score     int
	before    string
	after     string
	hasBefore bool
	hasAfter  bool
}

// closestLines returns up to max lines of content ordered by similarity to the
// anchor's first line: shared byte 3-grams descending, line number ascending.
// The measure is deliberately byte-level (no tokenizer): it is linear per line,
// deterministic on ties, and lines that share no three consecutive bytes score
// zero, which is exactly the shape of the "one character off" miss this exists
// for. An anchor whose probe line is shorter than three bytes degrades to
// single-byte overlap so the ranking does not collapse to line order.
func closestLines(content, anchor string, max int) []candidate {
	probe := firstNonEmptyLine(anchor)
	if probe == "" || max <= 0 || content == "" {
		return nil
	}
	// Both sides are cut with the same width: a one-byte probe compared against
	// three-byte grams would score zero on every line.
	width := 3
	if len(probe) < width {
		width = 1
	}
	grams := gramSet(probe, width)

	starts := lineIndex(content)
	var out []candidate
	for i, start := range starts {
		end := len(content)
		if i+1 < len(starts) {
			end = starts[i+1] - 1
		}
		text := content[start:end]
		score := overlap(grams, gramSet(text, width))
		out = append(out, candidate{line: i + 1, text: text, score: score})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].score != out[j].score {
			return out[i].score > out[j].score
		}
		return out[i].line < out[j].line
	})
	if len(out) > max {
		out = out[:max]
	}
	lines := make([]string, len(starts))
	for i, start := range starts {
		end := len(content)
		if i+1 < len(starts) {
			end = starts[i+1] - 1
		}
		lines[i] = content[start:end]
	}
	for i := range out {
		n := out[i].line
		if n > 1 {
			out[i].before = truncateLine(lines[n-2])
			out[i].hasBefore = true
		}
		if n < len(lines) {
			out[i].after = truncateLine(lines[n])
			out[i].hasAfter = true
		}
		out[i].text = truncateLine(out[i].text)
	}
	return out
}

// firstNonEmptyLine is the probe for the similarity measure: the anchor's first
// non-empty line. A multi-line anchor is compared by where it starts; the
// candidates are lines, not blocks.
func firstNonEmptyLine(anchor string) string {
	for _, line := range strings.Split(anchor, "\n") {
		if line = strings.TrimRight(line, "\r"); line != "" {
			return line
		}
	}
	return ""
}

// gramSet counts the byte n-grams of line.
func gramSet(line string, n int) map[string]int {
	grams := make(map[string]int, len(line))
	for i := 0; i+n <= len(line); i++ {
		grams[line[i:i+n]]++
	}
	return grams
}

// overlap is a multiset intersection: a gram repeated on both sides counts once
// per repetition, so a line with the anchor twice still outranks one with it.
func overlap(a, b map[string]int) int {
	score := 0
	for gram, count := range a {
		if other, ok := b[gram]; ok {
			if other < count {
				score += other
			} else {
				score += count
			}
		}
	}
	return score
}

func truncateLine(line string) string {
	line = strings.TrimRight(line, "\r")
	if len(line) <= candidateTextLimit {
		return line
	}
	cut := candidateTextLimit
	for cut > 0 && !utf8Start(line[cut]) {
		cut--
	}
	return line[:cut] + "…"
}

// utf8Start reports whether b can begin a UTF-8 sequence.
func utf8Start(b byte) bool { return b&0xC0 != 0x80 }

// renderCandidate renders one candidate with its neighbours: the matching line
// is marked with ">", the context lines are indented by two spaces so a reader
// (and a test) can tell which one was picked.
func renderCandidate(c candidate) []string {
	lines := []string{"> " + strconv.Itoa(c.line) + ": " + c.text}
	if c.hasBefore {
		lines = append(lines, "  "+strconv.Itoa(c.line-1)+": "+c.before)
	}
	if c.hasAfter {
		lines = append(lines, "  "+strconv.Itoa(c.line+1)+": "+c.after)
	}
	return lines
}

// renderClosest renders the "closest lines" block, heading included. The block
// is empty (nil) when there is nothing to offer, so an empty file reports only
// the marker.
func renderClosest(cands []candidate) []string {
	if len(cands) == 0 {
		return nil
	}
	out := []string{"closest lines:"}
	for _, c := range cands {
		out = append(out, renderCandidate(c)...)
	}
	return out
}

// renderLines renders the ambiguity block: at most 50 line numbers on one
// "lines:" line plus a "total:" line when the match is longer. The cap keeps a
// pathological anchor (a single space) from filling the result budget.
func renderLines(lines []int) []string {
	if len(lines) == 0 {
		return nil
	}
	shown := lines
	var total string
	if len(shown) > 50 {
		total = "total: " + strconv.Itoa(len(shown))
		shown = shown[:50]
	}
	parts := make([]string, len(shown))
	for i, n := range shown {
		parts[i] = strconv.Itoa(n)
	}
	out := []string{"lines: " + strings.Join(parts, ", ")}
	if total != "" {
		out = append(out, total)
	}
	return out
}
