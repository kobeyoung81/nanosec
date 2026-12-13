package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/kobeyoung81/nanosec/nanoagent/internal/provider"
	"github.com/kobeyoung81/nanosec/nanoagent/internal/tool"
)

// headersBaselinePath holds the pre-change behaviour captured from the commit
// before the outbound-label batch. Merging deploys, so once the change is on
// develop the old wire behaviour can no longer be recorded (NFR-4).
const headersBaselinePath = "testdata/headers-baseline.json"

// baselineRecord is what one fixture observed. Only the invariants that must not
// move are compared later (see comparedFields); header values are recorded for
// the report but never compared, because they are what this batch changes.
type baselineRecord struct {
	BodyKeys      []string `json:"body_keys,omitempty"`
	Deltas        []string `json:"deltas,omitempty"`
	ErrorKind     string   `json:"error_kind,omitempty"`
	ErrorText     string   `json:"error_text,omitempty"`
	OK            bool     `json:"ok"`
	SessionValue  string   `json:"session_value,omitempty"`
	Headers       []string `json:"headers,omitempty"`
	UserAgent     string   `json:"user_agent,omitempty"`
	SessionHeader string   `json:"session_header,omitempty"`
	ParentPresent bool     `json:"parent_present,omitempty"`
}

type baselineFile struct {
	CapturedFrom string                    `json:"captured_from"`
	Note         string                    `json:"note"`
	Fixtures     map[string]baselineRecord `json:"fixtures"`
}

// comparedFields names the fields each fixture is judged on after the change.
var comparedFields = map[string][]string{
	"main_stream":  {"OK", "BodyKeys", "Deltas", "SessionHeader"},
	"chat":         {"OK", "BodyKeys", "SessionHeader"},
	"title":        {"OK", "SessionValue"},
	"summarize":    {"OK", "SessionValue"},
	"subagent":     {"OK"},
	"upstream_4xx": {"OK", "ErrorKind", "SessionHeader"},
	"upstream_5xx": {"OK", "ErrorKind", "SessionHeader"},
	"timeout":      {"OK", "ErrorKind", "SessionHeader"},
	"stream_cut":   {"OK", "ErrorKind", "SessionHeader"},
}

// TestCaptureHeadersBaseline records the pre-change behaviour. It only runs with
// OUTBOUND_HEADERS_BASELINE=write, which is done once, on the commit before the
// labels batch.
func TestCaptureHeadersBaseline(t *testing.T) {
	if os.Getenv("OUTBOUND_HEADERS_BASELINE") != "write" {
		t.Skip("set OUTBOUND_HEADERS_BASELINE=write to record the baseline")
	}
	fixtures := runHeaderFixtures(t)
	payload := baselineFile{
		CapturedFrom: os.Getenv("OUTBOUND_HEADERS_BASELINE_FROM"),
		Note:         "captured before the outbound-label batch; header values are recorded but not compared",
		Fixtures:     fixtures,
	}
	raw, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		t.Fatalf("marshal baseline: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(headersBaselinePath), 0o755); err != nil {
		t.Fatalf("create testdata: %v", err)
	}
	if err := os.WriteFile(headersBaselinePath, append(raw, '\n'), 0o644); err != nil {
		t.Fatalf("write baseline: %v", err)
	}
	t.Logf("wrote %s with %d fixtures", headersBaselinePath, len(fixtures))
}

