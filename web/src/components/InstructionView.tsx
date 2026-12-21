import { useState } from 'react';
import {
  isSessionRevokedError,
  logout,
  markReady,
  preloadMediaAsset,
  startExam,
} from '../lib/api';
import { formatBytes, formatDurationLabel, formatExamWindow, friendlyErrorMessage } from '../lib/format';
import { unlockAudio } from '../lib/sound';
import type { ExamInfo, MeSessionSummary, ReadyResponse, StartResponse, UserSummary } from '../types';
import { MathContent } from './MathContent';

interface InstructionViewProps {
  user: UserSummary;
  exam: ExamInfo;
  existingSession?: MeSessionSummary;
  onExamReady: (start: StartResponse, ready: ReadyResponse) => void;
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
  onLoggedOut,
  onSessionRevoked,
}: InstructionViewProps) {
  const [loading, setLoading] = useState(false);
  const [loggingOut, setLoggingOut] = useState(false);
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

        // Preload up to 3 media files concurrently for fast WiFi throughput without flooding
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
          // Browsers may reject fullscreen if async gap was long; ExamWorkspace offers 1-tap button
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

  const handleLogout = async () => {
    if (loggingOut || loading) return;
    setLoggingOut(true);
    try {
      await logout();
    } catch {
      // ignore network error on logout; clear client state anyway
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
    <main className="page-shell">
      <div className="instruction-wrap">
        <header className="student-topbar">
          <div className="topbar-brand-student">
            <img src="/logo.png" alt="Logo Ainul Huda" className="brand-logo-topbar" />
            <div className="student-identity">
              <span className="student-name">{user.nama}</span>
              <span className="student-nis">
                CAT Ainul Huda • NIS: {user.nis}
                {user.sesi && user.sesi > 0 ? ` • Sesi ${user.sesi}` : ''}
                {user.kelas ? ` • ${user.kelas}` : ''}
              </span>
            </div>
          </div>
          <button
            type="button"
            className="btn btn-ghost"
            onClick={handleLogout}
            disabled={loading || loggingOut}
          >
            {loggingOut ? 'Keluar...' : 'Keluar Akun'}
          </button>
        </header>

        <section className="sheet" aria-labelledby="exam-title">
          <div>
            <span className="badge badge-accent" style={{ marginBottom: 10 }}>
              {isResumingRunning ? 'Sesi Sedang Berjalan' : 'Persiapan Ujian'}
            </span>
            <h1 id="exam-title" className="sheet-title">
              {exam.judul}
            </h1>
          </div>

          <div className="exam-meta-strip">
            <div className="meta-item">
              <span className="meta-label">Durasi Pengerjaan</span>
              <span className="meta-value">{formatDurationLabel(exam.durasi_detik)}</span>
            </div>
            <div className="meta-item">
              <span className="meta-label">Jadwal Jendela Ujian</span>
              <span className="meta-value">{formatExamWindow(exam.mulai, exam.selesai)}</span>
            </div>
            {existingSession && (
              <div className="meta-item">
                <span className="meta-label">Status Sesi</span>
                <span className="meta-value">
                  {existingSession.status === 'berjalan'
                    ? 'Berjalan (lanjutkan)'
                    : 'Menunggu paket siap'}
                </span>
              </div>
            )}
          </div>

          <div className="rules-box">
            <h3>Aturan &amp; Petunjuk Pengerjaan</h3>
            {exam.aturan ? (
              <MathContent html={exam.aturan} />
            ) : (
              <ul>
                <li>Pastikan perangkat terhubung ke WiFi ujian selama pengerjaan.</li>
                <li>Jawaban disimpan otomatis setiap kali Anda memilih opsi atau mengetik esai.</li>
                <li>Timer baru berjalan setelah paket soal dan gambar selesai diunduh.</li>
              </ul>
            )}
          </div>

          {errorMsg && (
            <div className="alert alert-error" role="alert">
              <span className="alert-title">Gagal Menyiapkan Paket Ujian</span>
              <span>{errorMsg}</span>
            </div>
          )}

          {progress && (
            <div className="preload-box" role="status" aria-live="polite">
              <div className="preload-status">
                <span>
                  {progress.phase === 'fetching_pack' && 'Mengunduh paket soal...'}
                  {progress.phase === 'fetching_media' &&
                    `Mengunduh gambar soal (${progress.filesDone}/${progress.filesTotal})`}
                  {progress.phase === 'starting_timer' && 'Menyiapkan ruang ujian & memulai timer...'}
                </span>
                <span>
                  {progress.phase === 'fetching_media' && progress.bytesTotal > 0
                    ? `${formatBytes(progress.bytesDone)} / ${formatBytes(progress.bytesTotal)}`
                    : `${percent}%`}
                </span>
              </div>
              <div className="progress-track">
                <div className="progress-fill" style={{ width: `${percent}%` }} />
              </div>
            </div>
          )}

          <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
            <button
              type="button"
              className="btn btn-primary btn-block"
              style={{ minHeight: 52, fontSize: '1rem' }}
              onClick={handleStartFlow}
              disabled={loading}
            >
              {loading
                ? 'Sedang Menyiapkan Paket...'
                : isResumingRunning
                  ? 'Lanjutkan Mengerjakan Ujian'
                  : 'Unduh Paket & Mulai Ujian'}
            </button>
            {!isResumingRunning && (
              <p className="cta-note">
                Timer ujian <strong>belum berjalan</strong> selama proses unduh paket. Jika WiFi
                terputus saat mengunduh, Anda dapat mencoba lagi tanpa kehilangan waktu.
              </p>
            )}
          </div>
        </section>
      </div>
    </main>
  );
}
