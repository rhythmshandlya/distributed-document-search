#!/usr/bin/env python3
"""load-test.py — mixed-mode search load with SLO summary.

Usage:
    python scripts/load-test.py [--duration SECONDS] [--workers N] [--host URL] [--tenant ID]

Defaults: 120s, 4 workers, http://localhost:8080, tenant=acme.

Outputs sorted-percentile p50/p95/p99, error rate, mode breakdown, cache hit rate,
and degradation counts. Numbers are computed from real samples (no histogram
interpolation), so they reflect actual user-observed latency.

Requires: Python 3.10+, requests, scripts/mint-test-jwt.sh on PATH (or BENCH_TOKEN env var).
"""
import argparse
import bisect
import os
import subprocess
import sys
import threading
import time
from collections import Counter
from pathlib import Path

try:
    import requests
except ImportError:
    sys.exit("requests not installed — `pip install requests`")

QUERIES = [
    "cancer", "diabetes", "heart disease", "obesity", "vitamin d",
    "cholesterol", "blood pressure", "antioxidants", "inflammation",
    "metabolic syndrome", "stroke risk", "low carb diet", "cardiovascular",
    "fatty acids", "glucose", "statins", "omega 3", "fiber intake",
]
MODES = ["hybrid", "sparse", "dense", "rerank_off"]


def mint_token(tenant: str) -> str:
    if tok := os.environ.get("BENCH_TOKEN"):
        return tok.strip()
    repo_root = Path(__file__).resolve().parents[1]
    script = repo_root / "scripts" / "mint-test-jwt.sh"
    for bash in (r"C:\Program Files\Git\bin\bash.exe", "/c/Program Files/Git/bin/bash.exe", "bash"):
        try:
            out = subprocess.check_output([bash, str(script), tenant], stderr=subprocess.DEVNULL, timeout=10)
            return out.decode().strip()
        except Exception:
            continue
    sys.exit("could not mint JWT — set BENCH_TOKEN env var")


def worker(args, token, results, lock, stop_at):
    sess = requests.Session()
    sess.headers["Authorization"] = f"Bearer {token}"
    i = 0
    while time.time() < stop_at:
        q = QUERIES[i % len(QUERIES)]
        m = MODES[i % len(MODES)]
        url = f"{args.host}/api/v1/search"
        params = {"q": q, "mode": m, "top_k": 10}
        t0 = time.perf_counter()
        try:
            r = sess.get(url, params=params, timeout=10)
            elapsed_ms = (time.perf_counter() - t0) * 1000
            status = r.status_code
            cache = r.headers.get("X-Cache", "")
            deg = r.headers.get("X-Degraded", "")
        except Exception as e:
            elapsed_ms = (time.perf_counter() - t0) * 1000
            status, cache, deg = 0, "", f"exception:{type(e).__name__}"
        with lock:
            results.append((status, elapsed_ms, m, cache, deg))
        i += 1


def pct(sorted_vals, q):
    if not sorted_vals:
        return 0.0
    idx = max(0, min(len(sorted_vals) - 1, int(q * len(sorted_vals))))
    return sorted_vals[idx]


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--duration", type=int, default=120, help="seconds")
    ap.add_argument("--workers", type=int, default=4)
    ap.add_argument("--host", default="http://localhost:8080")
    ap.add_argument("--tenant", default="acme")
    args = ap.parse_args()

    token = mint_token(args.tenant)
    print(f"load-test.py: {args.duration}s × {args.workers} workers — {args.host}")

    results = []
    lock = threading.Lock()
    stop_at = time.time() + args.duration
    threads = [
        threading.Thread(target=worker, args=(args, token, results, lock, stop_at), daemon=True)
        for _ in range(args.workers)
    ]
    t0 = time.time()
    for t in threads:
        t.start()
    for t in threads:
        t.join(timeout=args.duration + 30)
    elapsed = time.time() - t0

    if not results:
        sys.exit("no samples collected")

    ok = [(lat, mode, cache, deg) for status, lat, mode, cache, deg in results if status == 200]
    err = len(results) - len(ok)
    latencies = sorted(lat for lat, *_ in ok)

    print("\n" + "=" * 30 + " SLO summary " + "=" * 30)
    print(f"duration:       {elapsed:.0f}s")
    print(f"total reqs:     {len(results)}")
    print(f"errors:         {err} ({err / max(1, len(results)) * 100:.2f}%)")
    print(f"rps:            {len(results) / max(0.001, elapsed):.1f}")
    if latencies:
        print(f"p50 latency:    {pct(latencies, 0.50):.0f} ms")
        print(f"p95 latency:    {pct(latencies, 0.95):.0f} ms")
        print(f"p99 latency:    {pct(latencies, 0.99):.0f} ms")
        print(f"max latency:    {latencies[-1]:.0f} ms")
    cache_counts = Counter(c for _, _, c, _ in ok)
    print(f"cache:          hits={cache_counts.get('HIT', 0)} misses={cache_counts.get('MISS', 0)}")
    mode_counts = Counter(m for _, m, _, _ in ok)
    print("mode breakdown:")
    for m in MODES:
        print(f"  {m:<10}  {mode_counts.get(m, 0)}")
    deg_counts = Counter(d for *_, d in ok if d)
    if deg_counts:
        print("degradations:")
        for d, n in deg_counts.most_common():
            print(f"  {d:<30}  {n}")


if __name__ == "__main__":
    main()
