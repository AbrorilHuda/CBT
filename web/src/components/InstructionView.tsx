import { useState } from 'react';
import {
  isSessionRevokedError,
  leaveExamToStandby,
  logout,
  markReady,
  preloadMediaAsset,
  startExam,
} from '../lib/api';
import {
  formatBytes,
  formatDurationLabel,
  formatExamWindow,
  friendlyErrorMessage,
} from '../lib/format';
import { unlockAudio } from '../lib/sound';
import type {
  ExamInfo,
  MeSessionSummary,
  ReadyResponse,
  StartResponse,
  UserSummary,
} from '../types';
import { MathContent } from './MathContent';

interface InstructionViewProps {
  user: UserSummary;
  exam: ExamInfo;
  existingSession?: MeSessionSummary;
  onExamReady: (start: StartResponse, ready: ReadyResponse) => void;
  onBackToStandby: () => void;
  onLoggedOut: () => void;
  onSessionRevoked: (code: string) => void;
}

interface PreloadProgress {
  phase: 'fetching_pack' | 'fetching_media' | 'starting_timer';
  filesDone: number;
  filesTotal: number;
  bytesDone: number;
  bytesTotal: number;
}

export function InstructionView({
  user,
  exam,
  existingSession,
  onExamReady,
  onBackToStandby,
  onLoggedOut,
  onSessionRevoked,
}: InstructionViewProps) {
  const [loading, setLoading] = useState(false);
  const [loggingOut, setLoggingOut] = useState(false);
  const [leavingStandby, setLeavingStandby] = useState(false);
  const [progress, setProgress] = useState<PreloadProgress | null>(null);
  const [errorMsg, setErrorMsg] = useState('');

  const isResumingRunning = existingSession?.status === 'berjalan';

  const handleStartFlow = async () => {
    if (loading) return;
    unlockAudio();
    setLoading(true);
    setErrorMsg('');
    setProgress({
      phase: 'fetching_pack',
      filesDone: 0,
      filesTotal: 0,
      bytesDone: 0,
      bytesTotal: 0,
    });

    try {
      const startRes = await startExam(exam.id);
      const manifest = Array.isArray(startRes.media_manifest) ? startRes.media_manifest : [];
      const totalBytes = manifest.reduce((acc, m) => acc + (m.bytes || 0), 0);

      if (manifest.length > 0) {
        let doneBytes = 0;
        setProgress({
          phase: 'fetching_media',
          filesDone: 0,
          filesTotal: manifest.length,
          bytesDone: 0,
          bytesTotal: totalBytes,
        });

        let nextIndex = 0;
        let completed = 0;
        const workerCount = Math.min(3, manifest.length);

        const worker = async () => {
          while (nextIndex < manifest.length) {
            const idx = nextIndex++;
            const item = manifest[idx];
            const gotBytes = await preloadMediaAsset(item.name);
            completed++;
            doneBytes += gotBytes || item.bytes || 0;
            setProgress({
              phase: 'fetching_media',
              filesDone: completed,
              filesTotal: manifest.length,
              bytesDone: Math.min(doneBytes, Math.max(doneBytes, totalBytes)),
              bytesTotal: totalBytes,
            });
          }
        };

        await Promise.all(Array.from({ length: workerCount }, () => worker()));
      }

      setProgress({
        phase: 'starting_timer',
        filesDone: manifest.length,
        filesTotal: manifest.length,
        bytesDone: totalBytes,
        bytesTotal: totalBytes,
      });

      const readyRes = await markReady(startRes.session_id);
      if (
        (startRes.anti_cheat?.enabled ?? true) &&
        (startRes.anti_cheat?.require_fullscreen ?? true) &&
        typeof document.documentElement.requestFullscreen === 'function' &&
        !document.fullscreenElement
      ) {
        try {
          await document.documentElement.requestFullscreen();
        } catch {
          // ExamWorkspace provides 1-tap fullscreen banner if browser declines
        }
      }
      onExamReady(startRes, readyRes);
    } catch (err) {
      if (isSessionRevokedError(err)) {
        onSessionRevoked(err.code);
        return;
      }
      setErrorMsg(friendlyErrorMessage(err));
      setProgress(null);
      setLoading(false);
    }
  };

  const handleBackStandby = async () => {
    if (leavingStandby || loading) return;
    setLeavingStandby(true);
    try {
      await leaveExamToStandby();
    } catch {
      // ignore
    }
    onBackToStandby();
  };

  const handleLogout = async () => {
    if (loggingOut || loading) return;
    setLoggingOut(true);
    try {
      await logout();
    } catch {
      // ignore
    }
    onLoggedOut();
  };

  const percent = (() => {
    if (!progress) return 0;
    if (progress.phase === 'fetching_pack') return 12;
    if (progress.phase === 'starting_timer') return 96;
    if (progress.filesTotal <= 0) return 80;
    return Math.round(15 + (progress.filesDone / progress.filesTotal) * 75);
  })();

  return (
    <main className="min-h-dvh bg-canvas px-4 sm:px-6 py-5 sm:py-8">
      <div className="w-full max-w-[780px] mx-auto space-y-5">
        {/* Top Bar */}
        <header className="flex items-center justify-between gap-3 px-4 py-3 rounded-2xl bg-sheet border border-line shadow-[0_2px_10px_rgba(24,33,44,0.04)]">
          <div className="flex items-center gap-3 min-w-0">
            <div className="w-10 h-10 rounded-xl bg-brand-soft border border-brand-border flex items-center justify-center p-1 shrink-0">
              <img src="/logo.png" alt="Logo Ainul Huda" className="w-full h-full object-contain" />
            </div>
            <div className="min-w-0">
              <div className="font-bold text-sm sm:text-base text-ink truncate leading-tight">
                {user.nama}
              </div>
              <div className="flex flex-wrap items-center gap-1.5 text-xs text-ink-3 mt-0.5">
                <span>CAT Ainul Huda</span>
                <span>•</span>
                <span className="font-mono font-semibold text-ink-2">NIS: {user.nis}</span>
                {user.sesi && user.sesi > 0 ? (
                  <span className="px-2 py-0.2 rounded-full text-[11px] font-bold bg-brand-soft border border-brand-border text-brand">
                    Sesi {user.sesi}
                  </span>
                ) : null}
                {user.kelas ? <span>• {user.kelas}</span> : null}
              </div>
            </div>
          </div>

          <div className="flex items-center gap-1.5 shrink-0">
            {!isResumingRunning && (
              <button
                type="button"
                onClick={handleBackStandby}
                disabled={loading || leavingStandby}
                className="h-9 px-3 rounded-xl border border-line-strong bg-sheet text-xs font-semibold text-ink hover:bg-subtle transition"
              >
                {leavingStandby ? '...' : '← Ruang Tunggu'}
              </button>
            )}
            <button
              type="button"
              onClick={handleLogout}
              disabled={loading || loggingOut}
              className="h-9 px-3 rounded-xl text-xs font-semibold text-ink-2 hover:bg-danger-soft hover:text-danger transition"
            >
              {loggingOut ? 'Keluar...' : 'Keluar'}
            </button>
          </div>
        </header>

        {/* Main Instruction Card */}
        <section
          aria-labelledby="exam-title"
          className="rounded-2xl bg-sheet border border-line p-6 sm:p-8 shadow-[0_12px_36px_rgba(24,33,44,0.07)] space-y-6"
        >
          <div>
            <span className="inline-flex items-center px-3 py-1 rounded-full text-xs font-bold bg-brand-soft border border-brand-border text-brand">
              {isResumingRunning ? 'Sesi Sedang Berjalan' : 'Persiapan Ujian'}
            </span>
            <h1
              id="exam-title"
              className="mt-2.5 text-2xl sm:text-3xl font-bold tracking-tight text-ink m-0"
            >
              {exam.judul}
            </h1>
          </div>

          {/* Exam Metadata Strip */}
          <div className="grid grid-cols-1 sm:grid-cols-3 gap-3 p-4 rounded-2xl bg-canvas border border-line">
            <div>
              <div className="text-[11px] font-bold uppercase tracking-wider text-ink-3">
                Durasi Pengerjaan
              </div>
              <div className="text-base font-bold text-ink mt-0.5">
                {formatDurationLabel(exam.durasi_detik)}
              </div>
            </div>
            <div>
              <div className="text-[11px] font-bold uppercase tracking-wider text-ink-3">
                Jadwal Jendela Ujian (24 Jam)
              </div>
              <div className="text-sm font-bold text-ink mt-0.5">
                {formatExamWindow(exam.mulai, exam.selesai)}
              </div>
            </div>
            <div>
              <div className="text-[11px] font-bold uppercase tracking-wider text-ink-3">
                Status Sesi
              </div>
              <div className="text-sm font-bold text-brand mt-0.5">
                {existingSession
                  ? existingSession.status === 'berjalan'
                    ? 'Berjalan (lanjutkan)'
                    : 'Menunggu paket siap'
                  : 'Siap dimulai'}
              </div>
            </div>
          </div>

          {/* Rules Box */}
          <div className="rounded-2xl border border-line bg-[#fffefa] p-5 space-y-2">
            <h3 className="text-sm font-bold uppercase tracking-wider text-ink-2 m-0">
              Aturan &amp; Petunjuk Pengerjaan
            </h3>
            {exam.aturan ? (
              <div className="text-sm text-ink leading-relaxed">
                <MathContent html={exam.aturan} />
              </div>
            ) : (
              <ul className="list-disc pl-5 text-sm text-ink-2 space-y-1.5 m-0">
                <li>Pastikan perangkat terhubung ke WiFi ujian selama pengerjaan.</li>
                <li>Jawaban disimpan otomatis setiap kali Anda memilih opsi atau mengetik esai.</li>
                <li>Jangan keluar dari browser/tab ujian selama mengerjakan agar tidak tercatat sebagai pelanggaran.</li>
                <li>Jika waktu habis, seluruh jawaban yang tersimpan akan dikumpulkan otomatis oleh server.</li>
              </ul>
            )}
          </div>

          {errorMsg && (
            <div
              role="alert"
              className="rounded-xl border border-danger-border bg-danger-soft px-4 py-3 text-sm text-danger"
            >
              <div className="font-bold">Belum Dapat Memulai</div>
              <div className="mt-0.5">{errorMsg}</div>
            </div>
          )}

          {progress && (
            <div
              aria-live="polite"
              className="rounded-2xl border border-brand-border bg-brand-soft/60 p-4 space-y-2.5"
            >
              <div className="flex items-center justify-between gap-2 text-xs font-bold text-brand">
                <span>
                  {progress.phase === 'fetching_pack' && 'Mengunduh paket soal...'}
                  {progress.phase === 'fetching_media' &&
                    `Mengunduh gambar soal (${progress.filesDone}/${progress.filesTotal})...`}
                  {progress.phase === 'starting_timer' && 'Menyiapkan timer ujian...'}
                </span>
                <span className="font-mono">
                  {progress.bytesTotal > 0
                    ? `${formatBytes(progress.bytesDone)} / ${formatBytes(progress.bytesTotal)}`
                    : `${percent}%`}
                </span>
              </div>
              <div className="h-2.5 rounded-full bg-sheet overflow-hidden border border-brand-border/60">
                <div
                  className="h-full bg-brand rounded-full transition-all duration-300"
                  style={{ width: `${percent}%` }}
                />
              </div>
            </div>
          )}

          <div className="space-y-2.5 pt-1">
            <button
              type="button"
              onClick={handleStartFlow}
              disabled={loading}
              className="w-full h-13 rounded-xl bg-brand text-sheet font-bold text-base hover:bg-brand-hover active:translate-y-[1px] disabled:opacity-60 transition shadow-sm"
            >
              {loading
                ? 'Menyiapkan Paket Soal...'
                : isResumingRunning
                  ? 'Lanjutkan Ujian →'
                  : 'Unduh Paket & Mulai Ujian →'}
            </button>
            <p className="text-center text-xs text-ink-3 m-0">
              {isResumingRunning
                ? 'Sesi Anda sedang berjalan. Jawaban sebelumnya akan dimuat kembali otomatis.'
                : 'Timer ujian belum berjalan sampai seluruh soal dan gambar selesai diunduh ke perangkat Anda.'}
            </p>
          </div>
        </section>
      </div>
    </main>
  );
}
