package spec

import (
	"encoding/json"
	"sort"
)

// Diff is what changed between two versions of a definition. It is structural:
// ids and fields, never prose. The upgrade dialog prints exactly these three
// groups, so the shape is the contract.
type Diff struct {
	Added   []string `json:"added"`
	Removed []string `json:"removed"`
	Changed []Change `json:"changed"`
}

// Change is one element whose content moved.
type Change struct {
	Kind   string `json:"kind"` // role | asset | workflow | task | transition
	ID     string `json:"id"`
	Fields string `json:"fields"` // canonical JSON of the new element
}

// Compare walks both definitions by (kind, id) and returns the three groups.
// Ordering is stable so two runs produce the same bytes.
func Compare(oldBU, newBU BusinessUnit) Diff {
	oldFlat := flatten(oldBU)
	newFlat := flatten(newBU)

	d := Diff{Added: []string{}, Removed: []string{}, Changed: []Change{}}
	for k, nv := range newFlat {
		ov, ok := oldFlat[k]
		switch {
		case !ok:
			d.Added = append(d.Added, k)
		case ov != nv:
			kind, id := splitKey(k)
			d.Changed = append(d.Changed, Change{Kind: kind, ID: id, Fields: nv})
		}
	}
	for k := range oldFlat {
		if _, ok := newFlat[k]; !ok {
			d.Removed = append(d.Removed, k)
		}
	}
	sort.Strings(d.Added)
	sort.Strings(d.Removed)
	sort.Slice(d.Changed, func(i, j int) bool {
		if d.Changed[i].Kind != d.Changed[j].Kind {
			return d.Changed[i].Kind < d.Changed[j].Kind
		}
		return d.Changed[i].ID < d.Changed[j].ID
	})
	return d
}

// workflowHeader is the part of a flow that is not its tasks and transitions.
type workflowHeader struct {
	ID          string      `json:"id"`
	Name        string      `json:"name"`
	Description string      `json:"description"`
	Intent      Intent      `json:"intent"`
	Parameters  []Parameter `json:"parameters,omitempty"`
	Assets      []Asset     `json:"assets,omitempty"`
}

// flatten turns a definition into "kind/id" -> canonical JSON. Task and
// transition ids are namespaced by their workflow, because both are unique only
// inside one flow.
func flatten(bu BusinessUnit) map[string]string {
	out := map[string]string{}
	put := func(kind, id string, v any) {
		b, err := json.Marshal(v)
		if err != nil {
			b = []byte("null")
		}
		out[kind+"/"+id] = string(b)
	}
	for _, r := range bu.Roles {
		put("role", r.ID, r)
	}
	for _, a := range bu.Assets {
		put("asset", a.ID, a)
	}
	if bu.Delivery != nil {
		put("delivery", "unit", bu.Delivery)
	}
	for _, w := range bu.Workflows {
		// Tasks and transitions are compared on their own; comparing the whole
		// flow would report the parent as changed for every child edit.
		put("workflow", w.ID, workflowHeader{
			ID: w.ID, Name: w.Name, Description: w.Description,
			Intent: w.Intent, Parameters: w.Parameters, Assets: w.Assets,
		})
		for _, a := range w.Assets {
			put("asset", a.ID, a)
		}
		for _, t := range w.Tasks {
			put("task", w.ID+"/"+t.ID, t)
			for _, a := range t.Assets {
				put("asset", a.ID, a)
			}
		}
		for _, tr := range w.Transitions {
			put("transition", w.ID+"/"+tr.ID, tr)
		}
	}
	return out
}

func splitKey(k string) (kind, id string) {
	for i := 0; i < len(k); i++ {
		if k[i] == '/' {
			return k[:i], k[i+1:]
		}
	}
	return k, ""
}
