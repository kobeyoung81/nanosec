package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
	"github.com/kobeyoung81/nanosec/nanobusiness/internal/templates"
)

// ErrAgentRequired is what a template with agent roles answers when no agent was
// named and the caller has no default one.
var ErrAgentRequired = errors.New("an agent is required for this template")

// ErrBindingKind is one role bound to a principal of the wrong kind: an agent
// cannot stand in a human role, and a human account cannot be an agent's stand-in
// in a definition that asks for one (the reverse is allowed, see CanAct).
var ErrBindingKind = errors.New("binding kind does not match the role")

// InstallResult is what one-click install answers.
type InstallResult struct {
	BUID      string              `json:"bu_id"`
	DraftID   string              `json:"draft_id"`
	AgentID   string              `json:"agent_id,omitempty"`
	ReportID  string              `json:"report_id"`
	Check     *spec.Report        `json:"check,omitempty"`
	BU        *store.BusinessUnit `json:"business_unit"`
	Published []string            `json:"published_workflows,omitempty"`
}

// InstallTemplate copies one shipped template into the organisation: a fresh id,
// the check report, the role bindings a reader needs, and an active unit. Two
// installs of the same template produce two independent units.
func (s *Service) InstallTemplate(ctx context.Context, orgID, templateID, agentID, actor string) (*InstallResult, error) {
	tpl, raw, err := templates.Get(templateID)
	if err != nil {
		return nil, ErrNotFound
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil {
		return nil, err
	}
	var buDoc map[string]any
	if err := json.Unmarshal(top["business_unit"], &buDoc); err != nil {
		return nil, err
	}
	newID := templateID + "-" + randomSuffix(6)
	buDoc["id"] = newID
	buDoc["name"] = tpl.Name + "（" + newID + "）"
	rewritten, err := json.Marshal(map[string]any{"business_unit": buDoc})
	if err != nil {
		return nil, err
	}

	// The document is checked again on import; the template test already proved
	// the shipped bytes pass, so a failure here is a bug, not a bad file.
	imported, err := s.Import(ctx, orgID, actor, rewritten)
	if err != nil {
		return nil, err
	}

	user := strings.TrimPrefix(actor, "u:")
	var bindings []map[string]string
	var usedAgent string
	roles, _ := buDoc["roles"].([]any)
	for _, r := range roles {
		role, _ := r.(map[string]any)
		id, _ := role["id"].(string)
		kind, _ := role["kind"].(string)
		if id == "" {
			continue
		}
		if kind == "agent" {
			if agentID == "" {
				return nil, fmt.Errorf("%w: role %s", ErrAgentRequired, id)
			}
			usedAgent = agentID
			bindings = append(bindings, map[string]string{"role": id, "principal": "agent:" + agentID})
			continue
		}
		bindings = append(bindings, map[string]string{"role": id, "principal": "u:" + user})
	}
	if _, err := s.DraftBindings(ctx, orgID, imported.DraftID, bindings); err != nil {
		return nil, err
	}
	bu, err := s.Activate(ctx, orgID, newID, actor)
	if err != nil {
		return nil, err
	}
	// Enabling the unit is not enough to start it: an instance reads a published
	// workflow version. Installing publishes every workflow the template ships,
	// which is what makes "装完就能跑" true.
	var published []string
	for _, w := range workflowsOf(buDoc) {
		if _, err := s.Publish(ctx, orgID, newID, w, actor); err != nil {
			return nil, err
		}
		published = append(published, w)
	}
	return &InstallResult{
		BUID: newID, DraftID: imported.DraftID, AgentID: usedAgent,
		ReportID: imported.ReportID, Check: &imported.Check, BU: bu,
		Published: published,
	}, nil
}

// Binding is one role → principal row. The principal carries its kind in its
// prefix so a reader can tell a person from an agent without another lookup.
type Binding struct {
	Role      string    `json:"role" bson:"role_id"`
	Principal string    `json:"principal" bson:"principal"`
	Kind      string    `json:"kind,omitempty" bson:"-"`
	UpdatedAt time.Time `json:"updated_at,omitempty" bson:"updated_at"`
}

// Bindings lists one unit's role bindings.
func (s *Service) Bindings(ctx context.Context, orgID, buID string) ([]Binding, error) {
	if _, err := s.Get(ctx, orgID, buID); err != nil {
		return nil, err
	}
	cur, err := s.DB.Collection("bu_role_bindings").Find(ctx, bson.M{"org_id": orgID, "bu_id": buID},
		options.Find().SetSort(bson.M{"role_id": 1}))
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	// The kind is read from the editable definition: after a rename the new id
	// is not in the current version yet, and an empty kind would make the panel
	// say "人/机" for a row that has one.
	kinds, _ := s.roleKindsForEdit(ctx, orgID, buID)
	out := []Binding{}
	for cur.Next(ctx) {
		var row Binding
		if err := cur.Decode(&row); err == nil && row.Role != "" {
			row.Kind = kinds[row.Role]
			out = append(out, row)
		}
	}
	return out, nil
}

// DeleteBinding removes one role → principal row. A missing row is not an error:
// the caller asked for a state, and that state already holds.
func (s *Service) DeleteBinding(ctx context.Context, orgID, buID, role, principal string) (int64, error) {
	if role == "" || principal == "" {
		return 0, fmt.Errorf("%w: role and principal are required", ErrBadBody)
	}
	if _, err := s.Get(ctx, orgID, buID); err != nil {
		return 0, err
	}
	res, err := s.DB.Collection("bu_role_bindings").DeleteOne(ctx, bson.M{
		"org_id": orgID, "bu_id": buID, "role_id": role, "principal": principal,
	})
	if err != nil {
		return 0, err
	}
	return res.DeletedCount, nil
}

// SetBindings upserts role bindings. The role must exist in the unit's current
// version and its kind decides which principal prefix is legal.
func (s *Service) SetBindings(ctx context.Context, orgID, buID string, in []Binding) (int, error) {
	if len(in) == 0 {
		return 0, fmt.Errorf("%w: no bindings", ErrBadBody)
	}
	kinds, err := s.roleKindsForEdit(ctx, orgID, buID)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, b := range in {
		if b.Role == "" || b.Principal == "" {
			return n, fmt.Errorf("%w: role and principal are required", ErrBadBody)
		}
		kind, ok := kinds[b.Role]
		if !ok {
			return n, fmt.Errorf("%w: unknown role %s", ErrBadBody, b.Role)
		}
		if err := CheckBindingKind(kind, b.Principal); err != nil {
			return n, err
		}
		if _, err := s.DB.Collection("bu_role_bindings").UpdateOne(ctx,
			bson.M{"org_id": orgID, "bu_id": buID, "role_id": b.Role, "principal": b.Principal},
			bson.M{"$set": bson.M{"org_id": orgID, "bu_id": buID, "role_id": b.Role,
				"principal": b.Principal, "updated_at": s.Now()}},
			options.UpdateOne().SetUpsert(true)); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// UnbindRoles removes role bindings. It exists because SetBindings only upserts:
// replacing a seat (for example, dropping the fallback agent once the real ones
// are bound) had no supported path, and editing the collection by hand left no
// record of who removed what.
func (s *Service) UnbindRoles(ctx context.Context, orgID, buID string, in []Binding) (int, error) {
	if len(in) == 0 {
		return 0, fmt.Errorf("%w: no bindings", ErrBadBody)
	}
	removed := 0
	for _, b := range in {
		if b.Role == "" || b.Principal == "" {
			return removed, fmt.Errorf("%w: role and principal are required", ErrBadBody)
		}
		res, err := s.DB.Collection("bu_role_bindings").DeleteMany(ctx, bson.M{
			"org_id": orgID, "bu_id": buID, "role_id": b.Role, "principal": b.Principal,
		})
		if err != nil {
			return removed, err
		}
		removed += int(res.DeletedCount)
	}
	return removed, nil
}

// CheckBindingKind enforces the rule that keeps an agent from standing in a human
// role. The reverse is allowed on purpose: a person may operate an agent seat
// (ActCheck records them as a person). Only an `agent:` principal is refused a
// human seat, and only dispatch ever picks an agent out of an agent seat.
func CheckBindingKind(roleKind, principal string) error {
	if roleKind == "human" && strings.HasPrefix(principal, "agent:") {
		return fmt.Errorf("%w: role is human, principal %q is an agent", ErrBindingKind, principal)
	}
	if roleKind == "agent" && !strings.HasPrefix(principal, "agent:") && !strings.HasPrefix(principal, "u:") {
		return fmt.Errorf("%w: principal %q is neither a person nor an agent", ErrBindingKind, principal)
	}
	return nil
}

// RoleKinds reads the role table out of the unit's current version.
func (s *Service) RoleKinds(ctx context.Context, orgID, buID string) (map[string]string, error) {
	out := map[string]string{}
	v, err := s.currentVersion(ctx, orgID, buID)
	if errors.Is(err, ErrNotFound) {
		// A draft that was imported but never activated still has a draft spec;
		// fall back to it so the wizard can bind before enabling.
		var d struct {
			Spec json.RawMessage `bson:"spec"`
		}
		if derr := s.DB.Collection("bu_import_drafts").FindOne(ctx,
			bson.M{"org_id": orgID, "bu_id": buID}).Decode(&d); derr != nil {
			return out, nil
		}
		doc, derr := spec.Decode(d.Spec)
		if derr != nil {
			return out, nil
		}
		for _, r := range doc.BusinessUnit.Roles {
			out[r.ID] = r.Kind
		}
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	doc, err := spec.Decode(v.Spec)
	if err != nil {
		return nil, err
	}
	for _, r := range doc.BusinessUnit.Roles {
		out[r.ID] = r.Kind
	}
	return out, nil
}

func (s *Service) currentVersion(ctx context.Context, orgID, buID string) (*Version, error) {
	var v Version
	err := s.DB.Collection("bu_versions").FindOne(ctx,
		bson.M{"org_id": orgID, "bu_id": buID},
		options.FindOne().SetSort(bson.M{"number": -1})).Decode(&v)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &v, nil
}

// workflowsOf lists the workflow ids in the template document we just decoded.
func workflowsOf(buDoc map[string]any) []string {
	rows, _ := buDoc["workflows"].([]any)
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		wf, _ := r.(map[string]any)
		if id, _ := wf["id"].(string); id != "" {
			out = append(out, id)
		}
	}
	return out
}

func randomSuffix(n int) string {
	b := make([]byte, (n+1)/2)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%x", b)[:n]
	}
	return hex.EncodeToString(b)[:n]
}
