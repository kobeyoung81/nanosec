package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/config"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/metrics"
)

func TestSSE_TicketIsSingleUseAndExpires(t *testing.T) {
	ts := newTicketStore(30 * time.Second)
	now := time.Unix(1_700_000_000, 0)
	ts.now = func() time.Time { return now }

	tok, err := ts.issue("u:1")
	if err != nil {
		t.Fatal(err)
	}
	user, ok := ts.redeem(tok)
	if !ok || user != "u:1" {
		t.Fatalf("first redeem = %q,%v", user, ok)
	}
	if _, ok := ts.redeem(tok); ok {
		t.Fatal("a ticket was redeemed twice")
	}
	// The identity rides in the ticket, so a second token is a different ticket
	// and cannot be spent by the first one.
	first, _ := ts.issue("u:1")
	if _, ok := ts.redeem(first); !ok {
		t.Fatal("a second ticket did not work")
	}
	old, _ := ts.issue("u:1")
	now = now.Add(31 * time.Second)
	if _, ok := ts.redeem(old); ok {
		t.Fatal("an expired ticket worked")
	}
}

func TestSSE_FrameCarriesTheDocumentID(t *testing.T) {
	got := Frame(SSEEvent{ID: "evt_42", Type: "task.ready", Payload: map[string]any{"task": "R1"}})
	for _, want := range []string{"id: evt_42\n", "event: task.ready\n", `data: {"task":"R1"}`} {
		if !strings.Contains(got, want) {
			t.Fatalf("frame %q lacks %q", got, want)
		}
	}
	if !strings.HasSuffix(got, "\n\n") {
		t.Fatalf("frame must end with a blank line: %q", got)
	}
}

func TestSSE_ResumeFromCursor(t *testing.T) {
	events := []SSEEvent{{ID: "a"}, {ID: "b"}, {ID: "c"}}

	got, reset := Resume(events, "")
	if reset || len(got) != 3 {
		t.Fatalf("fresh stream: %d events reset=%v", len(got), reset)
	}
	got, reset = Resume(events, "a")
	if reset || len(got) != 2 || got[0].ID != "b" {
		t.Fatalf("resume after a: %+v reset=%v", got, reset)
	}
	got, reset = Resume(events, "c")
	if reset || len(got) != 0 {
		t.Fatalf("resume at the head: %d reset=%v", len(got), reset)
	}
}

func TestSSE_UnknownCursorResets(t *testing.T) {
	events := []SSEEvent{{ID: "a"}, {ID: "b"}}
	if _, reset := Resume(events, "zzz"); !reset {
		t.Fatal("a cursor outside the log must reset")
	}
	if ResetFrame() != "event: reset\ndata: {}\n\n" {
		t.Fatalf("reset frame %q", ResetFrame())
	}
}

func TestSSE_HeartbeatIsAComment(t *testing.T) {
	if Heartbeat() != ": ping\n\n" {
		t.Fatalf("heartbeat %q", Heartbeat())
	}
}

func TestSSE_Handshake(t *testing.T) {
	cfg := config.Defaults()
	h := New(cfg, metrics.New())

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/bu/stream-ticket", nil)
	req.Header.Set("X-Nanowork-User-ID", "u:1")
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("ticket status %d", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"ticket"`) {
		t.Fatalf("ticket body %s", body)
	}

	// No ticket: 401, never a stream.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/bu/events/stream", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("no-ticket status %d", rec.Code)
	}
}
