package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/service"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
)

// writeServiceError maps the service's sentinels to the settled status codes.
// The codes matter more than the text: the UI switches on them.
func writeServiceError(w http.ResponseWriter, err error) {
	var gp *service.GateProblem
	if errors.As(err, &gp) {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
			"code": gp.Code, "error": gp.Text, "params": gp.Params,
		})
		return
	}
	var tp *service.Problem
	if errors.As(err, &tp) {
		writeJSON(w, todoStatusOf(tp.Code), map[string]any{
			"code": tp.Code, "error": tp.Text, "params": tp.Params,
		})
		return
	}
	switch {
	case errors.Is(err, service.ErrNotFound):
		writeJSON(w, http.StatusNotFound, map[string]any{"code": "not_found"})
	case errors.Is(err, service.ErrNotAcknowledged):
		writeJSON(w, http.StatusConflict, map[string]any{"code": "not_acknowledged", "error": err.Error()})
	case errors.Is(err, service.ErrRedispatchExhausted):
		writeJSON(w, http.StatusConflict, map[string]any{"code": "redispatch_exhausted", "error": err.Error()})
	case errors.Is(err, service.ErrNoAssignee):
		writeJSON(w, http.StatusConflict, map[string]any{"code": "no_assignee", "error": err.Error()})
	case errors.Is(err, service.ErrDispatchFailed):
		writeJSON(w, http.StatusBadGateway, map[string]any{"code": "dispatch_failed", "error": err.Error()})
	case errors.Is(err, service.ErrForbidden):
		writeJSON(w, http.StatusForbidden, map[string]any{"code": "not_yours"})
	case errors.Is(err, service.ErrConflict):
		writeJSON(w, http.StatusConflict, map[string]any{"code": "conflict", "error": err.Error()})
	case errors.Is(err, service.ErrNotActive):
		writeJSON(w, http.StatusConflict, map[string]any{"code": "bu_not_active", "error": err.Error()})
	case errors.Is(err, service.ErrNotPublished):
		writeJSON(w, http.StatusConflict, map[string]any{"code": "workflow_not_published", "error": err.Error()})
	case errors.Is(err, service.ErrBadOutcome):
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"code": "bad_outcome", "error": err.Error()})
	case errors.Is(err, service.ErrMissingWrite):
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"code": "outputs_missing", "error": err.Error()})
	case errors.Is(err, service.ErrReadOnly):
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"code": "read_only_locator", "error": err.Error()})
	case errors.Is(err, service.ErrBadBody):
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "bad_request", "error": err.Error()})
	case errors.Is(err, service.ErrBadParameter):
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "bad_parameter", "error": err.Error()})
	case errors.Is(err, service.ErrBlocked):
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"code": "check_failed", "error": err.Error()})
	case errors.Is(err, service.ErrSchemaInvalid):
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"code": "schema_invalid", "error": err.Error()})
	case errors.Is(err, service.ErrBindingsMissing):
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"code": "bindings_missing", "error": err.Error()})
	case errors.Is(err, service.ErrBindingMissing):
		writeJSON(w, http.StatusConflict, map[string]any{"code": "bindings_missing", "error": err.Error()})
	case errors.Is(err, service.ErrBindingInvalid):
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"code": "binding_invalid", "error": err.Error()})
	case errors.Is(err, service.ErrBindingScope):
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"code": "binding_scope", "error": err.Error()})
	case errors.Is(err, service.ErrWriteTargetMismatch):
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"code": "write_target_mismatch", "error": err.Error()})
	case errors.Is(err, service.ErrContentTooLarge):
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{"code": "asset_content_too_large", "error": err.Error()})
	case errors.Is(err, service.ErrAgentRequired):
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"code": "agent_required", "error": err.Error()})
	case errors.Is(err, service.ErrBindingKind):
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"code": "binding_kind_mismatch", "error": err.Error()})
	case errors.Is(err, service.ErrStaleDraft):
		writeJSON(w, http.StatusConflict, map[string]any{"code": "stale_draft", "error": err.Error()})
	case errors.Is(err, service.ErrInstanceRunning):
		writeJSON(w, http.StatusConflict, map[string]any{"code": "instance_running", "error": err.Error()})
	default:
		writeJSON(w, http.StatusInternalServerError, map[string]any{"code": "internal", "error": err.Error()})
	}
}

