import http from 'k6/http';
import { check, sleep } from 'k6';

// Bounded authenticated job submission + polling + listing workload
// Pass API_KEY=ef_live_... and ARTIFACT_ID=<uuid> from a local test account.
export const options = {
  stages: [
    { duration: '5s', target: 4 },
    { duration: '10s', target: 8 },
    { duration: '5s', target: 0 },
  ],
  thresholds: {
    http_req_failed: ['rate<0.05'],
    http_req_duration: ['p(95)<1000'],
  },
};

const BASE = __ENV.API_URL || 'http://127.0.0.1:8080';
const API_KEY = __ENV.API_KEY || '';
const ARTIFACT_ID = __ENV.ARTIFACT_ID || '';
const RUNTIME = __ENV.RUNTIME || 'auto';

export default function () {
  const headers = { 'Content-Type': 'application/json' };
  if (API_KEY) {
    headers['Authorization'] = `Bearer ${API_KEY}`;
  }

  if (ARTIFACT_ID) {
    const payload = JSON.stringify({
      type: 'file.checksum',
      input_artifact_id: ARTIFACT_ID,
      requested_runtime: RUNTIME,
      priority: 'normal',
      payload: {},
    });
    const sub = http.post(`${BASE}/api/v1/jobs`, payload, { headers });
    check(sub, { 'job submitted (202 or 429)': (r) => r.status === 202 || r.status === 429 });
    if (sub.status === 202) {
      const id = sub.json('id');
      const poll = http.get(`${BASE}/api/v1/jobs/${id}`, { headers });
      check(poll, { 'job poll 200': (r) => r.status === 200 });
    }
  } else {
    const list = http.get(`${BASE}/api/v1/jobs?limit=20`, { headers });
    check(list, { 'jobs list 200 or 429': (r) => r.status === 200 || r.status === 429 });
  }

  const infra = http.get(`${BASE}/api/v1/infrastructure/status`, { headers });
  check(infra, { 'infra status 200 or 429': (r) => r.status === 200 || r.status === 429 });

  sleep(0.25);
}
