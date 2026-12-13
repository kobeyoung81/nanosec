package agent

import (
	"fmt"
	"strings"

	"github.com/kobeyoung81/nanosec/nanoagent/internal/tool"
)

// toolResultFooterReserve is the space kept free above the body budget so a
// tool result's marker line and paging footer — the lines that say how to get
// the rest — survive the hard cut below (A-18, FR-6).
const toolResultFooterReserve = 1024

// capToolResult bounds one tool result before it joins the transcript. maxChars
// is the *body* budget, not the whole result: a tool that fills it still has to
// fit its marker and its paging footer, so the cut sits one reserve above.
//
// This is the safety net for results no tool capped (an MCP server's answer, a
// subagent's summary). When it fires the dropped text is saved and named, so the
// old `[...truncated N characters]` — which said content was lost but not where
// it went — is gone (design §4, FR-7).
func capToolResult(result string, maxChars int, capture tool.CaptureConfig) string {
	if maxChars <= 0 || len(result) <= maxChars+toolResultFooterReserve {
		return result
	}
	limit := maxChars + toolResultFooterReserve
	path := tool.SpillText(capture, []byte(result))
	return result[:limit] + "\n\n" + tool.ByteMarker(len(result)-limit, len(result), path)
}

// toolResultForError renders a call that failed. What the tool did produce — a
// timeout's partial output, a failed command's stdout — is kept and the error
// is appended to it; only a call with nothing to say gets the Error: form. The
// alternative (replacing the output with the error) is how a timeout used to
// arrive as a bare "Error:" with its output thrown away (FR-5, AC-24).
func toolResultForError(result string, err error) string {
	if err == nil {
		return result
	}
	if strings.TrimSpace(result) == "" {
		return fmt.Sprintf("Error: %v", err)
	}
	return strings.TrimRight(result, "\n") + "\n[exit: " + err.Error() + "]\n"
}
