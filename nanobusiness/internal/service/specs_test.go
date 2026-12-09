package service

import (
	"errors"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/kobeyoung81/nanosec/nanobusiness/internal/store"
)

func TestSpecImportPlan(t *testing.T) {
	cases := []struct {
		name       string
		existing   []store.SpecVersion
		checksum   string
		wantNumber int
		wantDup    bool
	}{
		{"empty library", nil, "sha256:a", 1, false},
		{"new bytes go on top", []store.SpecVersion{{Number: 1, Checksum: "sha256:a"}, {Number: 2, Checksum: "sha256:b"}}, "sha256:c", 3, false},
		{"same bytes as the newest", []store.SpecVersion{{Number: 1, Checksum: "sha256:a"}, {Number: 2, Checksum: "sha256:b"}}, "sha256:b", 2, true},
		{"same bytes as an older version", []store.SpecVersion{{Number: 1, Checksum: "sha256:a"}, {Number: 5, Checksum: "sha256:b"}}, "sha256:a", 1, true},
		{"unsorted input still finds the max", []store.SpecVersion{{Number: 5, Checksum: "sha256:b"}, {Number: 2, Checksum: "sha256:a"}}, "sha256:c", 6, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			number, dup := specImportPlan(c.existing, c.checksum)
			if number != c.wantNumber || dup != c.wantDup {
				t.Fatalf("got (%d,%v), want (%d,%v)", number, dup, c.wantNumber, c.wantDup)
			}
		})
	}
}

func TestSlugify(t *testing.T) {
	cases := map[string]string{
		"软件交付":        "",
		"交付 2 部":      "2",
		"Acme Team":   "acme-team",
		"acme-app_v2": "acme-app-v2",
		"  ---  ":     "",
	}
	for in, want := range cases {
		if got := slugify(in); got != want {
			t.Fatalf("slugify(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestUnitIDBase(t *testing.T) {
	cases := []struct{ name, spec, want string }{
		{"Acme Team", "software-dev", "acme-team"},
		{"软件交付", "software-dev", "software-dev"},
		{"交付 2 部", "software-dev", "2"},
	}
	for _, c := range cases {
		if got := unitIDBase(c.name, c.spec); got != c.want {
			t.Fatalf("unitIDBase(%q,%q) = %q, want %q", c.name, c.spec, got, c.want)
		}
	}
}

func TestAllocateUnitID(t *testing.T) {
	set := func(ids ...string) func(string) bool {
		m := map[string]bool{}
		for _, id := range ids {
			m[id] = true
		}
		return func(id string) bool { return m[id] }
	}
	cases := []struct {
		name      string
		requested string
		base      string
		live      func(string) bool
		taken     func(string) bool
		want      string
		wantErr   error
	}{
		{"requested and free", "acme", "software-dev", set(), set(), "acme", nil},
		{"requested held by a live unit", "acme", "software-dev", set("acme"), set("acme"), "", ErrUnitExists},
		{"requested held by a deleted unit gets a suffix", "acme", "software-dev", set(), set("acme"), "acme-2", nil},
		{"base is used when no request", "", "acme-team", set(), set(), "acme-team", nil},
		{"base taken shifts", "", "acme-team", set(), set("acme-team"), "acme-team-2", nil},
		{"invalid requested id", "软件", "software-dev", set(), set(), "", ErrUnitIDInvalid},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := allocateUnitID(c.requested, c.base, c.live, c.taken)
			if !errors.Is(err, c.wantErr) {
				t.Fatalf("err = %v, want %v", err, c.wantErr)
			}
			if err == nil && got != c.want {
				t.Fatalf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestUpgradeIsNoop(t *testing.T) {
	cases := []struct {
		name    string
		current string
		target  string
		want    bool
	}{
		{"different bytes", "sha256:a", "sha256:b", false},
		{"same bytes", "sha256:a", "sha256:a", true},
		{"unit has no version yet", "", "sha256:a", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := upgradeIsNoop(c.current, c.target); got != c.want {
				t.Fatalf("got %v, want %v", got, c.want)
			}
		})
	}
}

func TestUnitIDPattern(t *testing.T) {
	good := []string{"software-dev", "acme", "a", "team.api_v2", "x-2", "A1"}
	bad := []string{"", "-acme", "ac me", "acme/2", "名字", string(make([]byte, 70))}
	for _, id := range good {
		if !unitIDPattern.MatchString(id) {
			t.Fatalf("%q should be valid", id)
		}
	}
	for _, id := range bad {
		if unitIDPattern.MatchString(id) {
			t.Fatalf("%q should be invalid", id)
		}
	}
}

func TestUnitUpsertDocKeepsTheName(t *testing.T) {
	doc := unitUpsertDoc("u:1", "acme", "交付二部", "software-dev", 2, "u:1", time.Now())
	set, ok := doc["$set"].(bson.M)
	if !ok {
		t.Fatalf("no $set: %v", doc)
	}
	if _, present := set["name"]; present {
		t.Fatal("the update branch must not write name: a re-import would rename the unit")
	}
	insert, ok := doc["$setOnInsert"].(bson.M)
	if !ok || insert["name"] != "交付二部" {
		t.Fatalf("the insert branch must carry the name: %v", doc)
	}
}
