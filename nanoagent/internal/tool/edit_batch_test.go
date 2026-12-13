package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// The batch shape is the new contract, so these tests are written against the
// rendered text — that is what the model reads and what a caller can branch on.

func batchEdit(t *testing.T, path, oldText, newText string) map[string]any {
	t.Helper()
	return map[string]any{"path": path, "old_text": oldText, "new_text": newText}
}

func batchItems(items ...map[string]any) []any {
	out := make([]any, len(items))
	for i, item := range items {
		out[i] = item
	}
	return out
}

func batchRun(t *testing.T, tool *EditFileTool, params map[string]any) (string, error) {
	t.Helper()
	return tool.Execute(context.Background(), params)
}

func batchFail(t *testing.T, tool *EditFileTool, params map[string]any) string {
	t.Helper()
	out, err := batchRun(t, tool, params)
	if err == nil {
		t.Fatalf("expected a failure, got %q", out)
	}
	if out != "" {
		t.Errorf("a failed call returned a result too: %q", out)
	}
	return err.Error()
}

func TestParseEdits_FlatShape(t *testing.T) {
	req, failure := parseEdits(map[string]any{"path": "a.txt", "old_text": "x", "new_text": "y"})
	if failure != nil {
		t.Fatalf("unexpected failure: %+v", failure)
	}
	if req.multi {
		t.Error("the flat shape must not be marked multi")
	}
	if len(req.specs) != 1 {
		t.Fatalf("got %d specs, want 1", len(req.specs))
	}
	if got := req.specs[0]; got.path != "a.txt" || got.oldText != "x" || got.newText != "y" || got.index != 1 {
		t.Errorf("unexpected spec %+v", got)
	}

	// new_text may be omitted entirely: the old implementation read a missing
	// key as the empty string, and deleting text is a normal edit.
	req, failure = parseEdits(map[string]any{"path": "a.txt", "old_text": "x"})
	if failure != nil {
		t.Fatalf("unexpected failure without new_text: %+v", failure)
	}
	if req.specs[0].newText != "" {
		t.Errorf("missing new_text became %q, want an empty string", req.specs[0].newText)
	}
}

func TestEditBatch_SingleShapeSuccessText(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.txt")
	editFixture(t, dir, "a.txt", "hello world", 0o644)

	tool := &EditFileTool{Workspace: dir}
	out, err := batchRun(t, tool, batchEdit(t, path, "world", "Go"))
	if err != nil {
		t.Fatalf("edit: %v", err)
	}
	if out != "File edited successfully" {
		t.Errorf("success text changed: %q", out)
	}
	if got := readFixture(t, path); got != "hello Go" {
		t.Errorf("content = %q, want %q", got, "hello Go")
	}
}

func TestParseEdits_MultiShape(t *testing.T) {
	params := map[string]any{"edits": batchItems(
		batchEdit(t, "a.txt", "one", "1"),
		batchEdit(t, "a.txt", "two", "2"),
		batchEdit(t, "b.txt", "alpha", "A"),
		batchEdit(t, "c.txt", "red", "R"),
		batchEdit(t, "c.txt", "blue", "B"),
	)}
	req, failure := parseEdits(params)
	if failure != nil {
		t.Fatalf("unexpected failure: %+v", failure)
	}
	if !req.multi {
		t.Error("the container shape must be marked multi")
	}
	if len(req.specs) != 5 || req.count != 5 {
		t.Fatalf("got %d specs (count %d), want 5", len(req.specs), req.count)
	}
	wantPaths := []string{"a.txt", "a.txt", "b.txt", "c.txt", "c.txt"}
	wantOld := []string{"one", "two", "alpha", "red", "blue"}
	for i, spec := range req.specs {
		if spec.path != wantPaths[i] || spec.oldText != wantOld[i] || spec.index != i+1 {
			t.Errorf("spec %d = %+v, want %s/%s at index %d", i, spec, wantPaths[i], wantOld[i], i+1)
		}
	}
}

func TestParseEdits_MixedShape(t *testing.T) {
	one := batchItems(batchEdit(t, "a.txt", "x", "y"))
	for _, params := range []map[string]any{
		{"path": "a.txt", "old_text": "x", "new_text": "y", "edits": one},
		{"path": "a.txt", "edits": one},
		{"old_text": "x", "edits": one},
	} {
		_, failure := parseEdits(params)
		if failure == nil {
			t.Fatalf("mixed shape accepted: %v", params)
		}
		if failure.marker != markerMixedShape {
			t.Errorf("marker = %q, want %q", failure.marker, markerMixedShape)
		}
		if failure.index != 0 {
			t.Errorf("index = %d, want 0 (the call itself is malformed)", failure.index)
		}
	}
}

func TestParseEdits_DoubleEncoded(t *testing.T) {
	_, failure := parseEdits(map[string]any{"edits": `[{"path":"a.txt","old_text":"x","new_text":"y"}]`})
	if failure == nil {
		t.Fatal("a string edits value was accepted")
	}
	if failure.marker != markerMixedShape {
		t.Errorf("marker = %q, want %q", failure.marker, markerMixedShape)
	}
	if !strings.Contains(failure.msg, "array of objects") {
		t.Errorf("message does not say what the value should be: %q", failure.msg)
	}
}

