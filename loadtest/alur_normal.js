import http from 'k6/http';
import { check, sleep } from 'k6';

const BASE_URL = (__ENV.BASE_URL || 'http://127.0.0.1:8080').replace(/\/$/, '');
const VUS = parseInt(__ENV.VUS || '30', 10);
const TOKEN = __ENV.TOKEN || '';
const STRESS = __ENV.STRESS === '1' || __ENV.STRESS === 'true';
const FETCH_MEDIA = __ENV.FETCH_MEDIA !== '0';
const STAGGER_SEC = parseFloat(__ENV.STAGGER_SEC || '5');

if (!TOKEN) {
  throw new Error('ENV TOKEN wajib diisi (lihat output cmd/seed)');
}

export const options = {
  scenarios: {
    ujian_normal: {
      executor: 'per-vu-iterations',
      vus: VUS,
      iterations: 1,
      maxDuration: '30m',
    },
  },
  thresholds: {
    'http_req_duration{endpoint:login}': ['p(95)<500'],
    'http_req_duration{endpoint:start}': ['p(95)<2000'],
    'http_req_duration{endpoint:save_answer}': ['p(95)<200'],
    'http_req_duration{endpoint:heartbeat}': ['p(95)<500'],
    'http_req_duration{endpoint:submit}': ['p(95)<1000'],
    'http_req_failed': ['rate<0.001'],
  },
};

const CHOICES = ['A', 'B', 'C', 'D', 'E'];

function formatNIS(n) {
  return 'NIS' + String(n).padStart(4, '0');
}

function randomBetween(min, max) {
  return min + Math.random() * (max - min);
}

export default function () {
  if (STAGGER_SEC > 0) {
    sleep(Math.random() * STAGGER_SEC);
  }
  const nis = formatNIS(__VU);
  const jsonHeaders = { 'Content-Type': 'application/json' };

  // 1. Login murid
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

  const loginBody = loginRes.json();
  const examID = __ENV.EXAM_ID || loginBody.exam_id || 1;

  // 2. Start ujian (dengan gzip otomatis oleh k6)
  const startRes = http.post(
    `${BASE_URL}/api/exams/${examID}/start`,
    null,
    { tags: { endpoint: 'start' } }
  );
  const startOK = check(startRes, {
    'start status 200': (r) => r.status === 200,
    'start has questions': (r) => {
      const b = r.json();
      return b && Array.isArray(b.questions) && b.questions.length > 0;
    },
  });
  if (!startOK) {
    return;
  }

  const startData = startRes.json();
  const sessionID = startData.session_id;
  const questions = startData.questions || [];

  // 3. Unduh media soal (opsional, default aktif agar simulasi bandwidth LAN realistis)
  if (FETCH_MEDIA) {
    for (let i = 0; i < questions.length; i++) {
      if (questions[i].media) {
        const mRes = http.get(`${BASE_URL}/media/${questions[i].media}`, {
          tags: { endpoint: 'media' },
        });
        check(mRes, { 'media status 200': (r) => r.status === 200 });
      }
    }
  }

  // 4. Kerjakan 40 soal dengan jeda berpikir acak + heartbeat tiap 25 detik
  // Normal: jeda 3-7 detik; Stress (3-5x laju simpan): jeda 0.6-1.5 detik
  const thinkMin = STRESS ? 0.6 : 3.0;
  const thinkMax = STRESS ? 1.5 : 7.0;
  let lastHeartbeat = Date.now();

  for (let i = 0; i < questions.length; i++) {
    sleep(randomBetween(thinkMin, thinkMax));

    const q = questions[i];
    const jawaban = CHOICES[Math.floor(Math.random() * CHOICES.length)];

    const ansRes = http.put(
      `${BASE_URL}/api/sessions/${sessionID}/answers`,
      JSON.stringify({ answers: [{ question_id: q.id, jawaban: jawaban }] }),
      { headers: jsonHeaders, tags: { endpoint: 'save_answer' } }
    );
    check(ansRes, {
      'save_answer status 200': (r) => r.status === 200,
    });

    if (Date.now() - lastHeartbeat >= 25000) {
      const hbRes = http.post(
        `${BASE_URL}/api/sessions/${sessionID}/heartbeat`,
        null,
        { tags: { endpoint: 'heartbeat' } }
      );
      check(hbRes, {
        'heartbeat status 200': (r) => r.status === 200,
      });
      lastHeartbeat = Date.now();
    }
  }

  // 5. Submit ujian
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
