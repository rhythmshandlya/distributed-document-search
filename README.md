# Distributed Document Search Service

A multi-tenant hybrid retrieval service that combines three complementary signals: **BM25** lexical recall (OpenSearch), **dense ANN** semantic recall (Qdrant + BGE-small), and **cross-encoder rerank** for pairwise precision (MiniLM). Sparse and dense run in parallel, are fused with Reciprocal Rank Fusion (k=60), and the top cohort is reranked.

Around that core sits the operational envelope a production system needs: JWT auth, per-tenant token-bucket rate limiting, Redis result/embedding/doc caching, idempotent dual-write indexing via Kafka, circuit breakers + bulkheads on outbound dependencies, graceful degradation surfaced through `X-Degraded`, and RED-method telemetry via OpenTelemetry → Prometheus / Tempo / Grafana.

📄 **For reviewers:** the architecture write-up is in [`submission/SUBMISSION.md`](submission/SUBMISSION.md) (also available as [`SUBMISSION.docx`](submission/SUBMISSION.docx)).

---

## Headline results

> BEIR / NFCorpus · 323 queries · 3 633 documents · CPU only

| Mode | nDCG@10 | Recall@100 |
|---|---:|---:|
| BM25 (sparse) | 0.3282 | 0.2133 |
| Dense (BGE-small) | 0.3291 | 0.2445 |
| **Hybrid + Rerank** | **0.3561** | **0.2499** |
| | **+8.5% vs BM25** | **+17.2% vs BM25** |

Reproducible end-to-end via `make bench-quality`. Full table and methodology in [`benchmarks/quality/results.md`](benchmarks/quality/results.md).

---

## Architecture

Four planes, each with one responsibility. Cross-plane traffic is small and contractual (gRPC + HTTP + Kafka).

![Architecture](submission/diagrams/architecture.png)

| Plane | Component | Why this choice |
|---|---|---|
| **API** | Gateway (Go/Echo) | Goroutines map naturally to errgroup-parallel fan-out; sub-ms p99 GC pauses |
| **API** | Indexer (Go) | Kafka consumer; errgroup for parallel dual-write |
| **ML** | embed-svc (Python) | BGE-small-en-v1.5 — strongest CPU bi-encoder in its class (Xiao et al., 2023) |
| **ML** | rerank-svc (Python) | MiniLM cross-encoder fine-tuned on MS-MARCO — +4 nDCG over best bi-encoder (Rosa et al., 2022) |
| **Storage** | OpenSearch | BM25 + facets + highlights; `tenant_id` filter context with bitset cache |
| **Storage** | Qdrant | HNSW with `is_tenant=true` payload index → per-tenant subgraphs (Gollapudi et al., 2023) |
| **Storage** | Redis | Result + embedding + doc cache; Lua-atomic token-bucket rate limit |
| **Storage** | Kafka (Apache 3.7) | Async indexing bus; replay enables re-embedding on model upgrades |
| **Obs** | OTel · Prom · Tempo · Grafana | CNCF graduated stack; vendor-neutral |

### Document chunking

The embed model has a 512-token context; documents can be 1 MB. Recursive split on `\n\n` → `\n` → `. ` → token boundary, targeting **256 tokens** per chunk with **64-token overlap**. Each chunk gets `chunk_id = uuid5(doc_id, offset)` and `parent_doc_id` in its payload.

![Chunker](submission/diagrams/chunker.png)

### Indexing path (write, async)

The hot path is one Kafka produce — sub-10 ms. Embed + dual-write are slow (~80 ms per chunk) but happen in the indexer behind a Kafka topic. `chunk_id` is the primary key in both OpenSearch and Qdrant, so idempotent retries give **effectively-once** semantics on top of Kafka's at-least-once delivery.

![Indexing](submission/diagrams/indexing.png)

### Retrieval path (read, hot)

Cache lookup first; on miss, sparse + dense fan out under a shared 250 ms deadline; RRF fuses; hydrate via OpenSearch `mget`; rerank the top cohort; sort, dedup by `parent_doc_id`, slice to `top_k`, return.

![Retrieval](submission/diagrams/retrieval.png)

---

## Setup

**Prerequisites**

- Docker Desktop (with ≥10 GB allocated to the WSL/Hyper-V VM — OpenSearch alone wants 1 GB heap + headroom)
- `make`, `bash`, `curl`, `openssl`
- Python 3.10+ (only for `bench-quality`, `load-test.py`, and diagram scripts)
- Node.js (only for `make postman` regeneration)

**One-time bring-up**