func TestParseEdits_EmptyContainer(t *testing.T) {
	for _, edits := range []any{[]any{}, nil} {
		_, failure := parseEdits(map[string]any{"edits": edits})
		if failure == nil {
			t.Fatalf("an empty container was accepted: %#v", edits)
		}
		if failure.marker != markerNoEdits {
			t.Errorf("%#v: marker = %q, want %q", edits, failure.marker, markerNoEdits)
		}
	}
}

func TestParseEdits_MissingKeyInMulti(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.txt")
	editFixture(t, dir, "a.txt", "hello world", 0o644)

	tool := &EditFileTool{Workspace: dir}
	text := batchFail(t, tool, map[string]any{"edits": []any{
		batchEdit(t, path, "hello", "goodbye"),
		map[string]any{"path": path, "old_text": "world"},
	}})
	if !strings.Contains(text, markerMissingElement) {
		t.Errorf("error lacks %s:\n%s", markerMissingElement, text)
	}
	if !strings.Contains(text, "missing new_text") {
		t.Errorf("error does not name the missing key:\n%s", text)
	}
	if !strings.Contains(text, "1 of 2 edits failed") {
		t.Errorf("header does not count the malformed entry:\n%s", text)
	}
	if !strings.Contains(text, "2. ") || !strings.Contains(text, "未生效") {
		t.Errorf("error does not point at the second edit:\n%s", text)
	}
	if got := readFixture(t, path); got != "hello world" {
		t.Errorf("content changed to %q, want the file untouched", got)
	}
}

func TestParseEdits_MissingPathSingle(t *testing.T) {
	dir := t.TempDir()
	tool := &EditFileTool{Workspace: dir}
	text := batchFail(t, tool, map[string]any{"old_text": "x", "new_text": "y"})
	if !strings.Contains(text, "missing path") || !strings.Contains(text, markerMissingElement) {
		t.Errorf("unexpected error text: %q", text)
	}
}

