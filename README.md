# Food delivery app

Food (then groceries) delivery for Kolkata: customer app, restaurant dashboard,
rider app, admin, and Go microservices behind them.

See [docs/architecture.md](docs/architecture.md) for how the pieces fit.

## Layout

```
backend/            Go services (one module, one binary per service)
  cmd/catalog/      restaurant discovery and menus  (:8081)
  cmd/seed/         loads fake Kolkata restaurants
  db/migrations/    golang-migrate SQL migrations
  db/queries/       SQL for sqlc
  internal/         service code and shared platform packages
apps/               mobile and web apps (coming next)
packages/           shared TypeScript packages (coming next)
docker-compose.yml  Postgres/PostGIS, Redis, Kafka for local dev
```

## Run it locally

Needs Docker, Go 1.26+, and (for apps later) Node 20+ with pnpm.

```sh
cp .env.example .env
make tools          # sqlc + migrate, once
make up             # Postgres/PostGIS, Redis, Kafka
make migrate        # create tables
make seed           # 12 fake Kolkata restaurants with menus
make test           # unit + integration tests
REDIS_URL=redis://localhost:6379/0 make run-catalog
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

## API conventions

- JSON, versioned paths (`/v1/...`).
- Errors: `{"error": {"code": "invalid_request", "message": "..."}}`.
- Money is always integer paise in fields ending `_paise`.
- `/healthz` (process up) and `/readyz` (dependencies reachable) on every service.

## Working on it

- Branch per feature, PR to `master`, CI must pass (gofmt, vet, `sqlc diff`,
  migrations up/down/up, tests against PostGIS).
- After editing SQL in `backend/db/queries`, run `make sqlc` and commit the output.
