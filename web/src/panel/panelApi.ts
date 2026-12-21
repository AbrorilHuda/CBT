import { ApiError } from '../lib/api';
import type { AntiCheatConfig, ExamShift, MeResponse, UserSummary } from '../types';

const CSRF_HEADER = { 'X-CAT-Client': 'cat-panel-web' };

async function panelFetch<T>(
  url: string,
  opts: { method?: 'GET' | 'POST' | 'PUT' | 'DELETE'; body?: unknown } = {},
): Promise<T> {
  const method = opts.method ?? 'GET';
  const headers: Record<string, string> = { Accept: 'application/json' };
  if (method !== 'GET') {
    Object.assign(headers, CSRF_HEADER);
  }
  let body: BodyInit | undefined;
  if (opts.body instanceof FormData) {
    body = opts.body;
  } else if (opts.body !== undefined) {
    headers['Content-Type'] = 'application/json';
    body = JSON.stringify(opts.body);
  }

  let res: Response;
  try {
    res = await fetch(url, {
      method,
      headers,
      body,
      credentials: 'same-origin',
      cache: 'no-store',
    });
  } catch {
    throw new ApiError(0, 'network_error', 'Tidak dapat terhubung ke server CAT.', undefined, true);
  }

  const text = await res.text();
  let parsed: Record<string, unknown> | null = null;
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
  const code = typeof parsed?.code === 'string' && parsed.code ? parsed.code : 'http_error';
  const msg =
    typeof parsed?.error === 'string' && parsed.error
      ? parsed.error
      : `Permintaan gagal (HTTP ${res.status})`;
  throw new ApiError(res.status, code, msg);
}

export interface OverviewResponse {
  stats: {
    students: number;
    staff: number;
    exams: number;
    waiting_sessions: number;
    running_sessions: number;
    finished_sessions: number;
    needs_grading_sessions: number;
  };
  sqlite_sync: string;
  lan_ips: string[];
  server_time: number;
  gladi: {
    enabled: boolean;
    exam_id: number;
  };
}

export interface PanelExam {
  id: number;
  judul: string;
  durasi_menit: number;
  mulai: number;
  selesai: number;
  token: string;
  token_active: boolean;
  token_expires_at?: number;
  aturan: string;
  anti_cheat?: AntiCheatConfig;
  shifts?: ExamShift[];
  question_count: number;
  essay_count: number;
  waiting_sessions: number;
  running_sessions: number;
  finished_sessions: number;
  needs_grading_sessions: number;
}

export interface PanelQuestion {
  id: number;
  exam_id: number;
  tipe: 'pilihan_ganda' | 'esai' | string;
  isi: string;
  opsi: { kode: string; teks: string }[];
  kunci: string;
  poin: number;
  group_id: string;
  media: string;
}

export interface MonitorParticipant {
  user_id: number;
  nis: string;
  nama: string;
  kelas?: string;
  sesi?: number;
  session_id?: number;
  status: string;
  answered_count: number;
  total_questions: number;
  remaining_seconds: number;
  skor?: number;
  has_active_login: boolean;
  online: boolean;
  device_id?: string;
  last_seen?: number;
  violation_count: number;
  active_strikes: number;
  locked: boolean;
  locked_reason?: string;
  last_violation_at?: number;
}

export interface SessionViolationLog {
  id: number;
  session_id: number;
  user_id: number;
  exam_id: number;
  kind: string;
  duration_sec: number;
  detail: string;
  created_at: number;
}

export interface MonitorResponse {
  exam: {
    id: number;
    judul: string;
    durasi_menit: number;
    token: string;
    token_active: boolean;
    token_expires_at?: number;
    token_remaining_seconds?: number;
    shifts?: ExamShift[];
  };
  participants: MonitorParticipant[];
  server_time: number;
}

export interface StudentCardPIN {
  id: number;
  nis: string;
  nama: string;
  kelas?: string;
  sesi?: number;
  pin: string;
}

export interface EssayGradeRow {
  session_id: number;
  user_id: number;
  nis: string;
  nama: string;
  session_status: string;
  session_skor: number;
  question_id: number;
  question_isi: string;
  poin_maks: number;
  rubrik_kunci: string;
  jawaban: string;
  nilai_manual: number | null;
  catatan_koreksi: string;
  koreksi_status: string;
}

