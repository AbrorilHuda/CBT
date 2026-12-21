import { useState } from 'react';
import { logout } from '../lib/api';
import type { SessionStatus, UserSummary } from '../types';

interface CompletedViewProps {
  user: UserSummary;
  examTitle: string;
  status: SessionStatus;
  skor?: number;
  needsManualGrading?: boolean;
  onLoggedOut: () => void;
}

export function CompletedView({
  user,
  examTitle,
  status,
  skor,
  needsManualGrading,
  onLoggedOut,
}: CompletedViewProps) {
  const [loggingOut, setLoggingOut] = useState(false);

  const isWaitingEssay = needsManualGrading || status === 'menunggu_koreksi';

  const handleLogout = async () => {
    if (loggingOut) return;
    setLoggingOut(true);
    try {
      await logout();
    } catch {
      // ignore
    }
    onLoggedOut();
  };

  return (
    <main className="page-shell">
      <div className="receipt-wrap">
        <section className="sheet" aria-labelledby="done-heading">
          <div>
            <div className="receipt-brand">
              <img src="/logo.png" alt="Logo Ainul Huda" className="brand-logo-receipt" />
              <div>
                <div className="login-kicker" style={{ marginBottom: 4 }}>
                  CAT Ainul Huda
                </div>
                <span className={`badge ${isWaitingEssay ? 'badge-warn' : 'badge-ok'}`}>
                  {isWaitingEssay ? 'Terkumpul — Menunggu Koreksi Esai' : 'Ujian Selesai & Terkumpul'}
                </span>
              </div>
            </div>
            <h1 id="done-heading" className="sheet-title" style={{ marginTop: 14 }}>
              Terima kasih, {user.nama}
            </h1>
            <p style={{ margin: '6px 0 0', color: 'var(--ink-secondary)', fontSize: '0.95rem' }}>
              Jawaban Anda untuk <strong>{examTitle}</strong> (NIS: {user.nis}) telah diterima dan
              tersimpan aman di server sekolah.
            </p>
          </div>

          {typeof skor === 'number' && (
            <div className="score-panel">
              <span className="meta-label">
                {isWaitingEssay ? 'Skor Sementara (Soal Pilihan Ganda)' : 'Skor Akhir'}
              </span>
              <span className="score-num">
                {Number.isInteger(skor) ? skor : skor.toFixed(1)}
              </span>
              {isWaitingEssay && (
                <span style={{ fontSize: '0.86rem', color: 'var(--ink-secondary)' }}>
                  Ujian ini memuat soal esai. Nilai akhir akan diumumkan setelah guru selesai
                  mengoreksi jawaban esai Anda.
                </span>
              )}
            </div>
          )}

          {typeof skor !== 'number' && (
            <div className="alert alert-ok">
              <span className="alert-title">Status Terverifikasi</span>
              <span>
                {isWaitingEssay
                  ? 'Seluruh jawaban Anda sudah terkumpul dan sedang menunggu koreksi manual guru untuk soal esai.'
                  : 'Seluruh jawaban Anda sudah terkumpul dan tercatat selesai di server.'}
              </span>
            </div>
          )}

          <p className="cta-note">
            Silakan keluar dari akun Anda apabila perangkat ini digunakan bersama peserta sesi
            berikutnya.
          </p>

          <button
            type="button"
            className="btn btn-primary btn-block"
            style={{ minHeight: 48 }}
            onClick={handleLogout}
            disabled={loggingOut}
          >
            {loggingOut ? 'Sedang Keluar...' : 'Keluar & Selesai'}
          </button>
        </section>
      </div>
    </main>
  );
}
