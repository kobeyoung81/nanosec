package server

// Scheduled tasks (定时任务): one platform-owned CRUD surface with three callers.
//
//   - the browser (user JWT): every task of the token's account;
//   - an agent acting on its own tasks (internal token + X-Nanowork-Agent-ID,
//     capability `cron`): only tasks whose agent_id is the caller;
//   - an agent managing the account (capability `cron_admin`): every task of the
//     caller's account, never another account's.
//
// The internal paths only accept the internal token. The shared authenticate
// middleware also accepts a browser JWT for any path, which is why every
// internal handler checks auth.InternalFromContext first: a browser token that
// guessed the path must be refused, not treated as an account caller.

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/kobeyoung81/nanosec/nanoworkspace/internal/auth"
	"github.com/kobeyoung81/nanosec/nanoworkspace/internal/cron"
)

// CronModeResolver is the portal read that answers which mode a task runs in
// when the task follows the agent's setting (C-08).
type CronModeResolver interface {
	ScheduledTaskMode(ctx context.Context, agentID string) (string, error)
}

// CronCapabilityReader asks the bus whether a built-in tool is effective for
// one agent (resolved with no type_id, i.e. the agent's default mode type).
type CronCapabilityReader interface {
	EffectiveBuiltinTools(ctx context.Context, userID, agentID string) (map[string]bool, error)
}

// SetCron attaches the scheduled-task repository and the two cross-module reads
// the agent-facing routes need. It also records the internal token (the
// conversation domain's setter does the same; either may run first).
func (s *Server) SetCron(repo cron.Repo, internalToken string, modes CronModeResolver, caps CronCapabilityReader) {
	s.cron = repo
	s.cronModes = modes
	s.cronCaps = caps
	if internalToken != "" {
		s.internalToken = internalToken
	}
}

// registerCronRoutes mounts the browser surface under one prefix (C-05).
func (s *Server) registerCronRoutes(mux *http.ServeMux, prefix string) {
	mux.HandleFunc("GET "+prefix+"/cron/tasks", s.handleBrowserCronList)
	mux.HandleFunc("POST "+prefix+"/cron/tasks", s.handleBrowserCronCreate)
	mux.HandleFunc("GET "+prefix+"/cron/tasks/{id}", s.handleBrowserCronGet)
	mux.HandleFunc("PUT "+prefix+"/cron/tasks/{id}", s.handleBrowserCronUpdate)
	mux.HandleFunc("DELETE "+prefix+"/cron/tasks/{id}", s.handleBrowserCronDelete)
	mux.HandleFunc("POST "+prefix+"/cron/tasks/{id}/enable", s.handleBrowserCronEnable)
	mux.HandleFunc("POST "+prefix+"/cron/tasks/{id}/disable", s.handleBrowserCronDisable)
}

// registerCronInternalRoutes mounts the two agent surfaces: self (capability
// `cron`) and account administration (capability `cron_admin`), both C-06/C-07.
func (s *Server) registerCronInternalRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /internal/v1/cron/tasks", s.cronInternal(false, s.handleCronList))
	mux.HandleFunc("POST /internal/v1/cron/tasks", s.cronInternal(false, s.handleCronCreate))
	mux.HandleFunc("GET /internal/v1/cron/tasks/{id}", s.cronInternal(false, s.handleCronGet))
	mux.HandleFunc("PUT /internal/v1/cron/tasks/{id}", s.cronInternal(false, s.handleCronUpdate))
	mux.HandleFunc("DELETE /internal/v1/cron/tasks/{id}", s.cronInternal(false, s.handleCronDelete))
	mux.HandleFunc("POST /internal/v1/cron/tasks/{id}/enable", s.cronInternal(false, s.handleCronEnable))
	mux.HandleFunc("POST /internal/v1/cron/tasks/{id}/disable", s.cronInternal(false, s.handleCronDisable))
	mux.HandleFunc("GET /internal/v1/cron/admin/tasks", s.cronInternal(true, s.handleCronList))
	mux.HandleFunc("POST /internal/v1/cron/admin/tasks", s.cronInternal(true, s.handleCronCreate))
	mux.HandleFunc("GET /internal/v1/cron/admin/tasks/{id}", s.cronInternal(true, s.handleCronGet))
	mux.HandleFunc("PUT /internal/v1/cron/admin/tasks/{id}", s.cronInternal(true, s.handleCronUpdate))
	mux.HandleFunc("DELETE /internal/v1/cron/admin/tasks/{id}", s.cronInternal(true, s.handleCronDelete))
	mux.HandleFunc("POST /internal/v1/cron/admin/tasks/{id}/enable", s.cronInternal(true, s.handleCronEnable))
	mux.HandleFunc("POST /internal/v1/cron/admin/tasks/{id}/disable", s.cronInternal(true, s.handleCronDisable))
}

