import { check } from 'k6';
import { pickZipfQuery, searchURL, authedGet } from './_lib.js';

export const options = {
  scenarios: {
    sustained: {
      executor: 'constant-arrival-rate',
      rate: parseInt(__ENV.RATE || '100', 10),     // override with RATE env; default 100/s for laptop sanity
      timeUnit: '1s',
      duration: __ENV.DURATION || '2m',
      preAllocatedVUs: 50,
      maxVUs: 200,
    },
  },
  thresholds: {
    'http_req_duration{stage:total}': ['p(95)<500', 'p(99)<1500'],
    'http_req_failed': ['rate<0.01'],
  },
};

export default function () {
  const q = pickZipfQuery();
  const res = authedGet(searchURL(q, { top_k: 10, mode: 'hybrid' }));
  check(res, {
    'status 200': r => r.status === 200,
    'has results array': r => {
      try { return Array.isArray(JSON.parse(r.body).results); } catch (_) { return false; }
    },
  });
}
