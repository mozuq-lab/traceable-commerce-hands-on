SHELL := /bin/bash
.DEFAULT_GOAL := help

API_DIR := services/api
INVENTORY_DIR := services/inventory
WEB_DIR := apps/web
RUN_DIR := .run
MIGRATE := $(shell go env GOPATH)/bin/migrate
MIGRATE_VERSION := v4.19.1
WITH_ENV := set -o allexport; source .env 2>/dev/null || true; set +o allexport;

.PHONY: help bootstrap generate fmt lint test test-integration test-e2e up-core down smoke migrate-up migrate-down seed

help:
	@echo "Targets: bootstrap generate fmt lint test test-integration test-e2e up-core down smoke migrate-up migrate-down seed"

bootstrap:
	cp -n .env.example .env || true
	cd $(API_DIR) && go mod download
	cd $(INVENTORY_DIR) && go mod download
	cd $(WEB_DIR) && npm install
	go install -tags 'postgres' github.com/golang-migrate/migrate/v4/cmd/migrate@$(MIGRATE_VERSION)

generate:
	@echo "no code generation configured yet (added starting M3/M8)"

migrate-up:
	$(WITH_ENV) \
	$(MIGRATE) -path $(API_DIR)/migrations -database "$$DATABASE_URL" up

migrate-down:
	$(WITH_ENV) \
	$(MIGRATE) -path $(API_DIR)/migrations -database "$$DATABASE_URL" down -all

seed:
	$(WITH_ENV) \
	cd $(API_DIR) && go run ./cmd/seed

fmt:
	cd $(API_DIR) && go fmt ./...
	cd $(INVENTORY_DIR) && go fmt ./...

lint:
	cd $(API_DIR) && go vet ./... && test -z "$$(gofmt -l .)"
	cd $(INVENTORY_DIR) && go vet ./... && test -z "$$(gofmt -l .)"
	cd $(WEB_DIR) && npm run lint

test:
	cd $(API_DIR) && go test ./...
	cd $(INVENTORY_DIR) && go test ./...

test-integration:
	docker compose up -d postgres
	@echo "waiting for postgres..."
	@until docker compose exec -T postgres pg_isready -U commerce > /dev/null 2>&1; do sleep 1; done
	$(MAKE) migrate-up
	$(WITH_ENV) \
	cd $(API_DIR) && go test -tags=integration ./...

test-e2e:
	@echo "no e2e tests configured yet (added starting M2)"

up-core:
	docker compose up -d postgres otel-collector jaeger
	mkdir -p $(RUN_DIR)
	cd $(API_DIR) && go build -o ../../$(RUN_DIR)/api ./cmd/api
	( $(WITH_ENV) \
	  ./$(RUN_DIR)/api > $(RUN_DIR)/api.log 2>&1 & echo $$! > $(RUN_DIR)/api.pid )
	( $(WITH_ENV) \
	  $(WEB_DIR)/node_modules/.bin/next dev $(WEB_DIR) > $(RUN_DIR)/web.log 2>&1 & echo $$! > $(RUN_DIR)/web.pid )
	@echo "waiting for services to start..."
	@sleep 3

down:
	-kill $$(cat $(RUN_DIR)/api.pid 2>/dev/null) 2>/dev/null || true
	-kill $$(cat $(RUN_DIR)/web.pid 2>/dev/null) 2>/dev/null || true
	rm -rf $(RUN_DIR)
	docker compose down

smoke:
	$(WITH_ENV) \
	./scripts/smoke.sh
