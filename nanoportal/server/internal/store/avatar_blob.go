package store

import (
	"errors"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// AvatarBlob is one uploaded portrait, keyed by the sha256 of the 256 px PNG the
// service produces. Serving by content hash is what lets the response be
// immutable: a new picture is a new URL, and the old one can never be mistaken
// for it.
type AvatarBlob struct {
	ID        string    `bson:"_id"` // sha256 hex of PNG256
	PNG256    []byte    `bson:"png256"`
	PNG64     []byte    `bson:"png64"`
	Width     int       `bson:"width"`
	Height    int       `bson:"height"`
	CreatedAt time.Time `bson:"created_at"`
}

const avatarsCollection = "portal_avatars"

// PutAvatarBlob stores a processed portrait; identical bytes are one row.
func (s *Store) PutAvatarBlob(b AvatarBlob) error {
	ctx, cancel := opCtx()
	defer cancel()
	_, err := s.db.Collection(avatarsCollection).UpdateOne(ctx,
		bson.D{{Key: "_id", Value: b.ID}},
		bson.D{{Key: "$setOnInsert", Value: bson.D{
			{Key: "png256", Value: b.PNG256},
			{Key: "png64", Value: b.PNG64},
			{Key: "width", Value: b.Width},
			{Key: "height", Value: b.Height},
			{Key: "created_at", Value: time.Now().UTC()},
		}}},
		options.UpdateOne().SetUpsert(true))
	if err != nil {
		return fmt.Errorf("store avatar: %w", err)
	}
	return nil
}

// AvatarBlob reads one portrait; a missing row is (nil, nil), because a stale
// avatar URL should render as "no picture" rather than as a failure.
func (s *Store) AvatarBlob(id string, size int) (*AvatarBlob, error) {
	ctx, cancel := opCtx()
	defer cancel()
	var row struct {
		PNG256 []byte `bson:"png256"`
		PNG64  []byte `bson:"png64"`
		W      int    `bson:"width"`
		H      int    `bson:"height"`
	}
	err := s.db.Collection(avatarsCollection).FindOne(ctx, bson.D{{Key: "_id", Value: id}}).Decode(&row)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read avatar: %w", err)
	}
	out := &AvatarBlob{ID: id, Width: row.W, Height: row.H}
	if size == 64 {
		out.PNG256 = row.PNG64
	} else {
		out.PNG256 = row.PNG256
	}
	return out, nil
}

// AgentAvatarHashes lists every upload hash an agent currently points at.
func (s *Store) AgentAvatarHashes() ([]string, error) {
	ctx, cancel := opCtx()
	defer cancel()
	var vals []string
	if err := s.db.Collection(agentsCollection).Distinct(ctx, "avatar.hash",
		bson.D{{Key: "avatar.kind", Value: "upload"}}).Decode(&vals); err != nil {
		return nil, fmt.Errorf("list agent avatar hashes: %w", err)
	}
	out := make([]string, 0, len(vals))
	for _, v := range vals {
		if v != "" {
			out = append(out, v)
		}
	}
	return out, nil
}

// AvatarBlobCount is the number of stored portraits (for the sweep's report).
func (s *Store) AvatarBlobCount() (int64, error) {
	ctx, cancel := opCtx()
	defer cancel()
	n, err := s.db.Collection(avatarsCollection).CountDocuments(ctx, bson.D{})
	if err != nil {
		return 0, fmt.Errorf("count avatars: %w", err)
	}
	return n, nil
}

// DeleteAvatarBlobsExcept drops every portrait whose hash is not in keep. The
// sweep is explicit (an admin calls it), never on the write path: a hash may be
// shared by more than one identity, and deleting on every change would need a
// cross-service reference count to be safe.
func (s *Store) DeleteAvatarBlobsExcept(keep []string) (int64, error) {
	ctx, cancel := opCtx()
	defer cancel()
	res, err := s.db.Collection(avatarsCollection).DeleteMany(ctx,
		bson.D{{Key: "_id", Value: bson.D{{Key: "$nin", Value: keep}}}})
	if err != nil {
		return 0, fmt.Errorf("sweep avatars: %w", err)
	}
	return res.DeletedCount, nil
}
