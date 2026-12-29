package catalog

// Sponsored listings (#46). A restaurant sets what it pays at most for one
// click and for one day. Among the restaurants a customer could order from
// right now, the ads with the best bid × rating win a place marked "Ad"; the
// price of a click is only what it takes to beat the next one. A click is
// charged once per visitor and day, never past the day's budget, and the
// ledger takes the finished day's total from the restaurant's payout.

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/kaushik199501/food-delivery-app/backend/internal/catalog/catalogdb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/settings"
)

// Where an ad can show.
const (
	AdHome   = "home"
	AdSearch = "search"
)

const (
	adTokenTTL      = time.Hour
	adListTTL       = 30 * time.Second
	adRepeat        = 24 * time.Hour // one paid click per visitor and ad in this time
	maxAddressPaid  = 20             // paid clicks from one address in that time
	adOrderWindow   = 24 * time.Hour // an order this soon after a click counts as a result
	adClicksKept    = 90 * 24 * time.Hour
	adClicksPerDay  = 5                // a day's budget covers at least this many clicks
	adBillAfter     = 10 * time.Minute // past midnight, for clicks still being saved
	adResultDays    = 30
	adShownFlush    = 15 * time.Second
	maxAdDaysAhead  = 90
	maxAdNote       = 200
	maxBilledPerAsk = 500
)

// AdRules is the catalog settings row "ads".
type AdRules struct {
	Enabled        bool  `json:"enabled"`
	MinBidPaise    int64 `json:"min_bid_paise"`
	MaxBidPaise    int64 `json:"max_bid_paise"`
	MinBudgetPaise int64 `json:"min_budget_paise"` // a day
	MaxBudgetPaise int64 `json:"max_budget_paise"`
	HomeSlots      int   `json:"home_slots"`
	SearchSlots    int   `json:"search_slots"`
}

// DefaultAdRules apply until our team saves others.
func DefaultAdRules() AdRules {
	return AdRules{Enabled: true, MinBidPaise: 200, MaxBidPaise: 5000, MinBudgetPaise: 10000, MaxBudgetPaise: 1000000, HomeSlots: 2, SearchSlots: 1}
}

// Validate keeps the rules sensible.
func (r AdRules) Validate() error {
	switch {
	case r.MinBidPaise < 50 || r.MaxBidPaise > 50000 || r.MinBidPaise > r.MaxBidPaise:
		return errors.New("a click costs ₹0.50 to ₹500, lowest first")
	case r.MinBudgetPaise < adClicksPerDay*r.MinBidPaise || r.MaxBudgetPaise > 10000000 || r.MinBudgetPaise > r.MaxBudgetPaise:
		return fmt.Errorf("a day's budget is at least %d clicks and at most ₹1,00,000, lowest first", adClicksPerDay)
	case r.HomeSlots < 0 || r.HomeSlots > 4 || r.SearchSlots < 0 || r.SearchSlots > 3:
		return errors.New("0 to 4 ads on home and 0 to 3 in search")
	}
	return nil
}

// Ad is a paid place in a list. Token comes back when it is tapped.
type Ad struct {
	Restaurant NearbyRestaurant `json:"restaurant"`
	Token      string           `json:"token"`
}

// Ads runs the campaigns.
type Ads struct {
	db    adsDB
	q     *catalogdb.Queries
	key   []byte
	rules *settings.Store[AdRules]
	log   *slog.Logger
	now   func() time.Time

	mu   sync.Mutex
	live []catalogdb.LiveAdsRow
	at   time.Time
	ok   bool

	shownMu sync.Mutex
	shown   map[adDay]int64
}

type adsDB interface {
	catalogdb.DBTX
	Begin(ctx context.Context) (pgx.Tx, error)
}

type adDay struct {
	campaign uuid.UUID
	day      string
}

