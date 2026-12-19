package service

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

// Turn report events a BU task turn emits. Heartbeats are not deduplicated:
// every beat renews the lease.
const (
	TurnEventStarted   = "started"
	TurnEventEnded     = "ended"
	TurnEventFailed    = "failed"
	TurnEventHeartbeat = "heartbeat"
)

// TurnFailure carries why a turn failed. Category is one of nanoprotocol's
// TurnError* values; stopped is never reported.
type TurnFailure struct {
	Category string `json:"category"`
	Detail   string `json:"detail,omitempty"`
}

// TurnReport is the body the agent runtime posts to the internal turn-reports
// endpoint (design §3 C7).
type TurnReport struct {
	OrgID      string       `json:"org_id"`
	WorkflowID string       `json:"workflow_id"`
	TaskID     string       `json:"task_id"`
	AgentID    string       `json:"agent_id"`
	DispatchID string       `json:"dispatch_id"`
	TurnID     string       `json:"turn_id"`
	Event      string       `json:"event"`
	At         time.Time    `json:"at"`
	Failure    *TurnFailure `json:"failure,omitempty"`
}

// TurnReportResult is the answer the runtime receives: whether the report
// changed the task, and why not when it did not.
type TurnReportResult struct {
	Applied bool   `json:"applied"`
	Reason  string `json:"reason"`
}

// ReportTurn applies one runtime turn report. It is idempotent on
// (task_id, turn_id, event) for started/ended/failed; heartbeat renews every
// time and is never deduplicated.
func (s *Service) ReportTurn(ctx context.Context, rep TurnReport) (TurnReportResult, error) {
	if err := validateTurnReport(rep); err != nil {
		return TurnReportResult{}, fmt.Errorf("%w: %s", ErrBadBody, err)
	}
	t, ok := s.Store.LoadTask(rep.TaskID)
	if !ok {
		return TurnReportResult{Applied: false, Reason: "task_not_found"}, nil
	}
	wf, ok := s.Store.LoadWorkflow(t.WorkflowID)
	if !ok || wf.ID != rep.WorkflowID || wf.OrgID != rep.OrgID {
		return TurnReportResult{Applied: false, Reason: "workflow_mismatch"}, nil
	}
	agent := PrincipalAgent + strings.TrimPrefix(strings.TrimSpace(rep.AgentID), PrincipalAgent)
	if ok, reason := turnReportMatches(t, rep, agent); !ok {
		return TurnReportResult{Applied: false, Reason: reason}, nil
	}

	// Dedupe for the three lifecycle events rides the event ledger: the same
	// (task, turn, event) collides on the content hash and changes nothing.
	if rep.Event != TurnEventHeartbeat {
		// The event identity is (task, turn, event); the failure category is a
		// task field, so it must not ride in the content hash or a replayed
		// failure with a different detail would be treated as a new event.
		ev := store.Event{
			OrgID: wf.OrgID, WorkflowID: wf.ID, Type: "task.turn_" + rep.Event,
			Node: t.Key, Actor: agent,
			Dedupe: "turn:" + rep.TaskID + ":" + rep.TurnID + ":" + rep.Event,
		}
		got, created, err := s.Store.AppendEvent(ev)
		if err != nil {
			return TurnReportResult{}, err
		}
		if !created {
			return TurnReportResult{Applied: false, Reason: "duplicate"}, nil
		}
		if err := s.Store.MarkApplied(got.ID); err != nil {
			return TurnReportResult{}, err
		}
	}

	activity := rep.At.UTC()
	category := ""
	if rep.Failure != nil {
		category = rep.Failure.Category
	}
	var updateErr error
	// The event row was claimed before the compare-and-set, so a CAS conflict
	// with a concurrent human action must be retried against the fresh row:
	// returning conflict here would leave the dedupe row behind and the turn
	// report could never apply on a resend.
	for attempt := 0; attempt < 5; attempt++ {
		now := s.Now()
		if activity.IsZero() {
			activity = now
		}
		updateErr = s.Store.UpdateTask(t.ID, t.State, t.Seq, func(cur *store.Task) {
			at := now
			switch rep.Event {
			case TurnEventStarted:
				cur.LastTurnID = rep.TurnID
				stamp := activity
				cur.LastActivityAt = &stamp
				if cur.State == store.TaskInProgress {
					until := now.Add(s.workLease())
					cur.LeaseUntil = &until
				}
			case TurnEventEnded:
				stamp := activity
				cur.LastActivityAt = &stamp
				if cur.State == store.TaskInProgress {
					until := now.Add(s.workLease())
					cur.LeaseUntil = &until
				}
			case TurnEventHeartbeat:
				until := now.Add(s.workLease())
				cur.LeaseUntil = &until
				stamp := activity
				cur.LastActivityAt = &stamp
				cur.Stalled = false
			case TurnEventFailed:
				cur.State = store.TaskAwaitingHuman
				cur.AwaitingCause = store.AwaitTurnFailed
				cur.AwaitingBy = "engine"
				cur.AwaitingAt = &at
				cur.TurnFailureCategory = category
				cur.LeaseUntil = nil
				cur.Stalled = false
			}
			cur.UpdatedAt = now
		})
		if updateErr == nil {
			break
		}
		if updateErr != store.ErrConflict {
			return TurnReportResult{}, updateErr
		}
		fresh, ok := s.Store.LoadTask(t.ID)
		if !ok {
			return TurnReportResult{Applied: false, Reason: "task_not_found"}, nil
		}
		if ok, reason := turnReportMatches(fresh, rep, agent); !ok {
			return TurnReportResult{Applied: false, Reason: reason}, nil
		}
		t = fresh
	}
	if updateErr != nil {
		return TurnReportResult{Applied: false, Reason: "conflict"}, nil
	}
	if rep.Event == TurnEventFailed {
		if _, e := s.emit(ctx, wf.OrgID, wf, "task.awaiting_human", t.Key, "", store.AwaitTurnFailed, t.Assignee); e != nil {
			slog.Error("emit turn_failed awaiting_human", "task", t.ID, "error", e)
		}
		if e := s.refreshBlocked(ctx, wf); e != nil {
			slog.Error("refresh blocked after turn report", "workflow", wf.ID, "error", e)
		}
	}
	return TurnReportResult{Applied: true, Reason: ""}, nil
}

