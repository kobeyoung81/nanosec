package model

import "testing"

func TestAvatarValidate(t *testing.T) {
	cases := []struct {
		name string
		in   *Avatar
		ok   bool
	}{
		{"nil clears", nil, true},
		{"atlas", &Avatar{Kind: "atlas", Style: "crest", Icon: "07"}, true},
		{"upload", &Avatar{Kind: "upload", Hash: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"}, true},
		{"unknown style", &Avatar{Kind: "atlas", Style: "vaporwave", Icon: "07"}, false},
		{"icon must be two digits", &Avatar{Kind: "atlas", Style: "crest", Icon: "7"}, false},
		{"short hash", &Avatar{Kind: "upload", Hash: "abc"}, false},
		{"unknown kind", &Avatar{Kind: "emoji", Style: "crest", Icon: "07"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.in.Validate()
			if (err == nil) != tc.ok {
				t.Fatalf("Validate() = %v, want ok=%v", err, tc.ok)
			}
		})
	}
}

// The two shapes never carry each other's fields: a stale style must not survive
// a switch to an upload, or the renderer would build the wrong URL.
func TestAvatarValidateNormalisesFields(t *testing.T) {
	a := &Avatar{Kind: "upload", Style: "neon", Icon: "01", Hash: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"}
	if err := a.Validate(); err != nil {
		t.Fatal(err)
	}
	if a.Style != "" || a.Icon != "" {
		t.Fatalf("upload kept atlas fields: %+v", a)
	}
	b := &Avatar{Kind: "atlas", Style: "ink", Icon: "36", Hash: "deadbeef"}
	if err := b.Validate(); err != nil {
		t.Fatal(err)
	}
	if b.Hash != "" {
		t.Fatalf("atlas kept a hash: %+v", b)
	}
}