// cronCaller is who a cron request acts for and on which tasks.
type cronCaller struct {
	userID  string
	agentID string // non-empty on the self surface: only this agent's tasks
	// channel is the channel a newly created task's conversation is created on.
	channel string
}

// cronInternal wraps one handler with the internal-only guard, agent
// resolution and capability check of C-06/C-07.
func (s *Server) cronInternal(admin bool, next func(http.ResponseWriter, *http.Request, cronCaller)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// A browser JWT reaches this handler too (authenticate accepts it for
		// every path); it is not an internal caller and must be refused before
		// anything else is read.
		if internal, _ := auth.InternalFromContext(r.Context()); !internal {
			writeCronError(w, http.StatusForbidden, cron.CodeForbidden, "this endpoint is for platform callers only")
			return
		}
		agentID := strings.TrimSpace(r.Header.Get("X-Nanowork-Agent-ID"))
		if agentID == "" {
			writeCronError(w, http.StatusForbidden, cron.CodeForbidden, "X-Nanowork-Agent-ID is required")
			return
		}
		if s.agents == nil || !s.agents.Enabled() {
			writeCronError(w, http.StatusServiceUnavailable, "cron_unavailable", "agent lookup is not configured")
			return
		}
		owner, found, err := s.agents.Owner(r.Context(), agentID)
		if err != nil {
			slog.Error("resolve cron caller owner", "agent_id", agentID, "error", err)
			writeCronError(w, http.StatusBadGateway, "agent_lookup_failed", "agent lookup failed")
			return
		}
		if !found {
			writeCronError(w, http.StatusForbidden, cron.CodeForbidden, "unknown agent")
			return
		}
		if s.cronCaps == nil {
			writeCronError(w, http.StatusServiceUnavailable, "cron_unavailable", "capability check is not configured")
			return
		}
		tools, err := s.cronCaps.EffectiveBuiltinTools(r.Context(), owner, agentID)
		if err != nil {
			slog.Warn("read agent capabilities for cron", "agent_id", agentID, "error", err)
			writeCronError(w, http.StatusServiceUnavailable, "cron_unavailable", "capability check failed")
			return
		}
		needed := "cron"
		if admin {
			needed = "cron_admin"
		}
		if !tools[needed] {
			writeCronError(w, http.StatusForbidden, cron.CodeForbidden, "the "+needed+" capability is not enabled for this agent")
			return
		}
		caller := cronCaller{userID: owner, channel: strings.TrimSpace(r.Header.Get("X-Nanowork-Channel"))}
		if caller.channel == "" {
			caller.channel = "web"
		}
		if !admin {
			caller.agentID = agentID
		}
		next(w, r, caller)
	}
}

// browserCaller resolves the account caller from the browser token.
func (s *Server) browserCaller(w http.ResponseWriter, r *http.Request) (cronCaller, bool) {
	identity, ok := auth.FromContext(r.Context())
	if !ok {
		writeCronError(w, http.StatusUnauthorized, "unauthorized", "unauthorized")
		return cronCaller{}, false
	}
	return cronCaller{userID: identity.UserID, channel: "web"}, true
}

func (s *Server) browserCron(fn func(http.ResponseWriter, *http.Request, cronCaller)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		caller, ok := s.browserCaller(w, r)
		if !ok {
			return
		}
		fn(w, r, caller)
	}
}

func (s *Server) handleBrowserCronList(w http.ResponseWriter, r *http.Request) {
	s.browserCron(s.handleCronList)(w, r)
}
func (s *Server) handleBrowserCronCreate(w http.ResponseWriter, r *http.Request) {
	s.browserCron(s.handleCronCreate)(w, r)
}
func (s *Server) handleBrowserCronGet(w http.ResponseWriter, r *http.Request) {
	s.browserCron(s.handleCronGet)(w, r)
}
func (s *Server) handleBrowserCronUpdate(w http.ResponseWriter, r *http.Request) {
	s.browserCron(s.handleCronUpdate)(w, r)
}
func (s *Server) handleBrowserCronDelete(w http.ResponseWriter, r *http.Request) {
	s.browserCron(s.handleCronDelete)(w, r)
}
func (s *Server) handleBrowserCronEnable(w http.ResponseWriter, r *http.Request) {
	s.browserCron(s.handleCronEnable)(w, r)
}
func (s *Server) handleBrowserCronDisable(w http.ResponseWriter, r *http.Request) {
	s.browserCron(s.handleCronDisable)(w, r)
}

