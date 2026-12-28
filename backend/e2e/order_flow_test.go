//go:build e2e

// Package e2e drives the running app over HTTP, the way the apps do:
// a customer orders, the restaurant accepts, a rider is found, the food is
// handed over and delivered, and the ledger books it and still balances.
//
// Start the app first (make demo), then: make e2e
//
// It creates its own restaurant owner, admin and rider (fresh each run) so it
// never touches the demo logins. OTP codes are read from the identity log,
// where the dev SMS sender prints them.
package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"mime/multipart"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pquerna/otp/totp"

	"github.com/kaushik199501/food-delivery-app/backend/internal/identity"
	"github.com/kaushik199501/food-delivery-app/backend/internal/identity/identitydb"
	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/auth"
)

const restaurantSlug = "park-street-thakurbari"

var (
	catalogURL  = env("E2E_CATALOG_URL", "http://localhost:8081")
	identityURL = env("E2E_IDENTITY_URL", "http://localhost:8082")
	ordersURL   = env("E2E_ORDERS_URL", "http://localhost:8083")
	dispatchURL = env("E2E_DISPATCH_URL", "http://localhost:8084")
	ledgerURL   = env("E2E_LEDGER_URL", "http://localhost:8086")
	notifyURL   = env("E2E_NOTIFY_URL", "http://localhost:8087")
	// Prints the identity service's log, where dev OTPs appear.
	otpLogCmd = env("E2E_OTP_LOG_CMD", "docker compose logs --no-log-prefix --since 5m identity")
)

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func TestOrderEndToEnd(t *testing.T) {
	ctx := context.Background()
	start := time.Now()
	step := func(format string, a ...any) {
		t.Logf("%6.2fs  %s", time.Since(start).Seconds(), fmt.Sprintf(format, a...))
	}

	// ---- Accounts (staff and riders can't sign themselves up) ----
	conn, err := pgx.Connect(ctx, env("DATABASE_URL", "postgres://delivery:delivery@localhost:5432/delivery?sslmode=disable"))
	if err != nil {
		t.Fatalf("connect to Postgres (is the app running? make demo): %v", err)
	}
	defer conn.Close(ctx)
	var restaurantID uuid.UUID
	var rLat, rLng float64
	if err := conn.QueryRow(ctx, `SELECT id, ST_Y(location::geometry), ST_X(location::geometry) FROM catalog.restaurants WHERE slug = $1`,
		restaurantSlug).Scan(&restaurantID, &rLat, &rLng); err != nil {
		t.Fatalf("find %s (seeded?): %v", restaurantSlug, err)
	}
	run := fmt.Sprintf("%d", time.Now().UnixNano()%1e9)
	q := identitydb.New(conn)
	const pw = "E2E-password-123"
	ownerEmail, adminEmail := "e2e-owner-"+run+"@e2e.test", "e2e-admin-"+run+"@e2e.test"
	makeStaff(t, ctx, q, ownerEmail, pw, auth.RoleRestaurantOwner, uuid.NullUUID{UUID: restaurantID, Valid: true})
	makeStaff(t, ctx, q, adminEmail, pw, auth.RoleAdmin, uuid.NullUUID{})
	riderPhone := randomPhone()
	makeRider(t, ctx, q, riderPhone)

	// ---- Logins ----
	owner := staffLogin(t, ownerEmail, pw, "restaurant")
	admin := staffLogin(t, adminEmail, pw, "admin")
	rider := phoneLogin(t, riderPhone, "rider")
	customerPhone := randomPhone()
	customer := phoneLogin(t, customerPhone, "customer")
	step("logged in: customer %s, rider %s, restaurant owner, admin", customerPhone, riderPhone)

	// ---- New rider: documents first, then online at the restaurant ----
	if status, b := send(t, "POST", dispatchURL+"/v1/dispatch/rider/online", rider, map[string]any{"lat": rLat, "lng": rLng}); status != 403 || !strings.Contains(string(b), "kyc_needed") {
		t.Fatalf("rider without documents went online: %d %s", status, b)
	}
	var kyc struct {
		KYCStatus string `json:"kyc_status"`
	}
	call(t, "PUT", dispatchURL+"/v1/dispatch/rider/profile/kyc", rider, map[string]any{
		"full_name": "E2E Rider", "vehicle": "scooter", "vehicle_number": "WB02AB" + run[len(run)-4:],
		"licence_number": "WB0620190012345", "pan": "ABCPE1234F", "bank_account": "1234567890" + run[len(run)-2:], "ifsc": "SBIN0001234",
	}, &kyc)
	if kyc.KYCStatus != "verified" {
		t.Fatalf("rider documents not verified: %s", kyc.KYCStatus)
	}
	step("rider documents verified (simulated checks)")
	call(t, "POST", dispatchURL+"/v1/dispatch/rider/online", rider, map[string]any{"lat": rLat, "lng": rLng}, nil)

	// ---- Customer orders two dishes, cash on delivery ----
	var page struct {
		Menu []struct {
			Items []struct {
				ID          string `json:"id"`
				Name        string `json:"name"`
				IsAvailable bool   `json:"is_available"`
				Variants    []struct {
					ID string `json:"id"`
				} `json:"variants"`
				AddonGroups []struct {
					Min    int `json:"min"`
					Addons []struct {
						ID string `json:"id"`
					} `json:"addons"`
				} `json:"addon_groups"`
			} `json:"items"`
		} `json:"menu"`
	}
	call(t, "GET", catalogURL+"/v1/restaurants/"+restaurantID.String(), "", nil, &page)
	// Two plain dishes, and one with a size and an add-on (#19).
	var lines []map[string]any
	custom := false
	for _, c := range page.Menu {
		for _, it := range c.Items {
			plain := len(it.Variants) == 0 && len(it.AddonGroups) == 0
			switch {
			case !it.IsAvailable:
			case plain && len(lines) < 2:
				lines = append(lines, map[string]any{"item_id": it.ID, "quantity": 1})
			case !plain && !custom && len(it.Variants) > 0 && len(it.AddonGroups) > 0:
				custom = true
				lines = append(lines, map[string]any{"item_id": it.ID, "quantity": 2,
					"variant_id": it.Variants[len(it.Variants)-1].ID, "addon_ids": []string{it.AddonGroups[0].Addons[0].ID}})
			}
		}
	}
	if len(lines) == 0 {
		t.Fatal("nothing in stock at the restaurant")
	}
	cart := map[string]any{
		"restaurant_id": restaurantID,
		"lines":         lines,
		"address":       map[string]any{"text": "E2E test, 5 Camac Street", "lat": rLat - 0.006, "lng": rLng + 0.004},
	}
	var quote struct {
		Bill struct {
			TotalPaise int64 `json:"total_paise"`
		} `json:"bill"`
	}
	call(t, "POST", ordersURL+"/v1/orders/quote", customer, cart, &quote)
	cart["payment_method"], cart["idempotency_key"] = "cod", "e2e-"+run
	var order orderView
	call(t, "POST", ordersURL+"/v1/orders", customer, cart, &order)
	step("placed order %s for ₹%.2f", order.Code, float64(quote.Bill.TotalPaise)/100)
	if order.Bill.TotalPaise != quote.Bill.TotalPaise {
		t.Fatalf("placed total %d differs from quote %d", order.Bill.TotalPaise, quote.Bill.TotalPaise)
	}
	if custom {
		found := false
		for _, l := range order.Items {
			found = found || l.Options != ""
		}
		if !found {
			t.Fatalf("the customised line lost its size and add-on: %+v", order.Items)
		}
		step("customised line kept its choices")
	}

	// ---- The restaurant sees it on its board and accepts ----
	waitFor(t, 10*time.Second, "order on the restaurant board", func() bool {
		var board struct {
			Orders []orderView `json:"orders"`
		}
		call(t, "GET", ordersURL+"/v1/restaurants/"+restaurantID.String()+"/orders/open", owner, nil, &board)
		for _, o := range board.Orders {
			if o.ID == order.ID {
				return true
			}
		}
		return false
	})
	call(t, "POST", ordersURL+"/v1/orders/"+order.ID+"/accept", owner, map[string]any{"prep_minutes": 10}, nil)
	step("restaurant accepted")

	// ---- Dispatch offers it to the rider, who accepts ----
	waitFor(t, 20*time.Second, "an offer for the rider", func() bool {
		var offers struct {
			Offers []struct {
				OrderID string `json:"order_id"`
			} `json:"offers"`
		}
		call(t, "GET", dispatchURL+"/v1/dispatch/rider/offers", rider, nil, &offers)
		for _, o := range offers.Offers {
			if o.OrderID == order.ID {
				return true
			}
		}
		return false
	})
	call(t, "POST", dispatchURL+"/v1/dispatch/rider/offers/"+order.ID+"/accept", rider, nil, nil)
	step("rider accepted the offer")
	waitFor(t, 10*time.Second, "rider on the order", func() bool {
		call(t, "GET", ordersURL+"/v1/orders/"+order.ID, rider, nil, &order)
		return order.PickupOTP != ""
	})

	// ---- Food ready, handed over with the rider's code, delivered with the customer's ----
	call(t, "POST", ordersURL+"/v1/orders/"+order.ID+"/ready", owner, nil, nil)
	wrong := "0000"
	if order.PickupOTP == wrong {
		wrong = "1111"
	}
	expectError(t, "POST", ordersURL+"/v1/orders/"+order.ID+"/handover", owner, map[string]any{"otp": wrong})
	call(t, "POST", ordersURL+"/v1/orders/"+order.ID+"/handover", owner, map[string]any{"otp": order.PickupOTP}, nil)
	step("handed over to the rider (a wrong pickup code was refused first)")

	// ---- Customer and rider message each other without seeing numbers ----
	thread := "order:" + order.ID
	call(t, "POST", notifyURL+"/v1/notify/devices", customer, map[string]any{"token": "ExponentPushToken[e2e-" + run + "]", "app": "customer", "locale": "en"}, nil)
	var sent struct {
		Body string `json:"body"`
	}
	waitFor(t, 20*time.Second, "the order chat to open", func() bool {
		code, b := send(t, "POST", notifyURL+"/v1/notify/chat/"+thread, customer, map[string]any{"body": "Ring 98300 12345, gate 2"})
		if code != 201 {
			return false
		}
		return json.Unmarshal(b, &sent) == nil
	})
	if sent.Body != "Ring [number hidden], gate 2" {
		t.Fatalf("number not hidden: %q", sent.Body)
	}
	var chat struct {
		Messages []struct {
			Mine bool   `json:"mine"`
			Body string `json:"body"`
		} `json:"messages"`
	}
	call(t, "GET", notifyURL+"/v1/notify/chat/"+thread, rider, nil, &chat)
	if len(chat.Messages) != 1 || chat.Messages[0].Mine {
		t.Fatalf("rider's view of the chat: %+v", chat.Messages)
	}
	var masked struct {
		Number string `json:"number"`
		PIN    string `json:"pin"`
		Error  struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	code, b := send(t, "POST", notifyURL+"/v1/notify/calls", customer, map[string]any{"order_id": order.ID})
	_ = json.Unmarshal(b, &masked)
	switch {
	case code == 200 && masked.Number != "" && len(masked.PIN) == 4:
		step("chat hid the phone number; masked call gives %s with a PIN", masked.Number)
	case code == 409 && masked.Error.Code == "calls_off":
		step("chat hid the phone number; calls are off (NOTIFY_MASKED_NUMBER not set)")
	default:
		t.Fatalf("masked call: %d %s", code, b)
	}

	var mine orderView
	call(t, "GET", ordersURL+"/v1/orders/"+order.ID, customer, nil, &mine)
	if mine.DeliveryOTP == "" {
		t.Fatal("customer can't see the delivery code")
	}
	call(t, "POST", ordersURL+"/v1/orders/"+order.ID+"/deliver", rider, map[string]any{"otp": mine.DeliveryOTP}, nil)
	call(t, "GET", ordersURL+"/v1/orders/"+order.ID, customer, nil, &mine)
	if mine.Status != "delivered" {
		t.Fatalf("status %q, want delivered", mine.Status)
	}
	step("delivered")

	// ---- The ledger booked the order and still balances ----
	waitFor(t, 20*time.Second, "ledger postings for the order", func() bool {
		var entries struct {
			Lines []struct {
				AccountCode string `json:"account_code"`
				AmountPaise int64  `json:"amount_paise"`
			} `json:"lines"`
		}
		call(t, "GET", ledgerURL+"/v1/ledger/orders/"+order.ID, admin, nil, &entries)
		var sum int64
		kinds := map[string]bool{}
		for _, l := range entries.Lines {
			sum += l.AmountPaise
			kinds[l.AccountCode] = true
		}
		if len(entries.Lines) > 0 && sum != 0 {
			t.Fatalf("order postings sum to %d paise, want 0", sum)
		}
		return len(kinds) >= 3 && hasPrefix(kinds, "rider")
	})
	var trial struct {
		SumPaise int64 `json:"sum_paise"`
		Balanced bool  `json:"balanced"`
	}
	call(t, "GET", ledgerURL+"/v1/ledger/trial-balance", admin, nil, &trial)
	if !trial.Balanced || trial.SumPaise != 0 {
		t.Fatalf("trial balance off by %d paise", trial.SumPaise)
	}
	step("ledger booked the sale, commission and rider pay; trial balance is zero")

	// ---- Rider hands the cash in at a hub; the ledger books the deposit ----
	var riderID string
	call(t, "GET", dispatchURL+"/v1/dispatch/rider/profile", rider, nil, &struct {
		RiderID *string `json:"rider_id"`
	}{&riderID})
	var cash struct {
		CashPaise int64 `json:"cash_paise"`
	}
	waitFor(t, 10*time.Second, "dispatch to count the cash collected", func() bool {
		call(t, "GET", dispatchURL+"/v1/dispatch/rider/cash", rider, nil, &cash)
		return cash.CashPaise == quote.Bill.TotalPaise
	})
	call(t, "POST", dispatchURL+"/v1/dispatch/admin/riders/"+riderID+"/deposits", admin,
		map[string]any{"amount_paise": cash.CashPaise, "method": "hub", "reference": "e2e"}, nil)
	waitFor(t, 20*time.Second, "ledger to book the deposit", func() bool {
		var bal struct {
			CashInHandPaise int64 `json:"cash_in_hand_paise"`
		}
		call(t, "GET", ledgerURL+"/v1/ledger/rider", rider, nil, &bal)
		return bal.CashInHandPaise == 0
	})
	step("rider deposited ₹%.2f cash; dispatch and the ledger both show none left", float64(cash.CashPaise)/100)

	// ---- The owner sees the order in their next payout (#25) ----
	var payouts struct {
		Upcoming struct {
			Orders    int   `json:"orders"`
			FoodPaise int64 `json:"food_paise"`
			PayPaise  int64 `json:"pay_paise"`
		} `json:"upcoming"`
	}
	call(t, "GET", ledgerURL+"/v1/ledger/restaurants/"+restaurantID.String()+"/payouts", owner, nil, &payouts)
	if payouts.Upcoming.Orders < 1 || payouts.Upcoming.PayPaise <= 0 || payouts.Upcoming.PayPaise >= payouts.Upcoming.FoodPaise {
		t.Fatalf("next payout: %+v", payouts.Upcoming)
	}
	step("owner's next payout counts the order: %d orders, ₹%.2f to the bank so far", payouts.Upcoming.Orders, float64(payouts.Upcoming.PayPaise)/100)

	// ---- The customer was told about each step (simulated without push keys) ----
	waitFor(t, 20*time.Second, "a delivered message for the customer", func() bool {
		var log struct {
			Messages []struct {
				Template string `json:"template"`
				OrderID  string `json:"order_id"`
			} `json:"messages"`
		}
		call(t, "GET", notifyURL+"/v1/notify/admin/messages", admin, nil, &log)
		for _, m := range log.Messages {
			if m.OrderID == order.ID && m.Template == "order.delivered" {
				return true
			}
		}
		return false
	})
	step("message log has the customer's delivered notification")

	// ---- A support chat reaches the admin inbox ----
	call(t, "POST", notifyURL+"/v1/notify/chat/support:me", customer, map[string]any{"body": "Was my order " + order.Code + " paid in cash?"}, nil)
	var inbox struct {
		Threads []struct {
			Waiting     bool   `json:"waiting"`
			LastPreview string `json:"last_preview"`
		} `json:"threads"`
	}
	call(t, "GET", notifyURL+"/v1/notify/admin/support?status=open", admin, nil, &inbox)
	if len(inbox.Threads) == 0 || !inbox.Threads[0].Waiting || !strings.Contains(inbox.Threads[0].LastPreview, order.Code) {
		t.Fatalf("support inbox: %+v", inbox.Threads)
	}
	step("customer's support message is waiting in the admin inbox")

	// ---- A missing dish: refunded by the rules, or decided at the desk (#27) ----
	var mineNow orderView
	call(t, "GET", ordersURL+"/v1/orders/"+order.ID, customer, nil, &mineNow)
	line := mineNow.Items[len(mineNow.Items)-1]
	var ticket struct {
		ID                    string `json:"id"`
		Status                string `json:"status"`
		RefundPaise           int64  `json:"refund_paise"`
		RestaurantChargePaise int64  `json:"restaurant_charge_paise"`
		ClaimedPaise          int64  `json:"claimed_paise"`
	}
	postTicket(t, ordersURL+"/v1/orders/"+order.ID+"/tickets", customer,
		map[string]any{"issue": "missing_items", "items": []map[string]any{{"line_no": line.LineNo, "quantity": 1}}, "note": "e2e: not in the bag"}, &ticket)
	if ticket.Status == "open" {
		call(t, "POST", ordersURL+"/v1/admin/tickets/"+ticket.ID+"/decide", admin,
			map[string]any{"refund_paise": ticket.ClaimedPaise, "fault": "restaurant", "note": "Sorry, refunded."}, &ticket)
	}
	if ticket.Status != "resolved" || ticket.RefundPaise != ticket.ClaimedPaise || ticket.RestaurantChargePaise <= 0 {
		t.Fatalf("complaint: %+v", ticket)
	}
	var complaints struct {
		Tickets []struct {
			ID string `json:"id"`
		} `json:"tickets"`
		AwaitingAnswer int `json:"awaiting_answer"`
	}
	call(t, "GET", ordersURL+"/v1/restaurants/"+restaurantID.String()+"/tickets", owner, nil, &complaints)
	if len(complaints.Tickets) == 0 || complaints.Tickets[0].ID != ticket.ID || complaints.AwaitingAnswer < 1 {
		t.Fatalf("restaurant complaints: %+v", complaints)
	}
	call(t, "POST", ordersURL+"/v1/tickets/"+ticket.ID+"/respond", owner, map[string]any{"accept": true}, nil)
	waitFor(t, 20*time.Second, "ledger to book the complaint refund", func() bool {
		var entries struct {
			Lines []struct {
				AccountCode string `json:"account_code"`
			} `json:"lines"`
		}
		call(t, "GET", ledgerURL+"/v1/ledger/orders/"+order.ID, admin, nil, &entries)
		for _, l := range entries.Lines {
			if l.AccountCode == "platform:complaint_recoveries" {
				return true
			}
		}
		return false
	})
	step("missing dish refunded ₹%.2f to the wallet; restaurant accepted a ₹%.2f charge; ledger booked both",
		float64(ticket.RefundPaise)/100, float64(ticket.RestaurantChargePaise)/100)

	// ---- Rated, reviewed and tipped after delivery (#28) ----
	var earned struct {
		EarnedPaise int64 `json:"earned_paise"`
	}
	call(t, "GET", ledgerURL+"/v1/ledger/rider", rider, nil, &earned)
	before := earned.EarnedPaise
	call(t, "PUT", ordersURL+"/v1/orders/"+order.ID+"/rating", customer, map[string]any{
		"food_stars": 5, "delivery_stars": 5, "food_tags": []string{"tasty"}, "delivery_tags": []string{"polite"}, "review": "e2e: lovely food",
	}, nil)
	var reviews struct {
		Summary struct {
			RatingCount int `json:"rating_count"`
		} `json:"summary"`
		Reviews []struct {
			Review string `json:"review"`
		} `json:"reviews"`
	}
	call(t, "GET", ordersURL+"/v1/restaurants/"+restaurantID.String()+"/reviews", "", nil, &reviews)
	if reviews.Summary.RatingCount < 1 || len(reviews.Reviews) == 0 || reviews.Reviews[0].Review != "e2e: lovely food" {
		t.Fatalf("public reviews: %+v", reviews)
	}
	waitFor(t, 20*time.Second, "catalog to show the new rating count", func() bool {
		var p struct {
			Restaurant struct {
				RatingCount int `json:"rating_count"`
			} `json:"restaurant"`
		}
		call(t, "GET", catalogURL+"/v1/restaurants/"+restaurantID.String(), "", nil, &p)
		return p.Restaurant.RatingCount == reviews.Summary.RatingCount
	})
	call(t, "POST", ordersURL+"/v1/orders/"+order.ID+"/tip", customer, map[string]any{"amount_paise": 3000, "method": "wallet"}, nil)
	waitFor(t, 20*time.Second, "ledger to pay the rider the tip", func() bool {
		call(t, "GET", ledgerURL+"/v1/ledger/rider", rider, nil, &earned)
		return earned.EarnedPaise == before+3000
	})
	step("rated 5★ with a review (public, catalog rating updated); ₹30 tip from the wallet went to the rider")

	// ---- Restaurant operations (#29) ----
	// An order nobody accepts is rejected for the kitchen and refunded. The
	// test backdates it rather than wait 8 minutes, then moves it outside the
	// miss window so repeated runs never pause the demo restaurant.
	cart["idempotency_key"] = "e2e-unanswered-" + run
	var unanswered orderView
	call(t, "POST", ordersURL+"/v1/orders", customer, cart, &unanswered)
	if _, err := conn.Exec(ctx, `UPDATE orders.orders SET placed_at = now() - interval '9 minutes' WHERE id = $1`, unanswered.ID); err != nil {
		t.Fatal(err)
	}
	var gone struct {
		Status       string `json:"status"`
		CancelReason string `json:"cancel_reason"`
	}
	waitFor(t, 45*time.Second, "the unanswered order to be rejected", func() bool {
		call(t, "GET", ordersURL+"/v1/orders/"+unanswered.ID, customer, nil, &gone)
		return gone.Status == "rejected"
	})
	if gone.CancelReason != "no_response" {
		t.Fatalf("unanswered order reason %q", gone.CancelReason)
	}
	var ops struct {
		Misses        int `json:"misses"`
		AcceptMinutes int `json:"accept_minutes"`
	}
	call(t, "GET", ordersURL+"/v1/restaurants/"+restaurantID.String()+"/ops", owner, nil, &ops)
	if ops.Misses < 1 || ops.AcceptMinutes == 0 {
		t.Fatalf("ops status %+v", ops)
	}
	if _, err := conn.Exec(ctx, `UPDATE orders.orders SET placed_at = now() - interval '8 days' WHERE id = $1`, unanswered.ID); err != nil {
		t.Fatal(err)
	}
	var sales struct {
		Orders     int   `json:"orders"`
		SalesPaise int64 `json:"sales_paise"`
		Days       []any `json:"days"`
		TopDishes  []any `json:"top_dishes"`
	}
	call(t, "GET", ordersURL+"/v1/restaurants/"+restaurantID.String()+"/sales?days=7", owner, nil, &sales)
	if sales.Orders < 1 || sales.SalesPaise <= 0 || len(sales.Days) != 7 || len(sales.TopDishes) == 0 {
		t.Fatalf("sales %+v", sales)
	}
	step("unanswered order %s auto-rejected after %d min; sales dashboard shows %d orders, ₹%.0f this week", unanswered.Code, ops.AcceptMinutes, sales.Orders, float64(sales.SalesPaise)/100)

	// ---- Admin operations (#30) ----
	// An admin adds a support colleague, who can open orders but not change
	// settings; the refused attempt is in the audit log. A zone incident
	// fee shows up in the next quote as surge.
	var colleague struct {
		ID                string `json:"id"`
		TemporaryPassword string `json:"temporary_password"`
	}
	supportEmail := "e2e-support-" + run + "@e2e.test"
	call(t, "POST", identityURL+"/v1/admin/staff", admin, map[string]any{"email": supportEmail, "full_name": "E2E Support", "roles": []string{"staff_support"}}, &colleague)
	support := staffLogin(t, supportEmail, colleague.TemporaryPassword, "admin")
	if status, b := send(t, "GET", ordersURL+"/v1/orders/"+order.ID, support, nil); status != 200 {
		t.Fatalf("support can't open an order: %d %s", status, b)
	}
	if status, _ := send(t, "PUT", ordersURL+"/v1/admin/settings/pricing", support, map[string]any{"small_cart_fee_paise": 0}); status != 403 {
		t.Fatalf("support changed pricing settings: %d", status)
	}
	var audit struct {
		Events []struct {
			Path   string `json:"path"`
			Status int    `json:"status"`
		} `json:"events"`
	}
	waitFor(t, 10*time.Second, "the refused change in the audit log", func() bool {
		call(t, "GET", identityURL+"/v1/admin/audit?actor_id="+colleague.ID, admin, nil, &audit)
		return len(audit.Events) > 0 && audit.Events[0].Status == 403 && audit.Events[0].Path == "/v1/admin/settings/pricing"
	})
	var zoneID uuid.UUID
	var incident struct {
		Paused       bool
		PauseReason  string
		DelayMinutes int16
		DelayReason  string
		ExtraFee     int32
	}
	err = conn.QueryRow(ctx, `SELECT id, is_paused, pause_reason, delay_minutes, delay_reason, extra_fee_paise FROM catalog.zones
		WHERE ST_Covers(area, ST_MakePoint($1::float8, $2::float8)::geography) ORDER BY ST_Area(area) LIMIT 1`, rLng+0.004, rLat-0.006).
		Scan(&zoneID, &incident.Paused, &incident.PauseReason, &incident.DelayMinutes, &incident.DelayReason, &incident.ExtraFee)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		step("support colleague added: can open orders, refused on settings (in the audit log); no zones set up, fee check skipped")
	case err != nil:
		t.Fatal(err)
	default:
		var before, after struct {
			Bill struct {
				SurgeFeePaise int64 `json:"surge_fee_paise"`
			} `json:"bill"`
		}
		basket := map[string]any{"restaurant_id": cart["restaurant_id"], "lines": cart["lines"], "address": cart["address"]}
		call(t, "POST", ordersURL+"/v1/orders/quote", customer, basket, &before)
		zone := catalogURL + "/v1/admin/zones/" + zoneID.String() + "/incident"
		call(t, "PUT", zone, admin, map[string]any{"paused": false, "delay_minutes": 0, "delay_reason": "rain", "extra_fee_paise": 2000}, nil)
		defer call(t, "PUT", zone, admin, map[string]any{"paused": incident.Paused, "pause_reason": incident.PauseReason,
			"delay_minutes": incident.DelayMinutes, "delay_reason": incident.DelayReason, "extra_fee_paise": incident.ExtraFee}, nil)
		call(t, "POST", ordersURL+"/v1/orders/quote", customer, basket, &after)
		if after.Bill.SurgeFeePaise-before.Bill.SurgeFeePaise != 2000-int64(incident.ExtraFee) {
			t.Fatalf("zone fee: surge %d before, %d after", before.Bill.SurgeFeePaise, after.Bill.SurgeFeePaise)
		}
		step("support colleague added: can open orders, refused on settings (in the audit log); ₹20 rain fee in the zone shows in the quote")
	}

	// Leave the rider offline so the demo riders get the next offers.
	call(t, "POST", dispatchURL+"/v1/dispatch/rider/offline", rider, nil, nil)
}

