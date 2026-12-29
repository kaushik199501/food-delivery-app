package catalog

// Favourites (#34): restaurants and dishes a customer saved, and their own
// named collections of them.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/kaushik199501/food-delivery-app/backend/internal/catalog/catalogdb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
)

const (
	maxFavourites     = 500
	maxFavouriteLists = 30
	maxListName       = 40
)

// Favourites keeps what customers saved; svc says what is near and open.
type Favourites struct {
	db  catalogdb.DBTX
	q   *catalogdb.Queries
	svc *Service
}

// NewFavourites wires the favourites store.
func NewFavourites(db catalogdb.DBTX, svc *Service) *Favourites {
	return &Favourites{db: db, q: catalogdb.New(db), svc: svc}
}

// Favourite is one saved restaurant, or one saved dish at a restaurant.
type Favourite struct {
	ID uuid.UUID `json:"id"`
	// DeliversHere: the restaurant is among those near the point asked about.
	DeliversHere bool             `json:"delivers_here"`
	Restaurant   NearbyRestaurant `json:"restaurant"`
	Dish         *DishHit         `json:"dish,omitempty"`
}

// FavouriteList is a customer's own collection, by favourite id.
type FavouriteList struct {
	ID           uuid.UUID   `json:"id"`
	Name         string      `json:"name"`
	FavouriteIDs []uuid.UUID `json:"favourite_ids"`
}

// FavouritesPage is everything a customer saved, newest first.
type FavouritesPage struct {
	Favourites []Favourite     `json:"favourites"`
	Lists      []FavouriteList `json:"lists"`
}

// Page lists what the customer saved, with each restaurant as seen from
// lat/lng. The same few queries whatever the size.
func (s *Favourites) Page(ctx context.Context, user uuid.UUID, lat, lng float64) (FavouritesPage, error) {
	out := FavouritesPage{Favourites: []Favourite{}, Lists: []FavouriteList{}}
	lists, err := s.q.ListFavouriteLists(ctx, user)
	if err != nil {
		return out, err
	}
	for _, l := range lists {
		out.Lists = append(out.Lists, FavouriteList{ID: l.ID, Name: l.Name, FavouriteIDs: l.FavouriteIds})
	}
	rows, err := s.q.ListFavourites(ctx, user)
	if err != nil || len(rows) == 0 {
		return out, err
	}

	near, zone, err := s.svc.candidates(ctx, lat, lng, defaultRadiusM, "", maxCandidates)
	if err != nil {
		return out, err
	}
	byID := make(map[uuid.UUID]NearbyRestaurant, len(near))
	for _, r := range near {
		byID[r.ID] = r
	}
	var far []uuid.UUID
	seen := map[uuid.UUID]bool{}
	for _, f := range rows {
		if _, ok := byID[f.RestaurantID]; !ok && !seen[f.RestaurantID] {
			seen[f.RestaurantID] = true
			far = append(far, f.RestaurantID)
		}
	}
	if len(far) > 0 {
		found, err := s.q.ListRestaurantsByIDs(ctx, catalogdb.ListRestaurantsByIDsParams{Lat: lat, Lng: lng, Ids: far})
		if err != nil {
			return out, err
		}
		same := make([]catalogdb.ListNearbyRestaurantsRow, len(found))
		for i, r := range found {
			same[i] = catalogdb.ListNearbyRestaurantsRow(r)
		}
		more, err := s.svc.decorate(ctx, same, zone)
		if err != nil {
			return out, err
		}
		for _, r := range more {
			byID[r.ID] = r
		}
	}
	for _, f := range rows {
		r, ok := byID[f.RestaurantID]
		if !ok {
			continue // deleted between the two reads
		}
		fav := Favourite{ID: f.ID, DeliversHere: !seen[f.RestaurantID], Restaurant: r}
		if f.ItemID.Valid {
			fav.Dish = &DishHit{ID: f.ItemID.Bytes, Name: f.Name, Description: f.Description, PricePaise: f.PricePaise,
				IsVeg: f.IsVeg, IsAvailable: f.IsAvailable, ImageURL: f.ImageUrl, HasOptions: f.HasOptions}
		}
		out.Favourites = append(out.Favourites, fav)
	}
	return out, nil
}