// NewAds wires sponsored listings into svc. secret signs what a tap sends back.
func NewAds(db adsDB, svc *Service, secret string, log *slog.Logger) *Ads {
	q := catalogdb.New(db)
	if secret == "" { // development without a key: old links stop counting after a restart
		secret = uuid.NewString()
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte("catalog ads v1"))
	a := &Ads{db: db, q: q, key: mac.Sum(nil), log: log, now: time.Now, shown: map[adDay]int64{}}
	a.rules = settings.New("ads", settings.Backend{
		Get: q.GetSetting,
		Put: func(ctx context.Context, key string, value []byte, by uuid.NullUUID) error {
			return q.PutSetting(ctx, catalogdb.PutSettingParams{Key: key, Value: value, UpdatedBy: pgtype.UUID{Bytes: by.UUID, Valid: by.Valid}})
		},
	}, DefaultAdRules, adListTTL, log)
	svc.ads = a
	return a
}

// today is the calendar day in India.
func (a *Ads) today() time.Time { return dayOf(a.now()) }

func dayOf(t time.Time) time.Time {
	t = t.In(Kolkata)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

func pgDay(t time.Time) pgtype.Date { return pgtype.Date{Time: t, Valid: true} }

// ---------- Choosing ads ----------

func (a *Ads) liveNow(ctx context.Context) ([]catalogdb.LiveAdsRow, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.ok && a.now().Sub(a.at) < adListTTL {
		return a.live, nil
	}
	rows, err := a.q.LiveAds(ctx, pgDay(a.today()))
	if err != nil {
		return nil, err
	}
	a.live, a.at, a.ok = rows, a.now(), true
	return rows, nil
}

func (a *Ads) forget() {
	a.mu.Lock()
	a.ok = false
	a.mu.Unlock()
}

type adBid struct {
	ad      catalogdb.LiveAdsRow
	r       NearbyRestaurant
	quality float64
	price   int64
}

// quality is the rating (few ratings count little, as in relevance) against a
// good restaurant's 4.0, so a well-liked place pays less for the same spot.
func quality(r NearbyRestaurant) float64 {
	n := float64(r.RatingCount)
	return (r.Rating*n + 3.8*20) / (n + 20) / 4
}

// auction ranks by bid × quality and prices each winner at just enough to
// stay ahead of the next, rounded up to 10 paise: at least floor, never more
// than its own bid.
func auction(bids []adBid, slots int, floor int64) []adBid {
	slices.SortStableFunc(bids, func(x, y adBid) int {
		sx, sy := float64(x.ad.BidPaise)*x.quality, float64(y.ad.BidPaise)*y.quality
		switch {
		case sx > sy:
			return -1
		case sx < sy:
			return 1
		}
		return strings.Compare(x.ad.ID.String(), y.ad.ID.String())
	})
	for i := range bids {
		price := floor
		if i+1 < len(bids) {
			next := float64(bids[i+1].ad.BidPaise) * bids[i+1].quality / bids[i].quality
			price = max(price, int64(math.Ceil(next/10))*10)
		}
		bids[i].price = min(price, bids[i].ad.BidPaise)
	}
	return bids[:min(len(bids), slots)]
}

// place picks the ads for a list the customer is about to see. Problems here
// must never cost the customer the page, so they only mean no ads.
func (a *Ads) place(ctx context.Context, placement string, from []NearbyRestaurant) []Ad {
	out := []Ad{}
	if a == nil {
		return out
	}
	rules := a.rules.Get(ctx)
	slots := rules.HomeSlots
	if placement == AdSearch {
		slots = rules.SearchSlots
	}
	if !rules.Enabled || slots == 0 || len(from) == 0 {
		return out
	}
	live, err := a.liveNow(ctx)
	if err != nil {
		a.log.Warn("catalog: live ads", "err", err)
		return out
	}
	if len(live) == 0 {
		return out
	}
	near := make(map[uuid.UUID]NearbyRestaurant, len(from))
	for _, r := range from {
		if r.orderable() {
			near[r.ID] = r
		}
	}
	var bids []adBid
	for _, ad := range live {
		r, ok := near[ad.RestaurantID]
		wanted := (placement == AdHome && ad.InHome) || (placement == AdSearch && ad.InSearch)
		if !ok || !wanted || ad.BidPaise < rules.MinBidPaise || ad.SpendPaise+ad.BidPaise > ad.DailyBudgetPaise {
			continue
		}
		bids = append(bids, adBid{ad: ad, r: r, quality: quality(r)})
	}
	for _, b := range auction(bids, slots, rules.MinBidPaise) {
		out = append(out, Ad{Restaurant: b.r, Token: a.token(b.ad.ID, placement, b.price)})
		a.countShown(b.ad.ID)
	}
	return out
}

// homeAds never sells the first place in the list to the restaurant that has
// it anyway.
func (a *Ads) homeAds(ctx context.Context, all []NearbyRestaurant) []Ad {
	if a == nil || len(all) < 2 {
		return []Ad{}
	}
	list := slices.Clone(all)
	rank(list, SortRelevance)
	return a.place(ctx, AdHome, list[1:])
}

// searchAds advertises only what the search found, and never what is already first.
func (a *Ads) searchAds(ctx context.Context, res SearchResult) []Ad {
	var from []NearbyRestaurant
	seen := map[uuid.UUID]bool{}
	add := func(r NearbyRestaurant) {
		if !seen[r.ID] {
			seen[r.ID] = true
			from = append(from, r)
		}
	}
	for _, r := range res.Restaurants {
		add(r)
	}
	for _, g := range res.Dishes {
		add(g.Restaurant)
	}
	if len(from) < 2 {
		return []Ad{}
	}
	return a.place(ctx, AdSearch, from[1:])
}

// ---------- What a tap sends back ----------

// A token is campaign, price, expiry and placement, signed, so a click can
// only be charged for an ad we showed, at the price we worked out.
func (a *Ads) token(campaign uuid.UUID, placement string, price int64) string {
	b := make([]byte, 0, 45)
	b = append(b, campaign[:]...)
	b = binary.BigEndian.AppendUint32(b, uint32(price)) //nolint:gosec // validated ≤ 50000
	b = binary.BigEndian.AppendUint64(b, uint64(a.now().Add(adTokenTTL).Unix()))
	b = append(b, placement[0])
	return base64.RawURLEncoding.EncodeToString(append(b, a.sign(b)[:16]...))
}

func (a *Ads) sign(b []byte) []byte {
	m := hmac.New(sha256.New, a.key)
	m.Write(b)
	return m.Sum(nil)
}

func (a *Ads) readToken(s string) (campaign uuid.UUID, placement string, price int64, ok bool) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil || len(b) != 45 || !hmac.Equal(b[29:], a.sign(b[:29])[:16]) {
		return uuid.Nil, "", 0, false
	}
	if a.now().Unix() > int64(binary.BigEndian.Uint64(b[20:28])) { //nolint:gosec // our own signed value
		return uuid.Nil, "", 0, false
	}
	placement = AdHome
	if b[28] == 's' {
		placement = AdSearch
	}
	return uuid.UUID(b[:16]), placement, int64(binary.BigEndian.Uint32(b[16:20])), true
}

