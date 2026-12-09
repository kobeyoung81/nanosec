package store

import (
	"fmt"
	"regexp"
)

// Avatar is how an account is drawn. Two shapes, one field: a pick from the
// shipped atlas (style + icon) or an uploaded image the portal keeps by content
// hash. Validation lives here because both the console's patch and the account
// read cross this boundary, and a bad value must not reach the UI.
type Avatar struct {
	Kind  string `bson:"kind" json:"kind"`                       // atlas | upload
	Style string `bson:"style,omitempty" json:"style,omitempty"` // neon | paper | pixel | crest | ink
	Icon  string `bson:"icon,omitempty" json:"icon,omitempty"`   // two digits, 01..36
	Hash  string `bson:"hash,omitempty" json:"hash,omitempty"`   // sha256 of the uploaded bytes
}

var (
	avatarStyles = map[string]bool{"neon": true, "paper": true, "pixel": true, "crest": true, "ink": true}
	avatarIcon   = regexp.MustCompile(`^[0-9]{2}$`)
	avatarHash   = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

// Validate keeps an avatar to the two shapes the renderer knows.
func (a *Avatar) Validate() error {
	if a == nil {
		return nil
	}
	switch a.Kind {
	case "atlas":
		if !avatarStyles[a.Style] {
			return fmt.Errorf("unknown avatar style %q", a.Style)
		}
		if !avatarIcon.MatchString(a.Icon) {
			return fmt.Errorf("avatar icon must be two digits, got %q", a.Icon)
		}
		a.Hash = ""
	case "upload":
		if !avatarHash.MatchString(a.Hash) {
			return fmt.Errorf("avatar hash must be 64 lowercase hex characters")
		}
		a.Style, a.Icon = "", ""
	default:
		return fmt.Errorf("unknown avatar kind %q", a.Kind)
	}
	return nil
}
