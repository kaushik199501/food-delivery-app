package payments

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/kaushik199501/food-delivery-app/backend/internal/payments/paymentsdb"
)

func TestCompare(t *testing.T) {
	o1, o2, o3 := uuid.New(), uuid.New(), uuid.New()
	ours := []paymentsdb.PaymentsPayment{
		{OrderID: o1, AmountPaise: 50000, ProviderPaymentID: pgtype.Text{String: "pay_a", Valid: true}},
		{OrderID: o2, AmountPaise: 30000, ProviderPaymentID: pgtype.Text{String: "pay_b", Valid: true}},
		{OrderID: o3, AmountPaise: 20000, ProviderPaymentID: pgtype.Text{String: "pay_c", Valid: true}},
	}
	theirs := []GatewayPayment{
		{ProviderPaymentID: "pay_a", AmountPaise: 50000},
		{ProviderPaymentID: "pay_b", AmountPaise: 29900},
		{ProviderPaymentID: "pay_z", AmountPaise: 10000},
	}
	matched, items := compare(ours, theirs)
	if matched != 1 {
		t.Fatalf("matched = %d, want 1", matched)
	}
	got := []string{}
	for _, i := range items {
		got = append(got, i.Kind+":"+i.ProviderPaymentID)
	}
	want := "amount_differs:pay_b missing_at_gateway:pay_c missing_here:pay_z"
	if strings.Join(got, " ") != want {
		t.Fatalf("items = %v, want %s", got, want)
	}
	if *items[0].OursPaise != 30000 || *items[0].TheirsPaise != 29900 || *items[0].OrderID != o2 {
		t.Fatalf("amount_differs item wrong: %+v", items[0])
	}
	if items[2].OrderID != nil {
		t.Fatal("a payment only the gateway has can't name our order")
	}
}

func TestDayBoundsKolkata(t *testing.T) {
	// 20:00 UTC on 1 Jan is 01:30 on 2 Jan in Kolkata.
	from, to := dayBounds(time.Date(2027, 1, 1, 20, 0, 0, 0, time.UTC))
	if got := from.UTC().Format(time.RFC3339); got != "2027-01-01T18:30:00Z" {
		t.Fatalf("from = %s", got)
	}
	if to.Sub(from) != 24*time.Hour {
		t.Fatalf("day is %s long", to.Sub(from))
	}
}

func TestSimWebhookSignature(t *testing.T) {
	s := NewSim(nil, "", "secret-1")
	body, sig := s.Webhook(GatewayPayment{ProviderOrderID: "simord_1", ProviderPaymentID: "simpay_1", Status: StatusCaptured, AmountPaise: 1000})
	p, err := s.parse(body, sig)
	if err != nil || p.ProviderPaymentID != "simpay_1" || p.AmountPaise != 1000 {
		t.Fatalf("parse = %+v, %v", p, err)
	}
	if _, err := s.parse(body, "00"+sig[2:]); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("tampered signature: %v", err)
	}
	if _, err := NewSim(nil, "", "other").parse(body, sig); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("other secret: %v", err)
	}
}

func TestBackLink(t *testing.T) {
	g := paymentsdb.PaymentsSimGateway{ReturnUrl: "fdcustomer://payment-done?x=1"}
	if got := back(g, StatusFailed); got != "fdcustomer://payment-done?status=failed&x=1" {
		t.Fatalf("back = %s", got)
	}
	if back(paymentsdb.PaymentsSimGateway{}, StatusCaptured) != "" {
		t.Fatal("no return url → no link")
	}
	// The page must keep the app's scheme, not blank it out.
	var b bytes.Buffer
	if err := simPage.Execute(&b, map[string]any{"Done": "Already paid", "Back": appLink(back(g, StatusCaptured))}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), `href="fdcustomer://payment-done?status=captured&amp;x=1"`) {
		t.Fatalf("page link lost: %s", b.String())
	}
}

func TestReturnURLAllowlist(t *testing.T) {
	s := NewService(nil, NewSim(nil, "", "x"), []string{"fdcustomer", " https://www.example.in/ ", "http://localhost:3002", ""}, nil)
	for raw, ok := range map[string]bool{
		"":                                     true,
		"fdcustomer://payment-done":            true,
		"https://www.example.in/orders/1?x=1":  true,
		"http://localhost:3002/orders/1":       true,
		"http://www.example.in/orders/1":       false, // not over plain http
		"https://www.example.in.evil.test/":    false,
		"https://www.example.in@evil.test/":    false,
		"https://user@www.example.in/orders/1": false,
		"https://evil.test/":                   false,
		"//www.example.in/orders/1":            false,
		"javascript:alert(1)":                  false,
		"otherapp://payment-done":              false,
	} {
		if got := s.checkReturn(raw) == nil; got != ok {
			t.Errorf("checkReturn(%q) allowed = %v, want %v", raw, got, ok)
		}
	}
}
