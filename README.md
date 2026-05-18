# Distributed Document Search Service

A hybrid retrieval search service: BM25 + dense vector ANN + cross-encoder reranking, multi-tenant, with a production-grade operational envelope. Built for the Software Engineer technical assessment.

## Headline results

```
┌─────────────────────────────────────────────────────────────────┐
│  Quality (BEIR / NFCorpus, 323 queries, 3.6K docs)              │
│  ─────────────────────────                                      │
│  BM25 (sparse)           nDCG@10: 0.3282   Recall@100: 0.2133   │
│  Hybrid + Rerank         nDCG@10: 0.3561   Recall@100: 0.2499   │
│                          ↑ +8.5% nDCG@10 vs BM25                │
└─────────────────────────────────────────────────────────────────┘
```

Numbers are reproducible end-to-end via `make bench-quality` against the running stack. Full table and methodology in [`benchmarks/quality/results.md`](benchmarks/quality/results.md).

## Performance

See [`benchmarks/perf/results.md`](benchmarks/perf/results.md) for k6-driven latency / throughput numbers under four scenarios (sustained-load, cache-cold, burst ramp, mixed 80/20 read/write).

```bash
# Requires k6 on PATH (winget install k6 / brew install k6).
./benchmarks/perf/run-all.sh
# or single scenario:
make bench-perf-sustained
```

## API contract

Full OpenAPI 3.1.0 spec at [`openapi.yaml`](openapi.yaml). Import the auto-generated Postman collection from [`postman/collection.json`](postman/collection.json) → set the `baseUrl` variable to `http://localhost:8080` and the `bearerToken` variable to the output of `./scripts/mint-test-jwt.sh acme`.

Regenerate via `make postman` after editing `openapi.yaml`.

## Architecture TL;DR

A **Go gateway** orchestrates the hot path; a **Go indexer** drains a Kafka topic and writes asynchronously. Two **Python gRPC services** carry the ML weight — `embed-service` (BGE-small-en-v1.5, 384-dim, 512-token context) and `rerank-service` (`cross-encoder/ms-marco-MiniLM-L-6-v2`). Storage splits across **OpenSearch** (BM25 lexical, facets, highlights), **Qdrant** (HNSW dense ANN with payload-indexed tenant filtering), **Redis** (result cache, embedding cache, per-tenant token-bucket rate limit), and **Kafka** (async indexing bus with at-least-once delivery and idempotent dual-writes).

The hybrid retrieval pipeline runs **parallel BM25 + dense** branches via `errgroup`, fuses them with **Reciprocal Rank Fusion** (k=60), then reranks the top 50 distinct parent docs with a cross-encoder. Each external call is wrapped in a circuit breaker; degradation paths (Qdrant down → BM25-only, rerank down → fused-only, etc.) are explicit and surface as `X-Degraded` response headers.

See [`docs/architecture.md`](docs/architecture.md) for the condensed design and [`docs/superpowers/specs/2026-05-18-distributed-document-search-design.md`](docs/superpowers/specs/2026-05-18-distributed-document-search-design.md) for the full spec.

## Quickstart

Prerequisites: Docker, `make`, Bash, `openssl`, `curl`. Approx. 6 GB RAM free.

```bash
# 1. Bring up the full 8-service stack (~60s to healthy)
make up

# 2. Initialize OpenSearch index, Qdrant collection, Kafka topics
make bootstrap

# 3. Mint a JWT for a test tenant
bash scripts/gen-rsa-key.sh         # one-time; writes .keys/jwt-test.pem
TOKEN=$(bash scripts/mint-test-jwt.sh acme)

# 4. Index a document (returns 202; indexer drains within ~1-2s)
curl -X POST http://localhost:8080/api/v1/documents \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"title":"Configuring TLS in Envoy","body":"Envoy supports TLS termination via the TlsContext..."}'

# 5. Search (hybrid by default)
curl "http://localhost:8080/api/v1/search?q=envoy+tls&top_k=5" \
  -H "Authorization: Bearer $TOKEN"
```

