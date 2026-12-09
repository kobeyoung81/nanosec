package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/kobeyoung81/nanosec/nanoprotocol"
	"github.com/kobeyoung81/nanosec/nanoworkspace/internal/admincfg"
	"github.com/kobeyoung81/nanosec/nanoworkspace/internal/auth"
	"github.com/kobeyoung81/nanosec/nanoworkspace/internal/store"
)

// ConvPublisher is the bus client the delivery path needs: one inbound message
// per agent member. The bus is the pipe; this module owns the ledger.
type ConvPublisher interface {
	PostInbound(ctx context.Context, msg nanoprotocol.InboundMessage) error
}

// SetConv attaches the conversation store, the bus client and the internal token
// the agent containers present when they write their turn back.
func (s *Server) SetConv(st *store.Store, pub ConvPublisher, internalToken string) {
	s.conv = st
	s.convBus = pub
	if internalToken != "" {
		s.internalToken = internalToken
	}
}

// SetConvSweep attaches the configuration source the process-row cap reads.
func (s *Server) SetConvSweep(src admincfg.Source) { s.sweepSource = src }

// registerConvRoutes mounts the browser surface under one prefix.
func (s *Server) registerConvRoutes(mux *http.ServeMux, prefix string) {
	mux.HandleFunc("GET "+prefix+"/conv/channels", s.handleConvChannelList)
	mux.HandleFunc("POST "+prefix+"/conv/channels", s.handleConvChannelCreate)
	mux.HandleFunc("GET "+prefix+"/conv/channels/{id}", s.handleConvChannelGet)
	mux.HandleFunc("POST "+prefix+"/conv/channels/{id}/threads", s.handleConvThreadCreate)
	mux.HandleFunc("GET "+prefix+"/conv/threads/{id}", s.handleConvThreadGet)
	mux.HandleFunc("POST "+prefix+"/conv/threads/{id}/messages", s.handleConvPostMessage)
	mux.HandleFunc("PUT "+prefix+"/conv/threads/{id}/members/{agentID}/pause", s.handleConvPause)
	mux.HandleFunc("DELETE "+prefix+"/conv/threads/{id}/members/{agentID}/pause", s.handleConvResume)
	mux.HandleFunc("POST "+prefix+"/conv/threads/{id}/close", s.handleConvCloseTopic)
	mux.HandleFunc("POST "+prefix+"/conv/threads/{id}/read", s.handleConvMarkRead)
	mux.HandleFunc("POST "+prefix+"/conv/channels/{id}/archive", s.handleConvArchiveChannel)
	// A business-unit task's process thread has no channel; its page reads it
	// by the session id it was dispatched with.
	mux.HandleFunc("GET "+prefix+"/conv/task-process", s.handleConvTaskProcessGet)
}

// registerConvInternalRoutes mounts the two writes an agent container makes: its
// process rows and its turn's completion. Internal token only.
func (s *Server) registerConvInternalRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /internal/v1/conv/process", s.handleConvProcess)
	mux.HandleFunc("POST /internal/v1/conv/complete", s.handleConvComplete)
	mux.HandleFunc("POST /internal/v1/conv/direct-messages", s.handleConvDirectMessage)
	mux.HandleFunc("POST /internal/v1/conv/task-complete", s.handleConvTaskComplete)
}

func (s *Server) convReady(w http.ResponseWriter) bool {
	if s.conv == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "the conversation store is not configured"})
		return false
	}
	return true
}

func (s *Server) convIdentity(w http.ResponseWriter, r *http.Request) (string, bool) {
	identity, ok := auth.FromContext(r.Context())
	if !ok || identity.UserID == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return "", false
	}
	return identity.UserID, true
}

// convThreadOwned resolves a thread and its channel under the ownership rule.
// A private thread is reachable only through its topic's channel.
func (s *Server) convThreadOwned(ctx context.Context, userID, threadID string) (*store.Thread, *store.Channel, bool) {
	th, err := s.conv.GetThread(ctx, threadID)
	if err != nil {
		return nil, nil, false
	}
	channelID := th.ChannelID
	if channelID == "" {
		channelID = th.ParentThreadID
		if parent, err := s.conv.GetThread(ctx, channelID); err == nil {
			channelID = parent.ChannelID
		}
	}
	ch, err := s.conv.GetChannel(ctx, userID, channelID)
	if err != nil {
		return nil, nil, false
	}
	return th, ch, true
}

