package api

import (
	"net/http"
	"strings"
)

// Route is one entry of the module's public surface. The table is the contract:
// the API test walks it, and the count is asserted below.
type Route struct {
	Method string
	Path   string
	Name   string
}

// Routes is the card's surface plus the four routes the library and the wizard
// need (templates, install, bindings read/write); the API test pins the count.
func Routes() []Route {
	return []Route{
		{"POST", "/api/v1/bu/import", "import"},
		{"GET", "/api/v1/bu/import/drafts/{id}", "draft.get"},
		{"PATCH", "/api/v1/bu/import/drafts/{id}", "draft.patch"},
		{"POST", "/api/v1/bu/import/drafts/{id}/bindings", "draft.bindings"},
		{"POST", "/api/v1/bu/import/drafts/{id}/trial", "draft.trial"},
		{"GET", "/api/v1/bu/business-units", "bu.list"},
		{"GET", "/api/v1/bu/business-units/{id}/export", "bu.export"},
		{"POST", "/api/v1/bu/business-units/validate", "bu.validate"},
		{"POST", "/api/v1/bu/business-units/{id}/{action}", "bu.action"},
		{"GET", "/api/v1/bu/specs", "specs.list"},
		{"GET", "/api/v1/bu/specs/{id}", "spec.get"},
		{"POST", "/api/v1/bu/specs/{id}/versions", "spec.version.put"},
		{"POST", "/api/v1/bu/business-units", "bu.create"},
		{"POST", "/api/v1/bu/business-units/{id}/upgrade", "bu.upgrade"},
		{"POST", "/api/v1/bu/business-units/{bu}/workflows/{id}/publish", "workflow.publish"},
		{"POST", "/api/v1/bu/workflows", "workflow.start"},
		{"GET", "/api/v1/bu/workflows", "workflow.definitions"},
		{"GET", "/api/v1/bu/tasks", "task.list"},
		{"GET", "/api/v1/bu/workflows/{id}", "workflow.get"},
		{"POST", "/api/v1/bu/workflows/{id}/cancel", "workflow.cancel"},
		{"POST", "/api/v1/bu/workflows/{id}/retry", "workflow.retry"},
		{"POST", "/api/v1/bu/workflows/{id}/evaluate", "workflow.evaluate"},
		{"GET", "/api/v1/bu/workflows/{id}/approvals", "workflow.approvals"},
		{"GET", "/api/v1/bu/events/wait", "events.wait"},
		{"POST", "/api/v1/bu/tasks/{id}/{action}", "task.action"},
		{"GET", "/api/v1/bu/tasks/{id}/assets/{asset}", "task.asset"},
		{"POST", "/api/v1/bu/assets/{id}/revisions", "asset.put"},
		{"GET", "/api/v1/bu/workflows/{id}/projections/{kind}", "projection"},
		{"GET", "/api/v1/bu/check-reports/{id}", "report.get"},
		{"POST", "/api/v1/bu/subscriptions", "subscription.create"},
		{"GET", "/api/v1/bu/inbox", "inbox"},
		{"GET", "/api/v1/bu/stats", "stats"},
		{"GET", "/api/v1/bu/runs", "runs"},
		{"GET", "/api/v1/bu/templates", "templates.list"},
		{"POST", "/api/v1/bu/templates/{id}/install", "templates.install"},
		{"GET", "/api/v1/bu/business-units/{id}/bindings", "bu.bindings.get"},
		{"PATCH", "/api/v1/bu/business-units/{id}", "bu.rename"},
		{"GET", "/api/v1/bu/business-units/{id}/asset-bindings", "bu.assetbindings.get"},
		{"PUT", "/api/v1/bu/business-units/{id}/asset-bindings", "bu.assetbindings.put"},
		{"DELETE", "/api/v1/bu/business-units/{bu}/asset-bindings/{asset}", "bu.assetbindings.delete"},
		{"POST", "/api/v1/bu/business-units/{id}/roles/{role}/rename", "bu.role.rename"},
		{"DELETE", "/api/v1/bu/business-units/{bu}/bindings", "bu.bindings.delete"},
		{"GET", "/api/v1/bu/business-units/{id}/draft", "bu.draft.get"},
		{"PUT", "/api/v1/bu/business-units/{id}/draft", "bu.draft.put"},
		{"GET", "/api/v1/bu/business-units/{id}/versions", "bu.versions"},
		{"GET", "/api/v1/bu/business-units/{id}/published", "bu.published"},
		{"GET", "/api/v1/bu/business-units/{id}/diff", "bu.diff"},
		{"POST", "/api/v1/bu/business-units/{bu}/bindings", "bu.bindings.set"},

		// The backlog's eighteen routes. Literal segments win over {id} by the
		// matchPath rule below, so /todos/stats and /todos/units are never read
		// as an id.
		{"GET", "/api/v1/bu/todos/units", "todo.units"},
		{"GET", "/api/v1/bu/todos", "todo.list"},
		{"POST", "/api/v1/bu/todos", "todo.create"},
		{"GET", "/api/v1/bu/todos/stats", "todo.stats"},
		{"GET", "/api/v1/bu/todos/by-number/{number}", "todo.by_number"},
		{"GET", "/api/v1/bu/todos/{id}", "todo.get"},
		{"PATCH", "/api/v1/bu/todos/{id}", "todo.edit"},
		{"DELETE", "/api/v1/bu/todos/{id}", "todo.delete"},
		{"GET", "/api/v1/bu/todos/{id}/history", "todo.history"},
		{"POST", "/api/v1/bu/todos/{id}/{action}", "todo.action"},
		{"GET", "/api/v1/bu/todo-members", "todo.members.list"},
		{"POST", "/api/v1/bu/todo-members", "todo.members.add"},
		{"DELETE", "/api/v1/bu/todo-members/{principal}", "todo.members.remove"},
		{"POST", "/api/v1/bu/todo-members/{principal}/triage", "todo.members.triage"},
		{"GET", "/api/v1/bu/todo-batches", "todo.batches.list"},
		{"POST", "/api/v1/bu/todo-batches", "todo.batches.create"},
		{"GET", "/api/v1/bu/todo-batches/{id}", "todo.batches.get"},
		{"POST", "/api/v1/bu/todo-batches/{id}/{action}", "todo.batches.action"},
	}
}

