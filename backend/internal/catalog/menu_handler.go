package catalog

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/blob"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
)

// MenuHandler serves the menu editor. Owners of the restaurant and admins may
// edit; staff can only switch dishes in and out of stock (see Handler).
type MenuHandler struct {
	m        *MenuEditor
	verifier *auth.Verifier
	log      *slog.Logger
}

// NewMenuHandler wires the menu editor endpoints.
func NewMenuHandler(m *MenuEditor, v *auth.Verifier, log *slog.Logger) *MenuHandler {
	return &MenuHandler{m: m, verifier: v, log: log}
}

// Routes mounts the editor.
func (h *MenuHandler) Routes(r chi.Router) {
	r.Group(func(r chi.Router) {
		r.Use(h.verifier.Middleware(auth.RoleRestaurantOwner, auth.RoleAdmin))
		r.Post("/v1/restaurants/{id}/categories", h.createCategory)
		r.Put("/v1/restaurants/{id}/categories/order", h.orderCategories)
		r.Put("/v1/restaurants/{id}/categories/{categoryID}", h.updateCategory)
		r.Delete("/v1/restaurants/{id}/categories/{categoryID}", h.deleteCategory)
		r.Put("/v1/restaurants/{id}/categories/{categoryID}/order", h.orderItems)
		r.Post("/v1/restaurants/{id}/items", h.createItem)
		r.Put("/v1/restaurants/{id}/items/{itemID}", h.updateItem)
		r.Delete("/v1/restaurants/{id}/items/{itemID}", h.deleteItem)
		r.Put("/v1/restaurants/{id}/items/{itemID}/photo", h.setPhoto)
		r.Delete("/v1/restaurants/{id}/items/{itemID}/photo", h.removePhoto)
	})
}

// MediaRoutes serves stored photos from local disk in development. In
// production photos come from the CDN and this is not mounted.
func MediaRoutes(r chi.Router, store blob.Store) {
	r.Get("/media/*", func(w http.ResponseWriter, r *http.Request) {
		key := chi.URLParam(r, "*")
		if !strings.HasPrefix(key, "menu/") || !strings.HasSuffix(key, ".jpg") {
			http.NotFound(w, r)
			return
		}
		b, err := store.Get(r.Context(), key)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write(b)
	})
}

// canEdit: an owner of this restaurant or an admin.
func canEdit(r *http.Request, rid uuid.UUID) bool {
	c, ok := auth.FromContext(r.Context())
	return ok && (c.Has(auth.RoleAdmin) || c.HasScoped(auth.RoleRestaurantOwner, rid))
}

// ids reads the path's restaurant id (checking the caller may edit it) and
// any other ids named.
func (h *MenuHandler) ids(w http.ResponseWriter, r *http.Request, names ...string) ([]uuid.UUID, bool) {
	out := make([]uuid.UUID, 0, len(names)+1)
	for _, n := range append([]string{"id"}, names...) {
		id, err := uuid.Parse(chi.URLParam(r, n))
		if err != nil {
			httpx.Fail(w, http.StatusBadRequest, "invalid_request", n+" must be a UUID")
			return nil, false
		}
		out = append(out, id)
	}
	if !canEdit(r, out[0]) {
		httpx.Fail(w, http.StatusForbidden, "forbidden", "only the restaurant's owner can change the menu")
		return nil, false
	}
	return out, true
}

func (h *MenuHandler) reply(w http.ResponseWriter, status int, body any, err error) {
	var fe FieldErrors
	switch {
	case errors.As(err, &fe):
		httpx.FailFields(w, http.StatusUnprocessableEntity, "invalid_form", "some details need fixing", fe)
	case errors.Is(err, ErrNotFound):
		httpx.Fail(w, http.StatusNotFound, "not_found", "not found")
	case errors.Is(err, ErrInvalid):
		httpx.Fail(w, http.StatusBadRequest, "invalid_request", trimErr(err, ErrInvalid))
	case errors.Is(err, ErrConflict):
		httpx.Fail(w, http.StatusConflict, "conflict", trimErr(err, ErrConflict))
	case err != nil:
		h.log.Error("catalog: menu editor", "err", err)
		httpx.Fail(w, http.StatusInternalServerError, "internal", "could not save the change")
	case body == nil:
		w.WriteHeader(http.StatusNoContent)
	default:
		httpx.JSON(w, status, body)
	}
}

