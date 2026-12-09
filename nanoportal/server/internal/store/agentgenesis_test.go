package store

import (
	"context"
	"errors"
	"testing"
)

// The genesis agent is part of the account, not one of its five slots: a free
// account that counted it would show five agents in the sidebar and refuse the
// fifth one the user tried to create.
func TestCreateAgentQuotaExcludesGenesis(t *testing.T) {
	st := testStore(t)
	withTier(st, "free")

	if err := st.CreateAgent(AgentRecord{ID: "u1-nanosec", UserID: "u1", TypeID: "build", DisplayName: "NanoSec", Kind: GenesisKind}); err != nil {
		t.Fatalf("create genesis: %v", err)
	}
	for i := 1; i <= 5; i++ {
		id := "u1-a" + string(rune('0'+i))
		if err := st.CreateAgent(AgentRecord{ID: id, UserID: "u1", TypeID: "build", DisplayName: "A" + string(rune('0'+i))}); err != nil {
			t.Fatalf("create %s (slot %d): %v", id, i, err)
		}
	}
	// The sixth ordinary agent is over the line; the genesis one never counted.
	err := st.CreateAgent(AgentRecord{ID: "u1-a6", UserID: "u1", TypeID: "build", DisplayName: "A6"})
	if err == nil {
		t.Fatal("the sixth ordinary agent was created, want the tier limit")
	}
	if got, err := st.ListAgents("u1"); err != nil || len(got) != 6 {
		t.Fatalf("agents = %d (err %v), want 6 (genesis + five)", len(got), err)
	}
}

// Deleting is refused by the filter, so no handler can bypass it.
func TestDeleteAgentRefusesGenesis(t *testing.T) {
	st := testStore(t)
	withTier(st, "free")

	for _, rec := range []AgentRecord{
		{ID: "u1-nanosec", UserID: "u1", TypeID: "build", DisplayName: "NanoSec", Kind: GenesisKind},
		{ID: "u1-mine", UserID: "u1", TypeID: "build", DisplayName: "Mine"},
	} {
		if err := st.CreateAgent(rec); err != nil {
			t.Fatalf("create %s: %v", rec.ID, err)
		}
	}

	if err := st.DeleteAgent("u1-nanosec"); !errors.Is(err, ErrAgentProtected) {
		t.Fatalf("delete genesis: err = %v, want ErrAgentProtected", err)
	}
	genesis, err := st.GetAgent("u1-nanosec")
	if err != nil || genesis == nil {
		t.Fatalf("get genesis: %v %v", genesis, err)
	}
	if genesis.Status == "deleted" {
		t.Fatal("genesis was tombstoned despite the refusal")
	}

	// An ordinary agent still deletes, and an unknown id stays a quiet no-op.
	if err := st.DeleteAgent("u1-mine"); err != nil {
		t.Fatalf("delete ordinary: %v", err)
	}
	if err := st.DeleteAgent("nobody"); err != nil {
		t.Fatalf("delete unknown id: %v, want nil (unchanged behaviour)", err)
	}
}

// Suspending stops an agent answering exactly like deleting does, so the guard
// covers that path too — while runtime reports keep working.
func TestSetAgentStatusRefusesSuspendingGenesis(t *testing.T) {
	st := testStore(t)
	withTier(st, "free")

	if err := st.CreateAgent(AgentRecord{ID: "u1-nanosec", UserID: "u1", TypeID: "build", DisplayName: "NanoSec", Kind: GenesisKind}); err != nil {
		t.Fatalf("create genesis: %v", err)
	}

	for _, status := range []string{"suspended", "deleted"} {
		if err := st.SetAgentStatus("u1-nanosec", status); !errors.Is(err, ErrAgentProtected) {
			t.Fatalf("status %q: err = %v, want ErrAgentProtected", status, err)
		}
	}
	// The runtime's own reports are not a policy decision.
	for _, status := range []string{"running", "provisioning", "failed"} {
		if err := st.SetAgentStatus("u1-nanosec", status); err != nil {
			t.Fatalf("status %q: %v", status, err)
		}
	}
	got, err := st.GetAgent("u1-nanosec")
	if err != nil || got == nil || got.Status != "failed" {
		t.Fatalf("agent = %+v (err %v), want status failed", got, err)
	}
}

