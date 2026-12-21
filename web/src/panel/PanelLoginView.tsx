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
    <main className="panel-auth-shell">
      <div className="panel-auth-frame">
        {/* Left Institutional Showcase */}
        <aside className="panel-auth-aside">
          <div>
            <div className="panel-auth-crest">
              <div className="panel-auth-logo">
                <img src="/logo.png" alt="Logo Pondok Pesantren Ainul Huda" />
              </div>
              <div>
                <div className="panel-auth-org">Pondok Pesantren Ainul Huda</div>
                <div className="panel-auth-app">CAT Ainul Huda • Portal Staf</div>
              </div>
            </div>

            <h1 className="panel-auth-hero">Kelola ujian pesantren dengan tenang &amp; tertib.</h1>
            <p className="panel-auth-lead">
              Satu panel terpadu untuk menyusun bank soal, membagi sesi gelombang, memantau ruang ujian secara langsung, dan mengoreksi nilai.
            </p>

            <div className="panel-role-list">
              <div className="panel-role-item">
                <span className="panel-role-tag">Admin</span>
                <span>Pengaturan penuh, manajemen staf, serta backup &amp; restore database.</span>
              </div>
              <div className="panel-role-item">
                <span className="panel-role-tag">Guru</span>
                <span>Editor soal visual ramah awam, koreksi esai, dan rekap nilai Excel.</span>
              </div>
              <div className="panel-role-item">
                <span className="panel-role-tag">Proktor</span>
                <span>Buka/tutup token, pantau live anti-curang, cetak kartu &amp; buka kunci.</span>
              </div>
            </div>
          </div>

          <div className="panel-auth-aside-foot">
            <span className="status-dot-live" aria-hidden="true" />
            <span>Berjalan 100% offline • Khusus jaringan lokal pengelola</span>
          </div>
        </aside>

        {/* Right Staff Sign-In Form */}
        <section className="panel-auth-form-pane" aria-labelledby="panel-login-heading">
          <div className="panel-auth-mobile-brand">
            <img src="/logo.png" alt="Logo Ainul Huda" />
            <div>
              <span className="login-kicker">Pondok Pesantren Ainul Huda</span>
              <div style={{ fontWeight: 700, fontSize: '0.96rem' }}>CAT Ainul Huda</div>
            </div>
          </div>

          <div>
            <span className="login-kicker">Akses Pengelola</span>
            <h2 id="panel-login-heading" className="panel-auth-title">
              Masuk Panel Admin &amp; Proktor
            </h2>
            <p className="panel-auth-sub">
              Gunakan akun staf yang terdaftar (Admin, Guru, atau Proktor).
            </p>
          </div>

          {needsSetup && (
            <div className="alert alert-warn" role="status" style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
              <div>
                <span className="alert-title">Database Masih Kosong (Belum Ada Admin)</span>
                <div>Buat akun Administrator pertama terlebih dahulu melalui Wizard Setup Awal.</div>
              </div>
              <div>
                <a
                  href="/setup"
                  className="btn btn-primary btn-sm"
                  style={{ textDecoration: 'none' }}
                >
                  Buka Wizard Setup Awal →
                </a>
              </div>
            </div>
          )}

          {error && (
            <div className="alert alert-error" role="alert">
              <span className="alert-title">Tidak Dapat Masuk</span>
              <span>{error}</span>
            </div>
          )}

          <form onSubmit={handleSubmit} style={{ display: 'flex', flexDirection: 'column', gap: 15 }}>
            <div className="field">
              <label htmlFor="p-nis">Username Staf</label>
              <input
                id="p-nis"
                className="input"
                type="text"
                autoComplete="username"
                placeholder="Contoh: admin / guru1 / proktor1"
                value={nis}
                onChange={(e) => setNis(e.target.value)}
                required
              />
            </div>

            <div className="field">
              <label htmlFor="p-pw">Password</label>
              <div className="input-wrap">
                <input
                  id="p-pw"
                  className="input input-with-action"
                  type={showPw ? 'text' : 'password'}
                  autoComplete="current-password"
                  placeholder="Masukkan password staf"
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                  required
                />
                <button
                  type="button"
                  className="input-action-btn"
                  onClick={() => setShowPw((v) => !v)}
                >
                  {showPw ? 'Tutup' : 'Lihat'}
                </button>
              </div>
            </div>

            <button
              type="submit"
              className="btn btn-primary btn-block"
              style={{ minHeight: 48, marginTop: 4 }}
              disabled={busy}
            >
              {busy ? 'Memeriksa kredensial...' : 'Masuk ke Panel Pengelola'}
            </button>
          </form>

          <div className="panel-auth-foot">
            <span style={{ color: 'var(--ink-muted)' }}>Peserta santri masuk di halaman ujian</span>
            <a href="/" className="panel-auth-back">
              ← Halaman Ujian Murid
            </a>
          </div>
        </section>
      </div>
    </main>
  );
}
