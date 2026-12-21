import { useCallback, useEffect, useState } from 'react';
import { formatCountdown } from '../lib/format';
import {
  panelApi,
  type MonitorResponse,
  type OverviewResponse,
  type PanelExam,
} from './panelApi';

interface MonitorTabProps {
  exams: PanelExam[];
  overview: OverviewResponse | null;
  selectedExamId: number | null;
  onSelectExam: (id: number) => void;
  onRefreshAll: () => Promise<void>;
}

const UNAMBIGUOUS = 'ABCDEFGHJKLMNPQRSTUVWXYZ23456789';
function randomToken(len = 6): string {
  let out = '';
  for (let i = 0; i < len; i++) {
    out += UNAMBIGUOUS[Math.floor(Math.random() * UNAMBIGUOUS.length)];
  }
  return out;
}

const STATUS_LABELS: Record<string, { label: string; badge: string }> = {
  belum_mulai: { label: 'Belum Mulai', badge: 'badge' },
  menunggu_siap: { label: 'Unduh Paket', badge: 'badge badge-warn' },
  berjalan: { label: 'Mengerjakan', badge: 'badge badge-accent' },
  menunggu_koreksi: { label: 'Tunggu Koreksi', badge: 'badge badge-warn' },
  selesai: { label: 'Selesai', badge: 'badge badge-ok' },
};

