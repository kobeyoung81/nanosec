package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// The conversation domain after the 2026-12 move: channels, their members,
// threads (topics) and messages live here, and the bus keeps only the pipe.
// See workspace/docs/dialog-domain-model-gap.md and the plan
// plans/conv-domain-to-workspace.md.
const (
	channelsCollection = "workspace_conv_channels"
	membersCollection  = "workspace_conv_members"
	threadsCollection  = "workspace_conv_threads"
	messagesCollection = "workspace_conv_messages"
)

var (
	// ErrChannelNotFound is returned when the channel does not exist, or is not
	// the caller's — one answer for both, so existence does not leak.
	ErrChannelNotFound = errors.New("channel not found")
	// ErrThreadNotFound covers a missing thread and a missing open private
	// thread (the caller treats both as "nothing to write to").
	ErrThreadNotFound = errors.New("thread not found")
)

// Channel is one conversation space. A direct message is a channel with
// kind=private and exactly two members, not a separate type.
type Channel struct {
	ID         string     `bson:"_id" json:"id"`
	OwnerID    string     `bson:"owner_id" json:"owner_id"`
	Kind       string     `bson:"kind" json:"kind"` // private | group
	Name       string     `bson:"name,omitempty" json:"name,omitempty"`
	Purpose    string     `bson:"purpose,omitempty" json:"purpose,omitempty"`
	State      string     `bson:"state" json:"state"` // active | archived
	CreatedAt  time.Time  `bson:"created_at" json:"created_at"`
	ArchivedAt *time.Time `bson:"archived_at,omitempty" json:"archived_at,omitempty"`
}

// Member is one participant of a channel. DisplayName is a snapshot: reads must
// not join another module just to render a name.
type Member struct {
	ID          string     `bson:"_id" json:"id"`
	ChannelID   string     `bson:"channel_id" json:"channel_id"`
	MemberKind  string     `bson:"member_kind" json:"member_kind"` // human | agent | service
	MemberID    string     `bson:"member_id" json:"member_id"`
	DisplayName string     `bson:"display_name,omitempty" json:"display_name,omitempty"`
	Role        string     `bson:"role" json:"role"` // owner | member
	JoinedAt    time.Time  `bson:"joined_at" json:"joined_at"`
	MutedAt     *time.Time `bson:"muted_at,omitempty" json:"muted_at,omitempty"`
	LeftAt      *time.Time `bson:"left_at,omitempty" json:"left_at,omitempty"`
}

// Thread is one topic inside a channel, or a private work thread (no channel).
//
// A private thread is created by the delivery path, not by a browser: it is the
// agent's workspace for one turn, anchored to the message that started it. Its
// _id is deterministic (PrivateThreadID), which is what makes "one open private
// thread per anchor" hold without a partial index (this service's migration
// runner refuses those by design).
type Thread struct {
	ID        string `bson:"_id" json:"id"`
	ChannelID string `bson:"channel_id,omitempty" json:"channel_id,omitempty"`
	// ParentThreadID names the topic a private thread serves. Empty for a
	// normal topic (its channel_id names the space).
	ParentThreadID string `bson:"parent_thread_id,omitempty" json:"parent_thread_id,omitempty"`
	OwnerActor     string `bson:"owner_actor,omitempty" json:"owner_actor,omitempty"` // agent:<id>
	AnchorKind     string `bson:"anchor_kind,omitempty" json:"anchor_kind,omitempty"` // message
	AnchorID       string `bson:"anchor_id,omitempty" json:"anchor_id,omitempty"`
	Title          string `bson:"title,omitempty" json:"title,omitempty"`
	// OwnerID is the account a task thread belongs to. A task thread has no
	// channel, so ownership cannot be resolved through one; this is the field
	// the browser read checks instead.
	OwnerID string `bson:"owner_id,omitempty" json:"owner_id,omitempty"`
	State   string `bson:"state" json:"state"` // open | closed | archived
	// NextSeq is the thread's sequence counter; messages take the next value.
	NextSeq int64 `bson:"next_seq" json:"next_seq"`
	// TaskRef is the one goal this topic belongs to (the doc's topic-level,
	// single-valued weak reference). Empty means "no task yet"; the first goal
	// created from a session in this topic claims it.
	TaskRef      string     `bson:"task_ref,omitempty" json:"task_ref,omitempty"`
	CreatedAt    time.Time  `bson:"created_at" json:"created_at"`
	ClosedAt     *time.Time `bson:"closed_at,omitempty" json:"closed_at,omitempty"`
	MigratedFrom string     `bson:"migrated_from,omitempty" json:"migrated_from,omitempty"`
}

