package provider

import (
	"net/http"
	"runtime"
	"sync/atomic"

	"github.com/google/uuid"
)

// Outbound label headers. They are vendor-neutral on purpose: the gateway reads
// them for prompt-cache/routing affinity and for debugging, never as a
// credential. Upstream-specific headers are added by the gateway's client, not
// here.
const (
	headerSessionID = "X-Session-Id"
	headerParentID  = "X-Parent-Session-Id"
	headerRequestID = "X-Client-Request-Id"
)

// clientVersion is the build tag reported inside the user agent. main stamps it
// once at startup; "dev" keeps local runs and tests deterministic.
var clientVersion atomic.Value

func init() { clientVersion.Store("dev") }

// SetClientVersion records the build version reported in the user agent. An
// empty value keeps the "dev" placeholder so a local build still has a stable,
// non-empty version segment.
func SetClientVersion(v string) {
	if v == "" {
		v = "dev"
	}
	clientVersion.Store(v)
}

// clientVersionString reads the version stored by init and SetClientVersion,
// both of which normalise an empty value to "dev".
func clientVersionString() string {
	v, _ := clientVersion.Load().(string)
	return v
}

// clientUserAgent is "nanosec/<version> (<os>; <arch>)". The version is constant
// for one deployment, the platform segments come from the runtime, and neither
// carries a session, user, host or path.
func clientUserAgent() string {
	return "nanosec/" + clientVersionString() + " (" + runtime.GOOS + "; " + runtime.GOARCH + ")"
}

// newRequestID returns a fresh per-request identifier. It is used for debugging
// only and never participates in routing decisions.
func newRequestID() string {
	return uuid.NewString()
}

// applyClientLabels is the single place in this package that writes the label
// headers onto an outbound model request. The session ID is copied verbatim when
// present and degrades to a one-time value when the caller has no session, so an
// unlabelled call still goes out instead of failing. The parent session header
// is omitted (not sent empty) when there is no parent.
func applyClientLabels(req *http.Request, sessionID, parentID string) {
	if req.Header == nil {
		req.Header = make(http.Header)
	}
	req.Header.Set("User-Agent", clientUserAgent())
	if sessionID == "" {
		sessionID = uuid.NewString()
	}
	req.Header.Set(headerSessionID, sessionID)
	req.Header.Set(headerRequestID, newRequestID())
	if parentID != "" {
		req.Header.Set(headerParentID, parentID)
	}
}