export function MonitorTab({
  exams,
  overview,
  selectedExamId,
  onSelectExam,
  onRefreshAll,
}: MonitorTabProps) {
  const [monitor, setMonitor] = useState<MonitorResponse | null>(null);
  const [loading, setLoading] = useState(false);
  const [autoRefresh, setAutoRefresh] = useState(true);
  const [search, setSearch] = useState('');
  const [statusFilter, setStatusFilter] = useState('all');
  const [msg, setMsg] = useState('');
  const [busyAction, setBusyAction] = useState<string>('');

  const loadMonitor = useCallback(async () => {
    if (!selectedExamId) {
      setMonitor(null);
      return;
    }
    setLoading(true);
    try {
      const res = await panelApi.getExamMonitor(selectedExamId);
      setMonitor(res);
    } catch {
      // ignore transient poll error
    } finally {
      setLoading(false);
    }
  }, [selectedExamId]);

  useEffect(() => {
    void loadMonitor();
  }, [loadMonitor]);

  useEffect(() => {
    if (!autoRefresh || !selectedExamId) return;
    const id = window.setInterval(() => {
      void loadMonitor();
    }, 5000);
    return () => window.clearInterval(id);
  }, [autoRefresh, selectedExamId, loadMonitor]);

  const handleToggleToken = async (active: boolean, newToken = '') => {
    if (!selectedExamId) return;
    setBusyAction('token');
    setMsg('');
    try {
      await panelApi.setExamToken(selectedExamId, active, newToken);
      await Promise.all([loadMonitor(), onRefreshAll()]);
      setMsg(
        newToken
          ? `Token ujian diganti menjadi ${newToken} (${active ? 'Dibuka' : 'Ditutup'}).`
          : active
            ? 'Pintu token ujian DIBUKA — santri kini dapat login.'
            : 'Pintu token ujian DITUTUP — santri baru tidak bisa login.',
      );
    } catch (err) {
      setMsg(err instanceof Error ? err.message : 'Gagal memperbarui token');
    } finally {
      setBusyAction('');
    }
  };

  const handleRelease = async (userId: number, nis: string, nama: string) => {
    if (!window.confirm(`Lepaskan sesi login aktif untuk ${nama} (${nis}) agar bisa masuk di perangkat lain?`)) {
      return;
    }
    setBusyAction(`rel-${userId}`);
    setMsg('');
    try {
      await panelApi.releaseStudent(userId);
      setMsg(`Sesi ${nama} (${nis}) berhasil dilepas. Santri kini dapat login ulang.`);
      await loadMonitor();
    } catch (err) {
      setMsg(err instanceof Error ? err.message : 'Gagal melepas sesi');
    } finally {
      setBusyAction('');
    }
  };

  const filtered = (monitor?.participants || []).filter((p) => {
    if (statusFilter === 'online' && !p.online) return false;
    if (statusFilter !== 'all' && statusFilter !== 'online' && p.status !== statusFilter) {
      return false;
    }
    if (search.trim()) {
      const q = search.trim().toLowerCase();
      if (!p.nis.toLowerCase().includes(q) && !p.nama.toLowerCase().includes(q)) {
        return false;
      }
    }
    return true;
  });

  const stats = overview?.stats;

  return (
    <>
      <div className="panel-section-head">
        <div>
          <h1>Ruang Proktor &amp; Monitoring Live</h1>
          <p className="panel-section-sub">
            Kontrol pintu token ujian, pantau progres santri secara langsung, dan lepas sesi bila ganti perangkat.
          </p>
        </div>
        <div className="toolbar-row">
          <label style={{ display: 'inline-flex', alignItems: 'center', gap: 6, fontSize: '0.86rem', fontWeight: 600 }}>
            <input
              type="checkbox"
              checked={autoRefresh}
              onChange={(e) => setAutoRefresh(e.target.checked)}
            />
            Auto-refresh 5 dtk
          </label>
          <button
            type="button"
            className="btn btn-secondary btn-sm"
            onClick={() => void Promise.all([loadMonitor(), onRefreshAll()])}
          >
            Muat Ulang
          </button>
        </div>
      </div>

      {stats && (
        <div className="kpi-grid">
          <div className="kpi-card">
            <span className="kpi-label">Total Santri</span>
            <span className="kpi-val">{stats.students}</span>
          </div>
          <div className="kpi-card">
            <span className="kpi-label">Sedang Mengerjakan</span>
            <span className="kpi-val accent">{stats.running_sessions}</span>
          </div>
          <div className="kpi-card">
            <span className="kpi-label">Unduh Paket</span>
            <span className="kpi-val warn">{stats.waiting_sessions}</span>
          </div>
          <div className="kpi-card">
            <span className="kpi-label">Tunggu Koreksi Esai</span>
            <span className="kpi-val warn">{stats.needs_grading_sessions}</span>
          </div>
          <div className="kpi-card">
            <span className="kpi-label">Selesai</span>
            <span className="kpi-val ok">{stats.finished_sessions}</span>
          </div>
        </div>
      )}

      {exams.length === 0 ? (
        <div className="panel-card">
          <div className="alert alert-info">
            <span className="alert-title">Belum Ada Ujian</span>
            <span>Silakan buka tab <strong>Ujian &amp; Bank Soal</strong> untuk membuat ujian pertama.</span>
          </div>
        </div>
      ) : (
        <div className="panel-card">
          <div className="toolbar-row" style={{ justifyContent: 'space-between' }}>
            <div className="toolbar-row">
              <label htmlFor="mon-exam" style={{ fontWeight: 700, fontSize: '0.9rem' }}>
                Pilih Ujian:
              </label>
              <select
                id="mon-exam"
                className="select-input"
                value={selectedExamId ?? ''}
                onChange={(e) => onSelectExam(Number(e.target.value))}
              >
                {exams.map((ex) => (
                  <option key={ex.id} value={ex.id}>
                    {ex.judul} ({ex.question_count} soal)
                  </option>
                ))}
              </select>
            </div>
          </div>

          {monitor && (
            <div className="token-banner">
              <div>
                <div style={{ fontSize: '0.78rem', fontWeight: 700, textTransform: 'uppercase', color: 'var(--ink-secondary)', marginBottom: 4 }}>
                  Token Ujian Aktif
                </div>
                <div style={{ display: 'flex', alignItems: 'center', gap: 12, flexWrap: 'wrap' }}>
                  <span className="token-code-big">{monitor.exam.token}</span>
                  <span className={`badge ${monitor.exam.token_active ? 'badge-ok' : 'badge-warn'}`}>
                    {monitor.exam.token_active ? 'Pintu Terbuka' : 'Pintu Tertutup'}
                  </span>
                </div>
              </div>

              <div className="toolbar-row">
                <button
                  type="button"
                  className={`btn btn-sm ${monitor.exam.token_active ? 'btn-danger-outline' : 'btn-primary'}`}
                  disabled={busyAction === 'token'}
                  onClick={() => void handleToggleToken(!monitor.exam.token_active)}
                >
                  {monitor.exam.token_active ? 'Tutup Pintu Token' : 'Buka Pintu Token'}
                </button>
                <button
                  type="button"
                  className="btn btn-secondary btn-sm"
                  disabled={busyAction === 'token'}
                  onClick={() => void handleToggleToken(monitor.exam.token_active, randomToken(6))}
                >
                  Acak Token Baru
                </button>
              </div>
            </div>
          )}

          {msg && (
            <div className="alert alert-info" role="status">
              <span>{msg}</span>
            </div>
          )}

          <div className="toolbar-row">
            <input
              type="search"
              className="input"
              style={{ maxWidth: 280, minHeight: 40 }}
              placeholder="Cari NIS atau nama santri..."
              value={search}
              onChange={(e) => setSearch(e.target.value)}
            />
            <select
              className="select-input"
              style={{ minHeight: 40 }}
              value={statusFilter}
              onChange={(e) => setStatusFilter(e.target.value)}
            >
              <option value="all">Semua Status ({monitor?.participants.length ?? 0})</option>
              <option value="online">Sedang Online</option>
              <option value="berjalan">Sedang Mengerjakan</option>
              <option value="menunggu_siap">Unduh Paket</option>
              <option value="menunggu_koreksi">Menunggu Koreksi</option>
              <option value="selesai">Selesai</option>
              <option value="belum_mulai">Belum Mulai</option>
            </select>
            {loading && <span style={{ fontSize: '0.82rem', color: 'var(--ink-muted)' }}>Memperbarui...</span>}
          </div>

          <div className="table-scroll">
            <table className="data-table">
              <thead>
                <tr>
                  <th>NIS</th>
                  <th>Nama Santri</th>
                  <th>Status Ujian</th>
                  <th>Progres</th>
                  <th>Sisa Waktu</th>
                  <th>Koneksi</th>
                  <th>Skor</th>
                  <th>Aksi Proktor</th>
                </tr>
              </thead>
              <tbody>
                {filtered.length === 0 ? (
                  <tr>
                    <td colSpan={8} style={{ textAlign: 'center', color: 'var(--ink-muted)', padding: 24 }}>
                      Tidak ada peserta yang cocok dengan filter.
                    </td>
                  </tr>
                ) : (
                  filtered.map((p) => {
                    const st = STATUS_LABELS[p.status] ?? { label: p.status, badge: 'badge' };
                    return (
                      <tr key={p.user_id}>
                        <td style={{ fontFamily: 'var(--font-mono)', fontWeight: 600 }}>{p.nis}</td>
                        <td style={{ fontWeight: 600 }}>{p.nama}</td>
                        <td>
                          <span className={st.badge}>{st.label}</span>
                        </td>
                        <td style={{ fontVariantNumeric: 'tabular-nums' }}>
                          {p.answered_count} / {p.total_questions}
                        </td>
                        <td style={{ fontFamily: 'var(--font-mono)', fontVariantNumeric: 'tabular-nums' }}>
                          {p.status === 'berjalan' ? formatCountdown(p.remaining_seconds) : '—'}
                        </td>
                        <td>
                          {p.online ? (
                            <span className="badge badge-ok">Online</span>
                          ) : p.has_active_login ? (
                            <span className="badge">Terdaftar</span>
                          ) : (
                            <span style={{ color: 'var(--ink-muted)', fontSize: '0.82rem' }}>Offline</span>
                          )}
                        </td>
                        <td style={{ fontWeight: 700, fontVariantNumeric: 'tabular-nums' }}>
                          {typeof p.skor === 'number'
                            ? Number.isInteger(p.skor)
                              ? p.skor
                              : p.skor.toFixed(1)
                            : '—'}
                        </td>
                        <td>
                          {p.has_active_login ? (
                            <button
                              type="button"
                              className="btn btn-secondary btn-sm"
                              disabled={busyAction === `rel-${p.user_id}`}
                              onClick={() => void handleRelease(p.user_id, p.nis, p.nama)}
                            >
                              {busyAction === `rel-${p.user_id}` ? 'Melepas...' : 'Release Sesi'}
                            </button>
                          ) : (
                            <span style={{ color: 'var(--ink-muted)', fontSize: '0.8rem' }}>—</span>
                          )}
                        </td>
                      </tr>
                    );
                  })
                )}
              </tbody>
            </table>
          </div>
        </div>
      )}
    </>
  );
}
