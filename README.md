# Distributed Document Search Service

A hybrid retrieval search service built for the Software Engineer technical assessment. Implements BM25 + dense vector + cross-encoder reranking with full production-grade harness.

**See `docs/superpowers/specs/2026-05-18-distributed-document-search-design.md` for the architecture spec.**

## Quickstart

```bash
make up      # start full stack
make test    # run unit tests
make bench-quality  # run quality benchmark (~2 min)
```

(Headline benchmark results will be populated by Phase 17.)