type orderView struct {
	ID          string `json:"id"`
	Code        string `json:"code"`
	Status      string `json:"status"`
	PickupOTP   string `json:"pickup_otp"`
	DeliveryOTP string `json:"delivery_otp"`
	Bill        struct {
		TotalPaise int64 `json:"total_paise"`
	} `json:"bill"`
	Items []struct {
		Name    string `json:"name"`
		Options string `json:"options"`
		LineNo  int    `json:"line_no"`
	} `json:"items"`
}

// postTicket sends a complaint the way the app does: multipart, the JSON in field "ticket".
func postTicket(t *testing.T, url, token string, ticket, out any) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	b, _ := json.Marshal(ticket)
	_ = w.WriteField("ticket", string(b))
	_ = w.Close()
	req, _ := http.NewRequest("POST", url, &buf)
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode >= 300 {
		t.Fatalf("POST %s: %d %s", url, res.StatusCode, body)
	}
	if err := json.Unmarshal(body, out); err != nil {
		t.Fatal(err)
	}
}

func hasPrefix(set map[string]bool, prefix string) bool {
	for k := range set {
		if strings.HasPrefix(k, prefix) {
			return true
		}
	}
	return false
}

// ---------- accounts ----------

func makeStaff(t *testing.T, ctx context.Context, q *identitydb.Queries, email, pw, role string, scope uuid.NullUUID) {
	t.Helper()
	hash, err := identity.HashPassword(pw)
	if err != nil {
		t.Fatal(err)
	}
	id, err := q.CreateStaffUser(ctx, identitydb.CreateStaffUserParams{
		Email: pgtype.Text{String: email, Valid: true}, PasswordHash: pgtype.Text{String: hash, Valid: true}, FullName: "E2E " + role,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := q.AddRole(ctx, identitydb.AddRoleParams{UserID: id, Role: role, ScopeID: scope}); err != nil {
		t.Fatal(err)
	}
}

func makeRider(t *testing.T, ctx context.Context, q *identitydb.Queries, phone string) {
	t.Helper()
	id, err := q.CreatePhoneUser(ctx, identitydb.CreatePhoneUserParams{
		Phone: pgtype.Text{String: "+91" + phone, Valid: true}, FullName: "E2E Rider",
		DateOfBirth: pgtype.Date{Time: time.Date(1995, 5, 5, 0, 0, 0, 0, time.UTC), Valid: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := q.AddRole(ctx, identitydb.AddRoleParams{UserID: id, Role: auth.RoleRider}); err != nil {
		t.Fatal(err)
	}
}

// randomPhone is a valid-looking Indian mobile number in a range no real
// demo account uses.
func randomPhone() string { return fmt.Sprintf("7%09d", rand.IntN(1e9)) }

// ---------- logins ----------

type loginResult struct {
	Status      string `json:"status"`
	SignupToken string `json:"signup_token"`
	MFAToken    string `json:"mfa_token"`
	Tokens      struct {
		AccessToken string `json:"access_token"`
	} `json:"tokens"`
}

func staffLogin(t *testing.T, email, pw, app string) string {
	t.Helper()
	var res loginResult
	call(t, "POST", identityURL+"/v1/auth/login", "", map[string]any{"email": email, "password": pw, "app": app}, &res)
	if res.Status != "totp_setup_required" {
		t.Fatalf("staff login: status %q", res.Status)
	}
	var enroll struct {
		Secret string `json:"secret"`
	}
	call(t, "POST", identityURL+"/v1/auth/totp/setup", "", map[string]any{"mfa_token": res.MFAToken}, &enroll)
	code, err := totp.GenerateCode(enroll.Secret, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	call(t, "POST", identityURL+"/v1/auth/totp/confirm", "", map[string]any{"mfa_token": res.MFAToken, "code": code}, &res)
	if res.Tokens.AccessToken == "" {
		t.Fatalf("no token after 2FA setup for %s", email)
	}
	return res.Tokens.AccessToken
}

func phoneLogin(t *testing.T, phone, app string) string {
	t.Helper()
	call(t, "POST", identityURL+"/v1/auth/otp/request", "", map[string]any{"phone": phone, "app": app}, nil)
	code := otpFromLog(t, "+91"+phone)
	var res loginResult
	call(t, "POST", identityURL+"/v1/auth/otp/verify", "", map[string]any{"phone": phone, "code": code, "app": app}, &res)
	if res.Status == "signup_required" {
		call(t, "POST", identityURL+"/v1/auth/signup", "", map[string]any{
			"signup_token": res.SignupToken, "full_name": "E2E Customer", "date_of_birth": "1994-02-03",
		}, &res)
	} else if res.Status != "ok" {
		t.Fatalf("%s login: status %q", app, res.Status)
	}
	if res.Tokens.AccessToken == "" {
		t.Fatalf("%s login: no token", app)
	}
	return res.Tokens.AccessToken
}

func otpFromLog(t *testing.T, phone string) string {
	t.Helper()
	re := regexp.MustCompile(`"phone":"` + regexp.QuoteMeta(phone) + `","code":"(\d+)"`)
	var code string
	waitFor(t, 10*time.Second, "OTP for "+phone+" in the identity log", func() bool {
		cmd := exec.Command("sh", "-c", otpLogCmd)
		cmd.Dir = "../.." // repo root, where docker-compose.yml is
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v\n%s", otpLogCmd, err, out)
		}
		if m := re.FindAllSubmatch(out, -1); len(m) > 0 {
			code = string(m[len(m)-1][1])
			return true
		}
		return false
	})
	return code
}

// ---------- HTTP ----------

var client = &http.Client{Timeout: 10 * time.Second}

func send(t *testing.T, method, url, token string, body any) (int, []byte) {
	t.Helper()
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, url, r)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v (is the app running? make demo)", method, url, err)
	}
	defer res.Body.Close()
	out, _ := io.ReadAll(res.Body)
	return res.StatusCode, out
}

func call(t *testing.T, method, url, token string, body, out any) {
	t.Helper()
	status, b := send(t, method, url, token, body)
	if status >= 300 {
		t.Fatalf("%s %s: %d %s", method, url, status, b)
	}
	if out != nil && len(b) > 0 {
		if err := json.Unmarshal(b, out); err != nil {
			t.Fatalf("%s %s: decode: %v", method, url, err)
		}
	}
}

func expectError(t *testing.T, method, url, token string, body any) {
	t.Helper()
	if status, b := send(t, method, url, token, body); status < 400 {
		t.Fatalf("%s %s: want an error, got %d %s", method, url, status, b)
	}
}

func waitFor(t *testing.T, limit time.Duration, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(limit)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out after %s waiting for %s", limit, what)
		}
		time.Sleep(300 * time.Millisecond)
	}
}
