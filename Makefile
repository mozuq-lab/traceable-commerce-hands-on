SHELL := /bin/bash
.DEFAULT_GOAL := help

API_DIR := services/api
INVENTORY_DIR := services/inventory
WORKER_DIR := services/worker
ASSISTANT_DIR := services/assistant
WEB_DIR := apps/web
E2E_DIR := tests/e2e
PROTO_DIR := proto
RUN_DIR := .run
MIGRATE := $(shell go env GOPATH)/bin/migrate
MIGRATE_VERSION := v4.19.1
WITH_ENV := set -o allexport; source .env 2>/dev/null || true; set +o allexport;

.PHONY: help bootstrap generate fmt lint test test-integration test-e2e up-core up-plus up-async down smoke migrate-up migrate-down seed lab-reset-g1 lab-reset-g2 lab-reset-g3 docker-build lambda-build tf-init tf-fmt tf-validate tf-plan tf-apply tf-destroy

help:
	@echo "Targets: bootstrap generate fmt lint test test-integration test-e2e up-core up-plus up-async down smoke migrate-up migrate-down seed lab-reset-g1 lab-reset-g2 lab-reset-g3 docker-build lambda-build tf-init tf-fmt tf-validate tf-plan tf-apply tf-destroy"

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
	cd $(WORKER_DIR) && go mod download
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
	cd $(WORKER_DIR) && go fmt ./...

lint:
	cd $(API_DIR) && go vet ./... && test -z "$$(gofmt -l .)"
	cd $(INVENTORY_DIR) && go vet ./... && test -z "$$(gofmt -l .)"
	cd $(WORKER_DIR) && go vet ./... && test -z "$$(gofmt -l .)"
	cd $(PROTO_DIR) && go vet ./... && go tool buf lint
	cd $(ASSISTANT_DIR) && npm run typecheck
	cd $(WEB_DIR) && npm run lint

test:
	cd $(API_DIR) && go test ./...
	cd $(INVENTORY_DIR) && go test ./...
	cd $(WORKER_DIR) && go test ./...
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
# Jaeger AND Tempo, the services' .run/*.log shipped to Loki, with Grafana
# (:3001) and Prometheus (:9090) on top.
up-plus: EXTRA_COMPOSE_SERVICES := tempo loki prometheus grafana
up-plus: COLLECTOR_CONFIG_PATH := /etc/otel-collector-plus.yaml
up-plus: up-core

# Async event queue lab (x1): ElasticMQ on top of the core stack, plus the
# worker consumer service. ElasticMQ is composed up and its :9324 endpoint
# waited on BEFORE up-core runs, because both startup CreateQueue callers
# fail fast when the queue is not accepting connections yet: the worker
# always, and the api when ORDER_EVENTS_MODE=sqs (the x1 lab's step-2
# configuration). Naming elasticmq explicitly on the compose command line
# activates its "async" profile; `down` still cleans it up via --profile
# async. The worker itself is started as a local process exactly like
# api/inventory/assistant below (down tears it down the same way too).
up-async:
	docker compose up -d elasticmq
	@echo "waiting for ElasticMQ to accept requests on :9324..."
	@for i in $$(seq 1 30); do \
		if curl --silent --output /dev/null --max-time 1 http://localhost:9324; then \
			break; \
		fi; \
		if [ "$$i" -eq 30 ]; then \
			echo "ElasticMQ did not respond on http://localhost:9324 after 30s. Check 'docker compose logs elasticmq' and re-run 'make up-async'." >&2; \
			exit 1; \
		fi; \
		sleep 1; \
	done
	$(MAKE) up-core
	cd $(WORKER_DIR) && go build -o ../../$(RUN_DIR)/worker ./cmd/worker
	( $(WITH_ENV) \
	  ./$(RUN_DIR)/worker $(call log_to,worker) & echo $$! > $(RUN_DIR)/worker.pid )
	@echo "waiting for worker to start..."
	@sleep 2