func (s *Server) handleConvChannelList(w http.ResponseWriter, r *http.Request) {
	if !s.convReady(w) {
		return
	}
	userID, ok := s.convIdentity(w, r)
	if !ok {
		return
	}
	list, err := s.conv.ListChannels(r.Context(), userID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}
	if strings.Contains(r.URL.Query().Get("expand"), "members") || strings.Contains(r.URL.Query().Get("expand"), "topic") {
		ids := make([]string, 0, len(list))
		for _, ch := range list {
			ids = append(ids, ch.ID)
		}
		members, mErr := s.conv.ListMembersFor(r.Context(), ids)
		topics, tErr := s.conv.LatestTopics(r.Context(), ids)
		reads, rErr := s.conv.ReadPositions(r.Context(), userID, ids)
		unread, uErr := s.conv.UnreadChannels(r.Context(), userID, ids)
		if mErr != nil || tErr != nil || rErr != nil || uErr != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
			return
		}
		rows := make([]convChannelRow, 0, len(list))
		for i := range list {
			last := reads[list[i].ID]
			topic := topics[list[i].ID]
			rows = append(rows, convChannelRow{
				Channel:     &list[i],
				Members:     members[list[i].ID],
				LatestTopic: topic,
				LastReadSeq: last,
				Unread:      unread[list[i].ID],
			})
		}
		writeJSON(w, http.StatusOK, map[string]any{"channels": rows})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"channels": list})
}

// convChannelRow is one sidebar row: the channel, plus what the list needs to
// paint without a request per channel.
type convChannelRow struct {
	*store.Channel
	Members     []store.Member `json:"members,omitempty"`
	LatestTopic *store.Thread  `json:"latest_topic,omitempty"`
	LastReadSeq int64          `json:"last_read_seq,omitempty"`
	// Unread reports "anything newer than the reader's last mark", not a count:
	// a count would be one aggregation per channel on every list read.
	Unread bool `json:"unread"`
}

func (s *Server) handleConvChannelCreate(w http.ResponseWriter, r *http.Request) {
	if !s.convReady(w) {
		return
	}
	userID, ok := s.convIdentity(w, r)
	if !ok {
		return
	}
	var body struct {
		Kind      string   `json:"kind"`
		Name      string   `json:"name"`
		Purpose   string   `json:"purpose"`
		MemberIDs []string `json:"member_ids"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}
	kind := "group"
	if body.Kind == "private" {
		kind = "private"
	}
	ch := &store.Channel{OwnerID: userID, Kind: kind, Name: body.Name, Purpose: body.Purpose}
	if err := s.conv.CreateChannel(r.Context(), ch); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}
	if err := s.conv.AddMember(r.Context(), store.Member{
		ChannelID: ch.ID, MemberKind: "human", MemberID: userID, Role: "owner",
	}); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}
	names := map[string]string{}
	if len(body.MemberIDs) > 0 && s.agents != nil {
		if resolved, err := s.agents.Names(r.Context(), body.MemberIDs); err == nil {
			names = resolved
		}
	}
	for _, id := range body.MemberIDs {
		if err := s.conv.AddMember(r.Context(), store.Member{
			ChannelID: ch.ID, MemberKind: "agent", MemberID: id, DisplayName: names[id],
		}); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
			return
		}
	}
	writeJSON(w, http.StatusCreated, map[string]any{"channel": ch})
}

func (s *Server) handleConvChannelGet(w http.ResponseWriter, r *http.Request) {
	if !s.convReady(w) {
		return
	}
	userID, ok := s.convIdentity(w, r)
	if !ok {
		return
	}
	ch, err := s.conv.GetChannel(r.Context(), userID, r.PathValue("id"))
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "channel not found"})
		return
	}
	members, _ := s.conv.ListMembers(r.Context(), ch.ID)
	threads, _ := s.conv.ListThreads(r.Context(), ch.ID)
	writeJSON(w, http.StatusOK, map[string]any{"channel": ch, "members": members, "threads": threads})
}

func (s *Server) handleConvThreadCreate(w http.ResponseWriter, r *http.Request) {
	if !s.convReady(w) {
		return
	}
	userID, ok := s.convIdentity(w, r)
	if !ok {
		return
	}
	ch, err := s.conv.GetChannel(r.Context(), userID, r.PathValue("id"))
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "channel not found"})
		return
	}
	var body struct {
		Title string `json:"title"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body)
	th := &store.Thread{ChannelID: ch.ID, Title: body.Title, State: "open"}
	if err := s.conv.CreateThread(r.Context(), th); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"thread": th})
}

