import { useState, type FormEvent } from 'react';
import {
  ApiError,
  isSessionRevokedError,
  joinExamByToken,
  logout,
  type JoinExamResponse,
} from '../lib/api';
import { friendlyErrorMessage } from '../lib/format';
import type { UserSummary } from '../types';

interface StandbyViewProps {
  user: UserSummary;
  deviceId: string;
  onJoinedExam: (res: JoinExamResponse) => void;
  onLoggedOut: () => void;
  onSessionRevoked: (code: string) => void;
}

export function StandbyView({
  user,
  deviceId,
  onJoinedExam,
  onLoggedOut,
  onSessionRevoked,
}: StandbyViewProps) {
  const [token, setToken] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [loggingOut, setLoggingOut] = useState(false);
  const [errorCode, setErrorCode] = useState('');
  const [errorMsg, setErrorMsg] = useState('');

  const handleJoin = async (e: FormEvent) => {
    e.preventDefault();
    if (submitting) return;
    const cleanToken = token.replace(/\s+/g, '').toUpperCase();
    if (!cleanToken) {
      setErrorCode('validation');
      setErrorMsg('Masukkan Token Ujian yang dibagikan pengawas terlebih dahulu.');
      return;
    }

    setSubmitting(true);
    setErrorCode('');
    setErrorMsg('');
    try {
      const res = await joinExamByToken(cleanToken);
      onJoinedExam(res);
    } catch (err) {
      if (isSessionRevokedError(err)) {
        onSessionRevoked(err.code);
        return;
      }
      if (err instanceof ApiError) {
        setErrorCode(err.code);
      } else {
        setErrorCode('unknown');
      }
      setErrorMsg(friendlyErrorMessage(err));
    } finally {
      setSubmitting(false);
    }
  };

  const handleLogout = async () => {
    if (loggingOut || submitting) return;
    setLoggingOut(true);
    try {
      await logout();
    } catch {
      // ignore
    }
    onLoggedOut();
  };

  return (
    <main className="min-h-dvh bg-canvas px-4 sm:px-6 py-5 sm:py-8 bg-[radial-gradient(circle_at_12%_8%,rgba(15,92,110,0.07),transparent_42%),radial-gradient(circle_at_90%_90%,rgba(15,92,110,0.05),transparent_40%)]">
      <div className="w-full max-w-[740px] mx-auto space-y-5">
        {/* Top Identity Bar */}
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
                <span className="font-mono font-semibold text-ink-2">NIS: {user.nis}</span>
                {user.sesi && user.sesi > 0 ? (
                  <span className="px-2 py-0.2 rounded-full text-[11px] font-bold bg-brand-soft border border-brand-border text-brand">
                    Sesi {user.sesi}
                  </span>
                ) : null}
                {user.kelas ? (
                  <span className="px-2 py-0.2 rounded-full text-[11px] font-semibold bg-subtle border border-line text-ink-2">
                    {user.kelas}
                  </span>
                ) : null}
              </div>
            </div>
          </div>

          <button
            type="button"
            onClick={handleLogout}
            disabled={loggingOut || submitting}
            className="shrink-0 h-9 px-3.5 rounded-xl text-xs font-semibold text-ink-2 hover:bg-danger-soft hover:text-danger transition"
          >
            {loggingOut ? 'Keluar...' : 'Keluar Akun'}
          </button>
        </header>

        {/* Standby Main Card */}
        <section
          aria-labelledby="standby-heading"
          className="rounded-2xl bg-sheet border border-line p-6 sm:p-8 shadow-[0_12px_36px_rgba(24,33,44,0.07)] space-y-6"
        >
          <div className="space-y-2">
            <span className="inline-flex items-center gap-2 px-3 py-1 rounded-full text-xs font-bold bg-ok-soft border border-ok-border text-ok">
              <span className="w-2 h-2 rounded-full bg-ok animate-pulse" />
              Mode Standby • Terhubung ke Server Lokal
            </span>
            <h1
              id="standby-heading"
              className="text-2xl sm:text-[1.75rem] font-bold tracking-tight text-ink m-0"
            >
              Assalamu&apos;alaikum, {user.nama}
            </h1>
            <p className="text-sm text-ink-2 leading-relaxed m-0 max-w-[56ch]">
              Akun Anda sudah aktif dan siap mengikuti ujian. Tunggu aba-aba dari pengawas ruang, lalu masukkan <strong>Token Ujian</strong> di bawah ini saat pintu ujian dibuka.
            </p>
          </div>

          {/* Student Info Summary Strip */}
          <div className="grid grid-cols-2 sm:grid-cols-4 gap-2.5 p-3.5 rounded-2xl bg-canvas border border-line">
            <div>
              <div className="text-[11px] font-bold uppercase tracking-wider text-ink-3">NIS</div>
              <div className="font-mono font-bold text-sm text-ink mt-0.5">{user.nis}</div>
            </div>
            <div>
              <div className="text-[11px] font-bold uppercase tracking-wider text-ink-3">
                Kelas / Ruang
              </div>
              <div className="font-bold text-sm text-ink mt-0.5">{user.kelas || '—'}</div>
            </div>
            <div>
              <div className="text-[11px] font-bold uppercase tracking-wider text-ink-3">
                Gelombang
              </div>
              <div className="font-bold text-sm text-brand mt-0.5">
                {user.sesi && user.sesi > 0 ? `Sesi ${user.sesi}` : 'Bebas / Umum'}
              </div>
            </div>
            <div>
              <div className="text-[11px] font-bold uppercase tracking-wider text-ink-3">
                ID Perangkat
              </div>
              <div className="font-mono text-xs font-semibold text-ink-2 mt-0.5 truncate">
                {deviceId}
              </div>
            </div>
          </div>

          {/* Token Entry Box */}
          <div className="p-5 sm:p-6 rounded-2xl bg-brand-soft/60 border border-brand-border space-y-4">
            <div>
              <h2 className="text-base font-bold text-ink m-0">Masukkan Token Ujian</h2>
              <p className="text-xs text-ink-2 mt-1 m-0">
                Ketik 6 huruf/angka Token Ujian yang ditulis atau diumumkan oleh pengawas ruang.
              </p>
            </div>

            {errorMsg && (
              <div
                role="alert"
                className={`rounded-xl border px-4 py-3 text-sm ${
                  errorCode === 'token_closed' ||
                  errorCode === 'token_expired' ||
                  errorCode === 'shift_not_open' ||
                  errorCode === 'exam_not_open'
                    ? 'border-warn-border bg-warn-soft text-warn'
                    : 'border-danger-border bg-danger-soft text-danger'
                }`}
              >
                <div className="font-bold">
                  {errorCode === 'token_expired'
                    ? 'Token Ujian Sudah Kedaluwarsa'
                    : errorCode === 'token_closed'
                      ? 'Pintu Token Masih Tertutup'
                      : errorCode === 'shift_not_open'
                        ? 'Belum Memasuki Jadwal Sesi Anda'
                        : errorCode === 'exam_not_open'
                          ? 'Jadwal Ujian Belum Dibuka'
                          : 'Token Ujian Tidak Valid'}
                </div>
                <div className="mt-0.5">{errorMsg}</div>
              </div>
            )}

            <form onSubmit={handleJoin} className="flex flex-col sm:flex-row gap-3">
              <input
                type="text"
                autoComplete="off"
                autoCapitalize="characters"
                spellCheck={false}
                maxLength={16}
                placeholder="CONTOH: WDY44Y"
                value={token}
                onChange={(e) => setToken(e.target.value.toUpperCase())}
                disabled={submitting}
                required
                aria-label="Token Ujian"
                className="flex-1 h-12 px-4 rounded-xl border-2 border-brand-border bg-[#fffefa] font-mono text-lg font-extrabold tracking-[0.2em] uppercase text-ink placeholder:text-ink-3/60 placeholder:font-normal placeholder:tracking-normal focus:outline-none focus:border-brand focus:ring-4 focus:ring-brand-soft transition"
              />
              <button
                type="submit"
                disabled={submitting}
                className="h-12 px-6 rounded-xl bg-brand text-sheet font-bold text-sm sm:text-base hover:bg-brand-hover active:translate-y-[1px] disabled:opacity-60 transition shadow-sm shrink-0"
              >
                {submitting ? 'Memverifikasi...' : 'Masuk ke Ujian →'}
              </button>
            </form>
          </div>

          {/* Calm Waiting Tips */}
          <div className="rounded-xl bg-canvas border border-line p-4 text-xs text-ink-2 space-y-1.5">
            <div className="font-bold text-ink">Persiapan sebelum ujian dimulai:</div>
            <ul className="list-disc pl-4 space-y-1 m-0">
              <li>Pastikan baterai perangkat cukup dan WiFi ujian tetap terhubung.</li>
              <li>Tetap berada di halaman browser ujian setelah soal dibuka agar tidak tercatat sebagai pelanggaran.</li>
              <li>Timer ujian baru akan mulai berjalan setelah seluruh paket soal &amp; gambar selesai diunduh.</li>
            </ul>
          </div>
        </section>
      </div>
    </main>
  );
}
