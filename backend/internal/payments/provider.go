// Package payments takes online payments through a gateway, refunds them to
// the card/UPI they came from or to the customer's wallet, keeps the wallet,
// and reconciles our records with the gateway's every day.
//
// The gateway sits behind Provider. Until a real one is chosen, Sim plays
// the gateway: its checkout page lets a tester pay by UPI, card, net banking
// or a wallet app, or make the payment fail, and it keeps its own books so
// reconciliation has something to compare against.
package payments

import (
	"context"
	"errors"
	"net/http"
	"time"
)

// Payment methods a gateway reports.
const (
	MethodUPI        = "upi"
	MethodCard       = "card"
	MethodNetbanking = "netbanking"
	MethodWalletApp  = "wallet_app"
)

// Gateway outcomes.
const (
	StatusCreated  = "created"
	StatusCaptured = "captured"
	StatusFailed   = "failed"
)

// Checkout is where the customer goes to pay.
type Checkout struct {
	ProviderOrderID string
	// URL of the payment page. A path (starting with /) is relative to this
	// service; the app joins it to the address it already uses.
	URL string
}

// GatewayPayment is what the gateway knows about one payment.
type GatewayPayment struct {
	ProviderOrderID   string
	ProviderPaymentID string
	Status            string // created, captured, failed
	Method            string
	AmountPaise       int64
	CapturedAt        time.Time
	FailureReason     string
}

// Provider is a payment gateway.
type Provider interface {
	Name() string
	// CreateOrder starts a payment of amountPaise. returnURL is where the
	// payment page sends the customer back to (the app).
	CreateOrder(ctx context.Context, ref string, amountPaise int64, returnURL string) (Checkout, error)
	// Lookup asks the gateway what happened to an order, for when its
	// webhook is late or lost.
	Lookup(ctx context.Context, providerOrderID string) (GatewayPayment, error)
	// Refund sends money back to where it came from.
	Refund(ctx context.Context, providerPaymentID string, amountPaise int64, ref string) (refundID string, err error)
	// Captured is the gateway's settlement report: payments captured in [from, to).
	Captured(ctx context.Context, from, to time.Time) ([]GatewayPayment, error)
	// ParseWebhook checks a webhook's signature and reads it.
	ParseWebhook(r *http.Request, body []byte) (GatewayPayment, error)
}

// ErrBadSignature means a webhook didn't come from the gateway.
var ErrBadSignature = errors.New("payments: webhook signature does not match")
