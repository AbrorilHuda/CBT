import { check, sleep } from 'k6';
import { requestWithRetry, studentForVU } from './lib.js';

const BASE_URL = (__ENV.BASE_URL || 'http://127.0.0.1:8080').replace(/\/$/, '');
const VUS = parseInt(__ENV.VUS || '30', 10);
const TOKEN = __ENV.TOKEN || '';
const STRESS = __ENV.STRESS === '1' || __ENV.STRESS === 'true';
const FETCH_MEDIA = __ENV.FETCH_MEDIA !== '0';
const STAGGER_SEC = parseFloat(__ENV.STAGGER_SEC !== undefined ? __ENV.STAGGER_SEC : '5');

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
    'giveup_count': ['count==0'],
    'checks': ['rate>0.999'],
  },
};

const CHOICES = ['A', 'B', 'C', 'D', 'E'];

function randomBetween(min, max) {
  return min + Math.random() * (max - min);
}

export default function () {
  if (STAGGER_SEC > 0) {
    sleep(Math.random() * STAGGER_SEC);
  }
  const st = studentForVU(__VU);
  const jsonHeaders = { 'Content-Type': 'application/json' };

  // 1. Login murid (NIS + PIN + token_ujian + device_id)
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

  const loginBody = loginRes.json();
  const examID = __ENV.EXAM_ID || loginBody.exam_id || 1;

  // 2. Start ujian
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

  const startData = startRes.json();
  const sessionID = startData.session_id;
  const questions = startData.questions || [];

  // 2b. Ready: paket soal sudah diterima -> server memulai timer (tanpa ini simpan jawaban ditolak 409).
  const readyRes = requestWithRetry(
    'POST',
    `${BASE_URL}/api/sessions/${sessionID}/ready`,
    null,
    { tags: { endpoint: 'ready' } }
  );
  if (!check(readyRes, { 'ready status 200': (r) => r && r.status === 200 })) {
    return;
  }

  // 3. Unduh media soal (gunakan media_manifest jika tersedia agar mencakup gambar inline & opsi)
  if (FETCH_MEDIA) {
    const manifest = Array.isArray(startData.media_manifest) && startData.media_manifest.length > 0
      ? startData.media_manifest.map((m) => m.name)
      : questions.map((q) => q.media).filter(Boolean);
    for (let i = 0; i < manifest.length; i++) {
      const mRes = requestWithRetry('GET', `${BASE_URL}/media/${manifest[i]}`, null, {
        tags: { endpoint: 'media' },
      });
      check(mRes, { 'media status 200': (r) => r && r.status === 200 });
    }
  }

  // 4. Kerjakan 40 soal + heartbeat tiap 25 detik
  const thinkMin = STRESS ? 0.6 : 3.0;
  const thinkMax = STRESS ? 1.5 : 7.0;
  let lastHeartbeat = Date.now();

  const seqByQuestion = {};
  for (let i = 0; i < questions.length; i++) {
    sleep(randomBetween(thinkMin, thinkMax));

    const q = questions[i];
    seqByQuestion[q.id] = (seqByQuestion[q.id] || 0) + 1;
    const jawaban = q.tipe === 'esai'
      ? `Jawaban esai uji untuk soal ${q.id}: penjelasan ringkas konsep utama.`
      : CHOICES[Math.floor(Math.random() * CHOICES.length)];

    const ansRes = requestWithRetry(
      'PUT',
      `${BASE_URL}/api/sessions/${sessionID}/answers`,
      JSON.stringify({ answers: [{ question_id: q.id, jawaban: jawaban, seq: seqByQuestion[q.id] }] }),
      { headers: jsonHeaders, tags: { endpoint: 'save_answer' } }
    );
    check(ansRes, {
      'save_answer status 200': (r) => r && r.status === 200,
    });

    if (Date.now() - lastHeartbeat >= 25000) {
      const hbRes = requestWithRetry(
        'POST',
        `${BASE_URL}/api/sessions/${sessionID}/heartbeat`,
        null,
        { tags: { endpoint: 'heartbeat' } }
      );
      check(hbRes, {
        'heartbeat status 200': (r) => r && r.status === 200,
      });
      lastHeartbeat = Date.now();
    }
  }

  // 5. Submit ujian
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