// Visitor is who tapped: an account when signed in, otherwise the device's
// address and browser. Only keyed hashes of them are stored.
type Visitor struct {
	UserID  uuid.UUID // uuid.Nil for guests
	Address string
	Agent   string
}

func (v Visitor) name() string {
	if v.UserID != uuid.Nil {
		return "user " + v.UserID.String()
	}
	return "guest " + v.Address + " " + v.Agent
}

// Click records a tap and charges for it when it is a first, honest one the
// budget still covers. Old or made-up tokens are ignored without a word.
func (a *Ads) Click(ctx context.Context, token string, v Visitor) error {
	campaign, placement, price, ok := a.readToken(token)
	if !ok {
		return nil
	}
	visitor, address := a.sign([]byte(v.name())), a.sign([]byte("address "+v.Address))
	now := a.now()
	day := pgDay(dayOf(now))
	return pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		q := a.q.WithTx(tx)
		if err := q.LockAdVisitor(ctx, visitor); err != nil {
			return err
		}
		ad, err := q.GetAd(ctx, campaign)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		} else if err != nil {
			return err
		}
		before, err := q.AdClicksBefore(ctx, catalogdb.AdClicksBeforeParams{CampaignID: campaign, Visitor: visitor, Address: address, Since: ts(now.Add(-adRepeat))})
		if err != nil {
			return err
		}
		price := min(price, ad.BidPaise) // the owner may have lowered it since
		if before.Seen || before.FromAddress >= maxAddressPaid {
			price = 0
		}
		if price > 0 {
			if err := q.EnsureAdDay(ctx, catalogdb.EnsureAdDayParams{CampaignID: campaign, Day: day}); err != nil {
				return err
			}
			n, err := q.ChargeAdClick(ctx, catalogdb.ChargeAdClickParams{CampaignID: campaign, Day: day, PricePaise: price})
			if err != nil {
				return err
			}
			if n == 0 {
				price = 0
			}
		}
		return q.InsertAdClick(ctx, catalogdb.InsertAdClickParams{
			CampaignID: campaign, Placement: placement, Visitor: visitor, Address: address,
			UserID: pgtype.UUID{Bytes: v.UserID, Valid: v.UserID != uuid.Nil}, PricePaise: price, Day: day, At: ts(now),
		})
	})
}

