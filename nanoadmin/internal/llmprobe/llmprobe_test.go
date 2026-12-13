package llmprobe

import (
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

var labelShape = regexp.MustCompile(`^[A-Za-z0-9._:-]{8,128}$`)

// probeCapture is what the endpoint saw for one request.
type probeCapture struct {
	ua        string
	session   string
	requestID string
	parent    string
	parentSet bool
	path      string
}

// serveProbe answers like an OpenAI-compatible endpoint and records the labels.
func serveProbe(t *testing.T, captures *[]probeCapture, status int, body string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, parentSet := r.Header[http.CanonicalHeaderKey(headerParentID)]
		*captures = append(*captures, probeCapture{
			ua:        r.Header.Get("User-Agent"),
			session:   r.Header.Get(headerSessionID),
			requestID: r.Header.Get(headerRequestID),
			parent:    r.Header.Get(headerParentID),
			parentSet: parentSet,
			path:      r.URL.Path,
		})
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// TestProbeModel_SendsLabels pins the console "test connection" call: three
// labels on the wire, no parent, and a user agent shaped like the agent's.
func TestProbeModel_SendsLabels(t *testing.T) {
	var captures []probeCapture
	srv := serveProbe(t, &captures, http.StatusOK, `{"choices":[{"message":{"content":"ok"}}]}`)

	if _, err := ProbeModel(context.Background(), "openai", srv.URL, "key", "model", "dev-ed53dc9"); err != nil {
		t.Fatalf("ProbeModel: %v", err)
	}
	if len(captures) != 1 {
		t.Fatalf("captured %d requests, want 1", len(captures))
	}
	c := captures[0]
	wantUA := "nanosec/dev-ed53dc9 (" + runtime.GOOS + "; " + runtime.GOARCH + ")"
	if c.ua != wantUA {
		t.Errorf("user agent = %q, want %q", c.ua, wantUA)
	}
	if !labelShape.MatchString(c.session) {
		t.Errorf("session = %q, want a shaped label", c.session)
	}
	if !labelShape.MatchString(c.requestID) {
		t.Errorf("request id = %q, want a shaped label", c.requestID)
	}
	if c.parentSet {
		t.Errorf("probe carried a parent session header: %q", c.parent)
	}
}

// TestProbeModel_OneTimeSession pins that two probes are two independent
// requests: neither label is reused.
func TestProbeModel_OneTimeSession(t *testing.T) {
	var captures []probeCapture
	srv := serveProbe(t, &captures, http.StatusOK, `{"choices":[{"message":{"content":"ok"}}]}`)

	for i := 0; i < 2; i++ {
		if _, err := ProbeModel(context.Background(), "openai", srv.URL, "key", "model", "dev"); err != nil {
			t.Fatalf("ProbeModel %d: %v", i, err)
		}
	}
	if len(captures) != 2 {
		t.Fatalf("captured %d requests, want 2", len(captures))
	}
	if captures[0].session == captures[1].session {
		t.Errorf("probe session repeated: %q", captures[0].session)
	}
	if captures[0].requestID == captures[1].requestID {
		t.Errorf("probe request id repeated: %q", captures[0].requestID)
	}
}

// TestProbeProvider_SendsLabels covers the second probe request ("fetch model
// list"): it goes through the same label helper, so the module still has one
// injection point.
func TestProbeProvider_SendsLabels(t *testing.T) {
	var captures []probeCapture
	srv := serveProbe(t, &captures, http.StatusOK, `{"data":[{"id":"m1"}]}`)

	if _, err := ProbeProvider(context.Background(), "openai", srv.URL, "key", "dev-ed53dc9"); err != nil {
		t.Fatalf("ProbeProvider: %v", err)
	}
	if len(captures) != 1 {
		t.Fatalf("captured %d requests, want 1", len(captures))
	}
	c := captures[0]
	if !strings.HasPrefix(c.ua, "nanosec/dev-ed53dc9 (") {
		t.Errorf("user agent = %q", c.ua)
	}
	if !labelShape.MatchString(c.session) || !labelShape.MatchString(c.requestID) {
		t.Errorf("labels missing on the model-list probe: %q / %q", c.session, c.requestID)
	}
	if c.parentSet {
		t.Errorf("probe carried a parent session header: %q", c.parent)
	}
}

// TestProbeModel_ErrorSemanticsUnchanged pins that adding labels did not alter
// the probe's error strings: the console renders them verbatim.
func TestProbeModel_ErrorSemanticsUnchanged(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"unauthorized", http.StatusUnauthorized, `{"error":"nope"}`, "HTTP 401: "},
		{"server error", http.StatusInternalServerError, `oops`, "HTTP 500: "},
		{"not json", http.StatusOK, `not-json`, "unexpected response: "},
		{"empty choices", http.StatusOK, `{"choices":[]}`, "empty completion"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var captures []probeCapture
			srv := serveProbe(t, &captures, tc.status, tc.body)
			_, err := ProbeModel(context.Background(), "openai", srv.URL, "key", "model", "dev")
			if err == nil {
				t.Fatal("expected an error")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %q, want it to contain %q", err, tc.want)
			}
		})
	}

	if _, err := ProbeModel(context.Background(), "openai", "http://example.test", "key", "  ", "dev"); err == nil || err.Error() != "model is required" {
		t.Fatalf("empty model error = %v, want %q", err, "model is required")
	}
}