// Message is one immutable row of a thread. Kind separates ordinary posts from
// the private thread's process rows; author_name is a snapshot.
type Message struct {
	ID         string   `bson:"_id" json:"id"`
	ThreadID   string   `bson:"thread_id" json:"thread_id"`
	Seq        int64    `bson:"seq" json:"seq"`
	AuthorKind string   `bson:"author_kind" json:"author_kind"` // human | agent | service | system
	AuthorID   string   `bson:"author_id" json:"author_id"`
	AuthorName string   `bson:"author_name,omitempty" json:"author_name,omitempty"`
	Kind       string   `bson:"kind" json:"kind"` // post | thought | tool_use | tool_result | system
	Content    string   `bson:"content" json:"content"`
	Mentions   []string `bson:"mentions,omitempty" json:"mentions,omitempty"`
	ReplyTo    string   `bson:"reply_to,omitempty" json:"reply_to,omitempty"`
	// PendingAgents names the members this message was delivered to and that have
	// not finished their turn yet: the "replying" marker, without a second table.
	PendingAgents []string `bson:"pending_agents,omitempty" json:"pending_agents,omitempty"`
	// StaleNoted records that the sweeper already gave up on this turn and wrote
	// the "not finished" note; it keeps a second pass from writing a second one.
	StaleNoted bool      `bson:"stale_noted,omitempty" json:"stale_noted,omitempty"`
	CreatedAt  time.Time `bson:"created_at" json:"created_at"`
}

func convCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 10*time.Second)
}

func (s *Store) channels() *mongo.Collection { return s.db.Collection(channelsCollection) }
func (s *Store) members() *mongo.Collection  { return s.db.Collection(membersCollection) }
func (s *Store) threads() *mongo.Collection  { return s.db.Collection(threadsCollection) }
func (s *Store) messages() *mongo.Collection { return s.db.Collection(messagesCollection) }
func (s *Store) reads() *mongo.Collection    { return s.db.Collection(readsCollection) }

// PrivateThreadID is the deterministic id of the private thread for one
// (topic, agent, anchor). Deterministic so a redelivered message reuses it
// instead of opening a second workspace for the same turn.
func PrivateThreadID(topicID, agentID, anchorID string) string {
	return "priv:" + topicID + ":" + agentID + ":" + anchorID
}

// ParseConvSession splits "conv:<thread>:<agent>:v1". Thread and agent ids are
// hex or "<name>-<hex>" today, so they contain no colon.
func ParseConvSession(sessionID string) (threadID, agentID string, ok bool) {
	parts := strings.Split(sessionID, ":")
	if len(parts) != 4 || parts[0] != "conv" || parts[3] != "v1" {
		return "", "", false
	}
	if parts[1] == "" || parts[2] == "" {
		return "", "", false
	}
	return parts[1], parts[2], true
}

// TopicFromSessionKey reads the topic out of a conversation session key. Goals
// keep the base key, a dispatch may carry the version suffix, so both
// "conv:<topic>:<agent>" and "conv:<topic>:<agent>:vN" name the same topic.
func TopicFromSessionKey(key string) (string, bool) {
	parts := strings.Split(strings.TrimSpace(key), ":")
	if len(parts) < 3 || len(parts) > 4 || parts[0] != "conv" {
		return "", false
	}
	if parts[1] == "" || parts[2] == "" {
		return "", false
	}
	return parts[1], true
}

// CreateChannel inserts one channel.
func (s *Store) CreateChannel(ctx context.Context, ch *Channel) error {
	if ch.ID == "" {
		ch.ID = bson.NewObjectID().Hex()
	}
	if ch.Kind == "" {
		ch.Kind = "group"
	}
	if ch.State == "" {
		ch.State = "active"
	}
	if ch.CreatedAt.IsZero() {
		ch.CreatedAt = time.Now().UTC()
	}
	if _, err := s.channels().InsertOne(ctx, ch); err != nil {
		return fmt.Errorf("create channel: %w", err)
	}
	return nil
}

// ListChannels returns the owner's channels, newest first.
func (s *Store) ListChannels(ctx context.Context, ownerID string) ([]Channel, error) {
	return s.ListChannelsWith(ctx, ownerID, false)
}

// ListChannelsWith lists the owner's channels; archived ones are hidden unless
// asked for (the archive is how a finished channel leaves the sidebar).
func (s *Store) ListChannelsWith(ctx context.Context, ownerID string, includeArchived bool) ([]Channel, error) {
	filter := bson.D{{Key: "owner_id", Value: ownerID}}
	if !includeArchived {
		filter = append(filter, bson.E{Key: "state", Value: bson.D{{Key: "$ne", Value: "archived"}}})
	}
	cur, err := s.channels().Find(ctx, filter,
		options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}}).SetLimit(200))
	if err != nil {
		return nil, fmt.Errorf("list channels: %w", err)
	}
	defer func() { _ = cur.Close(ctx) }()
	out := []Channel{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, fmt.Errorf("decode channels: %w", err)
	}
	return out, nil
}

// GetChannel reads one channel that belongs to ownerID.
func (s *Store) GetChannel(ctx context.Context, ownerID, channelID string) (*Channel, error) {
	var ch Channel
	err := s.channels().FindOne(ctx, bson.D{{Key: "_id", Value: channelID}, {Key: "owner_id", Value: ownerID}}).Decode(&ch)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrChannelNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get channel: %w", err)
	}
	return &ch, nil
}

