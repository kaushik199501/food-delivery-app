package catalog

import "github.com/kaushik199501/food-delivery-app/backend/internal/platform/imgx"

// Dish photos are re-encoded on upload (see imgx): at most 800 px on the
// long side, banners 1200 px.
const (
	MaxPhotoUpload = 10 << 20
	photoMaxSide   = 800  // dish photos
	bannerMaxSide  = 1200 // home banners are wide
)

var errBadPhoto = imgx.ErrBad

// shrinkPhoto turns an uploaded JPEG, PNG or WebP into a dish-sized JPEG.
func shrinkPhoto(data []byte) ([]byte, error) { return shrinkTo(data, photoMaxSide) }

func shrinkTo(data []byte, maxSide int) ([]byte, error) { return imgx.Shrink(data, maxSide) }