// TestCompareHeadersBaseline re-runs the same fixtures and fails when an
// invariant that must not move did move.
func TestCompareHeadersBaseline(t *testing.T) {
	raw, err := os.ReadFile(headersBaselinePath)
	if err != nil {
		t.Fatalf("read baseline: %v", err)
	}
	var want baselineFile
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatalf("parse baseline: %v", err)
	}
	got := runHeaderFixtures(t)

	for name, fields := range comparedFields {
		w, ok := want.Fixtures[name]
		if !ok {
			t.Fatalf("baseline has no fixture %q", name)
		}
		g, ok := got[name]
		if !ok {
			t.Fatalf("fixture %q produced no record", name)
		}
		for _, field := range fields {
			switch field {
			case "OK":
				if g.OK != w.OK {
					t.Errorf("%s: ok = %v, baseline %v (error: %s)", name, g.OK, w.OK, g.ErrorText)
				}
			case "BodyKeys":
				if !equalStrings(g.BodyKeys, w.BodyKeys) {
					t.Errorf("%s: request-body keys = %v, baseline %v", name, g.BodyKeys, w.BodyKeys)
				}
			case "Deltas":
				if !equalStrings(g.Deltas, w.Deltas) {
					t.Errorf("%s: stream deltas = %v, baseline %v", name, g.Deltas, w.Deltas)
				}
			case "ErrorKind":
				if g.ErrorKind != w.ErrorKind {
					t.Errorf("%s: error class = %q, baseline %q", name, g.ErrorKind, w.ErrorKind)
				}
			case "SessionValue":
				if g.SessionValue != w.SessionValue {
					t.Errorf("%s: session value = %q, baseline %q", name, g.SessionValue, w.SessionValue)
				}
			case "SessionHeader":
				// AC-34's strongest evidence: the value the gateway already
				// receives must not drift. The baseline recorded it from the code
				// before this batch, where the same calls sent the same value.
				if g.SessionHeader != w.SessionHeader {
					t.Errorf("%s: X-Session-Id = %q, baseline %q", name, g.SessionHeader, w.SessionHeader)
				}
				if g.SessionHeader == "" {
					t.Errorf("%s: no X-Session-Id reached the wire, baseline sent %q", name, w.SessionHeader)
				}
			}
		}
	}

	// The one intentional session-value change: a subagent used to report no
	// session at all; it now reports its own. The parent half is asserted by
	// TestSubagent_CarriesOwnAndParent, because the baseline fixture cannot pass
	// a parent session (the field did not exist when it was recorded).
	if sub := got["subagent"]; !strings.HasPrefix(sub.SessionValue, "sub:") {
		t.Errorf("subagent session = %q, want a sub: value", sub.SessionValue)
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// wireCapture is what the endpoint saw for one request.
type wireCapture struct {
	headers []string
	ua      string
	session string
	parent  bool
	body    string
}

// newRecordingServer wraps handler so every request is captured.
func newRecordingServer(t *testing.T, capture *wireCapture, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		capture.body = string(raw)
		capture.headers = capture.headers[:0]
		for name := range r.Header {
			capture.headers = append(capture.headers, strings.ToLower(name))
		}
		sort.Strings(capture.headers)
		capture.ua = r.Header.Get("User-Agent")
		capture.session = r.Header.Get("X-Session-Id")
		_, capture.parent = r.Header["X-Parent-Session-Id"]
		handler(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// runHeaderFixtures executes every fixture once and returns what it observed.
func runHeaderFixtures(t *testing.T) map[string]baselineRecord {
	t.Helper()
	out := map[string]baselineRecord{}
	out["main_stream"] = wireStream(t, 2, true)
	out["stream_cut"] = wireReset(t)
	out["chat"] = wireChat(t, http.StatusOK, `{"choices":[{"message":{"role":"assistant","content":"hello"}}],"usage":{"total_tokens":7}}`)
	out["upstream_4xx"] = wireChat(t, http.StatusUnauthorized, `{"error":{"message":"bad key"}}`)
	out["upstream_5xx"] = wireChat(t, http.StatusBadGateway, `<html>bad gateway</html>`)
	out["timeout"] = wireTimeout(t)
	out["title"] = captureTitleFixture(t)
	out["summarize"] = captureSummarizeFixture(t)
	out["subagent"] = captureSubagentFixture(t)
	return out
}

func modelRequest() provider.ChatRequest {
	return provider.ChatRequest{
		Model:     "test-model",
		SessionID: "web:abc",
		Messages:  []provider.Message{{Role: "user", Content: "hi"}},
	}
}

func wireStream(t *testing.T, chunks int, done bool) baselineRecord {
	t.Helper()
	cap := &wireCapture{}
	srv := newRecordingServer(t, cap, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for i := 0; i < chunks; i++ {
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":\"c%d\"}}]}\n\n", i)
		}
		if done {
			fmt.Fprint(w, "data: [DONE]\n\n")
		}
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
	})

	p := provider.NewOpenAI("test-key", srv.URL, "test-model", 2*time.Second)
	var deltas []string
	resp, err := chatStreamCollectWith(context.Background(), p, modelRequest(), 2*time.Second, func(d string) {
		deltas = append(deltas, d)
	})
	rec := baselineRecord{OK: err == nil && resp != nil, Deltas: deltas}
	return finishRecord(rec, cap, err)
}

// wireReset streams one chunk and then resets the connection, so the client sees
// a transport failure instead of a clean end of stream. A clean EOF is not the
// "connection reset" case AC-40 and NFR-4 ask about: the client treats it as a
// finished answer.
func wireReset(t *testing.T) baselineRecord {
	t.Helper()
	cap := &wireCapture{}
	srv := newRecordingServer(t, cap, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"c0\"}}]}\n\n")
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		hijacker, ok := w.(http.Hijacker)
		if !ok {
			t.Errorf("the test server does not support hijacking")
			return
		}
		conn, _, err := hijacker.Hijack()
		if err != nil {
			return
		}
		if tcp, ok := conn.(*net.TCPConn); ok {
			// Drop the buffered tail and send RST rather than FIN.
			_ = tcp.SetLinger(0)
		}
		_ = conn.Close()
	})

	p := provider.NewOpenAI("test-key", srv.URL, "test-model", 2*time.Second)
	_, err := chatStreamCollectWith(context.Background(), p, modelRequest(), 2*time.Second, nil)
	rec := baselineRecord{OK: err == nil}
	return finishRecord(rec, cap, err)
}

