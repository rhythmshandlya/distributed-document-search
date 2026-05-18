#!/usr/bin/env bash
set -euo pipefail

if ! command -v k6 > /dev/null 2>&1; then
  cat >&2 <<EOF
k6 is not installed. Install via:
  Windows : winget install k6 --source=winget   OR   scoop install k6
  macOS   : brew install k6
  Linux   : see https://k6.io/docs/get-started/installation/
EOF
  exit 127
fi

HERE="$(cd "$(dirname "$0")" && pwd)"
REPO="$(cd "$HERE/../.." && pwd)"

TOKEN="$("$REPO/scripts/mint-test-jwt.sh" acme)"
export BENCH_TOKEN="$TOKEN"
export GATEWAY="${GATEWAY:-http://localhost:8080}"

mkdir -p "$HERE/runs"

run_one() {
  local name="$1"
  local script="$HERE/scenarios/${name}.js"
  echo "==> Running $name"
  k6 run \
    --summary-export "$HERE/runs/${name}.summary.json" \
    "$script" 2>&1 | tee "$HERE/runs/${name}.log" || true
}

run_one search-sustained
run_one search-cold
run_one search-burst
run_one mixed-read-write

# Render results.md from the JSON summaries
python "$HERE/render_results.py" "$HERE/runs" > "$HERE/results.md"
echo "==> Wrote $HERE/results.md"
