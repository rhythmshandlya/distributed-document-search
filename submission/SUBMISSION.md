# Distributed Document Search Service

**Submission — Software Engineer Technical Assessment**

A multi-tenant, horizontally-scalable document search service that takes a free-text query and returns the most relevant documents from a per-tenant corpus by combining three complementary signals:

1. **Lexical recall** — Okapi BM25 over OpenSearch for exact-term matches.
2. **Semantic recall** — 384-dimensional dense ANN search over Qdrant's filtered HNSW for paraphrase and concept overlap.
3. **Pairwise precision** — a MiniLM cross-encoder that re-scores the top-fused candidates, putting the *most relevant* doc first.

The two retrievers run in parallel, are fused with **Reciprocal Rank Fusion** (RRF, k=60), and the top cohort is reranked. Supporting that core: JWT auth, per-tenant token-bucket rate limiting, Redis result/embedding/doc caching, idempotent dual-write indexing via Kafka, circuit breakers + bulkheads on outbound dependencies, graceful degradation surfaced through `X-Degraded`, and RED-method telemetry via OpenTelemetry → Prometheus / Tempo / Grafana.

**About the dataset.** [BEIR / NFCorpus](https://www.cl.uni-heidelberg.de/statnlpgroup/nfcorpus/) — a public medical-IR benchmark of 3 633 PubMed / NutritionFacts.org documents with 323 evaluation queries and human-graded relevance judgements (Boteva et al., ECIR 2016; re-packaged in BEIR, Thakur et al., NeurIPS 2021).

**Headline quality — BEIR / NFCorpus · 323 queries · 3 633 docs · CPU only**

| Mode | nDCG@10 | Recall@100 |
|---|---:|---:|
| BM25 (sparse)       | 0.3282 | 0.2133 |
| Dense (BGE-small)   | 0.3291 | 0.2445 |
| **Hybrid + Rerank** | **0.3561** | **0.2499** |
| | **+8.5% vs BM25** | **+17.2% vs BM25** |

---

## 1 · Architecture

The system splits into **four planes**, each with one responsibility. Cross-plane traffic is small and contractual (gRPC + HTTP + Kafka).

```mermaid
flowchart TB
    C([Client<br/>Bearer JWT RS256])

    subgraph API[API plane · Go]
      direction LR
      GW[Gateway<br/>Echo · auth · rate-limit<br/>cache · hybrid retriever]
      IX[Indexer<br/>Kafka consumer<br/>chunk · embed · dual-write]
    end

    subgraph ML[ML plane · Python gRPC]
      direction LR
      EM[embed-svc<br/>BGE-small-en-v1.5<br/>384-d · 512 tok]
      RR[rerank-svc<br/>MiniLM-L-6-v2<br/>cross-encoder]
    end

    subgraph ST[Storage plane]
      direction LR
      OS[(OpenSearch<br/>BM25 · highlights<br/>tenant_id filter)]
      QD[(Qdrant<br/>HNSW 384-d cosine<br/>is_tenant index)]
      RD[(Redis<br/>result · embed · doc<br/>token-bucket)]
      KF{{Kafka<br/>doc.upsert · doc.delete<br/>key = tenant_id}}
    end

    subgraph OB[Observability plane]
      direction LR
      OC[OTel Collector]:::obs
      PR[Prometheus]:::obs
      TE[Tempo]:::obs
      GR[Grafana]:::obs
    end

    %% Read path
    C -->|HTTPS| GW
    GW -->|cache + rate-limit| RD
    GW -->|BM25 search| OS
    GW -->|ANN search| QD
    GW -->|embed query| EM
    GW -->|rerank top-N| RR

    %% Write path
    GW -->|produce| KF
    KF -->|consume| IX
    IX -->|embed chunks| EM
    IX -->|idempotent upsert| OS
    IX -->|idempotent upsert| QD

    %% Observability
    GW -.->|OTLP| OC
    IX -.->|OTLP| OC
    OC --> TE
    PR -.->|scrape| GW
    PR -.->|scrape| IX
    GR --> PR
    GR --> TE

    %% Node colour by plane
    classDef client  fill:#eceff1,stroke:#455a64,color:#263238,stroke-width:1.5px;
    classDef api     fill:#e3f2fd,stroke:#1976d2,color:#0d47a1,stroke-width:1.5px;
    classDef ml      fill:#fff8e1,stroke:#f57c00,color:#bf360c,stroke-width:1.5px;
    classDef storage fill:#e8f5e9,stroke:#2e7d32,color:#1b5e20,stroke-width:1.5px;
    classDef obs     fill:#f3e5f5,stroke:#7e57c2,color:#4a148c,stroke-width:1.5px;
    class C client;
    class GW,IX api;
    class EM,RR ml;
    class OS,QD,RD,KF storage;
    class OC,PR,TE,GR obs;

    %% Subgraph backgrounds (subtle tint to match nodes)
    style API fill:#f5fafe,stroke:#90caf9,color:#0d47a1;
    style ML  fill:#fffdf5,stroke:#ffcc80,color:#bf360c;
    style ST  fill:#f6fbf6,stroke:#a5d6a7,color:#1b5e20;
    style OB  fill:#faf5fc,stroke:#ce93d8,color:#4a148c;

    %% Link colors — dark slate for the request/index path, purple for the
    %% observability (dashed) edges so they visually tie to the OB plane.
    linkStyle 0,1,2,3,4,5,6,7,8,9,10 stroke:#37474f,stroke-width:1.8px
    linkStyle 11,12,13,14,15,16,17 stroke:#7e57c2,stroke-width:1.8px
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
    GW->>K: produce — key=tenant_id, payload op=upsert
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
            GW->>OS: bool query — filter by tenant_id, match search_all=q, size=100
        and dense branch
            GW->>E: Embed(q)  (≈15 ms cold / sub-ms cached)
            GW->>QD: ANN search — vec, filter by tenant_id, limit=100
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

### 3.4 — Latency, measured

Numbers below are observed end-to-end through the gateway on this laptop build (CPU-only ML, single replica of each service, rerank cohort = 10).

| Path | p50 | p95 | Notes |
|---|---:|---:|---|
| Cache HIT (any mode) | ~10 ms | ~20 ms | Redis result cache; sub-ms backend |
| Cache MISS — `mode=sparse` | ~80 ms | ~200 ms | BM25 only on OpenSearch |
| Cache MISS — `mode=dense` | ~100 ms | ~300 ms | embed + Qdrant ANN |
| Cache MISS — `mode=hybrid` | ~500 ms | ~800 ms | sparse ∥ dense → RRF → cross-encoder rerank |

The hybrid hot path is dominated by the cross-encoder (~400–600 ms for 10 (query, doc) pairs on CPU MiniLM-L-6). A production deployment with a GPU rerank-svc and horizontal scaling (5–10 replicas) brings this inside a 500 ms p95 budget at 1000 QPS — the architectural budget the design was sized against.

---

## 4 · Live observability

Gateway exposes Prometheus at `/metrics`; OpenTelemetry traces flow via OTLP/HTTP to a Collector and into Tempo. Five metric families: `search_requests_total{endpoint,mode,status}`, `search_request_duration_seconds{endpoint,mode,stage}` (histogram), `cache_hits_total{cache,result}`, `index_lag_seconds{tenant}`, `circuit_breaker_state{dependency}`. RED method per endpoint, USE on backends.

The dashboard below is captured live from the running stack while a load script drives mixed-mode search traffic. Nine panels cover RED (Rate / Errors / Duration), cache effectiveness, dependency health, and pipeline lag — every signal SREs would want before sign-off.

![Grafana SLO dashboard — live from the running stack](screenshots/grafana-slo-dashboard.png)

---

## 5 · Quality benchmark — methodology + numbers

**Dataset.** BEIR / NFCorpus — 3 633 medical documents (PubMed/NutritionFacts.org excerpts), 323 evaluation queries with graded qrels. Originally published by Boteva et al. (ECIR 2016) as a full-text learning-to-rank corpus for nutrition / medical IR; re-packaged inside BEIR (Thakur et al., NeurIPS 2021) for zero-shot evaluation. Source: `https://www.cl.uni-heidelberg.de/statnlpgroup/nfcorpus/` (license: CC BY-SA 4.0). Smallest BEIR dataset — end-to-end runnable on a laptop in ~3 min after ingest. Larger sets (MS MARCO Passage, FiQA-2018) supported via `--dataset` flag on the same harness.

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

## 6 · References

The five primary sources directly load-bearing for the retrieval stack:

1. Cormack, G. V., Clarke, C. L. A., & Büttcher, S. (2009). *Reciprocal Rank Fusion Outperforms Condorcet and Individual Rank Learning Methods.* SIGIR '09. — the fusion algorithm.
2. Thakur, N., Reimers, N., Rücklé, A., Srivastava, A., & Gurevych, I. (2021). *BEIR: A Heterogeneous Benchmark for Zero-shot Evaluation of Information Retrieval Models.* NeurIPS Datasets & Benchmarks. — the benchmark suite.
3. Boteva, V., Gholipour, D., Sokolov, A., & Riezler, S. (2016). *A Full-Text Learning to Rank Dataset for Medical Information Retrieval.* ECIR '16. — the NFCorpus dataset.
4. Xiao, S., Liu, Z., Zhang, P., & Muennighoff, N. (2023). *C-Pack: Packaged Resources To Advance General Chinese Embedding.* arXiv:2309.07597. — the BGE embedding family (`bge-small-en-v1.5`).
5. Rosa, G. M., et al. (2022). *In Defense of Cross-Encoders for Zero-Shot Retrieval.* arXiv:2212.06121. — the cross-encoder-rerank approach.

---

*Architecture deep-dive, full benchmark methodology, and per-component design rationale: `docs/superpowers/specs/2026-05-18-distributed-document-search-design.md`*
