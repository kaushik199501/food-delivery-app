package catalog

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/kaushik199501/food-delivery-app/backend/internal/catalog/catalogdb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/blob"
)

// BannerAdmin lets admins manage the home banners. Every change drops the
// cached banner list so customers see it within a request.
type BannerAdmin struct {
	q       *catalogdb.Queries
	catalog *Service
	media   blob.Store
	baseURL string
	log     *slog.Logger
}

// NewBannerAdmin wires banner management; media is the public photo store.
func NewBannerAdmin(db DB, catalog *Service, media blob.Store, baseURL string, log *slog.Logger) *BannerAdmin {
	return &BannerAdmin{q: catalogdb.New(db), catalog: catalog, media: media, baseURL: strings.TrimRight(baseURL, "/"), log: log}
}

// BannerTargets lists what a banner can open.
var BannerTargets = []string{"restaurant", "cuisine", "collection", "search"}

// BannerInput is what the admin form sends.
type BannerInput struct {
	Title      string     `json:"title"`
	Subtitle   string     `json:"subtitle"`
	TargetKind string     `json:"target_kind"`
	Target     string     `json:"target"`
	StartsAt   *time.Time `json:"starts_at"`
	EndsAt     *time.Time `json:"ends_at"`
	IsActive   bool       `json:"is_active"`
}

// AdminBanner is a banner as the admin list shows it.
type AdminBanner struct {
	Banner
	IsActive bool `json:"is_active"`
	// LiveNow: active and inside its dates.
	LiveNow bool `json:"live_now"`
}

func (b *BannerAdmin) clean(ctx context.Context, in *BannerInput) (FieldErrors, error) {
	bad := FieldErrors{}
	var ok bool
	if in.Title, ok = trimmed(in.Title, 2, 60); !ok {
		bad["title"] = "length"
	}
	if in.Subtitle, ok = trimmed(in.Subtitle, 0, 120); !ok {
		bad["subtitle"] = "length"
	}
	in.Target = strings.TrimSpace(in.Target)
	switch in.TargetKind {
	case "restaurant":
		if in.Target == "" {
			bad["target"] = "required"
			break
		}
		id, err := uuid.Parse(in.Target)
		if err != nil {
			bad["target"] = "format"
			break
		}
		if _, err := b.q.GetRestaurant(ctx, id); errors.Is(err, pgx.ErrNoRows) {
			bad["target"] = "not_found"
		} else if err != nil {
			return nil, err
		}
	case "collection":
		if _, ok := CollectionFilters(in.Target); !ok {
			bad["target"] = "format"
		}
	case "cuisine", "search":
		in.Target = strings.ToLower(in.Target)
		if !textLen(in.Target, 1, 80) {
			bad["target"] = "length"
		}
	default:
		bad["target_kind"] = "required"
	}
	if in.StartsAt != nil && in.EndsAt != nil && !in.StartsAt.Before(*in.EndsAt) {
		bad["ends_at"] = "range"
	}
	return bad, nil
}

func tsArg(t *time.Time) pgtype.Timestamptz {
	if t == nil {
		return pgtype.Timestamptz{}
	}
	return pgtype.Timestamptz{Time: *t, Valid: true}
}

// List returns every banner in display order.
func (b *BannerAdmin) List(ctx context.Context) ([]AdminBanner, error) {
	rows, err := b.q.ListBanners(ctx)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	out := make([]AdminBanner, len(rows))
	for i, r := range rows {
		bn := Banner{ID: r.ID, Title: r.Title, Subtitle: r.Subtitle, ImageURL: r.ImageUrl, TargetKind: r.TargetKind,
			Target: r.Target, StartsAt: tsPtr(r.StartsAt), EndsAt: tsPtr(r.EndsAt)}
		out[i] = AdminBanner{Banner: bn, IsActive: r.IsActive, LiveNow: r.IsActive && bn.liveAt(now)}
	}
	return out, nil
}

// Create adds a banner at the end of the list.
func (b *BannerAdmin) Create(ctx context.Context, in BannerInput) (uuid.UUID, error) {
	bad, err := b.clean(ctx, &in)
	if err != nil {
		return uuid.Nil, err
	}
	if len(bad) > 0 {
		return uuid.Nil, bad
	}
	id, err := b.q.CreateBanner(ctx, catalogdb.CreateBannerParams{
		Title: in.Title, Subtitle: in.Subtitle, TargetKind: in.TargetKind, Target: in.Target,
		StartsAt: tsArg(in.StartsAt), EndsAt: tsArg(in.EndsAt), IsActive: in.IsActive,
	})
	if err != nil {
		return uuid.Nil, err
	}
	return id, b.catalog.InvalidateBanners(ctx)
}

// Update replaces a banner's text, target, dates and switch.
func (b *BannerAdmin) Update(ctx context.Context, id uuid.UUID, in BannerInput) error {
	bad, err := b.clean(ctx, &in)
	if err != nil {
		return err
	}
	if len(bad) > 0 {
		return bad
	}
	n, err := b.q.UpdateBanner(ctx, catalogdb.UpdateBannerParams{
		ID: id, Title: in.Title, Subtitle: in.Subtitle, TargetKind: in.TargetKind, Target: in.Target,
		StartsAt: tsArg(in.StartsAt), EndsAt: tsArg(in.EndsAt), IsActive: in.IsActive,
	})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return b.catalog.InvalidateBanners(ctx)
}

// Delete removes a banner and its picture.
func (b *BannerAdmin) Delete(ctx context.Context, id uuid.UUID) error {
	url, err := b.q.DeleteBanner(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	b.dropImage(ctx, url)
	return b.catalog.InvalidateBanners(ctx)
}

// Order sets the display order.
func (b *BannerAdmin) Order(ctx context.Context, ids []uuid.UUID) error {
	if len(ids) == 0 || len(ids) > 100 {
		return fmt.Errorf("%w: send the banner ids in order", ErrInvalid)
	}
	if _, err := b.q.OrderBanners(ctx, ids); err != nil {
		return err
	}
	return b.catalog.InvalidateBanners(ctx)
}

// SetImage stores a banner picture (1200 px JPEG) and returns its address.
func (b *BannerAdmin) SetImage(ctx context.Context, id uuid.UUID, data []byte) (string, error) {
	old, err := b.q.GetBannerImage(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	img, err := shrinkTo(data, bannerMaxSide)
	if errors.Is(err, errBadPhoto) {
		return "", FieldErrors{"image": "type"}
	}
	if err != nil {
		return "", err
	}
	key := fmt.Sprintf("banners/%s-%s.jpg", id, uuid.NewString()[:8])
	if err := b.media.Put(ctx, key, "image/jpeg", img); err != nil {
		return "", err
	}
	url := b.baseURL + "/" + key
	if _, err := b.q.SetBannerImage(ctx, catalogdb.SetBannerImageParams{ID: id, ImageUrl: url}); err != nil {
		_ = b.media.Delete(ctx, key)
		return "", err
	}
	b.dropImage(ctx, old)
	return url, b.catalog.InvalidateBanners(ctx)
}

func (b *BannerAdmin) dropImage(ctx context.Context, url string) {
	key, ok := strings.CutPrefix(url, b.baseURL+"/")
	if !ok || url == "" {
		return
	}
	if err := b.media.Delete(ctx, key); err != nil {
		b.log.Warn("banners: old image not deleted", "key", key, "err", err)
	}
}
