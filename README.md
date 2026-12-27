# Food delivery app

Food (then groceries) delivery for Kolkata: customer app, restaurant dashboard,
rider app, admin, and Go microservices behind them.

- [Using the app](docs/using-the-app.md): what works today and how to try it
- [Deploy to AWS](docs/deploy-aws.md): a worked example for the dev environment
- [Architecture](docs/architecture.md): how the pieces fit

## Layout

```
backend/            Go services (one module, one binary per service)
  cmd/catalog/      restaurant discovery and menus  (:8081)
  cmd/identity/     logins and tokens                (:8082)
  cmd/idctl/        create staff/admin/rider accounts, generate dev keys
  cmd/seed/         loads fake Kolkata restaurants
  db/migrations/    golang-migrate SQL migrations
  db/queries/       SQL for sqlc
  api/              OpenAPI specs (a Go test keeps them in step with the routes)
  internal/         service code and shared platform packages
apps/               mobile and web apps (coming next)
packages/           shared TypeScript: api-client, i18n, config
deploy/             Docker image, server setup and deploy script for AWS
docker-compose.yml  Postgres/PostGIS, Redis, Kafka for local dev
```

## Run it locally

Needs Docker, Go 1.26+, and (for apps later) Node 20+ with pnpm.

```sh
cp .env.example .env
make tools          # sqlc + migrate, once
make keys           # dev secrets into .env, once
make up             # Postgres/PostGIS, Redis, Kafka
make migrate        # create tables
make seed           # 12 fake Kolkata restaurants with menus
make test           # unit + integration tests
make run-catalog    # :8081
make run-identity   # :8082, prints OTPs to its log in dev
```

Try it:

```sh
# Restaurants within 4 km of Park Street, nearest first
curl "localhost:8081/v1/restaurants?lat=22.5535&lng=88.3520&radius_m=4000"
# Search by name or cuisine
curl "localhost:8081/v1/restaurants?lat=22.5535&lng=88.3520&q=biryani"
# One restaurant with its full menu (cached)
curl "localhost:8081/v1/restaurants/<id>"
```

### Log in (identity)

```sh
# Customer: OTP, then sign up if the number is new
curl -XPOST localhost:8082/v1/auth/otp/request -d '{"phone":"9830012345","app":"customer"}'
curl -XPOST localhost:8082/v1/auth/otp/verify  -d '{"phone":"9830012345","code":"<from log>","app":"customer"}'
curl -XPOST localhost:8082/v1/auth/signup      -d '{"signup_token":"...","full_name":"Priya Sen","date_of_birth":"1995-08-15"}'

# Staff: create an account, then email + password + authenticator app
set -a; . ./.env; set +a
(cd backend && IDCTL_PASSWORD='a long password' go run ./cmd/idctl create-staff -email admin@example.com -name Admin -role admin)
curl -XPOST localhost:8082/v1/auth/login -d '{"email":"admin@example.com","password":"a long password","app":"admin"}'
# -> totp_setup_required: POST /v1/auth/totp/setup, scan otpauth_url, POST /v1/auth/totp/confirm
```

## API conventions

- JSON, versioned paths (`/v1/...`).
- Errors: `{"error": {"code": "invalid_request", "message": "..."}}`.
- Money is always integer paise in fields ending `_paise`.
- `/healthz` (process up) and `/readyz` (dependencies reachable) on every service.

## Working on it

- Branch per feature, PR to `master`, CI must pass (gofmt, vet, `sqlc diff`,
  migrations up/down/up, tests against PostGIS).
- After editing SQL in `backend/db/queries`, run `make sqlc` and commit the output.
- After changing an endpoint, update `backend/api/<service>.yaml`, then `pnpm install && pnpm generate`
  and commit the regenerated `packages/api-client/src/gen`. CI checks both.
- TypeScript checks: `pnpm turbo run typecheck lint test`.