func TestEditBatch_FiveEditsThreeFiles(t *testing.T) {
	dir := t.TempDir()
	editFixture(t, dir, "a.txt", "one\ntwo\nthree\nfour\n", 0o644)
	editFixture(t, dir, "b.txt", "alpha\nbeta\ngamma\n", 0o644)
	editFixture(t, dir, "c.txt", "red\ngreen\nblue\n", 0o644)

	tool := &EditFileTool{Workspace: dir}
	out, err := batchRun(t, tool, map[string]any{"edits": batchItems(
		batchEdit(t, "a.txt", "two", "TWO"),
		batchEdit(t, "a.txt", "four", "FOUR"),
		batchEdit(t, "b.txt", "alpha", "A"),
		batchEdit(t, "b.txt", "gamma", "G"),
		batchEdit(t, "c.txt", "green", "GREEN"),
	)})
	if err != nil {
		t.Fatalf("five edits: %v", err)
	}

	wantOut := "edited 5 of 5 edits\n1. a.txt:2\n2. a.txt:4\n3. b.txt:1\n4. b.txt:3\n5. c.txt:2"
	if out != wantOut {
		t.Errorf("result:\n%s\nwant:\n%s", out, wantOut)
	}
	for name, want := range map[string]string{
		"a.txt": "one\nTWO\nthree\nFOUR\n",
		"b.txt": "A\nbeta\nG\n",
		"c.txt": "red\nGREEN\nblue\n",
	} {
		if got := readFixture(t, filepath.Join(dir, name)); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
}

func TestEditBatch_ThreeEditsOneFile(t *testing.T) {
	dir := t.TempDir()
	editFixture(t, dir, "a.txt", "l1\nl2\nl3\nl4\nl5\nl6\n", 0o644)

	tool := &EditFileTool{Workspace: dir}
	out, err := batchRun(t, tool, map[string]any{"edits": batchItems(
		batchEdit(t, "a.txt", "l2", "X2"),
		batchEdit(t, "a.txt", "l4", "X4"),
		batchEdit(t, "a.txt", "l6", "X6"),
	)})
	if err != nil {
		t.Fatalf("three edits in one file: %v", err)
	}
	if got, want := readFixture(t, filepath.Join(dir, "a.txt")), "l1\nX2\nl3\nX4\nl5\nX6\n"; got != want {
		t.Errorf("content = %q, want %q", got, want)
	}
	lines := strings.Split(out, "\n")
	if len(lines) != 4 {
		t.Fatalf("result has %d lines, want 4:\n%s", len(lines), out)
	}
	seen := map[string]bool{}
	for _, line := range lines[1:] {
		at := line[strings.LastIndex(line, ":")+1:]
		if seen[at] {
			t.Errorf("line %s reported twice in:\n%s", at, out)
		}
		seen[at] = true
	}
	if !seen["2"] || !seen["4"] || !seen["6"] {
		t.Errorf("reported lines %v, want 2, 4 and 6", seen)
	}
}

func TestEditBatch_DeleteAndInsert(t *testing.T) {
	dir := t.TempDir()
	editFixture(t, dir, "a.txt", "keep\ndelete me\nexpand me\ntail\n", 0o644)

	tool := &EditFileTool{Workspace: dir}
	if _, err := batchRun(t, tool, map[string]any{"edits": batchItems(
		batchEdit(t, "a.txt", "delete me\n", ""),
		batchEdit(t, "a.txt", "expand me", "one\ntwo\nthree"),
	)}); err != nil {
		t.Fatalf("delete and insert: %v", err)
	}
	want := "keep\none\ntwo\nthree\ntail\n"
	if got := readFixture(t, filepath.Join(dir, "a.txt")); got != want {
		t.Errorf("content = %q, want %q", got, want)
	}
}

// TestEditBatch_Sequential is AC-11: the second edit finds text the first one
// produced, so the batch is applied in order rather than against one snapshot.
func TestEditBatch_Sequential(t *testing.T) {
	dir := t.TempDir()
	editFixture(t, dir, "a.txt", "foo\n", 0o644)

	tool := &EditFileTool{Workspace: dir}
	if _, err := batchRun(t, tool, map[string]any{"edits": batchItems(
		batchEdit(t, "a.txt", "foo", "bar"),
		batchEdit(t, "a.txt", "bar", "baz"),
	)}); err != nil {
		t.Fatalf("sequential edits: %v", err)
	}
	if got := readFixture(t, filepath.Join(dir, "a.txt")); got != "baz\n" {
		t.Errorf("content = %q, want %q", got, "baz\n")
	}
}

func TestEditBatch_SingleEntryMulti(t *testing.T) {
	dir := t.TempDir()
	editFixture(t, dir, "a.txt", "hello\n", 0o644)

	tool := &EditFileTool{Workspace: dir}
	out, err := batchRun(t, tool, map[string]any{"edits": batchItems(batchEdit(t, "a.txt", "hello", "bye"))})
	if err != nil {
		t.Fatalf("one-entry batch: %v", err)
	}
	if out == editSuccessText {
		t.Errorf("the batch shape answered with the single-shape constant")
	}
	if out != "edited 1 of 1 edits\n1. a.txt:1" {
		t.Errorf("result = %q", out)
	}
}

func TestEditBatch_KeyPresentEmptyReplacement(t *testing.T) {
	dir := t.TempDir()
	editFixture(t, dir, "a.txt", "keep\ndrop\ntail\n", 0o644)

	tool := &EditFileTool{Workspace: dir}
	out, err := batchRun(t, tool, map[string]any{"edits": batchItems(
		batchEdit(t, "a.txt", "drop\n", ""),
		map[string]any{"path": "a.txt", "old_text": "tail\n", "new_text": ""},
	)})
	if err != nil {
		t.Fatalf("empty replacements: %v", err)
	}
	if strings.Contains(out, "(") {
		t.Errorf("success text carries a marker: %q", out)
	}
	if got := readFixture(t, filepath.Join(dir, "a.txt")); got != "keep\n" {
		t.Errorf("content = %q, want %q", got, "keep\n")
	}
}

func TestEditBatch_OversizeAnchorInBatch(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a.txt", "b.txt", "c.txt"} {
		editFixture(t, dir, name, "keep me\n", 0o644)
	}

	tool := &EditFileTool{Workspace: dir}
	text := batchFail(t, tool, map[string]any{"edits": batchItems(
		batchEdit(t, "a.txt", "keep", "hold"),
		batchEdit(t, "b.txt", strings.Repeat("x", maxInlineWriteBytes+1), "y"),
		batchEdit(t, "c.txt", "keep", "hold"),
	)})
	if !strings.Contains(text, markerAnchorTooLong) {
		t.Errorf("error lacks %s:\n%s", markerAnchorTooLong, text)
	}
	if !strings.Contains(text, "2. b.txt 未生效") {
		t.Errorf("error does not blame the second edit:\n%s", text)
	}
	for _, name := range []string{"a.txt", "b.txt", "c.txt"} {
		if got := readFixture(t, filepath.Join(dir, name)); got != "keep me\n" {
			t.Errorf("%s changed to %q", name, got)
		}
	}
}

func TestEditBatch_ValidationTouchesNothing(t *testing.T) {
	dir := t.TempDir()
	before := map[string]string{
		"a.txt": "one\ntwo\n",
		"b.txt": "three\nfour\n",
		"c.txt": "five\nsix\n",
	}
	for name, content := range before {
		editFixture(t, dir, name, content, 0o644)
	}

	tool := &EditFileTool{Workspace: dir}
	text := batchFail(t, tool, map[string]any{"edits": batchItems(
		batchEdit(t, "a.txt", "one", "1"),
		batchEdit(t, "a.txt", "two", "2"),
		batchEdit(t, "b.txt", "three", "3"),
		batchEdit(t, "c.txt", "nope", "5"),
		batchEdit(t, "c.txt", "six", "6"),
	)})
	if !strings.Contains(text, markerNotFound) {
		t.Errorf("error lacks %s:\n%s", markerNotFound, text)
	}
	for name, want := range before {
		if got := readFixture(t, filepath.Join(dir, name)); got != want {
			t.Errorf("%s = %q, want %q (validation must not write)", name, got, want)
		}
	}
}