func ts(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t, Valid: true} }

// ---------- Counting views ----------

func (a *Ads) countShown(campaign uuid.UUID) {
	a.shownMu.Lock()
	a.shown[adDay{campaign, a.today().Format(time.DateOnly)}]++
	a.shownMu.Unlock()
}

func (a *Ads) flushShown(ctx context.Context) error {
	a.shownMu.Lock()
	got := a.shown
	a.shown = map[adDay]int64{}
	a.shownMu.Unlock()
	if len(got) == 0 {
		return nil
	}
	var p catalogdb.AddAdShownParams
	for k, n := range got {
		d, _ := time.Parse(time.DateOnly, k.day)
		p.CampaignIds, p.Days, p.Shown = append(p.CampaignIds, k.campaign), append(p.Days, pgDay(d)), append(p.Shown, n)
	}
	err := a.q.AddAdShown(ctx, p)
	if err != nil { // keep them for the next try
		a.shownMu.Lock()
		for k, n := range got {
			a.shown[k] += n
		}
		a.shownMu.Unlock()
	}
	return err
}

// Run saves view counts every few seconds and drops old clicks, until ctx ends.
func (a *Ads) Run(ctx context.Context) {
	t := time.NewTicker(adShownFlush)
	defer t.Stop()
	var cleaned time.Time
	for {
		select {
		case <-ctx.Done():
			last, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
			defer cancel()
			if err := a.flushShown(last); err != nil {
				a.log.Warn("catalog: last ad views not saved", "err", err)
			}
			return
		case <-t.C:
		}
		if err := a.flushShown(ctx); err != nil {
			a.log.Warn("catalog: ad views", "err", err)
		}
		if a.now().Sub(cleaned) > 24*time.Hour {
			if _, err := a.q.DeleteOldAdClicks(ctx, ts(a.now().Add(-adClicksKept))); err != nil {
				a.log.Warn("catalog: old ad clicks", "err", err)
			} else {
				cleaned = a.now()
			}
		}
	}
}

// ---------- Owners ----------

// AdCampaign is one ad as its owner and our team see it.
type AdCampaign struct {
	ID               uuid.UUID `json:"id"`
	RestaurantID     uuid.UUID `json:"restaurant_id"`
	Status           string    `json:"status"`
	Note             string    `json:"note"`
	BidPaise         int64     `json:"bid_paise"`
	DailyBudgetPaise int64     `json:"daily_budget_paise"`
	InHome           bool      `json:"in_home"`
	InSearch         bool      `json:"in_search"`
	StartsOn         string    `json:"starts_on"`
	EndsOn           *string   `json:"ends_on"`
	CreatedAt        time.Time `json:"created_at"`
}