// TestProbeHeaderNamesSingleCallSite enforces the module half of AC-41: every
// label header is written from labels.go only, once each.
func TestProbeHeaderNamesSingleCallSite(t *testing.T) {
	for name, count := range countHeaderWrites(t) {
		if count != 1 {
			t.Errorf("%s is written %d times, want exactly 1", name, count)
		}
	}
}

// countHeaderWrites parses the package's non-test sources and counts, per label
// header name, how many Header.Set calls write it. It also fails the test when a
// name is written outside labels.go, so a future call path cannot quietly grow a
// second injection point.
func countHeaderWrites(t *testing.T) map[string]int {
	t.Helper()
	names := map[string]bool{headerSessionID: true, headerParentID: true, headerRequestID: true}
	counts := map[string]int{}
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	fset := token.NewFileSet()
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			switch node := n.(type) {
			case *ast.BasicLit:
				if node.Kind != token.STRING {
					return true
				}
				if val, uerr := strconv.Unquote(node.Value); uerr == nil && names[val] && name != "labels.go" {
					t.Errorf("%s: header name %q appears outside labels.go", name, val)
				}
			case *ast.CallExpr:
				sel, ok := node.Fun.(*ast.SelectorExpr)
				if !ok || sel.Sel.Name != "Set" || len(node.Args) == 0 {
					return true
				}
				switch recv := sel.X.(type) {
				case *ast.Ident:
					if recv.Name != "Header" {
						return true
					}
				case *ast.SelectorExpr:
					if recv.Sel.Name != "Header" {
						return true
					}
				default:
					return true
				}
				key := ""
				switch arg := node.Args[0].(type) {
				case *ast.Ident:
					switch arg.Name {
					case "headerSessionID":
						key = headerSessionID
					case "headerParentID":
						key = headerParentID
					case "headerRequestID":
						key = headerRequestID
					}
				case *ast.BasicLit:
					if arg.Kind == token.STRING {
						key, _ = strconv.Unquote(arg.Value)
					}
				}
				if !names[key] {
					return true
				}
				counts[key]++
				if name != "labels.go" {
					t.Errorf("%s: Header.Set(%s) outside labels.go", name, key)
				}
			}
			return true
		})
	}
	return counts
}

// TestProbeModel_EmptyVersionFallsBack pins design §2.3: an unset version still
// produces a well-formed user agent instead of "nanosec/ (".
func TestProbeModel_EmptyVersionFallsBack(t *testing.T) {
	var captures []probeCapture
	srv := serveProbe(t, &captures, http.StatusOK, `{"choices":[{"message":{"content":"ok"}}]}`)

	if _, err := ProbeModel(context.Background(), "openai", srv.URL, "key", "model", ""); err != nil {
		t.Fatalf("ProbeModel: %v", err)
	}
	if len(captures) != 1 {
		t.Fatalf("captured %d requests, want 1", len(captures))
	}
	want := "nanosec/dev (" + runtime.GOOS + "; " + runtime.GOARCH + ")"
	if captures[0].ua != want {
		t.Fatalf("user agent = %q, want %q", captures[0].ua, want)
	}
}

// TestApplyLabels_NilHeader covers the defensive branch: a request built without
// a header map must be labelled, not panic.
func TestApplyLabels_NilHeader(t *testing.T) {
	req := &http.Request{}
	applyLabels(req, "dev-ed53dc9")
	if req.Header == nil {
		t.Fatal("applyLabels left the header map nil")
	}
	if got := req.Header.Get("User-Agent"); !strings.HasPrefix(got, "nanosec/dev-ed53dc9 (") {
		t.Fatalf("user agent = %q", got)
	}
	if req.Header.Get(headerSessionID) == "" || req.Header.Get(headerRequestID) == "" {
		t.Fatalf("labels missing: %v", req.Header)
	}
}