func (s *Server) cronReady(w http.ResponseWriter) bool {
	if s.cron == nil {
		writeCronError(w, http.StatusServiceUnavailable, "cron_unavailable", "scheduled tasks are not configured")
		return false
	}
	return true
}

func writeCronError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{"code": code, "error": message, "params": map[string]any{}})
}

func writeCronFieldError(w http.ResponseWriter, err error) {
	var fe *cron.FieldError
	if errors.As(err, &fe) {
		status := http.StatusBadRequest
		switch fe.Code {
		case cron.CodeNotFound:
			status = http.StatusNotFound
		case cron.CodeForbidden:
			status = http.StatusForbidden
		}
		params := fe.Params
		if params == nil {
			params = map[string]any{}
		}
		writeJSON(w, status, map[string]any{"code": fe.Code, "error": fe.Message, "params": params})
		return
	}
	writeCronError(w, http.StatusInternalServerError, "internal_error", "internal error")
}

// cronWriteBody is the accepted create/update body. Pointer fields tell
// "absent" from "empty", and DisallowUnknownFields refuses anything not in the
// contract (C-05: unknown PUT fields are 400 bad_parameter).
type cronWriteBody struct {
	Name     *string        `json:"name"`
	Message  *string        `json:"message"`
	AgentID  *string        `json:"agent_id"`
	Schedule *cron.Schedule `json:"schedule"`
	Mode     *string        `json:"mode"`
	Enabled  *bool          `json:"enabled"`
}

func decodeCronBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<18))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		msg := "invalid request body"
		if err != io.EOF {
			msg = "invalid request body: " + err.Error()
		}
		writeCronError(w, http.StatusBadRequest, cron.CodeBadParameter, msg)
		return false
	}
	return true
}

// scheduleEqual reports whether an update actually changes the trigger rule.
// A six-field save sends the current schedule back unchanged; that must not be
// mistaken for a schedule edit (a fired one-shot stays editable, B1).
func scheduleEqual(a, b cron.Schedule) bool {
	if a.Kind != b.Kind || a.Expr != b.Expr || !int64PtrEqual(a.EveryMS, b.EveryMS) {
		return false
	}
	return int64PtrEqual(a.AtMS, b.AtMS)
}