func (h *MenuHandler) createCategory(w http.ResponseWriter, r *http.Request) {
	ids, ok := h.ids(w, r)
	var in CategoryInput
	if !ok || !decodeJSON(w, r, &in) {
		return
	}
	id, err := h.m.CreateCategory(r.Context(), ids[0], in)
	h.reply(w, http.StatusCreated, map[string]uuid.UUID{"id": id}, err)
}

func (h *MenuHandler) updateCategory(w http.ResponseWriter, r *http.Request) {
	ids, ok := h.ids(w, r, "categoryID")
	var in CategoryInput
	if !ok || !decodeJSON(w, r, &in) {
		return
	}
	h.reply(w, 0, nil, h.m.UpdateCategory(r.Context(), ids[0], ids[1], in))
}

func (h *MenuHandler) deleteCategory(w http.ResponseWriter, r *http.Request) {
	if ids, ok := h.ids(w, r, "categoryID"); ok {
		h.reply(w, 0, nil, h.m.DeleteCategory(r.Context(), ids[0], ids[1]))
	}
}

type orderBody struct {
	IDs []uuid.UUID `json:"ids"`
}

func (h *MenuHandler) orderCategories(w http.ResponseWriter, r *http.Request) {
	ids, ok := h.ids(w, r)
	var b orderBody
	if !ok || !decodeJSON(w, r, &b) {
		return
	}
	h.reply(w, 0, nil, h.m.OrderCategories(r.Context(), ids[0], b.IDs))
}

func (h *MenuHandler) orderItems(w http.ResponseWriter, r *http.Request) {
	ids, ok := h.ids(w, r, "categoryID")
	var b orderBody
	if !ok || !decodeJSON(w, r, &b) {
		return
	}
	h.reply(w, 0, nil, h.m.OrderItems(r.Context(), ids[0], ids[1], b.IDs))
}

func (h *MenuHandler) createItem(w http.ResponseWriter, r *http.Request) {
	ids, ok := h.ids(w, r)
	var in ItemInput
	if !ok || !decodeJSON(w, r, &in) {
		return
	}
	id, err := h.m.SaveItem(r.Context(), ids[0], nil, in)
	h.reply(w, http.StatusCreated, map[string]uuid.UUID{"id": id}, err)
}

func (h *MenuHandler) updateItem(w http.ResponseWriter, r *http.Request) {
	ids, ok := h.ids(w, r, "itemID")
	var in ItemInput
	if !ok || !decodeJSON(w, r, &in) {
		return
	}
	id, err := h.m.SaveItem(r.Context(), ids[0], &ids[1], in)
	h.reply(w, http.StatusOK, map[string]uuid.UUID{"id": id}, err)
}

func (h *MenuHandler) deleteItem(w http.ResponseWriter, r *http.Request) {
	if ids, ok := h.ids(w, r, "itemID"); ok {
		h.reply(w, 0, nil, h.m.DeleteItem(r.Context(), ids[0], ids[1]))
	}
}

func (h *MenuHandler) setPhoto(w http.ResponseWriter, r *http.Request) {
	ids, ok := h.ids(w, r, "itemID")
	if !ok {
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxPhotoUpload+1))
	if err != nil || len(data) > MaxPhotoUpload {
		h.reply(w, 0, nil, FieldErrors{"photo": "size"})
		return
	}
	url, err := h.m.SetPhoto(r.Context(), ids[0], ids[1], data)
	h.reply(w, http.StatusOK, map[string]string{"image_url": url}, err)
}

func (h *MenuHandler) removePhoto(w http.ResponseWriter, r *http.Request) {
	if ids, ok := h.ids(w, r, "itemID"); ok {
		h.reply(w, 0, nil, h.m.RemovePhoto(r.Context(), ids[0], ids[1]))
	}
}
