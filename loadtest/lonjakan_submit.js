import { check, sleep } from 'k6';
import { requestWithRetry, studentForVU } from './lib.js';

const BASE_URL = (__ENV.BASE_URL || 'http://127.0.0.1:8080').replace(/\/$/, '');
const VUS = parseInt(__ENV.VUS || '100', 10);
const TOKEN = __ENV.TOKEN || '';

if (!TOKEN) {
  throw new Error('ENV TOKEN wajib diisi (lihat output cmd/seed)');
}

export const options = {
  scenarios: {
    lonjakan_submit: {
      executor: 'per-vu-iterations',
      vus: VUS,
      iterations: 1,
      maxDuration: '5m',
    },
  },
  thresholds: {
    'http_req_duration{endpoint:login}': ['p(95)<500'],
    'http_req_duration{endpoint:start}': ['p(95)<2000'],
    'http_req_duration{endpoint:save_answer}': ['p(95)<200'],
    'http_req_duration{endpoint:submit}': ['p(95)<1000'],
    'giveup_count': ['count==0'],
    'checks': ['rate>0.999'],
  },
};

export function setup() {
  const prepSeconds = Math.max(8, Math.ceil(VUS / 30));
  return {
    submitWindowStartMs: Date.now() + prepSeconds * 1000,
  };
}

export default function (data) {
  const st = studentForVU(__VU);
  const jsonHeaders = { 'Content-Type': 'application/json' };

  sleep(Math.random() * 2.0);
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
  if (!check(loginRes, { 'login status 200': (r) => r && r.status === 200 })) {
    return;
  }

  const examID = __ENV.EXAM_ID || loginRes.json('exam_id') || 1;
  const startRes = requestWithRetry(
    'POST',
    `${BASE_URL}/api/exams/${examID}/start`,
    null,
    { tags: { endpoint: 'start' } }
  );
  if (!check(startRes, { 'start status 200': (r) => r && r.status === 200 })) {
    return;
  }

  const startData = startRes.json();
  const sessionID = startData.session_id;
  const readyRes = requestWithRetry(
    'POST',
    `${BASE_URL}/api/sessions/${sessionID}/ready`,
    null,
    { tags: { endpoint: 'ready' } }
  );
  if (!check(readyRes, { 'ready status 200': (r) => r && r.status === 200 })) {
    return;
  }
  const questions = (startData.questions || []).slice(0, 5);
  const answers = questions.map((q) => ({ question_id: q.id, jawaban: 'A', seq: 1 }));
  if (answers.length > 0) {
    const saveRes = requestWithRetry(
      'PUT',
      `${BASE_URL}/api/sessions/${sessionID}/answers`,
      JSON.stringify({ answers: answers }),
      { headers: jsonHeaders, tags: { endpoint: 'save_answer' } }
    );
    check(saveRes, { 'save_answer status 200': (r) => r && r.status === 200 });
  }

  const targetMs = data.submitWindowStartMs + Math.random() * 5000;
  const waitSec = (targetMs - Date.now()) / 1000;
  if (waitSec > 0) {
    sleep(waitSec);
  }

  const submitRes = requestWithRetry(
    'POST',
    `${BASE_URL}/api/sessions/${sessionID}/submit`,
    null,
    { tags: { endpoint: 'submit' } }
  );
  check(submitRes, {
    'submit status 200': (r) => r && r.status === 200,
    'submit status selesai/menunggu_koreksi': (r) => {
      if (!r || r.status !== 200) return false;
      const st = r.json('status');
      return st === 'selesai' || st === 'menunggu_koreksi';
    },
  });
}
