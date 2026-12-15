package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

// operatorKey marks a context that entered through the /mcp/actions surface.
// The human paths (HTTP and the two older MCP endpoints) never set it, so their
// authorization answers stay byte-for-byte the same.
type operatorKey struct{}

// WithOperator marks the context as coming from the action surface for orgID.
func WithOperator(ctx context.Context, orgID string) context.Context {
	return context.WithValue(ctx, operatorKey{}, orgID)
}

func operatorOrg(ctx context.Context) (string, bool) {
	org, ok := ctx.Value(operatorKey{}).(string)
	return org, ok
}

// isOperator reports whether the caller is an agent that came through the
// action surface for this organisation. A person, a different org, or a
// context without the mark is not an operator.
func (s *Service) isOperator(ctx context.Context, principal, orgID string) bool {
	org, ok := operatorOrg(ctx)
	if !ok || org == "" || org != orgID {
		return false
	}
	return IsAgent(principal)
}

// ActionRecordQuery filters the action log. Every field is optional except the
// org, which the repo always forces.
type ActionRecordQuery struct {
	ObjectType string `json:"object_type,omitempty"`
	ObjectID   string `json:"object_id,omitempty"`
	Action     string `json:"action,omitempty"`
	Result     string `json:"result,omitempty"`
	Limit      int    `json:"limit,omitempty"`
}

// actionRecordRepo is the action log's storage. Nil means no database; a unit
// test injects the in-memory implementation.
type actionRecordRepo interface {
	Insert(ctx context.Context, rec *store.ActionRecord) error
	List(ctx context.Context, orgID string, q ActionRecordQuery) ([]store.ActionRecord, int64, error)
}

func (s *Service) actionRecordsRepo() actionRecordRepo {
	if s.actionRecords != nil {
		return s.actionRecords
	}
	if s.DB == nil {
		return nil
	}
	s.actionRecords = &mongoActionRecordRepo{db: s.DB}
	return s.actionRecords
}

type mongoActionRecordRepo struct {
	db *mongo.Database
}

func (r *mongoActionRecordRepo) coll() *mongo.Collection { return r.db.Collection("bu_action_records") }

func (r *mongoActionRecordRepo) Insert(ctx context.Context, rec *store.ActionRecord) error {
	_, err := r.coll().InsertOne(ctx, rec)
	return err
}

