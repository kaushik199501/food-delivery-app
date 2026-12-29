package payments

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kaushik199501/food-delivery-app/backend/internal/payments/paymentsdb"
)

// Sim is a pretend gateway for development and testing. It keeps its own
// books in payments.sim_gateway, serves a checkout page, and sends signed
// webhooks exactly like a real gateway would.
type Sim struct {
	q *paymentsdb.Queries
	// PublicURL is this service's address as phones see it; "" makes
	// checkout links relative.
	PublicURL string
	secret    []byte
	// deliver hands a signed webhook to the service (in-process, as the
	// gateway's HTTP call would).
	deliver func(ctx context.Context, body []byte, signature string) error
}

// NewSim returns the simulated gateway. secret signs its webhooks.
func NewSim(pool *pgxpool.Pool, publicURL, secret string) *Sim {
	return &Sim{q: paymentsdb.New(pool), PublicURL: strings.TrimRight(publicURL, "/"), secret: []byte(secret)}
}

func (s *Sim) Name() string { return "sim" }

func randomID(prefix string) string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return prefix + hex.EncodeToString(b)
}

func (s *Sim) CreateOrder(ctx context.Context, _ string, amountPaise int64, returnURL string) (Checkout, error) {
	id := randomID("simord_")
	if err := s.q.SimCreate(ctx, paymentsdb.SimCreateParams{ProviderOrderID: id, AmountPaise: amountPaise, ReturnUrl: returnURL}); err != nil {
		return Checkout{}, err
	}
	return Checkout{ProviderOrderID: id, URL: s.PublicURL + "/v1/payments/sim/" + id}, nil
}

func toGateway(g paymentsdb.PaymentsSimGateway) GatewayPayment {
	p := GatewayPayment{ProviderOrderID: g.ProviderOrderID, Status: g.Status, Method: g.Method, AmountPaise: g.AmountPaise}
	p.ProviderPaymentID = g.ProviderPaymentID.String
	if g.CapturedAt != nil {
		p.CapturedAt = *g.CapturedAt
	}
	return p
}

func (s *Sim) Lookup(ctx context.Context, id string) (GatewayPayment, error) {
	g, err := s.q.SimGet(ctx, id)
	if err != nil {
		return GatewayPayment{}, err
	}
	return toGateway(g), nil
}

func (s *Sim) Refund(ctx context.Context, paymentID string, amountPaise int64, _ string) (string, error) {
	_, err := s.q.SimRefund(ctx, paymentsdb.SimRefundParams{ProviderPaymentID: pgtype.Text{String: paymentID, Valid: true}, AmountPaise: amountPaise})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", errors.New("sim: refund is more than what is left of the payment")
	}
	if err != nil {
		return "", err
	}
	return randomID("simrfnd_"), nil
}

func (s *Sim) Captured(ctx context.Context, from, to time.Time) ([]GatewayPayment, error) {
	rows, err := s.q.SimCapturedBetween(ctx, paymentsdb.SimCapturedBetweenParams{FromTime: &from, ToTime: &to})
	out := make([]GatewayPayment, len(rows))
	for i, r := range rows {
		out[i] = toGateway(r)
	}
	return out, err
}

// sign is HMAC-SHA256 of the body, as hex (the usual gateway scheme).
func (s *Sim) sign(body []byte) string {
	m := hmac.New(sha256.New, s.secret)
	m.Write(body)
	return hex.EncodeToString(m.Sum(nil))
}

// SignatureHeader carries the webhook signature.
const SignatureHeader = "X-Sim-Signature"

func (s *Sim) ParseWebhook(r *http.Request, body []byte) (GatewayPayment, error) {
	return s.parse(body, r.Header.Get(SignatureHeader))
}

func (s *Sim) parse(body []byte, sig string) (GatewayPayment, error) {
	if !hmac.Equal([]byte(sig), []byte(s.sign(body))) {
		return GatewayPayment{}, ErrBadSignature
	}
	var p GatewayPayment
	if err := json.Unmarshal(body, &p); err != nil {
		return GatewayPayment{}, fmt.Errorf("sim webhook: %w", err)
	}
	return p, nil
}

// ---------- the checkout page ----------

var simMethods = []struct{ Value, Label, Hint string }{
	{MethodUPI, "UPI", "Google Pay, PhonePe, Paytm, BHIM or any UPI app"},
	{MethodCard, "Credit or debit card", "Visa, Mastercard, RuPay"},
	{MethodNetbanking, "Net banking", "All major banks"},
	{MethodWalletApp, "Wallets", "Paytm, PhonePe, Amazon Pay"},
}

