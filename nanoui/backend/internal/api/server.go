// Package api implements the nanoui backend HTTP API.
package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/kobeyoung81/nanosec/nanoui/backend/internal/store"
)

// Server is the nanoui backend HTTP server.
type Server struct {
	store       *store.Store
	nanoauthURL string
	client      *http.Client
}

// New creates the API handler. nanoauthURL is used for WeChat login and token
// validation; requests are forwarded as-is.
func New(st *store.Store, nanoauthURL string) http.Handler {
	if nanoauthURL == "" {
		nanoauthURL = "http://localhost:8081"
	}
	s := &Server{
		store:       st,
		nanoauthURL: nanoauthURL,
		client:      &http.Client{Timeout: 10 * time.Second},
	}

	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/auth/wechat/login", s.handleWeChatLogin)
	mux.HandleFunc("GET /healthz", s.handleHealth)

	// Miniapp endpoints (require a valid nanoauth JWT).
	mux.Handle("GET /api/miniapp/bootstrap", s.authorize(http.HandlerFunc(s.handleBootstrap)))
	mux.Handle("GET /api/miniapp/account", s.authorize(http.HandlerFunc(s.handleAccount)))
	mux.Handle("GET /api/miniapp/subscription", s.authorize(http.HandlerFunc(s.handleSubscription)))
	mux.Handle("GET /api/miniapp/plans", s.authorize(http.HandlerFunc(s.handlePlans)))
	mux.Handle("POST /api/miniapp/orders", s.authorize(http.HandlerFunc(s.handleCreateOrder)))
	mux.Handle("GET /api/miniapp/bindings/current/runtime", s.authorize(http.HandlerFunc(s.handleCurrentRuntime)))
	mux.Handle("GET /api/miniapp/bindings/current/preferences", s.authorize(http.HandlerFunc(s.handlePreferences)))
	mux.Handle("PUT /api/miniapp/bindings/current/preferences", s.authorize(http.HandlerFunc(s.handlePreferences)))

	return withCORS(mux)
}

type ctxKey string

