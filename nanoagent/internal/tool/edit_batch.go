package tool

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// The edit tool is one pipeline with two adapters. A call is normalised into a
// batch of edits (the old single-edit shape is a batch of one), the whole batch
// is validated against an in-memory copy of every target file, and only when
// nothing failed are the files replaced — atomically, one rename per file. The
// adapters are the only places the two shapes differ: how the arguments are read
// and how the outcome is rendered.

// The closed set of failure markers. A caller branches on these; the prose
// around them may change, the marker may not. One marker per failure path: a
// text that carries two would make the answer ambiguous.
const (
	markerNotFound           = "not_found"
	markerAmbiguous          = "ambiguous"
	markerAccessDenied       = "access_denied"
	markerAnchorTooLong      = "anchor_too_long"
	markerReplacementTooLong = "replacement_too_long"
	markerFileTooLarge       = "file_too_large"
	markerEmptyAnchor        = "empty_anchor"
	markerMissingElement     = "missing_element"
	markerMixedShape         = "mixed_shape"
	markerNoEdits            = "no_edits"
	markerTargetMissing      = "target_missing"
	markerNotAFile           = "not_a_file"
	markerTargetNotWritable  = "target_not_writable"
	markerReadFailed         = "read_failed"
)

// editSuccessText is the single-shape success answer. It is a constant, not a
// format: callers and cached transcripts compare it character by character.
const editSuccessText = "File edited successfully"

// editSpec is one replacement: the smallest unit of a batch.
type editSpec struct {
	path    string
	oldText string
	newText string
	index   int // 1-based request order
}

// editRequest is a parsed call: a batch of specs plus the shape it arrived in.
type editRequest struct {
	specs []editSpec
	multi bool // true = the edits container was used
	count int  // edits the call asked for, for the per-edit status lines
}

// editFailure is one failed edit (index 0 = the call itself is malformed).
type editFailure struct {
	index  int
	path   string
	marker string
	msg    string
	diag   []string // rendered diagnostic lines, heading included
}

// targetFile is one real file, shared by every edit that names it.
type targetFile struct {
	requested string      // the caller's own path, echoed back
	resolved  string      // EvalSymlinks result: what gets replaced
	mode      os.FileMode // original permission bits
	content   string      // buffer, with earlier edits in this batch applied
	edits     []int       // spec positions (0-based) that land in this file
	starts    []int       // offset of each of those edits, kept in sync
}

// editOutcome is what one edit did, for rendering.
type editOutcome struct {
	spec    editSpec
	applied bool
	line    int
	failure *editFailure
}

// parseEdits normalises both argument shapes into one batch. The order of the
// checks matters and follows the design: a mixed shape is refused before
// anything is read, an empty container is not an empty batch, and one bad entry
// refuses the whole call.
func parseEdits(params map[string]any) (editRequest, *editFailure) {
	raw, hasEdits := params["edits"]
	_, hasPath := params["path"]
	_, hasOld := params["old_text"]
	_, hasNew := params["new_text"]

	if hasEdits {
		if hasPath || hasOld || hasNew {
			return editRequest{}, &editFailure{
				marker: markerMixedShape,
				msg:    "pass either path/old_text/new_text or edits, not both",
			}
		}
		if raw == nil {
			return editRequest{}, &editFailure{
				marker: markerNoEdits,
				msg:    "edits is empty — pass at least one {path, old_text, new_text}",
			}
		}
		items, ok := raw.([]any)
		if !ok {
			// A string here is almost always a model that encoded the array
			// twice; say so instead of reporting a missing element.
			return editRequest{}, &editFailure{
				marker: markerMixedShape,
				msg:    "edits must be an array of objects, not a string",
			}
		}
		if len(items) == 0 {
			return editRequest{}, &editFailure{
				marker: markerNoEdits,
				msg:    "edits is empty — pass at least one {path, old_text, new_text}",
			}
		}
		req := editRequest{multi: true, count: len(items)}
		for i, item := range items {
			obj, ok := item.(map[string]any)
			if !ok {
				return req, &editFailure{
					index:  i + 1,
					marker: markerMissingElement,
					msg:    "edit entry is not an object with path/old_text/new_text",
				}
			}
			path, okPath := obj["path"].(string)
			oldText, okOld := obj["old_text"].(string)
			newText, okNew := obj["new_text"].(string)
			if !okPath || !okOld || !okNew {
				return req, &editFailure{
					index:  i + 1,
					path:   path,
					marker: markerMissingElement,
					msg:    missingElementMessage(okPath, okOld, okNew),
				}
			}
			req.specs = append(req.specs, editSpec{path: path, oldText: oldText, newText: newText, index: i + 1})
		}
		return req, nil
	}

	req := editRequest{count: 1}
	path, okPath := params["path"].(string)
	oldText, okOld := params["old_text"].(string)
	newText, _ := params["new_text"].(string)
	if !okPath || !okOld {
		return req, &editFailure{
			index:  1,
			path:   path,
			marker: markerMissingElement,
			msg:    missingElementMessage(okPath, okOld, true),
		}
	}
	req.specs = []editSpec{{path: path, oldText: oldText, newText: newText, index: 1}}
	return req, nil
}