func int64PtrEqual(a, b *int64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func (s *Server) handleCronList(w http.ResponseWriter, r *http.Request, caller cronCaller) {
	if !s.cronReady(w) {
		return
	}
	tasks, err := s.cron.List(r.Context(), caller.userID)
	if err != nil {
		slog.Error("list cron tasks", "user_id", caller.userID, "error", err)
		writeCronError(w, http.StatusInternalServerError, "internal_error", "internal error")
		return
	}
	out := make([]*cron.Task, 0, len(tasks))
	for _, t := range tasks {
		if caller.agentID != "" && t.AgentID != caller.agentID {
			continue
		}
		out = append(out, t)
	}
	writeJSON(w, http.StatusOK, map[string]any{"tasks": out})
}

// verifyAgent checks that agentID belongs to the caller's account.
func (s *Server) verifyAgent(r *http.Request, caller cronCaller, agentID string) (string, error) {
	if strings.TrimSpace(agentID) == "" {
		return "", &cron.FieldError{Code: cron.CodeAgentRequired, Message: "agent_id is required"}
	}
	if s.agents == nil || !s.agents.Enabled() {
		return "", &cron.FieldError{Code: cron.CodeAgentInvalid, Message: "agent lookup is not configured"}
	}
	owner, found, err := s.agents.Owner(r.Context(), agentID)
	if err != nil {
		slog.Error("resolve cron target agent", "agent_id", agentID, "error", err)
		return "", &cron.FieldError{Code: cron.CodeAgentInvalid, Message: "agent lookup failed"}
	}
	if !found || owner != caller.userID {
		return "", &cron.FieldError{Code: cron.CodeAgentInvalid, Message: "agent does not belong to this account"}
	}
	return agentID, nil
}

// isOwnTask reports whether a self-scoped caller may see the task at all.
func isOwnTask(caller cronCaller, task *cron.Task) bool {
	return caller.agentID == "" || task.AgentID == caller.agentID
}

func (s *Server) handleCronCreate(w http.ResponseWriter, r *http.Request, caller cronCaller) {
	if !s.cronReady(w) {
		return
	}
	var body cronWriteBody
	if !decodeCronBody(w, r, &body) {
		return
	}
	now := time.Now().UTC()
	task := &cron.Task{
		ID:        cron.NewTaskID(),
		UserID:    caller.userID,
		ChatID:    cron.NewTaskChatID(),
		Channel:   caller.channel,
		Mode:      cron.ModeFollow,
		Enabled:   true,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if body.Name != nil {
		task.Name = *body.Name
	}
	if body.Message != nil {
		task.Message = *body.Message
	}
	if body.Mode != nil {
		task.Mode = *body.Mode
	}
	if body.Enabled != nil {
		task.Enabled = *body.Enabled
	}
	if body.Schedule != nil {
		task.Schedule = *body.Schedule
	}
	if caller.agentID != "" {
		// The self surface creates only for the caller; any agent_id body field
		// is forced to the caller (C-06).
		task.AgentID = caller.agentID
	} else if body.AgentID != nil {
		task.AgentID = *body.AgentID
	}
	if strings.TrimSpace(task.AgentID) == "" {
		writeCronFieldError(w, &cron.FieldError{Code: cron.CodeAgentRequired, Message: "agent_id is required"})
		return
	}
	if _, err := s.verifyAgent(r, caller, task.AgentID); err != nil {
		writeCronFieldError(w, err)
		return
	}
	if err := cron.Validate(task, now); err != nil {
		writeCronFieldError(w, err)
		return
	}
	if task.Enabled {
		next, err := cron.ScheduleNext(task, now)
		if err != nil {
			writeCronFieldError(w, err)
			return
		}
		task.State.NextRunAtMS = next
	}
	if err := s.cron.Create(r.Context(), task); err != nil {
		slog.Error("create cron task", "error", err)
		writeCronError(w, http.StatusInternalServerError, "internal_error", "internal error")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"task": task})
}

func (s *Server) handleCronGet(w http.ResponseWriter, r *http.Request, caller cronCaller) {
	if !s.cronReady(w) {
		return
	}
	task, err := s.cron.Get(r.Context(), caller.userID, r.PathValue("id"))
	if err != nil {
		if errors.Is(err, cron.ErrNotFound) {
			writeCronFieldError(w, cron.ErrNotFound)
			return
		}
		slog.Error("get cron task", "error", err)
		writeCronError(w, http.StatusInternalServerError, "internal_error", "internal error")
		return
	}
	if !isOwnTask(caller, task) {
		writeCronFieldError(w, cron.ErrNotFound)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"task": task})
}

