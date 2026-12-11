package service

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
)

// assetBindingDoc is one stored default: the binding plus the scope it belongs
// to. The unique index is (org_id, bu_id, asset_id).
type assetBindingDoc struct {
	OrgID             string `bson:"org_id"`
	BUID              string `bson:"bu_id"`
	spec.AssetBinding `bson:",inline"`
}

// ResolveBindings merges a unit's stored bindings with the values one start
// passed in. An override replaces the whole binding for that asset, so a caller
// can change the address without inheriting a stale write target.
func ResolveBindings(defaults, overrides map[string]spec.AssetBinding) map[string]spec.AssetBinding {
	out := make(map[string]spec.AssetBinding, len(defaults)+len(overrides))
	for k, v := range defaults {
		out[k] = v
	}
	for k, v := range overrides {
		out[k] = v
	}
	return out
}

// bindingScopeError decides whether this unit may bind the asset at all. Only
// unit-scope assets are configuration; a narrower one belongs to a run.
func bindingScopeError(scopes map[string]string, asset string) error {
	scope := scopes[asset]
	switch scope {
	case "":
		return fmt.Errorf("%w: %s is not declared in this unit", ErrBindingInvalid, asset)
	case "unit":
		return nil
	default:
		return fmt.Errorf("%w: %s is %s scope; supply it when the run starts", ErrBindingScope, asset, scope)
	}
}

// ValidateBinding keeps one binding to the shape the service can act on.
func ValidateBinding(b spec.AssetBinding) error {
	if strings.TrimSpace(b.Asset) == "" {
		return fmt.Errorf("%w: missing asset id", ErrBindingInvalid)
	}
	if b.Read == nil && b.Write == nil {
		return fmt.Errorf("%w: %s has neither read nor write", ErrBindingInvalid, b.Asset)
	}
	if b.Read != nil {
		if err := b.Read.Validate(); err != nil {
			return fmt.Errorf("%w: %s: %v", ErrBindingInvalid, b.Asset, err)
		}
	}
	if b.Write != nil {
		if err := b.Write.ValidateWrite(); err != nil {
			return fmt.Errorf("%w: %s: %v", ErrBindingInvalid, b.Asset, err)
		}
	}
	return nil
}

// MissingBindings is the required-minus-effective list. Without a read address
// an input asset has nothing to start from, so an empty binding counts as
// missing even when the asset key exists.
// MissingForStart answers which inputs a run cannot start without. A unit-scope
// asset may come from the unit's defaults or the run's override; anything
// narrower must come from the run — a unit default must never satisfy a
// per-run input, or two runs of the same workflow could not differ.
func MissingForStart(needs []spec.BindingNeed, defaults, overrides map[string]spec.AssetBinding) []string {
	var out []string
	for _, n := range needs {
		b, ok := overrides[n.Asset]
		if !ok && n.Scope == "unit" {
			b, ok = defaults[n.Asset]
		}
		if !ok || b.Read == nil {
			scope := n.Scope
			if scope == "" {
				scope = "unit"
			}
			out = append(out, fmt.Sprintf("%s(%s)", n.Asset, scope))
		}
	}
	sort.Strings(out)
	return out
}

// AssetBindings lists one unit's stored defaults. It returns a slice so the API
// can round-trip the exact rows the operator entered.
func (s *Service) AssetBindings(ctx context.Context, orgID, unitID string) ([]spec.AssetBinding, error) {
	if s.seams != nil && s.seams.AssetBindings != nil {
		return s.seams.AssetBindings(ctx, orgID, unitID)
	}
	cur, err := s.DB.Collection("bu_asset_bindings").Find(ctx,
		bson.M{"org_id": orgID, "bu_id": unitID},
		options.Find().SetSort(bson.M{"asset": 1}))
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	out := []spec.AssetBinding{}
	for cur.Next(ctx) {
		var row assetBindingDoc
		if err := cur.Decode(&row); err != nil {
			continue
		}
		out = append(out, row.AssetBinding)
	}
	return out, cur.Err()
}

// assetBindingsMap is the map form Start needs.
func (s *Service) assetBindingsMap(ctx context.Context, orgID, unitID string) (map[string]spec.AssetBinding, error) {
	rows, err := s.AssetBindings(ctx, orgID, unitID)
	if err != nil {
		return nil, err
	}
	out := make(map[string]spec.AssetBinding, len(rows))
	for _, b := range rows {
		out[b.Asset] = b
	}
	return out, nil
}

// SetAssetBindings upserts the rows it is given. A row with neither read nor
// write is rejected rather than silently deleted: the dialog has an explicit
// delete for that.
func (s *Service) SetAssetBindings(ctx context.Context, orgID, unitID string, rows []spec.AssetBinding) (int, error) {
	if _, err := s.Get(ctx, orgID, unitID); err != nil {
		return 0, err
	}
	// Which assets this unit may bind is decided by the definition, not by the
	// caller: a workflow-scope input belongs to a run.
	raw, _, err := s.specForUnit(ctx, orgID, unitID)
	if err != nil {
		return 0, err
	}
	doc, err := spec.Decode(raw)
	if err != nil {
		return 0, err
	}
	scopes := spec.AssetScopes(doc.BusinessUnit)
	n := 0
	for _, b := range rows {
		if err := ValidateBinding(b); err != nil {
			return n, err
		}
		if err := bindingScopeError(scopes, b.Asset); err != nil {
			return n, err
		}
		if _, err := s.DB.Collection("bu_asset_bindings").UpdateOne(ctx,
			bson.M{"org_id": orgID, "bu_id": unitID, "asset": b.Asset},
			bson.M{"$set": bson.M{
				"org_id": orgID, "bu_id": unitID, "asset": b.Asset,
				"read": b.Read, "write": b.Write, "connection": b.Connection,
			}},
			options.UpdateOne().SetUpsert(true)); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// DeleteAssetBinding removes one default. Zero rows is success: a repeat delete
// is a no-op, which is what a retried request needs.
func (s *Service) DeleteAssetBinding(ctx context.Context, orgID, unitID, asset string) (int64, error) {
	if strings.TrimSpace(asset) == "" {
		return 0, fmt.Errorf("%w: asset is required", ErrBadBody)
	}
	if _, err := s.Get(ctx, orgID, unitID); err != nil {
		return 0, err
	}
	res, err := s.DB.Collection("bu_asset_bindings").DeleteOne(ctx,
		bson.M{"org_id": orgID, "bu_id": unitID, "asset": asset})
	if err != nil {
		return 0, err
	}
	return res.DeletedCount, nil
}
