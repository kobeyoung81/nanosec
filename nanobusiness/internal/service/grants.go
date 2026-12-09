package service

import (
	"sort"
	"strings"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
)

// requiredGrantRoles lists the roles a definition actually needs: every task's
// grant, deduplicated and sorted. Enabling refuses while one of them has no
// binding, because a task nobody can claim is a definition that looks runnable
// and is not.
func requiredGrantRoles(bu spec.BusinessUnit) []string {
	set := map[string]bool{}
	for _, wf := range bu.Workflows {
		for _, t := range wf.Tasks {
			if role, ok := grantRole(t.Grant); ok {
				set[role] = true
			}
		}
	}
	out := make([]string, 0, len(set))
	for role := range set {
		out = append(out, role)
	}
	sort.Strings(out)
	return out
}

// grantRole reads the `role:<id>` form the checks insist on.
func grantRole(grant string) (string, bool) {
	const prefix = "role:"
	if !strings.HasPrefix(grant, prefix) {
		return "", false
	}
	id := strings.TrimSpace(strings.TrimPrefix(grant, prefix))
	return id, id != ""
}