# $(call log_to,NAME) sends a service's stdout+stderr to .run/NAME.log like
# `> .run/NAME.log 2>&1` did (the file starts empty), except that awk reopens
# and closes the file for every line. Docker Desktop only shows a host file's
# new content inside a bind mount once the writer closes it, so a service
# holding its log open would look frozen to the collector's file_log receiver
# (M11 Loki pipeline, compose.yaml). The redirection is performed inside the
# backgrounded process, so $! is still the service itself and `make down`
# kills it as before; awk exits when the service's output closes. awk is
# exec'd (no wrapper shell) with stdout on /dev/null, so nothing keeps make's
# output open: a piped `make up-core | tee …` would otherwise not finish
# until the services stop.
log_to = > >(exec awk -v f='$(RUN_DIR)/$(1).log' 'BEGIN { printf "" > f; close(f) } { print >> f; close(f) }' > /dev/null 2>&1) 2>&1

# .run is created BEFORE compose: the collector bind-mounts it (compose.yaml),
# and a missing host directory would otherwise be created by Docker — owned
# by root on Linux, which then breaks `make down`'s rm -rf.
up-core:
	mkdir -p $(RUN_DIR)
	COLLECTOR_CONFIG_PATH=$(COLLECTOR_CONFIG_PATH) docker compose up -d postgres otel-collector jaeger $(EXTRA_COMPOSE_SERVICES)
	cd $(API_DIR) && go build -o ../../$(RUN_DIR)/api ./cmd/api
	cd $(INVENTORY_DIR) && go build -o ../../$(RUN_DIR)/inventory ./cmd/inventory
	( $(WITH_ENV) \
	  ./$(RUN_DIR)/inventory $(call log_to,inventory) & echo $$! > $(RUN_DIR)/inventory.pid )
	( $(WITH_ENV) \
	  ./$(RUN_DIR)/api $(call log_to,api) & echo $$! > $(RUN_DIR)/api.pid )
	( $(WITH_ENV) \
	  $(ASSISTANT_DIR)/node_modules/.bin/tsx $(ASSISTANT_DIR)/src/index.ts $(call log_to,assistant) & echo $$! > $(RUN_DIR)/assistant.pid )
	( $(WITH_ENV) \
	  $(WEB_DIR)/node_modules/.bin/next dev $(WEB_DIR) > $(RUN_DIR)/web.log 2>&1 & echo $$! > $(RUN_DIR)/web.pid )
	@echo "waiting for services to start..."
	@sleep 3

down:
	-kill $$(cat $(RUN_DIR)/api.pid 2>/dev/null) 2>/dev/null || true
	-kill $$(cat $(RUN_DIR)/inventory.pid 2>/dev/null) 2>/dev/null || true
	-kill $$(cat $(RUN_DIR)/assistant.pid 2>/dev/null) 2>/dev/null || true
	-kill $$(cat $(RUN_DIR)/worker.pid 2>/dev/null) 2>/dev/null || true
	-kill $$(cat $(RUN_DIR)/web.pid 2>/dev/null) 2>/dev/null || true
	rm -rf $(RUN_DIR)
	docker compose --profile observability-plus --profile async down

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

# x2 exercise: builds cmd/lambda as the "bootstrap" executable name the
# provided.al2023 custom runtime requires, for linux/arm64 (matching the
# Graviton Lambda architecture F2's Terraform targets), then zips it as
# infra/aws/dist/lambda-consumer.zip — the exact path F2's aws_lambda_function
# resource reads via `filename = "dist/lambda-consumer.zip"` (relative to
# infra/aws, Terraform's working directory). `mkdir -p` and removing any
# stale zip first keep this reproducible on a clean checkout and on repeat
# runs alike; dist/ itself is gitignored, this is a build artifact, not
# something to commit.
lambda-build:
	mkdir -p infra/aws/dist
	cd $(WORKER_DIR) && GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -o ../../infra/aws/dist/bootstrap ./cmd/lambda
	rm -f infra/aws/dist/lambda-consumer.zip
	cd infra/aws/dist && zip -q -X lambda-consumer.zip bootstrap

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
