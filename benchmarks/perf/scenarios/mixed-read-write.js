import { check } from 'k6';
import { pickZipfQuery, searchURL, authedGet, postDoc } from './_lib.js';

export const options = {
  scenarios: {
    mixed: {
      executor: 'constant-arrival-rate',
      rate: parseInt(__ENV.RATE || '50', 10),
      timeUnit: '1s',
      duration: __ENV.DURATION || '2m',
      preAllocatedVUs: 50,
      maxVUs: 200,
    },
  },
  thresholds: {
    'http_req_duration{stage:total}': ['p(95)<500'],
    'http_req_failed': ['rate<0.01'],
  },
};

let docCounter = 0;

export default function () {
  if (Math.random() < 0.2) {
    docCounter++;
    const res = postDoc({
      doc_id: `perf-${Date.now()}-${docCounter}`,
      title: 'Synthetic perf doc',
      body: 'A short synthetic document for the mixed-read-write benchmark scenario.',
    });
    check(res, { 'index 202': r => r.status === 202 });
  } else {
    const res = authedGet(searchURL(pickZipfQuery(), { top_k: 10 }));
    check(res, { 'search 200': r => r.status === 200 });
  }
}
