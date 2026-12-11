package buildinfo

import "testing"

func TestBuildID(t *testing.T) {
	const sha = "9252c9b9b35f63dcec0bc081fde3ec19024bd6d7"
	cases := []struct {
		version, commit, want string
	}{
		{"dev", "none", "dev"},
		{"dev", "", "dev"},
		{"dev-9970a94", sha, "dev-" + sha},
		{"v1.2.0-rc.3-abc1234", sha, "v1.2.0-rc.3-" + sha},
		{"", sha, sha},
		{"dev", "ABC", "dev"},
	}
	for _, c := range cases {
		if got := normalize(c.version, c.commit); got != c.want {
			t.Fatalf("normalize(%q,%q) = %q, want %q", c.version, c.commit, got, c.want)
		}
	}
}
