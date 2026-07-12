SHELL := /bin/bash
.DEFAULT_GOAL := help

API_DIR := services/api
INVENTORY_DIR := services/inventory
ASSISTANT_DIR := services/assistant
WEB_DIR := apps/web
E2E_DIR := tests/e2e
PROTO_DIR := proto
RUN_DIR := .run
MIGRATE := $(shell go env GOPATH)/bin/migrate
MIGRATE_VERSION := v4.19.1
WITH_ENV := set -o allexport; source .env 2>/dev/null || true; set +o allexport;

.PHONY: help bootstrap generate fmt lint test test-integration test-e2e up-core up-plus down smoke migrate-up migrate-down seed lab-reset-g1 lab-reset-g2 lab-reset-g3 docker-build tf-init tf-fmt tf-validate tf-plan tf-apply tf-destroy

help:
	@echo "Targets: bootstrap generate fmt lint test test-integration test-e2e up-core up-plus down smoke migrate-up migrate-down seed lab-reset-g1 lab-reset-g2 lab-reset-g3 docker-build tf-init tf-fmt tf-validate tf-plan tf-apply tf-destroy"

# Learner Gap G1: replace the DataLoader batch function with the exercise
# stub. Tests in services/api/graph/loader go red; implement until green.
# Restore the reference: git checkout -- services/api/graph/loader/batch.go
lab-reset-g1:
	cp docs/labs/stubs/g1-batch.go $(API_DIR)/graph/loader/batch.go
	@echo "G1 stub installed. Run: cd $(API_DIR) && go test ./graph/loader/"

# Learner Gap G2: replace the order.create span instrumentation with the
# exercise stub. Telemetry contract tests in services/api/internal/tracing go
# red; instrument until green.
# Restore the reference: git checkout -- services/api/internal/tracing/order_create.go
lab-reset-g2:
	cp docs/labs/stubs/g2-order-create.go $(API_DIR)/internal/tracing/order_create.go
	@echo "G2 stub installed. Run: cd $(API_DIR) && go test ./internal/tracing/"

# Learner Gap G3: replace the LLM I/O masking function with the exercise
# stub. Tests in services/assistant/test/masking.test.ts go red.
# Restore the reference: git checkout -- services/assistant/src/masking.ts
lab-reset-g3:
	cp docs/labs/stubs/g3-masking.ts $(ASSISTANT_DIR)/src/masking.ts
	@echo "G3 stub installed. Run: cd $(ASSISTANT_DIR) && npx vitest run test/masking.test.ts"

bootstrap:
	cp -n .env.example .env || true
	cd $(API_DIR) && go mod download
	cd $(INVENTORY_DIR) && go mod download
	cd $(WEB_DIR) && npm install
	cd $(ASSISTANT_DIR) && npm install
	cd $(E2E_DIR) && npm install && npx playwright install chromium
	go install -tags 'postgres' github.com/golang-migrate/migrate/v4/cmd/migrate@$(MIGRATE_VERSION)

# Regenerates gqlgen execution code from graph/schema.graphqls, the
# TypeScript client types from the same schema, and the protobuf/gRPC code
# from proto/. Generated files are committed; CI fails if they drift.
generate:
	cd $(API_DIR) && go tool gqlgen generate
	cd $(WEB_DIR) && npm run codegen
	cd $(PROTO_DIR) && go tool buf generate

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
	cd $(PROTO_DIR) && go vet ./... && go tool buf lint
	cd $(ASSISTANT_DIR) && npm run typecheck
	cd $(WEB_DIR) && npm run lint

test:
	cd $(API_DIR) && go test ./...
	cd $(INVENTORY_DIR) && go test ./...
	cd $(ASSISTANT_DIR) && npm test

test-integration:
	docker compose up -d postgres
	@echo "waiting for postgres..."
	@until docker compose exec -T postgres pg_isready -U commerce > /dev/null 2>&1; do sleep 1; done
	$(MAKE) migrate-up
	$(WITH_ENV) \
	cd $(API_DIR) && go test -tags=integration ./...

# Runs Playwright against an already-started stack so the environment under
# test is the same one the learner explores by hand.
test-e2e:
	@$(WITH_ENV) \
	curl --silent --fail --max-time 3 "http://localhost:$${API_PORT:-8080}/healthz" > /dev/null \
		|| { echo "API is not responding. Run 'make up-core' and 'make seed' first."; exit 1; }
	@curl --silent --fail --max-time 3 "http://localhost:3000/" > /dev/null \
		|| { echo "Web app is not responding. Run 'make up-core' first."; exit 1; }
	cd $(E2E_DIR) && npx playwright test

