package api

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

func widePNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for x := 0; x < w; x++ {
		for y := 0; y < h; y++ {
			img.Set(x, y, color.RGBA{R: uint8(x % 256), G: uint8(y % 256), B: 80, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// A non-square upload is centred-cropped, never stretched: both outputs are
// square and carry the cropped side as their dimension.
func TestProcessAvatarCropsToSquare(t *testing.T) {
	p256, p64, side, _, err := processAvatar(widePNG(t, 300, 100))
	if err != nil {
		t.Fatal(err)
	}
	if side != 100 {
		t.Fatalf("side = %d, want 100", side)
	}
	for name, raw := range map[string][]byte{"256": p256, "64": p64} {
		cfg, kind, err := image.DecodeConfig(bytes.NewReader(raw))
		if err != nil || kind != "png" {
			t.Fatalf("%s: %v %q", name, err, kind)
		}
		if cfg.Width != cfg.Height {
			t.Fatalf("%s is %dx%d, want square", name, cfg.Width, cfg.Height)
		}
		want := map[string]int{"256": 256, "64": 64}[name]
		if cfg.Width != want {
			t.Fatalf("%s is %d px, want %d", name, cfg.Width, want)
		}
	}
}

func TestProcessAvatarAcceptsJPEG(t *testing.T) {
	var buf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	if _, _, _, _, err := processAvatar(buf.Bytes()); err != nil {
		t.Fatalf("jpeg rejected: %v", err)
	}
}

func TestProcessAvatarRejectsWhatItCannotDraw(t *testing.T) {
	if _, _, _, _, err := processAvatar([]byte("not an image")); err == nil {
		t.Fatal("text was accepted as an image")
	}
	// A header-only PNG that claims a huge canvas must be refused before decode.
	huge := widePNG(t, 10, 10)
	huge[16], huge[17], huge[18], huge[19] = 0x00, 0x00, 0x10, 0x00
	if _, _, _, _, err := processAvatar(huge); err == nil {
		t.Fatal("oversized canvas was accepted")
	}
}

func TestAvatarHashIsContentAddressed(t *testing.T) {
	a := avatarHash([]byte("one"))
	b := avatarHash([]byte("one"))
	c := avatarHash([]byte("two"))
	if a != b || a == c {
		t.Fatalf("hash is not content-addressed: %s %s %s", a, b, c)
	}
	if len(a) != 64 {
		t.Fatalf("hash length %d", len(a))
	}
}
