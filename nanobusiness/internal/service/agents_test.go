package service

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// The portal answers one wrapped object — {"agent": {...}} — and the MCP surface
// resolves the tenant from it because an agent carries no org header. Decoding
// that body flat made every agent without a deterministic id look tenantless:
// its task_claim came back not_found even though the task was right there.
func TestOrgOfAgent_ReadsTheWrappedAnswer(t *testing.T) {
	var gotPath, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth = r.URL.Path, r.Header.Get("Authorization")
		io.WriteString(w, `{"agent":{"id":"product-1","user_id":"u1","type_id":"build"}}`)
	}))
	defer srv.Close()

	s := &Service{}
	s.SetPortal(srv.URL, "tok")
	org, err := s.OrgOfAgent(context.Background(), "product-1")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if org != "u:u1" {
		t.Fatalf("org = %q, want u:u1", org)
	}
	if gotPath != "/internal/v1/agents/product-1" {
		t.Fatalf("path = %q", gotPath)
	}
	if gotAuth != "Bearer tok" {
		t.Fatalf("auth = %q", gotAuth)
	}
}

// A flat answer (the old shape) must not be mistaken for a resolved owner: an
// empty tenant is what produced not_found, so it has to fail loudly here.
func TestOrgOfAgent_RejectsAFlatAnswer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"id":"product-1","user_id":""}`)
	}))
	defer srv.Close()

	s := &Service{}
	s.SetPortal(srv.URL, "tok")
	if _, err := s.OrgOfAgent(context.Background(), "product-1"); err == nil {
		t.Fatal("a flat answer must not resolve an owner")
	}
}

// The deterministic ids still resolve without the portal, which is why the
// genesis agent kept working while every named agent did not.
func TestOrgOfAgent_FallsBackForDeterministicIDs(t *testing.T) {
	s := &Service{}
	if org, err := s.OrgOfAgent(context.Background(), "u1-nanosec"); err != nil || org != "u:u1" {
		t.Fatalf("genesis fallback: %q %v", org, err)
	}
	if org, err := s.OrgOfAgent(context.Background(), "u1-default"); err != nil || org != "u:u1" {
		t.Fatalf("default fallback: %q %v", org, err)
	}
}