func segments(path, prefix string) []string {
	return strings.Split(strings.Trim(strings.TrimPrefix(path, prefix), "/"), "/")
}

func decodeBody(r *http.Request, into any) error {
	if r.Body == nil {
		return service.ErrBadBody
	}
	defer r.Body.Close()
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(into); err != nil {
		return service.ErrBadBody
	}
	return nil
}

func (s *server) hDraftGet(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	seg := segments(r.URL.Path, "/api/v1/bu/import/drafts/")
	if len(seg) != 1 || seg[0] == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "bad_path"})
		return
	}
	d, err := s.svc.DraftGet(r.Context(), org, seg[0])
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (s *server) hDraftPatch(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	seg := segments(r.URL.Path, "/api/v1/bu/import/drafts/")
	if len(seg) != 1 || seg[0] == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "bad_path"})
		return
	}
	var body map[string]any
	if err := decodeBody(r, &body); err != nil {
		writeServiceError(w, err)
		return
	}
	d, err := s.svc.DraftPatch(r.Context(), org, seg[0], body)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (s *server) hDraftBindings(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	seg := segments(r.URL.Path, "/api/v1/bu/import/drafts/")
	// /import/drafts/{id}/bindings
	if len(seg) != 2 || seg[0] == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "bad_path"})
		return
	}
	var body struct {
		Bindings []map[string]string `json:"bindings"`
	}
	if err := decodeBody(r, &body); err != nil {
		writeServiceError(w, err)
		return
	}
	n, err := s.svc.DraftBindings(r.Context(), org, seg[0], body.Bindings)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"stored": n, "draft_id": seg[0]})
}

func (s *server) hDraftTrial(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	seg := segments(r.URL.Path, "/api/v1/bu/import/drafts/")
	if len(seg) != 2 || seg[0] == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "bad_path"})
		return
	}
	rows, err := s.svc.DraftTrial(r.Context(), org, seg[0])
	if err != nil {
		writeServiceError(w, err)
		return
	}
	okAll := len(rows) > 0
	for _, row := range rows {
		if v, _ := row["ok"].(bool); !v {
			okAll = false
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"workflows": rows, "ok": okAll})
}

func (s *server) hPublish(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	// /business-units/{bu}/workflows/{id}/publish
	seg := segments(r.URL.Path, "/api/v1/bu/business-units/")
	if len(seg) != 4 || seg[1] != "workflows" || seg[3] != "publish" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "bad_path"})
		return
	}
	version, err := s.svc.Publish(r.Context(), org, seg[0], seg[2], org)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, version)
}

func (s *server) hStart(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	var body struct {
		BUID           string                       `json:"bu_id"`
		WorkflowID     string                       `json:"workflow_id"`
		Parameters     map[string]any               `json:"parameters"`
		Bindings       map[string]spec.AssetBinding `json:"bindings"`
		IdempotencyKey string                       `json:"idempotency_key"`
	}
	if err := decodeBody(r, &body); err != nil {
		writeServiceError(w, err)
		return
	}
	if body.BUID == "" || body.WorkflowID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "missing_ids"})
		return
	}
	res, err := s.svc.Start(r.Context(), org, body.BUID, body.WorkflowID, org, body.Parameters, body.Bindings, body.IdempotencyKey)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

func (s *server) hPublished(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	// /business-units/{id}/published
	seg := segments(r.URL.Path, "/api/v1/bu/business-units/")
	if len(seg) != 2 || seg[1] != "published" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "bad_path"})
		return
	}
	rows, err := s.svc.PublishedWorkflows(r.Context(), org, seg[0])
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"workflows": rows})
}