// StreamRoutes are the two SSE endpoints. They are separate because they have
// their own verifier (a ticket, not a JWT) and their own read timeout.
type StreamRoute struct {
	Method string
	Path   string
	Name   string
}

// Streams is the SSE surface (ticket + stream).
func Streams() []StreamRoute {
	return []StreamRoute{
		{"POST", "/api/v1/bu/stream-ticket", "stream.ticket"},
		{"GET", "/api/v1/bu/events/stream", "stream.events"},
	}
}

func (s *server) registerBusiness(mux *http.ServeMux) {
	live := map[string]http.HandlerFunc{
		"import":                  s.hImport,
		"draft.get":               s.hDraftGet,
		"draft.patch":             s.hDraftPatch,
		"draft.bindings":          s.hDraftBindings,
		"draft.trial":             s.hDraftTrial,
		"bu.list":                 s.hList,
		"bu.export":               s.hExport,
		"bu.validate":             s.hValidate,
		"bu.action":               s.hAction,
		"specs.list":              s.hSpecs,
		"spec.get":                s.hSpec,
		"spec.version.put":        s.hSpecVersion,
		"bu.create":               s.hCreateUnit,
		"bu.upgrade":              s.hUpgradeUnit,
		"workflow.publish":        s.hPublish,
		"workflow.start":          s.hStart,
		"workflow.definitions":    s.hDefinitions,
		"task.list":               s.hTasks,
		"bu.draft.get":            s.hBusinessDraftGet,
		"bu.draft.put":            s.hBusinessDraftPut,
		"bu.bindings.delete":      s.hBindingsDelete,
		"bu.rename":               s.hRenameUnit,
		"bu.assetbindings.get":    s.hAssetBindingsGet,
		"bu.assetbindings.put":    s.hAssetBindingsPut,
		"bu.assetbindings.delete": s.hAssetBindingsDelete,
		"bu.role.rename":          s.hRoleRename,
		"workflow.get":            s.hWorkflowGet,
		"workflow.cancel":         s.hWorkflowCancel,
		"workflow.retry":          s.hWorkflowRetry,
		"workflow.evaluate":       s.hWorkflowEvaluate,
		"workflow.approvals":      s.hWorkflowApprovals,
		"events.wait":             s.waitEvents,
		"task.action":             s.hTaskAction,
		"task.asset":              s.hTaskAsset,
		"asset.put":               s.hAssetPut,
		"projection":              s.hProjection,
		"report.get":              s.hReport,
		"subscription.create":     s.hSubscription,
		"inbox":                   s.hInbox,
		"stats":                   s.hStats,
		"runs":                    s.hRuns,
		"templates.list":          s.hTemplates,
		"templates.install":       s.hTemplateInstall,
		"bu.bindings.get":         s.hBindingsGet,
		"bu.bindings.set":         s.hBindingsSet,
		"bu.versions":             s.hVersions,
		"bu.published":            s.hPublished,
		"bu.diff":                 s.hDiff,
	}
	for _, rt := range Routes() {
		if todoRoutePath(rt.Path) {
			// The backlog registers three prefixes and dispatches on its own
			// table: /todos/{id}/history and /todos/by-number/{number} overlap
			// in shape, so the ServeMux's precedence rule would refuse them.
			continue
		}
		if h, ok := live[rt.Name]; ok {
			mux.HandleFunc(rt.Method+" "+rt.Path, h)
			continue
		}
		name := rt.Name
		mux.HandleFunc(rt.Method+" "+rt.Path, s.stub(name))
	}
	for _, rt := range Streams() {
		switch rt.Name {
		case "stream.ticket":
			mux.HandleFunc(rt.Method+" "+rt.Path, s.issueTicket)
		case "stream.events":
			mux.HandleFunc(rt.Method+" "+rt.Path, s.streamEvents)
		}
	}
}

