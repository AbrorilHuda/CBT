import { useState } from 'react';
import { leaveExamToStandby, logout } from '../lib/api';
import type { SessionStatus, UserSummary } from '../types';

interface CompletedViewProps {
  user: UserSummary;
  examTitle: string;
  status: SessionStatus;
  skor?: number;
  needsManualGrading?: boolean;
  onBackToStandby: () => void;
  onLoggedOut: () => void;
}

export function CompletedView({
  user,
  examTitle,
  status,
  skor,
  needsManualGrading,
  onBackToStandby,
  onLoggedOut,
}: CompletedViewProps) {
  const [loggingOut, setLoggingOut] = useState(false);
  const [returningStandby, setReturningStandby] = useState(false);

  const isWaitingEssay = needsManualGrading || status === 'menunggu_koreksi';

  const handleStandby = async () => {
    if (returningStandby || loggingOut) return;
    setReturningStandby(true);
    try {
      await leaveExamToStandby();
    } catch {
      // ignore
    }
    onBackToStandby();
  };

  const handleLogout = async () => {
    if (loggingOut || returningStandby) return;
    setLoggingOut(true);
    try {
      await logout();
    } catch {
      // ignore
    }
    onLoggedOut();
  };

  return (
    <main className="min-h-dvh bg-canvas flex items-center justify-center p-4 sm:p-6">
      <div className="w-full max-w-[580px]">
        <section
          aria-labelledby="done-heading"
          className="rounded-2xl bg-sheet border border-line p-6 sm:p-8 shadow-[0_16px_42px_rgba(24,33,44,0.08)] space-y-6"
        >
          <div className="space-y-4">
            <div className="flex items-center gap-3.5">
              <div className="w-13 h-13 rounded-2xl bg-brand-soft border border-brand-border flex items-center justify-center p-1.5 shrink-0">
                <img src="/logo.png" alt="Logo Ainul Huda" className="w-full h-full object-contain" />
              </div>
              <div>
                <div className="text-[11px] font-bold uppercase tracking-wider text-brand mb-1">
                  CAT Ainul Huda
                </div>
                <span
                  className={`inline-flex items-center px-3 py-0.5 rounded-full text-xs font-bold border ${
                    isWaitingEssay
                      ? 'bg-warn-soft border-warn-border text-warn'
                      : 'bg-ok-soft border-ok-border text-ok'
                  }`}
                >
                  {isWaitingEssay
                    ? 'Terkumpul — Menunggu Koreksi Esai'
                    : 'Ujian Selesai & Terkumpul'}
                </span>
              </div>
            </div>

            <div>
              <h1
                id="done-heading"
                className="text-2xl sm:text-[1.7rem] font-bold tracking-tight text-ink m-0"
              >
                Terima kasih, {user.nama}
              </h1>
              <p className="mt-1.5 text-sm text-ink-2 leading-relaxed m-0">
                Jawaban Anda untuk <strong className="text-ink">{examTitle}</strong> (NIS:{' '}
                <span className="font-mono font-semibold">{user.nis}</span>) telah diterima dan tersimpan aman di server sekolah.
              </p>
            </div>
          </div>

          {typeof skor === 'number' ? (
            <div className="p-5 rounded-2xl bg-subtle/80 border border-line space-y-1.5">
              <div className="text-xs font-bold uppercase tracking-wider text-ink-3">
                {isWaitingEssay ? 'Skor Sementara (Soal Pilihan Ganda)' : 'Skor Akhir'}
              </div>
              <div className="text-4xl sm:text-5xl font-extrabold tracking-tight tabular-nums text-brand">
                {Number.isInteger(skor) ? skor : skor.toFixed(1)}
              </div>
              {isWaitingEssay && (
                <p className="text-xs text-ink-2 pt-1 m-0 leading-relaxed">
                  Ujian ini memuat soal esai. Nilai akhir akan diumumkan setelah guru selesai mengoreksi jawaban esai Anda.
                </p>
              )}
            </div>
          ) : (
            <div className="rounded-xl border border-ok-border bg-ok-soft px-4 py-3.5 text-sm text-ok">
              <div className="font-bold">Status Terverifikasi</div>
              <div className="mt-0.5 text-ink-2">
                {isWaitingEssay
                  ? 'Seluruh jawaban Anda sudah terkumpul dan sedang menunggu koreksi manual guru untuk soal esai.'
                  : 'Seluruh jawaban Anda sudah terkumpul dan tercatat selesai di server.'}
              </div>
            </div>
          )}

          <p className="text-xs text-ink-3 text-center m-0">
            Jika masih ada mata pelajaran berikutnya, kembali ke Ruang Standby. Jika perangkat dipakai bergantian, klik Keluar Akun.
          </p>

          <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
            <button
              type="button"
              onClick={handleStandby}
              disabled={returningStandby || loggingOut}
              className="h-12 px-4 rounded-xl border border-line-strong bg-sheet text-sm font-bold text-ink hover:bg-subtle disabled:opacity-60 transition"
            >
              {returningStandby ? 'Memuat...' : 'Kembali ke Ruang Standby'}
            </button>
            <button
              type="button"
              onClick={handleLogout}
              disabled={loggingOut || returningStandby}
              className="h-12 px-4 rounded-xl bg-brand text-sheet text-sm font-bold hover:bg-brand-hover disabled:opacity-60 transition"
            >
              {loggingOut ? 'Sedang Keluar...' : 'Keluar Akun'}
            </button>
          </div>
        </section>
      </div>
    </main>
  );
}
