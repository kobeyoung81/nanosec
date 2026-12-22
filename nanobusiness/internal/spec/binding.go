package spec

import (
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strings"
)

// The binding layer is the actual half of an asset: where it is read from,
// where a new revision is written, and which representation this project wants.
// None of it belongs in the definition — a definition is reusable, a binding is
// per unit and frozen when an instance starts.

// RepoRef is a git address: the repository, the ref, and an optional path
// inside it. The provider and its credentials live in the connector, not here.
type RepoRef struct {
	URL  string `json:"url" bson:"url"`
	Ref  string `json:"ref,omitempty" bson:"ref,omitempty"`
	Path string `json:"path,omitempty" bson:"path,omitempty"`
}

// ArtifactRef points at a work in the artifact library. id and seq are optional:
// a read without id is meaningless, but a write target without id means "create
// a new work in this space".
type ArtifactRef struct {
	Space string `json:"space" bson:"space"`
	ID    string `json:"id,omitempty" bson:"id,omitempty"`
	Seq   int    `json:"seq,omitempty" bson:"seq,omitempty"`
}

// Locator is one address. MediaType is the only representation field in the
// language: the definition says what a delivery is, the binding says how this
// project wants it, and the revision records what was actually produced.
type Locator struct {
	Type      string       `json:"type" bson:"type"`
	Text      string       `json:"text,omitempty" bson:"text,omitempty"`
	URI       string       `json:"uri,omitempty" bson:"uri,omitempty"`
	Repo      *RepoRef     `json:"repo,omitempty" bson:"repo,omitempty"`
	Artifact  *ArtifactRef `json:"artifact,omitempty" bson:"artifact,omitempty"`
	MediaType string       `json:"media_type,omitempty" bson:"media_type,omitempty"`
}

// AssetBinding says where one asset lives for one unit. Read is the starting
// point (revision 0); Write is the address new revisions must use; Connection
// names the credential a domain pack resolves — BU never stores a secret.
type AssetBinding struct {
	Asset      string   `json:"asset" bson:"asset"`
	Read       *Locator `json:"read,omitempty" bson:"read,omitempty"`
	Write      *Locator `json:"write,omitempty" bson:"write,omitempty"`
	Connection string   `json:"connection,omitempty" bson:"connection,omitempty"`
}

// ValidLocatorTypes are the four addresses the language knows.
var ValidLocatorTypes = map[string]bool{"inline": true, "uri": true, "repo": true, "artifact": true}

// WritableLocatorTypes are the ones a write target may use. A remote URI is a
// read-only address by definition: there is no protocol that says where a new
// revision goes.
var WritableLocatorTypes = map[string]bool{"inline": true, "repo": true, "artifact": true}

var uriSchemes = map[string]bool{
	"http": true, "https": true, "s3": true, "oss": true, "gs": true,
	"git+ssh": true, "git+https": true, "ssh": true,
}

// Validate keeps an address to the shape the platform can act on. It does not
// fetch anything: reachability is a start-time probe, not a document check.
func (l Locator) Validate() error {
	if !ValidLocatorTypes[l.Type] {
		return fmt.Errorf("unknown locator type %q", l.Type)
	}
	switch l.Type {
	case "inline":
		// Inline content is stored on the revision; an address with no text is
		// the normal case.
	case "uri":
		if strings.TrimSpace(l.URI) == "" {
			return fmt.Errorf("uri locator needs an absolute uri")
		}
		u, err := url.Parse(strings.TrimSpace(l.URI))
		if err != nil || u.Scheme == "" {
			return fmt.Errorf("uri locator needs an absolute uri")
		}
		if !uriSchemes[u.Scheme] {
			return fmt.Errorf("unsupported uri scheme %q", u.Scheme)
		}
		// A username is normal in a git URL (ssh://git@host); a password is a
		// secret in a string that gets logged and copied around.
		if u.User != nil {
			if _, hasPass := u.User.Password(); hasPass {
				return fmt.Errorf("uri locator must not carry a password")
			}
		}
	case "repo":
		if l.Repo == nil || strings.TrimSpace(l.Repo.URL) == "" {
			return fmt.Errorf("repo locator needs a url")
		}
	case "artifact":
		if l.Artifact == nil || strings.TrimSpace(l.Artifact.Space) == "" {
			return fmt.Errorf("artifact locator needs a space")
		}
		if l.Artifact.Seq < 0 {
			return fmt.Errorf("artifact seq must not be negative")
		}
	}
	if l.MediaType != "" {
		if _, err := NormalizeMediaType(l.MediaType); err != nil {
			return err
		}
	}
	return nil
}