// missingElementMessage names the first key that is absent or not a string. An
// empty new_text is not missing: deleting text is a legitimate edit.
func missingElementMessage(hasPath, hasOld, hasNew bool) string {
	switch {
	case !hasPath:
		return "missing path"
	case !hasOld:
		return "missing old_text"
	case !hasNew:
		return "missing new_text"
	}
	return "missing path"
}

// runBatch validates the whole batch and, only if every edit located exactly
// once, replaces each touched file. A failure leaves every file as it was.
func (t *EditFileTool) runBatch(req editRequest) (string, error) {
	files, outcomes, first := t.validateEdit(req)
	if first != nil {
		return "", renderFailure(req, outcomes, first)
	}

	fails := commitFiles(files)
	owner := make(map[int]int, len(req.specs))
	for fi, file := range files {
		for _, pos := range file.edits {
			owner[pos] = fi
		}
	}

	var firstWrite *editFailure
	for i := range outcomes {
		fi, ok := owner[i]
		if !ok {
			continue
		}
		if err := fails[fi]; err != nil {
			write := &editFailure{index: req.specs[i].index, path: req.specs[i].path, msg: err.msg}
			outcomes[i].failure = write
			if firstWrite == nil {
				firstWrite = write
			}
			continue
		}
		// Success positions refer to the final content, not to the buffer the
		// edit saw: earlier edits in the same file may have moved the line.
		file := files[fi]
		slot := 0
		for j, pos := range file.edits {
			if pos == i {
				slot = j
				break
			}
		}
		outcomes[i].applied = true
		outcomes[i].line = lineOf(lineIndex(file.content), file.starts[slot])
	}

	if firstWrite != nil {
		return "", renderFailure(req, outcomes, firstWrite)
	}
	return renderSuccess(req, outcomes), nil
}

// validateEdit walks the batch in request order. Until commit, nothing outside
// this process changes: files are read into a buffer and the writability checks
// create and remove their own probe files.
//
// Validation does not stop at the first failure: every edit is checked so the
// report can name all of them (a batch that fails twice should say so), and the
// first failure in request order is the one whose diagnostics are rendered. The
// buffers of the edits that did locate are thrown away — nothing is committed
// while any edit failed.
//
// The order of the checks is part of the contract. An empty anchor is refused
// before counting (strings.Count("", "") is 1, which would otherwise "replace"
// the whole empty file); a file that cannot be written is refused before it is
// read, so a 0444 file reports target_not_writable and not read_failed; the
// directory probe comes last, so invalid content never touches the directory.
func (t *EditFileTool) validateEdit(req editRequest) ([]*targetFile, []editOutcome, *editFailure) {
	outcomes := make([]editOutcome, len(req.specs))
	files := make([]*targetFile, 0, len(req.specs))
	byResolved := make(map[string]*targetFile, len(req.specs))
	targetFailure := make(map[string]*editFailure, len(req.specs))
	dirChecked := make(map[string]bool, len(req.specs))
	var first *editFailure

	for i, spec := range req.specs {
		outcomes[i] = editOutcome{spec: spec}
		fail := func(marker, msg string, diag []string) *editFailure {
			f := &editFailure{index: spec.index, path: spec.path, marker: marker, msg: msg, diag: diag}
			outcomes[i].failure = f
			if first == nil {
				first = f
			}
			return f
		}

		switch {
		case spec.oldText == "":
			fail(markerEmptyAnchor, "old_text is empty — an empty anchor cannot be located", nil)
			continue
		case len(spec.oldText) > maxInlineWriteBytes:
			fail(markerAnchorTooLong, fmt.Sprintf(
				"old_text is %d bytes, past the %d-byte limit for one call — match the shortest unique fragment instead",
				len(spec.oldText), maxInlineWriteBytes), nil)
			continue
		case len(spec.newText) > maxInlineWriteBytes:
			fail(markerReplacementTooLong, fmt.Sprintf(
				"new_text is %d bytes, past the %d-byte limit for one call — rewrite the section with write (first chunk) followed by append=true",
				len(spec.newText), maxInlineWriteBytes), nil)
			continue
		}

		safe, err := safePathIn(t.Workspace, t.SharedWorkspace, spec.path)
		if err != nil {
			fail(markerAccessDenied, err.Error(), nil)
			continue
		}
		resolved, err := resolveTarget(safe)
		if err != nil {
			fail(markerTargetMissing, fmt.Sprintf("cannot resolve %s: %v", spec.path, err), nil)
			continue
		}

		file, loaded := byResolved[resolved]
		if loaded {
			if cached := targetFailure[resolved]; cached != nil {
				fail(cached.marker, cached.msg, nil)
				continue
			}
		} else {
			var loadFail *editFailure
			file, loadFail = loadEditTarget(spec.path, resolved)
			if loadFail != nil {
				targetFailure[resolved] = loadFail
				fail(loadFail.marker, loadFail.msg, nil)
				continue
			}
			byResolved[resolved] = file
			files = append(files, file)
		}

		if f := applyToBuffer(file, spec); f != nil {
			outcomes[i].failure = f
			if first == nil {
				first = f
			}
			continue
		}

		if !dirChecked[resolved] {
			dirChecked[resolved] = true
			if derr := probeWritableDir(filepath.Dir(resolved)); derr != nil {
				fail(markerTargetNotWritable,
					fmt.Sprintf("cannot create a file in %s: %v", filepath.Dir(resolved), derr), nil)
				continue
			}
		}
	}
	return files, outcomes, first
}

