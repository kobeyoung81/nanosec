package permissionkeys

import (
	"testing"

	"github.com/kobeyoung81/nanosec/nanoprotocol"
)

// The scheduled-task administration key ships alongside cron, ask by default:
// the tool is off in the capability plane and this key only governs what an
// agent may do once the user grants it.
func TestCronAdminPermissionKey(t *testing.T) {
	found := map[string]nanoprotocol.PermissionAction{}
	for _, key := range Keys() {
		found[key.ID] = key.DefaultAction
	}
	for _, id := range []string{"cron", "cron_admin"} {
		action, ok := found[id]
		if !ok {
			t.Fatalf("%s is missing from the permission key catalog", id)
		}
		if action != nanoprotocol.PermissionAsk {
			t.Fatalf("%s default action = %q, want ask", id, action)
		}
	}
}
