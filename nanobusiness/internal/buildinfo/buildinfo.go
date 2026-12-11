// Package buildinfo is the one place a build identifies itself. The values come
// from the linker (-X), which is the only channel that survives a static build.
package buildinfo

import "strings"

var (
	Version = "dev"  // -X …/internal/buildinfo.Version
	Commit  = "none" // -X …/internal/buildinfo.Commit
)

// ID is what /healthz, MCP initialize and `nanobusiness version` print:
//
//	("dev", "none")                -> "dev"
//	("dev-9970a94", <40 hex>)      -> "dev-<40 hex>"
//	("v1.2.0-rc.3-abc1234", <40>)  -> "v1.2.0-rc.3-<40 hex>"
//
// The short sha in the image tag is dropped: two ids for one commit is exactly
// the confusion this exists to remove.
func ID() string { return normalize(Version, Commit) }

func normalize(version, commit string) string {
	v := strings.TrimSpace(version)
	c := strings.TrimSpace(commit)
	if len(c) != 40 || !isHex(c) {
		c = ""
	}
	// Drop the tag's short sha so one commit has one id.
	if i := strings.LastIndexByte(v, '-'); i > 0 && isShortHex(v[i+1:]) {
		v = v[:i]
	}
	switch {
	case v == "":
		return c
	case c == "":
		return v
	default:
		return v + "-" + c
	}
}

func isShortHex(s string) bool {
	return len(s) >= 7 && len(s) <= 40 && isHex(s)
}

func isHex(s string) bool {
	if len(s) == 0 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}
