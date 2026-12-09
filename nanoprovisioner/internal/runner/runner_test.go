package runner

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/kobeyoung81/nanosec/nanoprotocol"
	"github.com/kobeyoung81/nanosec/nanoprovisioner/internal/config"
)

// fakeBus answers any rpc by echoing its type, which is enough for the status
// updates provisioning performs. The bus no longer answers config questions.
func fakeBus(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var msg nanoprotocol.Message
		_ = json.NewDecoder(r.Body).Decode(&msg)
		resp, err := nanoprotocol.NewMessage(msg.Type, map[string]any{})
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// fakeAdmin answers the runner component over HTTP, which is how the runner
// reads configuration now that the bus serves messages only.
func fakeAdmin(t *testing.T, items *[]nanoprotocol.ConfigItem) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"component_type": "runner",
			"items":          *items,
		})
	}))
	t.Cleanup(srv.Close)
	t.Setenv("NANOSEC_ADMIN_URL", srv.URL)
	return srv
}

// The timezone is re-read before every provisioning, so a config change must
// reach the next container without restarting the runner.
func TestAgentTimezoneReReadsTheAdminModule(t *testing.T) {
	items := []nanoprotocol.ConfigItem{{Key: "runner.agentTimezone", Value: "Asia/Tokyo"}}
	fakeAdmin(t, &items)

	r := New(&config.RunnerConfig{AgentTimezone: "Europe/Berlin"}, &fakeQueue{}, nil, nil)

	if got := r.agentTimezone(); got != "Asia/Tokyo" {
		t.Errorf("agentTimezone() = %q, want the freshly read Asia/Tokyo", got)
	}

	items = []nanoprotocol.ConfigItem{{Key: "runner.agentTimezone", Value: "America/New_York"}}
	if got := r.agentTimezone(); got != "America/New_York" {
		t.Errorf("agentTimezone() = %q, want the changed value America/New_York", got)
	}
}

// A failed read must never block provisioning: the runner falls back to the
// value it loaded at startup.
func TestAgentTimezoneFallsBackWhenAdminIsUnreachable(t *testing.T) {
	items := []nanoprotocol.ConfigItem{}
	srv := fakeAdmin(t, &items)
	srv.Close()

	r := New(&config.RunnerConfig{AgentTimezone: "Europe/Berlin"}, &fakeQueue{}, nil, nil)

	if got := r.agentTimezone(); got != "Europe/Berlin" {
		t.Errorf("agentTimezone() = %q, want the startup fallback Europe/Berlin", got)
	}
}

// fakeQueue stands in for the provisioning queue: the loop's decisions are what
// the tests here pin, not the storage.
type fakeQueue struct {
	statuses []string
	// purge is what PurgeRequested answers; marked counts MarkDataRemoved calls.
	purge    bool
	purgeErr error
	marked   int
}

func (q *fakeQueue) PollPendingContainers(string) ([]nanoprotocol.ContainerRequest, error) {
	return nil, nil
}

func (q *fakeQueue) UpdateContainerStatus(_ string, _ int64, status string) error {
	q.statuses = append(q.statuses, status)
	return nil
}

func (q *fakeQueue) PurgeRequested(string, int64) (bool, error) { return q.purge, q.purgeErr }

func (q *fakeQueue) MarkDataRemoved(string, int64) error {
	q.marked++
	return nil
}

// recordingProvisioner captures what provisioning handed the backend.
type recordingProvisioner struct {
	options []ProvisionOptions
	// Removal is what a purge does; the defaults describe a backend that owns a
	// volume and removes it successfully.
	removeCalls  int
	removeResult bool
	removeErr    error
}

func (p *recordingProvisioner) Provision(_ context.Context, _ nanoprotocol.ContainerRequest, opts ProvisionOptions) error {
	p.options = append(p.options, opts)
	return nil
}

func (p *recordingProvisioner) Deprovision(context.Context, nanoprotocol.ContainerRequest, ProvisionOptions) error {
	return nil
}

func (p *recordingProvisioner) RemoveData(context.Context, nanoprotocol.ContainerRequest, ProvisionOptions) (bool, error) {
	p.removeCalls++
	return p.removeResult, p.removeErr
}

// Provisioning itself (not just the lookup) must carry the freshly-read zone
// into the backend, or a config change would only land after a runner restart.
func TestProvisionContainerUsesTheFreshTimezone(t *testing.T) {
	items := []nanoprotocol.ConfigItem{{Key: "runner.agentTimezone", Value: "Asia/Tokyo"}}
	fakeAdmin(t, &items)

	bus := fakeBus(t)
	client, err := nanoprotocol.NewClient(bus.URL)
	if err != nil {
		t.Fatalf("create bus client: %v", err)
	}

	p := &recordingProvisioner{}
	r := New(&config.RunnerConfig{AgentImage: "nanosec:latest"}, &fakeQueue{}, client, p)

	r.provisionContainer(context.Background(), nanoprotocol.ContainerRequest{UserID: "alice", Level: "free"})

	if len(p.options) != 1 {
		t.Fatalf("provisioned %d containers, want 1", len(p.options))
	}
	if got := p.options[0].Timezone; got != "Asia/Tokyo" {
		t.Errorf("provisioned with timezone %q, want the freshly read Asia/Tokyo", got)
	}
}