// turnReportMatches is the contract's applicability guard (C10): assignee and
// dispatch round first, then the state allowed for the event.
func turnReportMatches(t *store.Task, rep TurnReport, agent string) (bool, string) {
	if t.Assignee != agent {
		return false, "assignee_mismatch"
	}
	if t.DispatchID != rep.DispatchID {
		return false, "dispatch_mismatch"
	}
	switch rep.Event {
	case TurnEventHeartbeat:
		if t.State != store.TaskInProgress {
			return false, "state_mismatch"
		}
	case TurnEventStarted, TurnEventEnded, TurnEventFailed:
		if t.State != store.TaskAssigned && t.State != store.TaskInProgress {
			return false, "state_mismatch"
		}
	}
	return true, ""
}

func validateTurnReport(rep TurnReport) error {
	for name, value := range map[string]string{
		"org_id": rep.OrgID, "workflow_id": rep.WorkflowID, "task_id": rep.TaskID,
		"agent_id": rep.AgentID, "dispatch_id": rep.DispatchID, "turn_id": rep.TurnID,
	} {
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf("%s is required", name)
		}
	}
	switch rep.Event {
	case TurnEventStarted, TurnEventEnded, TurnEventHeartbeat:
	case TurnEventFailed:
		if rep.Failure == nil || strings.TrimSpace(rep.Failure.Category) == "" {
			return fmt.Errorf("failure.category is required for failed")
		}
	default:
		return fmt.Errorf("unknown event %q", rep.Event)
	}
	return nil
}