func (s *Server) handleConvThreadGet(w http.ResponseWriter, r *http.Request) {
	if !s.convReady(w) {
		return
	}
	userID, ok := s.convIdentity(w, r)
	if !ok {
		return
	}
	th, ch, ok := s.convThreadOwned(r.Context(), userID, r.PathValue("id"))
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "thread not found"})
		return
	}
	limit := 50
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if n, convErr := strconv.Atoi(raw); convErr == nil && n > 0 && n <= 100 {
			limit = n
		}
	}
	afterSeq := int64(-1)
	if raw := strings.TrimSpace(r.URL.Query().Get("after_seq")); raw != "" {
		if n, convErr := strconv.ParseInt(raw, 10, 64); convErr == nil && n >= 0 {
			afterSeq = n
		}
	}
	beforeSeq := int64(-1)
	if raw := strings.TrimSpace(r.URL.Query().Get("before_seq")); raw != "" {
		if n, convErr := strconv.ParseInt(raw, 10, 64); convErr == nil && n > 0 {
			beforeSeq = n
		}
	}
	var rows []store.Message
	var err error
	switch {
	case afterSeq >= 0:
		rows, err = s.conv.ListMessagesAfter(r.Context(), th.ID, afterSeq, limit)
	case beforeSeq > 0:
		rows, err = s.conv.ListMessagesBefore(r.Context(), th.ID, beforeSeq, limit)
	default:
		rows, err = s.conv.ListRecentMessages(r.Context(), th.ID, limit)
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}
	pending, pErr := s.conv.PendingAgents(r.Context(), th.ID)
	if pErr != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}
	payload := map[string]any{"thread": th, "messages": rows, "latest_seq": th.NextSeq, "pending": pending}
	// The topic's goal travels with the open read: the header chip used to be a
	// second request. A poll does not need it (the chip does not change per row).
	if afterSeq < 0 && th.TaskRef != "" && s.goals != nil {
		if task, gErr := s.goals.Get(r.Context(), userID, th.TaskRef); gErr == nil {
			payload["task"] = task
		}
	}
	// A poll (after_seq) asks for what is new; only an open pays for the roster.
	if afterSeq < 0 && ch != nil {
		members, mErr := s.conv.ListMembers(r.Context(), ch.ID)
		if mErr != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
			return
		}
		payload["channel"] = ch
		payload["members"] = members
	}
	writeJSON(w, http.StatusOK, payload)
}