func TestEditBatch_NoTempResidue(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a.txt", "b.txt", "c.txt"} {
		editFixture(t, dir, name, "one\ntwo\n", 0o644)
	}
	before := strings.Join(listDir(t, dir), ",")

	tool := &EditFileTool{Workspace: dir}
	batchFail(t, tool, map[string]any{"edits": batchItems(
		batchEdit(t, "a.txt", "one", "1"),
		batchEdit(t, "b.txt", "missing", "2"),
		batchEdit(t, "c.txt", "one", "3"),
	)})
	if after := strings.Join(listDir(t, dir), ","); after != before {
		t.Errorf("directory changed: %s -> %s", before, after)
	}
}

func TestEditBatch_StatusPerEdit(t *testing.T) {
	dir := t.TempDir()
	editFixture(t, dir, "a.txt", "l1\nl2\nl3\nl4\nl5\n", 0o644)
	editFixture(t, dir, "b.txt", "m1\nm2\n", 0o644)

	tool := &EditFileTool{Workspace: dir}
	text := batchFail(t, tool, map[string]any{"edits": batchItems(
		batchEdit(t, "a.txt", "l1", "L1"),
		batchEdit(t, "a.txt", "l2", "L2"),
		batchEdit(t, "b.txt", "m1", "M1"),
		batchEdit(t, "b.txt", "absent", "M2"),
		batchEdit(t, "a.txt", "l5", "L5"),
	)})

	lines := strings.Split(text, "\n")
	if want := "edit failed: 1 of 5 edits failed; 0 applied, 5 not applied"; lines[0] != want {
		t.Errorf("header = %q, want %q", lines[0], want)
	}
	statuses := 0
	for _, line := range lines[1:] {
		if !strings.Contains(line, "未生效") {
			continue
		}
		statuses++
	}
	if statuses != 5 {
		t.Errorf("got %d status lines, want 5:\n%s", statuses, text)
	}
	for i := 1; i <= 5; i++ {
		if !strings.Contains(text, "\n"+strconv.Itoa(i)+". ") {
			t.Errorf("status line %d missing:\n%s", i, text)
		}
	}
}

// TestEditBatch_FailureIndexAndPath is AC-24: the failing edit is named by its
// sequence number and its path, so a caller can fix exactly that entry.
func TestEditBatch_FailureIndexAndPath(t *testing.T) {
	dir := t.TempDir()
	editFixture(t, dir, "a.txt", "one\n", 0o644)
	editFixture(t, dir, "b.txt", "two\n", 0o644)
	editFixture(t, dir, "c.txt", "three\n", 0o644)

	tool := &EditFileTool{Workspace: dir}
	text := batchFail(t, tool, map[string]any{"edits": batchItems(
		batchEdit(t, "a.txt", "one", "1"),
		batchEdit(t, "b.txt", "two", "2"),
		batchEdit(t, "c.txt", "absent", "3"),
	)})
	if !strings.Contains(text, "3. c.txt 未生效 "+markerNotFound) {
		t.Errorf("error does not name edit 3 of c.txt:\n%s", text)
	}
	if !strings.Contains(text, "1. a.txt 未生效") || !strings.Contains(text, "2. b.txt 未生效") {
		t.Errorf("the untouched edits are not reported:\n%s", text)
	}
}

