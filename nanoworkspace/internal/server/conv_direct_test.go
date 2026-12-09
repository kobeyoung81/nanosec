package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"

	"github.com/kobeyoung81/nanosec/nanoprotocol"
	"github.com/kobeyoung81/nanosec/nanoworkspace/internal/auth"
	"github.com/kobeyoung81/nanosec/nanoworkspace/internal/store"
	"github.com/kobeyoung81/nanosec/nanoworkspace/migrations"
)

// convTestServer wires the conversation domain on a throwaway database. The
// server tests otherwise never touch Mongo; this one covers the internal direct-
// message path, which is the one write an agent makes on another's behalf.
func convTestServer(t *testing.T, pub ConvPublisher) *Server {
	t.Helper()
	uri := os.Getenv("NANOSEC_WORKSPACE_MONGO_URI")
	if uri == "" {
		t.Skip("NANOSEC_WORKSPACE_MONGO_URI not set")
	}
	u, err := url.Parse(uri)
	if err != nil {
		t.Fatalf("parse uri: %v", err)
	}
	var b [6]byte
	_, _ = rand.Read(b[:])
	u.Path = "/workspace_server_test_" + hex.EncodeToString(b[:])
	st, err := store.Open(context.Background(), u.String())
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() {
		_ = st.DB().Drop(context.Background())
		_ = st.Close(context.Background())
	})
	manifests, err := migrations.Manifests()
	if err != nil {
		t.Fatalf("manifests: %v", err)
	}
	if _, err := st.Migrate(manifests); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	srv := New("", nil, nil, nil, "")
	srv.SetConv(st, pub, "shared-token")
	srv.SetGoals(st, "shared-token", false)
	return srv
}

type recordedInbound struct {
	msgs []nanoprotocol.InboundMessage
}

func (r *recordedInbound) PostInbound(_ context.Context, msg nanoprotocol.InboundMessage) error {
	r.msgs = append(r.msgs, msg)
	return nil
}

func directMessage(t *testing.T, srv *Server, internal bool, body map[string]string) (int, map[string]any) {
	t.Helper()
	payload, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, "/internal/v1/conv/direct-messages", bytes.NewReader(payload))
	ctx := auth.WithInternal(req.Context())
	if !internal {
		ctx = req.Context()
	}
	rec := httptest.NewRecorder()
	srv.handleConvDirectMessage(rec, req.WithContext(ctx))
	out := map[string]any{}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

// An agent_message arrives as a private channel with one topic, the message
// lands in it, and the target is queued on the row and on the bus.
func TestConvDirectMessageCreatesAChannelAndDelivers(t *testing.T) {
	pub := &recordedInbound{}
	srv := convTestServer(t, pub)

	code, out := directMessage(t, srv, true, map[string]string{
		"owner_id": "u1", "from_agent_id": "agent-a", "to_agent_id": "agent-b", "content": "ping",
	})
	if code != http.StatusCreated {
		t.Fatalf("status = %d, body = %v", code, out)
	}
	channelID, _ := out["channel_id"].(string)
	topicID, _ := out["topic_id"].(string)
	if channelID == "" || topicID == "" {
		t.Fatalf("missing ids: %v", out)
	}
	if channelID != store.DirectChannelID("u1", "agent-a", "agent-b") {
		t.Errorf("channel id = %q, want the deterministic one", channelID)
	}

	ch, err := srv.conv.GetChannel(context.Background(), "u1", channelID)
	if err != nil {
		t.Fatalf("get channel: %v", err)
	}
	if ch.Kind != "private" {
		t.Errorf("kind = %q, want private", ch.Kind)
	}
	members, _ := srv.conv.ListMembers(context.Background(), channelID)
	if len(members) != 2 {
		t.Fatalf("members = %d, want 2", len(members))
	}

	rows, _ := srv.conv.ListMessages(context.Background(), topicID, 50)
	if len(rows) != 1 {
		t.Fatalf("messages = %d, want 1: %+v", len(rows), rows)
	}
	if rows[0].AuthorKind != "agent" || rows[0].AuthorID != "agent-a" || rows[0].Content != "ping" {
		t.Errorf("message = %+v, want agent-a's ping", rows[0])
	}
	if len(rows[0].PendingAgents) != 1 || rows[0].PendingAgents[0] != "agent-b" {
		t.Errorf("pending = %v, want [agent-b]", rows[0].PendingAgents)
	}

	if len(pub.msgs) != 1 {
		t.Fatalf("bus messages = %d, want 1", len(pub.msgs))
	}
	in := pub.msgs[0]
	if in.Channel != "conv" || in.AgentID != "agent-b" || in.UserID != "u1" {
		t.Errorf("inbound = %+v", in)
	}
	if want := "conv:" + topicID + ":agent-b:v1"; in.SessionID != want {
		t.Errorf("session = %q, want %q", in.SessionID, want)
	}

	// A second message reuses channel and topic instead of opening another pair.
	code, out2 := directMessage(t, srv, true, map[string]string{
		"owner_id": "u1", "from_agent_id": "agent-b", "to_agent_id": "agent-a", "content": "pong",
	})
	if code != http.StatusCreated {
		t.Fatalf("second status = %d, body = %v", code, out2)
	}
	if out2["channel_id"] != channelID || out2["topic_id"] != topicID {
		t.Errorf("second call made a new pair: %v vs %v/%v", out2, channelID, topicID)
	}
	if len(pub.msgs) != 2 {
		t.Errorf("bus messages after the second call = %d, want 2", len(pub.msgs))
	}
}

