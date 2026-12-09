package service

import (
	"context"
	"errors"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

// EventsSince returns ledger rows strictly after the cursor, oldest first. The
// scope is the card's three shapes: org, bu:<id>, workflow:<id>.
func (s *Service) EventsSince(ctx context.Context, orgID, scope string, after time.Time, limit int) ([]store.Event, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	filter := bson.M{"org_id": orgID, "at": bson.M{"$gt": after}}
	switch {
	case strings.HasPrefix(scope, "workflow:"):
		filter["workflow_id"] = strings.TrimPrefix(scope, "workflow:")
	case strings.HasPrefix(scope, "bu:"):
		ids, err := s.workflowIDsOfBU(ctx, orgID, strings.TrimPrefix(scope, "bu:"))
		if err != nil {
			return nil, err
		}
		if len(ids) == 0 {
			return nil, nil
		}
		filter["workflow_id"] = bson.M{"$in": ids}
	}
	cur, err := s.DB.Collection("bu_events").Find(ctx, filter,
		options.Find().
			SetSort(bson.D{{Key: "at", Value: 1}, {Key: "_id", Value: 1}}).
			SetLimit(int64(limit)))
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	out := make([]store.Event, 0, limit)
	for cur.Next(ctx) {
		var ev store.Event
		if err := cur.Decode(&ev); err != nil {
			return nil, err
		}
		out = append(out, ev)
	}
	return out, cur.Err()
}

// EventsWait is the long-poll read: it answers at once when the ledger has
// anything after the cursor, and the handler holds the request otherwise. A
// request/response pair passes proxies that buffer a stream forever.
func (s *Service) EventsWait(ctx context.Context, orgID, scope, afterID string, limit int) ([]store.Event, string, error) {
	if afterID == "" {
		// A fresh caller only needs "from here on": hand back the newest id so the
		// next call has a cursor, and send no rows.
		var last struct {
			ID string `bson:"_id"`
		}
		_ = s.DB.Collection("bu_events").FindOne(ctx, bson.M{"org_id": orgID},
			options.FindOne().SetSort(bson.D{{Key: "at", Value: -1}})).Decode(&last)
		return nil, last.ID, nil
	}
	at, found := s.EventCursor(ctx, orgID, afterID)
	if !found {
		return nil, "", ErrCursorGone
	}
	evs, err := s.EventsSince(ctx, orgID, scope, at, limit)
	if err != nil {
		return nil, "", err
	}
	cursor := afterID
	if len(evs) > 0 {
		cursor = evs[len(evs)-1].ID
	}
	return evs, cursor, nil
}

// ErrCursorGone means the caller's cursor is outside the ledger.
var ErrCursorGone = errors.New("event cursor is not in the ledger")

// EventCursor resolves Last-Event-ID to the event's timestamp, which is what the
// stream uses as its read position. found=false means the cursor left the log.
func (s *Service) EventCursor(ctx context.Context, orgID, eventID string) (time.Time, bool) {
	var row struct {
		At time.Time `bson:"at"`
	}
	if eventID == "" {
		return time.Time{}, false
	}
	if err := s.DB.Collection("bu_events").FindOne(ctx,
		bson.M{"_id": eventID, "org_id": orgID}).Decode(&row); err != nil {
		return time.Time{}, false
	}
	return row.At, true
}

// workflowIDsOfBU is the join a bu-scoped stream needs: the ledger is keyed by
// workflow, the stream may be scoped to the unit.
func (s *Service) workflowIDsOfBU(ctx context.Context, orgID, buID string) ([]string, error) {
	cur, err := s.DB.Collection("bu_workflows").Find(ctx, bson.M{"org_id": orgID, "bu_id": buID},
		options.Find().SetProjection(bson.M{"_id": 1}))
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	var ids []string
	for cur.Next(ctx) {
		var row struct {
			ID string `bson:"_id"`
		}
		if err := cur.Decode(&row); err != nil {
			continue
		}
		ids = append(ids, row.ID)
	}
	return ids, cur.Err()
}
