// Package agentidentity answers "which agent is calling?" for the management
// surface an agent uses on its own account (协作设计 §5.3, §9.4).
//
// The header is the same one the MCP bridge and the artifacts server already
// send (X-Nanowork-Agent-ID). It is not a secret: the platform's internal token
// is what makes the call trusted, and this only says which row the call acts as.
// The owner is read from the portal, never taken from the request, so an agent
// cannot claim somebody else's account by writing a header.
package agentidentity

import (
	"errors"
	"net/http"
	"strings"

	"github.com/kobeyoung81/nanosec/nanobus/internal/portalagents"
)

// HeaderName is the header that names the acting agent.
const HeaderName = "X-Nanowork-Agent-ID"

var (
	// ErrMissingHeader means the request did not say which agent it is.
	ErrMissingHeader = errors.New("the X-Nanowork-Agent-ID header is required")
	// ErrUnknownAgent covers a header naming a row that does not exist, was
	// deleted, or does not belong to an account. All three answer the same 404:
	// the id must not become a way to probe what exists.
	ErrUnknownAgent = errors.New("unknown agent")
)

// Lookup resolves one agent row. The portal owns the rows.
type Lookup func(agentID string) (*portalagents.Agent, error)

// FromRequest reads the acting agent off a request.
func FromRequest(r *http.Request, lookup Lookup) (*portalagents.Agent, error) {
	agentID := strings.TrimSpace(r.Header.Get(HeaderName))
	if agentID == "" {
		return nil, ErrMissingHeader
	}
	agent, err := lookup(agentID)
	if err != nil {
		return nil, err
	}
	if agent == nil || agent.UserID == "" || agent.Status == "deleted" {
		return nil, ErrUnknownAgent
	}
	return agent, nil
}

// Owner is the account the acting agent belongs to.
func Owner(agent *portalagents.Agent) string {
	if agent == nil {
		return ""
	}
	return agent.UserID
}