var simPage = template.Must(template.New("checkout").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Pay {{.Amount}}</title>
<style>
 body{font-family:system-ui,-apple-system,"Segoe UI",Roboto,sans-serif;margin:0;background:#f5f3ef;color:#1c1b19}
 main{max-width:420px;margin:0 auto;padding:20px}
 .test{background:#fff4d6;color:#7a5600;border-radius:10px;padding:10px 12px;font-size:14px}
 h1{font-size:28px;margin:18px 0 4px} .muted{color:#6b6862;font-size:14px}
 label{display:flex;gap:12px;align-items:center;background:#fff;border:1.5px solid #e3dfd8;border-radius:12px;padding:14px;margin:10px 0;min-height:44px}
 label:has(input:checked){border-color:#d4382c;background:#fdecee}
 input[type=radio]{width:20px;height:20px;accent-color:#d4382c}
 button{width:100%;min-height:52px;border:0;border-radius:12px;font-size:17px;font-weight:600;margin-top:12px}
 .pay{background:#d4382c;color:#fff} .fail{background:transparent;color:#6b6862;text-decoration:underline}
 .done{background:#fff;border-radius:12px;padding:20px;text-align:center}
</style></head><body><main>
<p class="test">Test payment page. No real money moves.</p>
{{if .Done}}
 <div class="done"><h1>{{.Done}}</h1><p class="muted">You can go back to the app now.</p>
 {{if .Back}}<p><a href="{{.Back}}">Back to the app</a></p>{{end}}</div>
{{else}}
 <h1>{{.Amount}}</h1><p class="muted">Choose how to pay</p>
 <form method="post">
 {{range $i, $m := .Methods}}<label><input type="radio" name="method" value="{{$m.Value}}" {{if eq $i 0}}checked{{end}}>
   <span><strong>{{$m.Label}}</strong><br><span class="muted">{{$m.Hint}}</span></span></label>{{end}}
 <button class="pay" name="outcome" value="pay">Pay {{.Amount}}</button>
 <button class="fail" name="outcome" value="fail">Make this payment fail (for testing)</button>
 </form>
{{end}}
</main></body></html>`))

func rupees(p int64) string {
	if p%100 == 0 {
		return fmt.Sprintf("₹%d", p/100)
	}
	return fmt.Sprintf("₹%d.%02d", p/100, p%100)
}

// Routes mounts the checkout page (public: the order id is unguessable).
func (s *Sim) Routes(r chi.Router) {
	r.Get("/v1/payments/sim/{id}", s.page)
	r.Post("/v1/payments/sim/{id}", s.pay)
}

func (s *Sim) render(w http.ResponseWriter, status int, data map[string]any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = simPage.Execute(w, data)
}

func (s *Sim) page(w http.ResponseWriter, r *http.Request) {
	g, err := s.q.SimGet(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		s.render(w, http.StatusNotFound, map[string]any{"Done": "Payment link not found"})
		return
	}
	switch g.Status {
	case StatusCaptured:
		s.render(w, http.StatusOK, map[string]any{"Done": "Already paid", "Back": appLink(back(g, StatusCaptured))})
	case StatusFailed:
		s.render(w, http.StatusOK, map[string]any{"Done": "This payment failed", "Back": appLink(back(g, StatusFailed))})
	default:
		s.render(w, http.StatusOK, map[string]any{"Amount": rupees(g.AmountPaise), "Methods": simMethods})
	}
}

// appLink lets the page link to the app's own scheme (fdcustomer://...),
// which html/template would otherwise blank out. Return URLs were checked
// against PAYMENTS_RETURN_SCHEMES and PAYMENTS_RETURN_ORIGINS when the payment was opened.
func appLink(u string) template.URL { return template.URL(u) } //nolint:gosec // allowlisted scheme

// back is the app's return address with the outcome added.
func back(g paymentsdb.PaymentsSimGateway, status string) string {
	if g.ReturnUrl == "" {
		return ""
	}
	u, err := url.Parse(g.ReturnUrl)
	if err != nil {
		return ""
	}
	q := u.Query()
	q.Set("status", status)
	u.RawQuery = q.Encode()
	return u.String()
}

func (s *Sim) pay(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	method := r.FormValue("method")
	valid := false
	for _, m := range simMethods {
		valid = valid || m.Value == method
	}
	if !valid {
		method = MethodUPI
	}
	status, reason := StatusCaptured, ""
	if r.FormValue("outcome") == "fail" {
		status, reason = StatusFailed, "declined by the bank (test)"
	}
	var payID pgtype.Text
	if status == StatusCaptured {
		payID = pgtype.Text{String: randomID("simpay_"), Valid: true}
	}
	g, err := s.q.SimSettle(r.Context(), paymentsdb.SimSettleParams{ProviderOrderID: id, Status: status, ProviderPaymentID: payID, Method: method})
	if errors.Is(err, pgx.ErrNoRows) {
		s.page(w, r) // already paid or failed: show that
		return
	}
	if err != nil {
		s.render(w, http.StatusInternalServerError, map[string]any{"Done": "Something went wrong. Try again."})
		return
	}
	ev := toGateway(g)
	ev.FailureReason = reason
	body, _ := json.Marshal(ev)
	if s.deliver != nil {
		// A real gateway retries failed webhooks; here a failure is left to
		// the app's "check payment" call and the expiry job's lookup.
		_ = s.deliver(r.Context(), body, s.sign(body))
	}
	to := back(g, status)
	if to != "" {
		http.Redirect(w, r, to, http.StatusSeeOther)
		return
	}
	done := "Payment successful"
	if status == StatusFailed {
		done = "Payment failed"
	}
	s.render(w, http.StatusOK, map[string]any{"Done": done})
}

// Webhook builds a signed webhook body for a gateway payment (tests).
func (s *Sim) Webhook(p GatewayPayment) ([]byte, string) {
	body, _ := json.Marshal(p)
	return body, s.sign(body)
}