// stub answers 501 with the settled error shape. A caller can tell "not built
// yet" (501) from "switched off" (503) and from "wrong method" (405).
func (s *server) stub(name string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.cfg.Enabled {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{
				"error": "business module is disabled", "code": "business_disabled",
			})
			return
		}
		writeJSON(w, http.StatusNotImplemented, map[string]any{
			"error": "not implemented yet", "code": "not_implemented",
			"route": name, "path": r.URL.Path,
		})
	}
}

// matchPath reports the most specific route whose pattern fits path. The
// method is a tie-breaker only: a request with the wrong method still needs the
// route name for its 405, and an exact path must beat a wildcard one
// (`/business-units/{id}/draft` must not be shadowed by
// `/business-units/{id}/{action}`).
func matchPath(path, method string) (Route, bool) {
	best := Route{}
	bestParams := 0
	found := false
	consider := func(rt Route) {
		if !patternMatches(rt.Path, path) {
			return
		}
		params := strings.Count(rt.Path, "{")
		better := !found
		if found {
			switch {
			case params < bestParams:
				better = true
			case params == bestParams && rt.Method == method && best.Method != method:
				better = true
			}
		}
		if better {
			best, bestParams, found = rt, params, true
		}
	}
	for _, rt := range Routes() {
		consider(rt)
	}
	for _, rt := range Streams() {
		consider(Route{Method: rt.Method, Path: rt.Path, Name: rt.Name})
	}
	return best, found
}

func patternMatches(pattern, path string) bool {
	ps := strings.Split(strings.Trim(pattern, "/"), "/")
	xs := strings.Split(strings.Trim(path, "/"), "/")
	if len(ps) != len(xs) {
		return false
	}
	for i := range ps {
		if strings.HasPrefix(ps[i], "{") {
			if xs[i] == "" {
				return false
			}
			continue
		}
		if ps[i] != xs[i] {
			return false
		}
	}
	return true
}

// todoRoutePrefixes are the three collections the backlog owns. They are
// dispatched by matchPath rather than registered one pattern at a time, because
// "GET /todos/{id}/history" and "GET /todos/by-number/{number}" overlap and
// neither is more specific than the other: the ServeMux would panic on the
// registration. matchPath already implements the most-specific-wins rule the
// rest of the surface relies on.
var todoRoutePrefixes = []string{
	"/api/v1/bu/todos",
	"/api/v1/bu/todo-members",
	"/api/v1/bu/todo-batches",
}

func todoRoutePath(path string) bool {
	for _, prefix := range todoRoutePrefixes {
		if path == prefix || strings.HasPrefix(path, prefix+"/") {
			return true
		}
	}
	return false
}

func (s *server) todoHandlers() map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		"todo.units":          s.hTodoUnits,
		"todo.list":           s.hTodoList,
		"todo.create":         s.hTodoCreate,
		"todo.get":            s.hTodoGet,
		"todo.edit":           s.hTodoEdit,
		"todo.delete":         s.hTodoDelete,
		"todo.action":         s.hTodoAction,
		"todo.by_number":      s.hTodoByNumber,
		"todo.history":        s.hTodoHistory,
		"todo.stats":          s.hTodoStats,
		"todo.members.list":   s.hTodoMembers,
		"todo.members.add":    s.hTodoMemberAdd,
		"todo.members.remove": s.hTodoMemberRemove,
		"todo.members.triage": s.hTodoMemberTriage,
		"todo.batches.list":   s.hTodoBatches,
		"todo.batches.create": s.hTodoBatchCreate,
		"todo.batches.get":    s.hTodoBatchGet,
		"todo.batches.action": s.hTodoBatchAction,
	}
}

// todoDispatch answers one backlog path from the shared table.
func (s *server) todoDispatch(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.Enabled {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"error": "business module is disabled", "code": "business_disabled",
		})
		return
	}
	rt, ok := matchPath(r.URL.Path, r.Method)
	if !ok {
		writeJSON(w, http.StatusNotImplemented, map[string]any{
			"error": "not implemented yet", "code": "not_implemented", "path": r.URL.Path,
		})
		return
	}
	if rt.Method != r.Method {
		w.Header().Set("Allow", rt.Method)
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{
			"error": "method not allowed", "code": "method_not_allowed", "allow": rt.Method,
		})
		return
	}
	if h, ok := s.todoHandlers()[rt.Name]; ok {
		h(w, r)
		return
	}
	writeJSON(w, http.StatusNotImplemented, map[string]any{"error": "not implemented yet", "code": "not_implemented"})
}
