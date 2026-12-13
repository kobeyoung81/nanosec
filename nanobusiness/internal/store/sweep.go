package store

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// TaskSweep is what one periodic scan asks for. It exists because the sweep used
// to read every task and filter in Go: the cost was (instances x tasks) per
// tick. Each field below is a predicate that Mongo can answer from an index, and
// Match applies the same predicate to one in-memory task so both backends select
// exactly the same rows.
//
// Doc and Match must stay equivalent. They are written in the declaration order
// of the fields so a reviewer can compare them line by line.
type TaskSweep struct {
	States        []string   // state in (...)
	LeaseBefore   *time.Time // lease_until <= *
	StalledNotSet bool       // stalled != true
	NoBreach      bool       // breached_at is null or missing
	NotDispatched bool       // dispatched_at is null or missing
	DispatchError bool       // dispatch_error is a non-empty string
	FailuresBelow int        // dispatch_failures < * (0 = no bound)
	UpdatedBefore *time.Time // updated_at <= *
}

// Doc is the Mongo selector. An empty States becomes $in: [] on purpose: it
// matches no document, which is what "no state requested" means, while an empty
// document would match everything.
func (q TaskSweep) Doc() bson.M {
	states := make([]string, len(q.States))
	copy(states, q.States)
	doc := bson.M{"state": bson.M{"$in": states}}
	if q.LeaseBefore != nil {
		// $lte does not match a missing field, which is the Go side's
		// "LeaseUntil != nil" requirement.
		doc["lease_until"] = bson.M{"$lte": *q.LeaseBefore}
	}
	if q.StalledNotSet {
		// $ne: true matches both false and a missing field.
		doc["stalled"] = bson.M{"$ne": true}
	}
	if q.NoBreach {
		// A null equality also matches a missing field.
		doc["breached_at"] = nil
	}
	if q.NotDispatched {
		doc["dispatched_at"] = nil
	}
	if q.DispatchError {
		// $ne alone would also match a missing field; $type:"string" is what
		// makes this "a non-empty string", the same test Go makes.
		doc["dispatch_error"] = bson.M{"$type": "string", "$ne": ""}
	}
	if q.FailuresBelow > 0 {
		// Missing counts as 0, which is below every bound.
		doc["dispatch_failures"] = bson.M{"$not": bson.M{"$gte": q.FailuresBelow}}
	}
	if q.UpdatedBefore != nil {
		doc["updated_at"] = bson.M{"$lte": *q.UpdatedBefore}
	}
	return doc
}

// Match is the in-memory equivalent of Doc.
func (q TaskSweep) Match(t *Task) bool {
	if !sweepStateIn(q.States, t.State) {
		return false
	}
	if q.LeaseBefore != nil && (t.LeaseUntil == nil || t.LeaseUntil.After(*q.LeaseBefore)) {
		return false
	}
	if q.StalledNotSet && t.Stalled {
		return false
	}
	if q.NoBreach && t.BreachedAt != nil {
		return false
	}
	if q.NotDispatched && t.DispatchedAt != nil {
		return false
	}
	if q.DispatchError && t.DispatchError == "" {
		return false
	}
	if q.FailuresBelow > 0 && t.DispatchFailures >= q.FailuresBelow {
		return false
	}
	if q.UpdatedBefore != nil && t.UpdatedAt.After(*q.UpdatedBefore) {
		return false
	}
	return true
}

func sweepStateIn(states []string, state string) bool {
	for _, s := range states {
		if s == state {
			return true
		}
	}
	return false
}
