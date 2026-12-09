package api

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

// SSEEvent is one item on the event stream. ID is the durable event id (a
// content hash), not a process counter: the platform already learned that a
// per-process counter resets on restart and silently drops everything newer
// than the old cursor.
type SSEEvent struct {
	ID      string
	Type    string
	Payload map[string]any
	At      time.Time
}

// Frame renders one event in the text/event-stream syntax.
func Frame(ev SSEEvent) string {
	data, _ := json.Marshal(ev.Payload)
	return fmt.Sprintf("id: %s\nevent: %s\ndata: %s\n\n", ev.ID, ev.Type, data)
}

// Heartbeat is the comment line that keeps proxies from closing an idle stream.
func Heartbeat() string { return ": ping\n\n" }

// ResetFrame tells the client its cursor is not in the log any more: reload
// instead of guessing what was missed.
func ResetFrame() string { return "event: reset\ndata: {}\n\n" }

// Resume returns the events after cursor. An empty cursor is a fresh stream and
// yields everything. A cursor that is not in the log resets: the read window is
// the ledger itself, so "before the oldest row" means the client missed rows.
func Resume(events []SSEEvent, cursor string) (out []SSEEvent, reset bool) {
	if cursor == "" {
		return events, false
	}
	for i, ev := range events {
		if ev.ID == cursor {
			return events[i+1:], false
		}
	}
	return nil, true
}

// payloadOf is the JSON body of one ledger row, without the Mongo bookkeeping.
func payloadOf(ev store.Event) map[string]any {
	return map[string]any{
		"id":          ev.ID,
		"type":        ev.Type,
		"workflow_id": ev.WorkflowID,
		"node":        ev.Node,
		"outcome":     ev.Outcome,
		"actor":       ev.Actor,
		"at":          ev.At,
	}
}

// ticketStore issues single-use, short-lived tokens for EventSource. Browsers
// cannot set an Authorization header on EventSource, so the ticket rides the
// query string and is spent on the first connect.
type ticketStore struct {
	mu  sync.Mutex
	m   map[string]ticket
	ttl time.Duration
	now func() time.Time
}

type ticket struct {
	userID  string
	expires time.Time
}

func newTicketStore(ttl time.Duration) *ticketStore {
	return &ticketStore{m: map[string]ticket{}, ttl: ttl, now: time.Now}
}

func (t *ticketStore) issue(userID string) (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	tok := hex.EncodeToString(buf)
	t.mu.Lock()
	defer t.mu.Unlock()
	t.m[tok] = ticket{userID: userID, expires: t.now().Add(t.ttl)}
	return tok, nil
}

// redeem spends the ticket and returns who it was issued to. A second call with
// the same token fails, which is what stops a leaked URL from being replayed.
func (t *ticketStore) redeem(tok string) (string, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	got, ok := t.m[tok]
	if !ok {
		return "", false
	}
	delete(t.m, tok)
	if t.now().After(got.expires) {
		return "", false
	}
	return got.userID, true
}

func (s *server) issueTicket(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.Enabled {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"code": "business_disabled"})
		return
	}
	// The ticket is minted over the normal authenticated path (JWT), because the
	// browser cannot put a header on EventSource but can on fetch. The internal
	// header stays as the service-to-service shortcut.
	user := r.Header.Get("X-Nanowork-User-ID")
	if user == "" {
		u, err := s.identity(r)
		if err != nil {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"code": "unauthenticated"})
			return
		}
		user = u
	}
	tok, err := s.tickets.issue(user)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"code": "ticket_failed"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ticket": tok, "ttl_seconds": int(s.cfg.StreamTicketTTL.Seconds())})
}

// streamEvents opens the stream and keeps it open: a one-second poll over the
// ledger, a heartbeat on its own clock, and a cursor the client can resume from.
// waitEvents is the long-poll endpoint the panel actually uses: same semantics
// as the stream, but every answer is a complete response, which no proxy buffers.
func (s *server) waitEvents(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	scope := r.URL.Query().Get("scope")
	after := r.URL.Query().Get("after")
	timeout := 10 * time.Second
	if v := r.URL.Query().Get("timeout"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			timeout = time.Duration(n) * time.Second
		}
	}
	if timeout < time.Second {
		timeout = time.Second
	}
	if timeout > 25*time.Second {
		timeout = 25 * time.Second
	}
	deadline := time.Now().Add(timeout)
	for {
		evs, cursor, err := s.svc.EventsWait(r.Context(), org, scope, after, 50)
		if err != nil {
			writeServiceError(w, err)
			return
		}
		if len(evs) > 0 || time.Now().After(deadline) {
			writeJSON(w, http.StatusOK, map[string]any{"events": evs, "cursor": cursor})
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func (s *server) streamEvents(w http.ResponseWriter, r *http.Request) {
	user, ok := s.tickets.redeem(r.URL.Query().Get("ticket"))
	if !ok || user == "" {
		slog.Warn("sse ticket rejected")
		writeJSON(w, http.StatusUnauthorized, map[string]any{"code": "invalid_ticket"})
		return
	}
	if !s.cfg.Enabled || s.svc == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"code": "business_disabled"})
		return
	}
	scope := r.URL.Query().Get("scope")
	slog.Info("sse open", "user", user, "scope", scope)

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	// nginx buffers proxied responses unless the upstream says otherwise; the
	// location block sets proxy_buffering off, but this header is the per-response
	// guarantee and survives a proxy config that drifts.
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flush := func() {
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
	}

	// A fresh stream starts at "now": the panels load their first page over the
	// normal routes, and the stream is only the delta from here on.
	cursor := time.Now().UTC()
	if last := r.Header.Get("Last-Event-ID"); last != "" {
		at, found := s.svc.EventCursor(r.Context(), user, last)
		if !found {
			_, _ = w.Write([]byte(ResetFrame()))
			flush()
			return
		}
		cursor = at
	}
	_, _ = w.Write([]byte(Heartbeat()))
	flush()

	poll := time.NewTicker(time.Second)
	defer poll.Stop()
	keep := time.NewTicker(s.cfg.SSEKeepalive)
	defer keep.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-keep.C:
			_, _ = w.Write([]byte(Heartbeat()))
			flush()
		case <-poll.C:
			events, err := s.svc.EventsSince(r.Context(), user, scope, cursor, 100)
			if err != nil || len(events) == 0 {
				continue
			}
			for _, ev := range events {
				_, _ = w.Write([]byte(Frame(SSEEvent{ID: ev.ID, Type: ev.Type, Payload: payloadOf(ev), At: ev.At})))
				cursor = ev.At
			}
			flush()
		}
	}
}
