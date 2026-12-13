import http from 'k6/http';
import { sleep } from 'k6';
import { Counter } from 'k6/metrics';
import { SharedArray } from 'k6/data';

export const retryCount = new Counter('retry_count');
export const giveupCount = new Counter('giveup_count');

const CSV_PATH = __ENV.CSV_PATH || '../kartu_ujian.csv';
export const RETRY_ENABLED = (__ENV.RETRY || '1') !== '0' && (__ENV.RETRY || '1') !== 'false';
const MAX_RETRIES = parseInt(__ENV.MAX_RETRIES || '5', 10);

const students = new SharedArray('kartu_ujian', function () {
  const raw = open(CSV_PATH).trim().split(/\r?\n/);
  const rows = [];
  for (let i = 0; i < raw.length; i++) {
    const line = raw[i].trim();
    if (!line) continue;
    const parts = line.split(',');
    if (i === 0 && parts[0].toLowerCase() === 'nis') continue;
    if (parts.length >= 3) {
      rows.push({ nis: parts[0].trim(), pin: parts[2].trim() });
    }
  }
  return rows;
});

export function studentForVU(vu) {
  const idx = (vu - 1) % students.length;
  const s = students[idx];
  return {
    nis: s.nis,
    pin: s.pin,
    device_id: `k6-dev-${s.nis}`,
  };
}

function isRetryable(res) {
  if (!res) return true;
  // status === 0 indicates connection refused / reset / timeout
  return res.status === 0 || res.status === 429 || res.status >= 500;
}

/**
 * Sends an HTTP request with realistic exponential backoff + jitter
 * (200ms, 400ms, 800ms, 1600ms, 3200ms; max 5 retries) when RETRY=1.
 */
export function requestWithRetry(method, url, body, params) {
  const mergedParams = Object.assign({}, params || {});
  const hdrs = Object.assign({}, (params && params.headers) || {});
  if (method !== 'GET' && method !== 'HEAD') {
    hdrs['X-CAT-Client'] = 'k6-loadtest';
  }
  mergedParams.headers = hdrs;
  const maxAttempts = RETRY_ENABLED ? (MAX_RETRIES + 1) : 1;
  let res = null;
  for (let attempt = 0; attempt < maxAttempts; attempt++) {
    if (attempt > 0) {
      retryCount.add(1);
      const baseMs = 200 * Math.pow(2, attempt - 1); // 200, 400, 800, 1600, 3200 ms
      const jitterMs = Math.random() * (baseMs * 0.5);
      sleep((baseMs + jitterMs) / 1000);
    }
    res = http.request(method, url, body, mergedParams);
    if (!isRetryable(res)) {
      return res;
    }
  }
  if (isRetryable(res)) {
    giveupCount.add(1);
  }
  return res;
}
