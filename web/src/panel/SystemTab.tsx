import { useCallback, useEffect, useState } from 'react';
import { formatBytes } from '../lib/format';
import {
  panelApi,
  type BackupEntry,
  type OverviewResponse,
  type PanelExam,
} from './panelApi';

interface SystemTabProps {
  isAdmin: boolean;
  overview: OverviewResponse | null;
  exams: PanelExam[];
  onRefreshOverview: () => Promise<void>;
}

export function SystemTab({ isAdmin, overview, exams, onRefreshOverview }: SystemTabProps) {
  const [backups, setBackups] = useState<BackupEntry[]>([]);
  const [loadingBackups, setLoadingBackups] = useState(false);
  const [busyBackup, setBusyBackup] = useState(false);
  const [busyGladi, setBusyGladi] = useState(false);
  const [gladiExamId, setGladiExamId] = useState<number>(overview?.gladi.exam_id || 0);
  const [msg, setMsg] = useState('');
  const [errMsg, setErrMsg] = useState('');

  const loadBackups = useCallback(async () => {
    if (!isAdmin) return;
    setLoadingBackups(true);
    try {
      const res = await panelApi.listBackups();
      setBackups(res.backups || []);
    } catch {
      // ignore
    } finally {
      setLoadingBackups(false);
    }
  }, [isAdmin]);

  useEffect(() => {
    void loadBackups();
  }, [loadBackups]);

  useEffect(() => {
    if (overview?.gladi.exam_id) {
      setGladiExamId(overview.gladi.exam_id);
    }
  }, [overview?.gladi.exam_id]);

  const handleBackupNow = async () => {
    setBusyBackup(true);
    setMsg('');
    setErrMsg('');
    try {
      const created = await panelApi.createBackupNow();
      setMsg(`Backup konsisten (VACUUM INTO) berhasil dibuat: ${created.name} (${formatBytes(created.size_bytes)}).`);
      await loadBackups();
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : 'Gagal membuat backup');
    } finally {
      setBusyBackup(false);
    }
  };

  const handleToggleGladi = async (enabled: boolean) => {
    setBusyGladi(true);
    setMsg('');
    setErrMsg('');
    try {
      await panelApi.setGladiConfig(enabled, gladiExamId);
      setMsg(
        enabled
          ? 'Mode Gladi DIAKTIFKAN. Santri/guru kini dapat memindai QR Code dan membuka /gladi.'
          : 'Mode Gladi DINONAKTIFKAN.',
      );
      await onRefreshOverview();
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : 'Gagal mengubah status gladi');
    } finally {
      setBusyGladi(false);
    }
  };

  const port = window.location.port ? `:${window.location.port}` : '';
  const lanIPs = overview?.lan_ips || [];
  const primaryLanURL = lanIPs.length > 0 ? `http://${lanIPs[0]}${port}` : window.location.origin;

  return (
    <>
      <div className="panel-section-head">
        <div>
          <h1>Sistem, Jaringan LAN, Gladi &amp; Backup</h1>
          <p className="panel-section-sub">
            Alamat akses HP santri di WiFi sekolah, simulasi Mode Gladi, serta backup database SQLite aman.
          </p>
        </div>
      </div>

      {msg && <div className="alert alert-ok">{msg}</div>}
      {errMsg && <div className="alert alert-error">{errMsg}</div>}

      {/* LAN Access & QR Card */}
      <section className="panel-card">
        <div className="form-grid-2" style={{ alignItems: 'center' }}>
          <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
            <div>
              <strong>Alamat Ujian Santri di WiFi Sekolah</strong>
              <p className="panel-section-sub">
                Bagikan alamat berikut atau tampilkan QR Code di proyektor ruang ujian.
              </p>
            </div>
            {lanIPs.length > 0 ? (
              lanIPs.map((ip) => (
                <div
                  key={ip}
                  style={{
                    padding: '10px 14px',
                    borderRadius: 8,
                    background: 'var(--accent-soft)',
                    border: '1px solid var(--accent-border)',
                    fontFamily: 'var(--font-mono)',
                    fontWeight: 700,
                    color: 'var(--accent)',
                  }}
                >
                  http://{ip}
                  {port}/
                </div>
              ))
            ) : (
              <div className="alert alert-warn">
                Tidak ada IP LAN non-loopback yang terdeteksi. Pastikan laptop terhubung ke router WiFi ujian.
              </div>
            )}
            <div style={{ fontSize: '0.84rem', color: 'var(--ink-muted)' }}>
              Mode ketahanan SQLite aktif: <strong>synchronous={overview?.sqlite_sync || 'FULL'}</strong>
            </div>
          </div>

          <div style={{ display: 'flex', flexDirection: 'column', alignItems: 'center', gap: 8 }}>
            <img
              src={`/qr?url=${encodeURIComponent(primaryLanURL + '/')}`}
              alt="QR Code Halaman Ujian Murid"
              style={{ width: 170, height: 170, borderRadius: 10, border: '1px solid var(--border)', background: '#fff', padding: 6 }}
            />
            <span style={{ fontSize: '0.8rem', color: 'var(--ink-muted)' }}>
              QR Akses Ujian Murid ({primaryLanURL}/)
            </span>
          </div>
        </div>
      </section>

      {/* Mode Gladi Card */}
      <section className="panel-card">
        <div className="toolbar-row" style={{ justifyContent: 'space-between' }}>
          <div>
            <strong>Mode Gladi (Uji Coba WiFi Sehari Sebelum Ujian)</strong>
            <p className="panel-section-sub">
              Verifikasi kapasitas WiFi sekolah dengan HP nyata sebelum hari ujian sesungguhnya.
            </p>
          </div>
          <span className={`badge ${overview?.gladi.enabled ? 'badge-ok' : ''}`}>
            {overview?.gladi.enabled ? 'Gladi AKTIF' : 'Gladi Nonaktif'}
          </span>
        </div>

        <div className="toolbar-row">
          <select
            className="select-input"
            value={gladiExamId}
            onChange={(e) => setGladiExamId(Number(e.target.value))}
          >
            <option value={0}>Ujian Pertama (Default)</option>
            {exams.map((ex) => (
              <option key={ex.id} value={ex.id}>
                Paket: {ex.judul}
              </option>
            ))}
          </select>

          <button
            type="button"
            className={`btn btn-sm ${overview?.gladi.enabled ? 'btn-danger-outline' : 'btn-primary'}`}
            disabled={busyGladi}
            onClick={() => void handleToggleGladi(!overview?.gladi.enabled)}
          >
            {overview?.gladi.enabled ? 'Matikan Mode Gladi' : 'Aktifkan Mode Gladi'}
          </button>

          <a href="/gladi/dashboard" className="btn btn-secondary btn-sm" style={{ textDecoration: 'none' }}>
            Buka Dashboard Gladi →
          </a>
        </div>
      </section>

      {/* Consistent Backup Card (Admin Only) */}
      {isAdmin && (
        <section className="panel-card">
          <div className="toolbar-row" style={{ justifyContent: 'space-between' }}>
            <div>
              <strong>Backup Database Konsisten (SQLite VACUUM INTO)</strong>
              <p className="panel-section-sub">
                Jangan pernah menyalin file <code>cat.db</code> secara manual saat server hidup. Gunakan tombol ini.
              </p>
            </div>
            <button
              type="button"
              className="btn btn-primary btn-sm"
              disabled={busyBackup}
              onClick={() => void handleBackupNow()}
            >
              {busyBackup ? 'Membuat Backup...' : 'Buat Backup Sekarang'}
            </button>
          </div>

          <div className="table-scroll">
            <table className="data-table">
              <thead>
                <tr>
                  <th>Nama Berkas Backup</th>
                  <th>Ukuran</th>
                  <th>Waktu Dibuat</th>
                </tr>
              </thead>
              <tbody>
                {loadingBackups ? (
                  <tr>
                    <td colSpan={3} style={{ textAlign: 'center', padding: 18 }}>
                      Memuat daftar backup...
                    </td>
                  </tr>
                ) : backups.length === 0 ? (
                  <tr>
                    <td colSpan={3} style={{ textAlign: 'center', padding: 20, color: 'var(--ink-muted)' }}>
                      Belum ada berkas backup. Klik <strong>Buat Backup Sekarang</strong>.
                    </td>
                  </tr>
                ) : (
                  backups.map((b) => (
                    <tr key={b.name}>
                      <td style={{ fontFamily: 'var(--font-mono)', fontWeight: 600 }}>{b.name}</td>
                      <td>{formatBytes(b.size_bytes)}</td>
                      <td style={{ fontSize: '0.86rem', color: 'var(--ink-secondary)' }}>
                        {new Date(b.mod_time).toLocaleString('id-ID')}
                      </td>
                    </tr>
                  ))
                )}
              </tbody>
            </table>
          </div>
        </section>
      )}
    </>
  );
}
