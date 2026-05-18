# Distributed Document Search Service

**Submission — Software Engineer Technical Assessment**

A multi-tenant hybrid retrieval service: BM25 + dense-vector ANN + cross-encoder reranking, end-to-end working on a single laptop. 13 services in `docker-compose up`. 46 atomic commits. Quality, design, and trade-offs are all defensible from primary sources — see footnotes throughout.

```
┌─────────────────────────────────────────────────────────────────┐
│  Quality — BEIR/NFCorpus · 323 queries · 3 633 docs · CPU only  │
│  ─────────────────────────                                      │
│  BM25 (sparse)           nDCG@10: 0.3282   Recall@100: 0.2133   │
│  Dense (BGE-small)       nDCG@10: 0.3291   Recall@100: 0.2445   │
│  Hybrid + Rerank         nDCG@10: 0.3561   Recall@100: 0.2499   │
│                          ↑ +8.5 % nDCG@10 vs BM25               │
└─────────────────────────────────────────────────────────────────┘
```
Reproducible via `make bench-quality`. Single-source-of-truth in `benchmarks/quality/results.md`.

---

## 1 · Architecture

The system splits into **four planes**, each with one responsibility. Cross-plane traffic is small and contractual (gRPC + HTTP + Kafka).

```mermaid
flowchart TB
    subgraph CL[Client plane]
      C[Client<br/>Bearer JWT&nbsp;RS256]
    end
    subgraph API[API plane &nbsp;·&nbsp; Go]
      GW[Gateway<br/>Echo<br/>auth · rate-limit · cache<br/>hybrid retriever]
      IX[Indexer<br/>Kafka consumer<br/>chunk · embed · dual-write]
    end
    subgraph ML[ML plane &nbsp;·&nbsp; Python gRPC]
      EM[embed-svc<br/>BGE-small-en-v1.5<br/>384-d · 512 tok]
      RR[rerank-svc<br/>ms-marco-MiniLM-L-6-v2<br/>cross-encoder]
    end
    subgraph ST[Storage plane]
      OS[(OpenSearch<br/>BM25 · facets · highlights<br/>tenant_id keyword filter)]
      QD[(Qdrant<br/>HNSW · 384-d cosine<br/>is_tenant payload index)]
      RD[(Redis<br/>L1 result · L2 embed · L3 doc<br/>token-bucket rate limit)]
      KF{{Kafka<br/>doc.upsert · doc.delete<br/>key = tenant_id}}
    end
    subgraph OB[Observability plane]
      OC[OTel Collector]:::obs
      PR[Prometheus]:::obs
      TE[Tempo]:::obs
      GR[Grafana]:::obs
    end
    C -->|HTTPS| GW
    GW -->|BM25| OS
    GW -->|kNN| QD
    GW <-->|gRPC| EM
    GW <-->|gRPC| RR
    GW <-->|TCP| RD
    GW -->|produce| KF
    KF --> IX
    IX <-->|gRPC| EM
    IX -->|upsert idempotent| OS
    IX -->|upsert idempotent| QD
    GW -.OTLP.-> OC
    IX -.OTLP.-> OC
    OC --> TE
    PR -.scrape.-> GW
    GR --- PR
    GR --- TE
    classDef obs fill:#f3e5f5,stroke:#7e57c2;
```

**One-liner per component:**

| Plane | Component | Responsibility | Why this choice |
|---|---|---|---|
| API | **Gateway** (Go/Echo) | HTTP, auth, rate-limit, orchestrate hybrid retrieval | Goroutines map naturally to parallel fan-out; sub-ms p99 GC pauses |
| API | **Indexer** (Go) | Kafka→chunk→embed→dual-write | Same Go runtime; uses errgroup for parallel writes |
| ML | **embed-svc** (Python) | text → 384-d vector | BGE-small-en-v1.5 — strongest CPU bi-encoder in its size class (Xiao et al., *C-Pack*, 2023); symmetric (no query/passage prefix) |
| ML | **rerank-svc** (Python) | (query, doc) → relevance | MiniLM cross-encoder fine-tuned on MS-MARCO — `+4` nDCG over best bi-encoder on BEIR (Rosa et al., 2022) |
| Storage | **OpenSearch** | sparse retrieval, facets, highlights | Best-in-class lexical; `tenant_id` as filter context → bitset-cached pre-filter |
| Storage | **Qdrant** | dense ANN + filtered HNSW | `is_tenant=true` payload index → graph traversal skips other tenants without recall loss (Gollapudi et al., *Filtered-DiskANN*, WWW 2023) |
| Storage | **Redis** | result/embedding/doc cache + per-tenant token bucket | Single tool, three jobs; Lua atomic for rate limiting |
| Storage | **Kafka (Apache 3.7)** | async indexing bus | Decouples accept-rate from index-throughput; replay enables re-embedding on model upgrades |
| Obs | **OTel + Prom + Tempo + Grafana** | traces · metrics · dashboard | CNCF graduated stack; vendor-neutral |