const userIDKey ctxKey = "nanoui-user-id"

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// authorize wraps a handler, resolving the caller from a nanoauth JWT via the
// nanoauth userinfo endpoint.
func (s *Server) authorize(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		userID, err := s.resolveUserID(r)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "unauthorized: "+err.Error())
			return
		}
		ctx := context.WithValue(r.Context(), userIDKey, userID)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (s *Server) resolveUserID(r *http.Request) (string, error) {
	token := bearerToken(r)
	if token == "" {
		return "", errNoToken
	}

	req, _ := http.NewRequest(http.MethodGet, s.nanoauthURL+"/auth/v1/userinfo", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := s.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", errInvalidToken
	}

	var body struct {
		Sub string `json:"sub"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return "", err
	}
	if body.Sub == "" {
		return "", errInvalidToken
	}
	return body.Sub, nil
}

// handleWeChatLogin forwards a WeChat login code to nanoauth and returns the
// token to the miniapp.
func (s *Server) handleWeChatLogin(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "read body")
		return
	}
	defer r.Body.Close()

	req, _ := http.NewRequest(http.MethodPost, s.nanoauthURL+"/auth/v1/oauth/wechat", bytesReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		writeError(w, http.StatusBadGateway, "nanoauth unavailable")
		return
	}
	defer resp.Body.Close()

	out, _ := io.ReadAll(resp.Body)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(resp.StatusCode)
	w.Write(out)
}

func (s *Server) handleBootstrap(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"product": "nanoui",
		"tabs":    []string{"home", "agent", "me"},
		"features": map[string]bool{
			"account_login":     true,
			"binding_runtime":   true,
			"wechat_pay":        true,
			"runtime_transfer":  true,
			"linked_identities": true,
			"agent_preferences": true,
		},
	})
}

func (s *Server) handleAccount(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value(userIDKey).(string)
	if s.store == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"account_id": userID, "display_name": "Demo User", "tier": "free", "status": "active",
			"bindings": []string{"miniprogram"},
		})
		return
	}
	acct, err := s.store.GetAccount(userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "load account")
		return
	}
	if acct == nil {
		writeJSON(w, http.StatusOK, map[string]any{"account_id": userID, "bindings": []string{}})
		return
	}
	writeJSON(w, http.StatusOK, acct)
}

func (s *Server) handleSubscription(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value(userIDKey).(string)
	if s.store == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"tier": "free", "status": "none", "auto_renew": false, "current_period_end": "",
		})
		return
	}
	order, err := s.store.GetLatestOrder(userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "load subscription")
		return
	}
	if order == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"tier": "free", "status": "none", "auto_renew": false, "current_period_end": "",
		})
		return
	}
	tier := "free"
	if order.Status == "paid" && order.PlanCode != "" {
		tier = order.PlanCode
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"tier":       tier,
		"status":     order.Status,
		"auto_renew": false,
		"order_no":   order.OrderNo,
	})
}

func (s *Server) handlePlans(w http.ResponseWriter, _ *http.Request) {
	if s.store == nil {
		writeJSON(w, http.StatusOK, []map[string]any{
			{"code": "pro_monthly", "name": "Pro Monthly", "tier": "pro", "price_cents": 3000, "currency": "CNY", "interval": "month"},
			{"code": "ultra_monthly", "name": "Ultra Monthly", "tier": "ultra", "price_cents": 8800, "currency": "CNY", "interval": "month"},
		})
		return
	}
	plans, err := s.store.ListPlans()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "load plans")
		return
	}
	writeJSON(w, http.StatusOK, plans)
}

func (s *Server) handleCreateOrder(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value(userIDKey).(string)
	var req struct {
		PlanCode string `json:"plan_code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.PlanCode == "" {
		writeError(w, http.StatusBadRequest, "plan_code is required")
		return
	}
	if s.store == nil {
		writeJSON(w, http.StatusCreated, map[string]any{
			"order_no": "WX-DEMO-" + req.PlanCode, "amount_cents": 3000, "currency": "CNY",
			"status": "pending", "prepay_id": "PREPAY-DEMO",
		})
		return
	}

	order, err := s.store.CreateOrder(userID, req.PlanCode)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	// WeChat Pay prepay is stubbed: the order is recorded and returned so the
	// miniapp can render a payment sheet.
	writeJSON(w, http.StatusCreated, map[string]any{
		"order_no":     order.OrderNo,
		"amount_cents": order.AmountCents,
		"currency":     order.Currency,
		"status":       order.Status,
		"prepay_id":    "PREPAY-" + order.OrderNo,
	})
}

func (s *Server) handleCurrentRuntime(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeJSON(w, http.StatusOK, map[string]any{"binding_type": "miniprogram", "status": "running"})
		return
	}
	userID := r.Context().Value(userIDKey).(string)
	bindingID, err := s.store.GetCurrentBinding(userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "load runtime")
		return
	}
	status := "none"
	if bindingID != 0 {
		status = "running"
	}
	writeJSON(w, http.StatusOK, map[string]any{"binding_type": "miniprogram", "status": status})
}

func (s *Server) handlePreferences(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		if r.Method == http.MethodPut {
			var values map[string]any
			if err := json.NewDecoder(r.Body).Decode(&values); err != nil {
				writeError(w, http.StatusBadRequest, "invalid json")
				return
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"model_preference": "balanced", "response_style": "concise",
			"language": "zh-CN", "web_tool_enabled": true, "tool_confirmation_mode": "smart",
		})
		return
	}

	userID := r.Context().Value(userIDKey).(string)
	bindingID, err := s.store.GetCurrentBinding(userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "load binding")
		return
	}
	agentID := r.URL.Query().Get("agent_id")
	if agentID == "" {
		agentID, err = s.store.FirstAgentID(userID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "load agent")
			return
		}
	}

	if r.Method == http.MethodPut {
		var values map[string]any
		if err := json.NewDecoder(r.Body).Decode(&values); err != nil {
			writeError(w, http.StatusBadRequest, "invalid json")
			return
		}
		if err := s.store.SetPreferences(bindingID, agentID, values); err != nil {
			writeError(w, http.StatusInternalServerError, "save preferences")
			return
		}
	}

	values, err := s.store.GetPreferences(bindingID, agentID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "load preferences")
		return
	}
	writeJSON(w, http.StatusOK, values)
}