// ArchiveChannel hides a channel from the owner's list without deleting it. The
// rows stay readable by id, which is what a finished test channel needs.
func (s *Store) ArchiveChannel(ctx context.Context, ownerID, channelID string, now time.Time) error {
	res, err := s.channels().UpdateOne(ctx,
		bson.D{{Key: "_id", Value: channelID}, {Key: "owner_id", Value: ownerID}},
		bson.D{{Key: "$set", Value: bson.D{
			{Key: "state", Value: "archived"},
			{Key: "archived_at", Value: now.UTC()},
		}}})
	if err != nil {
		return fmt.Errorf("archive channel: %w", err)
	}
	if res.MatchedCount == 0 {
		return ErrChannelNotFound
	}
	return nil
}

// CloseTopic closes one ordinary topic. A private thread is not a topic: it is
// closed by its turn's completion, never by a reader.
func (s *Store) CloseTopic(ctx context.Context, topicID string, now time.Time) error {
	res, err := s.threads().UpdateOne(ctx,
		bson.D{{Key: "_id", Value: topicID}, {Key: "channel_id", Value: bson.D{{Key: "$exists", Value: true}, {Key: "$ne", Value: ""}}}},
		bson.D{{Key: "$set", Value: bson.D{{Key: "state", Value: "closed"}, {Key: "closed_at", Value: now.UTC()}}}})
	if err != nil {
		return fmt.Errorf("close topic: %w", err)
	}
	if res.MatchedCount == 0 {
		return ErrThreadNotFound
	}
	return nil
}

// AddMember adds one participant; a duplicate (same channel/kind/id) is a no-op.
func (s *Store) AddMember(ctx context.Context, m Member) error {
	if m.ID == "" {
		m.ID = bson.NewObjectID().Hex()
	}
	if m.Role == "" {
		m.Role = "member"
	}
	if m.JoinedAt.IsZero() {
		m.JoinedAt = time.Now().UTC()
	}
	_, err := s.members().UpdateOne(ctx,
		bson.D{{Key: "channel_id", Value: m.ChannelID}, {Key: "member_kind", Value: m.MemberKind}, {Key: "member_id", Value: m.MemberID}},
		bson.D{{Key: "$setOnInsert", Value: m}},
		options.UpdateOne().SetUpsert(true))
	if err != nil {
		return fmt.Errorf("add member: %w", err)
	}
	return nil
}

// DirectChannelID is the deterministic id of the private channel between two
// agents of one owner. Deterministic so two concurrent callers cannot create two
// channels for the same pair.
func DirectChannelID(ownerID, agentA, agentB string) string {
	a, b := agentA, agentB
	if a > b {
		a, b = b, a
	}
	return "dm:" + ownerID + ":" + a + ":" + b
}

// EnsureDirectChannel returns the private channel between two agents, creating
// it and its two members on first use. The names are snapshots passed in by the
// caller: this package never asks another module for them.
func (s *Store) EnsureDirectChannel(ctx context.Context, ownerID, agentA, agentB, nameA, nameB string) (*Channel, error) {
	if ownerID == "" || agentA == "" || agentB == "" || agentA == agentB {
		return nil, fmt.Errorf("a direct channel needs an owner and two different agents")
	}
	id := DirectChannelID(ownerID, agentA, agentB)
	ch := &Channel{ID: id, OwnerID: ownerID, Kind: "private", State: "active", CreatedAt: time.Now().UTC()}
	if _, err := s.channels().InsertOne(ctx, ch); err != nil && !mongo.IsDuplicateKeyError(err) {
		return nil, fmt.Errorf("create direct channel: %w", err)
	}
	for _, m := range []Member{
		{MemberKind: "agent", MemberID: agentA, DisplayName: nameA},
		{MemberKind: "agent", MemberID: agentB, DisplayName: nameB},
	} {
		m.ChannelID = id
		if err := s.AddMember(ctx, m); err != nil {
			return nil, err
		}
	}
	return s.GetChannel(ctx, ownerID, id)
}

// ListMembersFor returns every member of the named channels in one query.
func (s *Store) ListMembersFor(ctx context.Context, channelIDs []string) (map[string][]Member, error) {
	out := map[string][]Member{}
	if len(channelIDs) == 0 {
		return out, nil
	}
	cur, err := s.members().Find(ctx, bson.D{{Key: "channel_id", Value: bson.D{{Key: "$in", Value: channelIDs}}}},
		options.Find().SetSort(bson.D{{Key: "joined_at", Value: 1}}))
	if err != nil {
		return nil, fmt.Errorf("list members: %w", err)
	}
	defer func() { _ = cur.Close(ctx) }()
	rows := []Member{}
	if err := cur.All(ctx, &rows); err != nil {
		return nil, fmt.Errorf("decode members: %w", err)
	}
	for _, m := range rows {
		out[m.ChannelID] = append(out[m.ChannelID], m)
	}
	return out, nil
}

