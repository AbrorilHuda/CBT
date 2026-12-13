import http from 'k6/http';
import { check, sleep } from 'k6';

const BASE_URL = (__ENV.BASE_URL || 'http://127.0.0.1:8080').replace(/\/$/, '');
const VUS = parseInt(__ENV.VUS || '100', 10);
const TOKEN = __ENV.TOKEN || '';

if (!TOKEN) {
  throw new Error('ENV TOKEN wajib diisi (lihat output cmd/seed)');
}

export const options = {
  scenarios: {
    lonjakan_mulai: {
      executor: 'per-vu-iterations',
      vus: VUS,
      iterations: 1,
      maxDuration: '2m',
    },
  },
  thresholds: {
    'http_req_duration{endpoint:login}': ['p(95)<500'],
    'http_req_duration{endpoint:start}': ['p(95)<2000'],
    'http_req_failed': ['rate<0.001'],
  },
};

function formatNIS(n) {
  return 'NIS' + String(n).padStart(4, '0');
}

export default function () {
  // Sebar seluruh VU dalam jendela lonjakan 5 detik
  sleep(Math.random() * 5.0);

  const nis = formatNIS(__VU);
  const jsonHeaders = { 'Content-Type': 'application/json' };

  const loginRes = http.post(
    `${BASE_URL}/api/login`,
    JSON.stringify({ nis: nis, token: TOKEN }),
    { headers: jsonHeaders, tags: { endpoint: 'login' } }
  );
  const loginOK = check(loginRes, {
    'login status 200': (r) => r.status === 200,
  });
  if (!loginOK) {
    return;
  }

  const examID = __ENV.EXAM_ID || loginRes.json('exam_id') || 1;
  const startRes = http.post(
    `${BASE_URL}/api/exams/${examID}/start`,
    null,
    { tags: { endpoint: 'start' } }
  );
  check(startRes, {
    'start status 200': (r) => r.status === 200,
    'start has questions': (r) => {
      const b = r.json();
      return b && Array.isArray(b.questions) && b.questions.length > 0;
    },
  });
}
