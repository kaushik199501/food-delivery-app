# Using the app

**Status (27 Dec 2026):** there are no screens yet. The mobile apps and dashboards are
the next things being built. What runs today is the server behind them, so this guide
uses it from the terminal, exactly as the apps will.

| Who | Works today | Still to come ([Demo 1 issues](https://github.com/kaushik199501/food-delivery-app/milestone/1)) |
|---|---|---|
| Customer | Find restaurants nearby, search, see a menu, sign up and log in with a phone code | App screens, cart, ordering, live tracking |
| Restaurant | Owner and staff accounts, login with 2FA | Dashboard, receiving orders, marking dishes sold out |
| Rider | Account, login with a phone code | App, taking deliveries |
| Admin | Account, login with 2FA | Admin panel |

Payments and real SMS need a provider to be chosen first. Groceries come after food.

## Start it

**On your Mac.** Needs Docker and Go 1.26, plus `jq` for readable output
(`brew install jq`).

```sh
cp .env.example .env    # first time only; this and the next two lines
make tools
make keys
make up migrate seed
```

Then start each service in its own terminal and leave both running:

```sh
make run-catalog
make run-identity
```

In a third terminal, set where the server is:

```sh
CATALOG=http://localhost:8081 IDENTITY=http://localhost:8082
```

**On AWS.** After [deploying](deploy-aws.md), one address serves both:

```sh
CATALOG=https://api-dev.yourdomain.in IDENTITY=$CATALOG
```

## As a customer

### Find food

Restaurants within 4 km of Park Street, nearest first:

```sh
curl -s "$CATALOG/v1/restaurants?lat=22.5535&lng=88.3520&radius_m=4000" \
  | jq -r '.restaurants[] | "\(.name), \(.area), \(.rating) stars, \(.distance_m | round) m"'
```

Search by restaurant name or cuisine by adding `q`:

```sh
curl -s "$CATALOG/v1/restaurants?lat=22.5535&lng=88.3520&q=biryani" | jq -r '.restaurants[].name'
```

See the menu of the nearest restaurant. Prices are stored in paise, so `18000` is ₹180:

```sh
ID=$(curl -s "$CATALOG/v1/restaurants?lat=22.5535&lng=88.3520&limit=1" | jq -r '.restaurants[0].id')
curl -s "$CATALOG/v1/restaurants/$ID" \
  | jq -r '.menu[] | .name, (.items[] | "  \(.name)  ₹\(.price_paise / 100)")'
```

### Sign up and log in

1. Ask for a login code. Any valid Indian mobile number works, because no SMS is sent yet.

   ```sh
   curl -s -X POST "$IDENTITY/v1/auth/otp/request" -d '{"phone":"9830012345","app":"customer"}'
   ```

2. Read the 6-digit code. On your Mac it's in the `make run-identity` terminal, on the
   line `DEV SMS: OTP`. On AWS, run `docker compose logs identity | grep OTP` on the server.

3. Enter the code within 5 minutes:

   ```sh
   CODE=123456
   LOGIN=$(curl -s -X POST "$IDENTITY/v1/auth/otp/verify" \
     -d "{\"phone\":\"9830012345\",\"code\":\"$CODE\",\"app\":\"customer\"}")
   echo "$LOGIN" | jq .status
   ```

4. `"ok"` means the number already has an account and you're logged in. For
   `"signup_required"`, give a name and date of birth. Under-18s are refused.

   ```sh
   LOGIN=$(curl -s -X POST "$IDENTITY/v1/auth/signup" -d "{
     \"signup_token\":$(echo "$LOGIN" | jq .signup_token),
     \"full_name\":\"Priya Sen\",\"date_of_birth\":\"1995-08-15\"}")
   ```

5. See your profile, which proves the login worked:

   ```sh
   curl -s "$IDENTITY/v1/me" -H "Authorization: Bearer $(echo "$LOGIN" | jq -r .tokens.access_token)" | jq
   ```

A login lasts 15 minutes, and the app will renew it silently for up to 30 days.

## As restaurant staff or admin

These accounts are created for people; nobody can sign themselves up. On your Mac:

```sh
set -a; . ./.env; set +a
cd backend
IDCTL_PASSWORD='a long password' go run ./cmd/idctl create-staff \
  -email admin@example.com -name Admin -role admin
IDCTL_PASSWORD='a long password' go run ./cmd/idctl create-staff \
  -email owner@example.com -name Owner -role restaurant_owner -scope "$ID"
cd ..
```

`$ID` is the restaurant they work for, from "Find food" above. Use `restaurant_staff`
for employees. Passwords need at least 12 characters.

On the AWS server, replace `go run ./cmd/idctl` with
`docker compose run --rm -e IDCTL_PASSWORD identity idctl`, and leave out the `set`
and `cd` lines.

The first login sets up 2FA:

1. Log in with email and password. For an owner, use `"app":"restaurant"`.

   ```sh
   MFA=$(curl -s -X POST "$IDENTITY/v1/auth/login" \
     -d '{"email":"admin@example.com","password":"a long password","app":"admin"}' | jq .mfa_token)
   ```

2. Get the 2FA key, and type it into Google Authenticator or a similar app with
   **Enter a setup key**:

   ```sh
   curl -s -X POST "$IDENTITY/v1/auth/totp/setup" -d "{\"mfa_token\":$MFA}" | jq -r .secret
   ```

3. Confirm with the code the app shows:

   ```sh
   CODE=123456
   curl -s -X POST "$IDENTITY/v1/auth/totp/confirm" -d "{\"mfa_token\":$MFA,\"code\":\"$CODE\"}" | jq .status
   ```

Later logins skip step 2, and step 3 uses `/v1/auth/totp/verify` instead.

## As a rider

Create the account, then log in like a customer with `"app":"rider"`:

```sh
set -a; . ./.env; set +a
(cd backend && go run ./cmd/idctl create-rider -phone 9830054321 -name Ravi -dob 1998-04-02)
```

## When it says no

| Message | Meaning |
|---|---|
| `Connection refused` | The service isn't running. Check its terminal |
| An empty restaurant list | No restaurants near that point. The samples are all in Kolkata; run `make seed` if you haven't |
| `resend_too_soon` or `rate_limited` | A number can ask once every 30 seconds and 5 times an hour |
| `underage` | The date of birth is under 18 years ago |
| Login refused after several tries | 5 wrong passwords lock that email for 15 minutes |
| `AUTH_JWT_PRIVATE_KEY is required` | Run `make keys` once |

Every endpoint is described in [`backend/api/`](../backend/api). The design is in
[architecture.md](architecture.md).
