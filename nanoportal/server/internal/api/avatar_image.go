package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	"image/draw"
	_ "image/jpeg"
	"image/png"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	// maxAvatarBytes is the request cap the handler enforces before decoding.
	maxAvatarBytes = 2 << 20
	// maxAvatarPixels bounds the decode itself: a tiny file can claim a huge
	// canvas, and decompressing it is the attack.
	maxAvatarPixels = 4096 * 4096
)

// processAvatar turns one upload into the two sizes the UI asks for. It always
// crops to a centred square first, so the caller never has to reason about
// aspect ratio, and it re-encodes to PNG, which drops EXIF and any other metadata
// the original carried.
func processAvatar(data []byte) (png256, png64 []byte, width, height int, err error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, nil, 0, 0, fmt.Errorf("unsupported image: %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > maxAvatarPixels {
		return nil, nil, 0, 0, fmt.Errorf("image is too large to decode")
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, nil, 0, 0, fmt.Errorf("unsupported image: %w", err)
	}

	b := img.Bounds()
	side := b.Dx()
	if b.Dy() < side {
		side = b.Dy()
	}
	off := image.Point{X: b.Min.X + (b.Dx()-side)/2, Y: b.Min.Y + (b.Dy()-side)/2}
	square := image.NewRGBA(image.Rect(0, 0, side, side))
	draw.Draw(square, square.Bounds(), img, off, draw.Src)

	scaled := func(size int) ([]byte, error) {
		dst := image.NewRGBA(image.Rect(0, 0, size, size))
		xdraw.CatmullRom.Scale(dst, dst.Bounds(), square, square.Bounds(), draw.Src, nil)
		var buf bytes.Buffer
		if err := png.Encode(&buf, dst); err != nil {
			return nil, err
		}
		return buf.Bytes(), nil
	}
	if png256, err = scaled(256); err != nil {
		return nil, nil, 0, 0, err
	}
	if png64, err = scaled(64); err != nil {
		return nil, nil, 0, 0, err
	}
	return png256, png64, side, side, nil
}

// avatarHash keys a stored portrait; it is the digest of what is served.
func avatarHash(png256 []byte) string {
	sum := sha256.Sum256(png256)
	return hex.EncodeToString(sum[:])
}
