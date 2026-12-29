package identity

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/people"
)

// Cards are names, phones and status for the fraud queues (#53).
func (s *Service) Cards(ctx context.Context, ids []uuid.UUID) ([]people.Person, error) {
	rows, err := s.q.UserCards(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]people.Person, len(rows))
	for i, r := range rows {
		out[i] = people.Person{ID: r.ID, Name: r.FullName, Phone: r.Phone, Status: r.Status}
	}
	return out, nil
}

// SetBlocked turns sign-in off or on for a customer or rider. Staff accounts
// are managed on the Staff page only. Deleted accounts stay deleted.
func (s *Service) SetBlocked(ctx context.Context, id uuid.UUID, blocked bool) error {
	rows, err := s.q.UserCards(ctx, []uuid.UUID{id})
	if err != nil {
		return err
	}
	if len(rows) == 0 || rows[0].Phone == "" {
		return newErr(http.StatusNotFound, "not_found", "no such customer or rider")
	}
	status := "active"
	if blocked {
		status = "disabled"
	}
	if rows[0].Status == status {
		return nil
	}
	return s.SetUserStatus(ctx, id, status)
}

func (h *Handler) cards(w http.ResponseWriter, r *http.Request) {
	var b struct {
		IDs []uuid.UUID `json:"ids"`
	}
	if !decode(w, r, &b) {
		return
	}
	if len(b.IDs) > 1000 {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", "at most 1000 ids")
		return
	}
	out, err := h.svc.Cards(r.Context(), b.IDs)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"users": out})
}

func (h *Handler) setBlocked(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", "id must be a UUID")
		return
	}
	var b struct {
		Blocked bool `json:"blocked"`
	}
	if !decode(w, r, &b) {
		return
	}
	if err := h.svc.SetBlocked(r.Context(), id, b.Blocked); err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]bool{"blocked": b.Blocked})
}
