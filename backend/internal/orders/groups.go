package orders

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kaushik199501/food-delivery-app/backend/internal/orders/ordersdb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
)

// Group orders (#38): one shared cart that people join by link. Everyone
// adds their own dishes; the host locks it, and orders and pays for all.

// A group's status. An open or locked group past its time is shown as expired.
const (
	GroupOpen      = "open"
	GroupLocked    = "locked"
	GroupOrdered   = "ordered"
	GroupCancelled = "cancelled"
	GroupExpired   = "expired"
)

// TopicGroupChanged tells members' screens to fetch the group again.
const TopicGroupChanged = "group.changed"

const (
	groupLives      = 6 * time.Hour
	keepGroups      = 30 * 24 * time.Hour
	maxGroupPeople  = 20
	maxGroupLines   = 100 // what the catalog prices in one go
	groupCodeLength = 10
)

var (
	errGroupNotFound  = newErr(http.StatusNotFound, "group_not_found", "this group order has ended or the link isn't right")
	errGroupClosed    = newErr(http.StatusConflict, "group_locked", "the group order is locked; ask the host to open it again")
	errGroupOver      = newErr(http.StatusConflict, "group_over", "this group order has ended")
	errGroupFull      = newErr(http.StatusConflict, "group_full", fmt.Sprintf("a group order is for up to %d people", maxGroupPeople))
	errGroupTooBig    = newErr(http.StatusConflict, "group_too_big", "the shared cart is full")
	errGroupNotLocked = newErr(http.StatusConflict, "group_not_locked", "lock the group order before paying")
	errGroupChanged   = newErr(http.StatusConflict, "group_changed", "the group order has just changed; please check it again")
	errGroupHostOnly  = newErr(http.StatusForbidden, "forbidden", "only the host can do that")
)

// Share is one person's part of a group order's bill.
type Share struct {
	Name       string `json:"name"`
	ItemsPaise int64  `json:"items_paise"`
	// SharePaise is their dishes plus their part of fees, taxes, tip and discount.
	SharePaise int64 `json:"share_paise"`
	memberID   uuid.UUID
}

// splitBill divides the total in proportion to what each person's dishes
// cost. The shares always add up to the total. Nil when nobody is named.
func splitBill(lines []QuoteLine, total int64) []Share {
	var out []Share
	at := map[uuid.UUID]int{}
	var items int64
	for _, l := range lines {
		if l.ForName == "" {
			continue
		}
		i, ok := at[l.memberID]
		if !ok {
			i = len(out)
			at[l.memberID] = i
			out = append(out, Share{Name: l.ForName, memberID: l.memberID})
		}
		out[i].ItemsPaise += l.UnitPricePaise * int64(l.Quantity)
	}
	for _, l := range lines {
		items += l.UnitPricePaise * int64(l.Quantity)
	}
	if len(out) == 0 || items == 0 {
		return nil
	}
	// Shares are cut at running totals, so rounding never adds or loses a paisa.
	var soFar, given int64
	for i := range out {
		soFar += out[i].ItemsPaise
		upTo := (total*soFar + items/2) / items
		out[i].SharePaise = upTo - given
		given = upTo
	}
	return out
}

// GroupView is a shared cart as one person may see it.
type GroupView struct {
	Code           string    `json:"code"`
	URL            string    `json:"url"`
	RestaurantID   uuid.UUID `json:"restaurant_id"`
	RestaurantName string    `json:"restaurant_name"`
	Status         string    `json:"status"`
	HostName       string    `json:"host_name"`
	IsHost         bool      `json:"is_host"`
	// Joined: the caller is in the group. Others only see who invites them and where.
	Joined          bool          `json:"joined"`
	People          []GroupPerson `json:"people"`
	ItemsTotalPaise int64         `json:"items_total_paise"`
	ExpiresAt       time.Time     `json:"expires_at"`
	Order           *GroupOrder   `json:"order,omitempty"`
}

