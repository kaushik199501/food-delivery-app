# Connecting a till (POS) to a restaurant

For the people who make or run a restaurant's billing software. The till gets orders the moment they arrive, answers them, and keeps the
menu and stock in step. The exact fields are in [`backend/api/orders.yaml`](../backend/api/orders.yaml) under `/v1/pos`.

## 1. Get a key

The restaurant's **owner** opens **Till (POS)** in the restaurant dashboard, names the till and presses **Make a key**. The key works for that
outlet only and is shown once. Send it with every request:

```
Authorization: Bearer fdpos_…
```

A key may make 120 requests a minute (`429` after that). The owner can remove it at any time (`401 bad_key` from then on).

## 2. Send the menu

`PUT /v1/pos/menu` with the whole menu. Prices are in paise, before GST.

```json
{ "categories": [ { "name": "Biryani", "items": [
  { "code": "B1", "name": "Mutton Biryani", "price_paise": 34000, "is_veg": false },
  { "code": "B2", "name": "Fried Rice", "price_paise": 9000, "is_veg": true,
    "variants": [ { "name": "Half", "price_paise": 9000 }, { "name": "Full", "price_paise": 15000 } ] }
] } ] }
```

- `code` is your own and must stay the same. The first time, a dish without a code is linked by its name, so an existing menu isn't doubled.
- What you leave out stays as it is here: description, sizes, add-ons. Photos, spice and allergens are always kept.
- A coded dish you no longer send goes off sale. Dishes the restaurant made only in the dashboard are never touched.
- All of it is saved or nothing. A `422` names each problem by its place, for example `categories.0.items.3.price_paise: range`.
- Sending the same menu again changes nothing, so sending it after every edit or once a night is fine.

`POST /v1/pos/stock` with `{"items":[{"code":"B1","is_available":false}]}` marks dishes sold out or back. `POST /v1/pos/store` with
`{"is_accepting_orders":false}` stops new orders.

## 3. Receive orders

The owner enters your `https://` address on the same page and gets a signing secret (`whsec_…`). We `POST` a message for each new order
and each change of status:

```json
{ "type": "order.placed", "timestamp": "2027-01-05T14:03:11Z", "restaurant_id": "…", "data": { "id": "…", "code": "K7QX2M", "status": "placed", "items": [ … ] } }
```

- `type` is `order.placed`, `order.updated` or `test`. `data` is the order as it is when we send it, so go by `data.status`.
- Party orders arrive already `accepted`, because their price was agreed earlier.
- Answer with any `2xx` within 10 seconds, then do the work. Otherwise we try again after 10 s, 30 s, 1 min, 5 min, 15 min, 1 h, 3 h, 6 h and 12 h.
- A message can arrive twice, or late. Use the `webhook-id` header to drop repeats.
- We don't follow redirects, and only call addresses on the public internet.

Messages are signed the [Standard Webhooks](https://www.standardwebhooks.com) way, so its libraries can check them. By hand: take the base64
part of the secret after `whsec_` as the key, HMAC-SHA256 over `<webhook-id>.<webhook-timestamp>.<body>`, base64, and compare with
`webhook-signature` after `v1,`. Refuse timestamps more than 5 minutes off.

No public address? Ask `GET /v1/pos/orders` for the open orders every 15 seconds or so instead.

## 4. Answer orders

`POST /v1/pos/orders/{id}/status`

| Body | When |
|---|---|
| `{"status":"accepted","prep_minutes":20}` | The kitchen takes it (5 to 120 minutes) |
| `{"status":"rejected","reason":"Out of rice"}` | It can't; the customer is refunded and told the reason |
| `{"status":"ready"}` | The food is packed |
| `{"status":"picked_up","pickup_code":"1234"}` | The rider, or the customer at the counter, showed the code |

Accept or reject quickly: an order nobody answers is cancelled after some minutes, and restaurants that keep missing orders are paused. Sending a
status the order already has is fine. `409` means it can't move there now, usually because the customer cancelled.

The dashboard keeps working next to the till: both show the same orders, and either can answer.

## Petpooja and other platforms

Large billing companies have their own formats for the same four things: menu, orders, stock and store status. Each needs a small translator that turns
its calls into the ones above, and a partner account with that company. Petpooja's comes once we have credentials and its current documentation.
