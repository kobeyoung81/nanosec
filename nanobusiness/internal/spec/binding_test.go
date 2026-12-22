package spec

import "testing"

func TestNormalizeMediaType(t *testing.T) {
	cases := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{"", "", false},
		{"markdown", "text/markdown", false},
		{"md", "text/markdown", false},
		{"json", "application/json", false},
		{"text", "text/plain", false},
		{"text/markdown", "text/markdown", false},
		{"application/vnd.git", "application/vnd.git", false},
		{"not-a-mime", "", true},
		{"text/", "", true},
		{"/plain", "", true},
		{"text/markdown; charset=utf-8", "", true},
	}
	for _, c := range cases {
		got, err := NormalizeMediaType(c.in)
		if c.wantErr {
			if err == nil {
				t.Fatalf("NormalizeMediaType(%q) = %q, want an error", c.in, got)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Fatalf("NormalizeMediaType(%q) = %q, %v; want %q", c.in, got, err, c.want)
		}
	}
}

func TestValidateWrite_RefusesURI(t *testing.T) {
	loc := Locator{Type: "uri", URI: "https://example.test/out.md"}
	if err := loc.ValidateWrite(); err == nil {
		t.Fatal("uri must not be a write target")
	}
}