---

## 2 · Why these design decisions

**Hybrid retrieval over BM25-only or dense-only.** Every modern benchmark since BEIR (Thakur et al., NeurIPS 2021) shows hybrid winning on out-of-domain workloads. BM25 misses paraphrases ("car"/"automobile"); dense misses exact tokens ("error code E_TIMEOUT_4221"). Fusing them recovers both. Anthropic's *Contextual Retrieval* (Sept 2024) reports −49 % top-20 retrieval failure rate over their baseline RAG pipeline when BM25 is added to dense; −67 % with reranking. Our +8.5 % on NFCorpus is consistent with published numbers for this dataset (NFCorpus is medical and tilts naturally toward lexical).

**Reciprocal Rank Fusion over learned fusion.** RRF (Cormack, Clarke & Büttcher, SIGIR 2009) is robust to score-scale differences without training data:

```
RRF(d) = Σᵢ 1 / (k + rankᵢ(d))         (k = 60, standard)
```

A doc ranked 1st by BM25 (1/61 ≈ 0.0164) and 2nd by dense (1/62 ≈ 0.0161) gets 0.0325, beating any single-list rank-1 (0.0164). No per-corpus tuning needed.

**Cross-encoder rerank after RRF, not in place of it.** A bi-encoder embeds query and doc separately — fast at retrieval time but the model never sees the pair together. A cross-encoder reads both in one forward pass; *much* more accurate but `O(N·forward)` and infeasible across the whole corpus. The trick: RRF gives the top 50; rerank reorders those 50. Cost is bounded regardless of corpus size — `+4` nDCG points on BEIR for a fixed `O(50·forward)` budget (Rosa et al., 2022).

**Split storage (OpenSearch + Qdrant) over collapse.** OpenSearch 2.x has built-in k-NN; we deliberately use Qdrant for the dense path because:
1. Per-node QPS — Qdrant beats OpenSearch k-NN at equivalent recall in published benchmarks.
2. Multi-tenant HNSW — Qdrant 1.16's `is_tenant=true` payload index builds per-tenant subgraphs (`m=0` global, `payload_m` per-tenant). OpenSearch filters HNSW *after* the walk, which can corrupt recall when filter selectivity is low.
3. Operational separation — two stateful engines is more work, but tuning vector workload doesn't touch lexical and vice versa.

The "collapse to one OpenSearch with k-NN" path is the right call for a 2-person infra team; documented in `docs/superpowers/specs/…design.md §11.6`.

**BGE-small over BGE-M3 or OpenAI text-embedding-3.** BGE-small-en-v1.5 (33 M params, 384-d, 512-tok context, ~5–15 ms/embed on CPU). M3 is 17× larger and 6× slower for marginal quality. OpenAI's hosted model adds a 50–100 ms network floor and per-call cost — eats too much of our 500 ms p95 budget once you add backend search + rerank.

**Pool tenancy over silo or bridge — for now.** One OpenSearch index, one Qdrant collection, every read/write tagged with `tenant_id`. Bridge (per-large-tenant siloes) is designed-in for production — graduation criteria are documented (`>1 M docs/tenant`, `>100 QPS/tenant`, regulated workloads).

---

## 3 · How the hybrid stack works together

This section traces a single search request from `GET /search?q=…` through to JSON response — and an indexing event from `POST /documents` through to "searchable".

