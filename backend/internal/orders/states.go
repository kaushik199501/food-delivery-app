package orders

import (
	"slices"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
)

// Order statuses.
const (
	// Online orders wait here until the payment arrives; the restaurant
	// doesn't see them yet.
	StatusAwaitingPayment = "awaiting_payment"
	// Scheduled orders (#35) wait here until the kitchen needs to know.
	StatusScheduled = "scheduled"
	StatusPlaced    = "placed"
	StatusAccepted  = "accepted"
	StatusReady     = "ready"
	StatusPickedUp  = "picked_up"
	StatusDelivered = "delivered"
	StatusRejected  = "rejected"
	StatusCancelled = "cancelled"
)

func validStatus(s string) bool {
	switch s {
	case StatusAwaitingPayment, StatusScheduled, StatusPlaced, StatusAccepted, StatusReady, StatusPickedUp, StatusDelivered, StatusRejected, StatusCancelled:
		return true
	}
	return false
}

// Actor roles recorded in the status history.
const (
	ActorCustomer   = "customer"
	ActorRestaurant = "restaurant"
	ActorRider      = "rider"
	ActorAdmin      = "admin"
	ActorSystem     = "system"
)

// transitions lists, for each status, which actor may move it to which status.
// Anything not listed is refused.
var transitions = map[string]map[string][]string{
	StatusAwaitingPayment: {
		StatusPlaced:    {ActorSystem},                            // the payment arrived
		StatusScheduled: {ActorSystem},                            // the same, for a later slot
		StatusCancelled: {ActorCustomer, ActorSystem, ActorAdmin}, // system: not paid in time
	},
	StatusScheduled: {
		StatusPlaced:    {ActorSystem}, // time to cook
		StatusCancelled: {ActorCustomer, ActorAdmin},
	},
	StatusPlaced: {
		StatusAccepted:  {ActorRestaurant},
		StatusRejected:  {ActorRestaurant, ActorSystem}, // system: restaurant didn't answer in time
		StatusCancelled: {ActorCustomer, ActorAdmin},    // customer only before the kitchen starts
	},
	StatusAccepted: {
		StatusReady:     {ActorRestaurant},
		StatusPickedUp:  {ActorRestaurant},           // handed over before marking ready
		StatusCancelled: {ActorCustomer, ActorAdmin}, // customer: only within the free-cancel time (rules.go)
	},
	StatusReady: {
		StatusPickedUp:  {ActorRestaurant},
		StatusCancelled: {ActorAdmin},
	},
	StatusPickedUp: {
		StatusDelivered: {ActorRider, ActorAdmin},
		StatusCancelled: {ActorAdmin, ActorSystem}, // system: customer not reachable (dispatch checked)
	},
}

// CanTransition reports whether actor may move an order from one status to another.
func CanTransition(from, to, actor string) bool {
	for _, a := range transitions[from][to] {
		if a == actor {
			return true
		}
	}
	return false
}

// pickupTransitions replace the ones above for orders the customer collects
// (#36) or the restaurant brings (#43): no rider, the restaurant hands over against the customer's code.
var pickupTransitions = map[string]map[string][]string{
	StatusAccepted: {
		StatusReady:     {ActorRestaurant},
		StatusDelivered: {ActorRestaurant},
		StatusCancelled: {ActorCustomer, ActorAdmin},
	},
	StatusReady: {
		StatusDelivered: {ActorRestaurant},
		StatusCancelled: {ActorAdmin},
	},
}

// canMove is CanTransition for one order's way of reaching the customer.
func canMove(fulfilment, from, to, actor string) bool {
	if m, ok := pickupTransitions[from]; ok && fulfilment != Delivery {
		return slices.Contains(m[to], actor)
	}
	return CanTransition(from, to, actor)
}

// IsOpen reports whether the order still needs someone to act on it.
func IsOpen(status string) bool {
	return status == StatusScheduled || status == StatusPlaced || status == StatusAccepted || status == StatusReady || status == StatusPickedUp
}

// actorFor maps a token's app to the actor role it acts as.
func actorFor(c *auth.Claims) string {
	switch c.App {
	case "restaurant":
		return ActorRestaurant
	case "rider":
		return ActorRider
	case "admin":
		return ActorAdmin
	default:
		return ActorCustomer
	}
}