// Two concurrent ensures must not create two genesis agents: the partial unique
// index is what makes the second insert fail instead of racing.
func TestGenesisIsUniquePerUser(t *testing.T) {
	st := testStore(t)
	withTier(st, "free")

	if err := st.CreateAgent(AgentRecord{ID: "u1-nanosec", UserID: "u1", TypeID: "build", DisplayName: "NanoSec", Kind: GenesisKind}); err != nil {
		t.Fatalf("create first: %v", err)
	}
	err := st.CreateAgent(AgentRecord{ID: "u1-nanosec-2", UserID: "u1", TypeID: "build", DisplayName: "NanoSec", Kind: GenesisKind})
	if err == nil {
		t.Fatal("a second genesis for one account was created, want a duplicate-key error")
	}
	// Another account is a different scope.
	if err := st.CreateAgent(AgentRecord{ID: "u2-nanosec", UserID: "u2", TypeID: "build", DisplayName: "NanoSec", Kind: GenesisKind}); err != nil {
		t.Fatalf("other account's genesis: %v", err)
	}
}

// The account's built-in agent: one per account, named NanoSec, created by the
// first read and never duplicated.
func TestEnsureGenesisAgentCreatesOnce(t *testing.T) {
	st := testStore(t)
	withTier(st, "free")

	id, created, err := st.EnsureGenesisAgent("user-1")
	if err != nil {
		t.Fatalf("ensure: %v", err)
	}
	if !created || id != "user-1-nanosec" {
		t.Fatalf("first ensure = (%q, %v), want (user-1-nanosec, true)", id, created)
	}
	got, err := st.GetAgent(id)
	if err != nil || got == nil {
		t.Fatalf("get: %v %v", got, err)
	}
	if got.Kind != GenesisKind || got.TypeID != "build" || got.DisplayName != GenesisName {
		t.Fatalf("genesis = %+v", got)
	}
	if got.MaxConcurrentMessages != 4 {
		t.Fatalf("max concurrent = %d, want 4", got.MaxConcurrentMessages)
	}

	again, createdAgain, err := st.EnsureGenesisAgent("user-1")
	if err != nil {
		t.Fatalf("second ensure: %v", err)
	}
	if createdAgain || again != id {
		t.Fatalf("second ensure = (%q, %v), want (%q, false)", again, createdAgain, id)
	}
	if agents, err := st.ListAgents("user-1"); err != nil || len(agents) != 1 {
		t.Fatalf("agents = %d (err %v), want 1", len(agents), err)
	}
}

// It is part of the account, not a replacement for what the user made: an account
// with three agents still gets its NanoSec.
func TestEnsureGenesisAgentJoinsExistingAgents(t *testing.T) {
	st := testStore(t)
	withTier(st, "free")

	if err := st.CreateAgent(AgentRecord{ID: "mine", UserID: "user-1", TypeID: "build", DisplayName: "Mine"}); err != nil {
		t.Fatalf("create: %v", err)
	}
	id, created, err := st.EnsureGenesisAgent("user-1")
	if err != nil || !created || id != "user-1-nanosec" {
		t.Fatalf("ensure = (%q, %v, %v)", id, created, err)
	}
	if agents, err := st.ListAgents("user-1"); err != nil || len(agents) != 2 {
		t.Fatalf("agents = %d (err %v), want 2", len(agents), err)
	}
}

// Deleting is refused at the storage layer, so the only way a genesis row is a
// tombstone is a direct database write (an operator, a migration). The next
// ensure has to bring it back rather than leave the account without an agent.
func TestEnsureGenesisAgentRevivesATombstone(t *testing.T) {
	st := testStore(t)
	withTier(st, "free")

	id, _, err := st.EnsureGenesisAgent("user-1")
	if err != nil {
		t.Fatalf("ensure: %v", err)
	}
	if err := st.DeleteAgent(id); !errors.Is(err, ErrAgentProtected) {
		t.Fatalf("delete: %v, want ErrAgentProtected", err)
	}

	// Simulate the operator's write (the escape hatch the design documents).
	if _, err := st.DB().Collection(agentsCollection).UpdateOne(
		context.Background(),
		map[string]any{"_id": id},
		map[string]any{"$set": map[string]any{"status": "deleted"}},
	); err != nil {
		t.Fatalf("force tombstone: %v", err)
	}

	again, created, err := st.EnsureGenesisAgent("user-1")
	if err != nil || !created || again != id {
		t.Fatalf("ensure after tombstone = (%q, %v, %v), want (%q, true, nil)", again, created, err, id)
	}
	got, err := st.GetAgent(id)
	if err != nil || got == nil || got.Status == "deleted" {
		t.Fatalf("agent after revive = %+v (err %v)", got, err)
	}
}
