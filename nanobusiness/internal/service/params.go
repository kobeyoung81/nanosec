package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
)

// ErrBadParameter is a start request whose parameters do not match the unit's
// declaration. It is a 400, not a 422: the caller can fix it and retry.
var ErrBadParameter = errors.New("bad parameter")

// containerParameters returns the parameter declarations of the unit's newest
// published version. A unit that was never activated falls back to its import
// draft, which is what the wizard has been editing all along.
func (s *Service) containerParameters(ctx context.Context, orgID, buID string) ([]spec.Parameter, error) {
	v, err := s.currentVersion(ctx, orgID, buID)
	if err == nil {
		doc, derr := spec.Decode(v.Spec)
		if derr != nil {
			return nil, derr
		}
		return doc.BusinessUnit.Parameters, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	var draft struct {
		Spec json.RawMessage `bson:"spec"`
	}
	if derr := s.DB.Collection("bu_import_drafts").FindOne(ctx,
		bson.M{"org_id": orgID, "bu_id": buID}).Decode(&draft); derr != nil {
		return nil, err
	}
	doc, derr := spec.Decode(draft.Spec)
	if derr != nil {
		return nil, derr
	}
	return doc.BusinessUnit.Parameters, nil
}

// validateParameters rejects unknown names, wrong types and values outside an
// enum, then fills defaults. It returns exactly what the instance will store, so
// a required value is never invented at read time.
func (s *Service) validateParameters(ctx context.Context, orgID, buID string, in map[string]any) (map[string]any, error) {
	decls, err := s.containerParameters(ctx, orgID, buID)
	if err != nil {
		return nil, err
	}
	return validateAgainst(decls, in)
}

// validateAgainst is the pure half: declarations in, values out. Keeping it
// free of the database is what lets the rule table be tested row by row.
func validateAgainst(decls []spec.Parameter, in map[string]any) (map[string]any, error) {
	byID := make(map[string]spec.Parameter, len(decls))
	for _, p := range decls {
		byID[p.ID] = p
	}
	out := make(map[string]any, len(decls))
	for k, v := range in {
		p, ok := byID[k]
		if !ok {
			return nil, fmt.Errorf("%w: unknown parameter %q", ErrBadParameter, k)
		}
		if err := checkParameterValue(p, v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	for _, p := range decls {
		v, given := out[p.ID]
		if !given || v == nil || v == "" {
			if p.Default != nil {
				out[p.ID] = p.Default
				continue
			}
			if p.Required {
				return nil, fmt.Errorf("%w: parameter %q is required", ErrBadParameter, p.ID)
			}
			continue
		}
	}
	return out, nil
}

// checkParameterValue is the type and enum half of the check. A nil value is
// left to the required/default pass above; here only a supplied value is judged.
func checkParameterValue(p spec.Parameter, v any) error {
	if v == nil {
		return nil
	}
	switch p.Type {
	case "string":
		if _, ok := v.(string); !ok {
			return fmt.Errorf("%w: parameter %q must be a string", ErrBadParameter, p.ID)
		}
	case "number":
		switch v.(type) {
		case float64, float32, int, int32, int64, json.Number:
		default:
			return fmt.Errorf("%w: parameter %q must be a number", ErrBadParameter, p.ID)
		}
	case "boolean":
		if _, ok := v.(bool); !ok {
			return fmt.Errorf("%w: parameter %q must be a boolean", ErrBadParameter, p.ID)
		}
	case "object":
		if _, ok := v.(map[string]any); !ok {
			return fmt.Errorf("%w: parameter %q must be an object", ErrBadParameter, p.ID)
		}
	case "array":
		if _, ok := v.([]any); !ok {
			return fmt.Errorf("%w: parameter %q must be an array", ErrBadParameter, p.ID)
		}
	}
	if len(p.Enum) > 0 {
		for _, candidate := range p.Enum {
			if sameJSONValue(candidate, v) {
				return nil
			}
		}
		return fmt.Errorf("%w: parameter %q is not one of the declared values", ErrBadParameter, p.ID)
	}
	return nil
}

// sameJSONValue compares two decoded JSON values by their canonical encoding, so
// 1 and 1.0 match while "1" does not.
func sameJSONValue(a, b any) bool {
	ab, errA := json.Marshal(a)
	bb, errB := json.Marshal(b)
	return errA == nil && errB == nil && string(ab) == string(bb)
}