# Optional observability-plus stack (M11): same OTLP input fanned out to
# Jaeger AND Tempo, with Grafana (:3001) and Prometheus (:9090) on top.
up-plus: EXTRA_COMPOSE_SERVICES := tempo prometheus grafana
up-plus: COLLECTOR_CONFIG_PATH := /etc/otel-collector-plus.yaml
up-plus: up-core

up-core:
	COLLECTOR_CONFIG_PATH=$(COLLECTOR_CONFIG_PATH) docker compose up -d postgres otel-collector jaeger $(EXTRA_COMPOSE_SERVICES)
	mkdir -p $(RUN_DIR)
	cd $(API_DIR) && go build -o ../../$(RUN_DIR)/api ./cmd/api
	cd $(INVENTORY_DIR) && go build -o ../../$(RUN_DIR)/inventory ./cmd/inventory
	( $(WITH_ENV) \
	  ./$(RUN_DIR)/inventory > $(RUN_DIR)/inventory.log 2>&1 & echo $$! > $(RUN_DIR)/inventory.pid )
	( $(WITH_ENV) \
	  ./$(RUN_DIR)/api > $(RUN_DIR)/api.log 2>&1 & echo $$! > $(RUN_DIR)/api.pid )
	( $(WITH_ENV) \
	  $(ASSISTANT_DIR)/node_modules/.bin/tsx $(ASSISTANT_DIR)/src/index.ts > $(RUN_DIR)/assistant.log 2>&1 & echo $$! > $(RUN_DIR)/assistant.pid )
	( $(WITH_ENV) \
	  $(WEB_DIR)/node_modules/.bin/next dev $(WEB_DIR) > $(RUN_DIR)/web.log 2>&1 & echo $$! > $(RUN_DIR)/web.pid )
	@echo "waiting for services to start..."
	@sleep 3

down:
	-kill $$(cat $(RUN_DIR)/api.pid 2>/dev/null) 2>/dev/null || true
	-kill $$(cat $(RUN_DIR)/inventory.pid 2>/dev/null) 2>/dev/null || true
	-kill $$(cat $(RUN_DIR)/assistant.pid 2>/dev/null) 2>/dev/null || true
	-kill $$(cat $(RUN_DIR)/web.pid 2>/dev/null) 2>/dev/null || true
	rm -rf $(RUN_DIR)
	docker compose --profile observability-plus down

smoke:
	$(WITH_ENV) \
	./scripts/smoke.sh

# ---- M14: containers and Terraform-in-Docker ------------------------------
# Terraform runs inside a pinned container; no local install is required.
# init/fmt/validate need no AWS credentials; plan/apply/destroy read them
# from ~/.aws (mounted read-only) or AWS_* environment variables.
IMAGE_TAG ?= m14
TF_IMAGE := hashicorp/terraform:1.9.8
TF_DIR := infra/aws
AWS_MOUNT := $(if $(wildcard $(HOME)/.aws),-v $(HOME)/.aws:/root/.aws:ro,)
TF := docker run --rm \
	-v $(CURDIR)/$(TF_DIR):/workspace -w /workspace \
	$(AWS_MOUNT) \
	-e AWS_PROFILE -e AWS_REGION -e AWS_ACCESS_KEY_ID -e AWS_SECRET_ACCESS_KEY -e AWS_SESSION_TOKEN \
	$(TF_IMAGE)
TF_TTY := docker run --rm -it \
	-v $(CURDIR)/$(TF_DIR):/workspace -w /workspace \
	$(AWS_MOUNT) \
	-e AWS_PROFILE -e AWS_REGION -e AWS_ACCESS_KEY_ID -e AWS_SECRET_ACCESS_KEY -e AWS_SESSION_TOKEN \
	$(TF_IMAGE)

docker-build:
	docker build -f $(API_DIR)/Dockerfile -t traceable-commerce/api:$(IMAGE_TAG) .
	docker build -f $(INVENTORY_DIR)/Dockerfile -t traceable-commerce/inventory:$(IMAGE_TAG) .
	docker build -f $(ASSISTANT_DIR)/Dockerfile -t traceable-commerce/assistant:$(IMAGE_TAG) .

tf-init:
	$(TF) init

tf-fmt:
	$(TF) fmt -recursive

tf-validate:
	$(TF) validate

tf-plan:
	$(TF) plan

tf-apply:
	$(TF_TTY) apply

tf-destroy:
	$(TF_TTY) destroy
