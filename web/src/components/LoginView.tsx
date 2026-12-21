import { useEffect, useState, type FormEvent } from 'react';
import { ApiError, loginStudent } from '../lib/api';
import { getLastNIS, saveLastNIS } from '../lib/device';
import { friendlyErrorMessage } from '../lib/format';
import type { LoginResponse } from '../types';

interface LoginViewProps {
  deviceId: string;
  onSuccess: (res: LoginResponse) => void;
}

export function LoginView({ deviceId, onSuccess }: LoginViewProps) {
  const [nis, setNis] = useState(() => getLastNIS());
  const [pin, setPin] = useState('');
  const [token, setToken] = useState('');
  const [showPin, setShowPin] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [errorCode, setErrorCode] = useState('');
  const [errorMsg, setErrorMsg] = useState('');
  const [lockoutSec, setLockoutSec] = useState(0);

  useEffect(() => {
    if (lockoutSec <= 0) return;
    const id = window.setInterval(() => {
      setLockoutSec((prev) => (prev <= 1 ? 0 : prev - 1));
    }, 1000);
    return () => window.clearInterval(id);
  }, [lockoutSec]);

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    if (submitting || lockoutSec > 0) return;

    const cleanNis = nis.trim();
    const cleanPin = pin.trim().toUpperCase();
    const cleanToken = token.trim().toUpperCase();

    if (!cleanNis || !cleanPin || !cleanToken) {
      setErrorCode('validation');
      setErrorMsg('Lengkapi NIS, PIN kartu ujian, dan Token Ujian terlebih dahulu.');
      return;
    }

    setSubmitting(true);
    setErrorCode('');
    setErrorMsg('');

    try {
      const res = await loginStudent({
        nis: cleanNis,
        pin: cleanPin,
        token_ujian: cleanToken,
        device_id: deviceId,
      });
      saveLastNIS(cleanNis);
      onSuccess(res);
    } catch (err) {
      if (err instanceof ApiError) {
        setErrorCode(err.code);
        if (err.code === 'rate_limited' && err.retryAfterSeconds) {
          setLockoutSec(err.retryAfterSeconds);
        }
      } else {
        setErrorCode('unknown');
      }
      setErrorMsg(friendlyErrorMessage(err));
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <main className="min-h-dvh bg-canvas flex items-center justify-center p-4 sm:p-6 lg:p-8 bg-[radial-gradient(circle_at_12%_10%,rgba(15,92,110,0.08),transparent_42%),radial-gradient(circle_at_88%_92%,rgba(15,92,110,0.06),transparent_40%)]">
      <div className="w-full max-w-[960px] grid grid-cols-1 md:grid-cols-[1.06fr_1fr] rounded-[22px] overflow-hidden border border-line bg-sheet shadow-[0_24px_56px_rgba(24,33,44,0.11),0_2px_8px_rgba(24,33,44,0.04)]">
        {/* Left Institutional Guide */}
        <aside
          className="hidden md:flex flex-col justify-between gap-7 p-9 lg:p-11 bg-gradient-to-br from-brand-deep via-brand to-[#136c80] text-[#f6f4ef] relative overflow-hidden"
          aria-label="Panduan singkat ujian"
        >
          <div
            className="pointer-events-none absolute inset-0 opacity-[0.08]"
            style={{
              backgroundImage: 'radial-gradient(#ffffff 1px, transparent 1px)',
              backgroundSize: '22px 22px',
            }}
          />

          <div className="relative z-10">
            <div className="flex items-center gap-3.5">
              <div className="w-14 h-14 rounded-2xl bg-white/15 border border-white/25 flex items-center justify-center p-1.5 shrink-0">
                <img
                  src="/logo.png"
                  alt="Logo Ainul Huda"
                  className="w-full h-full object-contain"
                />
              </div>
              <div>
                <div className="text-[11px] font-bold uppercase tracking-[0.09em] text-[#b8dfe7]">
                  Pondok Pesantren Ainul Huda
                </div>
                <div className="text-lg font-bold tracking-tight mt-0.5">CAT Ainul Huda</div>
              </div>
            </div>

            <h1 className="mt-6 mb-2.5 text-[1.9rem] font-bold leading-[1.18] tracking-tight">
              Siap mengerjakan ujian dengan tenang.
            </h1>
            <p className="text-[0.92rem] text-[#f6f4ef]/85 leading-relaxed max-w-[36ch]">
              Sistem berjalan di jaringan sekolah lokal. Setiap jawaban tersimpan otomatis di perangkat Anda dan disinkronkan ke server ruang.
            </p>

            <ol className="mt-6 space-y-3.5 list-none p-0">
              {[
                <>
                  Masukkan <strong>NIS</strong> dan <strong>PIN 8 karakter</strong> sesuai kartu ujian Anda.
                </>,
                <>
                  Isi <strong>Token Ujian</strong> yang dibagikan oleh pengawas ruang.
                </>,
                <>
                  Waktu ujian baru berjalan setelah seluruh soal &amp; gambar selesai diunduh.
                </>,
              ].map((content, idx) => (
                <li
                  key={idx}
                  className="flex items-start gap-3 text-[0.88rem] text-[#f6f4ef]/95 leading-snug"
                >
                  <span className="w-6 h-6 rounded-full bg-white/18 border border-white/30 flex items-center justify-center text-xs font-bold shrink-0 mt-0.5">
                    {idx + 1}
                  </span>
                  <span>{content}</span>
                </li>
              ))}
            </ol>
          </div>

          <div className="relative z-10 pt-4 border-t border-white/15 text-xs text-[#f6f4ef]/80 leading-relaxed">
            Mengalami kendala perangkat? Tunjukkan ID perangkat di bawah formulir kepada pengawas ruang.
          </div>
        </aside>

        {/* Right Student Sign-In Form */}
        <section
          className="p-6 sm:p-9 lg:p-11 flex flex-col justify-center gap-5"
          aria-labelledby="login-heading"
        >
          <div className="flex md:hidden items-center gap-3 pb-3.5 border-b border-line">
            <img src="/logo.png" alt="Logo Ainul Huda" className="w-11 h-11 object-contain" />
            <div>
              <div className="text-[11px] font-bold uppercase tracking-wider text-brand">
                Pondok Pesantren Ainul Huda
              </div>
              <div className="font-bold text-ink text-base leading-tight">CAT Ainul Huda</div>
            </div>
          </div>

          <div>
            <span className="inline-block text-[11px] font-bold uppercase tracking-[0.08em] text-brand">
              Portal Peserta
            </span>
            <h2 id="login-heading" className="mt-1 text-2xl font-bold tracking-tight text-ink">
              Masuk Peserta Ujian
            </h2>
            <p className="mt-1 text-sm text-ink-2">
              Gunakan data pada kartu ujian dan token dari pengawas ruang.
            </p>
          </div>

          {errorMsg && (
            <div
              role="alert"
              className={`rounded-xl border px-4 py-3 text-sm ${
                errorCode === 'needs_release' || errorCode === 'shift_not_open'
                  ? 'border-warn-border bg-warn-soft text-warn'
                  : 'border-danger-border bg-danger-soft text-danger'
              }`}
            >
              <div className="font-bold">
                {errorCode === 'needs_release'
                  ? 'Perlu Release Sesi oleh Pengawas'
                  : errorCode === 'shift_not_open'
                    ? 'Bukan Jadwal Sesi Anda'
                    : errorCode === 'rate_limited'
                      ? 'Login Ditunda Sementara'
                      : 'Gagal Masuk'}
              </div>
              <div className="mt-0.5">{errorMsg}</div>
            </div>
          )}

          <form onSubmit={handleSubmit} className="space-y-4">
            <div className="space-y-1.5">
              <label htmlFor="nis" className="block text-sm font-semibold text-ink">
                Nomor Induk Siswa (NIS)
              </label>
              <input
                id="nis"
                name="nis"
                type="text"
                autoComplete="username"
                autoCapitalize="characters"
                spellCheck={false}
                placeholder="Contoh: NIS0001"
                value={nis}
                onChange={(e) => setNis(e.target.value)}
                disabled={submitting}
                required
                className="w-full h-11 px-3.5 rounded-xl border border-line-strong bg-[#fffefa] text-sm text-ink placeholder:text-ink-3/70 focus:outline-none focus:border-brand focus:ring-4 focus:ring-brand-soft transition"
              />
            </div>

            <div className="space-y-1.5">
              <label htmlFor="pin" className="block text-sm font-semibold text-ink">
                PIN Kartu Ujian (8 Karakter)
              </label>
              <div className="relative flex items-center">
                <input
                  id="pin"
                  name="pin"
                  type={showPin ? 'text' : 'password'}
                  autoComplete="current-password"
                  autoCapitalize="characters"
                  spellCheck={false}
                  maxLength={12}
                  placeholder="••••••••"
                  value={pin}
                  onChange={(e) => setPin(e.target.value.toUpperCase())}
                  disabled={submitting}
                  required
                  className="w-full h-11 pl-3.5 pr-16 rounded-xl border border-line-strong bg-[#fffefa] font-mono font-bold tracking-[0.12em] uppercase text-sm text-ink placeholder:text-ink-3/70 focus:outline-none focus:border-brand focus:ring-4 focus:ring-brand-soft transition"
                />
                <button
                  type="button"
                  onClick={() => setShowPin((v) => !v)}
                  aria-label={showPin ? 'Sembunyikan PIN' : 'Tampilkan PIN'}
                  className="absolute right-2 px-2.5 py-1.5 rounded-lg text-xs font-bold text-brand hover:bg-brand-soft transition"
                >
                  {showPin ? 'Tutup' : 'Lihat'}
                </button>
              </div>
              <p className="text-[11px] text-ink-3 m-0">
                PIN tidak memakai angka 0/1 atau huruf O/I untuk mencegah salah baca.
              </p>
            </div>

            <div className="space-y-1.5">
              <label htmlFor="token" className="block text-sm font-semibold text-ink">
                Token Ujian
              </label>
              <input
                id="token"
                name="token"
                type="text"
                autoComplete="off"
                autoCapitalize="characters"
                spellCheck={false}
                maxLength={16}
                placeholder="Contoh: KZK97C"
                value={token}
                onChange={(e) => setToken(e.target.value.toUpperCase())}
                disabled={submitting}
                required
                className="w-full h-11 px-3.5 rounded-xl border border-line-strong bg-[#fffefa] font-mono font-bold tracking-[0.14em] uppercase text-sm text-ink placeholder:text-ink-3/70 focus:outline-none focus:border-brand focus:ring-4 focus:ring-brand-soft transition"
              />
            </div>

            <button
              type="submit"
              disabled={submitting || lockoutSec > 0}
              className="w-full h-12 rounded-xl bg-brand text-sheet font-bold text-base hover:bg-brand-hover active:translate-y-[1px] disabled:opacity-60 transition shadow-sm mt-1"
            >
              {submitting
                ? 'Memeriksa akun...'
                : lockoutSec > 0
                  ? `Tunggu ${lockoutSec} detik...`
                  : 'Masuk ke Ruang Ujian'}
            </button>
          </form>

          <div className="pt-4 border-t border-line flex flex-wrap items-center justify-between gap-2 text-xs text-ink-3">
            <span>
              ID Perangkat:{' '}
              <code className="font-mono bg-subtle px-1.5 py-0.5 rounded text-ink">{deviceId}</code>
            </span>
            <span className="inline-flex items-center gap-1.5">
              <span className="w-1.5 h-1.5 rounded-full bg-ok" />
              Terhubung ke server lokal
            </span>
          </div>
        </section>
      </div>
    </main>
  );
}
