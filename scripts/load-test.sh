#!/usr/bin/env bash
# load-test.sh — drive sustained mixed-mode search traffic and print SLO summary.
#
# Usage:
#   bash scripts/load-test.sh [DURATION_SECONDS] [PARALLEL_WORKERS]
#
# Defaults: 120 seconds, 8 workers (~30-60 req/s on a laptop, depends on backend).
#
# Output:
#   - one line per worker tick (suppressed; use -v to verbose)
#   - final summary: count, p50/p95/p99 (from curl total time), error rate, mode breakdown
#
# Requires:
#   - gateway running on http://localhost:8080
#   - scripts/mint-test-jwt.sh present (auto-minted; or supply BENCH_TOKEN env var)
#   - curl, awk, sort, bash 4+

DUR=${1:-120}
PAR=${2:-8}
TENANT=${TENANT:-acme}
HOST=${HOST:-http://localhost:8080}
OUT=$(mktemp -t load-test-XXXXXX.csv)
echo "ts,worker,mode,query,status,total_seconds,latency_total_ms,cache,degraded" > "$OUT"

# --- token ---
if [ -n "${BENCH_TOKEN:-}" ]; then
  TOKEN="$BENCH_TOKEN"
else
  TOKEN=$(bash "$(dirname "$0")/mint-test-jwt.sh" "$TENANT" 2>/dev/null | tr -d '\r\n')
fi
[ -z "$TOKEN" ] && { echo "ERROR: could not mint JWT" >&2; exit 1; }

# --- corpus ---
QUERIES=(
  "cancer" "diabetes" "heart disease" "obesity" "vitamin d"
  "cholesterol" "blood pressure" "antioxidants" "inflammation"
  "metabolic syndrome" "stroke risk" "low carb diet" "cardiovascular"
  "fatty acids" "glucose" "statins" "omega 3" "fiber intake"
)
MODES=("hybrid" "sparse" "dense" "rerank_off")

worker() {
  local id=$1 end=$(( $(date +%s) + DUR )) i=$id
  while [ "$(date +%s)" -lt "$end" ]; do
    local q="${QUERIES[$(( i % ${#QUERIES[@]} ))]}"
    local m="${MODES[$(( i % ${#MODES[@]} ))]}"
    local hdrs=$(mktemp)
    local code=$(curl -s -o /dev/null -D "$hdrs" -w "%{http_code} %{time_total}" \
      "${HOST}/api/v1/search?q=$(echo "$q" | sed 's/ /%20/g')&mode=${m}&top_k=10" \
      -H "Authorization: Bearer $TOKEN")
    local status=$(echo "$code" | awk '{print $1}')
    local t=$(echo "$code" | awk '{print $2}')
    local lat=$(grep -i "X-Latency-Total-Ms" "$hdrs" | awk '{print $2}' | tr -d '\r')
    local cache=$(grep -i "X-Cache:" "$hdrs" | awk '{print $2}' | tr -d '\r')
    local deg=$(grep -i "X-Degraded:" "$hdrs" | awk '{print $2}' | tr -d '\r')
    printf "%s,%d,%s,%q,%s,%s,%s,%s,%s\n" "$(date +%s)" "$id" "$m" "$q" "$status" "$t" "${lat:-}" "${cache:-}" "${deg:-}" >> "$OUT"
    rm -f "$hdrs"
    i=$(( i + 1 ))
  done
}

echo "load-test: ${DUR}s, ${PAR} workers, host=$HOST, tenant=$TENANT" >&2
START=$(date +%s)
for w in $(seq 1 "$PAR"); do worker "$w" & done
wait
ELAPSED=$(( $(date +%s) - START ))

echo
echo "==================== SLO summary ===================="
awk -F',' -v elapsed="$ELAPSED" '
  NR==1 {next}
  {
    total++
    if ($5 != "200") err++
    if ($5 == "200") {
      times[total_ok++] = $6 * 1000
      modes[$3]++
      if ($8 ~ /HIT/i) hits++
      if ($8 ~ /MISS/i) misses++
      if ($9 != "" && $9 != "\"\"") deg[$9]++
    }
  }
  END {
    n = total_ok
    if (n == 0) { print "no successful samples"; exit }
    # sort
    asort(times)
    p50 = times[int(n*0.50)]; if (p50 == 0) p50 = times[1]
    p95 = times[int(n*0.95)]; if (p95 == 0) p95 = times[n]
    p99 = times[int(n*0.99)]; if (p99 == 0) p99 = times[n]
    printf "duration:       %ds\n", elapsed
    printf "total reqs:     %d\n", total
    printf "errors:         %d (%.2f%%)\n", err+0, (err+0)*100.0/total
    printf "rps:            %.1f\n", total/elapsed
    printf "p50 latency:    %.0f ms\n", p50
    printf "p95 latency:    %.0f ms\n", p95
    printf "p99 latency:    %.0f ms\n", p99
    print  "cache:          hits=" hits+0 " misses=" misses+0
    print  "mode breakdown:"
    for (m in modes) printf "  %-10s %d\n", m, modes[m]
    if (length(deg) > 0) {
      print "degradations:"
      for (d in deg) printf "  %-30s %d\n", d, deg[d]
    }
  }
' "$OUT"
echo "raw samples: $OUT"
