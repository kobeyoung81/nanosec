package agent

import "github.com/google/uuid"

// subagentSession is the identity one delegated run reports to the gateway: a
// session of its own (stable for that run, across iterations and retries) plus
// the session that asked for it. A subagent does not persist, so the value only
// has to live as long as the run.
type subagentSession struct {
	ID       string
	ParentID string
}

// newSubagentSession gives one delegated run its own identity. The parent value
// is copied verbatim; an empty parent means the caller had no session, in which
// case the child still gets its own ID but reports no parent.
func newSubagentSession(parent string) subagentSession {
	return subagentSession{ID: "sub:" + uuid.NewString(), ParentID: parent}
}
