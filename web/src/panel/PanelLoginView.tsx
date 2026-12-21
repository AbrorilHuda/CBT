import { useEffect, useState, type FormEvent } from 'react';
import { ApiError } from '../lib/api';
import type { UserSummary } from '../types';
import { panelApi } from './panelApi';

interface PanelLoginViewProps {
  onSuccess: (user: UserSummary) => void;
}

export function PanelLoginView({ onSuccess }: PanelLoginViewProps) {
  const [nis, setNis] = useState('admin');
  const [password, setPassword] = useState('');
  const [showPw, setShowPw] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [needsSetup, setNeedsSetup] = useState(false);

  useEffect(() => {
    let active = true;
    panelApi
      .getSetupStatus()
      .then((res) => {
        if (active && res.needs_setup) {
          setNeedsSetup(true);
        }
      })
      .catch(() => {
        // ignore if CIDR blocked or unreachable
      });
    return () => {
      active = false;
    };
  }, []);

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    if (busy) return;
    setBusy(true);
    setError('');
    try {
      const res = await panelApi.loginStaff(nis.trim(), password);
      if (res.user.role === 'murid') {
        setError('Akun peserta santri tidak dapat masuk ke Panel Pengelola. Gunakan Halaman Murid.');
        setBusy(false);
        return;
      }
      onSuccess(res.user);
    } catch (err) {
      if (err instanceof ApiError) {
        if (err.code === 'admin_cidr_denied') {
          setError(
            'Akses ditolak: Panel Pengelola hanya boleh dibuka dari laptop server atau IP yang diizinkan.',
          );
        } else if (err.code === 'rate_limited') {
          setError('Terlalu banyak percobaan gagal. Silakan tunggu sebentar lalu coba lagi.');
        } else {
          setError(
            'Username atau password tidak cocok. Pastikan akun memiliki peran admin, guru, atau proktor.',
          );
        }
      } else {
        setError('Gagal menghubungi server CAT. Pastikan server lokal sedang menyala.');
      }
      setBusy(false);
    }
  };

  return (
    <main className="min-h-dvh bg-canvas flex items-center justify-center p-4 sm:p-6 lg:p-8 bg-[radial-gradient(circle_at_12%_10%,rgba(15,92,110,0.08),transparent_42%),radial-gradient(circle_at_88%_92%,rgba(15,92,110,0.06),transparent_40%)]">
      <div className="w-full max-w-[960px] grid grid-cols-1 md:grid-cols-[1.06fr_1fr] rounded-[22px] overflow-hidden border border-line bg-sheet shadow-[0_24px_56px_rgba(24,33,44,0.11),0_2px_8px_rgba(24,33,44,0.04)]">
        {/* Left Institutional Showcase */}
        <aside className="hidden md:flex flex-col justify-between gap-7 p-9 lg:p-11 bg-gradient-to-br from-brand-deep via-brand to-[#136c80] text-[#f6f4ef] relative overflow-hidden">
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
                  alt="Logo Pondok Pesantren Ainul Huda"
                  className="w-full h-full object-contain"
                />
              </div>
              <div>
                <div className="text-[11px] font-bold uppercase tracking-[0.09em] text-[#b8dfe7]">
                  Pondok Pesantren Ainul Huda
                </div>
                <div className="text-lg font-bold tracking-tight mt-0.5">
                  CAT Ainul Huda • Portal Staf
                </div>
              </div>
            </div>

            <h1 className="mt-6 mb-2.5 text-[1.85rem] font-bold leading-[1.18] tracking-tight">
              Kelola ujian pesantren dengan tenang &amp; tertib.
            </h1>
            <p className="text-[0.92rem] text-[#f6f4ef]/85 leading-relaxed max-w-[36ch]">
              Satu ruang kerja lokal untuk menyusun bank soal, mengatur sesi gelombang 24 jam, memantau pengawasan live, dan mengoreksi nilai.
            </p>

            <div className="mt-6 space-y-2.5">
              {[
                {
                  role: 'Admin',
                  desc: 'Pengaturan penuh, akun staf, serta backup & restore database live.',
                },
                {
                  role: 'Guru',
                  desc: 'Editor soal visual ramah awam, koreksi esai, dan ekspor nilai Excel.',
                },
                {
                  role: 'Proktor',
                  desc: 'Kontrol pintu token, pantau anti-curang live, cetak kartu & buka kunci.',
                },
              ].map((item) => (
                <div
                  key={item.role}
                  className="flex items-start gap-3 px-3.5 py-2.5 rounded-xl bg-white/[0.08] border border-white/15 text-[0.84rem] text-[#f6f4ef]/95"
                >
                  <span className="shrink-0 min-w-[68px] text-center text-[11px] font-bold uppercase tracking-wider px-2.5 py-1 rounded-full bg-white/20 text-white">
                    {item.role}
                  </span>
                  <span className="leading-snug">{item.desc}</span>
                </div>
              ))}
            </div>
          </div>

          <div className="relative z-10 pt-4 border-t border-white/15 flex items-center gap-2.5 text-xs text-[#f6f4ef]/80">
            <span className="w-2 h-2 rounded-full bg-[#5ce1a8] shadow-[0_0_0_3px_rgba(92,225,168,0.25)] shrink-0" />
            <span>Berjalan 100% offline • Khusus jaringan lokal pengelola</span>
          </div>
        </aside>

        {/* Right Staff Sign-In Form */}
        <section
          className="p-6 sm:p-9 lg:p-11 flex flex-col justify-center gap-5"
          aria-labelledby="panel-login-heading"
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
              Akses Pengelola
            </span>
            <h2
              id="panel-login-heading"
              className="mt-1 text-2xl font-bold tracking-tight text-ink"
            >
              Masuk Panel Admin &amp; Proktor
            </h2>
            <p className="mt-1 text-sm text-ink-2">
              Gunakan akun staf yang terdaftar (Admin, Guru, atau Proktor).
            </p>
          </div>

          {needsSetup && (
            <div
              role="status"
              className="rounded-xl border border-warn-border bg-warn-soft/80 px-4 py-3.5 text-sm text-warn space-y-2.5"
            >
              <div>
                <div className="font-bold">Database Masih Kosong (Belum Ada Admin)</div>
                <div className="text-ink-2 mt-0.5">
                  Buat akun Administrator pertama terlebih dahulu melalui Wizard Setup Awal.
                </div>
              </div>
              <a
                href="/setup"
                className="inline-flex items-center gap-1.5 px-3.5 py-2 rounded-lg bg-brand text-sheet font-semibold text-xs hover:bg-brand-hover transition no-underline"
              >
                Buka Wizard Setup Awal →
              </a>
            </div>
          )}

          {error && (
            <div
              role="alert"
              className="rounded-xl border border-danger-border bg-danger-soft px-4 py-3 text-sm text-danger"
            >
              <div className="font-bold">Tidak Dapat Masuk</div>
              <div className="mt-0.5">{error}</div>
            </div>
          )}

          <form onSubmit={handleSubmit} className="space-y-4">
            <div className="space-y-1.5">
              <label htmlFor="p-nis" className="block text-sm font-semibold text-ink">
                Username Staf
              </label>
              <input
                id="p-nis"
                type="text"
                autoComplete="username"
                placeholder="Contoh: admin / guru1 / proktor1"
                value={nis}
                onChange={(e) => setNis(e.target.value)}
                required
                className="w-full h-11 px-3.5 rounded-xl border border-line-strong bg-[#fffefa] text-sm text-ink placeholder:text-ink-3/70 focus:outline-none focus:border-brand focus:ring-4 focus:ring-brand-soft transition"
              />
            </div>

            <div className="space-y-1.5">
              <label htmlFor="p-pw" className="block text-sm font-semibold text-ink">
                Password
              </label>
              <div className="relative flex items-center">
                <input
                  id="p-pw"
                  type={showPw ? 'text' : 'password'}
                  autoComplete="current-password"
                  placeholder="Masukkan password staf"
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                  required
                  className="w-full h-11 pl-3.5 pr-16 rounded-xl border border-line-strong bg-[#fffefa] text-sm text-ink placeholder:text-ink-3/70 focus:outline-none focus:border-brand focus:ring-4 focus:ring-brand-soft transition"
                />
                <button
                  type="button"
                  onClick={() => setShowPw((v) => !v)}
                  className="absolute right-2 px-2.5 py-1.5 rounded-lg text-xs font-bold text-brand hover:bg-brand-soft transition"
                >
                  {showPw ? 'Tutup' : 'Lihat'}
                </button>
              </div>
            </div>

            <button
              type="submit"
              disabled={busy}
              className="w-full h-12 rounded-xl bg-brand text-sheet font-bold text-sm hover:bg-brand-hover active:translate-y-[1px] disabled:opacity-60 transition shadow-sm"
            >
              {busy ? 'Memeriksa kredensial...' : 'Masuk ke Panel Pengelola'}
            </button>
          </form>

          <div className="pt-4 border-t border-line flex flex-wrap items-center justify-between gap-2 text-xs">
            <span className="text-ink-3">Peserta santri masuk di halaman ujian</span>
            <a href="/" className="font-bold text-brand hover:underline no-underline">
              ← Halaman Ujian Murid
            </a>
          </div>
        </section>
      </div>
    </main>
  );
}
