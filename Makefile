.PHONY: help up down down-clean logs proto bench-quality bench-perf bench-perf-sustained bench-perf-cold bench-perf-burst bench-perf-mixed bench-perf-all test build clean bootstrap postman openapi-lint obs-up

help:
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "\033[36m%-20s\033[0m %s\n", $$1, $$2}'

up: ## Start full stack via docker-compose
	docker compose up -d --build
	@echo "Stack starting. Run 'make logs' to follow."

down: ## Stop and remove all containers (data volumes preserved)
	docker compose down

down-clean: ## Stop and remove containers AND volumes (DESTRUCTIVE)
	docker compose down -v

logs: ## Tail logs from all services
	docker compose logs -f --tail=100

proto: ## Regenerate Go + Python protobuf stubs
	@cd proto && bash generate.sh

test: ## Run all Go + Python tests
	cd gateway && go test ./...
	cd indexer && go test ./...
	cd ml/embed-service && pytest -v
	cd ml/rerank-service && pytest -v

build: ## Build Go binaries locally (not via Docker)
	cd gateway && go build -o bin/gateway ./cmd/server
	cd indexer && go build -o bin/indexer ./cmd/worker

bench-quality: ## Run quality benchmark (nDCG, Recall on NFCorpus)
	cd benchmarks/quality && python run.py --dataset nfcorpus --modes all

bench-perf: bench-perf-all  ## Alias for bench-perf-all

bench-perf-sustained: ## k6: 100 RPS Zipfian queries (cache-warm)
	@TOKEN=$$(./scripts/mint-test-jwt.sh acme) BENCH_TOKEN="$$TOKEN" \
	  k6 run benchmarks/perf/scenarios/search-sustained.js

bench-perf-cold: ## k6: 50 RPS unique queries (cache-cold)
	@TOKEN=$$(./scripts/mint-test-jwt.sh acme) BENCH_TOKEN="$$TOKEN" \
	  k6 run benchmarks/perf/scenarios/search-cold.js

bench-perf-burst: ## k6: ramping 10->500 RPS
	@TOKEN=$$(./scripts/mint-test-jwt.sh acme) BENCH_TOKEN="$$TOKEN" \
	  k6 run benchmarks/perf/scenarios/search-burst.js

bench-perf-mixed: ## k6: 80/20 read/write mix
	@TOKEN=$$(./scripts/mint-test-jwt.sh acme) BENCH_TOKEN="$$TOKEN" \
	  k6 run benchmarks/perf/scenarios/mixed-read-write.js

bench-perf-all: ## Run all 4 k6 scenarios + regenerate results.md
	bash benchmarks/perf/run-all.sh

clean: ## Remove built Go binaries
	rm -rf gateway/bin indexer/bin

bootstrap: ## Initialize OpenSearch index, Qdrant collection, Kafka topics
	bash deploy/init/bootstrap-all.sh

postman: ## Regenerate postman/collection.json from openapi.yaml
	npx -y openapi-to-postmanv2 -s openapi.yaml -o postman/collection.json -p
	@echo "Postman collection regenerated"

openapi-lint: ## Lint openapi.yaml (best-effort; skip if swagger-cli install fails)
	npx -y @apidevtools/swagger-cli validate openapi.yaml

obs-up: ## Bring up the observability stack only (Grafana@3001, Prometheus@9090, Tempo@3200)
	docker compose up -d otel-collector prometheus tempo loki grafana
	@echo "Grafana:    http://localhost:3001"
	@echo "Prometheus: http://localhost:9090"
	@echo "Tempo:      http://localhost:3200"