// TestEditBatch_TwoFailures is AC-25: when two edits cannot be located, both are
// named. The batch still writes nothing.
func TestEditBatch_TwoFailures(t *testing.T) {
	dir := t.TempDir()
	editFixture(t, dir, "a.txt", "aaa\nbbb\naaa\n", 0o644)
	editFixture(t, dir, "b.txt", "one\ntwo\nthree\n", 0o644)

	tool := &EditFileTool{Workspace: dir}
	text := batchFail(t, tool, map[string]any{"edits": batchItems(
		batchEdit(t, "b.txt", "one", "1"),
		batchEdit(t, "a.txt", "absent", "x"),
		batchEdit(t, "b.txt", "two", "2"),
		batchEdit(t, "a.txt", "aaa", "AAA"),
		batchEdit(t, "b.txt", "three", "3"),
	)})
	if !strings.Contains(text, "2. a.txt 未生效 "+markerNotFound) {
		t.Errorf("the miss is not reported:\n%s", text)
	}
	if !strings.Contains(text, "4. a.txt 未生效 "+markerAmbiguous) {
		t.Errorf("the ambiguous edit is not reported:\n%s", text)
	}
	if !strings.Contains(text, "2 of 5 edits failed") {
		t.Errorf("header does not count both failures:\n%s", text)
	}
	for _, name := range []string{"a.txt", "b.txt"} {
		want := "aaa\nbbb\naaa\n"
		if name == "b.txt" {
			want = "one\ntwo\nthree\n"
		}
		if got := readFixture(t, filepath.Join(dir, name)); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
}

// TestRenderFailure_SkippedFileIsNotReportedAsApplied is the rendering half of
// F1: when a write fails, every file after it is "not applied" — saying a file
// is 已生效 with a line number would tell the caller a file it never wrote is
// in place. The write stage cannot be forced to fail for the second of three
// files from the outside, so the report is pinned as a pure function.
func TestRenderFailure_SkippedFileIsNotReportedAsApplied(t *testing.T) {
	req := editRequest{multi: true, count: 3, specs: []editSpec{
		{path: "a.txt", oldText: "a", newText: "A", index: 1},
		{path: "b.txt", oldText: "b", newText: "B", index: 2},
		{path: "c.txt", oldText: "c", newText: "C", index: 3},
	}}
	out := []editOutcome{
		{spec: req.specs[0], applied: true, line: 1},
		{spec: req.specs[1], failure: &editFailure{index: 2, path: "b.txt", msg: "open b.txt: permission denied"}},
		{spec: req.specs[2], failure: &editFailure{index: 3, path: "c.txt", msg: "not attempted: an earlier file failed to write"}},
	}
	text := renderFailure(req, out, out[1].failure).Error()

	for _, want := range []string{
		"edit failed: 2 of 3 edits failed; 1 applied, 2 not applied",
		"1. a.txt:1 已生效",
		"2. b.txt 未生效",
		"3. c.txt 未生效",
		"edit 2 (b.txt): open b.txt: permission denied",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("report lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "3. c.txt:") {
		t.Errorf("the skipped file was reported with a line number:\n%s", text)
	}
}

// TestEditBatch_EarlierEditCreatesAmbiguity is AC-20: the first edit makes the
// second one's anchor ambiguous. The batch must refuse, name entry 2, and leave
// both files byte-identical.
func TestEditBatch_EarlierEditCreatesAmbiguity(t *testing.T) {
	dir := t.TempDir()
	// "bar" appears once now; the first edit turns the single "foo" into a
	// second "bar", so the second edit's anchor is ambiguous by the second
	// entry's own view of the buffer.
	editFixture(t, dir, "a.txt", "bar\nfoo\n", 0o644)
	editFixture(t, dir, "b.txt", "keep\n", 0o644)

	tool := &EditFileTool{Workspace: dir}
	text := batchFail(t, tool, map[string]any{"edits": batchItems(
		batchEdit(t, "a.txt", "foo", "bar"),
		batchEdit(t, "a.txt", "bar", "baz"),
		batchEdit(t, "b.txt", "keep", "held"),
	)})
	if !strings.Contains(text, "2. a.txt 未生效 "+markerAmbiguous) {
		t.Errorf("the second edit is not reported as ambiguous:\n%s", text)
	}
	if !strings.Contains(text, "lines: 1, 2") {
		t.Errorf("the ambiguity does not list both lines:\n%s", text)
	}
	for name, want := range map[string]string{"a.txt": "bar\nfoo\n", "b.txt": "keep\n"} {
		if got := readFixture(t, filepath.Join(dir, name)); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
}

// TestEditBatch_EntryNotAnObject pins the element-level shape check: a list with
// a bare string in it is a malformed call, not a list with a missing key.
func TestEditBatch_EntryNotAnObject(t *testing.T) {
	dir := t.TempDir()
	editFixture(t, dir, "a.txt", "hello\n", 0o644)

	tool := &EditFileTool{Workspace: dir}
	text := batchFail(t, tool, map[string]any{"edits": []any{
		batchEdit(t, "a.txt", "hello", "bye"),
		"a.txt: hello -> bye",
	}})
	if !strings.Contains(text, markerMissingElement) {
		t.Errorf("error lacks %s:\n%s", markerMissingElement, text)
	}
	if !strings.Contains(text, "2. ") {
		t.Errorf("error does not point at the second entry:\n%s", text)
	}
	if got := readFixture(t, filepath.Join(dir, "a.txt")); got != "hello\n" {
		t.Errorf("content changed to %q", got)
	}
}

// TestEditBatch_TargetFailureIsNotRepeated pins the cached target failure: when
// the same unwritable file is named twice, both entries report the same marker
// instead of the second one sailing through on a half-loaded target.
func TestEditBatch_TargetFailureIsNotRepeated(t *testing.T) {
	requireMutableDir(t)
	dir := t.TempDir()
	editFixture(t, dir, "ro.txt", "hello world\n", 0o444)

	tool := &EditFileTool{Workspace: dir}
	text := batchFail(t, tool, map[string]any{"edits": batchItems(
		batchEdit(t, "ro.txt", "hello", "bye"),
		batchEdit(t, "ro.txt", "world", "earth"),
	)})
	if got := strings.Count(text, markerTargetNotWritable); got != 2 {
		t.Errorf("the marker appears %d times, want once per entry:\n%s", got, text)
	}
	if !strings.Contains(text, "2. ro.txt 未生效 "+markerTargetNotWritable) {
		t.Errorf("the second entry is not refused the same way:\n%s", text)
	}
}

// TestEditBatch_AmbiguityDiagnosticsInBatch pins the prefix the batch report
// puts in front of an ambiguity block: without it the lines belong to no edit.
func TestEditBatch_AmbiguityDiagnosticsInBatch(t *testing.T) {
	dir := t.TempDir()
	editFixture(t, dir, "a.txt", "aaa\nbbb\naaa\n", 0o644)

	tool := &EditFileTool{Workspace: dir}
	text := batchFail(t, tool, map[string]any{"edits": batchItems(
		batchEdit(t, "a.txt", "aaa", "x"),
	)})
	if !strings.Contains(text, "edit 1 (a.txt):") {
		t.Errorf("the ambiguity block is not attributed to edit 1:\n%s", text)
	}
	if !strings.Contains(text, "lines: 1, 3") {
		t.Errorf("the ambiguity block lacks the line numbers:\n%s", text)
	}
}

// allEditMarkers is the closed set. A text that carries two of them cannot be
// branched on, so the table below also asserts uniqueness.
var allEditMarkers = []string{
	markerNotFound, markerAmbiguous, markerAccessDenied, markerAnchorTooLong,
	markerReplacementTooLong, markerFileTooLarge, markerEmptyAnchor,
	markerMissingElement, markerMixedShape, markerNoEdits, markerTargetMissing,
	markerNotAFile, markerTargetNotWritable, markerReadFailed,
}

func TestEditBatch_Markers_Table(t *testing.T) {
	type scenario struct {
		want  string
		build func(t *testing.T, dir string) (map[string]any, bool) // bool = skip
	}
	mutable := os.Geteuid() != 0
	scenarios := []struct {
		name string
		scenario
	}{
		{"not_found", scenario{markerNotFound, func(t *testing.T, dir string) (map[string]any, bool) {
			editFixture(t, dir, "a.txt", "hello\n", 0o644)
			return batchEdit(t, "a.txt", "absent", "x"), false
		}}},
		{"ambiguous", scenario{markerAmbiguous, func(t *testing.T, dir string) (map[string]any, bool) {
			editFixture(t, dir, "a.txt", "aaa\nbbb\naaa\n", 0o644)
			return batchEdit(t, "a.txt", "aaa", "x"), false
		}}},
		{"access_denied", scenario{markerAccessDenied, func(t *testing.T, dir string) (map[string]any, bool) {
			return batchEdit(t, "/etc/passwd", "root", "nope"), false
		}}},
		{"anchor_too_long", scenario{markerAnchorTooLong, func(t *testing.T, dir string) (map[string]any, bool) {
			editFixture(t, dir, "a.txt", "hello\n", 0o644)
			return batchEdit(t, "a.txt", strings.Repeat("x", maxInlineWriteBytes+1), "y"), false
		}}},
		{"replacement_too_long", scenario{markerReplacementTooLong, func(t *testing.T, dir string) (map[string]any, bool) {
			editFixture(t, dir, "a.txt", "hello\n", 0o644)
			return batchEdit(t, "a.txt", "hello", strings.Repeat("y", maxInlineWriteBytes+1)), false
		}}},
		{"file_too_large", scenario{markerFileTooLarge, func(t *testing.T, dir string) (map[string]any, bool) {
			path := filepath.Join(dir, "huge.txt")
			if err := os.WriteFile(path, make([]byte, editMaxBytes+1), 0o644); err != nil {
				t.Fatalf("write a large fixture: %v", err)
			}
			return batchEdit(t, "huge.txt", "a", "b"), false
		}}},
		{"empty_anchor", scenario{markerEmptyAnchor, func(t *testing.T, dir string) (map[string]any, bool) {
			editFixture(t, dir, "a.txt", "hello\n", 0o644)
			return batchEdit(t, "a.txt", "", "x"), false
		}}},
		{"missing_element", scenario{markerMissingElement, func(t *testing.T, dir string) (map[string]any, bool) {
			return map[string]any{"path": "a.txt", "new_text": "x"}, false
		}}},
		{"mixed_shape", scenario{markerMixedShape, func(t *testing.T, dir string) (map[string]any, bool) {
			return map[string]any{
				"path": "a.txt", "old_text": "x", "new_text": "y",
				"edits": batchItems(batchEdit(t, "a.txt", "x", "y")),
			}, false
		}}},
		{"no_edits", scenario{markerNoEdits, func(t *testing.T, dir string) (map[string]any, bool) {
			return map[string]any{"edits": []any{}}, false
		}}},
		{"target_missing", scenario{markerTargetMissing, func(t *testing.T, dir string) (map[string]any, bool) {
			return batchEdit(t, "absent.txt", "x", "y"), false
		}}},
		{"not_a_file", scenario{markerNotAFile, func(t *testing.T, dir string) (map[string]any, bool) {
			if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o755); err != nil {
				t.Fatal(err)
			}
			return batchEdit(t, "sub", "x", "y"), false
		}}},
		{"target_not_writable", scenario{markerTargetNotWritable, func(t *testing.T, dir string) (map[string]any, bool) {
			editFixture(t, dir, "a.txt", "hello\n", 0o444)
			return batchEdit(t, "a.txt", "hello", "bye"), !mutable
		}}},
		{"read_failed", scenario{markerReadFailed, func(t *testing.T, dir string) (map[string]any, bool) {
			editFixture(t, dir, "a.txt", "hello\n", 0o200)
			return batchEdit(t, "a.txt", "hello", "bye"), !mutable
		}}},
	}

	if len(scenarios) != len(allEditMarkers) {
		t.Fatalf("%d scenarios for %d markers", len(scenarios), len(allEditMarkers))
	}
	for _, tc := range scenarios {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			params, skip := tc.build(t, dir)
			if skip {
				t.Skip("permission fixtures need a non-root uid")
			}
			tool := &EditFileTool{Workspace: dir}
			text := batchFail(t, tool, params)
			if !strings.Contains(text, "("+tc.want+")") {
				t.Fatalf("error does not carry (%s):\n%s", tc.want, text)
			}
			for _, other := range allEditMarkers {
				if other != tc.want && strings.Contains(text, other) {
					t.Errorf("error also carries %s:\n%s", other, text)
				}
			}
			// AC-3 wants the matching lines, not just the count: the ambiguity
			// answer has to say where they are.
			if tc.want == markerAmbiguous && !strings.Contains(text, "lines: 1, 3") {
				t.Errorf("the ambiguity answer does not list the matching lines:\n%s", text)
			}
		})
	}
}