// GroupPerson is one member with their dishes.
type GroupPerson struct {
	ID         uuid.UUID   `json:"id"`
	Name       string      `json:"name"`
	IsHost     bool        `json:"is_host"`
	IsMe       bool        `json:"is_me"`
	Done       bool        `json:"done"`
	Lines      []QuoteLine `json:"lines"`
	ItemsPaise int64       `json:"items_paise"`
	// SharePaise is set once ordered: their part of the whole bill.
	SharePaise int64 `json:"share_paise,omitempty"`
}

// GroupOrder is how the placed order is doing, for everyone in the group.
type GroupOrder struct {
	// ID only for the host, who can open the order.
	ID           *uuid.UUID `json:"id,omitempty"`
	Code         string     `json:"code"`
	Status       string     `json:"status"`
	Fulfilment   string     `json:"fulfilment"`
	TotalPaise   int64      `json:"total_paise"`
	ScheduledFor *time.Time `json:"scheduled_for,omitempty"`
	ArriveBy     *time.Time `json:"arrive_by,omitempty"`
}

func groupStatus(g ordersdb.OrdersGroup) string {
	if (g.Status == GroupOpen || g.Status == GroupLocked) && time.Now().After(g.ExpiresAt) {
		return GroupExpired
	}
	return g.Status
}

func groupLines(m ordersdb.OrdersGroupMember) ([]QuoteLine, error) {
	lines := []QuoteLine{}
	if err := json.Unmarshal(m.Lines, &lines); err != nil {
		return nil, fmt.Errorf("orders: lines of group member: %w", err)
	}
	return lines, nil
}

func groupName(name string) (string, error) {
	name = strings.Join(strings.Fields(name), " ")
	if n := utf8.RuneCountInString(name); n < 1 || n > 40 {
		return "", &Error{Status: http.StatusBadRequest, Code: "invalid_request", Message: "your name is required (up to 40 characters)", Fields: map[string]string{"name": "up to 40 characters"}}
	}
	return name, nil
}

// Group is the shared cart, for a signed-in person holding its link.
func (s *Service) Group(ctx context.Context, userID uuid.UUID, code string) (*GroupView, error) {
	g, err := s.q.GetGroup(ctx, code)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errGroupNotFound
	}
	if err != nil {
		return nil, err
	}
	ms, err := s.q.ListGroupMembers(ctx, g.ID)
	if err != nil {
		return nil, err
	}
	v := &GroupView{Code: g.Code, URL: s.webURL + "/g/" + g.Code, RestaurantID: g.RestaurantID, RestaurantName: g.RestaurantName,
		Status: groupStatus(g), IsHost: g.HostID == userID, People: []GroupPerson{}, ExpiresAt: g.ExpiresAt}
	for _, m := range ms {
		v.Joined = v.Joined || m.UserID == userID
		if m.UserID == g.HostID {
			v.HostName = m.Name
		}
	}
	if !v.Joined {
		return v, nil
	}
	// Once ordered, dishes and shares come from the order itself.
	ordered := map[uuid.UUID][]QuoteLine{}
	shares := map[uuid.UUID]int64{}
	if g.OrderID.Valid {
		o, err := s.q.GetOrder(ctx, g.OrderID.UUID)
		if err != nil {
			return nil, err
		}
		v.Order = &GroupOrder{Code: o.Code, Status: o.Status, Fulfilment: o.Fulfilment, TotalPaise: o.TotalPaise, ScheduledFor: o.ScheduledFor, ArriveBy: arriveBy(o)}
		if v.IsHost {
			v.Order.ID = &o.ID
		}
		items, err := s.q.ListItemsForOrders(ctx, []uuid.UUID{o.ID})
		if err != nil {
			return nil, err
		}
		lines := toView(o, items, ActorCustomer).Items
		for _, l := range lines {
			ordered[l.memberID] = append(ordered[l.memberID], l)
		}
		for _, sh := range splitBill(lines, o.TotalPaise) {
			shares[sh.memberID] = sh.SharePaise
		}
	}
	for _, m := range ms {
		p := GroupPerson{ID: m.UserID, Name: m.Name, IsHost: m.UserID == g.HostID, IsMe: m.UserID == userID, Done: m.Done}
		if g.OrderID.Valid {
			p.Lines, p.SharePaise = append([]QuoteLine{}, ordered[m.UserID]...), shares[m.UserID]
		} else if p.Lines, err = groupLines(m); err != nil {
			return nil, err
		}
		for _, l := range p.Lines {
			p.ItemsPaise += l.UnitPricePaise * int64(l.Quantity)
		}
		v.ItemsTotalPaise += p.ItemsPaise
		v.People = append(v.People, p)
	}
	return v, nil
}

