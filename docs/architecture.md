# Architecture

Condensed companion to the full spec at [`superpowers/specs/2026-05-18-distributed-document-search-design.md`](superpowers/specs/2026-05-18-distributed-document-search-design.md). Read that for citations, alternatives, and the long-form rationale.

## 1. System diagram

```
                              ┌─────────────────────────────────┐
                              │   Client (curl / Postman)       │
                              └────────────────┬────────────────┘
                                               │ HTTPS + JWT
                                               ▼
                              ┌─────────────────────────────────┐
                              │   Go API Gateway (Echo)         │
                              │   - JWT auth + tenant id        │
                              │   - Redis rate limiter          │
                              │   - OTel tracing                │
                              │   - Hybrid retriever:           │
                              │       errgroup fan-out          │
                              │       → RRF fusion              │
                              │       → cross-encoder rerank    │
                              └─┬──────┬──────┬──────┬──────┬───┘
                  ┌─────────────┘      │      │      │      └───────────┐
                  ▼                    ▼      ▼      ▼                  ▼
          ┌────────────┐ ┌──────────┐  ┌──────────────┐ ┌─────────┐ ┌────────┐
          │   Redis    │ │OpenSearch│  │   Qdrant     │ │  Kafka  │ │  OTel  │
          │ result/emb │ │ BM25 idx │  │ HNSW vectors │ │ doc.    │ │ traces │
          │ ratelimit  │ │ tenant=  │  │ tenant=      │ │ upsert  │ │ + Prom │
          └────────────┘ └──────────┘  └──────────────┘ └────┬────┘ └────────┘
                                ▲             ▲              │
                                │             │              ▼
                                │             │      ┌────────────┐
                                │             │      │ Indexer    │
                                │             │      │ (Go)       │
                                │             │      │ chunk →    │
                                │             │      │ embed →    │
                                │             │      │ dual-write │
                                │             │      └─────┬──────┘
                                │             │            │
                                └─────────────┴────────────┤
                                                           │
                                       ┌───────────────────┴───────────────────┐
                                       ▼                                       ▼
                              ┌─────────────────┐                     ┌─────────────────┐
                              │ embed-service   │                     │ rerank-service  │
                              │ (Python gRPC)   │                     │ (Python gRPC)   │
                              │ BGE-small-v1.5  │                     │ MiniLM-L6-v2    │
                              │ 384-dim, CPU    │                     │ cross-encoder   │
                              └─────────────────┘                     └─────────────────┘
```

## 2. Components

| Component | Role | Why |
|---|---|---|
| **gateway** (Go, Echo) | HTTP, auth, orchestration, hybrid retriever | Goroutines map cleanly to parallel fan-out; predictable latency |
| **indexer** (Go) | Drain Kafka topic, chunk, embed, dual-write | Decouples write latency from search; replayable on model bump |
| **embed-service** (Python, gRPC) | Text → 384-dim vector | BGE-small-en-v1.5; symmetric, CPU-friendly, ~5-15ms per query |
| **rerank-service** (Python, gRPC) | (query, doc) → relevance score | `ms-marco-MiniLM-L-6-v2`; ~80ms for 50 candidates on CPU |
| **OpenSearch** | BM25 lexical, facets, highlights | Best-in-class lexical, mature multi-tenancy patterns |
| **Qdrant** | HNSW dense ANN | Best per-node QPS at recall; clean filtered-HNSW for multi-tenant |
| **Redis** | Result cache, embed cache, doc cache, rate-limit tokens | Sub-ms p99; one tool, three concerns |
| **Kafka** | Async indexing bus | At-least-once + idempotent dual-write; replay enables re-embed |

## 3. Data flow — search

The hot path. Target: p95 < 500ms at 1000 QPS.

```
1. gateway: JWT → tenant_id, rate-limit (Redis), cache lookup (L1)
2. cache HIT  → return immediately (~5ms, header X-Cache: HIT)
3. cache MISS → errgroup.Go parallel fan-out under 250ms context deadline:
     ├─ sparse branch: OpenSearch match query, top 100, tenant filter
     └─ dense  branch: Redis embed cache → embed-service if miss
                       Qdrant HNSW search, top 100, tenant payload filter
4. RRF fuse the two hit lists (k=60, dedup by parent doc_id)
5. Hydrate missing fields via OpenSearch mget
6. Rerank top 50 distinct parent docs via cross-encoder
7. Take top_K, attach highlights, SETEX cache, return
```

Every search response carries `X-Latency-{Sparse,Dense,Embed,Rerank,Total}-Ms` and a `score_breakdown` per hit (bm25, dense_cos, rrf, rerank). The pipeline is inspectable by design.

**Latency budget** (target p95 = 500ms):

| Stage | Budget |
|---|---|
| Auth + rate limit + cache check | 5 ms |
| max(BM25 50ms, embed 15ms + Qdrant 30ms) parallel | 50 ms |
| RRF + hydrate | 10 ms |
| Cross-encoder rerank (50 cands) | 80 ms |
| Internal overhead + serialize | 20 ms |
| **Total** | **~165 ms** — comfortable margin |
| Cache hit | ~5 ms |

## 4. Data flow — indexing

The hot path stays short; heavy work is async.

