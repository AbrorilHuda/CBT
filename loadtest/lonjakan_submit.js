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
    'http_req_failed': ['rate<0.001'],
  },
};

function formatNIS(n) {
  return 'NIS' + String(n).padStart(4, '0');
}

export function setup() {
  // Beri waktu persiapan agar seluruh VU sempat login+start+isi jawaban sebelum jendela submit 5 detik
  const prepSeconds = Math.max(8, Math.ceil(VUS / 30));
  return {
    submitWindowStartMs: Date.now() + prepSeconds * 1000,
  };
}

export default function (data) {
  const nis = formatNIS(__VU);
  const jsonHeaders = { 'Content-Type': 'application/json' };

  // Fase persiapan: login, start, dan simpan 5 jawaban
  sleep(Math.random() * 2.0);
  const loginRes = http.post(
    `${BASE_URL}/api/login`,
    JSON.stringify({ nis: nis, token: TOKEN }),
    { headers: jsonHeaders, tags: { endpoint: 'login' } }
  );
  if (!check(loginRes, { 'login status 200': (r) => r.status === 200 })) {
    return;
  }

  const examID = __ENV.EXAM_ID || loginRes.json('exam_id') || 1;
  const startRes = http.post(
    `${BASE_URL}/api/exams/${examID}/start`,
    null,
    { tags: { endpoint: 'start' } }
  );
  if (!check(startRes, { 'start status 200': (r) => r.status === 200 })) {
    return;
  }

  const startData = startRes.json();
  const sessionID = startData.session_id;
  const questions = (startData.questions || []).slice(0, 5);
  const answers = questions.map((q) => ({ question_id: q.id, jawaban: 'A' }));
  if (answers.length > 0) {
    const saveRes = http.put(
      `${BASE_URL}/api/sessions/${sessionID}/answers`,
      JSON.stringify({ answers: answers }),
      { headers: jsonHeaders, tags: { endpoint: 'save_answer' } }
    );
    check(saveRes, { 'save_answer status 200': (r) => r.status === 200 });
  }

  // Tunggu sampai jendela submit 5 detik serentak
  const targetMs = data.submitWindowStartMs + Math.random() * 5000;
  const waitSec = (targetMs - Date.now()) / 1000;
  if (waitSec > 0) {
    sleep(waitSec);
  }

  // Fase lonjakan: seluruh VU submit dalam jendela 5 detik
  const submitRes = http.post(
    `${BASE_URL}/api/sessions/${sessionID}/submit`,
    null,
    { tags: { endpoint: 'submit' } }
  );
  check(submitRes, {
    'submit status 200': (r) => r.status === 200,
    'submit status selesai': (r) => r.json('status') === 'selesai',
  });
}