export interface ExamResultRow {
  session_id: number;
  user_id: number;
  nis: string;
  nama: string;
  status: string;
  answered_count: number;
  total_questions: number;
  skor: number | null;
  started_at: number | null;
  deadline_at: number | null;
}

export interface BackupEntry {
  filename: string;
  path: string;
  size_bytes: number;
  created_at: number;
}

export interface RestoreResponse {
  restored: boolean;
  restored_from: string;
  safety_backup?: string;
  rows_restored: number;
}

export const panelApi = {
  getSetupStatus: () => panelFetch<{ needs_setup: boolean }>('/api/setup/status'),
  getMe: () => panelFetch<MeResponse>('/api/me'),
  loginStaff: (nis: string, password: string) =>
    panelFetch<{ user: UserSummary }>('/api/login', {
      method: 'POST',
      body: { nis, password, device_id: 'panel-web' },
    }),
  logout: () => panelFetch<{ logged_out: boolean }>('/api/logout', { method: 'POST' }),

  getOverview: () => panelFetch<OverviewResponse>('/api/panel/overview'),

  listUsers: (role = '', q = '') => {
    const params = new URLSearchParams();
    if (role) params.set('role', role);
    if (q) params.set('q', q);
    const qs = params.toString();
    return panelFetch<{ users: UserSummary[] }>(`/api/panel/users${qs ? `?${qs}` : ''}`);
  },
  createUser: (payload: {
    nis: string;
    nama: string;
    role: string;
    kelas?: string;
    sesi?: number;
    password?: string;
  }) =>
    panelFetch<{ user: UserSummary; pin?: string }>('/api/panel/users', {
      method: 'POST',
      body: payload,
    }),
  updateStudent: (userId: number, payload: { nama?: string; kelas: string; sesi: number }) =>
    panelFetch<{ user: UserSummary }>(`/api/panel/users/${userId}`, {
      method: 'PUT',
      body: payload,
    }),
  importStudents: (students: { nis: string; nama: string; kelas?: string; sesi?: number }[]) =>
    panelFetch<{
      created: StudentCardPIN[];
      skipped: string[];
      created_count: number;
      skipped_count: number;
    }>('/api/panel/users/import', {
      method: 'POST',
      body: { students },
    }),
  assignShifts: (payload: { user_ids?: number[]; num_shifts: number; sesi: number }) =>
    panelFetch<{ updated_count: number }>('/api/panel/users/assign-shifts', {
      method: 'POST',
      body: payload,
    }),
  resetStudentPin: (userId: number) =>
    panelFetch<{ user: UserSummary; pin: string }>(`/api/panel/users/${userId}/reset-pin`, {
      method: 'POST',
    }),
  deleteUser: (userId: number) =>
    panelFetch<{ deleted: boolean }>(`/api/panel/users/${userId}`, { method: 'DELETE' }),
  deleteAllStudents: (confirmPhrase: string) =>
    panelFetch<{ deleted: boolean; deleted_count: number }>('/api/panel/users/students', {
      method: 'DELETE',
      body: { confirm: confirmPhrase },
    }),

  listExams: () => panelFetch<{ exams: PanelExam[] }>('/api/panel/exams'),
  createExam: (payload: {
    judul: string;
    durasi_menit: number;
    mulai: number;
    selesai: number;
    token?: string;
    token_active: boolean;
    token_ttl_seconds?: number;
    aturan: string;
    anti_cheat?: AntiCheatConfig;
    shifts?: ExamShift[];
  }) => panelFetch<PanelExam>('/api/panel/exams', { method: 'POST', body: payload }),
  updateExam: (
    examId: number,
    payload: {
      judul: string;
      durasi_menit: number;
      mulai: number;
      selesai: number;
      token?: string;
      token_active: boolean;
      token_ttl_seconds?: number;
      aturan: string;
      anti_cheat?: AntiCheatConfig;
      shifts?: ExamShift[];
    },
  ) => panelFetch<PanelExam>(`/api/panel/exams/${examId}`, { method: 'PUT', body: payload }),
  deleteExam: (examId: number, force = false) =>
    panelFetch<{ deleted: boolean }>(`/api/panel/exams/${examId}${force ? '?force=1' : ''}`, {
      method: 'DELETE',
    }),
  setExamToken: (examId: number, active: boolean, token = '', ttlSeconds = 180) =>
    panelFetch<{
      exam_id: number;
      token: string;
      token_active: boolean;
      token_expires_at: number;
      token_remaining_seconds: number;
    }>(`/api/proktor/exams/${examId}/token`, {
      method: 'POST',
      body: { active, token, ttl_seconds: active ? ttlSeconds : 0 },
    }),
  getExamMonitor: (examId: number) =>
    panelFetch<MonitorResponse>(`/api/panel/exams/${examId}/monitor`),
  releaseStudent: (userId: number) =>
    panelFetch<{ released: boolean; sessions_removed: number }>(
      `/api/proktor/users/${userId}/release`,
      { method: 'POST' },
    ),
  unlockSession: (sessionId: number) =>
    panelFetch<{ unlocked: boolean; session_id: number }>(
      `/api/proktor/sessions/${sessionId}/unlock`,
      { method: 'POST' },
    ),
  listSessionViolations: (sessionId: number) =>
    panelFetch<{ violations: SessionViolationLog[] }>(
      `/api/panel/sessions/${sessionId}/violations`,
    ),

  listQuestions: (examId: number) =>
    panelFetch<{ questions: PanelQuestion[] }>(`/api/panel/exams/${examId}/questions`),
  createQuestion: (
    examId: number,
    payload: {
      tipe: string;
      isi: string;
      opsi?: { kode: string; teks: string }[];
      kunci: string;
      poin: number;
      group_id?: string;
      media?: string;
    },
  ) =>
    panelFetch<PanelQuestion>(`/api/panel/exams/${examId}/questions`, {
      method: 'POST',
      body: payload,
    }),
  updateQuestion: (
    questionId: number,
    payload: {
      tipe: string;
      isi: string;
      opsi?: { kode: string; teks: string }[];
      kunci: string;
      poin: number;
      group_id?: string;
      media?: string;
    },
  ) =>
    panelFetch<PanelQuestion>(`/api/panel/questions/${questionId}`, {
      method: 'PUT',
      body: payload,
    }),
  deleteQuestion: (questionId: number) =>
    panelFetch<{ deleted: boolean }>(`/api/panel/questions/${questionId}`, { method: 'DELETE' }),
  uploadMedia: (file: File) => {
    const fd = new FormData();
    fd.append('file', file);
    return panelFetch<{ name: string; url: string; bytes: number }>('/api/panel/media', {
      method: 'POST',
      body: fd,
    });
  },

  listEssays: (examId: number) =>
    panelFetch<{ essays: EssayGradeRow[] }>(`/api/panel/exams/${examId}/essays`),
  gradeEssay: (
    sessionId: number,
    questionId: number,
    nilai_manual: number,
    catatan_koreksi: string,
  ) =>
    panelFetch<{
      session_id: number;
      question_id: number;
      nilai_manual: number;
      session_skor: number;
      session_status: string;
    }>(`/api/panel/sessions/${sessionId}/answers/${questionId}/grade`, {
      method: 'PUT',
      body: { nilai_manual, catatan_koreksi },
    }),
  listResults: (examId: number) =>
    panelFetch<{ results: ExamResultRow[] }>(`/api/panel/exams/${examId}/results`),
  resultsCsvUrl: (examId: number) => `/api/panel/exams/${examId}/results.csv`,

  listBackups: () => panelFetch<{ backups: BackupEntry[] }>('/api/admin/backups'),
  createBackupNow: () => panelFetch<BackupEntry>('/api/admin/backup', { method: 'POST' }),
  backupDownloadUrl: (filename: string) =>
    `/api/admin/backups/${encodeURIComponent(filename)}/download`,
  restoreBackup: (filename: string) =>
    panelFetch<RestoreResponse>(
      `/api/admin/backups/${encodeURIComponent(filename)}/restore`,
      { method: 'POST' },
    ),
  restoreFromUpload: (file: File) => {
    const fd = new FormData();
    fd.append('file', file);
    return panelFetch<RestoreResponse>('/api/admin/restore/upload', {
      method: 'POST',
      body: fd,
    });
  },
  setGladiConfig: (enabled: boolean, exam_id: number) =>
    panelFetch<{ gladi_enabled: boolean; gladi_exam_id: number }>('/api/proktor/gladi/config', {
      method: 'POST',
      body: { enabled, exam_id },
    }),
};