// LatestTopics returns each channel's newest topic in one aggregation.
func (s *Store) LatestTopics(ctx context.Context, channelIDs []string) (map[string]*Thread, error) {
	out := map[string]*Thread{}
	if len(channelIDs) == 0 {
		return out, nil
	}
	cur, err := s.threads().Aggregate(ctx, mongo.Pipeline{
		{{Key: "$match", Value: bson.D{{Key: "channel_id", Value: bson.D{{Key: "$in", Value: channelIDs}}}}}},
		{{Key: "$sort", Value: bson.D{{Key: "created_at", Value: -1}}}},
		{{Key: "$group", Value: bson.D{
			{Key: "_id", Value: "$channel_id"},
			{Key: "topic", Value: bson.D{{Key: "$first", Value: "$$ROOT"}}},
		}}},
	})
	if err != nil {
		return nil, fmt.Errorf("latest topics: %w", err)
	}
	defer func() { _ = cur.Close(ctx) }()
	var rows []struct {
		ID    string `bson:"_id"`
		Topic Thread `bson:"topic"`
	}
	if err := cur.All(ctx, &rows); err != nil {
		return nil, fmt.Errorf("decode latest topics: %w", err)
	}
	for i := range rows {
		out[rows[i].ID] = &rows[i].Topic
	}
	return out, nil
}

// IsAgentDirectChannel reports a private channel whose members are exactly two
// agents: an agent-to-agent direct message. The owner is not a participant, so
// the browser surface treats the conversation as read-only.
func IsAgentDirectChannel(kind string, members []Member) bool {
	if kind != "private" || len(members) != 2 {
		return false
	}
	for _, m := range members {
		if m.MemberKind != "agent" {
			return false
		}
	}
	return true
}

// ListMembers returns a channel's roster.
func (s *Store) ListMembers(ctx context.Context, channelID string) ([]Member, error) {
	cur, err := s.members().Find(ctx, bson.D{{Key: "channel_id", Value: channelID}},
		options.Find().SetSort(bson.D{{Key: "joined_at", Value: 1}}))
	if err != nil {
		return nil, fmt.Errorf("list members: %w", err)
	}
	defer func() { _ = cur.Close(ctx) }()
	out := []Member{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, fmt.Errorf("decode members: %w", err)
	}
	return out, nil
}

// CreateThread inserts one topic of a channel.
func (s *Store) CreateThread(ctx context.Context, th *Thread) error {
	if th.ID == "" {
		th.ID = bson.NewObjectID().Hex()
	}
	if th.State == "" {
		th.State = "open"
	}
	if th.CreatedAt.IsZero() {
		th.CreatedAt = time.Now().UTC()
	}
	if _, err := s.threads().InsertOne(ctx, th); err != nil {
		return fmt.Errorf("create thread: %w", err)
	}
	return nil
}

// ListThreads returns one channel's topics, newest first.
func (s *Store) ListThreads(ctx context.Context, channelID string) ([]Thread, error) {
	cur, err := s.threads().Find(ctx, bson.D{{Key: "channel_id", Value: channelID}},
		options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}}).SetLimit(200))
	if err != nil {
		return nil, fmt.Errorf("list threads: %w", err)
	}
	defer func() { _ = cur.Close(ctx) }()
	out := []Thread{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, fmt.Errorf("decode threads: %w", err)
	}
	return out, nil
}

// GetThread reads one thread by id.
func (s *Store) GetThread(ctx context.Context, threadID string) (*Thread, error) {
	var th Thread
	err := s.threads().FindOne(ctx, bson.D{{Key: "_id", Value: threadID}}).Decode(&th)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrThreadNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get thread: %w", err)
	}
	return &th, nil
}

// SetTaskRef claims the topic for one goal. It only writes when no goal has
// claimed it yet, so two callers racing for the same topic cannot both win; the
// loser gets false and can read the winner's id back.
func (s *Store) SetTaskRef(ctx context.Context, topicID, goalID string) (bool, error) {
	if topicID == "" || goalID == "" {
		return false, fmt.Errorf("a task ref needs a topic and a goal")
	}
	res, err := s.threads().UpdateOne(ctx,
		bson.D{{Key: "_id", Value: topicID}, {Key: "$or", Value: bson.A{
			bson.D{{Key: "task_ref", Value: bson.D{{Key: "$exists", Value: false}}}},
			bson.D{{Key: "task_ref", Value: ""}},
		}}},
		bson.D{{Key: "$set", Value: bson.D{{Key: "task_ref", Value: goalID}}}})
	if err != nil {
		return false, fmt.Errorf("set task ref: %w", err)
	}
	return res.ModifiedCount > 0, nil
}