// The quota must come from the admin's current items, not the startup snapshot:
// changing runner.quota.ultra.memory used to have no effect until a provisioner
// restart (diagnosed on staging).
func TestProvisionOptions_UsesFreshQuota(t *testing.T) {
	r := New(&config.RunnerConfig{
		Quotas: config.QuotaConfig{Ultra: config.Quota{MemoryMB: 2048, CPUs: 4e9, Pids: 1024}},
	}, nil, nil, nil)
	r.fetchConfig = func(string) ([]nanoprotocol.ConfigItem, error) {
		return []nanoprotocol.ConfigItem{{Key: "runner.quota.ultra.memory", Value: "4096"}}, nil
	}

	opts := r.provisionOptions(nanoprotocol.ContainerRequest{Level: "ultra"})
	if opts.Quota.MemoryMB != 4096 {
		t.Fatalf("memory = %d, want 4096 from the fresh items", opts.Quota.MemoryMB)
	}
}

func TestProvisionOptions_FallsBackOnFetchError(t *testing.T) {
	r := New(&config.RunnerConfig{
		Quotas: config.QuotaConfig{Ultra: config.Quota{MemoryMB: 2048}},
	}, nil, nil, nil)
	r.fetchConfig = func(string) ([]nanoprotocol.ConfigItem, error) {
		return nil, errors.New("admin unreachable")
	}

	opts := r.provisionOptions(nanoprotocol.ContainerRequest{Level: "ultra"})
	if opts.Quota.MemoryMB != 2048 {
		t.Fatalf("memory = %d, want the startup fallback 2048", opts.Quota.MemoryMB)
	}
}

// ---- dispose vs purge ----

// newDisposeRunner wires one runner for the dispose tests: a queue that answers
// the purge question and a provisioner that records the removal.
func newDisposeRunner(purge bool) (*Runner, *fakeQueue, *recordingProvisioner) {
	q := &fakeQueue{purge: purge}
	p := &recordingProvisioner{removeResult: true}
	r := New(&config.RunnerConfig{AgentImage: "nanosec:latest"}, q, nil, p)
	r.fetchConfig = func(string) ([]nanoprotocol.ConfigItem, error) { return nil, nil }
	return r, q, p
}

// A plain dispose must keep the volume: that is what made re-provisioning cheap,
// and what a restart relies on.
func TestDisposeKeepsTheVolume(t *testing.T) {
	r, q, p := newDisposeRunner(false)

	r.disposeContainer(context.Background(), nanoprotocol.ContainerRequest{UserID: "alice"})

	if p.removeCalls != 0 {
		t.Fatalf("RemoveData called %d times on a plain dispose, want 0", p.removeCalls)
	}
	if q.marked != 0 {
		t.Fatalf("MarkDataRemoved called %d times, want 0", q.marked)
	}
	if len(q.statuses) != 1 || q.statuses[0] != "disposed" {
		t.Fatalf("statuses = %v, want [disposed]", q.statuses)
	}
}

// A purge removes the volume and records that it did — the record is the only
// evidence a caller without a shell on the host can read.
func TestPurgeRemovesTheVolumeAndRecordsIt(t *testing.T) {
	r, q, p := newDisposeRunner(true)

	r.disposeContainer(context.Background(), nanoprotocol.ContainerRequest{UserID: "alice"})

	if p.removeCalls != 1 {
		t.Fatalf("RemoveData calls = %d, want 1", p.removeCalls)
	}
	if q.marked != 1 {
		t.Fatalf("MarkDataRemoved calls = %d, want 1", q.marked)
	}
	if len(q.statuses) != 1 || q.statuses[0] != "disposed" {
		t.Fatalf("statuses = %v, want [disposed]", q.statuses)
	}
}

// A failed removal must not leave the row stuck in 'disposing': it is disposed,
// the failure is logged, and data_removed_at stays empty.
func TestPurgeFailureStillDisposesWithoutRecording(t *testing.T) {
	r, q, p := newDisposeRunner(true)
	p.removeErr = errors.New("volume is in use")

	r.disposeContainer(context.Background(), nanoprotocol.ContainerRequest{UserID: "alice"})

	if p.removeCalls != 1 {
		t.Fatalf("RemoveData calls = %d, want 1", p.removeCalls)
	}
	if q.marked != 0 {
		t.Fatalf("MarkDataRemoved calls = %d, want 0 after a failure", q.marked)
	}
	if len(q.statuses) != 1 || q.statuses[0] != "disposed" {
		t.Fatalf("statuses = %v, want [disposed] even when the removal failed", q.statuses)
	}
}

// A backend that owns no volume (bind storage) answers "nothing removed"; that
// must not be recorded as a removal.
func TestPurgeOnBindStorageRecordsNothing(t *testing.T) {
	r, q, p := newDisposeRunner(true)
	p.removeResult = false

	r.disposeContainer(context.Background(), nanoprotocol.ContainerRequest{UserID: "alice"})

	if q.marked != 0 {
		t.Fatalf("MarkDataRemoved calls = %d, want 0 when the backend owns no volume", q.marked)
	}
	if len(q.statuses) != 1 || q.statuses[0] != "disposed" {
		t.Fatalf("statuses = %v, want [disposed]", q.statuses)
	}
}
