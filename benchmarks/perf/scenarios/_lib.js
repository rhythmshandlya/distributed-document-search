import http from 'k6/http';

export const GATEWAY = __ENV.GATEWAY || 'http://localhost:8080';
export const TOKEN   = __ENV.BENCH_TOKEN;
if (!TOKEN) {
  throw new Error('BENCH_TOKEN env var required (run: TOKEN=$(./scripts/mint-test-jwt.sh acme) BENCH_TOKEN="$TOKEN" k6 run ...)');
}

import queries from './queries.json';

// Zipfian-ish skew: top ~10% of queries pulled ~60% of the time.
// Implemented as: with probability 0.6 pick from first 5; else uniform.
export function pickZipfQuery() {
  if (Math.random() < 0.6) return queries[Math.floor(Math.random() * Math.min(5, queries.length))];
  return queries[Math.floor(Math.random() * queries.length)];
}

export function pickUniqueQuery(prefix) {
  // Append a random salt so the gateway cache cannot hit
  return queries[Math.floor(Math.random() * queries.length)] + ' ' + prefix + '-' + Math.floor(Math.random() * 1000000);
}

export function searchURL(q, opts = {}) {
  const params = new URLSearchParams({
    q: q,
    top_k: String(opts.top_k || 10),
    mode: opts.mode || 'hybrid',
  });
  return `${GATEWAY}/api/v1/search?${params.toString()}`;
}

export function authedGet(url) {
  return http.get(url, { headers: { Authorization: `Bearer ${TOKEN}` }, tags: { stage: 'total' } });
}

export function postDoc(payload) {
  return http.post(
    `${GATEWAY}/api/v1/documents`,
    JSON.stringify(payload),
    {
      headers: { Authorization: `Bearer ${TOKEN}`, 'Content-Type': 'application/json' },
      tags: { stage: 'index' },
    },
  );
}