func (a *Ads) view(c catalogdb.CatalogAdCampaign) AdCampaign {
	v := AdCampaign{ID: c.ID, RestaurantID: c.RestaurantID, Status: c.Status, Note: c.Note, BidPaise: c.BidPaise, DailyBudgetPaise: c.DailyBudgetPaise,
		InHome: c.InHome, InSearch: c.InSearch, StartsOn: c.StartsOn.Time.Format(time.DateOnly), CreatedAt: c.CreatedAt.Time}
	if c.EndsOn.Valid {
		d := c.EndsOn.Time.Format(time.DateOnly)
		v.EndsOn = &d
		if openAd(c.Status) && c.EndsOn.Time.Before(a.today()) {
			v.Status = "ended"
		}
	}
	return v
}

func openAd(status string) bool {
	return status == "review" || status == "running" || status == "paused"
}

// AdResults is what ads brought in. Spend is before GST.
type AdResults struct {
	Shown      int64 `json:"shown"`
	Clicks     int64 `json:"clicks"`
	SpendPaise int64 `json:"spend_paise"`
	Orders     int64 `json:"orders"`
	SalesPaise int64 `json:"sales_paise"`
}

// AdDayResults is one day of them.
type AdDayResults struct {
	Day string `json:"day"`
	AdResults
}

// RestaurantAds is the dashboard's Ads page: the current ad (if any), earlier
// ones, and the last 30 days, newest first.
type RestaurantAds struct {
	Rules   AdRules        `json:"rules"`
	Current *AdCampaign    `json:"current"`
	Past    []AdCampaign   `json:"past"`
	Days    []AdDayResults `json:"days"`
}

// ForRestaurant loads an outlet's ads and results.
func (a *Ads) ForRestaurant(ctx context.Context, restaurant uuid.UUID) (RestaurantAds, error) {
	out := RestaurantAds{Rules: a.rules.Get(ctx), Past: []AdCampaign{}, Days: []AdDayResults{}}
	list, err := a.q.RestaurantAds(ctx, restaurant)
	if err != nil {
		return out, err
	}
	for _, c := range list {
		if v := a.view(c); out.Current == nil && openAd(v.Status) {
			out.Current = &v
		} else {
			out.Past = append(out.Past, v)
		}
	}
	days, err := a.q.RestaurantAdDays(ctx, catalogdb.RestaurantAdDaysParams{RestaurantID: restaurant, Since: pgDay(a.today().AddDate(0, 0, 1-adResultDays))})
	if err != nil {
		return out, err
	}
	for _, d := range days {
		out.Days = append(out.Days, AdDayResults{Day: d.Day.Time.Format(time.DateOnly),
			AdResults: AdResults{Shown: d.Shown, Clicks: d.Clicks, SpendPaise: d.SpendPaise, Orders: d.Orders, SalesPaise: d.SalesPaise}})
	}
	return out, nil
}

// AdInput is what an owner decides.
type AdInput struct {
	BidPaise         int64  `json:"bid_paise"`
	DailyBudgetPaise int64  `json:"daily_budget_paise"`
	InHome           bool   `json:"in_home"`
	InSearch         bool   `json:"in_search"`
	StartsOn         string `json:"starts_on"` // empty = today; fixed once made
	EndsOn           string `json:"ends_on"`   // empty = until stopped
}