func TestEditBatch_RepeatedFailureStable(t *testing.T) {
	dir := t.TempDir()
	editFixture(t, dir, "a.txt", "hello\n", 0o644)
	tool := &EditFileTool{Workspace: dir}
	params := batchEdit(t, "a.txt", "absent", "x")

	first := batchFail(t, tool, params)
	second := batchFail(t, tool, params)
	if first != second {
		t.Errorf("the same call answered differently:\n%s\n---\n%s", first, second)
	}
}

func TestEditBatch_SuccessHasNoMarker(t *testing.T) {
	dir := t.TempDir()
	editFixture(t, dir, "a.txt", "hello\n", 0o644)
	editFixture(t, dir, "b.txt", "world\n", 0o644)

	tool := &EditFileTool{Workspace: dir}
	single, err := batchRun(t, tool, batchEdit(t, "a.txt", "hello", "hi"))
	if err != nil {
		t.Fatalf("single: %v", err)
	}
	multi, err := batchRun(t, tool, map[string]any{"edits": batchItems(
		batchEdit(t, "a.txt", "hi", "hey"),
		batchEdit(t, "b.txt", "world", "earth"),
	)})
	if err != nil {
		t.Fatalf("batch: %v", err)
	}
	for _, text := range []string{single, multi} {
		for _, marker := range allEditMarkers {
			if strings.Contains(text, marker) {
				t.Errorf("success text %q carries %s", text, marker)
			}
		}
		for _, phrase := range []string{"not found", "appears", "access denied"} {
			if strings.Contains(text, phrase) {
				t.Errorf("success text %q carries %q", text, phrase)
			}
		}
	}
}

