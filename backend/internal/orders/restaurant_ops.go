package orders

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kaushik199501/food-delivery-app/backend/internal/orders/ordersdb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/settings"
)

// ReasonNoResponse is the reject reason when the kitchen didn't accept an
// order in time (#29). Apps show it as "The restaurant didn't respond in time".
const ReasonNoResponse = "no_response"

// TopicMissed tells the catalog (and anyone else) that a restaurant keeps
// missing orders; Pause asks the catalog to stop taking its orders.
const TopicMissed = "restaurant.missed"

// OpsRules are the admin's settings for restaurant operations
// (orders settings row "restaurant_ops").
type OpsRules struct {
	// AcceptMinutes a new order waits for the kitchen before it's rejected
	// for it and the customer refunded. 0 turns auto-reject off.
	AcceptMinutes int `json:"accept_minutes"`
	// AlertAfter misses within WindowHours alert ops (and warn the kitchen).
	AlertAfter int `json:"alert_after"`
	// PauseAfter misses within WindowHours pause the restaurant. 0 = never.
	PauseAfter int `json:"pause_after"`
	// WindowHours over which misses are counted.
	WindowHours int `json:"window_hours"`
}

// DefaultOpsRules apply until an admin saves others.
func DefaultOpsRules() OpsRules {
	return OpsRules{AcceptMinutes: 8, AlertAfter: 2, PauseAfter: 3, WindowHours: 24}
}

// Validate keeps the rules sensible.
func (r OpsRules) Validate() error {
	switch {
	case r.AcceptMinutes != 0 && (r.AcceptMinutes < 3 || r.AcceptMinutes > 30):
		return fmt.Errorf("%w: the kitchen must get 3 to 30 minutes to accept (0 turns it off)", settings.ErrInvalid)
	case r.AlertAfter < 1 || r.AlertAfter > 20:
		return fmt.Errorf("%w: alert ops after 1 to 20 missed orders", settings.ErrInvalid)
	case r.PauseAfter != 0 && (r.PauseAfter <= r.AlertAfter || r.PauseAfter > 50):
		return fmt.Errorf("%w: pause after more misses than the alert (up to 50), or 0 to never pause", settings.ErrInvalid)
	case r.WindowHours < 1 || r.WindowHours > 168:
		return fmt.Errorf("%w: count misses over 1 to 168 hours", settings.ErrInvalid)
	}
	return nil
}

// maxWait is how long after placing a rejected order still counts as the
// kitchen's miss: its time to accept plus a few minutes for the sweep.
func (r OpsRules) maxWait() float64 {
	m := r.AcceptMinutes
	if m == 0 {
		m = DefaultOpsRules().AcceptMinutes
	}
	return float64(m+5) * 60
}

// OpsRules are the rules in force.
func (s *Service) OpsRules(ctx context.Context) OpsRules { return s.opsRules.Get(ctx) }

// SetOpsRules saves new rules from an admin.
func (s *Service) SetOpsRules(ctx context.Context, r OpsRules, by uuid.UUID) (OpsRules, error) {
	if err := s.opsRules.Put(ctx, r, by); err != nil {
		if errors.Is(err, settings.ErrInvalid) {
			return r, invalid(strings.TrimPrefix(err.Error(), settings.ErrInvalid.Error()+": "))
		}
		return r, err
	}
	return r, nil
}

var errNoAlert = newErr(http.StatusNotFound, "not_found", "alert not found or already handled")

// outboxEvent queues any JSON message for Kafka in the caller's transaction.
func outboxEvent(ctx context.Context, q *ordersdb.Queries, topic, key string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return q.InsertOutbox(ctx, ordersdb.InsertOutboxParams{Topic: topic, Key: key, Payload: b})
}

// missedEvent is the TopicMissed message.
type missedEvent struct {
	RestaurantID uuid.UUID `json:"restaurant_id"`
	Misses       int       `json:"misses"`
	Pause        bool      `json:"pause"`
	At           time.Time `json:"at"`
}

// RejectUnanswered rejects every order the kitchen hasn't accepted within
// the admin's time. The customer gets a full refund (nothing was cooked).
// Each miss is counted; enough of them alert ops, then pause the restaurant.
// Returns how many orders were rejected.
func (s *Service) RejectUnanswered(ctx context.Context) (int, error) {
	r := s.OpsRules(ctx)
	if r.AcceptMinutes == 0 {
		return 0, nil
	}
	ids, err := s.q.ListAcceptExpired(ctx, time.Now().Add(-time.Duration(r.AcceptMinutes)*time.Minute))
	if err != nil || len(ids) == 0 {
		return 0, err
	}
	n := 0
	for _, id := range ids {
		v, err := s.transition(ctx, nil, ActorSystem, uuid.Nil, id, Change{To: StatusRejected, Reason: ReasonNoResponse})
		if errors.Is(err, errNotAllowed) {
			continue // accepted (or cancelled) a moment ago
		}
		if err != nil {
			return n, err
		}
		n++
		if err := s.countMiss(ctx, v.RestaurantID, v.RestaurantName, r); err != nil {
			s.log.Warn("orders: counting a missed order", "restaurant", v.RestaurantID, "err", err)
		}
	}
	return n, nil
}

