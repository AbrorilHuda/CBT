import type {
  ExamInfo,
  HeartbeatResponse,
  LoginResponse,
  MeResponse,
  MeSessionSummary,
  ReadyResponse,
  SaveAnswersResponse,
  SavedAnswer,
  StartResponse,
  SubmitResponse,
  ViolationRecordResponse,
} from '../types';

const CSRF_HEADER = { 'X-CAT-Client': 'cat-student-web' };

export class ApiError extends Error {
  status: number;
  code: string;
  retryAfterSeconds?: number;
  isNetworkError: boolean;

  constructor(
    status: number,
    code: string,
    message: string,
    retryAfterSeconds?: number,
    isNetworkError = false,
  ) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.code = code;
    this.retryAfterSeconds = retryAfterSeconds;
    this.isNetworkError = isNetworkError;
  }
}

export function isSessionRevokedError(err: unknown): err is ApiError {
  return (
    err instanceof ApiError &&
    err.status === 401 &&
    (err.code === 'session_replaced' || err.code === 'session_released')
  );
}

function sleep(ms: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

interface RequestOptions {
  method?: 'GET' | 'POST' | 'PUT' | 'DELETE';
  body?: unknown;
  retries?: number;
  retryOn429?: boolean;
  timeoutMs?: number;
}

async function requestJSON<T>(url: string, opts: RequestOptions = {}): Promise<T> {
  const method = opts.method ?? 'GET';
  const maxRetries = opts.retries ?? 3;
  const retryOn429 = opts.retryOn429 ?? true;
  const timeoutMs = opts.timeoutMs ?? 12000;

  let lastErr: ApiError | null = null;

  for (let attempt = 0; attempt <= maxRetries; attempt++) {
    if (attempt > 0) {
      const base = 250 * Math.pow(2, attempt - 1);
      const jitter = Math.random() * base * 0.4;
      await sleep(base + jitter);
    }

    const controller = new AbortController();
    const timer = setTimeout(() => controller.abort(), timeoutMs);

    try {
      const headers: Record<string, string> = {
        Accept: 'application/json',
      };
      if (method !== 'GET') {
        Object.assign(headers, CSRF_HEADER);
      }
      let bodyText: string | undefined;
      if (opts.body !== undefined) {
        headers['Content-Type'] = 'application/json';
        bodyText = JSON.stringify(opts.body);
      }

      const res = await fetch(url, {
        method,
        headers,
        body: bodyText,
        credentials: 'same-origin',
        cache: 'no-store',
        signal: controller.signal,
      });

      clearTimeout(timer);

      let parsed: Record<string, unknown> | null = null;
      const text = await res.text();
      if (text) {
        try {
          parsed = JSON.parse(text) as Record<string, unknown>;
        } catch {
          parsed = null;
        }
      }

      if (res.ok) {
        return (parsed ?? {}) as T;
      }

      const code =
        typeof parsed?.code === 'string' && parsed.code
          ? parsed.code
          : res.status >= 500
            ? 'internal_error'
            : 'http_error';
      const msg =
        typeof parsed?.error === 'string' && parsed.error
          ? parsed.error
          : `Permintaan gagal (HTTP ${res.status})`;
      const retryAfter =
        typeof parsed?.retry_after_seconds === 'number'
          ? parsed.retry_after_seconds
          : Number.parseInt(res.headers.get('Retry-After') || '', 10) || undefined;

      const apiErr = new ApiError(res.status, code, msg, retryAfter, false);

      const shouldRetry =
        attempt < maxRetries && (res.status >= 500 || (res.status === 429 && retryOn429));
      if (!shouldRetry) {
        throw apiErr;
      }
      lastErr = apiErr;
    } catch (err) {
      clearTimeout(timer);
      if (err instanceof ApiError) {
        throw err;
      }
      const netErr = new ApiError(
        0,
        'network_error',
        'Tidak dapat terhubung ke server sekolah. Periksa WiFi Anda.',
        undefined,
        true,
      );
      lastErr = netErr;
      if (attempt >= maxRetries) {
        throw netErr;
      }
    }
  }

  throw (
    lastErr ??
    new ApiError(0, 'network_error', 'Koneksi ke server gagal.', undefined, true)
  );
}

export async function getMe(): Promise<MeResponse> {
  return requestJSON<MeResponse>('/api/me', { method: 'GET', retries: 2 });
}

export async function loginStudent(params: {
  nis: string;
  pin: string;
  token_ujian?: string;
  device_id: string;
}): Promise<LoginResponse> {
  return requestJSON<LoginResponse>('/api/login', {
    method: 'POST',
    body: params,
    retries: 2,
    retryOn429: false,
  });
}

export interface JoinExamResponse {
  exam_id: number;
  exam: ExamInfo;
  session?: MeSessionSummary;
  server_time: number;
}

export async function joinExamByToken(tokenUjian: string): Promise<JoinExamResponse> {
  return requestJSON<JoinExamResponse>('/api/exams/join', {
    method: 'POST',
    body: { token_ujian: tokenUjian },
    retries: 2,
    retryOn429: false,
  });
}

export async function leaveExamToStandby(): Promise<void> {
  await requestJSON<{ standby: boolean }>('/api/exams/leave', {
    method: 'POST',
    retries: 1,
  });
}

export async function logout(): Promise<void> {
  await requestJSON<{ logged_out: boolean }>('/api/logout', {
    method: 'POST',
    retries: 1,
  });
}

export async function startExam(examId: number): Promise<StartResponse> {
  return requestJSON<StartResponse>(`/api/exams/${examId}/start`, {
    method: 'POST',
    retries: 4,
    timeoutMs: 20000,
  });
}

export async function markReady(sessionId: number): Promise<ReadyResponse> {
  return requestJSON<ReadyResponse>(`/api/sessions/${sessionId}/ready`, {
    method: 'POST',
    retries: 4,
  });
}

export async function saveAnswers(
  sessionId: number,
  answers: SavedAnswer[],
): Promise<SaveAnswersResponse> {
  return requestJSON<SaveAnswersResponse>(`/api/sessions/${sessionId}/answers`, {
    method: 'PUT',
    body: { answers },
    retries: 3,
    timeoutMs: 10000,
  });
}

export async function sendHeartbeat(sessionId: number): Promise<HeartbeatResponse> {
  return requestJSON<HeartbeatResponse>(`/api/sessions/${sessionId}/heartbeat`, {
    method: 'POST',
    retries: 1,
    timeoutMs: 8000,
  });
}

export async function reportViolation(
  sessionId: number,
  payload: { kind: string; duration_sec: number; detail?: string },
): Promise<ViolationRecordResponse> {
  return requestJSON<ViolationRecordResponse>(`/api/sessions/${sessionId}/violation`, {
    method: 'POST',
    body: payload,
    retries: 2,
    timeoutMs: 8000,
  });
}

export async function submitExam(
  sessionId: number,
  finalAnswers?: SavedAnswer[],
): Promise<SubmitResponse> {
  return requestJSON<SubmitResponse>(`/api/sessions/${sessionId}/submit`, {
    method: 'POST',
    body: finalAnswers && finalAnswers.length > 0 ? { answers: finalAnswers } : undefined,
    retries: 4,
    timeoutMs: 15000,
  });
}

/**
 * Downloads a media asset into the browser cache (with retry + backoff) so images render
 * instantaneously once the exam timer begins.
 */
export async function preloadMediaAsset(name: string, maxRetries = 4): Promise<number> {
  const safePath = name
    .split('/')
    .map((seg) => encodeURIComponent(seg))
    .join('/');
  const url = `/media/${safePath}`;

  for (let attempt = 0; attempt <= maxRetries; attempt++) {
    if (attempt > 0) {
      const base = 250 * Math.pow(2, attempt - 1);
      await sleep(base + Math.random() * base * 0.4);
    }
    try {
      const res = await fetch(url, { credentials: 'same-origin' });
      if (res.ok) {
        const buf = await res.arrayBuffer();
        return buf.byteLength;
      }
      if (res.status < 500 && res.status !== 429) {
        // Non-retryable 404: don't block the student forever on a missing optional image
        return 0;
      }
    } catch {
      if (attempt === maxRetries) {
        throw new ApiError(
          0,
          'media_download_failed',
          `Gagal mengunduh gambar ${name}. Pastikan sinyal WiFi stabil lalu coba lagi.`,
          undefined,
          true,
        );
      }
    }
  }
  return 0;
}
