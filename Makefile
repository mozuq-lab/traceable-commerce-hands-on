SHELL := /bin/bash
.DEFAULT_GOAL := help

API_DIR := services/api
INVENTORY_DIR := services/inventory
WEB_DIR := apps/web
RUN_DIR := .run

.PHONY: help bootstrap generate fmt lint test test-integration test-e2e up-core down smoke

help:
	@echo "Targets: bootstrap generate fmt lint test test-integration test-e2e up-core down smoke"

bootstrap:
	cp -n .env.example .env || true
	cd $(API_DIR) && go mod download
	cd $(INVENTORY_DIR) && go mod download
	cd $(WEB_DIR) && npm install

generate:
	@echo "no code generation configured yet (added starting M3/M8)"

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
	@echo "no integration tests configured yet (added starting M1)"

test-e2e:
	@echo "no e2e tests configured yet (added starting M2)"

up-core:
	docker compose up -d postgres otel-collector jaeger
	mkdir -p $(RUN_DIR)
	cd $(API_DIR) && go build -o ../../$(RUN_DIR)/api ./cmd/api
	( set -o allexport; source .env 2>/dev/null || true; set +o allexport; \
	  ./$(RUN_DIR)/api > $(RUN_DIR)/api.log 2>&1 & echo $$! > $(RUN_DIR)/api.pid )
	( $(WEB_DIR)/node_modules/.bin/next dev $(WEB_DIR) > $(RUN_DIR)/web.log 2>&1 & echo $$! > $(RUN_DIR)/web.pid )
	@echo "waiting for services to start..."
	@sleep 3

down:
	-kill $$(cat $(RUN_DIR)/api.pid 2>/dev/null) 2>/dev/null || true
	-kill $$(cat $(RUN_DIR)/web.pid 2>/dev/null) 2>/dev/null || true
	rm -rf $(RUN_DIR)
	docker compose down

smoke:
	./scripts/smoke.sh
