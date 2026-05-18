#!/usr/bin/env python3
"""Generate a compact 3-page Word submission from the architecture artifacts.

Layout (~3 pages on A4/Letter):
  Page 1: Title + summary + dataset + headline quality table + architecture diagram
  Page 2: Design decisions table + retrieval-path diagram + latency-measured table
  Page 3: Quality benchmark table + Grafana screenshot + 5 references

Run: python scripts/build-docx.py
Output: submission/SUBMISSION.docx
"""
from pathlib import Path
from docx import Document
from docx.shared import Pt, Inches, RGBColor
from docx.enum.text import WD_ALIGN_PARAGRAPH
from docx.enum.table import WD_ALIGN_VERTICAL
from docx.oxml.ns import qn
from docx.oxml import OxmlElement

REPO = Path(__file__).resolve().parents[1]
OUT = REPO / "submission" / "SUBMISSION.docx"
DIA = REPO / "submission" / "diagrams"
SHOTS = REPO / "submission" / "screenshots"


def set_margin(section, inches=0.7):
    section.top_margin = section.bottom_margin = Inches(inches)
    section.left_margin = section.right_margin = Inches(inches)


def add_heading(doc, text, level=1):
    h = doc.add_heading(text, level=level)
    for run in h.runs:
        run.font.color.rgb = RGBColor(0x0D, 0x47, 0xA1)
    return h


def add_para(doc, text, bold=False, italic=False, size=10, before=2, after=2):
    p = doc.add_paragraph()
    p.paragraph_format.space_before = Pt(before)
    p.paragraph_format.space_after = Pt(after)
    r = p.add_run(text)
    r.font.size = Pt(size)
    r.bold = bold
    r.italic = italic
    return p


def add_mixed_para(doc, parts, size=10, before=2, after=2):
    """parts is a list of (text, bold, italic, mono) tuples."""
    p = doc.add_paragraph()
    p.paragraph_format.space_before = Pt(before)
    p.paragraph_format.space_after = Pt(after)
    for text, bold, italic, mono in parts:
        r = p.add_run(text)
        r.font.size = Pt(size)
        r.bold = bold
        r.italic = italic
        if mono:
            r.font.name = "Consolas"
            r.font.size = Pt(size - 1)
    return p


def shade(cell, color_hex):
    tc_pr = cell._tc.get_or_add_tcPr()
    shd = OxmlElement("w:shd")
    shd.set(qn("w:val"), "clear")
    shd.set(qn("w:color"), "auto")
    shd.set(qn("w:fill"), color_hex)
    tc_pr.append(shd)


def add_table(doc, headers, rows, col_widths=None, header_fill="1976D2", header_color=(255, 255, 255), zebra=True):
    table = doc.add_table(rows=1 + len(rows), cols=len(headers))
    table.style = "Light Grid Accent 1"
    table.autofit = False
    if col_widths:
        for i, w in enumerate(col_widths):
            for row in table.rows:
                row.cells[i].width = Inches(w)
    # Header row
    for i, h in enumerate(headers):
        cell = table.rows[0].cells[i]
        cell.text = ""
        p = cell.paragraphs[0]
        run = p.add_run(h)
        run.bold = True
        run.font.size = Pt(9)
        run.font.color.rgb = RGBColor(*header_color)
        shade(cell, header_fill)
        cell.vertical_alignment = WD_ALIGN_VERTICAL.CENTER
    # Body rows
    for r_i, row in enumerate(rows):
        for c_i, val in enumerate(row):
            cell = table.rows[r_i + 1].cells[c_i]
            cell.text = ""
            p = cell.paragraphs[0]
            # bolded value support via prefix "**"
            text = val
            bold = False
            if isinstance(val, str) and val.startswith("**") and val.endswith("**"):
                text = val[2:-2]
                bold = True
            run = p.add_run(text)
            run.font.size = Pt(9)
            run.bold = bold
            cell.vertical_alignment = WD_ALIGN_VERTICAL.CENTER
            if zebra and r_i % 2 == 1:
                shade(cell, "F5F7FA")
    return table


def add_image(doc, path, width_in=6.5, caption=None):
    p = doc.add_paragraph()
    p.alignment = WD_ALIGN_PARAGRAPH.CENTER
    p.paragraph_format.space_before = Pt(4)
    p.paragraph_format.space_after = Pt(2)
    r = p.add_run()
    r.add_picture(str(path), width=Inches(width_in))
    if caption:
        cp = doc.add_paragraph()
        cp.alignment = WD_ALIGN_PARAGRAPH.CENTER
        cr = cp.add_run(caption)
        cr.italic = True
        cr.font.size = Pt(8)
        cr.font.color.rgb = RGBColor(0x55, 0x55, 0x55)


def add_page_break(doc):
    doc.add_page_break()