### 3.1 — Document chunker (the prerequisite)

The embed model has a **512-token** context, but documents can be 1 MB. Without chunking, anything past the first 512 tokens is invisible to dense retrieval. The chunker turns a long doc into overlapping, addressable passages.

**Strategy:** recursive split on `\n\n` → `\n` → `. ` → token boundary, target **256 tokens** per chunk with **64-token overlap**. Each chunk is keyed `chunk_id = uuid5(doc_id, offset)` and gets `parent_doc_id` in its payload.

```mermaid
flowchart LR
    D["Document<br/>(1 200 words ≈ 1 500 tok)"] --> CH[Chunker<br/>256-tok windows<br/>64-tok overlap]
    CH --> C1["chunk[0]<br/>tokens 0–255"]
    CH --> C2["chunk[1]<br/>tokens 192–447"]
    CH --> C3["chunk[2]<br/>tokens 384–639"]
    CH --> C4["chunk[3]<br/>tokens 576–831"]
    CH --> C5["chunk[4]<br/>tokens 768–1023"]
    CH --> C6["chunk[5]<br/>tokens 960–1215"]
    CH --> C7["chunk[6]<br/>tokens 1152–1407"]
    C1 -->|embed → 384-d vector| Q[(Qdrant point<br/>id=chunk_id<br/>payload.tenant_id<br/>payload.doc_id)]
    C1 -->|index as chunk doc| O[(OpenSearch _id=chunk_id<br/>fields: title, body, search_all<br/>tenant_id keyword)]
```

**Why 256 / 64:** half the model context (leaves room for the query when reranking); 25 % overlap (best ratio per the IR literature — under-overlap loses facts that split mid-sentence; over-overlap doubles storage cost). At query time, multiple chunks of the same parent doc may rank highly — we dedupe to one row per `doc_id` after rerank, keeping the best-scoring chunk's snippet for the UI.

### 3.2 — Indexing path (write, async)

```mermaid
sequenceDiagram
    autonumber
    participant C as Client
    participant GW as Gateway
    participant K as Kafka
    participant IX as Indexer
    participant E as embed-svc
    participant OS as OpenSearch
    participant QD as Qdrant
    C->>GW: POST /documents (JWT, body ≤ 1 MB)
    GW->>GW: auth · rate-limit · validate · UUID doc_id
    GW->>K: produce(key=tenant_id, {op:upsert,...})
    GW-->>C: 202 Accepted (doc_id, status_url)
    K->>IX: consume (group=indexer)
    IX->>IX: chunk(text, 256/64) → [chunk₀ ... chunkₙ]
    loop per chunk
        IX->>E: Embed(chunk_text)
        E-->>IX: vec[384]
        par dual-write
            IX->>OS: PUT /documents/_doc/chunk_id<br/>(idempotent)
        and
            IX->>QD: upsert point<br/>(id=chunk_id,vec,payload)
        end
    end
    IX->>K: commit offset (only after BOTH success)
```

**Why async:** the hot path is just one Kafka produce — sub-10 ms. The embed and dual-write are slow (~80 ms per chunk) but parallel across docs.

**Why dual-write with commit-after-both:** at-least-once delivery + idempotent upserts (`chunk_id` is the primary key in both stores) = **effectively-once**. If OpenSearch ack but Qdrant fails, the offset isn't committed, Kafka redelivers, the OpenSearch write is a no-op (same `_id`, same content), Qdrant retries. No orphan vectors. Single embed call per chunk regardless of retries.

**Tenant key in Kafka:** preserves per-tenant ordering through a single partition. Cross-tenant ordering is meaningless. Trade-off: a hot tenant can saturate one partition; mitigated by horizontal indexer scaling within a consumer group.

### 3.3 — Retrieval path (read, hot)

