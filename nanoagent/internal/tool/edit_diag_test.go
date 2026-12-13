package tool

import (
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

// A 40-byte probe line. Long enough that changing one byte costs at most three
// trigrams, which is what makes "one character off" rank above everything else.
const diagAnchor = "abcdefghijklmnopqrstuvwxyz0123456789ABCD"

// diagFiller shares no three consecutive bytes with diagAnchor, so every line
// that does not contain a mutated copy of the anchor scores zero.
const diagFiller = "########################################"

func diagFile(t *testing.T, mutate map[int]string) string {
	t.Helper()
	lines := make([]string, 100)
	for i := range lines {
		lines[i] = diagFiller
	}
	for at, text := range mutate {
		lines[at-1] = text
	}
	return strings.Join(lines, "\n")
}

func TestLineIndexAndLineOf(t *testing.T) {
	cases := []struct {
		content string
		offsets []int
		lines   []int
	}{
		{"", []int{0}, []int{1}},
		{"a", []int{0}, []int{1}},
		{"a\nb", []int{0, 2}, []int{1, 2}},
		{"a\nb\n", []int{0, 2}, []int{1, 2}},
	}
	for _, tc := range cases {
		starts := lineIndex(tc.content)
		if len(starts) != len(tc.offsets) {
			t.Fatalf("%q: offsets %v, want %v", tc.content, starts, tc.offsets)
		}
		for i := range starts {
			if starts[i] != tc.offsets[i] {
				t.Fatalf("%q: offsets %v, want %v", tc.content, starts, tc.offsets)
			}
		}
		for i, off := range tc.offsets {
			if got := lineOf(starts, off); got != tc.lines[i] {
				t.Errorf("%q: lineOf(%d) = %d, want %d", tc.content, off, got, tc.lines[i])
			}
		}
	}
	// An offset past the end stays on the last line instead of panicking.
	if got := lineOf(lineIndex("a\nb"), 100); got != 2 {
		t.Errorf("lineOf past EOF = %d, want 2", got)
	}
}

func TestMatchLines_Ascending(t *testing.T) {
	lines := make([]string, 140)
	for i := range lines {
		lines[i] = "line " + strconv.Itoa(i+1)
	}
	for _, at := range []int{5, 88, 140} {
		lines[at-1] = "NEEDLE"
	}
	got := matchLines(strings.Join(lines, "\n"), "NEEDLE")
	want := []int{5, 88, 140}
	if len(got) != len(want) {
		t.Fatalf("matchLines = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("matchLines = %v, want %v", got, want)
		}
	}
}

func TestMatchLines_Capped50(t *testing.T) {
	lines := make([]string, 200)
	for i := range lines {
		lines[i] = "hit " + strconv.Itoa(i+1)
	}
	rendered := renderLines(matchLines(strings.Join(lines, "\n"), "hit"))
	if len(rendered) != 2 {
		t.Fatalf("rendered %d lines, want 2: %v", len(rendered), rendered)
	}
	if !strings.HasPrefix(rendered[0], "lines: ") {
		t.Errorf("first line %q does not start with 'lines: '", rendered[0])
	}
	numbers := strings.Split(strings.TrimPrefix(rendered[0], "lines: "), ", ")
	if len(numbers) != 50 {
		t.Errorf("listed %d line numbers, want 50", len(numbers))
	}
	if last := numbers[len(numbers)-1]; last != "50" {
		t.Errorf("last listed line = %s, want 50", last)
	}
	if rendered[1] != "total: 200" {
		t.Errorf("second line = %q, want total: 200", rendered[1])
	}
	// 50 listed lines plus the one "total:" line: at most 51 entries.
	if len(rendered) > 2 || len(numbers) > 50 {
		t.Errorf("%d listed lines in %d rendered lines, want at most 50 + total", len(numbers), len(rendered))
	}
}

// TestMatchLines_AfterPriorEdit is AC-34: an earlier edit in the same batch
// merged five lines into one, so the ambiguous match the next edit finds is
// reported against the buffer that edit sees, not against the original file.
func TestMatchLines_AfterPriorEdit(t *testing.T) {
	before := "a1\na2\na3\na4\nb5\nb6\nb7\nb8\nb9\nMATCH\n"
	if got := matchLines(before, "MATCH"); len(got) != 1 || got[0] != 10 {
		t.Fatalf("before the edit: %v, want [10]", got)
	}
	after := strings.Replace(before, "b5\nb6\nb7\nb8\nb9\n", "b\n", 1)
	if got := matchLines(after, "MATCH"); len(got) != 1 || got[0] != 6 {
		t.Fatalf("after the edit: %v, want [6]", got)
	}
}

func TestMatchLines_LiteralMeta(t *testing.T) {
	content := "abc\nzzz\na.c\n"
	got := matchLines(content, "a.c")
	if len(got) != 1 || got[0] != 3 {
		t.Fatalf("matchLines(a.c) = %v, want [3] (the dot is literal)", got)
	}
}

func TestClosestLines_UniqueNear(t *testing.T) {
	// One character off, at line 42 of 100.
	near := diagAnchor[:37] + "X" + diagAnchor[38:]
	cands := closestLines(diagFile(t, map[int]string{42: near}), diagAnchor, 3)
	if len(cands) == 0 {
		t.Fatal("no candidates")
	}
	if cands[0].line != 42 {
		t.Fatalf("closest line = %d, want 42", cands[0].line)
	}
	if !cands[0].hasBefore || !cands[0].hasAfter {
		t.Fatalf("candidate at 42 lacks context: %+v", cands[0])
	}
	rendered := strings.Join(renderCandidate(cands[0]), "\n")
	for _, want := range []string{"> 42: ", "41: ", "43: "} {
		if !strings.Contains(rendered, want) {
			t.Errorf("rendered candidate lacks %q:\n%s", want, rendered)
		}
	}
}

func TestClosestLines_ExactlyThree(t *testing.T) {
	cands := closestLines(diagFile(t, nil), diagAnchor, 3)
	if len(cands) != 3 {
		t.Fatalf("got %d candidates, want 3", len(cands))
	}
}

func TestClosestLines_Order(t *testing.T) {
	// Same probe line changed by 1, 3 and 6 bytes: every changed byte costs at
	// most three trigrams, so the overlap strictly decreases and the order is
	// the same on every run.
	one := diagAnchor[:37] + "X" + diagAnchor[38:]
	three := diagAnchor[:20] + "XYZ" + diagAnchor[23:]
	six := diagAnchor[:10] + "UVWXYZ" + diagAnchor[16:]
	content := diagFile(t, map[int]string{10: one, 40: three, 70: six})
	cands := closestLines(content, diagAnchor, 3)
	if len(cands) != 3 {
		t.Fatalf("got %d candidates, want 3", len(cands))
	}
	for i, want := range []int{10, 40, 70} {
		if cands[i].line != want {
			t.Fatalf("candidate %d is line %d, want %d (all: %v)", i, cands[i].line, want, cands)
		}
	}
	if cands[0].score <= cands[1].score || cands[1].score <= cands[2].score {
		t.Errorf("scores do not decrease: %d, %d, %d", cands[0].score, cands[1].score, cands[2].score)
	}
}

func TestClosestLines_EdgeContext(t *testing.T) {
	first := diagAnchor[:37] + "X" + diagAnchor[38:]
	cands := closestLines(diagFile(t, map[int]string{1: first}), diagAnchor, 1)
	if len(cands) != 1 || cands[0].line != 1 {
		t.Fatalf("candidates = %v, want line 1", cands)
	}
	if cands[0].hasBefore {
		t.Error("line 1 must not offer a line before it")
	}
	if !cands[0].hasAfter {
		t.Error("line 1 of 100 must offer the line after it")
	}

	last := diagAnchor[:37] + "X" + diagAnchor[38:]
	cands = closestLines(diagFile(t, map[int]string{100: last}), diagAnchor, 1)
	if len(cands) != 1 || cands[0].line != 100 {
		t.Fatalf("candidates = %v, want line 100", cands)
	}
	if cands[0].hasAfter {
		t.Error("the last line must not offer a line after it")
	}
	if !cands[0].hasBefore {
		t.Error("the last line of 100 must offer the line before it")
	}
}

func TestClosestLines_TwoLineFile(t *testing.T) {
	content := "first line\nsecond line"
	cands := closestLines(content, diagAnchor, 3)
	if len(cands) != 2 {
		t.Fatalf("got %d candidates from a two-line file, want 2", len(cands))
	}
}

func TestClosestLines_EmptyFile(t *testing.T) {
	cands := closestLines("", diagAnchor, 3)
	if len(cands) != 0 {
		t.Fatalf("got %d candidates from an empty file, want 0", len(cands))
	}
	if block := renderClosest(cands); block != nil {
		t.Errorf("empty file rendered a block: %v", block)
	}
}

func TestClosestLines_ShortAnchor(t *testing.T) {
	// A one-byte probe cannot produce a trigram; falling back to single bytes
	// keeps the line that actually contains it on top instead of ranking by
	// line number alone.
	content := "###\n###\n#z#\n###"
	cands := closestLines(content, "z", 1)
	if len(cands) != 1 || cands[0].line != 3 {
		t.Fatalf("candidates = %v, want line 3", cands)
	}
}

// TestClosestLines_LongLineTruncated keeps one runaway line from spending the
// whole result budget: the echo is cut and marked, the line number survives.
func TestClosestLines_LongLineTruncated(t *testing.T) {
	long := strings.Repeat("a", candidateTextLimit+50)
	cands := closestLines(long+"\ntail", strings.Repeat("a", 40), 1)
	if len(cands) != 1 {
		t.Fatalf("got %d candidates, want 1", len(cands))
	}
	if len(cands[0].text) > candidateTextLimit+len("…") {
		t.Errorf("echoed %d bytes, want at most %d", len(cands[0].text), candidateTextLimit+len("…"))
	}
	if !strings.HasSuffix(cands[0].text, "…") {
		t.Errorf("truncated echo lacks the marker: %q", cands[0].text)
	}
}

// TestClosestLines_CJKStaysValidUTF8 pins the cut to a rune boundary: CJK text
// is three bytes per character, so a byte-count cut lands mid-character.
func TestClosestLines_CJKStaysValidUTF8(t *testing.T) {
	line := strings.Repeat("中", candidateTextLimit)
	cands := closestLines(line, "中中中", 1)
	if len(cands) != 1 {
		t.Fatalf("got %d candidates, want 1", len(cands))
	}
	if !utf8.ValidString(cands[0].text) {
		t.Errorf("the echoed line is not valid UTF-8: %q", cands[0].text)
	}
}

// TestClosestLines_MultiLineAnchorUsesFirstNonEmptyLine pins the probe: a
// multi-line anchor that starts with a blank line is still compared by a line
// that has content.
func TestClosestLines_MultiLineAnchorUsesFirstNonEmptyLine(t *testing.T) {
	cands := closestLines("###\nabcxyz\n###", "\nabcxyz\nmore", 1)
	if len(cands) != 1 || cands[0].line != 2 {
		t.Fatalf("candidates = %v, want line 2", cands)
	}
}

func TestLineOfClampsNegative(t *testing.T) {
	if got := lineOf(lineIndex("a\nb"), -1); got != 1 {
		t.Errorf("lineOf(-1) = %d, want 1", got)
	}
}
