package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kobeyoung81/nanosec/nanoadmin/internal/busclient"
	"github.com/kobeyoung81/nanosec/nanoadmin/internal/config"
)

// A type-level switch is useless if the agents never hear about it: the console
// writes the baseline here and the bus is what makes every running agent re-pull
// its catalogue. Both the set and the delete must broadcast.

type fakeCapabilityState struct {
	set    int
	delete int
}

func (f *fakeCapabilityState) SetTypeCapabilityState(typeID, kind, ref string, defaultEnabled bool, locked string) error {
	f.set++
	return nil
}

func (f *fakeCapabilityState) DeleteTypeCapabilityState(typeID, kind, ref string) error {
	f.delete++
	return nil
}

func busSpy(t *testing.T) (*httptest.Server, <-chan string) {
	t.Helper()
	kinds := make(chan string, 4)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Kind string `json:"kind"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		select {
		case kinds <- body.Kind:
		default:
		}
		w.WriteHeader(http.StatusAccepted)
	}))
	t.Cleanup(ts.Close)
	return ts, kinds
}

func capabilityServer(t *testing.T) (*Server, *fakeCapabilityState, <-chan string) {
	t.Helper()
	ts, kinds := busSpy(t)
	st := &fakeCapabilityState{}
	s := New(config.Config{InternalToken: "test"}, nil).WithCapabilityState(st).WithBus(busclient.New(ts.URL, "token"))
	return s, st, kinds
}

func TestRestSetTypeCapability_BroadcastsTheChange(t *testing.T) {
	s, st, kinds := capabilityServer(t)
	req := httptest.NewRequest(http.MethodPut, "/api/v1/agent-types/t-bcast/capabilities",
		strings.NewReader(`{"kind":"mcp","ref":"mcp:bu-authoring","default_enabled":true}`))
	req.SetPathValue("id", "t-bcast")
	rec := httptest.NewRecorder()
	s.restSetTypeCapability(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d (%s)", rec.Code, rec.Body.String())
	}
	if st.set != 1 {
		t.Fatalf("the store was written %d times", st.set)
	}
	select {
	case kind := <-kinds:
		if kind != "mcp" {
			t.Fatalf("broadcast kind = %q, want mcp", kind)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no capability broadcast after the write")
	}
}

func TestRestDeleteTypeCapability_BroadcastsTheChange(t *testing.T) {
	s, st, kinds := capabilityServer(t)
	req := httptest.NewRequest(http.MethodDelete,
		"/api/v1/agent-types/t-bcast-del/capabilities?kind=mcp&ref=mcp:bu-authoring", nil)
	req.SetPathValue("id", "t-bcast-del")
	rec := httptest.NewRecorder()
	s.restDeleteTypeCapability(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d (%s)", rec.Code, rec.Body.String())
	}
	if st.delete != 1 {
		t.Fatalf("the store was written %d times", st.delete)
	}
	select {
	case kind := <-kinds:
		if kind != "mcp" {
			t.Fatalf("broadcast kind = %q, want mcp", kind)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no capability broadcast after the delete")
	}
}

// A refused write must not broadcast: the catalogue did not change.
func TestRestSetTypeCapability_NoBroadcastWhenTheWriteFails(t *testing.T) {
	ts, kinds := busSpy(t)
	s := New(config.Config{InternalToken: "test"}, nil).
		WithCapabilityState(errCapabilityState{}).
		WithBus(busclient.New(ts.URL, "token"))
	req := httptest.NewRequest(http.MethodPut, "/api/v1/agent-types/x/capabilities",
		strings.NewReader(`{"kind":"mcp","ref":"mcp:bu-authoring","default_enabled":true}`))
	req.SetPathValue("id", "x")
	rec := httptest.NewRecorder()
	s.restSetTypeCapability(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d", rec.Code)
	}
	select {
	case kind := <-kinds:
		t.Fatalf("broadcast %q after a failed write", kind)
	case <-time.After(300 * time.Millisecond):
	}
}

var errTestRefused = errors.New("refused by the catalogue")

type errCapabilityState struct{}

func (errCapabilityState) SetTypeCapabilityState(typeID, kind, ref string, defaultEnabled bool, locked string) error {
	return errTestRefused
}

func (errCapabilityState) DeleteTypeCapabilityState(typeID, kind, ref string) error {
	return errTestRefused
}
