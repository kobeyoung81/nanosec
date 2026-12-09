package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// fakeNanoauth validates Bearer tokens against a single known user.
func fakeNanoauth(t *testing.T, userID string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/v1/userinfo":
			if r.Header.Get("Authorization") == "Bearer good-token" {
				writeJSON(w, http.StatusOK, map[string]any{"sub": userID, "role": "user"})
				return
			}
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid token"})
		case "/auth/v1/oauth/wechat":
			writeJSON(w, http.StatusOK, map[string]any{
				"access_token": "good-token", "token_type": "Bearer", "expires_in": 3600,
				"user_id": userID, "role": "user", "tier": "free", "display_name": "WeChat User",
			})
		default:
			http.NotFound(w, r)
		}
	}))
}

func TestServerEndpoints_Unauthenticated(t *testing.T) {
	nanoauth := fakeNanoauth(t, "user-1")
	defer nanoauth.Close()

	handler := New(nil, nanoauth.URL)

	for _, path := range []string{
		"/api/miniapp/account",
		"/api/miniapp/subscription",
		"/api/miniapp/plans",
	} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s returned %d, want 401", path, rec.Code)
		}
	}
}

func TestServer_AuthedEndpoints(t *testing.T) {
	nanoauth := fakeNanoauth(t, "user-1")
	defer nanoauth.Close()

	handler := New(nil, nanoauth.URL)

	for _, path := range []string{
		"/api/miniapp/bootstrap",
		"/api/miniapp/account",
		"/api/miniapp/subscription",
		"/api/miniapp/plans",
		"/api/miniapp/bindings/current/runtime",
		"/api/miniapp/bindings/current/preferences",
	} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer good-token")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Errorf("%s returned %d, want 200", path, rec.Code)
		}
	}
}

func TestServer_WeChatLogin(t *testing.T) {
	nanoauth := fakeNanoauth(t, "user-1")
	defer nanoauth.Close()

	handler := New(nil, nanoauth.URL)
	req := httptest.NewRequest(http.MethodPost, "/api/auth/wechat/login",
		bytesReader([]byte(`{"code":"abc"}`)))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("login returned %d, want 200", rec.Code)
	}
	var body map[string]any
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body["access_token"] != "good-token" {
		t.Fatalf("access_token = %v", body["access_token"])
	}
}

func TestServer_OrderCreation(t *testing.T) {
	nanoauth := fakeNanoauth(t, "user-1")
	defer nanoauth.Close()

	handler := New(nil, nanoauth.URL)
	req := httptest.NewRequest(http.MethodPost, "/api/miniapp/orders",
		bytesReader([]byte(`{"plan_code":"pro_monthly"}`)))
	req.Header.Set("Authorization", "Bearer good-token")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("order returned %d, want 201", rec.Code)
	}
	var body map[string]any
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body["order_no"] == "" || body["prepay_id"] == "" {
		t.Fatalf("unexpected order response: %+v", body)
	}
}
