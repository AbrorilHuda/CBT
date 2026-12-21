import { useCallback, useEffect, useRef, useState } from 'react';
import { formatCountdown } from '../lib/format';
import { playProctorAlertChime, unlockAudio } from '../lib/sound';
import {
  panelApi,
  type MonitorParticipant,
  type MonitorResponse,
  type OverviewResponse,
  type PanelExam,
  type SessionViolationLog,
} from './panelApi';

interface MonitorTabProps {
  exams: PanelExam[];
  overview: OverviewResponse | null;
  selectedExamId: number | null;
  onSelectExam: (id: number) => void;
  onRefreshAll: () => Promise<void>;
  canManageExams?: boolean;
  onNavigateTab?: (tab: 'exams' | 'users') => void;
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

function violationKindLabel(kind: string): string {
  switch (kind) {
    case 'tab_hidden':
      return 'Pindah Tab / Keluar Aplikasi';
    case 'fullscreen_exit':
      return 'Keluar Layar Penuh';
    case 'window_blur':
      return 'Keluar Fokus Jendela';
    default:
      return kind;
  }
}

function formatClock(unixSec: number): string {
  if (!unixSec) return '—';
  const d = new Date(unixSec * 1000);
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
}

function isJoinedExam(p: MonitorParticipant): boolean {
  return Boolean(p.session_id) || p.status !== 'belum_mulai' || p.has_active_login;
}

interface LiveViolationAlert {
  userId: number;
  sessionId?: number;
  nis: string;
  nama: string;
  violationCount: number;
  locked: boolean;
  at: number; // unix sec
}

export function MonitorTab({
  exams,
  overview,
  selectedExamId,
  onSelectExam,
  onRefreshAll,
  canManageExams,
  onNavigateTab,
}: MonitorTabProps) {
  const [monitor, setMonitor] = useState<MonitorResponse | null>(null);
  const [loading, setLoading] = useState(false);
  const [autoRefresh, setAutoRefresh] = useState(true);
  const [soundEnabled, setSoundEnabled] = useState(true);
  const [search, setSearch] = useState('');
  const [statusFilter, setStatusFilter] = useState('joined');
  const [sesiFilter, setSesiFilter] = useState('all');
  const [msg, setMsg] = useState('');
  const [liveAlerts, setLiveAlerts] = useState<LiveViolationAlert[]>([]);
  const [busyAction, setBusyAction] = useState<string>('');

  // Violation Log Modal state
  const [logTarget, setLogTarget] = useState<MonitorParticipant | null>(null);
  const [logRows, setLogRows] = useState<SessionViolationLog[]>([]);
  const [logLoading, setLogLoading] = useState(false);
  const [logError, setLogError] = useState('');

  // Track previous violation counts per exam to ring proktor chime only on NEW violations
  const prevViolationsRef = useRef<Map<number, number>>(new Map());
  const baselineReadyRef = useRef<boolean>(false);
  const soundEnabledRef = useRef<boolean>(soundEnabled);
  soundEnabledRef.current = soundEnabled;

  // Unlock Web Audio on first user interaction in panel so proktor chime works seamlessly
  useEffect(() => {
    const onFirstClick = () => {
      unlockAudio();
    };
    window.addEventListener('pointerdown', onFirstClick, { once: true });
    return () => window.removeEventListener('pointerdown', onFirstClick);
  }, []);

  // Reset violation baseline whenever selected exam changes
  useEffect(() => {
    prevViolationsRef.current = new Map();
    baselineReadyRef.current = false;
    setLiveAlerts([]);
  }, [selectedExamId]);

  const loadMonitor = useCallback(async () => {
    if (!selectedExamId) {
      setMonitor(null);
      return;
    }
    setLoading(true);
    try {
      const res = await panelApi.getExamMonitor(selectedExamId);
      const nextMap = new Map<number, number>();
      const newlyFlagged: MonitorParticipant[] = [];
      for (const p of res.participants) {
        nextMap.set(p.user_id, p.violation_count || 0);
        if (baselineReadyRef.current) {
          const prev = prevViolationsRef.current.get(p.user_id) ?? 0;
          if ((p.violation_count || 0) > prev) {
            newlyFlagged.push(p);
          }
        }
      }
      prevViolationsRef.current = nextMap;
      baselineReadyRef.current = true;

      if (newlyFlagged.length > 0) {
        if (soundEnabledRef.current) {
          playProctorAlertChime();
        }
        const nowSec = Math.floor(Date.now() / 1000);
        setLiveAlerts((prev) => {
          const byUser = new Map<number, LiveViolationAlert>();
          for (const item of prev) {
            byUser.set(item.userId, item);
          }
          for (const p of newlyFlagged) {
            byUser.set(p.user_id, {
              userId: p.user_id,
              sessionId: p.session_id,
              nis: p.nis,
              nama: p.nama,
              violationCount: p.violation_count || 0,
              locked: p.locked,
              at: p.last_violation_at || nowSec,
            });
          }
          return Array.from(byUser.values())
            .sort((a, b) => {
              if (a.locked !== b.locked) return a.locked ? -1 : 1;
              return b.at - a.at;
            })
            .slice(0, 30);
        });
      } else {
        // Keep existing alert items synced if another proktor unlocked a student
        const latestByUser = new Map<number, MonitorParticipant>();
        for (const p of res.participants) {
          latestByUser.set(p.user_id, p);
        }
        setLiveAlerts((prev) =>
          prev.length === 0
            ? prev
            : prev.map((item) => {
                const fresh = latestByUser.get(item.userId);
                if (!fresh) return item;
                return {
                  ...item,
                  sessionId: fresh.session_id ?? item.sessionId,
                  violationCount: fresh.violation_count || item.violationCount,
                  locked: fresh.locked,
                };
              }),
        );
      }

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

  const handleToggleSound = () => {
    const next = !soundEnabled;
    setSoundEnabled(next);
    if (next) {
      unlockAudio();
      playProctorAlertChime();
    }
  };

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
    if (
      !window.confirm(
        `Lepaskan sesi login aktif untuk ${nama} (${nis}) agar bisa masuk di perangkat lain?`,
      )
    ) {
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

  const handleUnlock = async (sessionId: number, nis: string, nama: string) => {
    if (
      !window.confirm(
        `Buka kunci ujian untuk ${nama} (${nis})? Santri akan otomatis bisa melanjutkan mengerjakan (riwayat pelanggaran tetap tersimpan).`,
      )
    ) {
      return;
    }
    setBusyAction(`unlock-${sessionId}`);
    setMsg('');
    try {
      await panelApi.unlockSession(sessionId);
      setMsg(`Kunci ujian ${nama} (${nis}) berhasil dibuka. Santri bisa langsung melanjutkan.`);
      setLiveAlerts((prev) => prev.filter((a) => a.sessionId !== sessionId));
      if (logTarget?.session_id === sessionId) {
        setLogTarget((prev) =>
          prev ? { ...prev, locked: false, active_strikes: 0, locked_reason: '' } : null,
        );
      }
      await Promise.all([loadMonitor(), onRefreshAll()]);
    } catch (err) {
      setMsg(err instanceof Error ? err.message : 'Gagal membuka kunci sesi');
    } finally {
      setBusyAction('');
    }
  };

  const openViolationLog = async (p: MonitorParticipant) => {
    if (!p.session_id) return;
    setLogTarget(p);
    setLogRows([]);
    setLogError('');
    setLogLoading(true);
    try {
      const res = await panelApi.listSessionViolations(p.session_id);
      setLogRows(res.violations || []);
    } catch (err) {
      setLogError(err instanceof Error ? err.message : 'Gagal memuat riwayat pelanggaran');
    } finally {
      setLogLoading(false);
    }
  };

  const allParticipants = monitor?.participants || [];
  const examCounts = allParticipants.reduce(
    (acc, p) => {
      if (isJoinedExam(p)) acc.joined += 1;
      if (p.status === 'berjalan') acc.running += 1;
      if (p.status === 'menunggu_siap') acc.waiting += 1;
      if (p.status === 'menunggu_koreksi') acc.grading += 1;
      if (p.status === 'selesai') acc.finished += 1;
      if (p.locked) acc.locked += 1;
      if ((p.violation_count || 0) > 0) acc.withViolations += 1;
      return acc;
    },
    {
      joined: 0,
      running: 0,
      waiting: 0,
      grading: 0,
      finished: 0,
      locked: 0,
      withViolations: 0,
    },
  );

  const availableSessions = Array.from(
    new Set(allParticipants.map((p) => p.sesi || 0).filter((n) => n > 0)),
  ).sort((a, b) => a - b);

  const filtered = allParticipants.filter((p) => {
    if (sesiFilter !== 'all') {
      if (sesiFilter === '0' && (p.sesi || 0) !== 0) return false;
      if (sesiFilter !== '0' && String(p.sesi || 0) !== sesiFilter) return false;
    }
    if (statusFilter === 'joined' && !isJoinedExam(p)) return false;
    if (statusFilter === 'online' && !p.online) return false;
    if (statusFilter === 'locked' && !p.locked) return false;
    if (statusFilter === 'violations' && (p.violation_count || 0) === 0) return false;
    if (
      statusFilter !== 'all' &&
      statusFilter !== 'joined' &&
      statusFilter !== 'online' &&
      statusFilter !== 'locked' &&
      statusFilter !== 'violations' &&
      p.status !== statusFilter
    ) {
      return false;
    }
    if (search.trim()) {
      const q = search.trim().toLowerCase();
      if (
        !p.nis.toLowerCase().includes(q) &&
        !p.nama.toLowerCase().includes(q) &&
        !(p.kelas || '').toLowerCase().includes(q)
      ) {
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
            Kontrol pintu token ujian, pantau santri yang ikut ujian secara langsung, buka kunci
            anti-curang, dan lepas sesi bila ganti perangkat.
          </p>
        </div>
        <div className="toolbar-row">
          <button
            type="button"
            className={`btn btn-sm ${soundEnabled ? 'btn-primary' : 'btn-secondary'}`}
            onClick={handleToggleSound}
            title="Bunyikan lonceng lembut di laptop pengawas bila ada santri keluar dari ujian"
          >
            {soundEnabled ? '🔔 Bunyi Pengawas: NYALA' : '🔕 Bunyi Pengawas: MATI'}
          </button>
          <label
            style={{
              display: 'inline-flex',
              alignItems: 'center',
              gap: 6,
              fontSize: '0.86rem',
              fontWeight: 600,
            }}
          >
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

      {monitor ? (
        <div className="kpi-grid">
          <div className="kpi-card">
            <span className="kpi-label">Ikut Ujian Ini</span>
            <span className="kpi-val">
              {examCounts.joined}
              <span style={{ fontSize: '0.85rem', fontWeight: 500, color: 'var(--ink-muted)' }}>
                {' '}
                / {allParticipants.length}
              </span>
            </span>
          </div>
          <div className="kpi-card">
            <span className="kpi-label">Sedang Mengerjakan</span>
            <span className="kpi-val accent">{examCounts.running}</span>
          </div>
          <button
            type="button"
            className="kpi-card is-clickable"
            onClick={() => setStatusFilter(examCounts.locked > 0 ? 'locked' : 'violations')}
            title="Klik untuk memfilter santri yang terkunci atau memiliki pelanggaran"
          >
            <span className="kpi-label">Terkunci / Pelanggaran</span>
            <span
              className={`kpi-val ${examCounts.locked > 0 ? 'danger' : examCounts.withViolations > 0 ? 'warn' : ''}`}
            >
              {examCounts.locked}
              <span style={{ fontSize: '0.85rem', fontWeight: 600, color: 'var(--ink-muted)' }}>
                {' '}
                / {examCounts.withViolations}
              </span>
            </span>
          </button>
          <div className="kpi-card">
            <span className="kpi-label">Tunggu Koreksi Esai</span>
            <span className="kpi-val warn">{examCounts.grading}</span>
          </div>
          <div className="kpi-card">
            <span className="kpi-label">Selesai</span>
            <span className="kpi-val ok">{examCounts.finished}</span>
          </div>
        </div>
      ) : (
        stats && (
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
        )
      )}

      {exams.length === 0 ? (
        <div className="panel-card panel-empty-onboarding">
          <div className="onboarding-head">
            <span className="badge badge-accent">Siap Digunakan</span>
            <h2>Mulai Persiapan Ujian Pertama Anda</h2>
            <p>
              Server lokal sudah aktif. Ikuti dua langkah singkat di bawah ini sebelum membuka ruang ujian untuk santri.
            </p>
          </div>
          <div className="onboarding-steps-grid">
            <div className="onboarding-step-card">
              <span className="onboarding-step-num">1</span>
              <div className="onboarding-step-body">
                <strong>Siapkan Daftar Santri &amp; Kartu PIN</strong>
                <p>
                  Impor daftar santri dari Excel/CSV, bagi ke Sesi 1 / Sesi 2 secara otomatis, lalu cetak kartu ujian.
                </p>
                {onNavigateTab && (
                  <button
                    type="button"
                    className="btn btn-secondary btn-sm"
                    onClick={() => onNavigateTab('users')}
                  >
                    Buka Santri &amp; Kartu PIN →
                  </button>
                )}
              </div>
            </div>
            <div className="onboarding-step-card">
              <span className="onboarding-step-num">2</span>
              <div className="onboarding-step-body">
                <strong>Buat Ujian &amp; Bank Soal</strong>
                <p>
                  Atur durasi, jadwal sesi 24 jam, pengawasan anti-curang, dan isi soal Pilihan Ganda maupun Esai.
                </p>
                {canManageExams && onNavigateTab ? (
                  <button
                    type="button"
                    className="btn btn-primary btn-sm"
                    onClick={() => onNavigateTab('exams')}
                  >
                    + Buat Ujian Pertama
                  </button>
                ) : (
                  <span style={{ fontSize: '0.82rem', color: 'var(--ink-muted)' }}>
                    Minta Admin atau Guru membuat jadwal ujian terlebih dahulu.
                  </span>
                )}
              </div>
            </div>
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
                <div
                  style={{
                    fontSize: '0.78rem',
                    fontWeight: 700,
                    textTransform: 'uppercase',
                    color: 'var(--ink-secondary)',
                    marginBottom: 4,
                  }}
                >
                  Token Ujian Aktif
                </div>
                <div style={{ display: 'flex', alignItems: 'center', gap: 12, flexWrap: 'wrap' }}>
                  <span className="token-code-big">{monitor.exam.token}</span>
                  <span
                    className={`badge ${monitor.exam.token_active ? 'badge-ok' : 'badge-warn'}`}
                  >
                    {monitor.exam.token_active ? 'Pintu Terbuka' : 'Pintu Tertutup'}
                  </span>
                </div>
                {monitor.exam.shifts && monitor.exam.shifts.length > 0 && (
                  <div
                    style={{
                      display: 'flex',
                      flexWrap: 'wrap',
                      gap: 6,
                      marginTop: 8,
                    }}
                  >
                    {monitor.exam.shifts.map((sh) => {
                      const pad = (n: number) => String(n).padStart(2, '0');
                      const d1 = new Date(sh.mulai * 1000);
                      const d2 = new Date(sh.selesai * 1000);
                      const sStr = `${pad(d1.getHours())}:${pad(d1.getMinutes())}`;
                      const eStr = `${pad(d2.getHours())}:${pad(d2.getMinutes())}`;
                      return (
                        <button
                          key={sh.sesi}
                          type="button"
                          className={`badge ${sesiFilter === String(sh.sesi) ? 'badge-accent' : ''}`}
                          onClick={() =>
                            setSesiFilter((cur) => (cur === String(sh.sesi) ? 'all' : String(sh.sesi)))
                          }
                          title="Klik untuk memfilter tabel khusus sesi ini"
                        >
                          Sesi {sh.sesi}
                          {sh.label ? ` (${sh.label})` : ''}: {sStr}–{eStr}
                        </button>
                      );
                    })}
                  </div>
                )}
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

          {liveAlerts.length > 0 && (() => {
            const lockedInFeed = liveAlerts.filter((a) => a.locked).length;
            return (
              <div
                className={`proctor-alert-feed ${lockedInFeed > 0 ? 'has-locked' : ''}`}
                role="region"
                aria-live="polite"
                aria-label="Notifikasi Anti-Curang Langsung"
              >
                <div className="proctor-alert-head">
                  <div className="proctor-alert-title">
                    <span className="alert-pulse-dot" aria-hidden="true" />
                    <span>
                      Peringatan Anti-Curang: {liveAlerts.length} Santri Keluar Ujian
                      {lockedInFeed > 0 ? ` (${lockedInFeed} Terkunci)` : ''}
                    </span>
                  </div>
                  <div className="toolbar-row" style={{ gap: 6 }}>
                    <button
                      type="button"
                      className="btn btn-secondary btn-sm"
                      onClick={() => setStatusFilter(lockedInFeed > 0 ? 'locked' : 'violations')}
                    >
                      Lihat di Tabel
                    </button>
                    <button
                      type="button"
                      className="btn btn-secondary btn-sm"
                      onClick={() => setLiveAlerts([])}
                    >
                      Tandai Semua Dibaca
                    </button>
                  </div>
                </div>
                <div className="proctor-alert-list">
                  {liveAlerts.map((alert) => {
                    const matched = allParticipants.find((p) => p.user_id === alert.userId);
                    return (
                      <div
                        key={alert.userId}
                        className={`proctor-alert-item ${alert.locked ? 'is-locked' : ''}`}
                      >
                        <div className="proctor-alert-info">
                          <span className="proctor-alert-time">{formatClock(alert.at)}</span>
                          <span className="proctor-alert-name">{alert.nama}</span>
                          <span className="proctor-alert-nis">({alert.nis})</span>
                          {alert.locked ? (
                            <span className="badge badge-danger">
                              Terkunci · {alert.violationCount}x
                            </span>
                          ) : (
                            <span className="badge badge-warn">
                              Keluar {alert.violationCount}x
                            </span>
                          )}
                        </div>
                        <div className="proctor-alert-actions">
                          {alert.sessionId && (
                            <button
                              type="button"
                              className="btn btn-secondary btn-sm"
                              onClick={() =>
                                void openViolationLog(
                                  matched ?? {
                                    user_id: alert.userId,
                                    nis: alert.nis,
                                    nama: alert.nama,
                                    session_id: alert.sessionId,
                                    status: 'berjalan',
                                    answered_count: 0,
                                    total_questions: 0,
                                    remaining_seconds: 0,
                                    has_active_login: true,
                                    online: true,
                                    violation_count: alert.violationCount,
                                    active_strikes: alert.violationCount,
                                    locked: alert.locked,
                                  },
                                )
                              }
                            >
                              Log
                            </button>
                          )}
                          {alert.locked && alert.sessionId && (
                            <button
                              type="button"
                              className="btn btn-danger btn-sm"
                              disabled={busyAction === `unlock-${alert.sessionId}`}
                              onClick={() =>
                                void handleUnlock(alert.sessionId!, alert.nis, alert.nama)
                              }
                            >
                              {busyAction === `unlock-${alert.sessionId}`
                                ? 'Membuka...'
                                : 'Buka Kunci'}
                            </button>
                          )}
                          <button
                            type="button"
                            className="alert-dismiss-btn"
                            title="Tutup notifikasi santri ini"
                            aria-label={`Tutup notifikasi ${alert.nama}`}
                            onClick={() =>
                              setLiveAlerts((prev) =>
                                prev.filter((item) => item.userId !== alert.userId),
                              )
                            }
                          >
                            ×
                          </button>
                        </div>
                      </div>
                    );
                  })}
                </div>
              </div>
            );
          })()}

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
              <option value="joined">Peserta Ujian Ini ({examCounts.joined})</option>
              <option value="locked">Terkunci — Butuh Buka Kunci ({examCounts.locked})</option>
              <option value="violations">Ada Pelanggaran ({examCounts.withViolations})</option>
              <option value="online">Sedang Online</option>
              <option value="berjalan">Sedang Mengerjakan ({examCounts.running})</option>
              <option value="menunggu_siap">Unduh Paket ({examCounts.waiting})</option>
              <option value="menunggu_koreksi">Menunggu Koreksi ({examCounts.grading})</option>
              <option value="selesai">Selesai ({examCounts.finished})</option>
              <option value="belum_mulai">Belum Mulai</option>
              <option value="all">Semua Santri Terdaftar ({allParticipants.length})</option>
            </select>
            {availableSessions.length > 0 && (
              <select
                className="select-input"
                style={{ minHeight: 40 }}
                value={sesiFilter}
                onChange={(e) => setSesiFilter(e.target.value)}
              >
                <option value="all">Semua Sesi</option>
                {availableSessions.map((s) => (
                  <option key={s} value={String(s)}>
                    Sesi {s} ({allParticipants.filter((p) => (p.sesi || 0) === s).length})
                  </option>
                ))}
                {allParticipants.some((p) => !p.sesi) && (
                  <option value="0">Tanpa Sesi</option>
                )}
              </select>
            )}
            {loading && (
              <span style={{ fontSize: '0.82rem', color: 'var(--ink-muted)' }}>Memperbarui...</span>
            )}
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
                  <th>Pelanggaran</th>
                  <th>Skor</th>
                  <th>Aksi Proktor</th>
                </tr>
              </thead>
              <tbody>
                {filtered.length === 0 ? (
                  <tr>
                    <td
                      colSpan={9}
                      style={{ textAlign: 'center', color: 'var(--ink-muted)', padding: 24 }}
                    >
                      {statusFilter === 'joined' && !search.trim()
                        ? 'Belum ada santri yang masuk ke ujian ini. Buka pintu token agar santri bisa login.'
                        : 'Tidak ada peserta yang cocok dengan filter.'}
                    </td>
                  </tr>
                ) : (
                  filtered.map((p) => {
                    const st = STATUS_LABELS[p.status] ?? { label: p.status, badge: 'badge' };
                    return (
                      <tr
                        key={p.user_id}
                        style={p.locked ? { background: 'var(--danger-soft)' } : undefined}
                      >
                        <td style={{ fontFamily: 'var(--font-mono)', fontWeight: 600 }}>{p.nis}</td>
                        <td>
                          <div style={{ fontWeight: 600 }}>{p.nama}</div>
                          {(p.sesi && p.sesi > 0) || p.kelas ? (
                            <div
                              style={{
                                display: 'flex',
                                alignItems: 'center',
                                gap: 6,
                                marginTop: 2,
                                fontSize: '0.75rem',
                                color: 'var(--ink-muted)',
                              }}
                            >
                              {p.sesi && p.sesi > 0 ? (
                                <span
                                  className="badge badge-accent"
                                  style={{ padding: '1px 7px', fontSize: '0.7rem' }}
                                >
                                  Sesi {p.sesi}
                                </span>
                              ) : null}
                              {p.kelas ? <span>{p.kelas}</span> : null}
                            </div>
                          ) : null}
                        </td>
                        <td>
                          <span className={st.badge}>{st.label}</span>
                        </td>
                        <td style={{ fontVariantNumeric: 'tabular-nums' }}>
                          {p.answered_count} / {p.total_questions}
                        </td>
                        <td
                          style={{
                            fontFamily: 'var(--font-mono)',
                            fontVariantNumeric: 'tabular-nums',
                          }}
                        >
                          {p.status === 'berjalan' ? formatCountdown(p.remaining_seconds) : '—'}
                        </td>
                        <td>
                          {p.online ? (
                            <span className="badge badge-ok">Online</span>
                          ) : p.has_active_login ? (
                            <span className="badge">Terdaftar</span>
                          ) : (
                            <span style={{ color: 'var(--ink-muted)', fontSize: '0.82rem' }}>
                              Offline
                            </span>
                          )}
                        </td>
                        <td>
                          {p.locked && p.session_id ? (
                            <button
                              type="button"
                              className="badge badge-danger"
                              onClick={() => void openViolationLog(p)}
                              title="Klik untuk melihat log pelanggaran detail"
                            >
                              Terkunci ({p.violation_count}x)
                            </button>
                          ) : p.violation_count > 0 && p.session_id ? (
                            <button
                              type="button"
                              className="badge badge-warn"
                              onClick={() => void openViolationLog(p)}
                              title="Klik untuk melihat log pelanggaran detail"
                            >
                              {p.violation_count}x keluar
                            </button>
                          ) : p.session_id ? (
                            <span style={{ color: 'var(--ok)', fontSize: '0.82rem', fontWeight: 600 }}>
                              Aman
                            </span>
                          ) : (
                            <span style={{ color: 'var(--ink-muted)', fontSize: '0.82rem' }}>—</span>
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
                          <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
                            {p.locked && p.session_id && (
                              <button
                                type="button"
                                className="btn btn-danger btn-sm"
                                disabled={busyAction === `unlock-${p.session_id}`}
                                onClick={() => void handleUnlock(p.session_id!, p.nis, p.nama)}
                              >
                                {busyAction === `unlock-${p.session_id}`
                                  ? 'Membuka...'
                                  : 'Buka Kunci'}
                              </button>
                            )}
                            {p.has_active_login && (
                              <button
                                type="button"
                                className="btn btn-secondary btn-sm"
                                disabled={busyAction === `rel-${p.user_id}`}
                                onClick={() => void handleRelease(p.user_id, p.nis, p.nama)}
                              >
                                {busyAction === `rel-${p.user_id}` ? 'Melepas...' : 'Release Sesi'}
                              </button>
                            )}
                            {!p.locked && !p.has_active_login && (
                              <span style={{ color: 'var(--ink-muted)', fontSize: '0.8rem' }}>
                                —
                              </span>
                            )}
                          </div>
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

      {logTarget && (
        <div
          className="overlay-backdrop is-centered"
          role="dialog"
          aria-modal="true"
          aria-label="Riwayat Pelanggaran Anti-Curang"
          onClick={() => setLogTarget(null)}
        >
          <div
            className="modal-card"
            style={{ maxWidth: 560 }}
            onClick={(e) => e.stopPropagation()}
          >
            <div className="drawer-header">
              <div>
                <h3>Log Pelanggaran Anti-Curang</h3>
                <div style={{ fontSize: '0.86rem', color: 'var(--ink-secondary)', marginTop: 2 }}>
                  <strong>{logTarget.nama}</strong> ({logTarget.nis}) — Total{' '}
                  <strong>{logTarget.violation_count}x</strong> pelanggaran
                </div>
              </div>
              <button
                type="button"
                className="btn btn-secondary btn-sm"
                onClick={() => setLogTarget(null)}
              >
                Tutup
              </button>
            </div>

            {logTarget.locked && (
              <div className="alert alert-danger" style={{ margin: 0 }}>
                <span className="alert-title">Sesi Sedang Terkunci</span>
                <span>
                  Santri tidak dapat mengirim jawaban sampai pengawas menekan tombol{' '}
                  <strong>Buka Kunci</strong>.
                </span>
              </div>
            )}

            {logLoading ? (
              <div style={{ padding: 16, textAlign: 'center', color: 'var(--ink-muted)' }}>
                Memuat catatan pelanggaran...
              </div>
            ) : logError ? (
              <div className="alert alert-danger">{logError}</div>
            ) : logRows.length === 0 ? (
              <div style={{ padding: 16, textAlign: 'center', color: 'var(--ink-muted)' }}>
                Tidak ada detail pelanggaran yang tercatat.
              </div>
            ) : (
              <div className="table-scroll" style={{ maxHeight: 300 }}>
                <table className="data-table">
                  <thead>
                    <tr>
                      <th>Waktu</th>
                      <th>Jenis Pelanggaran</th>
                      <th>Durasi</th>
                    </tr>
                  </thead>
                  <tbody>
                    {logRows.map((row) => (
                      <tr key={row.id}>
                        <td style={{ fontFamily: 'var(--font-mono)', whiteSpace: 'nowrap' }}>
                          {formatClock(row.created_at)}
                        </td>
                        <td>
                          <div style={{ fontWeight: 600 }}>{violationKindLabel(row.kind)}</div>
                          {row.detail && (
                            <div style={{ fontSize: '0.8rem', color: 'var(--ink-muted)' }}>
                              {row.detail}
                            </div>
                          )}
                        </td>
                        <td style={{ fontVariantNumeric: 'tabular-nums', whiteSpace: 'nowrap' }}>
                          {row.duration_sec > 0 ? `${row.duration_sec} dtk` : '< 1 dtk'}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}

            <div className="modal-actions">
              {logTarget.locked && logTarget.session_id && (
                <button
                  type="button"
                  className="btn btn-danger"
                  disabled={busyAction === `unlock-${logTarget.session_id}`}
                  onClick={() =>
                    void handleUnlock(logTarget.session_id!, logTarget.nis, logTarget.nama)
                  }
                >
                  {busyAction === `unlock-${logTarget.session_id}`
                    ? 'Membuka Kunci...'
                    : 'Buka Kunci Ujian'}
                </button>
              )}
              <button
                type="button"
                className="btn btn-secondary"
                onClick={() => setLogTarget(null)}
              >
                Tutup
              </button>
            </div>
          </div>
        </div>
      )}
    </>
  );
}
