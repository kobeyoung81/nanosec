package server

import (
	"net/http"
	"strings"
	"testing"

	"github.com/kobeyoung81/nanosec/nanoworkspace/internal/auth"
)

// TestRootQueryIsForwarded pins that the file gateway keeps the root query
// parameter on every forwarded file call (and leaves it off when the caller
// did not send one), while path/to travel verbatim.
func TestRootQueryIsForwarded(t *testing.T) {
	srv, key, seen := testServer(t, http.StatusOK, `{"entries":[]}`)
	token := mintToken(t, key, "alice", auth.RoleUser)

	cases := []struct {
		name     string
		method   string
		url      string
		body     string
		wantPath string
	}{
		{
			name:     "list with root",
			method:   http.MethodGet,
			url:      "/api/user/v1/files/agent-1?path=agents%2Fx&root=user",
			wantPath: "/api/v1/files/agent-1?path=agents%2Fx&root=user",
		},
		{
			name:     "content get with root",
			method:   http.MethodGet,
			url:      "/api/user/v1/files/agent-1/content?path=agents%2Fx%2Fa.txt&root=user",
			wantPath: "/api/v1/files/agent-1/content?path=agents%2Fx%2Fa.txt&root=user",
		},
		{
			name:     "content put with root",
			method:   http.MethodPut,
			url:      "/api/user/v1/files/agent-1/content?path=agents%2Fx%2Fa.txt&root=user",
			body:     "data",
			wantPath: "/api/v1/files/agent-1/content?path=agents%2Fx%2Fa.txt&root=user",
		},
		{
			name:     "content delete with root",
			method:   http.MethodDelete,
			url:      "/api/user/v1/files/agent-1/content?path=agents%2Fx%2Fa.txt&root=user",
			wantPath: "/api/v1/files/agent-1/content?path=agents%2Fx%2Fa.txt&root=user",
		},
		{
			name:     "mkdir with root",
			method:   http.MethodPost,
			url:      "/api/user/v1/files/agent-1/mkdir?path=agents%2Fx%2Fdir&root=user",
			wantPath: "/api/v1/files/agent-1/mkdir?path=agents%2Fx%2Fdir&root=user",
		},
		{
			name:     "rename with root",
			method:   http.MethodPost,
			url:      "/api/user/v1/files/agent-1/rename?path=a.txt&to=b.txt&root=user",
			wantPath: "/api/v1/files/agent-1/rename?path=a.txt&root=user&to=b.txt",
		},
		{
			name:     "copy with root",
			method:   http.MethodPost,
			url:      "/api/user/v1/files/agent-1/copy?path=a.txt&to=b.txt&root=user",
			wantPath: "/api/v1/files/agent-1/copy?path=a.txt&root=user&to=b.txt",
		},
		{
			name:     "list without root",
			method:   http.MethodGet,
			url:      "/api/user/v1/files/agent-1?path=notes",
			wantPath: "/api/v1/files/agent-1?path=notes",
		},
		{
			name:     "rename without root",
			method:   http.MethodPost,
			url:      "/api/user/v1/files/agent-1/rename?path=a.txt&to=b.txt",
			wantPath: "/api/v1/files/agent-1/rename?path=a.txt&to=b.txt",
		},
	}

	for _, tc := range cases {
		*seen = (*seen)[:0]
		resp := do(t, srv, tc.method, tc.url, token, tc.body)
		if resp.StatusCode != http.StatusOK {
			t.Errorf("%s: status = %d, want 200", tc.name, resp.StatusCode)
		}
		if len(*seen) != 1 {
			t.Errorf("%s: forwarded %d requests, want 1", tc.name, len(*seen))
			continue
		}
		if got := (*seen)[0].Path; got != tc.wantPath {
			t.Errorf("%s: forwarded path = %q, want %q", tc.name, got, tc.wantPath)
		}
		if tc.wantPath != "" && strings.Contains(tc.url, "root=user") && !strings.Contains((*seen)[0].Path, "root=user") {
			t.Errorf("%s: root=user was dropped", tc.name)
		}
	}
}
