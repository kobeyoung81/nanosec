package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/kobeyoung81/nanosec/nanoprovisioner/internal/store"
)

// purgeStore opens a throwaway database: the route's job is the queue row, and
// only a real one proves the handler reached it. Without a URI the test skips —
// the verification run always sets it, and a skip there is a failure of the
// check, not of the code.
func purgeStore(t *testing.T) *store.Store {
	t.Helper()
	uri := os.Getenv("NANOSEC_PROVISIONER_TEST_URI")
	if uri == "" {
		uri = os.Getenv("NANOSEC_ADMIN_TEST_URI")
	}
	if uri == "" {
		t.Skip("NANOSEC_PROVISIONER_TEST_URI / NANOSEC_ADMIN_TEST_URI not set")
	}
	u, err := url.Parse(uri)
	if err != nil {
		t.Fatalf("parse uri: %v", err)
	}
	var b [6]byte
	_, _ = rand.Read(b[:])
	u.Path = "/provisioner_server_test_" + hex.EncodeToString(b[:])

	st, err := store.Open(u.String())
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() {
		_ = st.DB().Drop(context.Background())
		_ = st.Close()
	})
	return st
}

// The purge route is the one an operator calls to reclaim an account: it must
// reach the queue with the purge flag set, and report a missing row as 404
// rather than as success.
func TestPurgeRouteMarksTheRowAndReportsMissingOnes(t *testing.T) {
	t.Setenv("NANOSEC_BUS_INTERNAL_TOKEN", "test-token")
	st := purgeStore(t)
	s := New(st, "runner-test", "")

	post := func(userID string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/internal/containers/"+userID+"/purge", nil)
		req.Header.Set("Authorization", "Bearer test-token")
		rec := httptest.NewRecorder()
		s.srv.Handler.ServeHTTP(rec, req)
		return rec
	}

	if rec := post("nobody"); rec.Code != http.StatusNotFound {
		t.Fatalf("purge with no row = %d (%s), want 404", rec.Code, rec.Body.String())
	}

	if err := st.EnsureContainerRequest("u1", "agent-1"); err != nil {
		t.Fatalf("ensure: %v", err)
	}
	if err := st.UpdateContainerStatus("u1", 0, "running"); err != nil {
		t.Fatalf("running: %v", err)
	}

	rec := post("u1")
	if rec.Code != http.StatusOK {
		t.Fatalf("purge = %d (%s), want 200", rec.Code, rec.Body.String())
	}

	var doc struct {
		Status string `bson:"status"`
		Purge  bool   `bson:"purge"`
	}
	if err := st.DB().Collection("provisioner_container_requests").
		FindOne(context.Background(), bson.D{{Key: "user_id", Value: "u1"}}).Decode(&doc); err != nil {
		t.Fatalf("read row: %v", err)
	}
	if doc.Status != "disposing" || !doc.Purge {
		t.Fatalf("row = %+v, want disposing with purge set", doc)
	}
}
