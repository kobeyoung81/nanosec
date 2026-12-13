package agent

import (
	"fmt"
	"strings"
)

// toolResultFooterReserve is the space kept free above the body budget so a
// tool result's marker line and paging footer — the lines that say how to get
// the rest — survive the hard cut below (A-18, FR-6).
const toolResultFooterReserve = 1024

// capToolResult bounds one tool result before it joins the transcript. maxChars
// is the *body* budget, not the whole result: a tool that fills it still has to
// fit its marker and its paging footer, so the cut sits one reserve above.
func capToolResult(result string, maxChars int) string {
	if maxChars <= 0 || len(result) <= maxChars+toolResultFooterReserve {
		return result
	}
	limit := maxChars + toolResultFooterReserve
	return result[:limit] + fmt.Sprintf("\n\n[...truncated %d characters]", len(result)-limit)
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
