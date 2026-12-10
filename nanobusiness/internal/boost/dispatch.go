// Package boost is the one place that talks to the other services. It builds
// the inbound message the bus accepts and the calls the engine makes.
//
// The protocol is a moving target (another team is adding fields this month), so
// the construction lives here and contract_test.go pins the exact keys and the
// metadata shape. A change there fails the test before it fails in production.
package boost

import (
	"time"

	"github.com/kobeyoung81/nanosec/nanoprotocol"
)

// Channel is the platform channel BU dispatches travel on. The gateway does not
// subscribe to it, so nothing leaks to a chat window; the agent sees it as an
// ordinary inbound message.
const Channel = "bu"

// Dispatch is everything the engine knows about one task hand-off.
type Dispatch struct {
	OrgID      string
	BUID       string
	WorkflowID string
	TaskID     string
	AgentID    string
	OwnerID    string
	Content    string
	// AckRequired tells the agent the task is already assigned to it and needs an
	// acknowledgement, not a claim.
	AckRequired bool
	Deadline    time.Time
}

// BuildInbound renders the message the bus queues for an agent.
func BuildInbound(d Dispatch) nanoprotocol.InboundMessage {
	return nanoprotocol.InboundMessage{
		UserID:    d.OwnerID,
		AgentID:   d.AgentID,
		SessionID: SessionID(d.WorkflowID, d.TaskID),
		Channel:   Channel,
		ChatID:    d.TaskID,
		SenderID:  "bu",
		Content:   d.Content,
		Metadata: map[string]any{
			"bu": map[string]any{
				"workflow_id":  d.WorkflowID,
				"task_id":      d.TaskID,
				"bu_id":        d.BUID,
				"ack_required": true,
				"deadline":     d.Deadline.UTC().Format(time.RFC3339),
			},
		},
		Timestamp: time.Now().UTC(),
	}
}

// SessionID keeps one task in one agent session. The task id is hex, so the
// ":vN" suffix the agent's session parser looks for cannot appear by accident.
func SessionID(workflowID, taskID string) string {
	return "bu:" + workflowID + ":" + taskID
}

// MetadataKeys is the contract the bus and the agent rely on.
var MetadataKeys = []string{"workflow_id", "task_id", "bu_id", "ack_required", "deadline"}