// loadEditTarget runs the per-file checks in the contract's order and reads the
// file once. De-duplication is by the resolved path, so a symlink and its
// target are one buffer, not two writes racing each other.
func loadEditTarget(requested, resolved string) (*targetFile, *editFailure) {
	info, err := os.Stat(resolved)
	if err != nil {
		return nil, &editFailure{marker: markerTargetMissing, msg: fmt.Sprintf("cannot resolve %s: %v", requested, err)}
	}
	if !info.Mode().IsRegular() {
		return nil, &editFailure{marker: markerNotAFile, msg: fmt.Sprintf("%s is not a regular file", requested)}
	}
	if info.Size() > editMaxBytes {
		return nil, &editFailure{marker: markerFileTooLarge, msg: fmt.Sprintf(
			"file is %d bytes, past the %d-byte edit limit — locate the text with grep/read and rewrite the section with write",
			info.Size(), int64(editMaxBytes))}
	}
	if err := probeWritableFile(resolved); err != nil {
		return nil, &editFailure{marker: markerTargetNotWritable, msg: fmt.Sprintf("cannot write %s: %v", requested, err)}
	}
	data, err := os.ReadFile(resolved)
	if err != nil {
		return nil, &editFailure{marker: markerReadFailed, msg: fmt.Sprintf("cannot read %s: %v", requested, err)}
	}
	return &targetFile{requested: requested, resolved: resolved, mode: info.Mode(), content: string(data)}, nil
}

// applyToBuffer is the only place a replacement lands in a buffer. It reports a
// miss with the closest lines and an ambiguous match with every matching line,
// both measured on the buffer as this edit sees it.
func applyToBuffer(file *targetFile, spec editSpec) *editFailure {
	count := strings.Count(file.content, spec.oldText)
	if count == 0 {
		return &editFailure{
			index:  spec.index,
			path:   spec.path,
			marker: markerNotFound,
			msg:    "old_text not found in file",
			diag:   renderClosest(closestLines(file.content, spec.oldText, 3)),
		}
	}
	if count > 1 {
		return &editFailure{
			index:  spec.index,
			path:   spec.path,
			marker: markerAmbiguous,
			msg:    fmt.Sprintf("old_text appears %d times — provide more context to make a unique match", count),
			diag:   renderLines(matchLines(file.content, spec.oldText)),
		}
	}

	off := strings.Index(file.content, spec.oldText)
	oldLen, newLen := len(spec.oldText), len(spec.newText)
	file.content = file.content[:off] + spec.newText + file.content[off+oldLen:]

	// Keep the starts already recorded for this file pointing at the same text:
	// an edit behind this one moves by the length delta, an edit swallowed by
	// this one collapses to where the replacement begins.
	for k, start := range file.starts {
		switch {
		case start >= off+oldLen:
			file.starts[k] = start + newLen - oldLen
		case start > off:
			file.starts[k] = off
		}
	}
	file.starts = append(file.starts, off)
	file.edits = append(file.edits, spec.index-1)
	return nil
}

