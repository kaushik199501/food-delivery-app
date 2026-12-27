package httpx

import (
	"net/http"
	"strconv"
)

// Page is an offset page for admin lists. Lists ask the database for one row
// more than Limit, so HasMore needs no COUNT(*).
type Page struct {
	Limit  int
	Offset int
}

// ReadPage parses ?limit= (1-100, default 25) and ?offset= (default 0). On a
// bad value it writes a 400 and returns false.
func ReadPage(w http.ResponseWriter, r *http.Request) (Page, bool) {
	p := Page{Limit: 25}
	q := r.URL.Query()
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 100 {
			Fail(w, http.StatusBadRequest, "invalid_request", "limit must be between 1 and 100")
			return p, false
		}
		p.Limit = n
	}
	if v := q.Get("offset"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 || n > 100_000 {
			Fail(w, http.StatusBadRequest, "invalid_request", "offset must be between 0 and 100000")
			return p, false
		}
		p.Offset = n
	}
	return p, true
}

// Trim cuts the extra row asked for by a list query and reports whether it was there.
func Trim[T any](rows []T, p Page) ([]T, bool) {
	if len(rows) > p.Limit {
		return rows[:p.Limit], true
	}
	return rows, false
}