// countMiss raises an ops alert, and then a pause, once a restaurant has
// missed enough orders. Only one open alert of each kind exists at a time.
func (s *Service) countMiss(ctx context.Context, restaurantID uuid.UUID, name string, r OpsRules) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := q.LockRestaurantOps(ctx, restaurantID.String()); err != nil {
			return err
		}
		since := time.Now().Add(-time.Duration(r.WindowHours) * time.Hour)
		misses, err := q.CountMissedSince(ctx, ordersdb.CountMissedSinceParams{RestaurantID: restaurantID, Since: since, MaxWaitSeconds: r.maxWait()})
		if err != nil {
			return err
		}
		latest, err := q.LatestRestaurantAlert(ctx, restaurantID)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		open := err == nil && latest.ResolvedAt == nil
		kind := ""
		switch {
		case r.PauseAfter > 0 && int(misses) >= r.PauseAfter && !(open && latest.Kind == "paused"):
			kind = "paused"
		case int(misses) >= r.AlertAfter && !open:
			kind = "missed"
		}
		if kind == "" {
			return nil
		}
		if _, err := q.InsertRestaurantAlert(ctx, ordersdb.InsertRestaurantAlertParams{
			RestaurantID: restaurantID, RestaurantName: name, Kind: kind, Misses: misses,
		}); err != nil {
			return err
		}
		return outboxEvent(ctx, q, TopicMissed, restaurantID.String(),
			missedEvent{RestaurantID: restaurantID, Misses: int(misses), Pause: kind == "paused", At: time.Now()})
	})
}

// RunAcceptTimeout calls RejectUnanswered every 30 seconds until ctx ends.
func (s *Service) RunAcceptTimeout(ctx context.Context) {
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	for {
		if _, err := s.RejectUnanswered(ctx); err != nil && ctx.Err() == nil {
			s.log.Warn("orders: accept timeout", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// OpsStatus is what a kitchen sees about its own missed orders.
type OpsStatus struct {
	AcceptMinutes int  `json:"accept_minutes"`
	Misses        int  `json:"misses"`
	AlertAfter    int  `json:"alert_after"`
	PauseAfter    int  `json:"pause_after"`
	WindowHours   int  `json:"window_hours"`
	PausedByOps   bool `json:"paused_by_ops"`
}

// RestaurantOps reports a restaurant's misses against the rules.
func (s *Service) RestaurantOps(ctx context.Context, c *auth.Claims, restaurantID uuid.UUID) (OpsStatus, error) {
	if !canActForRestaurant(c, restaurantID) && !c.Staff(auth.RoleStaffOps, auth.RoleStaffCatalog) {
		return OpsStatus{}, errNotFound
	}
	r := s.OpsRules(ctx)
	since := time.Now().Add(-time.Duration(r.WindowHours) * time.Hour)
	misses, err := s.q.CountMissedSince(ctx, ordersdb.CountMissedSinceParams{RestaurantID: restaurantID, Since: since, MaxWaitSeconds: r.maxWait()})
	if err != nil {
		return OpsStatus{}, err
	}
	out := OpsStatus{AcceptMinutes: r.AcceptMinutes, Misses: int(misses), AlertAfter: r.AlertAfter, PauseAfter: r.PauseAfter, WindowHours: r.WindowHours}
	latest, err := s.q.LatestRestaurantAlert(ctx, restaurantID)
	if err == nil {
		out.PausedByOps = latest.Kind == "paused" && latest.ResolvedAt == nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return out, err
	}
	return out, nil
}

// RestaurantAlert is one entry on the ops alert list.
type RestaurantAlert = ordersdb.OrdersRestaurantAlert

// OpenAlerts lists the alerts ops hasn't handled, newest first.
func (s *Service) OpenAlerts(ctx context.Context) ([]RestaurantAlert, error) {
	out, err := s.q.OpenRestaurantAlerts(ctx)
	if out == nil {
		out = []RestaurantAlert{}
	}
	return out, err
}

// ResolveAlert marks an alert handled (ops called the restaurant).
func (s *Service) ResolveAlert(ctx context.Context, id int64, by uuid.UUID) error {
	n, err := s.q.ResolveRestaurantAlert(ctx, ordersdb.ResolveRestaurantAlertParams{ID: id, ResolvedBy: uuid.NullUUID{UUID: by, Valid: by != uuid.Nil}})
	if err == nil && n == 0 {
		return errNoAlert
	}
	return err
}
