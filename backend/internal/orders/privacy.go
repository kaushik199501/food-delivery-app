package orders

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kaushik199501/food-delivery-app/backend/internal/platform/httpx"
)

// ---------- Privacy (#31) ----------

// Standing answers identity before it deletes an account: open orders stop
// a deletion; a wallet balance needs the customer's say-so.
func (s *Service) Standing(ctx context.Context, customerID uuid.UUID) (open int, walletPaise int64, err error) {
	if err = s.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM orders.orders
		WHERE customer_id = $1 AND status IN ('awaiting_payment', 'scheduled', 'placed', 'accepted', 'ready', 'picked_up'))
		+ (SELECT count(*) FROM orders.parties WHERE customer_id = $1 AND status IN ('requested', 'quoted', 'confirmed', 'paid'))`, customerID).Scan(&open); err != nil {
		return 0, 0, err
	}
	walletPaise, err = s.pay.Balance(ctx, customerID)
	return open, walletPaise, err
}

// myDataSQL builds the customer's orders part of "Download my data" in one
// query: orders with their items, ratings, complaints, tips, wallet and
// payments. Codes for the rider and restaurant (OTPs) are left out.
const myDataSQL = `SELECT json_build_object(
  'orders', coalesce((SELECT json_agg(o ORDER BY o.placed_at DESC) FROM (
      SELECT x.id, x.code, x.restaurant_name, x.status, x.placed_at, x.delivered_at, x.closed_at, x.cancel_reason,
             x.delivery_address, x.delivery_note, x.payment_method, x.payment_status, x.coupon_code,
             x.items_total_paise, x.delivery_fee_paise, x.platform_fee_paise, x.small_cart_fee_paise, x.surge_fee_paise,
             x.tax_paise, x.tip_paise, x.discount_paise, x.member_saving_paise, x.total_paise, x.refund_paise,
             x.fulfilment, x.scheduled_for, x.receiver_name, x.receiver_phone, x.gift_message,
             (SELECT json_agg(json_build_object('name', i.name, 'quantity', i.quantity, 'options', i.options,
                 'unit_price_paise', i.unit_price_paise) ORDER BY i.line_no) FROM orders.order_items i WHERE i.order_id = x.id) AS items
      FROM orders.orders x WHERE x.customer_id = $1) o), '[]'),
  'group_orders', coalesce((SELECT json_agg(json_build_object('restaurant', g.restaurant_name, 'name', m.name,
      'dishes', m.lines, 'at', m.joined_at) ORDER BY m.joined_at DESC)
      FROM orders.group_members m JOIN orders.groups g ON g.id = m.group_id WHERE m.user_id = $1), '[]'),
  'ratings', coalesce((SELECT json_agg(json_build_object('order_code', r.order_code, 'food_stars', r.food_stars,
      'delivery_stars', r.delivery_stars, 'tags', r.food_tags || r.delivery_tags, 'review', r.review,
      'review_status', r.review_status, 'restaurant_reply', r.reply, 'at', r.created_at) ORDER BY r.created_at DESC)
      FROM orders.ratings r WHERE r.customer_id = $1), '[]'),
  'complaints', coalesce((SELECT json_agg(json_build_object('order_code', t.order_code, 'issue', t.issue, 'note', t.note,
      'status', t.status, 'refund_paise', t.refund_paise, 'resolution', t.resolution_note, 'at', t.created_at) ORDER BY t.created_at DESC)
      FROM orders.tickets t WHERE t.customer_id = $1), '[]'),
  'tips', coalesce((SELECT json_agg(json_build_object('order_code', p.order_code, 'amount_paise', p.amount_paise,
      'method', p.method, 'status', p.status, 'at', p.created_at) ORDER BY p.created_at DESC)
      FROM orders.tips p WHERE p.customer_id = $1), '[]'),
  'memberships', coalesce((SELECT json_agg(json_build_object('plan', b.plan_name, 'price_paise', b.price_paise, 'method', b.method,
      'status', b.status, 'starts_at', b.starts_at, 'ends_at', b.ends_at, 'cancelled_at', b.cancelled_at, 'at', b.created_at) ORDER BY b.created_at DESC)
      FROM orders.memberships b WHERE b.customer_id = $1), '[]'),
  'invites', json_build_object(
      'code', (SELECT code FROM orders.referral_codes WHERE customer_id = $1),
      'friends', coalesce((SELECT json_agg(json_build_object('status', r.status, 'reward_paise', r.referrer_got_paise, 'at', r.created_at)
          ORDER BY r.created_at DESC) FROM orders.referrals r WHERE r.referrer_id = $1), '[]'),
      'joined_with_invite', (SELECT json_build_object('status', r.status, 'reward_paise', r.friend_paise, 'at', r.created_at)
          FROM orders.referrals r WHERE r.friend_id = $1)),
  'gift_cards', coalesce((SELECT json_agg(json_build_object('amount_paise', c.amount_paise, 'bought', c.buyer_id = $1,
      'to', CASE WHEN c.buyer_id = $1 THEN c.to_name END, 'message', c.message, 'status', c.status, 'at', c.created_at) ORDER BY c.created_at DESC)
      FROM orders.gift_cards c WHERE c.buyer_id = $1 OR c.redeemed_by = $1), '[]'),
  'party_orders', coalesce((SELECT json_agg(json_build_object('code', y.code, 'restaurant', y.restaurant_name, 'status', y.status,
      'event_at', y.event_at, 'guests', y.guests, 'address', y.address, 'note', y.note, 'asked', y.lines, 'offered', y.quote_lines,
      'total_paise', y.total_paise, 'refund_paise', y.refund_paise, 'at', y.created_at) ORDER BY y.created_at DESC)
      FROM orders.parties y WHERE y.customer_id = $1), '[]'),
  'phones', coalesce((SELECT json_agg(json_build_object('id', d.device_id, 'first', d.first_at, 'last', d.last_at))
      FROM orders.devices d WHERE d.customer_id = $1), '[]'),
  'wallet', json_build_object(
      'balance_paise', coalesce((SELECT balance_paise FROM payments.wallets WHERE customer_id = $1), 0),
      'history', coalesce((SELECT json_agg(json_build_object('amount_paise', w.amount_paise, 'kind', w.kind, 'note', w.note,
          'balance_after_paise', w.balance_after_paise, 'at', w.created_at) ORDER BY w.id DESC)
          FROM payments.wallet_txns w WHERE w.customer_id = $1), '[]')),
  'payments', coalesce((SELECT json_agg(json_build_object('order_id', p.order_id, 'purpose', p.purpose, 'method', p.method,
      'amount_paise', p.amount_paise, 'status', p.status, 'at', p.created_at) ORDER BY p.created_at DESC)
      FROM payments.payments p WHERE p.customer_id = $1), '[]'))`

// MyData is the orders part of "Download my data" as JSON.
func (s *Service) MyData(ctx context.Context, customerID uuid.UUID) (json.RawMessage, error) {
	var out json.RawMessage
	err := s.pool.QueryRow(ctx, myDataSQL, customerID).Scan(&out)
	return out, err
}

// Erase blanks a deleted customer's personal details (privacy.RunErasures).
// Orders, payments and refunds stay for the tax and accounting records, with
// the address cut to the area (about 1 km) and notes, reviews and complaint
// text and photos removed. A wallet balance they gave up is written off.
func (s *Service) Erase(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	for _, q := range []string{
		`UPDATE orders.groups SET status = 'cancelled' WHERE host_id = $1 AND status IN ('open', 'locked')`,
		`DELETE FROM orders.devices WHERE customer_id = $1`,
		`DELETE FROM orders.group_members WHERE user_id = $1`,
		`UPDATE orders.order_items SET for_name = '', member_id = NULL WHERE member_id = $1`,
		`UPDATE orders.orders SET delivery_address = 'Deleted account', delivery_note = '',
			receiver_name = '', receiver_phone = '', gift_message = '', track_token = NULL,
			delivery_lat = round(delivery_lat::numeric, 2), delivery_lng = round(delivery_lng::numeric, 2) WHERE customer_id = $1`,
		`UPDATE orders.memberships SET status = 'cancelled', cancelled_at = now() WHERE customer_id = $1 AND status <> 'cancelled'`,
		`UPDATE orders.parties SET address = '', note = '', lat = round(lat::numeric, 2), lng = round(lng::numeric, 2) WHERE customer_id = $1`,
		`DELETE FROM orders.referral_codes WHERE customer_id = $1`,
		// Cards already sent stay good; the names and words go.
		`UPDATE orders.gift_cards SET to_name = '', from_name = '', message = '' WHERE buyer_id = $1`,
		`UPDATE orders.ratings SET review = '', review_status = CASE WHEN review_status = 'none' THEN 'none' ELSE 'hidden' END WHERE customer_id = $1`,
	} {
		if _, err := tx.Exec(ctx, q, id); err != nil {
			return err
		}
	}
	rows, err := tx.Query(ctx, `UPDATE orders.tickets t SET note = '', photos = '{}' FROM orders.tickets old
		WHERE t.id = old.id AND t.customer_id = $1 RETURNING old.photos`, id)
	if err != nil {
		return err
	}
	photos, err := pgx.CollectRows(rows, pgx.RowTo[[]string])
	if err != nil {
		return err
	}
	if s.blobs != nil {
		for _, set := range photos {
			for _, key := range set {
				if err := s.blobs.Delete(ctx, key); err != nil {
					return err
				}
			}
		}
	}
	return s.pay.Forfeit(ctx, tx, id)
}

// standing is GET /internal/v1/customers/{id}/standing for identity.
func (h *Handler) standing(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	open, wallet, err := h.svc.Standing(r.Context(), id)
	if err != nil {
		h.fail(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"open_orders": open, "wallet_paise": wallet})
}

// myData is GET /v1/orders/my-data: the orders part of "Download my data".
func (h *Handler) myData(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.MyData(r.Context(), customerID(r))
	if err != nil {
		h.fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(out)
}
