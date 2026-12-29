package ledger

// Sponsored listings (#46): catalog counts paid clicks; once a day is over
// the ledger books its total and takes it, with GST, from the restaurant's
// next payout.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/kaushik199501/food-delivery-app/backend/internal/ledger/ledgerdb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
)

// AdDay is one finished day of an ad.
type AdDay struct {
	CampaignID   uuid.UUID `json:"campaign_id"`
	RestaurantID uuid.UUID `json:"restaurant_id"`
	Day          string    `json:"day"` // 2027-01-31, India
	Clicks       int32     `json:"clicks"`
	SpendPaise   int64     `json:"spend_paise"`
}

// AdDays is catalog's side of billing ads.
type AdDays interface {
	Unbilled(ctx context.Context) ([]AdDay, error)
	Billed(ctx context.Context, days []AdDay) error
}

// adSpace names the ledger entry of a campaign's day, the same on every try.
var adSpace = uuid.MustParse("6f1d5a52-7a0a-4d0e-9a52-4f6f3c1e46ad")

// BillAds books every finished day catalog has waiting. Safe to repeat and to
// run twice at once: a day's entry can exist only once, and catalog hears
// about it only after it is booked.
func (s *Service) BillAds(ctx context.Context, src AdDays) error {
	for {
		days, err := src.Unbilled(ctx)
		if err != nil || len(days) == 0 {
			return err
		}
		for _, d := range days {
			if err := s.bookAdDay(ctx, d); err != nil {
				return err
			}
		}
		if err := src.Billed(ctx, days); err != nil {
			return err
		}
		if len(days) < 500 {
			return nil
		}
	}
}

// bookAdDay: Dr owed to the restaurant, Cr sponsored listings, Cr GST.
func (s *Service) bookAdDay(ctx context.Context, d AdDay) error {
	day, err := time.ParseInLocation(time.DateOnly, d.Day, kolkata)
	if err != nil || d.CampaignID == uuid.Nil || d.RestaurantID == uuid.Nil || d.SpendPaise <= 0 {
		return fmt.Errorf("%w: ad day %s %s", ErrBadEvent, d.CampaignID, d.Day)
	}
	gst := pct(d.SpendPaise, feesGSTBasisPoints)
	total := d.SpendPaise + gst
	id := uuid.NewSHA1(adSpace, []byte(d.CampaignID.String()+" "+d.Day))
	_, err = s.PostWith(ctx, KindAdSpend, id, fmt.Sprintf("Ads on %s: %d clicks", d.Day, d.Clicks), []Line{
		dr(accRestaurant(d.RestaurantID), total), cr(accAds, d.SpendPaise), cr(accGST, gst),
	}, func(ctx context.Context, q *ledgerdb.Queries) error {
		return q.InsertRestaurantLine(ctx, ledgerdb.InsertRestaurantLineParams{
			RestaurantID: d.RestaurantID, OrderID: id, OrderCode: "ADS-" + d.Day, Kind: "ads", At: day.Add(24*time.Hour - time.Second),
			CommissionPaise: d.SpendPaise, CommissionGstPaise: gst, NetPaise: -total,
		})
	})
	return err
}

// RunAdBilling bills finished days every 10 minutes until ctx ends. Catalog
// being down only delays it.
func (s *Service) RunAdBilling(ctx context.Context, src AdDays) {
	t := time.NewTicker(10 * time.Minute)
	defer t.Stop()
	for {
		if err := s.BillAds(ctx, src); err != nil && ctx.Err() == nil {
			s.log.Warn("ledger: billing ads; will retry", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// HTTPAds reads ad days from the catalog service.
type HTTPAds struct {
	BaseURL     string
	InternalKey string
	Client      *http.Client
}

// Unbilled lists finished days not billed yet.
func (c *HTTPAds) Unbilled(ctx context.Context) ([]AdDay, error) {
	var got struct {
		Days []AdDay `json:"days"`
	}
	err := c.call(ctx, http.MethodGet, "/internal/v1/ads/unbilled", nil, &got)
	return got.Days, err
}

// Billed tells catalog these days are booked.
func (c *HTTPAds) Billed(ctx context.Context, days []AdDay) error {
	return c.call(ctx, http.MethodPost, "/internal/v1/ads/billed", map[string]any{"days": days}, &struct{}{})
}

func (c *HTTPAds) call(ctx context.Context, method, path string, body, out any) error {
	var b bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&b).Encode(body); err != nil {
			return err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, &b)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(auth.InternalKeyHeader, c.InternalKey)
	hc := c.Client
	if hc == nil {
		hc = &http.Client{Timeout: 10 * time.Second}
	}
	res, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("catalog ads: status %d", res.StatusCode)
	}
	return json.NewDecoder(res.Body).Decode(out)
}
