// Package people lets other services look accounts up in identity and block or
// unblock them (#53). It is for staff screens only.
package people

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
)

// ErrNotFound: no customer or rider account with this id, or it was deleted.
var ErrNotFound = errors.New("no such account")

// Person is an account as staff see it in a list.
type Person struct {
	ID     uuid.UUID `json:"id"`
	Name   string    `json:"name"`
	Phone  string    `json:"phone"`
	Status string    `json:"status"` // active, disabled, deleted
}

// Directory is identity as other services see it.
type Directory interface {
	Look(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]Person, error)
	// SetBlocked stops an account signing in, or lets it in again. An access
	// token already given out works for up to 15 minutes more.
	SetBlocked(ctx context.Context, id uuid.UUID, blocked bool) error
}

// HTTP calls identity's internal API.
type HTTP struct {
	BaseURL     string
	InternalKey string
	Client      *http.Client
}

func (h *HTTP) call(ctx context.Context, method, path string, in, out any) error {
	b, err := json.Marshal(in)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(h.BaseURL, "/")+path, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(auth.InternalKeyHeader, h.InternalKey)
	hc := h.Client
	if hc == nil {
		hc = &http.Client{Timeout: 5 * time.Second}
	}
	res, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return ErrNotFound
	}
	if res.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 300))
		return fmt.Errorf("identity %s: status %d: %s", path, res.StatusCode, msg)
	}
	return json.NewDecoder(res.Body).Decode(out)
}

// Look implements Directory, 500 ids at a time.
func (h *HTTP) Look(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]Person, error) {
	out := make(map[uuid.UUID]Person, len(ids))
	for start := 0; start < len(ids); start += 500 {
		var got struct {
			Users []Person `json:"users"`
		}
		if err := h.call(ctx, http.MethodPost, "/internal/v1/users/cards", map[string]any{"ids": ids[start:min(start+500, len(ids))]}, &got); err != nil {
			return nil, err
		}
		for _, p := range got.Users {
			out[p.ID] = p
		}
	}
	return out, nil
}

// SetBlocked implements Directory.
func (h *HTTP) SetBlocked(ctx context.Context, id uuid.UUID, blocked bool) error {
	var got map[string]any
	return h.call(ctx, http.MethodPut, "/internal/v1/users/"+id.String()+"/blocked", map[string]any{"blocked": blocked}, &got)
}