// ClearTaskRef releases the topic, but only if this goal still holds it: a
// rollback must not free a topic some later goal has already claimed.
func (s *Store) ClearTaskRef(ctx context.Context, topicID, goalID string) error {
	if topicID == "" || goalID == "" {
		return nil
	}
	_, err := s.threads().UpdateOne(ctx,
		bson.D{{Key: "_id", Value: topicID}, {Key: "task_ref", Value: goalID}},
		bson.D{{Key: "$unset", Value: bson.D{{Key: "task_ref", Value: ""}}}})
	if err != nil {
		return fmt.Errorf("clear task ref: %w", err)
	}
	return nil
}

// FindTopicByTaskRef is the write-back half: a goal that reaches a terminal
// state finds the topic it belongs to.
func (s *Store) FindTopicByTaskRef(ctx context.Context, goalID string) (*Thread, error) {
	var th Thread
	err := s.threads().FindOne(ctx, bson.D{{Key: "task_ref", Value: goalID}}).Decode(&th)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrThreadNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find topic by task ref: %w", err)
	}
	return &th, nil
}

// CloseThread marks a topic closed: no new messages, the ledger stays.
func (s *Store) CloseThread(ctx context.Context, threadID string) error {
	now := time.Now().UTC()
	res, err := s.threads().UpdateOne(ctx, bson.D{{Key: "_id", Value: threadID}},
		bson.D{{Key: "$set", Value: bson.D{{Key: "state", Value: "closed"}, {Key: "closed_at", Value: now}}}})
	if err != nil {
		return fmt.Errorf("close thread: %w", err)
	}
	if res.MatchedCount == 0 {
		return ErrThreadNotFound
	}
	return nil
}

// OpenPrivateThread creates (or reopens) the private work thread for one
// (topic, agent, anchor). The id is deterministic, so the second call for the
// same anchor finds the row and only flips it back to open.
func (s *Store) OpenPrivateThread(ctx context.Context, topicID, agentID, anchorID, title string) (*Thread, error) {
	id := PrivateThreadID(topicID, agentID, anchorID)
	th := Thread{
		ID:             id,
		ParentThreadID: topicID,
		OwnerActor:     "agent:" + agentID,
		AnchorKind:     "message",
		AnchorID:       anchorID,
		Title:          title,
		State:          "open",
		CreatedAt:      time.Now().UTC(),
	}
	if _, err := s.threads().InsertOne(ctx, th); err == nil {
		return &th, nil
	} else if !mongo.IsDuplicateKeyError(err) {
		return nil, fmt.Errorf("open private thread: %w", err)
	}
	// Redelivery of the same anchor: reuse the row, reopen it.
	if _, err := s.threads().UpdateOne(ctx, bson.D{{Key: "_id", Value: id}},
		bson.D{{Key: "$set", Value: bson.D{{Key: "state", Value: "open"}}},
			{Key: "$unset", Value: bson.D{{Key: "closed_at", Value: ""}}}}); err != nil {
		return nil, fmt.Errorf("reopen private thread: %w", err)
	}
	return s.GetThread(ctx, id)
}

// CloseOpenPrivateThreads closes whatever private thread this agent still has
// open for the topic. Called before opening the next one, so a crashed turn
// cannot leave a workspace open forever.
func (s *Store) CloseOpenPrivateThreads(ctx context.Context, topicID, agentID string) (int64, error) {
	now := time.Now().UTC()
	res, err := s.threads().UpdateMany(ctx,
		bson.D{{Key: "parent_thread_id", Value: topicID}, {Key: "owner_actor", Value: "agent:" + agentID}, {Key: "state", Value: "open"}},
		bson.D{{Key: "$set", Value: bson.D{{Key: "state", Value: "closed"}, {Key: "closed_at", Value: now}}}})
	if err != nil {
		return 0, fmt.Errorf("close private threads: %w", err)
	}
	return res.ModifiedCount, nil
}

// OpenPrivateThreadFor reads the agent's open private thread for a topic.
func (s *Store) OpenPrivateThreadFor(ctx context.Context, topicID, agentID string) (*Thread, error) {
	var th Thread
	err := s.threads().FindOne(ctx,
		bson.D{{Key: "parent_thread_id", Value: topicID}, {Key: "owner_actor", Value: "agent:" + agentID}, {Key: "state", Value: "open"}},
		options.FindOne().SetSort(bson.D{{Key: "created_at", Value: -1}})).Decode(&th)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrThreadNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find private thread: %w", err)
	}
	return &th, nil
}

