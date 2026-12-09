package store

import (
	"errors"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// ErrAgentPinInvalid reports a pin request that names something the caller does
// not own, or names it twice. Nothing is written when it is returned.
var ErrAgentPinInvalid = errors.New("pins must name only the caller's own objects, once each")

const agentPinsCollection = "portal_agent_pins"

// AgentPin is one pinned object: an agent or a channel. Kind is what tells the
// sidebar which row to draw; the list itself is ordered by the user.
type AgentPin struct {
	Kind string `bson:"kind" json:"kind"`
	ID   string `bson:"id" json:"id"`
}

// ListAgentPins returns the caller's pinned objects in display order.
//
// Pins are a per-user list rather than a flag on the agent row: the agent row is
// shared by every device, and the sidebar asks for the pinned order on every
// load. An account that never pinned anything has no document and gets an empty
// list, not an error.
//
// Rows written before channels could be pinned hold bare agent ids. They are
// read as {kind:"agent", id:<that id>}; nothing has to be migrated, and the next
// write stores the object form.
func (s *Store) ListAgentPins(userID string) ([]AgentPin, error) {
	ctx, cancel := opCtx()
	defer cancel()

	var doc struct {
		Items []any `bson:"items"`
	}
	err := s.db.Collection(agentPinsCollection).
		FindOne(ctx, bson.D{{Key: "_id", Value: userID}}).
		Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return []AgentPin{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("list agent pins: %w", err)
	}
	out := make([]AgentPin, 0, len(doc.Items))
	for _, raw := range doc.Items {
		switch item := raw.(type) {
		case string:
			if item != "" {
				out = append(out, AgentPin{Kind: "agent", ID: item})
			}
		case bson.D:
			pin := AgentPin{}
			for _, e := range item {
				switch e.Key {
				case "kind":
					pin.Kind, _ = e.Value.(string)
				case "id":
					pin.ID, _ = e.Value.(string)
				}
			}
			if pin.ID != "" {
				if pin.Kind == "" {
					pin.Kind = "agent"
				}
				out = append(out, pin)
			}
		case bson.M:
			pin := AgentPin{Kind: "agent"}
			if k, ok := item["kind"].(string); ok && k != "" {
				pin.Kind = k
			}
			if id, ok := item["id"].(string); ok {
				pin.ID = id
			}
			if pin.ID != "" {
				out = append(out, pin)
			}
		}
	}
	return out, nil
}

// SetAgentPins replaces the pinned list.
//
// An agent id must be a live agent of the caller. A channel id is checked for
// shape only: threads live in the bus, and the sidebar already drops an id it
// cannot resolve, so a stale channel pin costs a missing row rather than a
// request. A repeated {kind,id} would make the list's length disagree with what
// the user sees. An empty list deletes the document instead of storing an empty
// one, so "never pinned" and "unpinned everything" look the same to every reader.
func (s *Store) SetAgentPins(userID string, pins []AgentPin) error {
	ctx, cancel := opCtx()
	defer cancel()

	owned, err := s.ownedAgentIDs(ctx, userID)
	if err != nil {
		return err
	}
	seen := make(map[string]bool, len(pins))
	clean := make([]AgentPin, 0, len(pins))
	for _, pin := range pins {
		if pin.ID == "" {
			return fmt.Errorf("%w: an empty id", ErrAgentPinInvalid)
		}
		switch pin.Kind {
		case "agent":
			if !owned[pin.ID] {
				return fmt.Errorf("%w: unknown agent %q", ErrAgentPinInvalid, pin.ID)
			}
		case "channel":
			// shape only; see the note above.
		default:
			return fmt.Errorf("%w: unknown kind %q", ErrAgentPinInvalid, pin.Kind)
		}
		key := pin.Kind + "\x00" + pin.ID
		if seen[key] {
			return fmt.Errorf("%w: repeated %s %q", ErrAgentPinInvalid, pin.Kind, pin.ID)
		}
		seen[key] = true
		clean = append(clean, pin)
	}

	coll := s.db.Collection(agentPinsCollection)
	if len(clean) == 0 {
		if _, err := coll.DeleteOne(ctx, bson.D{{Key: "_id", Value: userID}}); err != nil {
			return fmt.Errorf("clear agent pins: %w", err)
		}
		return nil
	}
	if _, err := coll.UpdateOne(ctx,
		bson.D{{Key: "_id", Value: userID}},
		bson.D{{Key: "$set", Value: bson.D{
			{Key: "items", Value: clean},
			{Key: "updated_at", Value: time.Now().UTC()},
		}}},
		options.UpdateOne().SetUpsert(true),
	); err != nil {
		return fmt.Errorf("set agent pins: %w", err)
	}
	return nil
}
