import { check, sleep } from 'k6';
import { requestWithRetry, studentForVU } from './lib.js';

const BASE_URL = (__ENV.BASE_URL || 'http://127.0.0.1:8080').replace(/\/$/, '');
const VUS = parseInt(__ENV.VUS || '100', 10);
const TOKEN = __ENV.TOKEN || '';
const STAGGER_SEC = parseFloat(__ENV.STAGGER_SEC !== undefined ? __ENV.STAGGER_SEC : '5');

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
    'giveup_count': ['count==0'],
    'checks': ['rate>0.999'],
  },
};

export default function () {
  // Sebar VU dalam jendela STAGGER_SEC (default 5 detik; set STAGGER_SEC=0 untuk uji burst ekstrem dengan retry)
  if (STAGGER_SEC > 0) {
    sleep(Math.random() * STAGGER_SEC);
  }

  const st = studentForVU(__VU);
  const jsonHeaders = { 'Content-Type': 'application/json' };

  const loginRes = requestWithRetry(
    'POST',
    `${BASE_URL}/api/login`,
    JSON.stringify({
      nis: st.nis,
      pin: st.pin,
      token_ujian: TOKEN,
      device_id: st.device_id,
    }),
    { headers: jsonHeaders, tags: { endpoint: 'login' } }
  );
  const loginOK = check(loginRes, {
    'login status 200': (r) => r && r.status === 200,
  });
  if (!loginOK) {
    return;
  }

  const examID = __ENV.EXAM_ID || loginRes.json('exam_id') || 1;
  const startRes = requestWithRetry(
    'POST',
    `${BASE_URL}/api/exams/${examID}/start`,
    null,
    { tags: { endpoint: 'start' } }
  );
  const startOK = check(startRes, {
    'start status 200': (r) => r && r.status === 200,
    'start has questions': (r) => {
      if (!r || r.status !== 200) return false;
      const b = r.json();
      return b && Array.isArray(b.questions) && b.questions.length > 0;
    },
  });

  if (!startOK) {
    return;
  }
  const sessionID = startRes.json('session_id');
  const readyRes = requestWithRetry(
    'POST',
    `${BASE_URL}/api/sessions/${sessionID}/ready`,
    null,
    { tags: { endpoint: 'ready' } }
  );
  check(readyRes, { 'ready status 200': (r) => r && r.status === 200 });
}