```bash
# 1. Generate the RSA keypair used by the JWT validator (writes ./.keys/)
bash scripts/gen-rsa-key.sh

# 2. Start the full 13-container stack (~60 s to all-healthy)
make up

# 3. Initialize OpenSearch index, Qdrant collection, Kafka topics, indexer offsets
make bootstrap
```

**Verify**

```bash
curl -s http://localhost:8080/api/v1/healthz   # → {"status":"ok"}
curl -s http://localhost:8080/api/v1/readyz    # → three-state with per-dependency status
docker compose ps                              # all 13 services should be healthy
```

---

## How to use it

### 1 · Mint a JWT (RS256, tenant-scoped, 1 h validity)

```bash
TOKEN=$(bash scripts/mint-test-jwt.sh acme)
echo $TOKEN | cut -c1-60   # spot-check
```

### 2 · Index a document

```bash
curl -X POST http://localhost:8080/api/v1/documents \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{
    "doc_id": "demo-1",
    "title": "Configuring TLS in Envoy",
    "body": "Envoy supports TLS termination via the TlsContext...",
    "metadata": {"source": "internal-wiki", "tags": ["envoy", "tls"]}
  }'
# → 202 Accepted with status_url; indexer drains within ~1-2 s
```

### 3 · Search

```bash
curl "http://localhost:8080/api/v1/search?q=tls+termination&top_k=5&mode=hybrid" \
  -H "Authorization: Bearer $TOKEN" | jq
```

Available modes: `hybrid` (default) · `sparse` (BM25 only) · `dense` (ANN only) · `rerank_off` (RRF without cross-encoder). Each search response includes:

- `score_breakdown` per hit: `bm25`, `dense_cos`, `rrf`, `rerank` — the pipeline is **inspectable, not opaque**.
- Response headers: `X-Cache: HIT|MISS`, `X-Latency-Total-Ms`, `X-Degraded: <reason>` (when a dependency fell over and we served a partial answer).

### 4 · Generate load

```bash
# Bash (no Python deps required):
bash scripts/load-test.sh 120 4              # 120 s × 4 workers
bash scripts/load-test-mixed.sh 300 2        # 30% cache hit / 70% miss mix

# Python (richer summary: p50/p95/p99 from sorted samples):
python scripts/load-test.py --duration 60 --workers 4
```

Each script prints a per-run SLO summary (count, RPS, p50/p95/p99, error rate, mode breakdown, cache hit/miss, degradation counts).

### 5 · Postman

Import [`postman/collection.json`](postman/collection.json) into Postman. The collection has:

- **All 6 endpoints** (`/healthz`, `/readyz`, `/documents`, `/documents/{id}` GET+DELETE, `/search`).
- **Real captured examples** for every relevant status code (200/202/400/401/404) — captured from the running gateway via [`scripts/update-postman-examples.py`](scripts/update-postman-examples.py).
- Integer status codes so Postman colours them properly (green 2xx, yellow 4xx).

Two collection variables to set after import:

| Variable | Value |
|---|---|
| `baseUrl` | `http://localhost:8080` |
| `bearerToken` | output of `bash scripts/mint-test-jwt.sh acme` |

Regenerate the collection from `openapi.yaml` after edits:

```bash
make postman                                 # rebuilds postman/collection.json
python scripts/update-postman-examples.py    # re-injects live captures
```

---

## Observability

Three URLs once the stack is up:

| What | URL | Login |
|---|---|---|
| **Grafana** (SLO dashboard) | http://localhost:3001/d/dss-slo/dss-slo | admin / admin |
| **Prometheus** | http://localhost:9090 | — |
| **Tempo** (traces, queryable via Grafana datasource) | http://localhost:3200 | — |

The provisioned dashboard (`deploy/grafana/dashboards/dss-slo.json`) shows 9 panels covering RED, cache effectiveness, breaker state, and indexing lag. Example state under load:

![Grafana SLO dashboard](submission/screenshots/grafana-slo-dashboard.png)

Metric families exposed at `GET /metrics`:

| Metric | Labels | Type |
|---|---|---|
| `search_requests_total` | `endpoint, mode, status` | counter |
| `search_request_duration_seconds` | `endpoint, mode, stage` | histogram |
| `cache_hits_total` | `cache, result` | counter |
| `index_lag_seconds` | `tenant` | gauge (emitted by indexer on `:9100/metrics`) |
| `circuit_breaker_state` | `dependency` | gauge (0=closed, 1=half-open, 2=open) |

---

## Benchmarks

### Quality (BEIR / NFCorpus)

```bash
make bench-quality         # ingest → run 4 modes → eval → write benchmarks/quality/results.md
```