func wireChat(t *testing.T, status int, body string) baselineRecord {
	t.Helper()
	cap := &wireCapture{}
	srv := newRecordingServer(t, cap, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	})
	p := provider.NewOpenAI("test-key", srv.URL, "test-model", 2*time.Second)
	_, err := p.Chat(context.Background(), modelRequest())
	return finishRecord(baselineRecord{OK: err == nil}, cap, err)
}

func wireTimeout(t *testing.T) baselineRecord {
	t.Helper()
	cap := &wireCapture{}
	srv := newRecordingServer(t, cap, func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(250 * time.Millisecond)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"choices":[{"message":{"content":"late"}}]}`)
	})
	p := provider.NewOpenAI("test-key", srv.URL, "test-model", 2*time.Second)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := p.Chat(ctx, modelRequest())
	return finishRecord(baselineRecord{OK: err == nil}, cap, err)
}

func finishRecord(rec baselineRecord, cap *wireCapture, err error) baselineRecord {
	if err != nil {
		category, _ := provider.ClassifyProviderError(err, "")
		rec.ErrorKind = category
		rec.ErrorText = err.Error()
	}
	rec.BodyKeys = topLevelKeys(cap.body)
	rec.Headers = cap.headers
	rec.UserAgent = cap.ua
	rec.SessionHeader = cap.session
	rec.ParentPresent = cap.parent
	return rec
}

func captureTitleFixture(t *testing.T) baselineRecord {
	t.Helper()
	a, mock, store := newTitleTestAgent(t, 2)
	sess := store.GetOrCreate("t:1")
	sess.AddMessage(provider.Message{Role: "user", Content: "hello world"})
	sess.AddMessage(provider.Message{Role: "assistant", Content: "hi"})
	a.maybeTitle(context.Background(), sess)
	rec := baselineRecord{OK: len(mock.Calls) == 1}
	if len(mock.Calls) == 1 {
		rec.SessionValue = mock.Calls[0].SessionID
	}
	return rec
}

func captureSummarizeFixture(t *testing.T) baselineRecord {
	t.Helper()
	mock := provider.NewMock()
	mock.Response = &provider.ChatResponse{Content: "summary"}
	s := newSummarizer(mock, "model", "")
	_, err := s.summarizeMessages(context.Background(), []provider.Message{
		{Role: "user", Content: "hello"},
		{Role: "assistant", Content: "hi"},
	}, "", "test:sess", nil)
	rec := baselineRecord{OK: err == nil}
	if err != nil {
		category, _ := provider.ClassifyProviderError(err, "")
		rec.ErrorKind = category
		rec.ErrorText = err.Error()
	}
	if len(mock.Calls) > 0 {
		rec.SessionValue = mock.Calls[0].SessionID
	}
	return rec
}

func captureSubagentFixture(t *testing.T) baselineRecord {
	t.Helper()
	mock := provider.NewMock()
	mock.Response = &provider.ChatResponse{Content: "done"}
	mgr := NewSubagentManager(
		SubagentConfig{MaxIterations: 2, Workspace: t.TempDir()},
		map[string]SubagentProfile{"test": {MaxIterations: 2}},
		nil,
		mock,
		&MockBusClient{},
		"test-user",
	)
	_, err := mgr.Run(context.Background(), tool.CallerPolicy{}, tool.TaskRequest{
		SubagentType: "test",
		Prompt:       "go",
	}, "web", "chat")
	rec := baselineRecord{OK: err == nil}
	if err != nil {
		category, _ := provider.ClassifyProviderError(err, "")
		rec.ErrorKind = category
		rec.ErrorText = err.Error()
	}
	if len(mock.Calls) > 0 {
		rec.SessionValue = mock.Calls[0].SessionID
	}
	return rec
}

// topLevelKeys returns the sorted top-level JSON keys of a request body.
func topLevelKeys(body string) []string {
	var payload map[string]json.RawMessage
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		return nil
	}
	keys := make([]string, 0, len(payload))
	for k := range payload {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