func (in AdInput) check(r AdRules, starts, today time.Time) (ends pgtype.Date, err error) {
	switch {
	case in.BidPaise < r.MinBidPaise || in.BidPaise > r.MaxBidPaise:
		return ends, invalidf("the most for one click must be %s to %s", inr(r.MinBidPaise), inr(r.MaxBidPaise))
	case in.DailyBudgetPaise < r.MinBudgetPaise || in.DailyBudgetPaise > r.MaxBudgetPaise:
		return ends, invalidf("the budget for a day must be %s to %s", inr(r.MinBudgetPaise), inr(r.MaxBudgetPaise))
	case in.DailyBudgetPaise < adClicksPerDay*in.BidPaise:
		return ends, invalidf("the budget for a day must cover at least %d clicks", adClicksPerDay)
	case !in.InHome && !in.InSearch:
		return ends, invalidf("choose home, search or both")
	}
	if in.EndsOn != "" {
		e, err := time.Parse(time.DateOnly, in.EndsOn)
		if err != nil || e.Before(starts) || e.Before(today) {
			return ends, invalidf("the last day can't be before the first day or today")
		}
		ends = pgDay(e)
	}
	return ends, nil
}

func inr(paise int64) string {
	if paise%100 == 0 {
		return fmt.Sprintf("₹%d", paise/100)
	}
	return fmt.Sprintf("₹%d.%02d", paise/100, paise%100)
}

// Create asks for a new ad; our team looks at it before it shows.
func (a *Ads) Create(ctx context.Context, restaurant, by uuid.UUID, in AdInput) (AdCampaign, error) {
	r := a.rules.Get(ctx)
	if !r.Enabled {
		return AdCampaign{}, fmt.Errorf("%w: ads are switched off for now", ErrConflict)
	}
	today := a.today()
	starts := today
	if in.StartsOn != "" {
		s, err := time.Parse(time.DateOnly, in.StartsOn)
		if err != nil || s.Before(today) || s.After(today.AddDate(0, 0, maxAdDaysAhead)) {
			return AdCampaign{}, invalidf("the first day must be today or within %d days", maxAdDaysAhead)
		}
		starts = s
	}
	ends, err := in.check(r, starts, today)
	if err != nil {
		return AdCampaign{}, err
	}
	var row catalogdb.CatalogAdCampaign
	err = pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		q := a.q.WithTx(tx)
		if err := q.EndOldAds(ctx, catalogdb.EndOldAdsParams{RestaurantID: restaurant, Day: pgDay(today)}); err != nil {
			return err
		}
		var err error
		row, err = q.CreateAd(ctx, catalogdb.CreateAdParams{RestaurantID: restaurant, BidPaise: in.BidPaise, DailyBudgetPaise: in.DailyBudgetPaise,
			InHome: in.InHome, InSearch: in.InSearch, StartsOn: pgDay(starts), EndsOn: ends, CreatedBy: pgtype.UUID{Bytes: by, Valid: by != uuid.Nil}})
		return err
	})
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		return AdCampaign{}, fmt.Errorf("%w: this restaurant already has an ad", ErrConflict)
	}
	if errors.As(err, &pg) && pg.Code == "23503" {
		return AdCampaign{}, ErrNotFound
	}
	return a.view(row), err
}

// AdChange is AdInput plus pausing, resuming or ending.
type AdChange struct {
	AdInput
	Status string `json:"status"` // running, paused or ended
}

// Change saves new amounts, places or dates and pauses, resumes or ends an
// ad. An ad still in review keeps waiting: only our team can start it.
func (a *Ads) Change(ctx context.Context, restaurant, id uuid.UUID, in AdChange) (AdCampaign, error) {
	if !slices.Contains([]string{"running", "paused", "ended"}, in.Status) {
		return AdCampaign{}, invalidf("status must be running, paused or ended")
	}
	r := a.rules.Get(ctx)
	var row catalogdb.CatalogAdCampaign
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		q := a.q.WithTx(tx)
		cur, err := q.LockAd(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && cur.RestaurantID != restaurant) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if !openAd(a.view(cur).Status) {
			return fmt.Errorf("%w: this ad is over; make a new one", ErrConflict)
		}
		p := catalogdb.ChangeAdParams{ID: id, BidPaise: cur.BidPaise, DailyBudgetPaise: cur.DailyBudgetPaise, InHome: cur.InHome,
			InSearch: cur.InSearch, EndsOn: cur.EndsOn, Status: in.Status}
		if in.Status == "running" { // pausing and ending always work, whatever the rules say now
			ends, err := in.check(r, cur.StartsOn.Time, a.today())
			if err != nil {
				return err
			}
			p.BidPaise, p.DailyBudgetPaise, p.InHome, p.InSearch, p.EndsOn = in.BidPaise, in.DailyBudgetPaise, in.InHome, in.InSearch, ends
		}
		if cur.Status == "review" && in.Status != "ended" {
			p.Status = "review"
		}
		row, err = q.ChangeAd(ctx, p)
		return err
	})
	a.forget()
	return a.view(row), err
}