func (s *Server) handleConvPostMessage(w http.ResponseWriter, r *http.Request) {
	if !s.convReady(w) {
		return
	}
	userID, ok := s.convIdentity(w, r)
	if !ok {
		return
	}
	th, ch, ok := s.convThreadOwned(r.Context(), userID, r.PathValue("id"))
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "thread not found"})
		return
	}
	// A direct message between two agents is the agents' own conversation: the
	// owner reads it, but a post here would be delivered to both of them as if
	// the owner had walked in. The UI hides the composer; this is the guard
	// behind it.
	if th.State != "" && th.State != "open" {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "this topic is closed"})
		return
	}
	members, _ := s.conv.ListMembers(r.Context(), ch.ID)
	if store.IsAgentDirectChannel(ch.Kind, members) {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "this is a direct message between agents; it is read-only"})
		return
	}
	var body struct {
		Content  string   `json:"content"`
		Mentions []string `json:"mentions"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil || strings.TrimSpace(body.Content) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "content is required"})
		return
	}
	msg, err := s.conv.AppendMessage(r.Context(), store.Message{
		ThreadID: th.ID, AuthorKind: "human", AuthorID: userID,
		Kind: "post", Content: body.Content, Mentions: body.Mentions,
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}

	agents := make([]string, 0, len(members))
	for _, m := range members {
		if m.MemberKind == "agent" && m.MutedAt == nil && m.LeftAt == nil {
			agents = append(agents, m.MemberID)
		}
	}
	delivered := s.convDeliver(r.Context(), userID, userID, th.ID, members, msg, body.Mentions, agents)
	if err := s.conv.MarkDelivered(r.Context(), msg.ID, delivered); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}
	msg.PendingAgents = delivered
	// The poster has read their own message: keep the unread dot off.
	_ = s.conv.MarkRead(r.Context(), userID, th.ID, msg.Seq, time.Now().UTC())
	writeJSON(w, http.StatusCreated, map[string]any{"message": msg, "delivered": len(delivered)})
}

// convDeliver opens one private thread per target for this message and posts
// one inbound message each. It returns the agents actually delivered to: a
// target whose thread cannot be opened, or whose inbound the bus refuses, is
// left out so the row does not claim a turn nobody will run.
func (s *Server) convDeliver(ctx context.Context, ownerID, senderID, topicID string, members []store.Member, msg *store.Message, mentions, targets []string) []string {
	names := map[string]string{}
	cards := make([]map[string]string, 0, len(members))
	for _, m := range members {
		cards = append(cards, map[string]string{"kind": m.MemberKind, "id": m.MemberID, "name": m.DisplayName})
		if m.MemberKind == "agent" {
			names[m.MemberID] = m.DisplayName
		}
	}
	delivered := []string{}
	for _, agentID := range targets {
		// The previous workspace for this agent is closed first: a crashed turn
		// must not leave two open private threads behind.
		_, _ = s.conv.CloseOpenPrivateThreads(ctx, topicID, agentID)
		if _, err := s.conv.OpenPrivateThread(ctx, topicID, agentID, msg.ID, names[agentID]); err != nil {
			continue
		}
		if s.convBus != nil {
			if err := s.convBus.PostInbound(ctx, nanoprotocol.InboundMessage{
				UserID: ownerID, AgentID: agentID,
				SessionID: "conv:" + topicID + ":" + agentID + ":v1",
				Channel:   "conv", ChatID: topicID + ":" + agentID,
				SenderID: senderID, MessageID: msg.ID, Content: msg.Content,
				Metadata: map[string]any{
					"thread_id":      topicID,
					"message_seq":    msg.Seq,
					"mentions":       mentions,
					"thread_members": cards,
				},
				Timestamp: time.Now().UTC(),
			}); err != nil {
				continue
			}
		}
		delivered = append(delivered, agentID)
	}
	return delivered
}

// handleConvCloseTopic closes one ordinary topic. Closing is the domain's whole
// lifecycle: a closed topic takes no new messages, and a new topic is how work
// continues.
func (s *Server) handleConvCloseTopic(w http.ResponseWriter, r *http.Request) {
	if !s.convReady(w) {
		return
	}
	userID, ok := s.convIdentity(w, r)
	if !ok {
		return
	}
	th, _, ok := s.convThreadOwned(r.Context(), userID, r.PathValue("id"))
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "thread not found"})
		return
	}
	if th.ChannelID == "" {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "a private thread closes with its turn"})
		return
	}
	if err := s.conv.CloseTopic(r.Context(), th.ID, time.Now().UTC()); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"state": "closed"})
}

// handleConvArchiveChannel hides a channel from its owner's list.
func (s *Server) handleConvArchiveChannel(w http.ResponseWriter, r *http.Request) {
	if !s.convReady(w) {
		return
	}
	userID, ok := s.convIdentity(w, r)
	if !ok {
		return
	}
	ch, err := s.conv.GetChannel(r.Context(), userID, r.PathValue("id"))
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "channel not found"})
		return
	}
	if err := s.conv.ArchiveChannel(r.Context(), userID, ch.ID, time.Now().UTC()); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"state": "archived"})
}

// handleConvMarkRead records the reader's position. It is monotonic: an older
// tab reporting late cannot un-read the topic.
func (s *Server) handleConvMarkRead(w http.ResponseWriter, r *http.Request) {
	if !s.convReady(w) {
		return
	}
	userID, ok := s.convIdentity(w, r)
	if !ok {
		return
	}
	th, _, ok := s.convThreadOwned(r.Context(), userID, r.PathValue("id"))
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "thread not found"})
		return
	}
	var body struct {
		Seq int64 `json:"seq"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&body); err != nil || body.Seq <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "seq is required"})
		return
	}
	if body.Seq > th.NextSeq {
		body.Seq = th.NextSeq
	}
	if err := s.conv.MarkRead(r.Context(), userID, th.ID, body.Seq, time.Now().UTC()); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"last_read_seq": body.Seq})
}

