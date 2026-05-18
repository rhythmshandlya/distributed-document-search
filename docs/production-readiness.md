# Production Readiness

Condensed companion to §7 of the full spec. Read [`superpowers/specs/2026-05-18-distributed-document-search-design.md`](superpowers/specs/2026-05-18-distributed-document-search-design.md) for the long-form rationale and references.

## 1. Scalability — bottleneck order at 100×

100× the assignment scale = **1B docs / 100k QPS**. The bottlenecks, in the order they bite:

| # | Bottleneck | Symptom | Lever |
|---|---|---|---|
| 1 | OpenSearch shard count + JVM heap | Cluster red, OOMKilled | ILM time-rolled indices, hot/warm/cold tiers, per-tenant `_routing` |
| 2 | Qdrant memory (HNSW in RAM) | RES creep, swap | Scalar quantization (4×) → product quantization (16-32×) → on-disk HNSW with mmap |
| 3 | Embed service CPU | Latency tail | Batching + ONNX Runtime + INT8 quantization (4-8× throughput); GPU only for the **indexer** pool, never query-path (GPU cold-start incompatible with 500ms SLO) |
| 4 | Rerank service CPU | Latency tail | Same as embed + reduce rerank cohort 50 → 25 |
| 5 | Redis throughput | Connection saturation | Redis Cluster sharded by `tenant_id`; pipelining |
| 6 | Kafka throughput | Consumer lag rising | Partition count ≈ 3× peak QPS / per-partition throughput; scale indexer consumer group |
| 7 | Gateway CPU | — | Stateless; add pods |

**Indexing capacity math**: per-doc work ≈ embed (15ms) + parallel dual-write (50ms) ≈ **65ms per worker**, so one worker sustains ~15 docs/sec. Target 1000 docs/sec sustained → ~70 workers minimum + 30% catch-up headroom = ~90. This drives the indexing-freshness SLO of p95 lag < 2s.

## 2. Resilience patterns

Every external dependency is wrapped, bounded, and degradable.