func TestConvDirectMessageGuards(t *testing.T) {
	srv := convTestServer(t, &recordedInbound{})

	if code, _ := directMessage(t, srv, false, map[string]string{
		"owner_id": "u1", "from_agent_id": "agent-a", "to_agent_id": "agent-b", "content": "ping",
	}); code != http.StatusUnauthorized {
		t.Errorf("without the internal identity: status = %d, want 401", code)
	}
	if code, _ := directMessage(t, srv, true, map[string]string{
		"owner_id": "u1", "from_agent_id": "agent-a", "to_agent_id": "agent-a", "content": "ping",
	}); code != http.StatusBadRequest {
		t.Errorf("self message: status = %d, want 400", code)
	}
	if code, _ := directMessage(t, srv, true, map[string]string{
		"owner_id": "u1", "from_agent_id": "agent-a", "to_agent_id": "agent-b", "content": "  ",
	}); code != http.StatusBadRequest {
		t.Errorf("empty content: status = %d, want 400", code)
	}
}

// The owner may read an agent-to-agent DM but not post into it: the message
// would be delivered to both agents. A group channel still accepts posts, so the
// guard is narrow.
func TestConvDirectMessageIsReadOnlyForTheOwner(t *testing.T) {
	srv := convTestServer(t, &recordedInbound{})
	code, out := directMessage(t, srv, true, map[string]string{
		"owner_id": "u1", "from_agent_id": "agent-a", "to_agent_id": "agent-b", "content": "ping",
	})
	if code != http.StatusCreated {
		t.Fatalf("setup: status = %d, body = %v", code, out)
	}
	dmTopic, _ := out["topic_id"].(string)

	post := func(topicID string) int {
		body, _ := json.Marshal(map[string]string{"content": "hello"})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/workspace/conv/threads/"+topicID+"/messages", bytes.NewReader(body))
		req.SetPathValue("id", topicID)
		req = req.WithContext(auth.WithIdentity(req.Context(), auth.Identity{UserID: "u1"}))
		rec := httptest.NewRecorder()
		srv.handleConvPostMessage(rec, req)
		return rec.Code
	}
	if code := post(dmTopic); code != http.StatusConflict {
		t.Fatalf("post into a DM: status = %d, want 409", code)
	}

	// A group channel the owner is in still accepts a post.
	ch := &store.Channel{OwnerID: "u1", Kind: "group", Name: "team"}
	if err := srv.conv.CreateChannel(context.Background(), ch); err != nil {
		t.Fatalf("create group: %v", err)
	}
	if err := srv.conv.AddMember(context.Background(), store.Member{ChannelID: ch.ID, MemberKind: "human", MemberID: "u1", Role: "owner"}); err != nil {
		t.Fatalf("add owner: %v", err)
	}
	topic := &store.Thread{ChannelID: ch.ID, Title: "topic", State: "open"}
	if err := srv.conv.CreateThread(context.Background(), topic); err != nil {
		t.Fatalf("create topic: %v", err)
	}
	if code := post(topic.ID); code != http.StatusCreated {
		t.Fatalf("post into a group: status = %d, want 201", code)
	}
}
