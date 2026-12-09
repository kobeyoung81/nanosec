package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/kobeyoung81/nanosec/nanoworkspace/internal/auth"
)

// processRow posts one internal process row and returns the status.
func taskProcessRow(t *testing.T, srv *Server, body map[string]any) int {
	t.Helper()
	payload, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, "/internal/v1/conv/process", bytes.NewReader(payload))
	req = req.WithContext(auth.WithInternal(req.Context()))
	rec := httptest.NewRecorder()
	srv.handleConvProcess(rec, req)
	return rec.Code
}

// taskProcessRead runs the browser read with the owner's identity.
func taskProcessRead(t *testing.T, srv *Server, userID, sessionID string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/workspace/conv/task-process?session_id="+sessionID, nil)
	req = req.WithContext(auth.WithIdentity(req.Context(), auth.Identity{UserID: userID}))
	rec := httptest.NewRecorder()
	srv.handleConvTaskProcessGet(rec, req)
	out := map[string]any{}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

// A bu task's rows land on a task thread and are readable by its owner; another
// account sees an empty answer, not someone else's work.
func TestBuProcessRowsLandOnTheTaskThread(t *testing.T) {
	srv := convTestServer(t, &recordedInbound{})
	const session = "bu:wf_1:wf_1:R1"

	if code := taskProcessRow(t, srv, map[string]any{
		"session_id": session, "user_id": "u1", "agent_id": "architect-1",
		"kind": "thought", "content": "check the brief",
	}); code != http.StatusAccepted {
		t.Fatalf("process row = %d, want 202", code)
	}

	code, body := taskProcessRead(t, srv, "u1", session)
	if code != http.StatusOK {
		t.Fatalf("read = %d", code)
	}
	rows, _ := body["messages"].([]any)
	if len(rows) != 1 {
		t.Fatalf("messages = %d, want 1", len(rows))
	}

	code, body = taskProcessRead(t, srv, "u2", session)
	if code != http.StatusOK {
		t.Fatalf("other owner read = %d", code)
	}
	if body["thread"] != nil {
		t.Fatalf("another owner saw the thread: %v", body["thread"])
	}
}

// A bu session without an owner is a wiring error: the row cannot be attributed.
func TestBuProcessWithoutUserIDIsRejected(t *testing.T) {
	srv := convTestServer(t, &recordedInbound{})
	if code := taskProcessRow(t, srv, map[string]any{
		"session_id": "bu:wf_1:wf_1:R1", "agent_id": "architect-1",
		"kind": "thought", "content": "x",
	}); code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", code)
	}
}

// The read refuses anything that is not a bu session, so a browser cannot use
// it to look inside a topic.
func TestTaskProcessReadRejectsNonBuSession(t *testing.T) {
	srv := convTestServer(t, &recordedInbound{})
	if code, _ := taskProcessRead(t, srv, "u1", "conv:topic:agent:v1"); code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", code)
	}
}
