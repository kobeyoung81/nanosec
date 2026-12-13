package llmprobe

import (
	"net/http"
	"runtime"

	"github.com/google/uuid"
)

// Label headers on probe requests. Same names and semantics as the agent's model
// client; this module has its own copy because internal packages cannot be
// imported across modules and there is no other consumer.
const (
	headerSessionID = "X-Session-Id"
	headerParentID  = "X-Parent-Session-Id"
	headerRequestID = "X-Client-Request-Id"
)

// applyLabels is the single place in this module that writes the label headers.
// A probe has no conversation, so the session is a one-time value, and there is
// never a parent. An empty version falls back to "dev" so the user agent stays
// well-formed.
func applyLabels(req *http.Request, clientVersion string) {
	if req.Header == nil {
		req.Header = make(http.Header)
	}
	if clientVersion == "" {
		clientVersion = "dev"
	}
	req.Header.Set("User-Agent", "nanosec/"+clientVersion+" ("+runtime.GOOS+"; "+runtime.GOARCH+")")
	req.Header.Set(headerSessionID, uuid.NewString())
	req.Header.Set(headerRequestID, uuid.NewString())
}
