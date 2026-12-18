package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"net/http"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	// avatarSide is the side of a profile's photo, in pixels: it is shown
	// small, and in every list.
	avatarSide = 256
	// avatarPixels is the largest image a photo is made from.
	avatarPixels = 60_000_000
)

// avatar makes a profile's photo from an image of the files: its middle,
// square and small, as a JPEG kept beside the profile's own files. It
// returns the photo's path, which has its content in its name, so that a
// new photo is never the old one in someone's cache.
func (s *Server) avatar(ctx context.Context, r *http.Request, handle, kind, path string) (string, error) {
	f, err := s.filesFor(r).Media(ctx, path)
	if err != nil {
		return "", err
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(f.Content))
	if err != nil {
		return "", fail(http.StatusBadRequest, fmt.Sprintf("%s isn't an image that Nexus opens (JPEG, PNG, GIF or WebP)", path))
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width*cfg.Height > avatarPixels {
		return "", fail(http.StatusBadRequest, fmt.Sprintf("%s has %dx%d pixels, more than Nexus opens", path, cfg.Width, cfg.Height))
	}
	src, _, err := image.Decode(bytes.NewReader(f.Content))
	if err != nil {
		return "", fail(http.StatusBadRequest, fmt.Sprintf("%s can't be opened as an image: %v", path, err))
	}
	// The middle of it, as wide as it is high.
	b := src.Bounds()
	side := min(b.Dx(), b.Dy())
	crop := image.Rect(0, 0, side, side).Add(image.Pt(b.Min.X+(b.Dx()-side)/2, b.Min.Y+(b.Dy()-side)/2))
	dst := image.NewRGBA(image.Rect(0, 0, avatarSide, avatarSide))
	draw.Draw(dst, dst.Bounds(), image.NewUniform(color.Black), image.Point{}, draw.Src)
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, crop, draw.Over, nil)
	var out bytes.Buffer
	if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: 88}); err != nil {
		return "", err
	}
	sum := sha256.Sum256(out.Bytes())
	name := "files/perfis/" + handle + "-" + hex.EncodeToString(sum[:4]) + ".jpg"
	if _, err := s.filesFor(r).Save(ctx, name, out.Bytes(), "image/jpeg"); err != nil {
		return "", err
	}
	return name, nil
}
