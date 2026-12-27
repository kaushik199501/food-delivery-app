-include .env
export

DATABASE_URL ?= postgres://delivery:delivery@localhost:5432/delivery?sslmode=disable
REDIS_URL ?= redis://localhost:6379/0
MIGRATE := migrate -path backend/db/migrations -database "$(DATABASE_URL)"

.PHONY: up down tools keys migrate migrate-down seed sqlc test vet run-catalog run-identity run-orders run-dispatch run-realtime run-ledger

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

test:          ## Run Go tests (integration tests need `make up migrate`)
	cd backend && DATABASE_URL="$(DATABASE_URL)" REDIS_URL="$(REDIS_URL)" go test -race ./...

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