// SetFavourite saves or removes a restaurant (or a dish, when dish is true).
// Doing either twice is fine, so the apps can retry.
func (s *Favourites) SetFavourite(ctx context.Context, user, id uuid.UUID, dish, on bool) error {
	if !on {
		if dish {
			return s.q.RemoveFavouriteItem(ctx, catalogdb.RemoveFavouriteItemParams{UserID: user, ItemID: id})
		}
		return s.q.RemoveFavouriteRestaurant(ctx, catalogdb.RemoveFavouriteRestaurantParams{UserID: user, RestaurantID: id})
	}
	n, err := s.q.CountFavourites(ctx, user)
	if err != nil {
		return err
	}
	if n >= maxFavourites {
		return fmt.Errorf("%w: you can save up to %d favourites; remove some first", ErrConflict, maxFavourites)
	}
	if dish {
		n, err = s.q.AddFavouriteItem(ctx, catalogdb.AddFavouriteItemParams{UserID: user, ItemID: id})
	} else {
		n, err = s.q.AddFavouriteRestaurant(ctx, catalogdb.AddFavouriteRestaurantParams{UserID: user, RestaurantID: id})
	}
	return found(n, err)
}

func found(n int64, err error) error {
	if err == nil && n == 0 {
		return ErrNotFound
	}
	return err
}

func cleanListName(name string) (string, error) {
	name = strings.Join(strings.Fields(name), " ")
	if n := len([]rune(name)); n < 1 || n > maxListName {
		return "", fmt.Errorf("%w: a collection's name needs 1 to %d letters", ErrInvalid, maxListName)
	}
	return name, nil
}

func nameTaken(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		return fmt.Errorf("%w: you already have a collection with this name", ErrConflict)
	}
	return err
}

// CreateFavouriteList starts an empty collection.
func (s *Favourites) CreateFavouriteList(ctx context.Context, user uuid.UUID, name string) (FavouriteList, error) {
	name, err := cleanListName(name)
	if err != nil {
		return FavouriteList{}, err
	}
	n, err := s.q.CountFavouriteLists(ctx, user)
	if err != nil {
		return FavouriteList{}, err
	}
	if n >= maxFavouriteLists {
		return FavouriteList{}, fmt.Errorf("%w: you can have up to %d collections; delete one first", ErrConflict, maxFavouriteLists)
	}
	id, err := s.q.CreateFavouriteList(ctx, catalogdb.CreateFavouriteListParams{UserID: user, Name: name})
	if err != nil {
		return FavouriteList{}, nameTaken(err)
	}
	return FavouriteList{ID: id, Name: name, FavouriteIDs: []uuid.UUID{}}, nil
}

// RenameFavouriteList renames one of the customer's collections.
func (s *Favourites) RenameFavouriteList(ctx context.Context, user, id uuid.UUID, name string) error {
	name, err := cleanListName(name)
	if err != nil {
		return err
	}
	n, err := s.q.RenameFavouriteList(ctx, catalogdb.RenameFavouriteListParams{ID: id, UserID: user, Name: name})
	return found(n, nameTaken(err))
}

// SetInFavouriteList puts a favourite in a collection or takes it out.
func (s *Favourites) SetInFavouriteList(ctx context.Context, user, list, favourite uuid.UUID, in bool) error {
	if !in {
		return s.q.RemoveFromFavouriteList(ctx, catalogdb.RemoveFromFavouriteListParams{UserID: user, ListID: list, FavouriteID: favourite})
	}
	n, err := s.q.AddToFavouriteList(ctx, catalogdb.AddToFavouriteListParams{UserID: user, ListID: list, FavouriteID: favourite})
	return found(n, err)
}

// favouritesDataSQL is the catalog part of "Download my data" (#31).
const favouritesDataSQL = `SELECT json_build_object(
  'favourites', coalesce((SELECT json_agg(json_build_object('restaurant', r.name, 'dish', i.name, 'saved_at', f.created_at) ORDER BY f.created_at DESC)
      FROM catalog.favourites f JOIN catalog.restaurants r ON r.id = f.restaurant_id LEFT JOIN catalog.menu_items i ON i.id = f.item_id
      WHERE f.user_id = $1), '[]'),
  'collections', coalesce((SELECT json_agg(json_build_object('name', l.name, 'created_at', l.created_at) ORDER BY l.created_at)
      FROM catalog.favourite_lists l WHERE l.user_id = $1), '[]'),
  'ads_opened', coalesce((SELECT json_agg(json_build_object('restaurant', r.name, 'at', a.created_at) ORDER BY a.created_at DESC)
      FROM catalog.ad_clicks a JOIN catalog.restaurants r ON r.id = a.restaurant_id WHERE a.user_id = $1), '[]'))`