// StartGroup opens a shared cart at a restaurant with the host's own dishes
// in it. Any group the host had open before is closed.
func (s *Service) StartGroup(ctx context.Context, hostID, restaurantID uuid.UUID, name string, lines []CartLine) (*GroupView, error) {
	name, err := groupName(name)
	if err != nil {
		return nil, err
	}
	priced, r, err := s.priceMyLines(ctx, restaurantID, lines)
	if err != nil {
		return nil, err
	}
	code, err := randomString(tokenAlphabet, groupCodeLength)
	if err != nil {
		return nil, err
	}
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		old, err := q.CancelHostGroups(ctx, hostID)
		if err != nil {
			return err
		}
		for _, g := range old {
			if err := groupChanged(ctx, q, g); err != nil {
				return err
			}
		}
		g, err := q.InsertGroup(ctx, ordersdb.InsertGroupParams{Code: code, HostID: hostID, RestaurantID: restaurantID, RestaurantName: r.Name, ExpiresAt: time.Now().Add(groupLives)})
		if err != nil {
			return err
		}
		if err := q.UpsertGroupMember(ctx, ordersdb.UpsertGroupMemberParams{GroupID: g.ID, UserID: hostID, Name: name}); err != nil {
			return err
		}
		return q.SetGroupLines(ctx, ordersdb.SetGroupLinesParams{GroupID: g.ID, UserID: hostID, Lines: priced})
	})
	if err != nil {
		return nil, err
	}
	return s.Group(ctx, hostID, code)
}

// priceMyLines checks one person's dishes with the catalog and returns them
// as they are stored. Opening hours and zones are checked when the host orders.
func (s *Service) priceMyLines(ctx context.Context, restaurantID uuid.UUID, lines []CartLine) ([]byte, CatalogRestaurant, error) {
	p := s.pricing.Get(ctx)
	if len(lines) > p.MaxItemsPerOrder {
		return nil, CatalogRestaurant{}, invalid("too many different items")
	}
	seen := map[string]bool{}
	for _, l := range lines {
		if l.Quantity < 1 || l.Quantity > p.MaxQuantityPerItem || len(l.AddonIDs) > 30 || seen[l.key()] {
			return nil, CatalogRestaurant{}, invalid(fmt.Sprintf("each dish once, with a quantity from 1 to %d", p.MaxQuantityPerItem))
		}
		seen[l.key()] = true
	}
	pc, err := s.catalog.PriceCheck(ctx, restaurantID, lines, Destination{Pickup: true})
	if errors.Is(err, ErrRestaurantNotFound) {
		return nil, CatalogRestaurant{}, errRestaurantGone
	}
	if err != nil {
		return nil, CatalogRestaurant{}, err
	}
	if len(pc.Lines) != len(lines) {
		return nil, CatalogRestaurant{}, fmt.Errorf("catalog priced %d of %d lines", len(pc.Lines), len(lines))
	}
	out := make([]QuoteLine, len(lines))
	for i, l := range lines {
		it := pc.Lines[i]
		if it.Problem == "options" {
			return nil, CatalogRestaurant{}, newErr(http.StatusConflict, "options_changed", fmt.Sprintf("the choices for %s have changed; please pick them again", it.Name))
		}
		if it.Problem != "" || it.UnitPricePaise <= 0 {
			return nil, CatalogRestaurant{}, errItemUnavailable
		}
		out[i] = QuoteLine{ItemID: it.ItemID, Name: it.Name, UnitPricePaise: it.UnitPricePaise, Quantity: l.Quantity, IsVeg: it.IsVeg,
			Options: it.Options, VariantID: it.VariantID, AddonIDs: append([]uuid.UUID{}, it.AddonIDs...)}
	}
	b, err := json.Marshal(out)
	return b, pc.Restaurant, err
}