// ---------- Our team ----------

// AdminAd is a campaign with its restaurant and last 30 days.
type AdminAd struct {
	AdCampaign
	RestaurantName string    `json:"restaurant_name"`
	Area           string    `json:"area"`
	Rating         float64   `json:"rating"`
	RatingCount    int32     `json:"rating_count"`
	Results        AdResults `json:"results"`
}

// AdminAds is the admin page: totals for 30 days and one page of campaigns.
type AdminAds struct {
	Totals  AdResults `json:"totals"`
	Waiting int64     `json:"waiting"`
	Ads     []AdminAd `json:"ads"`
	HasMore bool      `json:"has_more"`
}

// AdminList lists campaigns, newest first, optionally of one status.
func (a *Ads) AdminList(ctx context.Context, status string, limit, offset int32) (AdminAds, error) {
	out := AdminAds{Ads: []AdminAd{}}
	since := pgDay(a.today().AddDate(0, 0, 1-adResultDays))
	t, err := a.q.AdTotals(ctx, since)
	if err != nil {
		return out, err
	}
	out.Totals, out.Waiting = AdResults{Shown: t.Shown, Clicks: t.Clicks, SpendPaise: t.SpendPaise, Orders: t.Orders, SalesPaise: t.SalesPaise}, t.Waiting
	rows, err := a.q.AdminAds(ctx, catalogdb.AdminAdsParams{Since: since, Status: pgtype.Text{String: status, Valid: status != ""}, MaxRows: limit + 1, SkipRows: offset})
	if err != nil {
		return out, err
	}
	if out.HasMore = int32(len(rows)) > limit; out.HasMore {
		rows = rows[:limit]
	}
	for _, r := range rows {
		out.Ads = append(out.Ads, AdminAd{AdCampaign: a.view(r.CatalogAdCampaign), RestaurantName: r.Name, Area: r.Area, Rating: r.Rating, RatingCount: r.RatingCount,
			Results: AdResults{Shown: r.Shown, Clicks: r.Clicks, SpendPaise: r.SpendPaise, Orders: r.Orders, SalesPaise: r.SalesPaise}})
	}
	return out, nil
}

// Decide approves or refuses an ad in review, or stops one for good. The
// owner reads the note, so saying no needs one.
func (a *Ads) Decide(ctx context.Context, id, by uuid.UUID, decision, note string) (AdCampaign, error) {
	note = strings.TrimSpace(note)
	to, ok := map[string]string{"approve": "running", "reject": "rejected", "stop": "stopped"}[decision]
	switch {
	case !ok:
		return AdCampaign{}, invalidf("decision must be approve, reject or stop")
	case decision != "approve" && len([]rune(note)) < 3:
		return AdCampaign{}, invalidf("tell the restaurant why")
	case len([]rune(note)) > maxAdNote:
		return AdCampaign{}, invalidf("the note can be up to %d characters", maxAdNote)
	}
	var row catalogdb.CatalogAdCampaign
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		q := a.q.WithTx(tx)
		cur, err := q.LockAd(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if (decision == "stop") != (cur.Status == "running" || cur.Status == "paused") || !openAd(cur.Status) {
			return fmt.Errorf("%w: this ad is %s now; refresh the page", ErrConflict, cur.Status)
		}
		row, err = q.DecideAd(ctx, catalogdb.DecideAdParams{ID: id, Status: to, Note: note, DecidedBy: pgtype.UUID{Bytes: by, Valid: by != uuid.Nil}})
		return err
	})
	a.forget()
	return a.view(row), err
}