```
1. POST /api/v1/documents (Bearer JWT)
2. gateway: JWT → tenant_id, rate-limit, validate schema, doc_id = UUIDv7
3. gateway produces to Kafka:
     key   = tenant_id      (preserves per-tenant ordering on one partition)
     value = DocUpsert proto
4. gateway returns 202 Accepted immediately
5. indexer worker consumes:
     ├─ chunk doc into 256-token chunks with 64-token overlap (recursive splitter)
     ├─ embed each chunk via embed-service (batched)
     ├─ dual-write: OpenSearch (one doc per chunk, parent_id = doc_id)
     │              Qdrant (one point per chunk, payload = {tenant_id, doc_id, ...})
     └─ commit Kafka offset only after BOTH writes succeed
       — single property we refuse to compromise: silent dual-write divergence
```

DELETE follows the same async path but additionally writes a short-TTL Redis **tombstone** (`deleted:{tenant}:{doc_id}` TTL=10s) so the search path can filter out the doc within ms of the DELETE response, covering the Kafka-lag window for GDPR-style "immediate hide" needs.

## 5. Multi-tenancy

We pick the **Pool** model: one OpenSearch index, one Qdrant collection, `tenant_id` filter at every layer. Cheap to operate, scales to many tenants. The prototype proves the model; the spec documents a **Bridge escalation path** (>1M docs/tenant or >100 QPS/tenant → dedicated index + collection) without redesign.

Defense in depth, four layers:

| Layer | Check |
|---|---|
| Gateway middleware | JWT `tenant_id` extracted and asserted vs URL/query |
| Repository layer | Filter on every OpenSearch and Qdrant call |
| Response layer | Post-fetch assert `_source.tenant_id == ctx.tenant_id` |
| Audit | Cross-tenant attempts logged WARN with dashboard alerting |

**The HNSW filter trap** (worth naming): naïve "filter after HNSW search" breaks recall — top-k from the unfiltered walk may all belong to other tenants. Mitigation: payload index on `tenant_id` so Qdrant performs **filtered HNSW traversal** during the walk itself. Recall and perf both preserved. OpenSearch uses filter context, so the tenant clause is bitset-cached and applied as a pre-filter to scoring.

## 6. Caching — five layers

| Layer | Where | Key | TTL | Invalidation |
|---|---|---|---|---|
| **L0** HTTP response | Client / CDN | URL | per-endpoint `Cache-Control` | TTL |
| **L1** Query result | Redis | `sha256(tenant\|q\|filters\|k\|mode)` | 300s soft / 600s hard | TTL + tag-based |
| **L2** Embedding | Redis | `sha256(model_ver\|q)` | 86400s | model bump |
| **L3** Doc hydration | Redis | `doc:{tenant}:{doc_id}` | 600s | on write/delete |
| **L4** Backend native | OpenSearch / Qdrant | n/a | n/a (filter cache, HNSW graph) | n/a |

L1 is the highest-leverage layer — Zipfian query distribution gives ~10% of queries ~60% of traffic; expected steady-state hit rate 55-65%, shedding 600+ QPS from backends.

**Stampede prevention** layers two defenses: `singleflight` (one goroutine per missed key per pod) + probabilistic early refresh (Vattani et al. 2015 — reads have `exp(-Δt/β)` probability of triggering a background refresh before soft expiry). Hot keys never miss.

**Tag-based surgical invalidation**: every cache write also `SADD doc_cache_refs:{tenant}:{doc_id} <cache_key>`. On doc write/delete, the indexer reads the set and `DEL`s every referenced key — O(top_k) Redis ops per write. Pattern from Facebook TAO and Fastly surrogate keys.

The L1 key deliberately excludes `user_id` / `role_set` because tenant is our security boundary in v1. Adding intra-tenant ACL later does not require a cache schema change: option (b) in the spec — apply ACL post-cache — preserves hit rate while staying correct.

## 7. Trade-off — split (OpenSearch + Qdrant) vs collapse (OpenSearch k-NN only)

OpenSearch 2.x has a built-in k-NN plugin and could host both branches. Collapsing would reduce moving parts, simplify multi-tenancy (one system instead of two), and cut ops burden — the right choice for a 2-person infra team.

We chose the **split** for the prototype because:

1. **Per-node QPS at equivalent recall**: Qdrant generally outperforms OpenSearch k-NN at the same recall in published vector-search benchmarks; the gap widens under filtered search, which is exactly the multi-tenant workload.
2. **Filtered HNSW**: Qdrant's payload-indexed filtering during HNSW traversal cleanly avoids the recall pathology of post-filter approaches at high tenant counts.
3. **Operational separation of concerns**: lexical and vector workloads have different memory/IO profiles and scale independently.
4. **Narrative**: the decision itself is a senior-engineering signal — knowing *when* to collapse is part of the value, and we document the collapse path explicitly in the spec (§11.6) for cost-/ops-sensitive deployments.

Same logic motivates the polyglot Go-gateway + Python-ML choice: Go for the I/O-bound concurrent gateway, Python for the HuggingFace/ONNX ecosystem where reimplementation costs weeks for marginal gain. The gRPC + protobuf boundary keeps the contract typed and deadlines propagated.

## Observability

Every gateway request emits an OpenTelemetry span via the OTel Collector → Tempo pipeline and a Prometheus `search_request_duration_seconds` histogram. The indexer emits child spans for embed and dual-write. A pre-provisioned Grafana dashboard at `http://localhost:3001/d/dss-slo` shows p50/p95/p99 latency, request rate, cache hit rate, circuit breaker state, and indexing lag. Stack: OTel Collector → Tempo (traces), Prometheus (metrics), Loki (logs, future), Grafana (UI).
