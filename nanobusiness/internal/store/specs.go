package store

import (
	"encoding/json"
	"time"
)

// Spec is the definition library's row: one reusable BusinessUnitSpec per
// (org, id). It carries no lifecycle state — a definition is a document, not a
// deployment. Latest is the highest version number published so far.
type Spec struct {
	OrgID     string    `bson:"org_id" json:"org_id"`
	ID        string    `bson:"id" json:"id"`
	Name      string    `bson:"name" json:"name"`
	Latest    int       `bson:"latest" json:"latest"`
	CreatedBy string    `bson:"created_by,omitempty" json:"created_by,omitempty"`
	CreatedAt time.Time `bson:"created_at" json:"created_at"`
	UpdatedAt time.Time `bson:"updated_at" json:"updated_at"`
}

// SpecVersion is one immutable snapshot of a definition. The bytes are exactly
// what the importer sent; a unit copies them at creation and at upgrade, so a
// later definition version never rewrites a running unit.
type SpecVersion struct {
	ID        string          `bson:"_id" json:"id"`
	OrgID     string          `bson:"org_id" json:"org_id"`
	SpecID    string          `bson:"spec_id" json:"spec_id"`
	Number    int             `bson:"number" json:"number"`
	Version   string          `bson:"version" json:"version"`
	Name      string          `bson:"name" json:"name"`
	Spec      json.RawMessage `bson:"spec" json:"spec"`
	Checksum  string          `bson:"checksum" json:"checksum"`
	ReportID  string          `bson:"report_id" json:"report_id"`
	CreatedBy string          `bson:"created_by,omitempty" json:"created_by,omitempty"`
	CreatedAt time.Time       `bson:"created_at" json:"created_at"`
}
