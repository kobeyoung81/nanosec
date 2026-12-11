package store

// lastRound is the round a write belongs to. A task with no rounds (created
// before this field existed) gets nothing: a synthetic round would fabricate a
// sample with no dispatch and no delivery.
func lastRound(t *Task) *TaskRound {
	if len(t.Rounds) == 0 {
		return nil
	}
	return &t.Rounds[len(t.Rounds)-1]
}