// inGroup runs one change to a group with its row locked, then tells every
// member's screen about it.
func (s *Service) inGroup(ctx context.Context, userID uuid.UUID, code string, change func(q *ordersdb.Queries, g ordersdb.OrdersGroup, members []ordersdb.OrdersGroupMember) error) (*GroupView, error) {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		g, err := q.GetGroupForUpdate(ctx, code)
		if errors.Is(err, pgx.ErrNoRows) {
			return errGroupNotFound
		}
		if err != nil {
			return err
		}
		if st := groupStatus(g); st != GroupOpen && st != GroupLocked {
			return errGroupOver
		}
		ms, err := q.ListGroupMembers(ctx, g.ID)
		if err != nil {
			return err
		}
		if err := change(q, g, ms); err != nil {
			return err
		}
		if err := q.TouchGroup(ctx, g.ID); err != nil {
			return err
		}
		return groupChanged(ctx, q, g, ms...)
	})
	if err != nil {
		return nil, err
	}
	return s.Group(ctx, userID, code)
}

// groupChanged sends the hint to everyone who is in the group now, and to
// also (people who have just been taken out).
func groupChanged(ctx context.Context, q *ordersdb.Queries, g ordersdb.OrdersGroup, also ...ordersdb.OrdersGroupMember) error {
	ms, err := q.ListGroupMembers(ctx, g.ID)
	if err != nil {
		return err
	}
	to := make([]uuid.UUID, 0, len(ms)+1)
	for _, m := range append(ms, also...) {
		if !slices.Contains(to, m.UserID) {
			to = append(to, m.UserID)
		}
	}
	b, err := json.Marshal(map[string]any{"code": g.Code, "to": to})
	if err != nil {
		return err
	}
	return q.InsertOutbox(ctx, ordersdb.InsertOutboxParams{Topic: TopicGroupChanged, Key: g.ID.String(), Payload: b})
}

func isMember(ms []ordersdb.OrdersGroupMember, id uuid.UUID) bool {
	return slices.ContainsFunc(ms, func(m ordersdb.OrdersGroupMember) bool { return m.UserID == id })
}

// JoinGroup adds the caller; joining again only changes their name.
func (s *Service) JoinGroup(ctx context.Context, userID uuid.UUID, code, name string) (*GroupView, error) {
	name, err := groupName(name)
	if err != nil {
		return nil, err
	}
	return s.inGroup(ctx, userID, code, func(q *ordersdb.Queries, g ordersdb.OrdersGroup, ms []ordersdb.OrdersGroupMember) error {
		if !isMember(ms, userID) {
			if g.Status != GroupOpen {
				return errGroupClosed
			}
			if len(ms) >= maxGroupPeople {
				return errGroupFull
			}
		}
		return q.UpsertGroupMember(ctx, ordersdb.UpsertGroupMemberParams{GroupID: g.ID, UserID: userID, Name: name})
	})
}