// MyData is the catalog part of "Download my data" as JSON.
func (s *Favourites) MyData(ctx context.Context, user uuid.UUID) (json.RawMessage, error) {
	var out json.RawMessage
	err := s.db.QueryRow(ctx, favouritesDataSQL, user).Scan(&out)
	return out, err
}

// EraseCustomer removes a deleted account's favourites and unties its ad taps (privacy.RunErasures).
func EraseCustomer(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	for _, q := range []string{`DELETE FROM catalog.favourites WHERE user_id = $1`, `DELETE FROM catalog.favourite_lists WHERE user_id = $1`,
		`UPDATE catalog.ad_clicks SET user_id = NULL WHERE user_id = $1`} {
		if _, err := tx.Exec(ctx, q, id); err != nil {
			return err
		}
	}
	return nil
}

// FavouriteRoutes mounts a customer's favourites on r.
func (h *Handler) FavouriteRoutes(r chi.Router, f *Favourites) {
	r.Group(func(r chi.Router) {
		r.Use(h.verifier.Middleware(auth.RoleCustomer))
		r.Get("/v1/favourites", func(w http.ResponseWriter, r *http.Request) {
			lat, lng, msg := latLng(r.URL.Query())
			if msg != "" {
				httpx.Fail(w, http.StatusBadRequest, "invalid_request", msg)
				return
			}
			page, err := f.Page(r.Context(), customer(r), lat, lng)
			w.Header().Set("Cache-Control", "no-store")
			h.done(w, err, page)
		})
		r.Get("/v1/favourites/my-data", func(w http.ResponseWriter, r *http.Request) {
			out, err := f.MyData(r.Context(), customer(r))
			w.Header().Set("Cache-Control", "no-store")
			h.done(w, err, out)
		})
		for path, dish := range map[string]bool{"/v1/favourites/restaurants/{id}": false, "/v1/favourites/dishes/{id}": true} {
			r.Put(path, h.onID(func(r *http.Request, id uuid.UUID) error {
				return f.SetFavourite(r.Context(), customer(r), id, dish, true)
			}))
			r.Delete(path, h.onID(func(r *http.Request, id uuid.UUID) error {
				return f.SetFavourite(r.Context(), customer(r), id, dish, false)
			}))
		}
		r.Post("/v1/favourites/lists", func(w http.ResponseWriter, r *http.Request) {
			var b struct {
				Name string `json:"name"`
			}
			if !decodeJSON(w, r, &b) {
				return
			}
			l, err := f.CreateFavouriteList(r.Context(), customer(r), b.Name)
			h.done(w, err, l)
		})
		r.Put("/v1/favourites/lists/{id}", func(w http.ResponseWriter, r *http.Request) {
			var b struct {
				Name string `json:"name"`
			}
			if !decodeJSON(w, r, &b) {
				return
			}
			h.onID(func(r *http.Request, id uuid.UUID) error {
				return f.RenameFavouriteList(r.Context(), customer(r), id, b.Name)
			})(w, r)
		})
		r.Delete("/v1/favourites/lists/{id}", h.onID(func(r *http.Request, id uuid.UUID) error {
			return f.q.DeleteFavouriteList(r.Context(), catalogdb.DeleteFavouriteListParams{ID: id, UserID: customer(r)})
		}))
		inList := func(in bool) http.HandlerFunc {
			return h.onID(func(r *http.Request, id uuid.UUID) error {
				fav, err := uuid.Parse(chi.URLParam(r, "favouriteID"))
				if err != nil {
					return fmt.Errorf("%w: favouriteID must be a UUID", ErrInvalid)
				}
				return f.SetInFavouriteList(r.Context(), customer(r), id, fav, in)
			})
		}
		r.Put("/v1/favourites/lists/{id}/{favouriteID}", inList(true))
		r.Delete("/v1/favourites/lists/{id}/{favouriteID}", inList(false))
	})
}

// customer is the signed-in caller; the middleware has checked the token.
func customer(r *http.Request) uuid.UUID {
	c, _ := auth.FromContext(r.Context())
	id, _ := c.UserID()
	return id
}

// onID runs a change named by the {id} in the path and answers 204.
func (h *Handler) onID(do func(r *http.Request, id uuid.UUID) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := uuid.Parse(chi.URLParam(r, "id"))
		if err != nil {
			httpx.Fail(w, http.StatusBadRequest, "invalid_request", "id must be a UUID")
			return
		}
		if err := do(r, id); err != nil {
			h.done(w, err, nil)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}
