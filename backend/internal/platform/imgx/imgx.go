// Package imgx re-encodes uploaded photos: JPEG, at most a given size on the
// long side, quality 80. That keeps them small for slow phones and drops any
// location or camera data hidden in the original file.
package imgx

import (
	"bytes"
	"errors"
	"image"
	"image/jpeg"
	_ "image/png" // decoders for uploads
	"net/http"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// MaxPixels refuses decompression bombs before decoding.
const MaxPixels = 40_000_000

// ErrBad means the upload isn't a usable JPEG, PNG or WebP photo.
var ErrBad = errors.New("imgx: not a usable photo")

// Shrink re-encodes an image as JPEG with at most maxSide px on the long side.
func Shrink(data []byte, maxSide int) ([]byte, error) {
	switch http.DetectContentType(data) {
	case "image/jpeg", "image/png", "image/webp":
	default:
		return nil, ErrBad
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width < 100 || cfg.Height < 100 || cfg.Width*cfg.Height > MaxPixels {
		return nil, ErrBad
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, ErrBad
	}
	w, h := cfg.Width, cfg.Height
	if w > maxSide || h > maxSide {
		if w >= h {
			h, w = h*maxSide/w, maxSide
		} else {
			w, h = w*maxSide/h, maxSide
		}
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	// White behind transparent PNGs instead of black.
	draw.Draw(dst, dst.Bounds(), image.White, image.Point{}, draw.Src)
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Over, nil)
	var out bytes.Buffer
	if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: 80}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
