import { useState, type FormEvent } from 'react';
import { ApiError } from '../lib/api';
import { panelApi } from './panelApi';
import type { UserSummary } from '../types';

interface PanelLoginViewProps {
  onSuccess: (user: UserSummary) => void;
}

export function PanelLoginView({ onSuccess }: PanelLoginViewProps) {
  const [nis, setNis] = useState('admin');
  const [password, setPassword] = useState('');
  const [showPw, setShowPw] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    if (busy) return;
    setBusy(true);
    setError('');
    try {
      const res = await panelApi.loginStaff(nis.trim(), password);
      if (res.user.role === 'murid') {
        setError('Akun peserta murid tidak dapat masuk ke Panel Admin/Proktor.');
        setBusy(false);
        return;
      }
      onSuccess(res.user);
    } catch (err) {
      if (err instanceof ApiError) {
        if (err.code === 'admin_cidr_denied') {
          setError('Akses ditolak: Panel Admin/Proktor hanya boleh dibuka dari perangkat server atau IP yang diizinkan.');
        } else if (err.code === 'rate_limited') {
          setError('Terlalu banyak percobaan gagal. Tunggu sebentar lalu coba lagi.');
        } else {
          setError('Username atau password salah. Pastikan akun memiliki role admin, guru, atau proktor.');
        }
      } else {
        setError('Gagal menghubungi server CAT.');
      }
      setBusy(false);
    }
  };

  return (
    <main className="login-shell">
      <div className="login-frame" style={{ maxWidth: 460, gridTemplateColumns: '1fr' }}>
        <section className="login-sheet" aria-labelledby="panel-login-heading">
          <div className="login-mobile-header">
            <div className="brand-lockup-mobile" style={{ display: 'flex' }}>
              <img src="/logo.png" alt="Logo Ainul Huda" style={{ width: 54, height: 54, objectFit: 'contain' }} />
              <div>
                <span className="login-kicker">Pondok Pesantren Ainul Huda</span>
                <h2 id="panel-login-heading">Panel Admin &amp; Proktor</h2>
              </div>
            </div>
            <p className="login-sub">
              Masuk untuk mengelola ujian, bank soal, kartu santri, koreksi esai, dan ruang proktor.
            </p>
          </div>

          {error && (
            <div className="alert alert-error" role="alert">
              <span className="alert-title">Tidak Dapat Masuk</span>
              <span>{error}</span>
            </div>
          )}

          <form onSubmit={handleSubmit} style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
            <div className="field">
              <label htmlFor="p-nis">Username Staf (Admin / Guru / Proktor)</label>
              <input
                id="p-nis"
                className="input"
                type="text"
                autoComplete="username"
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
              style={{ minHeight: 48 }}
              disabled={busy}
            >
              {busy ? 'Memeriksa...' : 'Masuk Panel Pengelola'}
            </button>
          </form>

          <div className="device-meta">
            <span>Khusus jaringan lokal pengelola</span>
            <a href="/" style={{ color: 'var(--accent)', fontWeight: 600, textDecoration: 'none' }}>
              ← Halaman Murid
            </a>
          </div>
        </section>
      </div>
    </main>
  );
}
