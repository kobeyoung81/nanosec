package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/url"
	"os"
	"testing"
)

// testStore opens a throwaway database and applies the manifests.
//
// Like nanoartifacts' store tests, this is skipped unless the URI is exported:
// the unit suite must run without a database, and the integration run gets one
// by setting NANOSEC_WORKSPACE_MONGO_URI.
func testStore(t *testing.T) *Store {
	t.Helper()
	uri := os.Getenv("NANOSEC_WORKSPACE_MONGO_URI")
	if uri == "" {
		t.Skip("NANOSEC_WORKSPACE_MONGO_URI not set")
	}
	u, err := url.Parse(uri)
	if err != nil {
		t.Fatalf("parse uri: %v", err)
	}
	var b [6]byte
	_, _ = rand.Read(b[:])
	u.Path = "/workspace_test_" + hex.EncodeToString(b[:])

	st, err := Open(context.Background(), u.String())
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() {
		_ = st.DB().Drop(context.Background())
		_ = st.Close(context.Background())
	})
	manifests, err := manifestsForTest()
	if err != nil {
		t.Fatalf("manifests: %v", err)
	}
	if _, err := st.Migrate(manifests); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return st
}