func (s *Server) convSetPaused(w http.ResponseWriter, r *http.Request, paused bool) {
	if !s.convReady(w) {
		return
	}
	userID, ok := s.convIdentity(w, r)
	if !ok {
		return
	}
	_, ch, ok := s.convThreadOwned(r.Context(), userID, r.PathValue("id"))
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "thread not found"})
		return
	}
	if err := s.conv.SetMemberPaused(r.Context(), ch.ID, r.PathValue("agentID"), paused); err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "member not found"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"agent_id": r.PathValue("agentID"), "paused": paused})
}

func (s *Server) handleConvPause(w http.ResponseWriter, r *http.Request) { s.convSetPaused(w, r, true) }
func (s *Server) handleConvResume(w http.ResponseWriter, r *http.Request) {
	s.convSetPaused(w, r, false)
}

// convInternalAuthor resolves the agent's display name for a snapshot.
func (s *Server) convInternalAuthor(r *http.Request, agentID string) string {
	if s.agents == nil {
		return ""
	}
	names, err := s.agents.Names(r.Context(), []string{agentID})
	if err != nil {
		return ""
	}
	return names[agentID]
}

func (s *Server) handleConvProcess(w http.ResponseWriter, r *http.Request) {
	if !s.convReady(w) {
		return
	}
	if internal, _ := auth.InternalFromContext(r.Context()); !internal {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	var body struct {
		SessionID string `json:"session_id"`
		UserID    string `json:"user_id"`
		AgentID   string `json:"agent_id"`
		Kind      string `json:"kind"`
		Content   string `json:"content"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}
	// A private thread is the owner's workspace: another agent's write is a 404.
	if header := strings.TrimSpace(r.Header.Get("X-Nanowork-Agent-ID")); header != "" && header != body.AgentID {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "thread not found"})
		return
	}
	switch body.Kind {
	case "thought", "tool_use", "tool_result":
	default:
		writeJSON(w, http.StatusNoContent, nil)
		return
	}
	maxBytes := admincfg.DefaultToolResultMaxBytes
	if s.sweepSource != nil {
		maxBytes = s.sweepSource.ConvSweep(r.Context()).ToolResultMaxBytes
	}
	// A business-unit task has no channel: its rows go to a task thread, which
	// the task's own page reads. The session id carries the owner it was
	// dispatched for.
	if strings.HasPrefix(body.SessionID, "bu:") {
		if body.UserID == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "user_id is required for a bu session"})
			return
		}
		if err := s.conv.AppendTaskProcess(r.Context(), body.UserID, body.SessionID, body.AgentID, body.Kind,
			body.Content, s.convInternalAuthor(r, body.AgentID), maxBytes); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]string{"status": "recorded"})
		return
	}
	if err := s.conv.AppendProcess(r.Context(), body.SessionID, body.AgentID, body.Kind,
		body.Content, s.convInternalAuthor(r, body.AgentID), maxBytes); err != nil {
		if errors.Is(err, store.ErrThreadNotFound) {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "no open private thread"})
			return
		}
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "recorded"})
}

// handleConvTaskComplete records the final answer of one business-unit task
// turn. It mirrors handleConvComplete, but the row lands in the task's process
// thread instead of a topic.
func (s *Server) handleConvTaskComplete(w http.ResponseWriter, r *http.Request) {
	if !s.convReady(w) {
		return
	}
	if internal, _ := auth.InternalFromContext(r.Context()); !internal {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	var body struct {
		SessionID   string `json:"session_id"`
		UserID      string `json:"user_id"`
		AgentID     string `json:"agent_id"`
		Content     string `json:"content"`
		Silent      bool   `json:"silent"`
		Error       string `json:"error"`
		ErrorDetail string `json:"error_detail"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}
	if !strings.HasPrefix(body.SessionID, "bu:") || body.UserID == "" || body.AgentID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "session_id, user_id and agent_id are required"})
		return
	}
	if header := strings.TrimSpace(r.Header.Get("X-Nanowork-Agent-ID")); header != "" && header != body.AgentID {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "thread not found"})
		return
	}
	if err := s.conv.AppendTaskResult(r.Context(), body.UserID, body.SessionID, body.AgentID,
		body.Content, s.convInternalAuthor(r, body.AgentID), body.Silent, body.Error, body.ErrorDetail); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "recorded"})
}