// commitFiles replaces each touched file once, in first-appearance order. A
// failure stops the batch: the files before it keep their new content, the one
// that failed and everything after it keep the old, and the report says which
// (no marker: this is an OS error, not an edit that could not be located).
//
// A file that was never attempted gets its own failure too. Leaving it nil would
// read as success further up, and the report would tell the caller that a file
// it never wrote is in place — the one answer a half-applied batch must not give.
func commitFiles(files []*targetFile) []*editFailure {
	fails := make([]*editFailure, len(files))
	blocked := false
	for i, file := range files {
		if blocked {
			fails[i] = &editFailure{path: file.requested, msg: "not attempted: an earlier file failed to write"}
			continue
		}
		if err := atomicReplace(file.resolved, []byte(file.content), file.mode); err != nil {
			fails[i] = &editFailure{path: file.requested, msg: err.Error()}
			blocked = true
		}
	}
	return fails
}

// renderSuccess renders the two success shapes. The single shape is the old
// constant, unchanged; the batch shape names every edit's file and line.
func renderSuccess(req editRequest, out []editOutcome) string {
	if !req.multi {
		return editSuccessText
	}
	applied := 0
	for _, o := range out {
		if o.applied {
			applied++
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "edited %d of %d edits\n", applied, len(out))
	for _, o := range out {
		fmt.Fprintf(&b, "%d. %s:%d\n", o.spec.index, o.spec.path, o.line)
	}
	return strings.TrimRight(b.String(), "\n")
}

// renderFailure renders a failed call. The single shape appends the marker (and
// any candidates) to the sentence it always returned; the batch shape reports
// one line per requested edit and the diagnostics of the first failure.
func renderFailure(req editRequest, out []editOutcome, first *editFailure) error {
	if first.index == 0 {
		return fmt.Errorf("edit failed: %s (%s)", first.msg, first.marker)
	}

	if !req.multi {
		msg := first.msg
		if first.marker != "" {
			msg += " (" + first.marker + ")"
		}
		if len(first.diag) > 0 {
			msg += "\n" + strings.Join(first.diag, "\n")
		}
		return fmt.Errorf("%s", msg)
	}

	byIndex := make(map[int]editOutcome, len(out))
	for _, o := range out {
		byIndex[o.spec.index] = o
	}
	failed, applied, notApplied := 0, 0, 0
	for _, o := range out {
		if o.failure != nil {
			failed++
		}
		if o.applied {
			applied++
		} else {
			notApplied++
		}
	}
	// Entries that never reached validation (a malformed entry stops parsing)
	// still have to appear as "not applied" — and the one that stopped parsing
	// still counts as a failure, even though it has no outcome.
	if missing := req.count - len(out); missing > 0 {
		notApplied += missing
	}
	if _, represented := byIndex[first.index]; !represented {
		failed++
	}

	var b strings.Builder
	fmt.Fprintf(&b, "edit failed: %d of %d edits failed; %d applied, %d not applied\n", failed, req.count, applied, notApplied)
	for i := 1; i <= req.count; i++ {
		o, ok := byIndex[i]
		path := ""
		if ok {
			path = o.spec.path
		}
		marker := ""
		if ok && o.failure != nil {
			marker = o.failure.marker
		}
		if marker == "" && i == first.index {
			marker = first.marker
		}
		if path == "" && i == first.index {
			path = first.path
		}
		switch {
		case ok && o.applied:
			fmt.Fprintf(&b, "%d. %s:%d 已生效\n", i, path, o.line)
		case marker != "":
			fmt.Fprintf(&b, "%d. %s 未生效 %s\n", i, path, marker)
		default:
			fmt.Fprintf(&b, "%d. %s 未生效\n", i, path)
		}
	}
	if len(first.diag) > 0 {
		block := append([]string{}, first.diag...)
		if strings.HasPrefix(block[0], "closest lines") {
			block[0] = fmt.Sprintf("closest lines for edit %d (%s):", first.index, first.path)
		} else {
			block = append([]string{fmt.Sprintf("edit %d (%s):", first.index, first.path)}, block...)
		}
		b.WriteString(strings.Join(block, "\n"))
		b.WriteString("\n")
	} else if first.msg != "" {
		// No candidates to show, but the reason still has to reach the caller:
		// a shape error or an OS failure has nothing else to say.
		fmt.Fprintf(&b, "edit %d (%s): %s\n", first.index, first.path, first.msg)
	}
	return fmt.Errorf("%s", strings.TrimRight(b.String(), "\n"))
}

// executeEdits is the tool entry point: normalise the arguments, then run the
// batch. ctx is unused — the filesystem calls have nothing to cancel against,
// which is what the single-edit implementation did too.
func (t *EditFileTool) executeEdits(_ context.Context, params map[string]any) (string, error) {
	req, failure := parseEdits(params)
	if failure != nil {
		return "", renderFailure(req, nil, failure)
	}
	return t.runBatch(req)
}