// SetGroupLines replaces the caller's own dishes.
func (s *Service) SetGroupLines(ctx context.Context, userID uuid.UUID, code string, lines []CartLine) (*GroupView, error) {
	g, err := s.q.GetGroup(ctx, code)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errGroupNotFound
	}
	if err != nil {
		return nil, err
	}
	priced := []byte("[]")
	if len(lines) > 0 {
		// Priced before the row is locked: a slow catalog never holds up the others.
		if priced, _, err = s.priceMyLines(ctx, g.RestaurantID, lines); err != nil {
			return nil, err
		}
	}
	return s.inGroup(ctx, userID, code, func(q *ordersdb.Queries, g ordersdb.OrdersGroup, ms []ordersdb.OrdersGroupMember) error {
		if !isMember(ms, userID) {
			return errGroupNotFound
		}
		if g.Status != GroupOpen {
			return errGroupClosed
		}
		n := len(lines)
		for _, m := range ms {
			if m.UserID == userID {
				continue
			}
			ls, err := groupLines(m)
			if err != nil {
				return err
			}
			n += len(ls)
		}
		if n > maxGroupLines {
			return errGroupTooBig
		}
		return q.SetGroupLines(ctx, ordersdb.SetGroupLinesParams{GroupID: g.ID, UserID: userID, Lines: priced})
	})
}

// SetGroupDone marks the caller as finished choosing (or not).
func (s *Service) SetGroupDone(ctx context.Context, userID uuid.UUID, code string, done bool) (*GroupView, error) {
	return s.inGroup(ctx, userID, code, func(q *ordersdb.Queries, g ordersdb.OrdersGroup, ms []ordersdb.OrdersGroupMember) error {
		if !isMember(ms, userID) {
			return errGroupNotFound
		}
		if g.Status != GroupOpen {
			return errGroupClosed
		}
		return q.SetGroupDone(ctx, ordersdb.SetGroupDoneParams{GroupID: g.ID, UserID: userID, Done: done})
	})
}

// SetGroupStatus is the host locking, reopening or cancelling the group.
func (s *Service) SetGroupStatus(ctx context.Context, userID uuid.UUID, code, status string) (*GroupView, error) {
	return s.inGroup(ctx, userID, code, func(q *ordersdb.Queries, g ordersdb.OrdersGroup, _ []ordersdb.OrdersGroupMember) error {
		if g.HostID != userID {
			return errGroupHostOnly
		}
		return q.SetGroupStatus(ctx, ordersdb.SetGroupStatusParams{ID: g.ID, Status: status})
	})
}

// LeaveGroup takes a member out: themselves, or anyone when the host asks.
func (s *Service) LeaveGroup(ctx context.Context, userID uuid.UUID, code string, member uuid.UUID) (*GroupView, error) {
	return s.inGroup(ctx, userID, code, func(q *ordersdb.Queries, g ordersdb.OrdersGroup, _ []ordersdb.OrdersGroupMember) error {
		if g.HostID != userID && member != userID {
			return errGroupHostOnly
		}
		if member == g.HostID {
			return invalid("the host can cancel the group order instead")
		}
		if g.Status != GroupOpen && g.HostID != userID {
			return errGroupClosed
		}
		n, err := q.DeleteGroupMember(ctx, ordersdb.DeleteGroupMemberParams{GroupID: g.ID, UserID: member})
		if err == nil && n == 0 {
			return errGroupNotFound
		}
		return err
	})
}

// fillFromGroup puts everyone's dishes into the host's cart. Doing it twice
// changes nothing.
func (s *Service) fillFromGroup(ctx context.Context, hostID uuid.UUID, c *Cart) error {
	if c.GroupCode == "" || c.group != nil {
		return nil
	}
	g, err := s.q.GetGroup(ctx, c.GroupCode)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && g.HostID != hostID {
		return errGroupNotFound
	}
	if err != nil {
		return err
	}
	if st := groupStatus(g); st != GroupOpen && st != GroupLocked {
		return errGroupOver
	}
	ms, err := s.q.ListGroupMembers(ctx, g.ID)
	if err != nil {
		return err
	}
	c.group, c.RestaurantID, c.Lines = &g, g.RestaurantID, nil
	for _, m := range ms {
		ls, err := groupLines(m)
		if err != nil {
			return err
		}
		for _, l := range ls {
			c.Lines = append(c.Lines, CartLine{ItemID: l.ItemID, Quantity: l.Quantity, VariantID: l.VariantID, AddonIDs: l.AddonIDs, memberID: m.UserID, forName: m.Name})
		}
	}
	return nil
}