- **Circuit breakers** (`sony/gobreaker`) around every external call — open on failure-rate threshold, half-open probe before close. Implemented and active in the gateway today.
- **Bulkheads** via separate connection pools per dependency — one slow dependency cannot exhaust connections that a healthy dependency needs.
- **Hedged requests** to Qdrant after p95-equivalent delay (Dean & Barroso, *The Tail at Scale*, CACM 2013) — fires a second request when the first crosses the p95 threshold; cuts p99 by 30-50% at the cost of a small extra-call rate (~5%).
- **Exponential backoff with full jitter** (Marc Brooker, AWS Architecture blog, 2015) — avoids synchronized retry storms after partial recovery.
- **Adaptive concurrency limits** (Netflix AIMD, derived from Little's Law) — no manual per-environment tuning; the limiter discovers the working concurrency from observed latency.
- **Retry budget**: cap retries at 10% of base request rate per dependency, enforced as a circuit-breaker-adjacent counter.

**Graceful degradation cascade** is explicit, not implicit. Every failure mode has a defined behavior and a response header:

| Failure | Behavior | Response header |
|---|---|---|
| Redis cache down | Skip cache, hit backends directly | `X-Degraded: cache-down` |
| embed-service down/timeout | BM25-only; rerank still runs on BM25 top-K | `X-Degraded: no-semantic` |
| Qdrant down/timeout | BM25-only | `X-Degraded: no-semantic` |
| OpenSearch down | Dense + rerank only | `X-Degraded: no-lexical` |
| rerank-service down | RRF-fused, no final rerank | `X-Degraded: no-rerank` |
| All three retrieval backends down | 503 | n/a |
| Kafka down (indexing only) | POST 503; search unaffected | n/a |

## 3. Security

**AuthN**: JWT signed RS256 (asymmetric), JWKS endpoint with `kid` rotation, short TTL (15min) + refresh. Token introspection for high-value ops (DELETE) as defense against stolen tokens.

**AuthZ**: policy-as-code via Cedar or OPA; RBAC + ABAC hybrid; every endpoint declares its permission; missing declarations fail closed at build time via static check.

**Multi-tenant isolation — four layers**:

| Layer | Check |
|---|---|
| Gateway middleware | JWT `tenant_id` extracted, asserted vs URL/query |
| Repository layer | Filter clause on every OpenSearch and Qdrant call |
| Response layer | Post-fetch assertion: `_source.tenant_id == ctx.tenant_id` |
| Audit | Cross-tenant attempts logged WARN with dashboard alerting |

**Encryption**: encrypted volumes at rest with KMS-managed per-tenant DEKs for regulated tenants; mTLS between every internal service (cert-manager + SPIRE workload identities, Linkerd sidecars); TLS 1.3 + HSTS externally.

**Adversarial input ceilings**: max query 4KB, max embedding input 512 tokens (model cap), max wildcard expansions 128, max boolean depth 10, max `top_k` 100.

**Per-tenant rate limiting**: token bucket implemented via a single-round-trip Redis Lua script (Stripe pattern). Defaults: search 100 req/s burst, 50 req/s refill; writes 1000 docs/s burst, 500 docs/s refill; bulk index counts as N tokens.

**OWASP API Top 10 — short mapping**:

| OWASP | Mitigation |
|---|---|
| API1 Broken Object Level Auth | Tenant filter + post-fetch assertion |
| API2 Broken Authentication | JWT with JWKS rotation; mTLS service-to-service |
| API3 Broken Property Auth | Field allow-list serializers; deny extras |
| API4 Unrestricted Consumption | Per-tenant rate limits, request size limits, query complexity ceiling |
| API5 Broken Function Auth | Cedar/OPA per-endpoint declarations, static check |
| API6 Sensitive Business Flows | Bulk endpoints rate-limited stricter than single-doc |
| API7 SSRF | No URL-following from user input |
| API8 Misconfiguration | Distroless, read-only rootfs, no privilege escalation |
| API9 Inventory | OpenAPI source of truth; CI fails on drift |
| API10 Unsafe 3rd-Party APIs | mTLS to ML services; response schema validation |

## 4. Observability — SLO-driven

**Three SLOs**:

| SLO | Target | Window |
|---|---|---|
| Search availability | 99.95% | 30-day rolling |
| Search latency | p95 < 500ms, p99 < 1.5s | 30-day rolling |
| Indexing freshness | p95 lag < 2s, p99 < 10s | 30-day rolling |

**Three pillars**:

- **Metrics** (Prometheus): RED (Rate, Errors, Duration) per endpoint per tenant; cardinality controlled (top-100 tenants + `_other`).
- **Logs** (Loki, structured JSON): every line carries `trace_id`, `tenant_id`, `request_id`.
- **Traces** (OpenTelemetry → Tempo): 1% baseline sampling + 100% errors + 100% slow (>1s) via tail-based sampling at the collector.

**Multi-window multi-burn-rate alerting** (Google SRE Workbook, Ch. 5): fast burn (14.4× over 1h) pages immediately; slow burn (6× over 6h) opens a ticket. Avoids both alert fatigue and slow-leak blindness.

**Error budget policy**: 50% burned → feature freeze on the affected service; 75% → rollback recent changes; 100% → reliability-only work until the next window.

## 5. Operations

**Deployment**:

- **GitOps via Argo CD** — every change is a merged PR; the cluster state is a function of the repo, period. No `kubectl apply` from laptops.
- **Helm charts per service**, versioned alongside service code.
- **Progressive delivery via Argo Rollouts**: 5% → 25% → 50% → 100% canary, with auto-rollback on SLO burn.
- **Blue-green for stateful changes** (OpenSearch schema migrations, Qdrant collection schema): re-index into new index → alias swap atomically → drop old. Never a flag day.

**Migrations**: backward-compatible always — Add field → deploy readers → backfill → deploy writers using it → remove old. Each step is independently revertable.

**Capacity planning**: monthly review, 90-day forecast, pre-provision before 70% utilization on any of the §1 bottlenecks.

**Cost discipline**: Spot/Preemptible for indexer + ML services (interrupt-tolerant via Kafka idempotency); reserved capacity for stateful backends (OpenSearch, Qdrant, Redis, Kafka); on-demand for gateway burst.

## 6. Backup + disaster recovery

| Layer | Snapshot cadence | Cross-region | RTO | RPO |
|---|---|---|---|---|
| OpenSearch | Hourly via SLM → S3 | yes (async) | 30 min | 1 h |
| Qdrant | Hourly snapshot API → S3 | yes | 30 min | 1 h |
| Kafka | MirrorMaker 2 to second region | yes | continuous | seconds |
| Redis | n/a (cache; rebuilt from cold) | n/a | 0 | n/a |

**DR runbook tested quarterly. Untested backups are not backups.** Region failover and full corpus re-index are both rehearsed game-day exercises, not paper procedures.

**Multi-AZ baseline** is the prototype's deployment target: OpenSearch with zone-awareness (3 master + spread data nodes); Qdrant rf=3 with write majority; Redis Sentinel/Cluster across AZs; Kafka rf=3, `min.insync.replicas=2`. Single-AZ loss → degraded performance, not downtime.

## 7. SLA — 99.95% requires multi-region

The 99.95% target = 21.6 minutes/month error budget. Single-region multi-AZ on any major cloud realistically delivers **~99.9%** after accounting for region-wide outages — every major AWS region has seen a multi-hour incident in the last five years, each of which burns a 99.95% monthly budget in one event.

**Honest claim ladder**:

| Tier | Deployment | Realistic ceiling |
|---|---|---|
| Multi-AZ single-region (prototype baseline) | 3 AZs, spread topology | ~99.9% |
| Active-passive multi-region (standard SLA tier) | Async replication, DNS failover, RTO ~5min | ~99.95% |
| Active-active multi-region (enterprise tier) | Geo-routed, MirrorMaker 2 cross-region | ~99.95-99.99% |
| 99.99% target | Custom failure detectors, sub-second failover, dedicated SRE rotation | — |

The prototype ships the multi-AZ baseline that is the prerequisite for the multi-region tier; §11.5 of the spec details the active-active path. We design *toward* 99.99% and ship the honest 99.95%-capable architecture.

**Guardrails** that buy a meaningful share of the budget back: no deploys outside business hours without override; no Friday-afternoon deploys; two-person rule on production-impacting changes; quarterly game days that exercise the DR runbook end-to-end.
