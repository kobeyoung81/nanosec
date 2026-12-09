package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/kobeyoung81/nanosec/nanoworkspace/internal/auth"
	"github.com/kobeyoung81/nanosec/nanoworkspace/internal/goal"
	"github.com/kobeyoung81/nanosec/nanoworkspace/internal/store"
)

// threadRead runs the handler with the owner's identity and decodes the payload.
func threadRead(t *testing.T, srv *Server, topicID, query string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/workspace/conv/threads/"+topicID+query, nil)
	req.SetPathValue("id", topicID)
	req = req.WithContext(auth.WithIdentity(req.Context(), auth.Identity{UserID: "u1"}))
	rec := httptest.NewRecorder()
	srv.handleConvThreadGet(rec, req)
	out := map[string]any{}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

// The open read is one payload: the newest page, the channel and its roster. A
// poll (after_seq) carries messages only, and before_seq pages backwards.
func TestThreadReadCarriesRosterAndPages(t *testing.T) {
	srv := convTestServer(t, &recordedInbound{})
	ctx := context.Background()
	ch := &store.Channel{OwnerID: "u1", Kind: "group", Name: "team"}
	if err := srv.conv.CreateChannel(ctx, ch); err != nil {
		t.Fatalf("channel: %v", err)
	}
	for _, m := range []store.Member{
		{ChannelID: ch.ID, MemberKind: "human", MemberID: "u1", Role: "owner"},
		{ChannelID: ch.ID, MemberKind: "agent", MemberID: "agent-a"},
	} {
		if err := srv.conv.AddMember(ctx, m); err != nil {
			t.Fatalf("member: %v", err)
		}
	}
	topic := &store.Thread{ChannelID: ch.ID, Title: "t", State: "open"}
	if err := srv.conv.CreateThread(ctx, topic); err != nil {
		t.Fatalf("topic: %v", err)
	}
	for i := 1; i <= 60; i++ {
		if _, err := srv.conv.AppendMessage(ctx, store.Message{
			ThreadID: topic.ID, AuthorKind: "human", AuthorID: "u1", Content: "m",
		}); err != nil {
			t.Fatalf("append %d: %v", i, err)
		}
	}

	code, body := threadRead(t, srv, topic.ID, "")
	if code != http.StatusOK {
		t.Fatalf("open status = %d, body = %v", code, body)
	}
	if body["channel"] == nil || body["members"] == nil {
		t.Fatalf("open payload lacks the roster: %v", body)
	}
	members, _ := body["members"].([]any)
	if len(members) != 2 {
		t.Errorf("members = %d, want 2", len(members))
	}
	if got := int64(body["latest_seq"].(float64)); got != 60 {
		t.Errorf("latest_seq = %d, want 60", got)
	}
	messages, _ := body["messages"].([]any)
	if len(messages) != 50 {
		t.Fatalf("messages = %d, want the newest 50", len(messages))
	}
	first := messages[0].(map[string]any)
	last := messages[len(messages)-1].(map[string]any)
	if int64(first["seq"].(float64)) != 11 || int64(last["seq"].(float64)) != 60 {
		t.Errorf("page = %v..%v, want 11..60", first["seq"], last["seq"])
	}

	// A poll returns only what is new, and pays no roster cost.
	code, polled := threadRead(t, srv, topic.ID, "?after_seq=60")
	if code != http.StatusOK || polled["channel"] != nil {
		t.Fatalf("poll = %d, payload %v", code, polled)
	}
	if rows, _ := polled["messages"].([]any); len(rows) != 0 {
		t.Errorf("poll returned %d rows, want 0", len(rows))
	}

	// Scrolling up.
	code, older := threadRead(t, srv, topic.ID, "?before_seq=11&limit=10")
	if code != http.StatusOK {
		t.Fatalf("before status = %d", code)
	}
	rows, _ := older["messages"].([]any)
	if len(rows) != 10 {
		t.Fatalf("before rows = %d, want 10", len(rows))
	}
	if seq := int64(rows[0].(map[string]any)["seq"].(float64)); seq != 1 {
		t.Errorf("before starts at %d, want 1", seq)
	}
}

// The sidebar's expanded list answers members and the newest topic in one call.
func TestChannelListCanBeExpanded(t *testing.T) {
	srv := convTestServer(t, &recordedInbound{})
	ctx := context.Background()
	ch := &store.Channel{OwnerID: "u1", Kind: "group", Name: "team"}
	if err := srv.conv.CreateChannel(ctx, ch); err != nil {
		t.Fatalf("channel: %v", err)
	}
	if err := srv.conv.AddMember(ctx, store.Member{ChannelID: ch.ID, MemberKind: "human", MemberID: "u1", Role: "owner"}); err != nil {
		t.Fatalf("member: %v", err)
	}
	topic := &store.Thread{ChannelID: ch.ID, Title: "newest", State: "open"}
	if err := srv.conv.CreateThread(ctx, topic); err != nil {
		t.Fatalf("topic: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/workspace/conv/channels?expand=members,topic", nil)
	req = req.WithContext(auth.WithIdentity(req.Context(), auth.Identity{UserID: "u1"}))
	rec := httptest.NewRecorder()
	srv.handleConvChannelList(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Channels []struct {
			ID          string         `json:"id"`
			Members     []store.Member `json:"members"`
			LatestTopic *store.Thread  `json:"latest_topic"`
		} `json:"channels"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(body.Channels) != 1 {
		t.Fatalf("channels = %d, want 1", len(body.Channels))
	}
	if len(body.Channels[0].Members) != 1 {
		t.Errorf("members = %d, want 1", len(body.Channels[0].Members))
	}
	if body.Channels[0].LatestTopic == nil || body.Channels[0].LatestTopic.ID != topic.ID {
		t.Errorf("latest topic = %+v, want %q", body.Channels[0].LatestTopic, topic.ID)
	}
}

// The poll's pending map is authoritative: a silent completion appends no row,
// so without it the placeholder would never clear.
func TestThreadPollCarriesPendingAndSilentCompletionClearsIt(t *testing.T) {
	srv := convTestServer(t, &recordedInbound{})
	ctx := context.Background()
	ch := &store.Channel{OwnerID: "u1", Kind: "group", Name: "team"}
	if err := srv.conv.CreateChannel(ctx, ch); err != nil {
		t.Fatalf("channel: %v", err)
	}
	for _, m := range []store.Member{
		{ChannelID: ch.ID, MemberKind: "human", MemberID: "u1", Role: "owner"},
		{ChannelID: ch.ID, MemberKind: "agent", MemberID: "agent-a"},
		{ChannelID: ch.ID, MemberKind: "agent", MemberID: "agent-b"},
	} {
		if err := srv.conv.AddMember(ctx, m); err != nil {
			t.Fatalf("member: %v", err)
		}
	}
	topic := &store.Thread{ChannelID: ch.ID, Title: "t", State: "open"}
	if err := srv.conv.CreateThread(ctx, topic); err != nil {
		t.Fatalf("topic: %v", err)
	}
	anchor, err := srv.conv.AppendMessage(ctx, store.Message{ThreadID: topic.ID, AuthorKind: "human", AuthorID: "u1", Content: "hello"})
	if err != nil {
		t.Fatalf("anchor: %v", err)
	}
	if err := srv.conv.MarkDelivered(ctx, anchor.ID, []string{"agent-a", "agent-b"}); err != nil {
		t.Fatalf("deliver: %v", err)
	}

	poll := func(after int64) map[string]any {
		code, body := threadRead(t, srv, topic.ID, "?after_seq="+strconv.FormatInt(after, 10))
		if code != http.StatusOK {
			t.Fatalf("poll status = %d, body = %v", code, body)
		}
		return body
	}
	body := poll(0)
	pending, _ := body["pending"].(map[string]any)
	agents, _ := pending[anchor.ID].([]any)
	if len(agents) != 2 {
		t.Fatalf("pending = %v, want both agents", pending)
	}

	// agent-a chooses silence: no new row at all.
	session := "conv:" + topic.ID + ":agent-a:v1"
	if err := srv.conv.CompleteTurn(ctx, session, "agent-a", "", "A", true, "", ""); err != nil {
		t.Fatalf("silent complete: %v", err)
	}
	body = poll(anchor.Seq)
	if rows, _ := body["messages"].([]any); len(rows) != 0 {
		t.Fatalf("a silent turn appended %d rows", len(rows))
	}
	pending, _ = body["pending"].(map[string]any)
	agents, _ = pending[anchor.ID].([]any)
	if len(agents) != 1 || agents[0] != "agent-b" {
		t.Fatalf("pending after silence = %v, want only agent-b", pending)
	}

	// agent-b answers normally: a row and no pending left.
	session = "conv:" + topic.ID + ":agent-b:v1"
	if err := srv.conv.CompleteTurn(ctx, session, "agent-b", "hi", "B", false, "", ""); err != nil {
		t.Fatalf("complete: %v", err)
	}
	body = poll(anchor.Seq)
	if pending, _ := body["pending"].(map[string]any); len(pending) != 0 {
		t.Fatalf("pending after the answer = %v, want empty", pending)
	}
}

// close / read / archive are the three lifecycle writes the channel UI needs.
func TestTopicLifecycleEndpoints(t *testing.T) {
	srv := convTestServer(t, &recordedInbound{})
	ctx := context.Background()
	ch := &store.Channel{OwnerID: "u1", Kind: "group", Name: "team"}
	if err := srv.conv.CreateChannel(ctx, ch); err != nil {
		t.Fatalf("channel: %v", err)
	}
	if err := srv.conv.AddMember(ctx, store.Member{ChannelID: ch.ID, MemberKind: "human", MemberID: "u1", Role: "owner"}); err != nil {
		t.Fatalf("member: %v", err)
	}
	topic := &store.Thread{ChannelID: ch.ID, Title: "t", State: "open"}
	if err := srv.conv.CreateThread(ctx, topic); err != nil {
		t.Fatalf("topic: %v", err)
	}
	identity := auth.WithIdentity(context.Background(), auth.Identity{UserID: "u1"})

	call := func(method, path string, pathValue, body string) (int, map[string]any) {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req = req.WithContext(identity)
		for key, value := range map[string]string{"id": pathValue} {
			req.SetPathValue(key, value)
		}
		rec := httptest.NewRecorder()
		switch {
		case strings.HasSuffix(path, "/close"):
			srv.handleConvCloseTopic(rec, req)
		case strings.HasSuffix(path, "/read"):
			srv.handleConvMarkRead(rec, req)
		case strings.HasSuffix(path, "/archive"):
			srv.handleConvArchiveChannel(rec, req)
		default:
			t.Fatalf("unknown path %s", path)
		}
		out := map[string]any{}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}

	if code, _ := call(http.MethodPost, "/api/v1/workspace/conv/threads/"+topic.ID+"/read", topic.ID, `{"seq":1}`); code != http.StatusOK {
		t.Fatalf("read status = %d", code)
	}
	if code, _ := call(http.MethodPost, "/api/v1/workspace/conv/threads/"+topic.ID+"/close", topic.ID, `{}`); code != http.StatusOK {
		t.Fatalf("close status = %d", code)
	}
	closed, _ := srv.conv.GetThread(ctx, topic.ID)
	if closed.State != "closed" {
		t.Fatalf("state = %q, want closed", closed.State)
	}
	if code, _ := call(http.MethodPost, "/api/v1/workspace/conv/channels/"+ch.ID+"/archive", ch.ID, `{}`); code != http.StatusOK {
		t.Fatalf("archive status = %d", code)
	}
	list, err := srv.conv.ListChannels(ctx, "u1")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 0 {
		t.Fatalf("archived channel still listed: %+v", list)
	}
}

// A topic that claimed a goal sends the goal with the open read: the header chip
// used to be a second request.
func TestThreadReadCarriesTheTask(t *testing.T) {
	srv := convTestServer(t, &recordedInbound{})
	ctx := context.Background()
	ch := &store.Channel{OwnerID: "u1", Kind: "group", Name: "team"}
	if err := srv.conv.CreateChannel(ctx, ch); err != nil {
		t.Fatalf("channel: %v", err)
	}
	topic := &store.Thread{ChannelID: ch.ID, Title: "t", State: "open"}
	if err := srv.conv.CreateThread(ctx, topic); err != nil {
		t.Fatalf("topic: %v", err)
	}
	if set, err := srv.conv.SetTaskRef(ctx, topic.ID, "g_payload"); err != nil || !set {
		t.Fatalf("claim: %v %v", set, err)
	}
	goal := &store.Goal{ID: "g_payload", UserID: "u1", AgentID: "agent-a", SessionKey: "conv:" + topic.ID + ":agent-a", Channel: "conv", ChatID: topic.ID, Title: "发布", Condition: "x", Status: goal.Running}
	if err := srv.goals.Create(ctx, goal); err != nil {
		t.Fatalf("goal: %v", err)
	}
	code, body := threadRead(t, srv, topic.ID, "")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	task, _ := body["task"].(map[string]any)
	if task["id"] != "g_payload" {
		t.Fatalf("task = %v, want the goal document", body["task"])
	}
	// A poll does not carry it (the chip does not change with every row).
	code, polled := threadRead(t, srv, topic.ID, "?after_seq=0")
	if code != http.StatusOK || polled["task"] != nil {
		t.Fatalf("poll = %d, task = %v, want none", code, polled["task"])
	}
}