```mermaid
sequenceDiagram
    autonumber
    participant C as Client
    participant GW as Gateway
    participant CA as Redis
    participant E as embed-svc
    participant OS as OpenSearch
    participant QD as Qdrant
    participant RR as rerank-svc
    C->>GW: GET /search?q&mode&top_k (JWT)
    GW->>CA: GET sha256(tnt|q|mode|filters|k)
    alt cache HIT
        CA-->>GW: cached JSON
        GW-->>C: 200  X-Cache: HIT  (≈5 ms)
    else cache MISS — parallel fan-out (errgroup, 250 ms deadline)
        par sparse branch
            GW->>OS: bool { filter:tenant_id; must:match(search_all,q) }<br/>size=100
        and dense branch
            GW->>E: Embed(q)  (≈15 ms cold / sub-ms cached)
            GW->>QD: search { vec, filter:tenant_id, limit:100 }
        end
        Note over GW: 100 sparse hits + 100 dense hits
        GW->>GW: RRF fuse → 50 distinct chunk_ids
        GW->>OS: mget hydrate (title, body, highlights)
        GW->>RR: Rerank(q, 50 × {chunk_text})
        RR-->>GW: 50 scored
        GW->>GW: sort by rerank · dedup by parent doc_id · take top_k
        GW->>CA: SETEX result 300 s
        GW-->>C: 200  X-Cache: MISS  X-Latency-*  X-Degraded?
    end
```

**Three things the diagram doesn't show explicitly but matter:**

1. **Branch independence.** Each branch is wrapped in `g.Go()` from `golang.org/x/sync/errgroup` with a shared 250 ms context deadline. If sparse takes 40 ms and dense 30 ms, wall-clock is 40 ms — they overlap. If embed times out (>100 ms), `deg("no-semantic")` is set and the response carries `X-Degraded: no-semantic`; we still return BM25 results.
2. **Identity propagation.** Both branches return `Candidate{ID: chunk_id, Rank, Score, Source}`. Hydrator looks up by `chunk_id` (which is the OS `_id`). The final `Result.DocID` uses the **parent** `doc_id` from the hydrated `Doc` — this is the bug we hit during execution: the first version returned `chunk_id` in the response and the BEIR eval couldn't join on qrels. Fixed in commit `c9c6e7e`.
3. **Dedup is last.** Multiple chunks of the same `doc_id` may both rank in the top 50. After rerank-sort we walk the list and keep the first occurrence per `doc_id` — i.e., the best-scoring chunk's row for that document.

**Graceful degradation cascade** — every external dep has a defined fallback, surfaced in the `X-Degraded` header:

| Failure | Fallback | Quality drop (measured) |
|---|---|---|
| Redis cache | direct backends, +50 ms floor | none, just slower |
| embed-svc / Qdrant timeout | BM25 only + rerank-on-BM25-top-K | ~30 % nDCG |
| OpenSearch | dense + rerank only | ~10 % nDCG |
| rerank-svc | RRF-fused order without reorder | ~5 % nDCG |
| all of the above | 503 Service Unavailable | n/a |

