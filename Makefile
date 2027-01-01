-include .env
export

DATABASE_URL ?= postgres://delivery:delivery@localhost:5432/delivery?sslmode=disable
REDIS_URL ?= redis://localhost:6379/0
# Tests wipe tables, so they run against their own database and Redis db,
# never the one your local services use.
TEST_DATABASE_URL ?= postgres://delivery:delivery@localhost:5432/delivery_test?sslmode=disable
TEST_REDIS_URL ?= redis://localhost:6379/15
MIGRATE := migrate -path backend/db/migrations -database "$(DATABASE_URL)"

.PHONY: demo monitoring backup restore-check demo-down otp e2e up down tools keys migrate migrate-down seed sqlc test test-db vet run-catalog run-identity run-orders run-dispatch run-realtime run-ledger run-notify

demo:          ## Build and start the whole app (services, web apps, seed data, demo logins); see docs/demo.md
	docker compose --profile app up -d --build --wait
	@echo "Customer website http://localhost:3002   Restaurant dashboard http://localhost:3000   Admin http://localhost:3001   Logins: docs/demo.md"

demo-down:     ## Stop the whole app (data is kept; add -v by hand to wipe it)
	docker compose --profile app down

otp:           ## Show the latest login codes sent by "SMS" (dev only)
	@docker compose logs --no-log-prefix --since 30m identity 2>/dev/null | grep -o '"phone":"[^"]*","code":"[0-9]*"' | tail -5 \
		|| tail -n 300 /tmp/identity.log 2>/dev/null | grep -o '"phone":"[^"]*","code":"[0-9]*"' | tail -5

monitoring:    ## Start Prometheus with the alert rules (http://localhost:9090) next to the running app
	docker compose --profile app --profile monitoring up -d prometheus

backup:        ## Dump the database (BACKUP_DIR or BACKUP_S3_URI); see docs/runbooks/backup-restore.md
	./scripts/backup.sh

restore-check: ## Restore the newest backup into a scratch database and check it
	./scripts/restore-check.sh

e2e:           ## End-to-end order test against the running app (make demo first)
	cd backend && go test -tags e2e -count=1 -v ./e2e/

up:            ## Start Postgres/PostGIS, Redis and Kafka
	docker compose up -d --wait

down:          ## Stop local infrastructure
	docker compose down

tools:         ## Install Go dev tools (sqlc, migrate)
	go install github.com/sqlc-dev/sqlc/cmd/sqlc@v1.29.0
	go install -tags postgres github.com/golang-migrate/migrate/v4/cmd/migrate@v4.18.3

keys:          ## Append fresh dev secrets (JWT key, encryption key, OTP pepper) to .env
	cd backend && go run ./cmd/idctl keygen >> ../.env

migrate:       ## Apply all migrations
	$(MIGRATE) up

migrate-down:  ## Roll back the last migration
	$(MIGRATE) down 1

seed:          ## Load fake Kolkata restaurants and menus
	cd backend && DATABASE_URL="$(DATABASE_URL)" go run ./cmd/seed

sqlc:          ## Regenerate Go code from SQL queries
	cd backend && sqlc generate

vet:
	cd backend && go vet ./...

test-db:       ## Create and migrate the separate test database
	@docker compose exec -T postgres psql -U delivery -d delivery -tAc "SELECT 1 FROM pg_database WHERE datname = 'delivery_test'" | grep -q 1 \
		|| docker compose exec -T postgres createdb -U delivery delivery_test
	migrate -path backend/db/migrations -database "$(TEST_DATABASE_URL)" up

test: test-db  ## Run Go tests against the test database (needs `make up`)
	cd backend && DATABASE_URL="$(TEST_DATABASE_URL)" REDIS_URL="$(TEST_REDIS_URL)" go test -race ./...
	cd backend && go test -count=1 -run TestProxyReachesEveryPublicEndpoint ./api/ # uncached: reads deploy/caddy/Caddyfile

run-catalog:   ## Run the catalog service on :8081
	cd backend && DATABASE_URL="$(DATABASE_URL)" go run ./cmd/catalog

run-identity:  ## Run the identity service on :8082 (needs `make keys` once)
	cd backend && go run ./cmd/identity

run-orders:    ## Run the order service on :8083 (needs catalog running and Kafka up)
	cd backend && go run ./cmd/orders

run-dispatch:  ## Run the dispatch service on :8084 (needs orders running, Redis and Kafka up)
	cd backend && go run ./cmd/dispatch

run-realtime:  ## Run the Socket.IO gateway on :8085 (needs orders running, Redis and Kafka up)
	cd backend && go run ./cmd/realtime

run-ledger:    ## Run the ledger service on :8086 (needs dispatch running and Kafka up)
	cd backend && go run ./cmd/ledger

run-notify:    ## Run the notification service on :8087 (needs identity running and Kafka up)
	cd backend && go run ./cmd/notify