func (s *server) hWorkflowCancel(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	id, ok := workflowIDFrom(r, "cancel")
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "bad_path"})
		return
	}
	res, err := s.svc.CancelWorkflow(r.Context(), org, id, org)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *server) hWorkflowApprovals(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	id, ok := workflowIDFrom(r, "approvals")
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "bad_path"})
		return
	}
	rows, err := s.svc.Approvals(r.Context(), org, id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"approvals": rows})
}

func (s *server) hWorkflowEvaluate(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	id, ok := workflowIDFrom(r, "evaluate")
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "bad_path"})
		return
	}
	res, err := s.svc.Reevaluate(r.Context(), org, id, org)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *server) hWorkflowRetry(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	id, ok := workflowIDFrom(r, "retry")
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "bad_path"})
		return
	}
	var body struct {
		IdempotencyKey string `json:"idempotency_key"`
	}
	// A retry without a body is the common case; only a malformed one is an
	// error, and an empty body is not malformed.
	_ = decodeBody(r, &body)
	res, err := s.svc.RetryWorkflow(r.Context(), org, id, org, body.IdempotencyKey)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

// workflowIDFrom reads /api/v1/bu/workflows/{id}/{action}.
func workflowIDFrom(r *http.Request, action string) (string, bool) {
	seg := segments(r.URL.Path, "/api/v1/bu/workflows/")
	if len(seg) != 2 || seg[1] != action || seg[0] == "" {
		return "", false
	}
	return seg[0], true
}

func (s *server) hWorkflowGet(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	seg := segments(r.URL.Path, "/api/v1/bu/workflows/")
	if len(seg) != 1 || seg[0] == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "bad_path"})
		return
	}
	res, err := s.svc.Instance(r.Context(), org, seg[0])
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *server) hTaskAction(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	// /tasks/{id}/{action}
	seg := segments(r.URL.Path, "/api/v1/bu/tasks/")
	if len(seg) != 2 || seg[0] == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "bad_path"})
		return
	}
	taskID, action := seg[0], seg[1]
	body := struct {
		Outcome        string   `json:"outcome"`
		Assets         []string `json:"assets"`
		Comment        string   `json:"comment"`
		Reason         string   `json:"reason"`
		IdempotencyKey string   `json:"idempotency_key"`
	}{}
	if r.Body != nil && r.ContentLength != 0 {
		if err := decodeBody(r, &body); err != nil {
			writeServiceError(w, err)
			return
		}
	}
	var (
		res any
		err error
	)
	switch action {
	case "ack":
		res, err = s.svc.Ack(r.Context(), org, taskID, org)
	case "submit":
		res, err = s.svc.SubmitTask(r.Context(), org, taskID, org, body.Outcome, body.Assets, body.Comment, body.IdempotencyKey)
	case "get":
		res, err = s.svc.TaskDetail(r.Context(), org, taskID)
	case "redispatch":
		res, err = s.svc.Redispatch(r.Context(), org, taskID, org)
	default:
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "bad_action"})
		return
	}
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// assetReader is the one read the task-asset route performs. The route is a thin
// wrapper so a test can pin its answer (revision, media type, access shape)
// without a database.
type assetReader func(ctx context.Context, orgID, taskID, asset string) (*service.AssetContent, error)

// hTaskAsset answers one asset of one task: where the revision lives and what a
// caller can act on. It never judges the content — the label belongs to the
// reader that knows what the asset means.
func (s *server) hTaskAsset(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	s.taskAsset(w, r, org)
}

// taskAsset is the handler below the identity check: the path it answers, and
// the service call behind it.
func (s *server) taskAsset(w http.ResponseWriter, r *http.Request, org string) {
	taskID, asset, ok := taskAssetPath(r.URL.Path)
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "bad_path"})
		return
	}
	s.writeTaskAsset(w, r, org, taskID, asset)
}