// AppendMessage appends one row, taking the next sequence number atomically from
// the thread's counter. Gaps are acceptable (an insert can fail); readers sort by
// seq and never assume continuity.
func (s *Store) AppendMessage(ctx context.Context, m Message) (*Message, error) {
	if m.ID == "" {
		m.ID = bson.NewObjectID().Hex()
	}
	if m.Kind == "" {
		m.Kind = "post"
	}
	if m.CreatedAt.IsZero() {
		m.CreatedAt = time.Now().UTC()
	}
	if m.Seq == 0 {
		var th Thread
		err := s.threads().FindOneAndUpdate(ctx, bson.D{{Key: "_id", Value: m.ThreadID}},
			bson.D{{Key: "$inc", Value: bson.D{{Key: "next_seq", Value: 1}}}},
			options.FindOneAndUpdate().SetReturnDocument(options.After)).Decode(&th)
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, ErrThreadNotFound
		}
		if err != nil {
			return nil, fmt.Errorf("take seq: %w", err)
		}
		m.Seq = th.NextSeq
	}
	if _, err := s.messages().InsertOne(ctx, m); err != nil {
		return nil, fmt.Errorf("append message: %w", err)
	}
	return &m, nil
}

// ListMessages returns a thread's rows in seq order.
func (s *Store) ListMessages(ctx context.Context, threadID string, limit int) ([]Message, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	cur, err := s.messages().Find(ctx, bson.D{{Key: "thread_id", Value: threadID}},
		options.Find().SetSort(bson.D{{Key: "seq", Value: 1}}).SetLimit(int64(limit)))
	if err != nil {
		return nil, fmt.Errorf("list messages: %w", err)
	}
	defer func() { _ = cur.Close(ctx) }()
	out := []Message{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, fmt.Errorf("decode messages: %w", err)
	}
	return out, nil
}

// ListMessagesAfter returns the rows newer than afterSeq, oldest first. This is
// the channel's incremental read: an empty answer means nothing happened.
func (s *Store) ListMessagesAfter(ctx context.Context, threadID string, afterSeq int64, limit int) ([]Message, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	cur, err := s.messages().Find(ctx, bson.D{
		{Key: "thread_id", Value: threadID},
		{Key: "seq", Value: bson.D{{Key: "$gt", Value: afterSeq}}},
	}, options.Find().SetSort(bson.D{{Key: "seq", Value: 1}}).SetLimit(int64(limit)))
	if err != nil {
		return nil, fmt.Errorf("list messages after %d: %w", afterSeq, err)
	}
	defer func() { _ = cur.Close(ctx) }()
	out := []Message{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, fmt.Errorf("decode messages: %w", err)
	}
	return out, nil
}

// ListRecentMessages returns the newest rows, then reverses them so the caller
// renders oldest to newest. Reading the head of a long thread is what every chat
// client does on open; the old ascending read returned the oldest page instead.
func (s *Store) ListRecentMessages(ctx context.Context, threadID string, limit int) ([]Message, error) {
	if limit <= 0 || limit > 500 {
		limit = 50
	}
	return s.listMessagesDescending(ctx, bson.D{{Key: "thread_id", Value: threadID}}, limit)
}

// ListMessagesBefore returns the page just before beforeSeq, oldest first: the
// scroll-up read.
func (s *Store) ListMessagesBefore(ctx context.Context, threadID string, beforeSeq int64, limit int) ([]Message, error) {
	if limit <= 0 || limit > 500 {
		limit = 50
	}
	return s.listMessagesDescending(ctx, bson.D{
		{Key: "thread_id", Value: threadID},
		{Key: "seq", Value: bson.D{{Key: "$lt", Value: beforeSeq}}},
	}, limit)
}

