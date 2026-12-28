// Package geo holds small geometry helpers shared by services.
package geo

import "math"

// DistanceM is the great-circle distance in metres between two points.
func DistanceM(lat1, lng1, lat2, lng2 float64) int {
	const r = 6371000.0
	rad := math.Pi / 180
	dLat := (lat2 - lat1) * rad
	dLng := (lng2 - lng1) * rad
	a := math.Sin(dLat/2)*math.Sin(dLat/2) + math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Sin(dLng/2)*math.Sin(dLng/2)
	return int(math.Round(2 * r * math.Asin(math.Sqrt(a))))
}

// Valid reports whether a point is a real coordinate (not 0,0 and in range).
func Valid(lat, lng float64) bool {
	return lat >= -90 && lat <= 90 && lng >= -180 && lng <= 180 && !(lat == 0 && lng == 0)
}

// Point is a latitude/longitude pair.
type Point struct {
	Lat float64 `json:"lat"`
	Lng float64 `json:"lng"`
}

// ETAMinutes is our delivery time estimate: cooking time, about 4 minutes per
// km in city traffic (rounded up), and 5 minutes for pickup and handover.
// Catalog (home list) and orders (checkout) both use it, so they agree.
func ETAMinutes(prepMinutes, distanceM int) int {
	return prepMinutes + (distanceM*4+999)/1000 + 5
}
