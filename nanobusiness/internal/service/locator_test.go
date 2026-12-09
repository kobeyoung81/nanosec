package service

import (
	"testing"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/spec"
)

func TestLocatorValidate(t *testing.T) {
	ok := []spec.Locator{
		{Type: "inline"},
		{Type: "uri", URI: "https://git.example/x/design.md"},
		{Type: "uri", URI: "ssh://git@example/x.git"},
		{Type: "repo", Repo: &spec.RepoRef{URL: "git@gitee.com:org/app.git", Ref: "main"}},
		{Type: "artifact", Artifact: &spec.ArtifactRef{Space: "sp", ID: "w1", Seq: 2}},
	}
	for _, l := range ok {
		if err := l.Validate(); err != nil {
			t.Fatalf("%#v rejected: %v", l, err)
		}
	}
	bad := []spec.Locator{
		{Type: "uri", URI: "not-a-uri"},
		{Type: "uri", URI: "javascript:alert(1)"},
		{Type: "uri", URI: "https://user:secret@example/x"},
		{Type: "repo"},
		{Type: "artifact"},
		{Type: "artifact", Artifact: &spec.ArtifactRef{Space: "sp", Seq: -1}},
		{Type: "note"},
		{},
	}
	for _, l := range bad {
		if err := l.Validate(); err == nil {
			t.Fatalf("%#v accepted", l)
		}
	}
	if err := (spec.Locator{Type: "uri", URI: "https://x"}).ValidateWrite(); err == nil {
		t.Fatal("a uri must not be a write target")
	}
}

func TestLocatorCanonicalIsStable(t *testing.T) {
	a := spec.Locator{Type: "artifact", Artifact: &spec.ArtifactRef{Space: "sp", ID: "w1", Seq: 2}}
	b := spec.Locator{Artifact: &spec.ArtifactRef{Seq: 2, ID: "w1", Space: "sp"}, Type: "artifact"}
	if a.Canonical() != b.Canonical() {
		t.Fatalf("canonical differs: %s vs %s", a.Canonical(), b.Canonical())
	}
	c := spec.Locator{Type: "artifact", Artifact: &spec.ArtifactRef{Space: "sp", ID: "w1", Seq: 3}}
	if a.Canonical() == c.Canonical() {
		t.Fatal("seq must change the canonical form")
	}
}