End-to-end on a laptop in ~3 minutes. Larger BEIR sets work too via `python benchmarks/quality/run.py --dataset fiqa` (or `msmarco`, `nq`, `trec-covid`, etc.).

### Performance (k6)

Four scenarios in `benchmarks/perf/scenarios/`, runnable via `make`:

```bash
make bench-perf-sustained   # 100 RPS × 2 min, Zipfian queries (cache-warm)
make bench-perf-cold        # unique queries, no cache benefit
make bench-perf-burst       # ramp 10 → 500 RPS over 80 s
make bench-perf-mixed       # 80/20 GET/POST mix
make bench-perf             # all four, writes benchmarks/perf/results.md
```

Each scenario enforces SLO thresholds (`http_req_duration p(95)<500ms`, `http_req_failed rate<0.005`) — k6 exits non-zero on breach, ready for CI.

> Requires `k6` on PATH: `winget install k6` (Windows), `brew install k6` (macOS), `choco install k6` (Windows-choco), `apt install k6` (Linux).

---

## API reference

All endpoints under `/api/v1`. Auth: `Authorization: Bearer <JWT>`. Tenant always derived from the JWT, asserted server-side on every result (defense in depth).

| Method | Path | Purpose | Response |
|---|---|---|---|
| `GET` | `/healthz` | Liveness | `200` always |
| `GET` | `/readyz` | Readiness with per-dependency status | `200` ready / `200` degraded / `503` not-ready |
| `POST` | `/documents` | Index / upsert (Kafka-backed) | `202` with `status_url` |
| `GET` | `/documents/{id}` | Retrieve one document | `200` / `404` |
| `DELETE` | `/documents/{id}` | Delete + tombstone | `202` |
| `GET` | `/search` | Hybrid search (`mode`, `top_k`, `q`) | `200` with `score_breakdown` per hit |
| `GET` | `/metrics` | Prometheus scrape | text/plain |

Errors use RFC 9457 (`application/problem+json`). The full spec is in [`openapi.yaml`](openapi.yaml).

---

## Repository layout

```
.
├── README.md                  ← you are here
├── openapi.yaml               ← OpenAPI 3.1 spec — source of truth for the API
├── docker-compose.yml         ← 13-service stack
├── Makefile                   ← all the dev/CI verbs
│
├── gateway/                   ← Go HTTP gateway (Echo)
│   ├── cmd/server/            ← main.go, adapter wiring
│   └── internal/
│       ├── auth/              ← JWT (RS256) validation, claims helpers
│       ├── breaker/           ← sony/gobreaker wrapper + Prometheus gauge
│       ├── cache/             ← Redis client with TTLs and singleflight
│       ├── grpcclients/       ← embed + rerank gRPC clients (with circuit breakers)
│       ├── handlers/          ← /search, /documents handlers (echo.HandlerFunc)
│       ├── obs/               ← OpenTelemetry init + Prometheus metric vocab
│       ├── opensearch/        ← repo + mget hydrator
│       ├── qdrant/            ← repo (REST, filtered HNSW)
│       ├── ratelimit/         ← Redis Lua token-bucket
│       └── retriever/         ← hybrid retriever (errgroup + RRF + rerank)
│
├── indexer/                   ← Go Kafka consumer (chunk → embed → dual-write)
│   ├── cmd/worker/            ← main.go
│   └── internal/
│       ├── chunker/           ← recursive splitter, 256 tok / 64 overlap
│       ├── consumer/          ← segmentio/kafka-go consumer + manual commit
│       ├── embedclient/       ← gRPC client → embed-svc
│       ├── osclient/          ← OpenSearch upsert/delete
│       ├── qdclient/          ← Qdrant upsert/delete
│       ├── writer/            ← orchestrates dual-write
│       └── obs/               ← OpenTelemetry + Prometheus (:9100/metrics)
│
├── ml/
│   ├── embed-service/         ← Python gRPC; BGE-small-en-v1.5 (384-d, 512-tok)
│   └── rerank-service/        ← Python gRPC; cross-encoder MiniLM-L-6-v2
│
├── proto/                     ← .proto sources + generate.sh
│
├── deploy/
│   ├── init/                  ← bootstrap-all.sh (OS index, Qdrant collection, Kafka topics)
│   ├── grafana/               ← provisioned datasources + dss-slo dashboard
│   ├── prometheus/            ← prometheus.yml (scrapes gateway + indexer)
│   ├── otel/                  ← collector config (OTLP → Tempo)
│   └── tempo/                 ← single-tenant local backend
│
├── postman/
│   └── collection.json        ← Postman collection, generated from openapi.yaml
│                                 + real captured examples per status code
│
├── benchmarks/
│   ├── quality/               ← BEIR/NFCorpus harness (ingest, run, eval)
│   │   └── results.md         ← committed result table
│   └── perf/                  ← k6 scenarios + run-all.sh
│       └── results.md
│
├── scripts/
│   ├── gen-rsa-key.sh         ← one-time RSA keypair for JWT issuer/validator
│   ├── mint-test-jwt.sh       ← mint a tenant-scoped JWT (1 h validity)
│   ├── load-test.sh           ← bash load tester (uniform mode mix)
│   ├── load-test-mixed.sh     ← bash load tester (30/70 hit/miss split)
│   ├── load-test.py           ← Python load tester (sorted-percentile summary)
│   ├── update-postman-examples.py  ← inject real captured responses into collection.json
│   ├── render-mermaid.py      ← render submission/SUBMISSION.md diagrams → PNG
│   └── build-docx.py          ← compile 3-page SUBMISSION.docx from the architecture artifacts
│
└── submission/
    ├── SUBMISSION.md          ← architecture write-up for reviewers
    ├── SUBMISSION.docx        ← 3-page Word version (auto-generated)
    ├── diagrams/              ← PNGs rendered from SUBMISSION.md (architecture/chunker/indexing/retrieval)
    └── screenshots/           ← Grafana dashboard, panel captures
```

