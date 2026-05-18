.PHONY: help up down down-clean logs proto bench-quality bench-perf test build clean bootstrap postman openapi-lint obs-up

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

bench-perf: ## Run k6 load test
	k6 run benchmarks/perf/scenarios/search-sustained.js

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