// Rules returns the limits and slots; SaveRules changes them.
func (a *Ads) Rules(ctx context.Context) AdRules { return a.rules.Get(ctx) }

// SaveRules checks and stores the rules. Running ads outside new limits keep
// their amounts until the owner changes them, except below the lowest bid.
func (a *Ads) SaveRules(ctx context.Context, r AdRules, by uuid.UUID) error {
	err := a.rules.Put(ctx, r, by)
	if errors.Is(err, settings.ErrInvalid) {
		return invalidf("%s", strings.TrimPrefix(err.Error(), settings.ErrInvalid.Error()+": "))
	}
	return err
}

// ---------- Orders and billing ----------

type orderEvent struct {
	OrderID                 uuid.UUID `json:"order_id"`
	Status                  string    `json:"status"`
	CustomerID              uuid.UUID `json:"customer_id"`
	RestaurantID            uuid.UUID `json:"restaurant_id"`
	ItemsTotalPaise         int64     `json:"items_total_paise"`
	RestaurantDiscountPaise int64     `json:"restaurant_discount_paise"`
	At                      time.Time `json:"at"`
}

// Delivered credits a delivered order to the ad click it followed. Guests'
// clicks can't be matched, so results are a lower bound.
func (a *Ads) Delivered(ctx context.Context, e orderEvent) error {
	if e.Status != "delivered" || e.OrderID == uuid.Nil || e.CustomerID == uuid.Nil {
		return nil
	}
	return a.q.CreditAdOrder(ctx, catalogdb.CreditAdOrderParams{
		OrderID: pgtype.UUID{Bytes: e.OrderID, Valid: true}, UserID: e.CustomerID, RestaurantID: e.RestaurantID,
		At: ts(e.At), Since: ts(e.At.Add(-adOrderWindow)), SalesPaise: max(e.ItemsTotalPaise-e.RestaurantDiscountPaise, 0),
	})
}

// AdBill is a finished day of clicks the ledger has to bill.
type AdBill struct {
	CampaignID   uuid.UUID `json:"campaign_id"`
	RestaurantID uuid.UUID `json:"restaurant_id"`
	Day          string    `json:"day"`
	Clicks       int32     `json:"clicks"`
	SpendPaise   int64     `json:"spend_paise"`
}

// Unbilled lists finished days not billed yet, oldest first.
func (a *Ads) Unbilled(ctx context.Context) ([]AdBill, error) {
	rows, err := a.q.UnbilledAdDays(ctx, pgDay(dayOf(a.now().Add(-adBillAfter))))
	if err != nil {
		return nil, err
	}
	out := make([]AdBill, len(rows))
	for i, r := range rows {
		out[i] = AdBill{CampaignID: r.CampaignID, RestaurantID: r.RestaurantID, Day: r.Day.Time.Format(time.DateOnly), Clicks: r.Clicks, SpendPaise: r.SpendPaise}
	}
	return out, nil
}

// Billed marks days the ledger has booked.
func (a *Ads) Billed(ctx context.Context, days []AdBill) error {
	var p catalogdb.MarkAdDaysBilledParams
	for _, d := range days {
		day, err := time.Parse(time.DateOnly, d.Day)
		if err != nil {
			return invalidf("day must look like 2027-01-31")
		}
		p.CampaignIds, p.Days = append(p.CampaignIds, d.CampaignID), append(p.Days, pgDay(day))
	}
	return a.q.MarkAdDaysBilled(ctx, p)
}

func clientAddress(r *http.Request) string {
	if i := strings.LastIndex(r.RemoteAddr, ":"); i > 0 && strings.Count(r.RemoteAddr, ":") == 1 {
		return r.RemoteAddr[:i]
	}
	return r.RemoteAddr
}
