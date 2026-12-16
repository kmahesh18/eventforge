import http from 'k6/http';
import { check, sleep } from 'k6';

// Bounded localhost health & read-endpoint load test (safe for 16 GB laptop)
export const options = {
  stages: [
    { duration: '5s', target: 5 },
    { duration: '10s', target: 15 },
    { duration: '5s', target: 0 },
  ],
  thresholds: {
    http_req_failed: ['rate<0.01'],
    http_req_duration: ['p(95)<250'],
  },
};

const BASE = __ENV.API_URL || 'http://127.0.0.1:8080';

export default function () {
  const resHealth = http.get(`${BASE}/healthz`);
  check(resHealth, { 'healthz 200': (r) => r.status === 200 });

  const resStats = http.get(`${BASE}/api/v1/statistics`);
  check(resStats, { 'stats 200 or 429': (r) => r.status === 200 || r.status === 429 });

  const resTypes = http.get(`${BASE}/api/v1/job-types`);
  check(resTypes, { 'job-types 200 or 429': (r) => r.status === 200 || r.status === 429 });

  sleep(0.2);
}
