package agentidentity

import (
	"errors"
	"net/http/httptest"
	"testing"

	"github.com/kobeyoung81/nanosec/nanobus/internal/portalagents"
)

func lookupFrom(rows map[string]*portalagents.Agent) Lookup {
	return func(id string) (*portalagents.Agent, error) { return rows[id], nil }
}

func TestFromRequest(t *testing.T) {
	rows := map[string]*portalagents.Agent{
		"a-1":      {ID: "a-1", UserID: "u-1", Status: "running"},
		"a-dead":   {ID: "a-dead", UserID: "u-1", Status: "deleted"},
		"a-orphan": {ID: "a-orphan", Status: "running"},
	}

	// ① no header: a 404-shaped error, never a guess.
	rec := httptest.NewRequest("GET", "/api/v1/agents", nil)
	if _, err := FromRequest(rec, lookupFrom(rows)); !errors.Is(err, ErrMissingHeader) {
		t.Fatalf("no header: err = %v, want ErrMissingHeader", err)
	}

	// ② a row that exists and belongs to an account.
	rec = httptest.NewRequest("GET", "/api/v1/agents", nil)
	rec.Header.Set(HeaderName, "a-1")
	agent, err := FromRequest(rec, lookupFrom(rows))
	if err != nil || agent == nil || Owner(agent) != "u-1" {
		t.Fatalf("known agent = (%v, %v), want owner u-1", agent, err)
	}

	// ③ unknown, deleted and owner-less all answer the same thing.
	for _, id := range []string{"nobody", "a-dead", "a-orphan"} {
		rec = httptest.NewRequest("GET", "/api/v1/agents", nil)
		rec.Header.Set(HeaderName, id)
		if _, err := FromRequest(rec, lookupFrom(rows)); !errors.Is(err, ErrUnknownAgent) {
			t.Errorf("%s: err = %v, want ErrUnknownAgent", id, err)
		}
	}

	// ④ a lookup failure is not swallowed into "unknown": the caller decides.
	rec = httptest.NewRequest("GET", "/api/v1/agents", nil)
	rec.Header.Set(HeaderName, "a-1")
	if _, err := FromRequest(rec, func(string) (*portalagents.Agent, error) {
		return nil, errors.New("portal down")
	}); err == nil || errors.Is(err, ErrUnknownAgent) {
		t.Fatalf("lookup failure = %v, want a distinct error", err)
	}
}