---

## Make targets

```bash
make up                  # docker compose up -d --build
make down                # stop, keep volumes
make down-clean          # stop + drop volumes (DESTRUCTIVE)
make logs                # tail all service logs
make bootstrap           # initialize OS index, Qdrant collection, Kafka topics
make proto               # regenerate Go + Python protobuf stubs
make test                # all Go + Python unit tests
make build               # build local Go binaries (no Docker)
make postman             # regenerate postman/collection.json from openapi.yaml
make openapi-lint        # validate openapi.yaml against the 3.1 schema
make bench-quality       # nDCG/Recall on NFCorpus (~3 min)
make bench-perf          # k6 all-four scenarios
make obs-up              # bring up only the observability subset
```

---

## Developer notes

- **Branch is `master`**, not `main`. (Local default at repo init; pushed to GitHub as-is.)
- **Score `0` in a response means cache hit** — the cached body doesn't carry the `score_breakdown` numbers. To force a cache miss, use a unique query string.
- **Cold start** is real on CPU: BGE-small first inference is ~1 s, MiniLM cross-encoder first batch is ~600 ms. Both ML services now eagerly warm their model on startup before announcing `listening` on the gRPC port. The gateway circuit breakers (5-failure threshold, 30 s open duration) absorb any leftover variance.
- **Rerank cohort is 10**, not the canonical 50, on this laptop build. A production deployment with a GPU rerank-svc and horizontal scaling lifts this back to 50 (and the rerank gRPC timeout from 1500 ms back to 200 ms). See [`gateway/internal/retriever/retriever.go`](gateway/internal/retriever/retriever.go) for the constant.
- **JWT public key is loaded once** at gateway startup from `JWT_PUBLIC_KEY_PATH` (default `./.keys/jwt-test.pub.pem`). If the env var is unset, the documents/search endpoints are disabled and a warning is logged — fail closed, not open.
- **OpenSearch heap** is 1 GB by default. With the BEIR NFCorpus dataset loaded and load running concurrently, this is enough. On a 4 GB WSL VM it OOMs — see `~/.wslconfig` or Docker Desktop → Resources.
- **Indexer `index_lag_seconds`** is computed as `now − kafka_message_timestamp`. Idle tenants will see a stale value (no fresh sample) — Grafana shows the last gauge, not a moving average.

---

## License & references

The five primary sources directly load-bearing for the retrieval stack:

1. Cormack, Clarke & Büttcher (2009). *Reciprocal Rank Fusion Outperforms Condorcet and Individual Rank Learning Methods.* SIGIR '09. — the fusion algorithm.
2. Thakur et al. (2021). *BEIR: A Heterogeneous Benchmark for Zero-shot Evaluation of Information Retrieval Models.* NeurIPS Datasets & Benchmarks. — the benchmark suite.
3. Boteva et al. (2016). *A Full-Text Learning to Rank Dataset for Medical Information Retrieval.* ECIR '16. — the NFCorpus dataset.
4. Xiao, Liu, Zhang & Muennighoff (2023). *C-Pack: Packaged Resources To Advance General Chinese Embedding.* arXiv:2309.07597. — BGE family (bge-small-en-v1.5).
5. Rosa et al. (2022). *In Defense of Cross-Encoders for Zero-Shot Retrieval.* arXiv:2212.06121. — the cross-encoder-rerank approach.
