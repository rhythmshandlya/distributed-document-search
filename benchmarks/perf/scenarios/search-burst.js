import { check } from 'k6';
import { pickZipfQuery, searchURL, authedGet } from './_lib.js';

export const options = {
  scenarios: {
    burst: {
      executor: 'ramping-arrival-rate',
      startRate: 10,
      timeUnit: '1s',
      preAllocatedVUs: 50,
      maxVUs: 500,
      stages: [
        { target: 50,  duration: '20s' },
        { target: 200, duration: '20s' },
        { target: 500, duration: '20s' },
        { target: 100, duration: '20s' },
      ],
    },
  },
  thresholds: {
    'http_req_failed': ['rate<0.05'],
  },
};

export default function () {
  const q = pickZipfQuery();
  const res = authedGet(searchURL(q, { top_k: 10, mode: 'hybrid' }));
  check(res, { 'status 200': r => r.status === 200 });
}
