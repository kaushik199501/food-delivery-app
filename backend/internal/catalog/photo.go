package catalog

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

// Dish photos are re-encoded on upload: at most 800 px on the long side,
// JPEG quality 80. That keeps menus fast on slow phones and drops any
// location or camera data hidden in the original file.
const (
	MaxPhotoUpload = 10 << 20
	photoMaxSide   = 800
	maxPixels      = 40_000_000 // refuse decompression bombs before decoding
)

var errBadPhoto = errors.New("catalog: not a usable photo")

// shrinkPhoto turns an uploaded JPEG, PNG or WebP into a small JPEG.
func shrinkPhoto(data []byte) ([]byte, error) {
	switch http.DetectContentType(data) {
	case "image/jpeg", "image/png", "image/webp":
	default:
		return nil, errBadPhoto
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width < 100 || cfg.Height < 100 || cfg.Width*cfg.Height > maxPixels {
		return nil, errBadPhoto
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, errBadPhoto
	}
	w, h := cfg.Width, cfg.Height
	if w > photoMaxSide || h > photoMaxSide {
		if w >= h {
			h, w = h*photoMaxSide/w, photoMaxSide
		} else {
			w, h = w*photoMaxSide/h, photoMaxSide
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
