package mcp

import (
	"encoding/json"
	"net/http"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/buildinfo"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/service"
)

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      any             `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	JSONRPC string    `json:"jsonrpc"`
	ID      any       `json:"id"`
	Result  any       `json:"result,omitempty"`
	Error   *rpcError `json:"error,omitempty"`
}

type rpcServer struct {
	svc *service.Service
}

// Handler answers the JSON-RPC surface on two paths: /mcp is the execution server,
// /mcp/authoring the editing one. The paths are registered exactly, because the
// root mux in cmd/nanobusiness mounts them as exact patterns too.
func Handler(svc *service.Service) http.Handler {
	s := &rpcServer{svc: svc}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /mcp", s.serveExecution)
	mux.HandleFunc("POST /mcp/authoring", s.serveAuthoring)
	mux.HandleFunc("POST /mcp/actions", s.serveActions)
	return mux
}

func (s *rpcServer) serveExecution(w http.ResponseWriter, r *http.Request) {
	s.serve(w, r, "execution")
}

func (s *rpcServer) serveAuthoring(w http.ResponseWriter, r *http.Request) {
	s.serve(w, r, "authoring")
}

func (s *rpcServer) serveActions(w http.ResponseWriter, r *http.Request) {
	s.serve(w, r, "actions")
}

func (s *rpcServer) serve(w http.ResponseWriter, r *http.Request, surface string) {
	var req rpcRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeRPC(w, rpcResponse{JSONRPC: "2.0", ID: nil, Error: &rpcError{Code: -32700, Message: "parse error"}})
		return
	}
	tools, serverName := Tools(), "nanobusiness"
	switch surface {
	case "authoring":
		tools, serverName = AuthoringTools(), "nanobusiness-authoring"
	case "actions":
		tools, serverName = ActionTools(), "nanobusiness-actions"
	}
	switch req.Method {
	case "initialize":
		writeRPC(w, rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{
			"protocolVersion": ProtocolVersion,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": serverName, "version": buildinfo.ID()},
		}})
	case "tools/list":
		writeRPC(w, rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{"tools": tools}})
	case "tools/call":
		// Only a tool call acts on someone's behalf, so only it needs the
		// identity; initialize and tools/list are how a client discovers the
		// surface (the admin probe has no agent header).
		if r.Header.Get("X-Nanowork-Agent-ID") == "" {
			http.Error(w, "missing agent identity", http.StatusUnauthorized)
			return
		}
		agent, org := identity(r)
		// An agent carries no tenant header. The owner is resolved on the server
		// side (portal), never taken from a tool argument.
		if r.Header.Get("X-Nanowork-Org-ID") == "" && s.svc != nil {
			if resolved, err := s.svc.OrgOfAgent(r.Context(), agent); err == nil {
				org = resolved
			}
		}
		switch surface {
		case "authoring":
			writeRPC(w, rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: s.callAuthoring(r.Context(), agent, org, req.Params)})
			return
		case "actions":
			actx := service.WithOperator(r.Context(), org)
			writeRPC(w, rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: s.callActions(actx, agent, org, req.Params)})
			return
		default:
			writeRPC(w, rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: s.callExecution(r.Context(), agent, org, req.Params)})
			return
		}
	default:
		writeRPC(w, rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32601, Message: "method not found"}})
	}
}

func writeRPC(w http.ResponseWriter, resp rpcResponse) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}