// TestEditBatch_PositionsFinalLines is AC-46/AC-47/AC-48: the entries come back
// in request order, the line numbers refer to the final content (an earlier edit
// in the same file may have moved the later one), and the paths group 2/2/1.
func TestEditBatch_PositionsFinalLines(t *testing.T) {
	dir := t.TempDir()
	editFixture(t, dir, "a.txt", "head\nA\nB\nC\ntail\n", 0o644)
	editFixture(t, dir, "b.txt", "b1\nb2\nb3\n", 0o644)
	editFixture(t, dir, "c.txt", "c1\nc2\n", 0o644)

	tool := &EditFileTool{Workspace: dir}
	out, err := batchRun(t, tool, map[string]any{"edits": batchItems(
		batchEdit(t, "a.txt", "A\nB\nC", "X"),
		batchEdit(t, "a.txt", "tail", "TAIL"),
		batchEdit(t, "b.txt", "b1", "B1"),
		batchEdit(t, "b.txt", "b3", "B3"),
		batchEdit(t, "c.txt", "c2", "C2"),
	)})
	if err != nil {
		t.Fatalf("batch: %v", err)
	}
	want := "edited 5 of 5 edits\n1. a.txt:2\n2. a.txt:3\n3. b.txt:1\n4. b.txt:3\n5. c.txt:2"
	if out != want {
		t.Fatalf("result:\n%s\nwant:\n%s", out, want)
	}

	// Each reported line, in the final content, holds that edit's replacement.
	final := map[string]string{
		"a.txt": "head\nX\nTAIL\n",
		"b.txt": "B1\nb2\nB3\n",
		"c.txt": "c1\nC2\n",
	}
	expectations := []struct {
		file string
		line int
		text string
	}{
		{"a.txt", 2, "X"}, {"a.txt", 3, "TAIL"},
		{"b.txt", 1, "B1"}, {"b.txt", 3, "B3"},
		{"c.txt", 2, "C2"},
	}
	for _, want := range expectations {
		if got := readFixture(t, filepath.Join(dir, want.file)); got != final[want.file] {
			t.Fatalf("%s = %q, want %q", want.file, got, final[want.file])
		}
		lines := strings.Split(final[want.file], "\n")
		if lines[want.line-1] != want.text {
			t.Errorf("%s:%d is %q, want %q", want.file, want.line, lines[want.line-1], want.text)
		}
	}
}

// TestEditBatch_EarlierEditFollowsLaterOne pins the offset bookkeeping: an edit
// that landed early in the request can still be moved by a later edit above it,
// and the reported line must describe the file that was written, not the buffer
// the edit saw.
func TestEditBatch_EarlierEditFollowsLaterOne(t *testing.T) {
	dir := t.TempDir()
	editFixture(t, dir, "a.txt", "l1\nl2\nl3\nKEEP\nMATCH\nEND\n", 0o644)

	tool := &EditFileTool{Workspace: dir}
	out, err := batchRun(t, tool, map[string]any{"edits": batchItems(
		batchEdit(t, "a.txt", "MATCH", "M"),
		batchEdit(t, "a.txt", "l1\nl2\nl3", "H"),
	)})
	if err != nil {
		t.Fatalf("batch: %v", err)
	}
	want := "edited 2 of 2 edits\n1. a.txt:3\n2. a.txt:1"
	if out != want {
		t.Fatalf("result:\n%s\nwant:\n%s", out, want)
	}
	if got, want := readFixture(t, filepath.Join(dir, "a.txt")), "H\nKEEP\nM\nEND\n"; got != want {
		t.Errorf("content = %q, want %q", got, want)
	}
}