func (s *Store) listMessagesDescending(ctx context.Context, filter bson.D, limit int) ([]Message, error) {
	cur, err := s.messages().Find(ctx, filter,
		options.Find().SetSort(bson.D{{Key: "seq", Value: -1}}).SetLimit(int64(limit)))
	if err != nil {
		return nil, fmt.Errorf("list messages: %w", err)
	}
	defer func() { _ = cur.Close(ctx) }()
	out := []Message{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, fmt.Errorf("decode messages: %w", err)
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}

// MarkDelivered records the members a message was queued for, so "replying" is
// read off the row instead of a second table.
func (s *Store) MarkDelivered(ctx context.Context, messageID string, agentIDs []string) error {
	if len(agentIDs) == 0 {
		return nil
	}
	_, err := s.messages().UpdateOne(ctx, bson.D{{Key: "_id", Value: messageID}},
		bson.D{{Key: "$addToSet", Value: bson.D{{Key: "pending_agents", Value: bson.D{{Key: "$each", Value: agentIDs}}}}}})
	if err != nil {
		return fmt.Errorf("mark delivered: %w", err)
	}
	return nil
}

// AppendProcess writes one process row into the agent's open private thread.
// content chunks are not process rows; the completion writes the answer once.
func (s *Store) AppendProcess(ctx context.Context, sessionID, agentID, kind, content, authorName string, maxBytes int) error {
	topicID, sessionAgent, ok := ParseConvSession(sessionID)
	if !ok || sessionAgent != agentID {
		return fmt.Errorf("unrecognised conv session %q", sessionID)
	}
	th, err := s.OpenPrivateThreadFor(ctx, topicID, agentID)
	if err != nil {
		return err
	}
	_, err = s.AppendMessage(ctx, Message{
		ThreadID:   th.ID,
		AuthorKind: "agent",
		AuthorID:   agentID,
		AuthorName: authorName,
		Kind:       kind,
		Content:    truncateProcessRow(kind, content, maxBytes),
	})
	return err
}

// TaskThreadID is the deterministic id of the reading projection for one
// business-unit task. The bu session id already names the workflow and the
// task, so a retry by the same agent appends to the same thread instead of
// starting a second one.
func TaskThreadID(sessionID string) string { return "task:" + sessionID }

// EnsureTaskThread creates (or reopens) one task's process thread.
//
// Unlike a private thread it has no channel: a bu task is dispatched straight
// to the bus, never delivered through a conversation, so there is no topic to
// hang it under. Ownership travels on the row instead.
func (s *Store) EnsureTaskThread(ctx context.Context, ownerID, sessionID, agentID, title string) (*Thread, error) {
	if sessionID == "" || ownerID == "" {
		return nil, fmt.Errorf("a task thread needs an owner and a session")
	}
	id := TaskThreadID(sessionID)
	th := Thread{
		ID:         id,
		OwnerID:    ownerID,
		OwnerActor: "agent:" + agentID,
		AnchorKind: "task",
		AnchorID:   sessionID,
		Title:      title,
		State:      "open",
		CreatedAt:  time.Now().UTC(),
	}
	if _, err := s.threads().InsertOne(ctx, th); err == nil {
		return &th, nil
	} else if !mongo.IsDuplicateKeyError(err) {
		return nil, fmt.Errorf("open task thread: %w", err)
	}
	if _, err := s.threads().UpdateOne(ctx, bson.D{{Key: "_id", Value: id}},
		bson.D{{Key: "$set", Value: bson.D{{Key: "state", Value: "open"}}},
			{Key: "$unset", Value: bson.D{{Key: "closed_at", Value: ""}}}}); err != nil {
		return nil, fmt.Errorf("reopen task thread: %w", err)
	}
	return s.GetThread(ctx, id)
}

// AppendTaskProcess writes one process row into a business-unit task's thread.
// The row is the same shape a private thread uses: the reader does not need to
// know which producer wrote it.
func (s *Store) AppendTaskProcess(ctx context.Context, ownerID, sessionID, agentID, kind, content, authorName string, maxBytes int) error {
	th, err := s.EnsureTaskThread(ctx, ownerID, sessionID, agentID, "任务 "+taskShortID(sessionID))
	if err != nil {
		return err
	}
	_, err = s.AppendMessage(ctx, Message{
		ThreadID:   th.ID,
		AuthorKind: "agent",
		AuthorID:   agentID,
		AuthorName: authorName,
		Kind:       kind,
		Content:    truncateProcessRow(kind, content, maxBytes),
	})
	return err
}

// AppendTaskResult records the agent's final answer for a task. A silent turn
// writes nothing, exactly like a channel turn.
func (s *Store) AppendTaskResult(ctx context.Context, ownerID, sessionID, agentID, content, authorName string, silent bool, errCat, errDetail string) error {
	if silent {
		return nil
	}
	th, err := s.EnsureTaskThread(ctx, ownerID, sessionID, agentID, "任务 "+taskShortID(sessionID))
	if err != nil {
		return err
	}
	msg := Message{ThreadID: th.ID, AuthorKind: "agent", AuthorID: agentID, AuthorName: authorName, Kind: "post", Content: content}
	if errCat != "" {
		msg.AuthorKind = "system"
		msg.AuthorID = "system"
		msg.AuthorName = ""
		msg.Kind = "system"
		msg.Content = "这一轮没有完成：" + errCat
		if errDetail != "" {
			msg.Content += "（" + errDetail + "）"
		}
	}
	_, err = s.AppendMessage(ctx, msg)
	return err
}

// TaskThread returns one task's process thread, but only to its owner: a
// missing row and someone else's row answer the same, so existence does not
// leak.
func (s *Store) TaskThread(ctx context.Context, ownerID, sessionID string) (*Thread, error) {
	var th Thread
	err := s.threads().FindOne(ctx, bson.D{{Key: "_id", Value: TaskThreadID(sessionID)}}).Decode(&th)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrThreadNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get task thread: %w", err)
	}
	if th.OwnerID != ownerID {
		return nil, ErrThreadNotFound
	}
	return &th, nil
}

// taskShortID is the task segment of "bu:<workflow>:<task>".
func taskShortID(sessionID string) string {
	if i := strings.LastIndex(sessionID, ":"); i >= 0 && i+1 < len(sessionID) {
		return sessionID[i+1:]
	}
	return sessionID
}

// truncateProcessRow caps one tool result at write time. A 20 KB blob in a
// private thread is duplicated data (the session already has it); 16 KB keeps
// the useful head. The cut respects UTF-8 boundaries and says how much was lost.
func truncateProcessRow(kind, content string, maxBytes int) string {
	if kind != "tool_result" || maxBytes <= 0 || len(content) <= maxBytes {
		return content
	}
	cut := content[:maxBytes]
	for len(cut) > 0 && !utf8.ValidString(cut) {
		cut = cut[:len(cut)-1]
	}
	return cut + fmt.Sprintf("\n…（已截断 %d 字节）", len(content)-len(cut))
}

