package realtime

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/zishang520/socket.io/servers/socket/v3"
)

// Kafka topics the gateway forwards to apps.
const (
	TopicOrderPlaced        = "order.placed"
	TopicOrderStatusChanged = "order.status_changed"
	TopicOffersChanged      = "dispatch.offers_changed"
	TopicRiderLocation      = "dispatch.rider_location"
	// From the notification service (#26): a chat message is waiting.
	TopicChat = "notify.chat"
	// Someone changed a shared cart (#38).
	TopicGroup = "group.changed"
)

// Topics is every topic the gateway consumes.
var Topics = []string{TopicOrderPlaced, TopicOrderStatusChanged, TopicOffersChanged, TopicRiderLocation, TopicChat, TopicGroup}

type orderEvent struct {
	OrderID      uuid.UUID  `json:"order_id"`
	Code         string     `json:"code"`
	Status       string     `json:"status"`
	CustomerID   uuid.UUID  `json:"customer_id"`
	RestaurantID uuid.UUID  `json:"restaurant_id"`
	RiderID      *uuid.UUID `json:"rider_id,omitempty"`
	At           time.Time  `json:"at"`
}

type offersEvent struct {
	RiderID uuid.UUID `json:"rider_id"`
	OrderID uuid.UUID `json:"order_id"`
	Reason  string    `json:"reason"`
	At      time.Time `json:"at"`
}

type locationEvent struct {
	OrderID uuid.UUID `json:"order_id"`
	Lat     float64   `json:"lat"`
	Lng     float64   `json:"lng"`
	At      time.Time `json:"at"`
}

type chatEvent struct {
	Thread  string      `json:"thread"`
	ID      int64       `json:"id"`
	To      []uuid.UUID `json:"to"`
	Support bool        `json:"support"`
}

type groupEvent struct {
	Code string      `json:"code"`
	To   []uuid.UUID `json:"to"`
}

// Forward pushes one Kafka message to the sockets that care. Unknown topics
// and unreadable messages are dropped (they are hints, not data).
func (g *Gateway) Forward(topic string, value []byte) error {
	switch topic {
	case TopicOrderPlaced, TopicOrderStatusChanged:
		var e orderEvent
		if err := json.Unmarshal(value, &e); err != nil {
			return fmt.Errorf("realtime: %s: %w", topic, err)
		}
		rooms := []socket.Room{RoomOrder(e.OrderID), RoomUser(e.CustomerID), RoomAdmin}
		if e.Status != "scheduled" { // the kitchen hears about it when it's time to cook
			rooms = append(rooms, RoomRestaurant(e.RestaurantID))
		}
		if e.RiderID != nil {
			rooms = append(rooms, RoomRider(*e.RiderID))
		}
		msg := map[string]any{"order_id": e.OrderID.String(), "code": e.Code, "status": e.Status, "at": stamp(e.At)}
		if e.RiderID != nil {
			msg["rider_id"] = e.RiderID.String()
		}
		return g.io.To(rooms...).Emit("order:updated", msg)
	case TopicOffersChanged:
		var e offersEvent
		if err := json.Unmarshal(value, &e); err != nil {
			return fmt.Errorf("realtime: %s: %w", topic, err)
		}
		return g.io.To(RoomRider(e.RiderID)).Emit("offers:changed", map[string]any{"order_id": e.OrderID.String(), "reason": e.Reason, "at": stamp(e.At)})
	case TopicRiderLocation:
		var e locationEvent
		if err := json.Unmarshal(value, &e); err != nil {
			return fmt.Errorf("realtime: %s: %w", topic, err)
		}
		// Volatile: a missed position is replaced by the next one.
		return g.io.Volatile().To(RoomOrder(e.OrderID)).Emit("rider:location", map[string]any{"order_id": e.OrderID.String(), "lat": e.Lat, "lng": e.Lng, "at": stamp(e.At)})
	case TopicChat:
		var e chatEvent
		if err := json.Unmarshal(value, &e); err != nil {
			return fmt.Errorf("realtime: %s: %w", topic, err)
		}
		rooms := make([]socket.Room, 0, len(e.To)+1)
		for _, u := range e.To {
			rooms = append(rooms, RoomUser(u))
		}
		if e.Support {
			rooms = append(rooms, RoomAdmin)
		}
		if len(rooms) == 0 {
			return nil
		}
		// Only a hint: the app fetches the new messages itself.
		return g.io.To(rooms...).Emit("chat:message", map[string]any{"thread": e.Thread, "id": e.ID})
	case TopicGroup:
		var e groupEvent
		if err := json.Unmarshal(value, &e); err != nil {
			return fmt.Errorf("realtime: %s: %w", topic, err)
		}
		if len(e.To) == 0 {
			return nil
		}
		rooms := make([]socket.Room, len(e.To))
		for i, u := range e.To {
			rooms[i] = RoomUser(u)
		}
		return g.io.To(rooms...).Emit("group:changed", map[string]any{"code": e.Code})
	}
	return nil
}

// Messages hold only strings and numbers so they survive the Redis adapter's
// msgpack hop between instances unchanged.
func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }
