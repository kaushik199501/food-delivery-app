package orders

import "github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"

// Order statuses.
const (
	// Online orders wait here until the payment arrives; the restaurant
	// doesn't see them yet.
	StatusAwaitingPayment = "awaiting_payment"
	StatusPlaced          = "placed"
	StatusAccepted        = "accepted"
	StatusReady           = "ready"
	StatusPickedUp        = "picked_up"
	StatusDelivered       = "delivered"
	StatusRejected        = "rejected"
	StatusCancelled       = "cancelled"
)

func validStatus(s string) bool {
	switch s {
	case StatusAwaitingPayment, StatusPlaced, StatusAccepted, StatusReady, StatusPickedUp, StatusDelivered, StatusRejected, StatusCancelled:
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
		StatusCancelled: {ActorCustomer, ActorSystem, ActorAdmin}, // system: not paid in time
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

// IsOpen reports whether the order still needs someone to act on it.
func IsOpen(status string) bool {
	return status == StatusPlaced || status == StatusAccepted || status == StatusReady || status == StatusPickedUp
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
