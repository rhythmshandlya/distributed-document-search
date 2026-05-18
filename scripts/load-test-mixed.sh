#!/usr/bin/env bash
# load-test-mixed.sh — drives traffic with ~30% cache-hit ratio.
#
# Each request flips a coin: 30% chance of using a popular query (cache hit
# after the first round), 70% chance of generating a fresh unique query
# (cache miss → full hybrid + rerank path).
#
# Usage: bash scripts/load-test-mixed.sh [DURATION_SECONDS] [PARALLEL_WORKERS]

DUR=${1:-300}
PAR=${2:-2}
TOKEN=${BENCH_TOKEN:-$(cat /tmp/dss_token)}
HOST=${HOST:-http://localhost:8080}

POPULAR=("cancer" "diabetes" "obesity" "vitamin d" "cholesterol")
UNIQUE_WORDS=("renal" "hepatic" "pulmonary" "cardiac" "neural" "metabolic" \
              "vascular" "endocrine" "lymphatic" "respiratory" "digestive" \
              "immune" "inflammatory" "oxidative" "mitochondrial")
MODES=("hybrid" "sparse" "dense" "rerank_off")

worker() {
  local id=$1 end=$(( $(date +%s) + DUR )) i=$id
  while [ "$(date +%s)" -lt "$end" ]; do
    local m="${MODES[$(( i % ${#MODES[@]} ))]}"
    local q
    # 30% popular (cache hit after first cycle), 70% unique (miss)
    if [ $((RANDOM % 10)) -lt 3 ]; then
      q="${POPULAR[$(( RANDOM % ${#POPULAR[@]} ))]}"
    else
      local w1="${UNIQUE_WORDS[$(( RANDOM % ${#UNIQUE_WORDS[@]} ))]}"
      local w2="${UNIQUE_WORDS[$(( RANDOM % ${#UNIQUE_WORDS[@]} ))]}"
      q="${w1}_${w2}_${i}_${RANDOM}"
    fi
    curl -s -o /dev/null \
      "${HOST}/api/v1/search?q=${q}&mode=${m}&top_k=10" \
      -H "Authorization: Bearer $TOKEN"
    i=$(( i + 1 ))
  done
}

echo "load-test-mixed: ${DUR}s × ${PAR} workers, target cache-hit ~30%"
for w in $(seq 1 "$PAR"); do worker "$w" & done
wait
echo "done"
