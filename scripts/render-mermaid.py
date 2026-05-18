#!/usr/bin/env python3
"""Extract every ```mermaid ... ``` block in submission/SUBMISSION.md and render
each to a PNG via the mmdc (mermaid-cli) tool. Output: submission/diagrams/*.png
"""
import re
import subprocess
import sys
from pathlib import Path

REPO = Path(__file__).resolve().parents[1]
MD = REPO / "submission" / "SUBMISSION.md"
OUT = REPO / "submission" / "diagrams"
OUT.mkdir(parents=True, exist_ok=True)

LABELS = ["architecture", "chunker", "indexing", "retrieval"]


def main():
    md = MD.read_text(encoding="utf-8")
    blocks = re.findall(r"```mermaid\n(.*?)```", md, re.DOTALL)
    print(f"found {len(blocks)} mermaid blocks")
    if len(blocks) != len(LABELS):
        print(f"  warning: expected {len(LABELS)} blocks, got {len(blocks)}")

    for i, src in enumerate(blocks):
        label = LABELS[i] if i < len(LABELS) else f"diagram{i+1}"
        mmd = OUT / f"{label}.mmd"
        png = OUT / f"{label}.png"
        mmd.write_text(src, encoding="utf-8")
        cmd = (
            f'mmdc -i "{mmd}" -o "{png}" -b white -w 1800 -H 1200 --scale 2'
        )
        print(f"  rendering {label} -> {png.name}")
        proc = subprocess.run(cmd, capture_output=True, text=True, shell=True)
        if proc.returncode != 0:
            print(f"    ERROR: mmdc returned {proc.returncode}")
            print(proc.stderr[:400])
            sys.exit(1)
    print(f"\ndone: {OUT}")


if __name__ == "__main__":
    main()