// ValidateWrite is Validate plus "this kind can be a write target".
func (l Locator) ValidateWrite() error {
	if err := l.Validate(); err != nil {
		return err
	}
	if !WritableLocatorTypes[l.Type] {
		return fmt.Errorf("read_only_locator: %s cannot be written", l.Type)
	}
	return nil
}

// Canonical is the string a revision's hash is computed over, so two identical
// addresses dedupe to one revision.
func (l Locator) Canonical() string {
	b, _ := json.Marshal(l)
	return string(b)
}

// mediaAliases maps the friendly names the old format field accepted to the
// MIME type the platform stores. An unknown value is kept verbatim: the agent
// declared it, and inventing a type would be worse than an odd one.
var mediaAliases = map[string]string{
	"markdown": "text/markdown", "md": "text/markdown", "text": "text/plain",
	"html": "text/html", "pdf": "application/pdf", "json": "application/json",
	"csv": "text/csv", "yaml": "application/yaml", "yml": "application/yaml",
	"png": "image/png", "jpg": "image/jpeg", "jpeg": "image/jpeg", "svg": "image/svg+xml",
	"mp4": "video/mp4", "mp3": "audio/mpeg",
}

// NormalizeMediaType turns an alias into a MIME type and checks that a literal
// value has the type/subtype shape. The caller decides whether a mismatch
// between two valid types matters.
func NormalizeMediaType(v string) (string, error) {
	s := strings.ToLower(strings.TrimSpace(v))
	if s == "" {
		return "", nil
	}
	if alias, ok := mediaAliases[s]; ok {
		return alias, nil
	}
	parts := strings.Split(s, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" || strings.ContainsAny(s, " \t\r\n") {
		return "", fmt.Errorf("media_type %q must be a MIME type like text/markdown", v)
	}
	return s, nil
}

// BindingNeed is one input a run cannot start without, plus where it belongs:
// a unit-scope asset is bound in the unit's configuration, anything narrower is
// supplied by the run itself.
type BindingNeed struct {
	Asset string `json:"asset"`
	Scope string `json:"scope"` // unit | workflow | task
}

// assetScopes maps every declared asset to its scope. The checker rejects an id
// declared under two scopes, so the first declaration wins here.
// AssetScopes maps every declared asset to its scope. It is exported because
// the binding API has to reject a non-unit asset before it stores one.
func AssetScopes(bu BusinessUnit) map[string]string {
	out := map[string]string{}
	add := func(scope string, assets []Asset) {
		for _, a := range assets {
			if _, ok := out[a.ID]; !ok {
				out[a.ID] = scope
			}
		}
	}
	add("unit", bu.Assets)
	for _, w := range bu.Workflows {
		add("workflow", w.Assets)
		for _, t := range w.Tasks {
			add("task", t.Assets)
		}
	}
	return out
}

// BindingNeeds lists the assets a workflow reads but never writes, with the
// scope each one belongs to. Those are the only inputs a start has to supply;
// everything else is produced by the run itself.
func BindingNeeds(bu BusinessUnit, w Workflow) []BindingNeed {
	read := map[string]bool{}
	written := map[string]bool{}
	for _, t := range w.Tasks {
		for _, r := range t.Reads {
			// An optional read is an offer, not a requirement: requiring it would
			// block every start, which is the opposite of what "optional" means.
			if r.Required != nil && !*r.Required {
				continue
			}
			read[r.Asset] = true
		}
		for _, wr := range t.Writes {
			written[wr.Asset] = true
		}
	}
	scopes := AssetScopes(bu)
	var out []BindingNeed
	for a := range read {
		if !written[a] {
			out = append(out, BindingNeed{Asset: a, Scope: scopes[a]})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Asset < out[j].Asset })
	return out
}
