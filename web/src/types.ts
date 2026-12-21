export interface UserSummary {
  id: number;
  nis: string;
  nama: string;
  role: 'murid' | 'guru' | 'proktor' | 'admin' | string;
  kelas?: string;
  sesi?: number;
}

export interface ExamShift {
  sesi: number;
  label?: string;
  mulai: number;
  selesai: number;
}

export interface ExamInfo {
  id: number;
  judul: string;
  durasi_detik: number;
  aturan: string;
  mulai: number;
  selesai: number;
}

export type SessionStatus =
  | 'menunggu_siap'
  | 'berjalan'
  | 'selesai'
  | 'menunggu_koreksi'
  | string;

export interface MeSessionSummary {
  session_id: number;
  status: SessionStatus;
  started_at: number | null;
  deadline_at: number | null;
  remaining_seconds: number;
}

export interface MeResponse {
  user: UserSummary;
  exam_id?: number;
  exam?: ExamInfo;
  session?: MeSessionSummary;
  server_time: number;
}

export interface LoginResponse {
  user: UserSummary;
  exam_id?: number;
  exam?: ExamInfo;
}

export interface MediaManifestItem {
  name: string;
  bytes: number;
}

export interface QuestionOption {
  kode: string;
  teks: string;
}

export interface StudentQuestion {
  id: number;
  tipe: string;
  isi: string;
  opsi?: QuestionOption[];
  poin: number;
  group_id?: string;
  media?: string;
  max_length?: number;
}

export interface SavedAnswer {
  question_id: number;
  jawaban: string;
  seq: number;
}

export interface AnswerApplyResult {
  question_id: number;
  applied: boolean;
  seq: number;
}

export interface AntiCheatConfig {
  enabled: boolean;
  require_fullscreen: boolean;
  sound_alert: boolean;
  grace_seconds: number;
  max_violations: number;
}

export interface ViolationRecordResponse {
  violation_count: number;
  total_violations: number;
  max_violations: number;
  locked: boolean;
  locked_reason?: string;
}

export interface StartResponse {
  session_id: number;
  exam_id: number;
  judul: string;
  status: SessionStatus;
  durasi_detik: number;
  started_at: number | null;
  deadline_at: number | null;
  remaining_seconds: number;
  anti_cheat?: AntiCheatConfig;
  violation_count?: number;
  locked?: boolean;
  locked_reason?: string;
  urutan_soal: number[];
  questions: StudentQuestion[];
  media_manifest: MediaManifestItem[];
  answers: SavedAnswer[];
}

export interface ReadyResponse {
  session_id: number;
  status: SessionStatus;
  durasi_detik: number;
  started_at: number;
  deadline_at: number;
  remaining_seconds: number;
  server_time: number;
  anti_cheat?: AntiCheatConfig;
  violation_count?: number;
  locked?: boolean;
  locked_reason?: string;
}

export interface SaveAnswersResponse {
  saved: number;
  results: AnswerApplyResult[];
  remaining_seconds: number;
}

export interface HeartbeatResponse {
  remaining_seconds: number;
  status: SessionStatus;
  server_time: number;
  violation_count?: number;
  locked?: boolean;
  locked_reason?: string;
}

export interface SubmitResponse {
  session_id: number;
  status: SessionStatus;
  skor: number;
  needs_manual_grading: boolean;
  remaining_seconds: number;
  results?: AnswerApplyResult[];
}