The response body includes a `score_breakdown` per hit (`bm25`, `dense_cos`, `rrf`, `rerank`) so the pipeline is inspectable, not opaque.

## Benchmarks

```bash
make bench-quality   # NFCorpus end-to-end: ingest → eval all modes → write results.md (~2 min)
make bench-perf      # k6 sustained-load scenario (requires `k6` on PATH)
```

`bench-quality` runs four modes (`sparse`, `dense`, `rerank_off`, `hybrid`) against a live stack and computes nDCG@10, Recall@100, and MRR@10 per query set. Full table in [`benchmarks/quality/results.md`](benchmarks/quality/results.md).

## API summary

All endpoints under `/api/v1`. Auth: `Authorization: Bearer <JWT>`. Tenant is always derived from the JWT and asserted against repository results (defense in depth).

| Method | Path | Purpose | Async? |
|---|---|---|---|
| POST | `/api/v1/documents` | Index/upsert a document | 202 (Kafka-backed) |
| GET | `/api/v1/documents/{id}` | Retrieve one document | sync |
| DELETE | `/api/v1/documents/{id}` | Delete + tombstone | 202 |
| GET | `/api/v1/search` | Hybrid search (`mode=hybrid\|sparse\|dense\|rerank_off`) | sync |
| GET | `/api/v1/healthz` | Liveness | sync |
| GET | `/api/v1/readyz` | Readiness with three-state dependency report | sync |
| GET | `/api/v1/metrics` | Prometheus scrape | sync |

Errors use RFC 9457 (`application/problem+json`). Latencies are surfaced on every search response via `X-Latency-{Sparse,Dense,Embed,Rerank,Total}-Ms`. Degradation surfaces as `X-Degraded: <reason>`.

## Repository layout

- `gateway/` — Go API gateway (Echo): handlers, hybrid retriever, RRF, circuit breakers, Redis cache + rate limiter, JWT auth
- `indexer/` — Go Kafka consumer: chunker, embed-call, dual-write to OpenSearch + Qdrant
- `ml/embed-service/`, `ml/rerank-service/` — Python gRPC services around HuggingFace models
- `proto/` — protobuf source + generated Go/Python stubs
- `benchmarks/quality/` — BEIR/NFCorpus harness (`ingest.py`, `run.py`, `eval.py`)
- `benchmarks/perf/` — k6 load scenarios
- `deploy/` — `bootstrap-all.sh`, OpenSearch/Qdrant init, Grafana dashboards
- `scripts/` — `gen-rsa-key.sh`, `mint-test-jwt.sh`
- `docs/` — assignment deliverables (see below)

## Documentation

The four reviewer-facing documents:

- [`docs/architecture.md`](docs/architecture.md) — condensed system architecture, data flows, multi-tenancy, caching, trade-offs
- [`docs/production-readiness.md`](docs/production-readiness.md) — scalability, resilience, security, observability, ops, DR, SLA
- [`docs/experience-showcase.md`](docs/experience-showcase.md) — four examples from the engineer's track record
- [`docs/ai-tool-usage.md`](docs/ai-tool-usage.md) — honest account of how AI was used in design and implementation

The full ~2100-line design spec lives at [`docs/superpowers/specs/2026-05-18-distributed-document-search-design.md`](docs/superpowers/specs/2026-05-18-distributed-document-search-design.md) and is the source of truth for every claim in the condensed docs above.

## Make targets

```
make up               # docker compose up -d --build
make down             # stop, keep volumes
make down-clean       # stop and drop volumes (DESTRUCTIVE)
make logs             # tail all service logs
make bootstrap        # initialize OS index, Qdrant collection, Kafka topics
make proto            # regenerate Go + Python protobuf stubs
make test             # all Go + Python unit tests
make build            # build local Go binaries (skips Docker)
make bench-quality    # nDCG/Recall on NFCorpus (~2 min)
make bench-perf       # k6 sustained-load
```