// CompleteTurn ends one agent's turn: the answer lands in the topic (or a system
// row on error, or nothing when silent), the message stops counting the agent as
// replying, and the private thread closes.
func (s *Store) CompleteTurn(ctx context.Context, sessionID, agentID, content, authorName string, silent bool, errCat, errDetail string) error {
	topicID, sessionAgent, ok := ParseConvSession(sessionID)
	if !ok || sessionAgent != agentID {
		return fmt.Errorf("unrecognised conv session %q", sessionID)
	}
	priv, err := s.OpenPrivateThreadFor(ctx, topicID, agentID)
	if err != nil && !errors.Is(err, ErrThreadNotFound) {
		return err
	}
	if !silent {
		msg := Message{ThreadID: topicID, AuthorKind: "agent", AuthorID: agentID, AuthorName: authorName, Kind: "post", Content: content}
		if errCat != "" {
			msg.Kind = "system"
			msg.AuthorKind = "system"
			msg.AuthorID = "system"
			msg.AuthorName = ""
			msg.Content = "这一轮没有完成：" + errCat
			if errDetail != "" {
				msg.Content += "（" + errDetail + "）"
			}
		}
		if _, err := s.AppendMessage(ctx, msg); err != nil {
			return err
		}
	}
	if priv != nil {
		if priv.AnchorID != "" {
			if _, err := s.messages().UpdateOne(ctx, bson.D{{Key: "_id", Value: priv.AnchorID}},
				bson.D{{Key: "$pull", Value: bson.D{{Key: "pending_agents", Value: agentID}}}}); err != nil {
				return fmt.Errorf("clear pending agent: %w", err)
			}
		}
		if err := s.CloseThread(ctx, priv.ID); err != nil {
			return err
		}
		return nil
	}
	// No open workspace: a later message closed it, or the turn never opened one.
	// The marker still has to come off, or a silent completion (no new row) would
	// leave "replying" on the anchor forever.
	var anchor Message
	err = s.messages().FindOneAndUpdate(ctx,
		bson.D{{Key: "thread_id", Value: topicID}, {Key: "pending_agents", Value: agentID}},
		bson.D{{Key: "$pull", Value: bson.D{{Key: "pending_agents", Value: agentID}}}},
		options.FindOneAndUpdate().SetSort(bson.D{{Key: "seq", Value: -1}})).Decode(&anchor)
	if err != nil && !errors.Is(err, mongo.ErrNoDocuments) {
		return fmt.Errorf("clear pending agent without a workspace: %w", err)
	}
	return nil
}

// PendingAgents returns every message in the topic that still lists agents as
// replying. It is the authoritative answer an open pane polls for: rows change in
// place (a completion pulls an agent), and an incremental read of new rows alone
// would never show that.
func (s *Store) PendingAgents(ctx context.Context, topicID string) (map[string][]string, error) {
	cur, err := s.messages().Find(ctx, bson.D{
		{Key: "thread_id", Value: topicID},
		{Key: "pending_agents", Value: bson.D{{Key: "$exists", Value: true}, {Key: "$ne", Value: bson.A{}}}},
	}, options.Find().SetProjection(bson.D{{Key: "_id", Value: 1}, {Key: "pending_agents", Value: 1}}))
	if err != nil {
		return nil, fmt.Errorf("pending agents: %w", err)
	}
	defer func() { _ = cur.Close(ctx) }()
	var rows []struct {
		ID      string   `bson:"_id"`
		Pending []string `bson:"pending_agents"`
	}
	if err := cur.All(ctx, &rows); err != nil {
		return nil, fmt.Errorf("decode pending agents: %w", err)
	}
	out := make(map[string][]string, len(rows))
	for _, row := range rows {
		out[row.ID] = row.Pending
	}
	return out, nil
}

// SetMemberPaused pauses or resumes one member of a channel. The pause is a
// channel-level fact (the roster is the channel's), applied by id.
func (s *Store) SetMemberPaused(ctx context.Context, channelID, memberID string, paused bool) error {
	now := time.Now().UTC()
	update := bson.D{{Key: "$unset", Value: bson.D{{Key: "muted_at", Value: ""}}}}
	if paused {
		update = bson.D{{Key: "$set", Value: bson.D{{Key: "muted_at", Value: now}}}}
	}
	res, err := s.members().UpdateOne(ctx,
		bson.D{{Key: "channel_id", Value: channelID}, {Key: "member_kind", Value: "agent"}, {Key: "member_id", Value: memberID}},
		update)
	if err != nil {
		return fmt.Errorf("pause member: %w", err)
	}
	if res.MatchedCount == 0 {
		return ErrThreadNotFound
	}
	return nil
}
