package docker

import (
	"context"
	"testing"

	"github.com/kobeyoung81/nanosec/nanoprotocol"
	"github.com/kobeyoung81/nanosec/nanoprovisioner/internal/config"
	"github.com/kobeyoung81/nanosec/nanoprovisioner/internal/runner"
)

// A bind mount is the operator's own directory: the platform must report "no
// managed volume" instead of deleting it. The backend is built without a docker
// client on purpose — if the short-circuit is missing, the call panics on the
// nil client, which is the loudest possible failure.
func TestRemoveDataSkipsBindStorage(t *testing.T) {
	b := &Backend{}
	opts := runner.ProvisionOptions{Storage: config.StorageConfig{Backend: "bind", BindPath: "/srv/agents"}}

	removed, err := b.RemoveData(context.Background(), nanoprotocol.ContainerRequest{UserID: "alice"}, opts)
	if err != nil {
		t.Fatalf("RemoveData on bind storage: %v", err)
	}
	if removed {
		t.Fatal("removed = true for bind storage; the platform does not own that path")
	}
}