func TestEditBatch_Scale2000(t *testing.T) {
	const lines = 2000
	dir := t.TempDir()
	var b strings.Builder
	for i := 1; i <= lines; i++ {
		fmt.Fprintf(&b, "line %04d\n", i)
	}
	editFixture(t, dir, "big.txt", b.String(), 0o644)

	at := []int{1, 500, 1000, 1500, lines}
	items := make([]map[string]any, len(at))
	for i, n := range at {
		items[i] = batchEdit(t, "big.txt", fmt.Sprintf("line %04d", n), fmt.Sprintf("LINE %04d", n))
	}
	tool := &EditFileTool{Workspace: dir}
	out, err := batchRun(t, tool, map[string]any{"edits": batchItems(items...)})
	if err != nil {
		t.Fatalf("2,000-line batch: %v", err)
	}
	got := strings.Split(out, "\n")
	if len(got) != len(at)+1 {
		t.Fatalf("result has %d lines, want %d:\n%s", len(got), len(at)+1, out)
	}
	for i, n := range at {
		want := fmt.Sprintf("%d. big.txt:%d", i+1, n)
		if got[i+1] != want {
			t.Errorf("entry %d = %q, want %q", i+1, got[i+1], want)
		}
	}
}

func TestEditBatch_Scale100k(t *testing.T) {
	if testing.Short() {
		t.Skip("100,000 lines is the slow end of the scale budget")
	}
	const lines = 100000
	dir := t.TempDir()
	var b strings.Builder
	for i := 1; i <= lines; i++ {
		fmt.Fprintf(&b, "line %06d abcdefgh\n", i)
	}
	editFixture(t, dir, "huge.txt", b.String(), 0o644)

	at := []int{1, 25000, 50000, 75000, lines}
	items := make([]map[string]any, len(at))
	for i, n := range at {
		items[i] = batchEdit(t, "huge.txt", fmt.Sprintf("line %06d", n), fmt.Sprintf("LINE %06d", n))
	}
	tool := &EditFileTool{Workspace: dir}
	out, err := batchRun(t, tool, map[string]any{"edits": batchItems(items...)})
	if err != nil {
		t.Fatalf("100,000-line batch: %v", err)
	}
	got := strings.Split(out, "\n")
	if len(got) != len(at)+1 {
		t.Fatalf("result has %d lines, want %d", len(got), len(at)+1)
	}
	for i, n := range at {
		if want := fmt.Sprintf("%d. huge.txt:%d", i+1, n); got[i+1] != want {
			t.Errorf("entry %d = %q, want %q", i+1, got[i+1], want)
		}
	}
}

func TestEditFileTool_DescriptionShapeAndThresholds(t *testing.T) {
	tool := &EditFileTool{}
	desc := tool.Description()
	for _, want := range []string{
		"edits:",
		"unique",
		"all or nothing",
		"5 edits",
		"3 files",
		strconv.Itoa(maxInlineWriteBytes),
		strconv.Itoa(editMaxBytes),
	} {
		if !strings.Contains(desc, want) {
			t.Errorf("description lacks %q:\n%s", want, desc)
		}
	}
	// The size limits are rendered from the constants, so a changed limit shows
	// up here without touching the text.
	if strings.Contains(desc, "16 KiB") && maxInlineWriteBytes == 16<<10 {
		t.Log("the description may spell the limit out; checking the number is what matters")
	}
	if !strings.Contains(desc, strconv.Itoa(maxInlineWriteBytes)+" bytes") {
		t.Errorf("description does not carry the inline limit in bytes:\n%s", desc)
	}
	if !strings.Contains(desc, strconv.Itoa(editMaxBytes)+" bytes") {
		t.Errorf("description does not carry the file limit in bytes:\n%s", desc)
	}
}

func TestEditFileTool_RawParameters(t *testing.T) {
	tool := &EditFileTool{}
	raw := tool.RawParameters()
	if len(raw) == 0 {
		t.Fatal("RawParameters is empty: the model would never see the batch shape")
	}
	var schema struct {
		Properties map[string]struct {
			Type  string `json:"type"`
			Items struct {
				Properties map[string]struct {
					Type string `json:"type"`
				} `json:"properties"`
			} `json:"items"`
		} `json:"properties"`
		Required []string `json:"required"`
	}
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatalf("RawParameters is not valid JSON: %v", err)
	}
	edits, ok := schema.Properties["edits"]
	if !ok {
		t.Fatalf("schema has no edits property: %s", raw)
	}
	if edits.Type != "array" {
		t.Errorf("edits type = %q, want array", edits.Type)
	}
	for _, key := range []string{"path", "old_text", "new_text"} {
		if _, ok := edits.Items.Properties[key]; !ok {
			t.Errorf("edits items lack %q: %s", key, raw)
		}
	}
	// The flat keys and the container are alternatives: requiring the flat three
	// would reject the batch shape before the tool ever sees it.
	if len(schema.Required) != 0 {
		t.Errorf("required = %v, want none", schema.Required)
	}
}
