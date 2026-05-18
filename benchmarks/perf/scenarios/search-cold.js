import { check } from 'k6';
import { pickUniqueQuery, searchURL, authedGet } from './_lib.js';

export const options = {
  scenarios: {
    cold: {
      executor: 'constant-arrival-rate',
      rate: parseInt(__ENV.RATE || '50', 10),
      timeUnit: '1s',
      duration: __ENV.DURATION || '2m',
      preAllocatedVUs: 50,
      maxVUs: 200,
    },
  },
  thresholds: {
    'http_req_duration{stage:total}': ['p(95)<800', 'p(99)<2000'],
    'http_req_failed': ['rate<0.01'],
  },
};

export default function () {
  const q = pickUniqueQuery('cold');
  const res = authedGet(searchURL(q, { top_k: 10, mode: 'hybrid' }));
  check(res, { 'status 200': r => r.status === 200 });
}