def main():
    doc = Document()
    set_margin(doc.sections[0], 0.6)
    # Base style
    style = doc.styles["Normal"]
    style.font.name = "Calibri"
    style.font.size = Pt(10)

    # ============== PAGE 1 ==============
    title = doc.add_heading("Distributed Document Search Service", level=0)
    for run in title.runs:
        run.font.color.rgb = RGBColor(0x0D, 0x47, 0xA1)
    sub = add_para(doc, "Submission — Software Engineer Technical Assessment", bold=True, size=10, after=4)

    add_para(
        doc,
        "A multi-tenant document search service that combines three retrieval signals: "
        "lexical recall (BM25 over OpenSearch), semantic recall (384-d dense ANN over "
        "Qdrant's filtered HNSW), and pairwise precision (MiniLM cross-encoder rerank). "
        "Sparse and dense run in parallel, are fused with Reciprocal Rank Fusion (k=60), "
        "and the top cohort is reranked.",
        size=10, after=4,
    )
    add_para(
        doc,
        "Around the core: JWT auth, per-tenant token-bucket rate limiting, Redis "
        "result/embedding/doc caching, idempotent dual-write indexing via Kafka, "
        "circuit breakers + bulkheads, graceful degradation surfaced through X-Degraded, "
        "and RED-method telemetry via OpenTelemetry → Prometheus / Tempo / Grafana.",
        size=10, after=6,
    )

    add_para(
        doc,
        "About the dataset.  BEIR / NFCorpus — a public medical-IR benchmark of 3 633 "
        "PubMed / NutritionFacts.org documents with 323 evaluation queries and human-graded "
        "relevance judgements (Boteva et al., ECIR 2016; re-packaged in BEIR, Thakur et al., "
        "NeurIPS 2021).",
        size=9, italic=True, after=6,
    )

    add_para(doc, "Headline quality — BEIR / NFCorpus · 323 queries · 3 633 docs · CPU only",
             bold=True, size=10, after=2)
    add_table(
        doc,
        headers=["Mode", "nDCG@10", "Recall@100"],
        rows=[
            ["BM25 (sparse)",      "0.3282", "0.2133"],
            ["Dense (BGE-small)",  "0.3291", "0.2445"],
            ["**Hybrid + Rerank**", "**0.3561**", "**0.2499**"],
            ["",                   "**+8.5% vs BM25**", "**+17.2% vs BM25**"],
        ],
        col_widths=[2.0, 1.5, 1.5],
    )

    add_para(doc, "Architecture — four planes, contractual cross-plane traffic (gRPC + HTTP + Kafka)",
             bold=True, size=10, before=8, after=2)
    add_image(doc, DIA / "architecture.png", width_in=6.8)

    add_page_break(doc)

    # ============== PAGE 2 ==============
    add_heading(doc, "Design decisions", level=1)
    add_table(
        doc,
        headers=["Choice", "Why"],
        rows=[
            ["Hybrid over BM25-only or dense-only",
             "BEIR shows hybrid winning on out-of-domain workloads (Thakur, NeurIPS 2021). BM25 misses paraphrases; dense misses exact tokens like error codes."],
            ["RRF over learned fusion",
             "Robust to score-scale differences without training data. k=60 is the canonical setting (Cormack et al., SIGIR 2009)."],
            ["Cross-encoder rerank after RRF",
             "Cross-encoder reads (q, doc) jointly — much more accurate but O(N·forward). RRF gives top-K, rerank reorders K. Bounded cost regardless of corpus size."],
            ["Split storage: OpenSearch + Qdrant",
             "Qdrant beats OpenSearch k-NN at equivalent recall on per-node QPS. is_tenant=true payload index builds per-tenant subgraphs — OpenSearch filters HNSW after the walk."],
            ["BGE-small over BGE-M3 or hosted",
             "33 M params, 384-d, 512-tok. M3 is 17× larger for marginal quality; hosted models add 50–100 ms network floor + per-call cost."],
            ["Pool tenancy",
             "One OS index, one Qdrant collection, every read/write tagged with tenant_id. Bridge model (per-large-tenant siloes) documented as the graduation criterion."],
        ],
        col_widths=[2.2, 4.4],
    )

    add_para(doc, "API contract — REST over JSON, RFC 9457 problem-detail errors, RS256 JWT bearer auth",
             bold=True, size=10, before=8, after=2)
    add_table(
        doc,
        headers=["Method · Path", "Purpose", "Status"],
        rows=[
            ["GET  /api/v1/healthz",          "Liveness probe (k8s)",            "200"],
            ["GET  /api/v1/readyz",           "Readiness (three-state w/ deps)", "200 / 503"],
            ["POST /api/v1/documents",        "Async upsert (Kafka-backed)",     "202"],
            ["GET  /api/v1/documents/{id}",   "Fetch by id",                     "200 / 404"],
            ["DEL  /api/v1/documents/{id}",   "Async soft-delete + tombstone",   "202"],
            ["GET  /api/v1/search",           "Hybrid search (mode, top_k, q)",  "200 / 400"],
        ],
        col_widths=[2.4, 3.0, 1.2],
    )

    add_para(doc, "Retrieval path — single GET /search request, errgroup-parallel branches",
             bold=True, size=10, before=8, after=2)
    add_image(doc, DIA / "retrieval.png", width_in=6.8)

    add_para(doc, "Latency, measured (laptop build, CPU-only ML, single replica, rerank cohort = 10)",
             bold=True, size=10, before=8, after=2)
    add_table(
        doc,
        headers=["Path", "p50", "p95", "Notes"],
        rows=[
            ["Cache HIT (any mode)",         "~10 ms", "~20 ms",  "Redis result cache"],
            ["Cache MISS — mode=sparse",     "~80 ms", "~200 ms", "BM25 only on OpenSearch"],
            ["Cache MISS — mode=dense",      "~100 ms","~300 ms", "embed + Qdrant ANN"],
            ["Cache MISS — mode=hybrid",     "**~500 ms**","**~800 ms**", "sparse ∥ dense → RRF → cross-encoder rerank"],
        ],
        col_widths=[2.3, 0.8, 0.9, 2.6],
    )

    add_page_break(doc)

    # ============== PAGE 3 ==============
    add_heading(doc, "Quality benchmark — methodology", level=1)
    add_para(
        doc,
        "Harness in benchmarks/quality/. ingest.py POSTs every document through the live "
        "/api/v1/documents endpoint (exercising the full async write path). run.py drives the "
        "323 test queries through /api/v1/search across four modes — hybrid, sparse, dense, "
        "rerank_off — writing TREC-format files. eval.py runs pytrec_eval (Python binding for "
        "NIST trec_eval, the canonical IR evaluator) against the dataset's qrels.test.tsv.",
        size=9, after=4,
    )
    add_para(
        doc,
        "Reading the headline numbers on page 1: hybrid wins every metric. +8.5% nDCG@10 over "
        "BM25 is consistent with published BEIR baselines (Thakur et al., 2021). "
        "NFCorpus's medical jargon naturally favors lexical, so even hybrid stays close to BM25 — "
        "on MS-MARCO the spread is much wider.",
        size=9, after=8,
    )

    add_heading(doc, "Live observability", level=1)
    add_para(
        doc,
        "Gateway exposes Prometheus at /metrics; OpenTelemetry traces flow via OTLP/HTTP to a "
        "Collector and into Tempo. Five metric families: search_requests_total, "
        "search_request_duration_seconds (histogram), cache_hits_total, index_lag_seconds, "
        "circuit_breaker_state.",
        size=9, after=4,
    )
    add_image(doc, SHOTS / "grafana-slo-dashboard.png", width_in=6.8,
              caption="Grafana SLO dashboard — live captures from the running stack under load")

    add_heading(doc, "References", level=1)
    refs = [
        "Cormack, Clarke & Büttcher (2009). Reciprocal Rank Fusion Outperforms Condorcet and Individual Rank Learning Methods. SIGIR '09. — the fusion algorithm.",
        "Thakur, Reimers, Rücklé, Srivastava & Gurevych (2021). BEIR: A Heterogeneous Benchmark for Zero-shot Evaluation of Information Retrieval Models. NeurIPS Datasets & Benchmarks. — the benchmark suite.",
        "Boteva, Gholipour, Sokolov & Riezler (2016). A Full-Text Learning to Rank Dataset for Medical Information Retrieval. ECIR '16. — the NFCorpus dataset.",
        "Xiao, Liu, Zhang & Muennighoff (2023). C-Pack: Packaged Resources To Advance General Chinese Embedding. arXiv:2309.07597. — BGE family (bge-small-en-v1.5).",
        "Rosa et al. (2022). In Defense of Cross-Encoders for Zero-Shot Retrieval. arXiv:2212.06121. — the cross-encoder-rerank approach.",
    ]
    for i, ref in enumerate(refs, 1):
        p = doc.add_paragraph()
        p.paragraph_format.space_before = Pt(0)
        p.paragraph_format.space_after = Pt(1)
        p.paragraph_format.left_indent = Inches(0.2)
        r1 = p.add_run(f"{i}.  ")
        r1.bold = True
        r1.font.size = Pt(9)
        r2 = p.add_run(ref)
        r2.font.size = Pt(9)

    doc.save(OUT)
    print(f"wrote {OUT} ({OUT.stat().st_size // 1024} KB)")


if __name__ == "__main__":
    main()
