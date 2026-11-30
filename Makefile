# Local development targets. See docs/architecture.md#local-development.
# Run temporal, api, worker and frontend in separate terminals.

STORAGE_DURATION ?= 7m
# Runtime data, gitignored: the SQLite item store and Temporal's own database,
# so both items and workflows survive restarts. `make reset` deletes it.
DATA_DIR ?= $(CURDIR)/data
STORE_PATH ?= $(DATA_DIR)/storage-tracker.db
TEMPORAL_DB ?= $(DATA_DIR)/temporal.db
# Worker heartbeats (experimental) power the dashboard's worker indicator.
TEMPORAL_FLAGS := --dynamic-config-value frontend.WorkerHeartbeatsEnabled=true \
	--dynamic-config-value frontend.ListWorkersEnabled=true
# Ports `make reset` checks before deleting data (Temporal frontend, API).
TEMPORAL_PORT ?= 7233
API_PORT ?= 8080

.PHONY: demo temporal api worker frontend frontend-install frontend-check reset test build vet

# process-compose's own control server defaults to :8080, the API's port.
PC_PORT ?= 8070

demo: ## Everything in one terminal with process-compose (see process-compose.yaml)
	process-compose up --port $(PC_PORT)

temporal: ## Temporal dev server (UI on :8233), keeping its state in data/temporal.db
	mkdir -p $(DATA_DIR)
	temporal server start-dev --db-filename $(TEMPORAL_DB) $(TEMPORAL_FLAGS)

api: ## HTTP API on :8080, reading the store (compressed demo timing by default)
	cd backend && STORAGE_DURATION=$(STORAGE_DURATION) STORE_PATH=$(STORE_PATH) go run ./cmd/api

worker: ## Temporal worker: runs the workflows and writes the store
	cd backend && STORE_PATH=$(STORE_PATH) go run ./cmd/worker

frontend: ## Nuxt dev server on :3000; proxies /api to the API on :8080
	cd frontend && npm run dev

frontend-install: ## Install frontend dependencies from the lockfile
	cd frontend && npm ci

frontend-check: ## Typecheck and unit-test the frontend
	cd frontend && npm run typecheck && npm test

reset: ## Delete data/ (items and workflows) for a clean demo; stop temporal, api and worker first
	@if command -v lsof >/dev/null 2>&1 && \
		{ lsof -nP -iTCP:$(TEMPORAL_PORT) -sTCP:LISTEN >/dev/null 2>&1 || lsof -nP -iTCP:$(API_PORT) -sTCP:LISTEN >/dev/null 2>&1; }; then \
		echo "Something is listening on :$(TEMPORAL_PORT) or :$(API_PORT). Stop make temporal and make api first."; \
		exit 1; \
	fi
	@if pgrep -f 'cmd/worker|bin/worker' >/dev/null 2>&1; then \
		echo "A worker is still running. Stop make worker first."; \
		exit 1; \
	fi
	rm -rf $(DATA_DIR)
	@echo "Removed $(DATA_DIR)"

test: ## Run backend tests
	cd backend && go test ./...

vet:
	cd backend && go vet ./...

build: ## Build backend binaries into backend/bin
	cd backend && go build -o bin/ ./cmd/...
