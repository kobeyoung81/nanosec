package store

import "time"

// ActionRecord is one call to a surface action: who did it, to which object,
// what happened, and the reason or failure text. Success and failure both leave
// a row, so a failed attempt is as traceable as a successful one.
type ActionRecord struct {
	ID         string         `bson:"_id" json:"id"`
	OrgID      string         `bson:"org_id" json:"org_id"`
	BUID       string         `bson:"bu_id,omitempty" json:"bu_id,omitempty"`
	At         time.Time      `bson:"at" json:"at"`
	Actor      string         `bson:"actor" json:"actor"`
	Action     string         `bson:"action" json:"action"`
	ObjectType string         `bson:"object_type" json:"object_type"`
	ObjectID   string         `bson:"object_id" json:"object_id"`
	Result     string         `bson:"result" json:"result"`
	Code       string         `bson:"code,omitempty" json:"code,omitempty"`
	Reason     string         `bson:"reason,omitempty" json:"reason,omitempty"`
	Detail     map[string]any `bson:"detail,omitempty" json:"detail,omitempty"`
}