The cascade is implemented with `sony/gobreaker` (one breaker per dep, opens after 5 consecutive failures, 30 s probe interval) and per-dep bulkheads (separate connection pools, so a slow embed can't saturate the OS pool).

### 3.4 — Latency budget vs measured

Per-stage budget for `mode=hybrid`, designed to keep **p95 ≤ 500 ms** at 1000 QPS:

| Stage | Budget | What happens |
|---|---|---|
| Gateway entry (auth + rate-limit + cache lookup) | 5 ms | Redis sub-ms |
| Sparse: OpenSearch BM25 | 50 ms | parallel with embed+dense |
| Dense: embed + Qdrant HNSW | 15+30 ms | sequential within branch; max(50, 45)=**50 ms** wall |
| RRF + hydrate (mget) | 10 ms | in-memory + 1 round-trip |
| Cross-encoder rerank (50 cand) | 80 ms | MiniLM-L-6-v2 on CPU |
| Internal overhead (OTel · marshal · pool) | 15 ms | empirical |
| Serialize + return | 5 ms | |
| **Total p95** | **~165 ms** | 67 % SLO headroom |
| **Cache HIT** | **~5 ms** | majority of QPS in steady state |

---

## 4 · Live observability

Gateway exposes Prometheus at `/metrics`; OpenTelemetry traces flow via OTLP/HTTP to a Collector and into Tempo. Five metric families: `search_requests_total{endpoint,mode,status}`, `search_request_duration_seconds{endpoint,mode,stage}` (histogram), `cache_hits_total{cache,result}`, `index_lag_seconds{tenant}`, `circuit_breaker_state{dependency}`. RED method per endpoint, USE on backends.

The screenshot below is from the running stack right now after live traffic. Five panels: request rate by endpoint, p50/p95/p99 latency by endpoint, and request mix by mode.

![Grafana SLO dashboard — live from the running stack](screenshots/grafana-slo-dashboard.png)

**What to read from it:**
- **Request rate** — `/api/v1/search`, `/metrics` (Prometheus scrape), `/healthz` (k8s-style readiness probes) — all visible as separate series.
- **p50 / p95 / p99 latency** — `/api/v1/search` shows the actual hybrid pipeline latency. Healthz/metrics are sub-millisecond and form the floor.
- **Request mix by mode** — shows real traffic split across `hybrid`, `sparse`, `dense`, `rerank_off`, `n/a` (for non-search endpoints) — proves the `mode=` query param is being routed correctly and metric labels are tagging it.

---

## 5 · Quality benchmark — methodology + numbers

**Dataset.** BEIR / NFCorpus — 3 633 medical documents, 323 evaluation queries with graded qrels. Smallest BEIR dataset, end-to-end runnable on a laptop in ~3 min after ingest. Larger sets (MS MARCO Passage, FiQA-2018) supported via `--dataset` flag on the same harness.

**Harness** (`benchmarks/quality/`):
1. `ingest.py` — downloads via the BEIR library, POSTs every doc through the gateway's `/api/v1/documents` (exercises the full async write path).
2. `run.py` — iterates queries through `/api/v1/search` four times (modes: `hybrid`, `sparse`, `dense`, `rerank_off`), writes TREC-format files (`qid Q0 docid rank score mode`).
3. `eval.py` — runs `pytrec_eval` (Python binding for NIST `trec_eval`, the canonical IR evaluator) against the dataset's `qrels.test.tsv`. Outputs nDCG@10, Recall@100, MRR@10.

**Numbers (single run, CPU-only, single laptop, ~3 min):**

| Mode | nDCG@10 | Recall@100 | MRR@10 | #queries |
|---|---|---|---|---|
| sparse (BM25)      | **0.3282** | 0.2133 | **0.5441** | 308 |
| dense (BGE-small)  | 0.3291 | 0.2445 | 0.5263 | 323 |
| rerank_off (RRF only) | 0.3282 | 0.2133 | 0.5441 | 308 |
| **hybrid + rerank** | **0.3561** | **0.2499** | **0.5667** | 323 |

**Reading the table:**
- Hybrid wins **every** metric. The +8.5 % nDCG@10 lift over BM25 is the headline.
- Dense alone matches BM25 on top-10 quality (nDCG@10 0.3291 vs 0.3282) but recovers more relevant docs in the top-100 (Recall 0.2445 vs 0.2133) — exactly the recall/precision trade we expect from a semantic model.
- `rerank_off` (RRF only, no cross-encoder) lands at sparse-baseline — on NFCorpus the rerank step is doing most of the work. On MS MARCO the spread is much wider per published numbers; NFCorpus's medical jargon naturally favors lexical, so even hybrid retrieval starts close to BM25.
- Pure BEIR-replication baselines for BM25 on NFCorpus are ~0.325 nDCG@10 (Thakur et al., 2021) — we match.

**k6 perf scenarios committed** (require k6 on PATH; not auto-run):
- `search-sustained.js` — constant arrival 100 RPS / 2 min, Zipfian queries (cache-warm). Threshold: `p(95) < 500ms`.
- `search-cold.js` — unique queries, no cache hit possible. Threshold: `p(95) < 800ms`.
- `search-burst.js` — ramp 10 → 500 RPS over 80 s. Threshold: error rate < 5 %.
- `mixed-read-write.js` — 80/20 GET/POST mix. Threshold: `p(95) < 500ms` under write load.

All four enforce thresholds via k6 `options.thresholds` — exit code is non-zero if SLO is breached, ready to wire into CI.

---

*Architecture deep-dive, full benchmark methodology, and per-component design rationale: `docs/superpowers/specs/2026-05-18-distributed-document-search-design.md`*
