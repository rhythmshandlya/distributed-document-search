#!/usr/bin/env python3
"""
Usage: python run.py [--dataset nfcorpus] [--modes hybrid,sparse,dense,rerank_off]
Runs every test query through /search for each mode; writes <dataset>.<mode>.trec files.
"""
import argparse, json, os, subprocess, time, requests
from pathlib import Path
from beir import util
from beir.datasets.data_loader import GenericDataLoader


def mint_token(tenant: str, repo_root: Path) -> str:
    env_tok = os.environ.get("BENCH_TOKEN")
    if env_tok:
        return env_tok.strip()
    for bash in (r"C:\Program Files\Git\bin\bash.exe", "/c/Program Files/Git/bin/bash.exe", "bash"):
        try:
            script = repo_root / "scripts" / "mint-test-jwt.sh"
            return subprocess.check_output([bash, str(script), tenant], stderr=subprocess.DEVNULL).decode().strip()
        except Exception:
            continue
    raise RuntimeError("Could not mint JWT. Set BENCH_TOKEN env var to a token from scripts/mint-test-jwt.sh")


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--dataset", default="nfcorpus")
    ap.add_argument("--tenant", default="acme")
    ap.add_argument("--gateway", default="http://localhost:8080")
    ap.add_argument("--data-dir", default="benchmarks/quality/data")
    ap.add_argument("--modes", default="hybrid,sparse,dense,rerank_off")
    ap.add_argument("--out", default="benchmarks/quality/runs")
    ap.add_argument("--top-k", type=int, default=100)
    args = ap.parse_args()

    repo_root = Path(__file__).resolve().parents[2]
    out_root = repo_root / args.out
    out_root.mkdir(parents=True, exist_ok=True)
    data_root = repo_root / args.data_dir

    url = f"https://public.ukp.informatik.tu-darmstadt.de/thakur/BEIR/datasets/{args.dataset}.zip"
    data_path = util.download_and_unzip(url, str(data_root))
    _, queries, _ = GenericDataLoader(data_folder=data_path).load(split="test")
    print(f"Loaded {len(queries)} queries from {args.dataset}")

    token = mint_token(args.tenant, repo_root)
    headers = {"Authorization": f"Bearer {token}"}

    for mode in args.modes.split(","):
        out_file = out_root / f"{args.dataset}.{mode}.trec"
        print(f"==> Mode {mode} -> {out_file}")
        t0 = time.time()
        with out_file.open("w") as f:
            ok, fail = 0, 0
            for qid, query in queries.items():
                try:
                    r = requests.get(
                        f"{args.gateway}/api/v1/search",
                        params={"q": query, "top_k": args.top_k, "mode": mode},
                        headers=headers,
                        timeout=30,
                    )
                    if r.status_code != 200:
                        fail += 1
                        if fail <= 3:
                            print(f"  FAIL qid={qid}: {r.status_code} {r.text[:120]}")
                        continue
                    ok += 1
                    for rank, hit in enumerate(r.json().get("results", []), start=1):
                        # Fall back to 1/rank if score is zero so pytrec_eval doesn't
                        # tie-rank everything (happens when rerank reports 0).
                        score = float(hit.get("score") or 0.0)
                        if score == 0.0:
                            score = 1.0 / float(rank)
                        f.write(f"{qid} Q0 {hit['doc_id']} {rank} {score:.6f} {mode}\n")
                except Exception as e:
                    fail += 1
                    if fail <= 3:
                        print(f"  EXC qid={qid}: {e}")
        print(f"  done {mode} in {time.time()-t0:.1f}s: ok={ok} fail={fail}")


if __name__ == "__main__":
    main()
