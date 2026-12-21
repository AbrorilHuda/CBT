import { useCallback, useEffect, useState, type ChangeEvent } from 'react';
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
  const [busyRestore, setBusyRestore] = useState('');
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
      setMsg(
        `Backup konsisten (VACUUM INTO) berhasil dibuat: ${created.filename} (${formatBytes(created.size_bytes)}).`,
      );
      await loadBackups();
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : 'Gagal membuat backup');
    } finally {
      setBusyBackup(false);
    }
  };

  const handleRestoreExisting = async (filename: string) => {
    const ok = window.confirm(
      `RESTORE DATABASE dari "${filename}"?\n\n` +
        `• Seluruh data ujian, soal, peserta, dan jawaban saat ini akan digantikan oleh isi backup tersebut.\n` +
        `• Server akan otomatis membuat backup pengaman terlebih dahulu sebelum menimpa data.\n\n` +
        `Lanjutkan restore sekarang?`,
    );
    if (!ok) return;
    setBusyRestore(filename);
    setMsg('');
    setErrMsg('');
    try {
      const res = await panelApi.restoreBackup(filename);
      setMsg(
        `Restore berhasil dari ${res.restored_from} (${res.rows_restored} baris dipulihkan` +
          `${res.safety_backup ? `, backup pengaman: ${res.safety_backup}` : ''}). Memuat ulang data...`,
      );
      await Promise.all([loadBackups(), onRefreshOverview()]);
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : 'Gagal melakukan restore database');
    } finally {
      setBusyRestore('');
    }
  };

  const handleRestoreUpload = async (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    e.target.value = '';
    if (!file) return;
    const ok = window.confirm(
      `RESTORE DATABASE dari berkas "${file.name}" (${formatBytes(file.size)})?\n\n` +
        `• Berkas akan diperiksa integritas SQLite-nya terlebih dahulu.\n` +
        `• Backup pengaman dari database saat ini dibuat otomatis sebelum restore.\n\n` +
        `Lanjutkan restore sekarang?`,
    );
    if (!ok) return;
    setBusyRestore('upload');
    setMsg('');
    setErrMsg('');
    try {
      const res = await panelApi.restoreFromUpload(file);
      setMsg(
        `Restore dari berkas "${res.restored_from}" berhasil (${res.rows_restored} baris dipulihkan` +
          `${res.safety_backup ? `, backup pengaman: ${res.safety_backup}` : ''}).`,
      );
      await Promise.all([loadBackups(), onRefreshOverview()]);
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : 'Gagal melakukan restore dari berkas upload');
    } finally {
      setBusyRestore('');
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
      <div>
        <h1 className="text-xl sm:text-2xl font-bold tracking-tight text-ink m-0">
          Sistem, Jaringan LAN, Gladi &amp; Backup
        </h1>
        <p className="text-sm text-ink-3 mt-0.5 m-0">
          Alamat akses HP santri di WiFi sekolah, simulasi Mode Gladi, serta backup &amp; restore database SQLite aman.
        </p>
      </div>

      {msg && (
        <div className="rounded-xl border border-ok-border bg-ok-soft px-4 py-3 text-sm text-ok font-medium">
          {msg}
        </div>
      )}
      {errMsg && (
        <div className="rounded-xl border border-danger-border bg-danger-soft px-4 py-3 text-sm text-danger font-medium">
          {errMsg}
        </div>
      )}

      {/* LAN Access & QR Card */}
      <section className="rounded-2xl bg-sheet border border-line p-5 sm:p-6 shadow-[0_2px_10px_rgba(24,33,44,0.04)]">
        <div className="grid grid-cols-1 md:grid-cols-[1.3fr_auto] gap-6 items-center">
          <div className="space-y-3">
            <div>
              <h2 className="text-base font-bold text-ink m-0">
                Alamat Ujian Santri di WiFi Sekolah
              </h2>
              <p className="text-xs text-ink-3 mt-0.5 m-0">
                Bagikan alamat berikut atau tampilkan QR Code di proyektor ruang ujian.
              </p>
            </div>
            {lanIPs.length > 0 ? (
              <div className="space-y-2">
                {lanIPs.map((ip) => (
                  <div
                    key={ip}
                    className="px-4 py-2.5 rounded-xl bg-brand-soft border border-brand-border font-mono font-bold text-brand text-sm sm:text-base select-all"
                  >
                    http://{ip}
                    {port}/
                  </div>
                ))}
              </div>
            ) : (
              <div className="rounded-xl border border-warn-border bg-warn-soft px-4 py-3 text-xs text-warn font-medium">
                Tidak ada IP LAN non-loopback yang terdeteksi. Pastikan laptop terhubung ke router WiFi ujian.
              </div>
            )}
            <div className="text-xs text-ink-3">
              Mode ketahanan SQLite aktif:{' '}
              <strong className="font-mono text-ink">
                synchronous={overview?.sqlite_sync || 'FULL'}
              </strong>
            </div>
          </div>

          <div className="flex flex-col items-center gap-2">
            <img
              src={`/qr?url=${encodeURIComponent(primaryLanURL + '/')}`}
              alt="QR Code Halaman Ujian Murid"
              className="w-44 h-44 rounded-2xl border border-line bg-white p-2 shadow-xs"
            />
            <span className="text-xs text-ink-3 font-mono">{primaryLanURL}/</span>
          </div>
        </div>
      </section>

      {/* Mode Gladi Card */}
      <section className="rounded-2xl bg-sheet border border-line p-5 sm:p-6 shadow-[0_2px_10px_rgba(24,33,44,0.04)] space-y-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <h2 className="text-base font-bold text-ink m-0">
              Mode Gladi (Uji Coba WiFi Sehari Sebelum Ujian)
            </h2>
            <p className="text-xs text-ink-3 mt-0.5 m-0">
              Verifikasi kapasitas WiFi sekolah dengan HP nyata sebelum hari ujian sesungguhnya.
            </p>
          </div>
          <span
            className={`px-3 py-1 rounded-full text-xs font-bold border ${
              overview?.gladi.enabled
                ? 'bg-ok-soft border-ok-border text-ok'
                : 'bg-subtle border-line text-ink-2'
            }`}
          >
            {overview?.gladi.enabled ? 'Gladi AKTIF' : 'Gladi Nonaktif'}
          </span>
        </div>

        <div className="flex flex-wrap items-center gap-2.5">
          <select
            value={gladiExamId}
            onChange={(e) => setGladiExamId(Number(e.target.value))}
            className="h-10 px-3 rounded-xl border border-line-strong bg-[#fffefa] text-sm text-ink focus:outline-none focus:border-brand"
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
            disabled={busyGladi}
            onClick={() => void handleToggleGladi(!overview?.gladi.enabled)}
            className={`h-10 px-4 rounded-xl text-xs font-bold transition ${
              overview?.gladi.enabled
                ? 'bg-sheet border border-danger-border text-danger hover:bg-danger-soft'
                : 'bg-brand text-sheet hover:bg-brand-hover'
            }`}
          >
            {overview?.gladi.enabled ? 'Matikan Mode Gladi' : 'Aktifkan Mode Gladi'}
          </button>

          <a
            href="/gladi/dashboard"
            className="inline-flex items-center h-10 px-3.5 rounded-xl border border-line-strong bg-sheet text-xs font-semibold text-ink hover:bg-subtle transition no-underline"
          >
            Buka Dashboard Gladi →
          </a>
        </div>
      </section>

      {/* Consistent Backup & Restore Card (Admin Only) */}
      {isAdmin && (
        <section className="rounded-2xl bg-sheet border border-line p-5 sm:p-6 shadow-[0_2px_10px_rgba(24,33,44,0.04)] space-y-4">
          <div className="flex flex-wrap items-start justify-between gap-3">
            <div>
              <h2 className="text-base font-bold text-ink m-0">
                Backup &amp; Restore Database Konsisten (SQLite VACUUM INTO)
              </h2>
              <p className="text-xs text-ink-3 mt-1 m-0 max-w-[65ch]">
                Jangan menyalin file <code className="font-mono text-ink">cat.db</code> manual saat server hidup. Gunakan backup, unduh, atau restore aman di sini (backup pengaman dibuat otomatis sebelum restore).
              </p>
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <label
                className={`inline-flex items-center h-9 px-3.5 rounded-xl border border-line-strong bg-sheet text-xs font-semibold text-ink hover:bg-subtle transition ${
                  busyRestore ? 'opacity-60 cursor-not-allowed' : 'cursor-pointer'
                }`}
              >
                {busyRestore === 'upload' ? 'Merestore...' : 'Restore dari File (.db)'}
                <input
                  type="file"
                  accept=".db"
                  disabled={Boolean(busyRestore) || busyBackup}
                  className="hidden"
                  onChange={(e) => void handleRestoreUpload(e)}
                />
              </label>
              <button
                type="button"
                disabled={busyBackup || Boolean(busyRestore)}
                onClick={() => void handleBackupNow()}
                className="h-9 px-4 rounded-xl bg-brand text-sheet text-xs font-bold hover:bg-brand-hover disabled:opacity-60 transition"
              >
                {busyBackup ? 'Membuat Backup...' : 'Buat Backup Sekarang'}
              </button>
            </div>
          </div>

          <div className="overflow-x-auto rounded-xl border border-line">
            <table className="w-full border-collapse text-sm">
              <thead>
                <tr className="bg-subtle/80 text-left text-[11px] font-bold uppercase tracking-wider text-ink-2 border-b border-line">
                  <th className="py-2.5 px-3">Nama Berkas Backup</th>
                  <th className="py-2.5 px-3">Ukuran</th>
                  <th className="py-2.5 px-3">Waktu Dibuat (24 Jam)</th>
                  <th className="py-2.5 px-3">Aksi</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-line">
                {loadingBackups ? (
                  <tr>
                    <td colSpan={4} className="text-center py-6 text-ink-3">
                      Memuat daftar backup...
                    </td>
                  </tr>
                ) : backups.length === 0 ? (
                  <tr>
                    <td colSpan={4} className="text-center py-7 text-ink-3 text-sm">
                      Belum ada berkas backup. Klik <strong>Buat Backup Sekarang</strong> atau{' '}
                      <strong>Restore dari File (.db)</strong>.
                    </td>
                  </tr>
                ) : (
                  backups.map((b) => (
                    <tr key={b.filename} className="hover:bg-canvas/70 transition">
                      <td className="py-2.5 px-3 font-mono font-semibold text-ink">{b.filename}</td>
                      <td className="py-2.5 px-3 tabular-nums">{formatBytes(b.size_bytes)}</td>
                      <td className="py-2.5 px-3 font-mono text-xs text-ink-2 whitespace-nowrap">
                        {b.created_at > 0
                          ? (() => {
                              const d = new Date(b.created_at * 1000);
                              const pad = (n: number) => String(n).padStart(2, '0');
                              return `${pad(d.getDate())}/${pad(d.getMonth() + 1)}/${d.getFullYear()} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
                            })()
                          : '—'}
                      </td>
                      <td className="py-2.5 px-3 whitespace-nowrap">
                        <div className="flex items-center gap-1.5">
                          <a
                            href={panelApi.backupDownloadUrl(b.filename)}
                            className="inline-flex items-center h-8 px-3 rounded-lg border border-line-strong bg-sheet text-xs font-semibold text-ink hover:bg-subtle transition no-underline"
                          >
                            Unduh
                          </a>
                          <button
                            type="button"
                            disabled={Boolean(busyRestore) || busyBackup}
                            onClick={() => void handleRestoreExisting(b.filename)}
                            className="h-8 px-3 rounded-lg border border-danger-border bg-sheet text-xs font-semibold text-danger hover:bg-danger-soft disabled:opacity-60 transition"
                          >
                            {busyRestore === b.filename ? 'Merestore...' : 'Restore'}
                          </button>
                        </div>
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
