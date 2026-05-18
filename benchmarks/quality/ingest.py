#!/usr/bin/env python3
"""
Usage: python ingest.py [--dataset nfcorpus] [--tenant acme] [--gateway http://localhost:8080]
Downloads the BEIR dataset and ingests all documents via POST /api/v1/documents.
Prints progress every 100 docs.
"""
import argparse, os, subprocess, sys, time, requests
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
    args = ap.parse_args()

    repo_root = Path(__file__).resolve().parents[2]
    data_root = repo_root / args.data_dir
    data_root.mkdir(parents=True, exist_ok=True)

    url = f"https://public.ukp.informatik.tu-darmstadt.de/thakur/BEIR/datasets/{args.dataset}.zip"
    data_path = util.download_and_unzip(url, str(data_root))
    corpus, _, _ = GenericDataLoader(data_folder=data_path).load(split="test")
    print(f"Loaded {len(corpus)} docs from {args.dataset}")

    token = mint_token(args.tenant, repo_root)
    headers = {"Authorization": f"Bearer {token}", "Content-Type": "application/json"}

    ok, fail = 0, 0
    t0 = time.time()
    for i, (doc_id, doc) in enumerate(corpus.items()):
        body = {
            "doc_id": doc_id,
            "title": doc.get("title", "") or "(untitled)",
            "body":  doc.get("text", "") or "(empty)",
        }
        try:
            r = requests.post(f"{args.gateway}/api/v1/documents", json=body, headers=headers, timeout=30)
            if r.status_code == 202:
                ok += 1
            else:
                fail += 1
                if fail <= 5:
                    print(f"FAIL {doc_id}: {r.status_code} {r.text[:200]}")
        except Exception as e:
            fail += 1
            if fail <= 5:
                print(f"EXC {doc_id}: {e}")
        if (i + 1) % 100 == 0:
            print(f"  {i+1}/{len(corpus)} accepted={ok} failed={fail} elapsed={time.time()-t0:.1f}s")
    print(f"DONE: {ok} accepted, {fail} failed in {time.time()-t0:.1f}s")
    print(f"Wait ~{max(60, int(ok * 0.3))}s for indexer to catch up before running benchmarks.")


if __name__ == "__main__":
    main()