// taskAssetPath splits /tasks/{id}/assets/{asset}.
func taskAssetPath(path string) (taskID, asset string, ok bool) {
	seg := segments(path, "/api/v1/bu/tasks/")
	if len(seg) != 3 || seg[1] != "assets" || seg[0] == "" || seg[2] == "" {
		return "", "", false
	}
	return seg[0], seg[2], true
}

func (s *server) writeTaskAsset(w http.ResponseWriter, r *http.Request, org, taskID, asset string) {
	if s.readAsset == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"code": "storage_unavailable"})
		return
	}
	view, err := s.readAsset(r.Context(), org, taskID, asset)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Asset     string         `json:"asset"`
		Revision  int            `json:"revision"`
		MediaType string         `json:"media_type,omitempty"`
		Access    map[string]any `json:"access"`
	}{view.Asset, view.Revision, view.MediaType, view.Access})
}

func (s *server) hAssetPut(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	// /assets/{id}/revisions
	seg := segments(r.URL.Path, "/api/v1/bu/assets/")
	if len(seg) != 2 || seg[0] == "" || seg[1] != "revisions" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "bad_path"})
		return
	}
	var body struct {
		TaskID    string        `json:"task_id"`
		Text      string        `json:"text"`
		MediaType string        `json:"media_type"`
		Locator   *spec.Locator `json:"locator"`
	}
	if err := decodeBody(r, &body); err != nil {
		writeServiceError(w, err)
		return
	}
	res, err := s.svc.PutAsset(r.Context(), org, body.TaskID, seg[0], body.Text, body.Locator, body.MediaType, org)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

func (s *server) hProjection(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	// /workflows/{id}/projections/{kind}
	seg := segments(r.URL.Path, "/api/v1/bu/workflows/")
	if len(seg) != 3 || seg[1] != "projections" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "bad_path"})
		return
	}
	switch seg[2] {
	case "evidence":
		ev, err := s.svc.Evidence(r.Context(), org, seg[0])
		if err != nil {
			writeServiceError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, ev)
	case "control", "data":
		inst, err := s.svc.Instance(r.Context(), org, seg[0])
		if err != nil {
			writeServiceError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"kind": seg[2], "workflow": inst.Workflow, "tasks": inst.Tasks,
			"version_id": inst.Workflow.VersionID,
		})
	default:
		writeJSON(w, http.StatusNotFound, map[string]any{"code": "unknown_projection"})
	}
}

func (s *server) hReport(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	seg := segments(r.URL.Path, "/api/v1/bu/check-reports/")
	if len(seg) != 1 || seg[0] == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"code": "bad_path"})
		return
	}
	rep, err := s.svc.Report(r.Context(), org, seg[0])
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

func (s *server) hSubscription(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	var body struct {
		EventType string `json:"event_type"`
		Target    string `json:"target"`
	}
	if err := decodeBody(r, &body); err != nil {
		writeServiceError(w, err)
		return
	}
	id, err := s.svc.Subscribe(r.Context(), org, body.EventType, body.Target)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": id})
}

func (s *server) hInbox(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	rows, err := s.svc.Inbox(r.Context(), org, r.URL.Query().Get("bu_id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tasks": rows})
}

func (s *server) hRuns(w http.ResponseWriter, r *http.Request) {
	org, ok := s.requireUser(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	state := q.Get("state")
	if state == "" && q.Get("running") == "1" {
		// Older callers asked for the running-only list with a flag.
		state = "running"
	}
	limit, _ := strconv.Atoi(q.Get("limit"))
	skip, _ := strconv.Atoi(q.Get("skip"))
	page, err := s.svc.Runs(r.Context(), service.RunsQuery{
		OrgID: org, BUID: q.Get("bu_id"), State: state, Q: q.Get("q"),
		Limit: limit, Skip: skip,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"runs": page.Rows, "total": page.Total,
		"counts": map[string]int64{"running": page.Running, "completed": page.Completed, "cancelled": page.Cancelled},
	})
}