func (r *mongoActionRecordRepo) List(ctx context.Context, orgID string, q ActionRecordQuery) ([]store.ActionRecord, int64, error) {
	limit := q.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	filter := bson.M{"org_id": orgID}
	if strings.TrimSpace(q.ObjectType) != "" {
		filter["object_type"] = strings.TrimSpace(q.ObjectType)
	}
	if strings.TrimSpace(q.ObjectID) != "" {
		filter["object_id"] = strings.TrimSpace(q.ObjectID)
	}
	if strings.TrimSpace(q.Action) != "" {
		filter["action"] = strings.TrimSpace(q.Action)
	}
	if strings.TrimSpace(q.Result) != "" {
		filter["result"] = strings.TrimSpace(q.Result)
	}
	total, err := r.coll().CountDocuments(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	cur, err := r.coll().Find(ctx, filter,
		options.Find().SetSort(bson.D{{Key: "at", Value: -1}, {Key: "_id", Value: 1}}).SetLimit(int64(limit)))
	if err != nil {
		return nil, 0, err
	}
	defer cur.Close(ctx)
	out := []store.ActionRecord{}
	for cur.Next(ctx) {
		var rec store.ActionRecord
		if err := cur.Decode(&rec); err == nil {
			out = append(out, rec)
		}
	}
	return out, total, cur.Err()
}

// SurfaceActionRecords is the read-only query tool of the action surface. It is
// not one of the seventeen actions, so it never writes a record.
func (s *Service) SurfaceActionRecords(ctx context.Context, agentID, orgID string, q ActionRecordQuery) ([]store.ActionRecord, int64, error) {
	repo := s.actionRecordsRepo()
	if repo == nil {
		return nil, 0, problem("storage_unavailable", "the action log has no storage", nil)
	}
	return repo.List(ctx, orgID, q)
}

// recordOutcome writes exactly one action record for a Surface* call. It runs as
// the method's deferred last step so success and every failure path are logged,
// and when the record cannot be written the successful action is reported as
// failed instead of silently losing its audit row.
func (s *Service) recordOutcome(ctx context.Context, rec *store.ActionRecord, actionErr error, detail map[string]any) error {
	rec.ID = newActionRecordID()
	rec.At = s.todoClock()
	if len(detail) > 0 {
		if rec.Detail == nil {
			rec.Detail = map[string]any{}
		}
		for k, v := range detail {
			if v != nil {
				rec.Detail[k] = v
			}
		}
		if len(rec.Detail) == 0 {
			rec.Detail = nil
		}
	}
	if actionErr != nil {
		rec.Result = "failure"
		rec.Code = failureCode(actionErr)
		rec.Reason = failureReason(actionErr, rec.Code)
	} else {
		rec.Result = "success"
		rec.Code = ""
		rec.Reason = strings.TrimSpace(rec.Reason)
	}
	repo := s.actionRecordsRepo()
	var err error
	if repo == nil {
		err = problem("storage_unavailable", "the action log has no storage", nil)
	} else {
		err = repo.Insert(ctx, rec)
	}
	if err != nil {
		slog.Warn("action record write failed", "action", rec.Action, "object", rec.ObjectID, "error", err)
		if actionErr == nil {
			return problem("storage_unavailable", "the action record could not be written", nil)
		}
	}
	return actionErr
}

func failureCode(err error) string {
	var tp *Problem
	if errors.As(err, &tp) {
		return tp.Code
	}
	switch {
	case errors.Is(err, ErrNotFound):
		return "not_found"
	case errors.Is(err, ErrForbidden):
		return "forbidden"
	case errors.Is(err, ErrConflict):
		return "conflict"
	case errors.Is(err, ErrRedispatchExhausted):
		return "redispatch_exhausted"
	case errors.Is(err, ErrNoAssignee):
		return "no_assignee"
	case errors.Is(err, ErrDispatchFailed):
		return "dispatch_failed"
	}
	return "error"
}

func failureReason(err error, code string) string {
	text := strings.TrimSpace(err.Error())
	if text == "" {
		return code
	}
	if strings.HasPrefix(text, code+": ") {
		return text
	}
	return code + ": " + text
}

func newActionRecordID() string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return newID("act")
	}
	return "act_" + hex.EncodeToString(b[:])
}

// seatOf is the one reader of a task's seat: the row's own override first, the
// definition's grant otherwise.
func seatOf(def *spec.Task, t *store.Task) string {
	if t != nil && strings.TrimSpace(t.Seat) != "" {
		return strings.TrimPrefix(strings.TrimSpace(t.Seat), "role:")
	}
	if def != nil {
		return strings.TrimPrefix(def.Grant, "role:")
	}
	return ""
}

// reworkCapOf is the one reader of a task's rework cap: the row's override
// first, the definition's declared cap otherwise.
func reworkCapOf(def *spec.Task, t *store.Task) (int, bool) {
	if t != nil && t.ReworkLimit != nil {
		return *t.ReworkLimit, true
	}
	if def != nil {
		return def.ReworkCap()
	}
	return 0, false
}

func reasonRequiredProblem() error {
	return problem("reason_required", "a reason is required", map[string]any{"field": "reason"})
}

func forbiddenOperator() error {
	return fmt.Errorf("%w: operator standing required", ErrForbidden)
}

func trimmedReason(reason string) string { return strings.TrimSpace(reason) }

func nowPtr(t time.Time) *time.Time { return &t }