func (s *Server) handleCronUpdate(w http.ResponseWriter, r *http.Request, caller cronCaller) {
	if !s.cronReady(w) {
		return
	}
	var body cronWriteBody
	if !decodeCronBody(w, r, &body) {
		return
	}
	if body.Name == nil && body.Message == nil && body.AgentID == nil &&
		body.Schedule == nil && body.Mode == nil && body.Enabled == nil {
		writeCronError(w, http.StatusBadRequest, cron.CodeBadParameter, "at least one writable field is required")
		return
	}
	task, err := s.cron.Get(r.Context(), caller.userID, r.PathValue("id"))
	if err != nil {
		if errors.Is(err, cron.ErrNotFound) {
			writeCronFieldError(w, cron.ErrNotFound)
			return
		}
		slog.Error("get cron task for update", "error", err)
		writeCronError(w, http.StatusInternalServerError, "internal_error", "internal error")
		return
	}
	if !isOwnTask(caller, task) {
		writeCronFieldError(w, cron.ErrNotFound)
		return
	}
	now := time.Now().UTC()
	wasEnabled := task.Enabled
	touchedTiming := false
	if body.Name != nil {
		task.Name = *body.Name
	}
	if body.Message != nil {
		task.Message = *body.Message
	}
	if body.Mode != nil {
		task.Mode = *body.Mode
	}
	if body.Schedule != nil {
		if !scheduleEqual(task.Schedule, *body.Schedule) {
			task.Schedule = *body.Schedule
			touchedTiming = true
		}
	}
	if body.Enabled != nil {
		// Only an actual toggle re-checks the clock-dependent rules: a six-field
		// save of a fired one-shot task sends enabled:false unchanged, and it
		// must stay editable (C-05, AC-18).
		if *body.Enabled != wasEnabled {
			touchedTiming = true
		}
		task.Enabled = *body.Enabled
	}
	if body.AgentID != nil {
		if caller.agentID != "" {
			// The self surface cannot move a task to another agent.
			if *body.AgentID != caller.agentID {
				writeCronFieldError(w, &cron.FieldError{Code: cron.CodeAgentInvalid, Message: "an agent may only address tasks of its own"})
				return
			}
		} else {
			task.AgentID = *body.AgentID
		}
	}
	if _, err := s.verifyAgent(r, caller, task.AgentID); err != nil {
		writeCronFieldError(w, err)
		return
	}
	if err := cron.ValidateOnUpdate(task, now, touchedTiming); err != nil {
		writeCronFieldError(w, err)
		return
	}
	switch {
	case !task.Enabled:
		task.State.NextRunAtMS = nil
	case touchedTiming || !wasEnabled || task.State.NextRunAtMS == nil:
		next, err := cron.ScheduleNext(task, now)
		if err != nil {
			writeCronFieldError(w, err)
			return
		}
		task.State.NextRunAtMS = next
	}
	task.UpdatedAt = now
	if err := s.cron.Save(r.Context(), task); err != nil {
		if errors.Is(err, cron.ErrNotFound) {
			writeCronFieldError(w, cron.ErrNotFound)
			return
		}
		slog.Error("save cron task", "error", err)
		writeCronError(w, http.StatusInternalServerError, "internal_error", "internal error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"task": task})
}

func (s *Server) handleCronDelete(w http.ResponseWriter, r *http.Request, caller cronCaller) {
	if !s.cronReady(w) {
		return
	}
	task, err := s.cron.Get(r.Context(), caller.userID, r.PathValue("id"))
	if err != nil {
		if errors.Is(err, cron.ErrNotFound) {
			writeCronFieldError(w, cron.ErrNotFound)
			return
		}
		slog.Error("get cron task for delete", "error", err)
		writeCronError(w, http.StatusInternalServerError, "internal_error", "internal error")
		return
	}
	if !isOwnTask(caller, task) {
		writeCronFieldError(w, cron.ErrNotFound)
		return
	}
	deleted, err := s.cron.Delete(r.Context(), caller.userID, task.ID)
	if err != nil {
		slog.Error("delete cron task", "error", err)
		writeCronError(w, http.StatusInternalServerError, "internal_error", "internal error")
		return
	}
	if !deleted {
		writeCronFieldError(w, cron.ErrNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleCronEnable(w http.ResponseWriter, r *http.Request, caller cronCaller) {
	s.cronSetEnabled(w, r, caller, true)
}

func (s *Server) handleCronDisable(w http.ResponseWriter, r *http.Request, caller cronCaller) {
	s.cronSetEnabled(w, r, caller, false)
}

func (s *Server) cronSetEnabled(w http.ResponseWriter, r *http.Request, caller cronCaller, enabled bool) {
	if !s.cronReady(w) {
		return
	}
	task, err := s.cron.Get(r.Context(), caller.userID, r.PathValue("id"))
	if err != nil {
		if errors.Is(err, cron.ErrNotFound) {
			writeCronFieldError(w, cron.ErrNotFound)
			return
		}
		slog.Error("get cron task for toggle", "error", err)
		writeCronError(w, http.StatusInternalServerError, "internal_error", "internal error")
		return
	}
	if !isOwnTask(caller, task) {
		writeCronFieldError(w, cron.ErrNotFound)
		return
	}
	now := time.Now().UTC()
	task.Enabled = enabled
	if enabled && (task.State.NextRunAtMS == nil || *task.State.NextRunAtMS <= now.UnixMilli()) {
		// Re-enabling schedules the next trigger instead of firing at once on a
		// lapsed timestamp.
		next, err := cron.ScheduleNext(task, now)
		if err != nil {
			writeCronFieldError(w, err)
			return
		}
		task.State.NextRunAtMS = next
	}
	if !enabled {
		task.State.NextRunAtMS = nil
	}
	task.UpdatedAt = now
	if err := s.cron.Save(r.Context(), task); err != nil {
		slog.Error("save cron task toggle", "error", err)
		writeCronError(w, http.StatusInternalServerError, "internal_error", "internal error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"task": task})
}
