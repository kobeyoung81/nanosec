package store

import (
	"context"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// readRequest reads one row so a test can look at the fields the queue keeps
// rather than at an API's projection of them.
func readRequest(t *testing.T, st *Store, userID string) storedContainerRequest {
	t.Helper()
	var doc storedContainerRequest
	if err := st.DB().Collection(containerRequestsCollection).FindOne(context.Background(),
		bson.D{{Key: "user_id", Value: userID}}).Decode(&doc); err != nil {
		t.Fatalf("read request %s: %v", userID, err)
	}
	return doc
}

// A purge is a dispose that also drops the data volume. The row has to say so
// before the runner picks it up, and the successful removal has to be readable
// afterwards — that timestamp is the only evidence a caller without a shell on
// the host can check.
func TestPurgeMarksTheRowAndRecordsTheRemoval(t *testing.T) {
	st := testStore(t)
	seedUser(t, st, "u1", "free", "Alice")
	if err := st.EnsureContainerRequest("u1", "agent-1"); err != nil {
		t.Fatalf("ensure: %v", err)
	}
	if err := st.UpdateContainerStatus("u1", 0, "running"); err != nil {
		t.Fatalf("running: %v", err)
	}

	if err := st.PurgeContainerRequest("u1", 0); err != nil {
		t.Fatalf("purge: %v", err)
	}
	doc := readRequest(t, st, "u1")
	if doc.Status != "disposing" {
		t.Fatalf("status = %q, want disposing (the runner only polls that state)", doc.Status)
	}
	if !doc.Purge {
		t.Fatal("purge flag not set — the runner would deprovision and leave the volume")
	}
	if doc.DataRemovedAt != nil {
		t.Fatalf("data_removed_at = %v before the runner ran", doc.DataRemovedAt)
	}

	purge, err := st.PurgeRequested("u1", 0)
	if err != nil {
		t.Fatalf("purge requested: %v", err)
	}
	if !purge {
		t.Fatal("PurgeRequested = false, want true")
	}

	if err := st.MarkDataRemoved("u1", 0); err != nil {
		t.Fatalf("mark removed: %v", err)
	}
	if doc := readRequest(t, st, "u1"); doc.DataRemovedAt == nil {
		t.Fatal("data_removed_at is empty after a successful removal")
	}
}

// The cleanup case: an account whose container is already gone still has its
// volume. Purging a disposed row must be allowed, and a second purge must not
// inherit the first one's timestamp.
func TestPurgeWorksOnADisposedRowAndResetsTheTimestamp(t *testing.T) {
	st := testStore(t)
	seedUser(t, st, "u1", "free", "Alice")
	if err := st.EnsureContainerRequest("u1", "agent-1"); err != nil {
		t.Fatalf("ensure: %v", err)
	}
	if err := st.UpdateContainerStatus("u1", 0, "running"); err != nil {
		t.Fatalf("running: %v", err)
	}
	if err := st.DisposeContainerRequest("u1", 0); err != nil {
		t.Fatalf("dispose: %v", err)
	}
	if err := st.UpdateContainerStatus("u1", 0, "disposed"); err != nil {
		t.Fatalf("disposed: %v", err)
	}
	if err := st.MarkDataRemoved("u1", 0); err != nil {
		t.Fatalf("mark removed: %v", err)
	}

	if err := st.PurgeContainerRequest("u1", 0); err != nil {
		t.Fatalf("purge a disposed row: %v", err)
	}
	doc := readRequest(t, st, "u1")
	if doc.Status != "disposing" || !doc.Purge {
		t.Fatalf("after purge = %+v", doc)
	}
	if doc.DataRemovedAt != nil {
		t.Fatalf("data_removed_at = %v, want cleared so the new removal is visible", doc.DataRemovedAt)
	}
}

// A plain dispose in flight owns the row; a purge must not fight it. The API
// turns "nothing matched" into a 404 the caller can retry later.
func TestPurgeRefusesWhileADisposeIsInFlight(t *testing.T) {
	st := testStore(t)
	seedUser(t, st, "u1", "free", "Alice")
	if err := st.EnsureContainerRequest("u1", "agent-1"); err != nil {
		t.Fatalf("ensure: %v", err)
	}
	if err := st.UpdateContainerStatus("u1", 0, "running"); err != nil {
		t.Fatalf("running: %v", err)
	}
	if err := st.DisposeContainerRequest("u1", 0); err != nil {
		t.Fatalf("dispose: %v", err)
	}

	if err := st.PurgeContainerRequest("u1", 0); err != ErrContainerNotFound {
		t.Fatalf("purge during dispose = %v, want ErrContainerNotFound", err)
	}
}

// Reviving a row hands the account a fresh volume: the old purge record must not
// follow it into the new life.
func TestReprovisionClearsThePurgeRecord(t *testing.T) {
	st := testStore(t)
	seedUser(t, st, "u1", "free", "Alice")
	if err := st.EnsureContainerRequest("u1", "agent-1"); err != nil {
		t.Fatalf("ensure: %v", err)
	}
	if err := st.UpdateContainerStatus("u1", 0, "running"); err != nil {
		t.Fatalf("running: %v", err)
	}
	if err := st.PurgeContainerRequest("u1", 0); err != nil {
		t.Fatalf("purge: %v", err)
	}
	if err := st.MarkDataRemoved("u1", 0); err != nil {
		t.Fatalf("mark removed: %v", err)
	}
	if err := st.UpdateContainerStatus("u1", 0, "disposed"); err != nil {
		t.Fatalf("disposed: %v", err)
	}

	if err := st.ReprovisionContainerRequest("u1"); err != nil {
		t.Fatalf("reprovision: %v", err)
	}
	doc := readRequest(t, st, "u1")
	if doc.Purge || doc.DataRemovedAt != nil {
		t.Fatalf("after reprovision = %+v, want purge and data_removed_at cleared", doc)
	}
	if doc.Status != "pending" {
		t.Fatalf("status = %q, want pending", doc.Status)
	}
}

// Asking about a row that is not there is an error, not a silent "no purge":
// the runner would otherwise report a disposed container it never owned.
func TestPurgeRequestedReportsAMissingRow(t *testing.T) {
	st := testStore(t)
	if _, err := st.PurgeRequested("nobody", 0); err != ErrContainerNotFound {
		t.Fatalf("PurgeRequested = %v, want ErrContainerNotFound", err)
	}
}
