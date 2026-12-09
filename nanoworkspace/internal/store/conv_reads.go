package store

import (
	"context"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// The read position is per (person, topic), stored server-side so a second
// device sees the same unread dot. Only the sequence is kept: whether the topic
// has anything newer is a comparison, not a per-message state machine.
const readsCollection = "workspace_conv_reads"

// MarkRead records that userID has read the topic up to seq. It never moves
// backwards ($max), so an older tab reporting late cannot un-read messages.
func (s *Store) MarkRead(ctx context.Context, userID, topicID string, seq int64, now time.Time) error {
	if userID == "" || topicID == "" || seq <= 0 {
		return nil
	}
	_, err := s.reads().UpdateOne(ctx,
		bson.D{{Key: "user_id", Value: userID}, {Key: "topic_id", Value: topicID}},
		bson.D{
			{Key: "$max", Value: bson.D{{Key: "last_read_seq", Value: seq}}},
			{Key: "$set", Value: bson.D{{Key: "read_at", Value: now.UTC()}}},
		},
		options.UpdateOne().SetUpsert(true))
	if err != nil {
		return fmt.Errorf("mark read: %w", err)
	}
	return nil
}

// UnreadChannels reports which channels have at least one topic newer than the
// reader's mark. A channel's sidebar row shows its newest topic, but the unread
// dot must consider every topic in the channel — posting in topic A while topic
// B is newer must still raise the dot.
func (s *Store) UnreadChannels(ctx context.Context, userID string, channelIDs []string) (map[string]bool, error) {
	out := map[string]bool{}
	if userID == "" || len(channelIDs) == 0 {
		return out, nil
	}
	cur, err := s.threads().Find(ctx, bson.D{{Key: "channel_id", Value: bson.D{{Key: "$in", Value: channelIDs}}}},
		options.Find().SetProjection(bson.D{{Key: "_id", Value: 1}, {Key: "channel_id", Value: 1}, {Key: "next_seq", Value: 1}}))
	if err != nil {
		return out, fmt.Errorf("list topics for unread: %w", err)
	}
	defer func() { _ = cur.Close(ctx) }()
	var topics []struct {
		ID        string `bson:"_id"`
		ChannelID string `bson:"channel_id"`
		NextSeq   int64  `bson:"next_seq"`
	}
	if err := cur.All(ctx, &topics); err != nil {
		return out, fmt.Errorf("decode topics for unread: %w", err)
	}
	ids := make([]string, 0, len(topics))
	for _, topic := range topics {
		ids = append(ids, topic.ID)
	}
	reads, err := s.ReadPositions(ctx, userID, ids)
	if err != nil {
		return out, err
	}
	for _, topic := range topics {
		if topic.NextSeq > reads[topic.ID] {
			out[topic.ChannelID] = true
		}
	}
	return out, nil
}

// ReadPositions returns last_read_seq for the named topics in one query.
func (s *Store) ReadPositions(ctx context.Context, userID string, topicIDs []string) (map[string]int64, error) {
	out := map[string]int64{}
	if userID == "" || len(topicIDs) == 0 {
		return out, nil
	}
	cur, err := s.reads().Find(ctx, bson.D{
		{Key: "user_id", Value: userID},
		{Key: "topic_id", Value: bson.D{{Key: "$in", Value: topicIDs}}},
	})
	if err != nil {
		return out, fmt.Errorf("read positions: %w", err)
	}
	defer func() { _ = cur.Close(ctx) }()
	var rows []struct {
		TopicID string `bson:"topic_id"`
		LastSeq int64  `bson:"last_read_seq"`
	}
	if err := cur.All(ctx, &rows); err != nil {
		return out, fmt.Errorf("decode read positions: %w", err)
	}
	for _, row := range rows {
		out[row.TopicID] = row.LastSeq
	}
	return out, nil
}