// handleConvTaskProcessGet is the browser read behind a business-unit task's
// "process" button. A task with no rows yet answers with no thread rather than
// 404: the button is shown before the first turn in some flows.
func (s *Server) handleConvTaskProcessGet(w http.ResponseWriter, r *http.Request) {
	if !s.convReady(w) {
		return
	}
	userID, ok := s.convIdentity(w, r)
	if !ok {
		return
	}
	sessionID := strings.TrimSpace(r.URL.Query().Get("session_id"))
	if !strings.HasPrefix(sessionID, "bu:") {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "session_id must name a bu task"})
		return
	}
	th, err := s.conv.TaskThread(r.Context(), userID, sessionID)
	if errors.Is(err, store.ErrThreadNotFound) {
		writeJSON(w, http.StatusOK, map[string]any{"thread": nil, "messages": []store.Message{}})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}
	limit := 200
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil {
			limit = n
		}
	}
	messages, err := s.conv.ListMessages(r.Context(), th.ID, limit)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"thread": th, "messages": messages})
}

// handleConvDirectMessage is how one agent messages another: the portal's MCP
// shell calls it with the shared token, and the domain owns the channel, its
// topic and the delivery.
func (s *Server) handleConvDirectMessage(w http.ResponseWriter, r *http.Request) {
	if !s.convReady(w) {
		return
	}
	if internal, _ := auth.InternalFromContext(r.Context()); !internal {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	var body struct {
		OwnerID     string `json:"owner_id"`
		FromAgentID string `json:"from_agent_id"`
		ToAgentID   string `json:"to_agent_id"`
		Content     string `json:"content"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}
	body.OwnerID = strings.TrimSpace(body.OwnerID)
	body.FromAgentID = strings.TrimSpace(body.FromAgentID)
	body.ToAgentID = strings.TrimSpace(body.ToAgentID)
	body.Content = strings.TrimSpace(body.Content)
	if body.OwnerID == "" || body.FromAgentID == "" || body.ToAgentID == "" || body.Content == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "owner_id, from_agent_id, to_agent_id and content are required"})
		return
	}
	if body.FromAgentID == body.ToAgentID {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "an agent cannot message itself"})
		return
	}
	names := map[string]string{}
	if s.agents != nil {
		if resolved, err := s.agents.Names(r.Context(), []string{body.FromAgentID, body.ToAgentID}); err == nil {
			names = resolved
		}
	}
	ch, err := s.conv.EnsureDirectChannel(r.Context(), body.OwnerID, body.FromAgentID, body.ToAgentID, names[body.FromAgentID], names[body.ToAgentID])
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}
	threads, err := s.conv.ListThreads(r.Context(), ch.ID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}
	var topic *store.Thread
	for i := range threads {
		if threads[i].State == "open" {
			topic = &threads[i]
			break
		}
	}
	if topic == nil {
		topic = &store.Thread{ChannelID: ch.ID, Title: names[body.ToAgentID], State: "open"}
		if err := s.conv.CreateThread(r.Context(), topic); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
			return
		}
	}
	msg, err := s.conv.AppendMessage(r.Context(), store.Message{
		ThreadID: topic.ID, AuthorKind: "agent", AuthorID: body.FromAgentID,
		AuthorName: names[body.FromAgentID], Kind: "post", Content: body.Content,
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}
	members, _ := s.conv.ListMembers(r.Context(), ch.ID)
	delivered := s.convDeliver(r.Context(), body.OwnerID, body.FromAgentID, topic.ID, members, msg, nil, []string{body.ToAgentID})
	if err := s.conv.MarkDelivered(r.Context(), msg.ID, delivered); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}
	msg.PendingAgents = delivered
	writeJSON(w, http.StatusCreated, map[string]any{
		"channel_id": ch.ID, "topic_id": topic.ID, "message_id": msg.ID, "delivered": len(delivered),
	})
}

func (s *Server) handleConvComplete(w http.ResponseWriter, r *http.Request) {
	if !s.convReady(w) {
		return
	}
	if internal, _ := auth.InternalFromContext(r.Context()); !internal {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	var body struct {
		SessionID   string `json:"session_id"`
		AgentID     string `json:"agent_id"`
		Content     string `json:"content"`
		Silent      bool   `json:"silent"`
		Error       string `json:"error"`
		ErrorDetail string `json:"error_detail"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}
	if header := strings.TrimSpace(r.Header.Get("X-Nanowork-Agent-ID")); header != "" && header != body.AgentID {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "thread not found"})
		return
	}
	if err := s.conv.CompleteTurn(r.Context(), body.SessionID, body.AgentID, body.Content,
		s.convInternalAuthor(r, body.AgentID), body.Silent, body.Error, body.ErrorDetail); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "recorded"})
}