// RunGroupCleanup deletes shared carts a month after they were made.
func (s *Service) RunGroupCleanup(ctx context.Context) {
	tick := time.NewTicker(time.Hour)
	defer tick.Stop()
	for {
		if _, err := s.q.DeleteOldGroups(ctx, time.Now().Add(-keepGroups)); err != nil && ctx.Err() == nil {
			s.log.Warn("orders: deleting old group orders", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// ---------- HTTP ----------

func (h *Handler) groupRoutes(r chi.Router) {
	r.Post("/v1/groups", h.startGroup)
	r.Get("/v1/groups/{code}", h.group(func(ctx context.Context, uid uuid.UUID, code string, _ *http.Request) (*GroupView, error) {
		return h.svc.Group(ctx, uid, code)
	}))
	r.Delete("/v1/groups/{code}", h.group(func(ctx context.Context, uid uuid.UUID, code string, _ *http.Request) (*GroupView, error) {
		return h.svc.SetGroupStatus(ctx, uid, code, GroupCancelled)
	}))
	r.Post("/v1/groups/{code}/join", groupBody(h, func(ctx context.Context, uid uuid.UUID, code string, b struct {
		Name string `json:"name"`
	}) (*GroupView, error) {
		return h.svc.JoinGroup(ctx, uid, code, b.Name)
	}))
	r.Put("/v1/groups/{code}/lines", groupBody(h, func(ctx context.Context, uid uuid.UUID, code string, b struct {
		Lines []CartLine `json:"lines"`
	}) (*GroupView, error) {
		return h.svc.SetGroupLines(ctx, uid, code, b.Lines)
	}))
	r.Put("/v1/groups/{code}/done", groupBody(h, func(ctx context.Context, uid uuid.UUID, code string, b struct {
		Done bool `json:"done"`
	}) (*GroupView, error) {
		return h.svc.SetGroupDone(ctx, uid, code, b.Done)
	}))
	r.Put("/v1/groups/{code}/lock", groupBody(h, func(ctx context.Context, uid uuid.UUID, code string, b struct {
		Locked bool `json:"locked"`
	}) (*GroupView, error) {
		st := GroupOpen
		if b.Locked {
			st = GroupLocked
		}
		return h.svc.SetGroupStatus(ctx, uid, code, st)
	}))
	r.Delete("/v1/groups/{code}/people/{personID}", h.group(func(ctx context.Context, uid uuid.UUID, code string, r *http.Request) (*GroupView, error) {
		id, err := uuid.Parse(chi.URLParam(r, "personID"))
		if err != nil {
			return nil, errGroupNotFound
		}
		return h.svc.LeaveGroup(ctx, uid, code, id)
	}))
}

func (h *Handler) startGroup(w http.ResponseWriter, r *http.Request) {
	var b struct {
		RestaurantID uuid.UUID  `json:"restaurant_id"`
		Name         string     `json:"name"`
		Lines        []CartLine `json:"lines"`
	}
	if !decode(w, r, &b) {
		return
	}
	g, err := h.svc.StartGroup(r.Context(), customerID(r), b.RestaurantID, b.Name, b.Lines)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, g)
}

func (h *Handler) group(do func(context.Context, uuid.UUID, string, *http.Request) (*GroupView, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		g, err := do(r.Context(), customerID(r), chi.URLParam(r, "code"), r)
		if err != nil {
			h.fail(w, err)
			return
		}
		httpx.JSON(w, http.StatusOK, g)
	}
}

func groupBody[T any](h *Handler, do func(context.Context, uuid.UUID, string, T) (*GroupView, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var b T
		if !decode(w, r, &b) {
			return
		}
		h.group(func(ctx context.Context, uid uuid.UUID, code string, _ *http.Request) (*GroupView, error) {
			return do(ctx, uid, code, b)
		})(w, r)
	}
}
