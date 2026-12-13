package provider

import (
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

// labelShape is the character set and length every generated identifier must
// satisfy (AC-35).
var labelShape = regexp.MustCompile(`^[A-Za-z0-9._:-]{8,128}$`)

// setVersion pins the reported build version for the duration of one test.
func setVersion(t *testing.T, v string) {
	t.Helper()
	prev := clientVersionString()
	SetClientVersion(v)
	t.Cleanup(func() { SetClientVersion(prev) })
}

func TestClientUserAgent_Shape(t *testing.T) {
	setVersion(t, "dev-ed53dc9")

	ua := clientUserAgent()
	// AC-6: nanosec/<version> (<os>; <arch>).
	shape := regexp.MustCompile(`^nanosec/\S+ \([^;()]+; [^;()]+\)$`)
	if !shape.MatchString(ua) {
		t.Fatalf("user agent %q does not match %s", ua, shape)
	}
	// AC-8: the platform segments come from the runtime.
	if !strings.Contains(ua, runtime.GOOS) || !strings.Contains(ua, runtime.GOARCH) {
		t.Fatalf("user agent %q does not carry %s/%s", ua, runtime.GOOS, runtime.GOARCH)
	}
	// AC-6: stable within one build.
	if again := clientUserAgent(); again != ua {
		t.Fatalf("user agent is not stable: %q != %q", again, ua)
	}
	// AC-6: neither the version nor a platform segment may contain a space, and
	// the identity may not carry a session, user, host or path (AC-9).
	inner := strings.TrimSuffix(strings.TrimPrefix(ua, "nanosec/"), ")")
	version, platform, ok := strings.Cut(inner, " (")
	if !ok {
		t.Fatalf("user agent %q is not nanosec/<version> (<os>; <arch>)", ua)
	}
	for _, segment := range append([]string{version}, strings.Split(platform, "; ")...) {
		if segment == "" || strings.ContainsAny(segment, " /@()") {
			t.Fatalf("user agent segment %q is empty or carries a space, slash, @ or parenthesis", segment)
		}
	}
	if strings.Contains(ua, "web:") || strings.Contains(ua, "/home") || strings.Contains(ua, "@") {
		t.Fatalf("user agent %q leaks a session, path or account", ua)
	}
}

func TestClientUserAgent_VersionSource(t *testing.T) {
	setVersion(t, "")
	if got := clientUserAgent(); !strings.HasPrefix(got, "nanosec/dev (") {
		t.Fatalf("empty version => %q, want nanosec/dev prefix", got)
	}

	setVersion(t, "dev-abc1234")
	if got := clientUserAgent(); !strings.HasPrefix(got, "nanosec/dev-abc1234 (") {
		t.Fatalf("stamped version => %q", got)
	}

	// A new version applies to requests built after it, not retroactively.
	before := clientUserAgent()
	setVersion(t, "v1.2.3")
	if after := clientUserAgent(); after == before || !strings.HasPrefix(after, "nanosec/v1.2.3 (") {
		t.Fatalf("version change did not apply: %q", after)
	}
}

func TestNewRequestID_UniqueAndShaped(t *testing.T) {
	seen := make(map[string]struct{}, 10000)
	for i := 0; i < 10000; i++ {
		id := newRequestID()
		if !labelShape.MatchString(id) {
			t.Fatalf("request id %q violates the label shape", id)
		}
		if len(id) > 128 {
			t.Fatalf("request id %q is longer than 128 characters", id)
		}
		if _, dup := seen[id]; dup {
			t.Fatalf("request id %q repeated after %d samples", id, i)
		}
		seen[id] = struct{}{}
	}
	if len(seen) != 10000 {
		t.Fatalf("got %d unique request ids, want 10000", len(seen))
	}
}

func TestApplyClientLabels_SessionFallback(t *testing.T) {
	setVersion(t, "dev-test")

	// AC-25/AC-26: an empty session degrades to a one-time value instead of
	// dropping the header, and two calls never share it.
	first := newLabeledRequest(t, "", "")
	second := newLabeledRequest(t, "", "")
	s1 := first.Header.Get(headerSessionID)
	s2 := second.Header.Get(headerSessionID)
	if s1 == "" || s2 == "" {
		t.Fatalf("session header missing: %q / %q", s1, s2)
	}
	if s1 == s2 {
		t.Fatalf("one-time sessions repeated: %q", s1)
	}
	// AC-18: the one-time session and the request id are two different values.
	if first.Header.Get(headerRequestID) == s1 {
		t.Fatalf("session and request id share the value %q", s1)
	}

	// AC-10: a real session is copied verbatim, never rewritten.
	req := newLabeledRequest(t, "web:abc-123", "")
	if got := req.Header.Get(headerSessionID); got != "web:abc-123" {
		t.Fatalf("session header = %q, want the caller's value", got)
	}
}

func TestApplyClientLabels_ParentPresence(t *testing.T) {
	// AC-21: no parent => the header is absent, not empty.
	req := newLabeledRequest(t, "web:abc", "")
	if vals, ok := req.Header[http.CanonicalHeaderKey(headerParentID)]; ok {
		t.Fatalf("parent header present without a parent: %v", vals)
	}

	// AC-19: the parent value is copied verbatim.
	parent := "web:abc"
	req = newLabeledRequest(t, "sub:child", parent)
	if got := req.Header.Get(headerParentID); got != parent {
		t.Fatalf("parent header = %q, want %q", got, parent)
	}
}

func TestApplyClientLabels_NoUpstreamHeaders(t *testing.T) {
	req := newLabeledRequest(t, "web:abc", "")
	req.Header.Set("HTTP-Referer", "https://example.test") // a caller's own header survives untouched
	for name := range req.Header {
		lower := strings.ToLower(name)
		switch {
		case strings.HasPrefix(lower, "x-opencode-"):
			t.Fatalf("upstream-specific header %q was injected", name)
		case lower == "x-title", strings.HasPrefix(lower, "x-openrouter-"):
			t.Fatalf("upstream-specific header %q was injected", name)
		}
	}
}

func TestApplyClientLabels_SizeBudget(t *testing.T) {
	setVersion(t, "dev-ed53dc9")
	// NFR-3/AC-37: header overhead is measured as a net increment over the Go
	// default user agent, and no single value exceeds 128 characters.
	const goDefaultUA = "Go-http-client/1.1"
	net := len(clientUserAgent()) - len(goDefaultUA) +
		len(headerRequestID) + 2 + 36 + 2 // ": " + uuid + CRLF
	if net > 320 {
		t.Fatalf("main-conversation header overhead = %d B, want <= 320", net)
	}

	// A delegated call also gains the X-Session-Id line it did not have before,
	// so its increment is the main one plus that line plus the parent line.
	parent := strings.Repeat("a", 40)
	subagentSession := "sub:" + strings.Repeat("b", 36)
	withParent := net +
		len(headerSessionID) + 2 + len(subagentSession) + 2 +
		len(headerParentID) + 2 + len(parent) + 2
	if withParent > 320 {
		t.Fatalf("subagent header overhead = %d B, want <= 320", withParent)
	}
	t.Logf("header overhead: main %d B, subagent %d B (limit 320)", net, withParent)

	req := newLabeledRequest(t, "web:abc", parent)
	for _, name := range []string{headerSessionID, headerParentID, headerRequestID} {
		if got := req.Header.Get(name); len(got) > 128 {
			t.Fatalf("%s value is %d characters, want <= 128", name, len(got))
		}
	}
}

func TestApplyClientLabels_OverheadP95(t *testing.T) {
	if testing.Short() {
		t.Skip("timing sample")
	}
	const samples = 1000
	durs := make([]time.Duration, samples)
	for i := 0; i < samples; i++ {
		req, err := http.NewRequest(http.MethodPost, "http://example.test/v1/chat/completions", nil)
		if err != nil {
			t.Fatalf("NewRequest: %v", err)
		}
		start := time.Now()
		applyClientLabels(req, "web:abc", "")
		durs[i] = time.Since(start)
	}
	sort.Slice(durs, func(i, j int) bool { return durs[i] < durs[j] })
	p95 := durs[(samples*95)/100]
	if p95 > 2*time.Millisecond {
		t.Fatalf("label overhead P95 = %s, want <= 2ms", p95)
	}
}

// TestHeaderNamesSingleCallSite enforces AC-41's code half: the label header
// names may only be written from labels.go, and each may be written exactly
// once, so a new call path cannot grow a second injection point.
func TestHeaderNamesSingleCallSite(t *testing.T) {
	names := map[string]bool{headerSessionID: true, headerParentID: true, headerRequestID: true}
	sets := map[string]int{}
	files, err := parsePackageFiles(".")
	if err != nil {
		t.Fatalf("parse package: %v", err)
	}
	if len(files) == 0 {
		t.Fatal("no non-test files parsed")
	}
	for name, file := range files {
		ast.Inspect(file, func(n ast.Node) bool {
			switch node := n.(type) {
			case *ast.BasicLit:
				if node.Kind != token.STRING {
					return true
				}
				val, uerr := strconv.Unquote(node.Value)
				if uerr != nil || !names[val] {
					return true
				}
				if name != "labels.go" {
					t.Errorf("%s: header name %q appears outside labels.go", name, val)
				}
			case *ast.CallExpr:
				sel, ok := node.Fun.(*ast.SelectorExpr)
				if !ok || sel.Sel.Name != "Set" || len(node.Args) == 0 {
					return true
				}
				if !isHeaderReceiver(sel.X) {
					return true
				}
				key := setKey(node.Args[0])
				if !names[key] {
					return true
				}
				sets[key]++
				if name != "labels.go" {
					t.Errorf("%s: Header.Set(%s) outside labels.go", name, key)
				}
			}
			return true
		})
	}
	for name := range names {
		if sets[name] != 1 {
			t.Errorf("%s is written %d times, want exactly 1", name, sets[name])
		}
	}
}

// isHeaderReceiver reports whether expr names an http.Header value, either
// directly (Header.Set) or through a field/parameter (req.Header.Set).
func isHeaderReceiver(expr ast.Expr) bool {
	switch v := expr.(type) {
	case *ast.Ident:
		return v.Name == "Header"
	case *ast.SelectorExpr:
		return v.Sel.Name == "Header"
	}
	return false
}

func setKey(arg ast.Expr) string {
	switch v := arg.(type) {
	case *ast.Ident:
		switch v.Name {
		case "headerSessionID":
			return headerSessionID
		case "headerParentID":
			return headerParentID
		case "headerRequestID":
			return headerRequestID
		}
	case *ast.BasicLit:
		if v.Kind == token.STRING {
			if s, err := strconv.Unquote(v.Value); err == nil {
				return s
			}
		}
	}
	return ""
}

func newLabeledRequest(t *testing.T, sessionID, parentID string) *http.Request {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, "http://example.test/v1/chat/completions", nil)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	applyClientLabels(req, sessionID, parentID)
	return req
}

// parsePackageFiles parses the package's non-test sources so the header test can
// assert on call sites rather than on runtime behaviour.
func parsePackageFiles(dir string) (map[string]*ast.File, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	out := map[string]*ast.File{}
	fset := token.NewFileSet()
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(dir, name), nil, 0)
		if err != nil {
			return nil, err
		}
		out[name] = f
	}
	return out, nil
}

// TestApplyClientLabels_NilHeader covers the defensive branch: a request built
// without a header map must be labelled, not panic.
func TestApplyClientLabels_NilHeader(t *testing.T) {
	req := &http.Request{}
	if req.Header != nil {
		t.Fatal("the zero request already has a header map")
	}
	applyClientLabels(req, "web:abc", "")
	if req.Header == nil {
		t.Fatal("applyClientLabels left the header map nil")
	}
	if got := req.Header.Get(headerSessionID); got != "web:abc" {
		t.Fatalf("session = %q, want web:abc", got)
	}
	if got := req.Header.Get("User-Agent"); !strings.HasPrefix(got, "nanosec/") {
		t.Fatalf("user agent = %q", got)
	}
}
