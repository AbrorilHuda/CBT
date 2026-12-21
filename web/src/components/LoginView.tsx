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
    <main className="login-shell">
      <div className="login-frame">
        <aside className="login-aside" aria-label="Panduan singkat ujian">
          <div>
            <div className="brand-lockup-aside">
              <img
                src="/logo.png"
                alt="Logo Ainul Huda"
                className="brand-logo-aside"
              />
              <div>
                <span className="login-brand-eyebrow" style={{ marginBottom: 2 }}>
                  Pondok Pesantren Ainul Huda
                </span>
                <div className="brand-title-aside">CAT Ainul Huda</div>
              </div>
            </div>
            <h1>Siap mengerjakan ujian dengan tenang.</h1>
            <p>
              Sistem berjalan di jaringan sekolah lokal. Setiap jawaban tersimpan otomatis di
              perangkat Anda dan disinkronkan ke server ruang.
            </p>

            <ol className="login-steps">
              <li>
                <span className="step-num">1</span>
                <span>
                  Masukkan <strong>NIS</strong> dan <strong>PIN 8 karakter</strong> sesuai kartu
                  ujian Anda.
                </span>
              </li>
              <li>
                <span className="step-num">2</span>
                <span>
                  Isi <strong>Token Ujian</strong> yang dibagikan oleh pengawas ruang.
                </span>
              </li>
              <li>
                <span className="step-num">3</span>
                <span>
                  Waktu ujian baru berjalan setelah seluruh soal &amp; gambar selesai diunduh.
                </span>
              </li>
            </ol>
          </div>

          <div className="login-aside-foot">
            Mengalami kendala perangkat? Tunjukkan ID perangkat di bawah formulir kepada pengawas.
          </div>
        </aside>

        <section className="login-sheet" aria-labelledby="login-heading">
          <div className="login-mobile-header">
            <div className="brand-lockup-mobile">
              <img
                src="/logo.png"
                alt="Logo Ainul Huda"
                className="brand-logo-mobile"
              />
              <div>
                <span className="login-kicker">CAT Ainul Huda</span>
                <h2 id="login-heading">Masuk Peserta Ujian</h2>
              </div>
            </div>
            <p className="login-sub">Gunakan data pada kartu ujian dan token dari pengawas.</p>
          </div>

          {errorMsg && (
            <div
              className={`alert ${errorCode === 'needs_release' ? 'alert-warn' : 'alert-error'}`}
              role="alert"
            >
              <span className="alert-title">
                {errorCode === 'needs_release'
                  ? 'Perlu Release Sesi oleh Pengawas'
                  : errorCode === 'rate_limited'
                    ? 'Login Ditunda Sementara'
                    : 'Gagal Masuk'}
              </span>
              <span>{errorMsg}</span>
            </div>
          )}

          <form onSubmit={handleSubmit} style={{ display: 'flex', flexDirection: 'column', gap: 15 }}>
            <div className="field">
              <label htmlFor="nis">Nomor Induk Siswa (NIS)</label>
              <input
                id="nis"
                name="nis"
                type="text"
                autoComplete="username"
                autoCapitalize="characters"
                spellCheck={false}
                className="input"
                placeholder="Contoh: NIS0001"
                value={nis}
                onChange={(e) => setNis(e.target.value)}
                disabled={submitting}
                required
              />
            </div>

            <div className="field">
              <label htmlFor="pin">PIN Kartu Ujian (8 Karakter)</label>
              <div className="input-wrap">
                <input
                  id="pin"
                  name="pin"
                  type={showPin ? 'text' : 'password'}
                  autoComplete="current-password"
                  autoCapitalize="characters"
                  spellCheck={false}
                  maxLength={12}
                  className="input input-code input-with-action"
                  placeholder="••••••••"
                  value={pin}
                  onChange={(e) => setPin(e.target.value.toUpperCase())}
                  disabled={submitting}
                  required
                />
                <button
                  type="button"
                  className="input-action-btn"
                  onClick={() => setShowPin((v) => !v)}
                  aria-label={showPin ? 'Sembunyikan PIN' : 'Tampilkan PIN'}
                >
                  {showPin ? 'Tutup' : 'Lihat'}
                </button>
              </div>
              <span className="field-hint">
                PIN tidak memakai angka 0/1 atau huruf O/I untuk mencegah salah baca.
              </span>
            </div>

            <div className="field">
              <label htmlFor="token">Token Ujian</label>
              <input
                id="token"
                name="token"
                type="text"
                autoComplete="off"
                autoCapitalize="characters"
                spellCheck={false}
                maxLength={16}
                className="input input-code"
                placeholder="Contoh: KZK97C"
                value={token}
                onChange={(e) => setToken(e.target.value.toUpperCase())}
                disabled={submitting}
                required
              />
            </div>

            <button
              type="submit"
              className="btn btn-primary btn-block"
              style={{ marginTop: 4, minHeight: 50, fontSize: '1rem' }}
              disabled={submitting || lockoutSec > 0}
            >
              {submitting
                ? 'Memeriksa akun...'
                : lockoutSec > 0
                  ? `Tunggu ${lockoutSec} detik...`
                  : 'Masuk ke Ruang Ujian'}
            </button>
          </form>

          <div className="device-meta">
            <span>
              ID Perangkat: <code>{deviceId}</code>
            </span>
            <span>Terhubung ke server lokal</span>
          </div>
        </section>
      </div>
    </main>
  );
}
