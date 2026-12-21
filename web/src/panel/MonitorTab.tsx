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
function randomToken(len = 6, exclude = ''): string {
  for (let attempt = 0; attempt < 10; attempt++) {
    let out = '';
    for (let i = 0; i < len; i++) {
      out += UNAMBIGUOUS[Math.floor(Math.random() * UNAMBIGUOUS.length)];
    }
    if (!exclude || out !== exclude.toUpperCase()) return out;
  }
  return 'K7M9P2';
}

const STATUS_LABELS: Record<string, { label: string; cls: string }> = {
  belum_mulai: { label: 'Belum Mulai', cls: 'bg-subtle border-line text-ink-2' },
  menunggu_siap: { label: 'Unduh Paket', cls: 'bg-warn-soft border-warn-border text-warn' },
  berjalan: { label: 'Mengerjakan', cls: 'bg-brand-soft border-brand-border text-brand' },
  menunggu_koreksi: { label: 'Tunggu Koreksi', cls: 'bg-warn-soft border-warn-border text-warn' },
  selesai: { label: 'Selesai', cls: 'bg-ok-soft border-ok-border text-ok' },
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
  at: number;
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
  const [tokenTTL, setTokenTTL] = useState<number>(180); // default 3 menit
  const [tokenRemSec, setTokenRemSec] = useState<number>(0);

  // Violation Log Modal state
  const [logTarget, setLogTarget] = useState<MonitorParticipant | null>(null);
  const [logRows, setLogRows] = useState<SessionViolationLog[]>([]);
  const [logLoading, setLogLoading] = useState(false);
  const [logError, setLogError] = useState('');

  const prevViolationsRef = useRef<Map<number, number>>(new Map());
  const baselineReadyRef = useRef<boolean>(false);
  const soundEnabledRef = useRef<boolean>(soundEnabled);
  soundEnabledRef.current = soundEnabled;

  useEffect(() => {
    const onFirstClick = () => unlockAudio();
    window.addEventListener('pointerdown', onFirstClick, { once: true });
    return () => window.removeEventListener('pointerdown', onFirstClick);
  }, []);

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
          for (const item of prev) byUser.set(item.userId, item);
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
        const latestByUser = new Map<number, MonitorParticipant>();
        for (const p of res.participants) latestByUser.set(p.user_id, p);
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
      setTokenRemSec(res.exam.token_remaining_seconds ?? 0);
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
    const id = window.setInterval(() => void loadMonitor(), 5000);
    return () => window.clearInterval(id);
  }, [autoRefresh, selectedExamId, loadMonitor]);

  // Smooth 1-second local countdown for active expiring token
  useEffect(() => {
    if (!monitor?.exam.token_active || !monitor.exam.token_expires_at) return;
    if (tokenRemSec <= 0) return;
    const id = window.setInterval(() => {
      setTokenRemSec((prev) => (prev <= 1 ? 0 : prev - 1));
    }, 1000);
    return () => window.clearInterval(id);
  }, [monitor?.exam.token_active, monitor?.exam.token_expires_at, tokenRemSec > 0]);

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
      const ttl = active ? tokenTTL : 0;
      const res = await panelApi.setExamToken(selectedExamId, active, newToken, ttl);
      setTokenRemSec(res.token_remaining_seconds ?? 0);
      await Promise.all([loadMonitor(), onRefreshAll()]);
      const ttlNote = ttl > 0 ? ` (berlaku ${Math.round(ttl / 60)} menit)` : ' (tanpa batas waktu)';
      setMsg(
        newToken
          ? `Token ujian diganti menjadi ${newToken}${active ? ` — DIBUKA${ttlNote}` : ' (Ditutup)'}.`
          : active
            ? `Pintu token ujian DIBUKA${ttlNote} — santri kini dapat memasukkan token.`
            : 'Pintu token ujian DITUTUP — santri baru tidak bisa masuk.',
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
      {/* Header Row */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-xl sm:text-2xl font-bold tracking-tight text-ink m-0">
            Ruang Proktor &amp; Monitoring Live
          </h1>
          <p className="text-sm text-ink-3 mt-0.5 m-0">
            Kontrol pintu token ujian, pantau santri secara langsung, buka kunci anti-curang, dan lepas sesi ganti perangkat.
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-2.5">
          <button
            type="button"
            onClick={handleToggleSound}
            title="Bunyikan lonceng lembut di laptop pengawas bila ada santri keluar dari ujian"
            className={`inline-flex items-center gap-1.5 h-9 px-3.5 rounded-xl text-xs font-bold border transition ${
              soundEnabled
                ? 'bg-brand border-brand text-sheet hover:bg-brand-hover'
                : 'bg-sheet border-line-strong text-ink-2 hover:bg-subtle'
            }`}
          >
            {soundEnabled ? '🔔 Bunyi Pengawas: NYALA' : '🔕 Bunyi Pengawas: MATI'}
          </button>
          <label className="inline-flex items-center gap-1.5 text-xs font-semibold text-ink-2 px-2.5 h-9 rounded-xl bg-sheet border border-line">
            <input
              type="checkbox"
              checked={autoRefresh}
              onChange={(e) => setAutoRefresh(e.target.checked)}
              className="accent-brand"
            />
            Auto 5 dtk
          </label>
          <button
            type="button"
            onClick={() => void Promise.all([loadMonitor(), onRefreshAll()])}
            className="inline-flex items-center h-9 px-3.5 rounded-xl border border-line-strong bg-sheet text-xs font-semibold text-ink hover:bg-subtle transition"
          >
            Muat Ulang
          </button>
        </div>
      </div>

      {/* KPI Strip */}
      {monitor ? (
        <div className="grid grid-cols-2 sm:grid-cols-3 lg:grid-cols-5 gap-3">
          <div className="rounded-2xl bg-sheet border border-line p-4 flex flex-col gap-1 shadow-[0_1px_3px_rgba(24,33,44,0.03)]">
            <span className="text-xs font-semibold text-ink-3">Ikut Ujian Ini</span>
            <div className="flex items-baseline gap-1.5">
              <span className="text-2xl font-extrabold tracking-tight tabular-nums text-ink">
                {examCounts.joined}
              </span>
              <span className="text-xs font-medium text-ink-3">/ {allParticipants.length}</span>
            </div>
          </div>

          <div className="rounded-2xl bg-sheet border border-line border-t-[3px] border-t-brand p-4 flex flex-col gap-1 shadow-[0_1px_3px_rgba(24,33,44,0.03)]">
            <span className="text-xs font-semibold text-ink-3">Sedang Mengerjakan</span>
            <span className="text-2xl font-extrabold tracking-tight tabular-nums text-brand">
              {examCounts.running}
            </span>
          </div>

          <button
            type="button"
            onClick={() => setStatusFilter(examCounts.locked > 0 ? 'locked' : 'violations')}
            title="Klik untuk memfilter santri yang terkunci atau memiliki pelanggaran"
            className={`text-left rounded-2xl border border-t-[3px] p-4 flex flex-col gap-1 transition shadow-[0_1px_3px_rgba(24,33,44,0.03)] ${
              examCounts.locked > 0
                ? 'bg-danger-soft/50 border-danger-border border-t-danger hover:bg-danger-soft'
                : 'bg-sheet border-line border-t-warn hover:bg-warn-soft/40'
            }`}
          >
            <span className="text-xs font-semibold text-ink-3">Terkunci / Pelanggaran</span>
            <div className="flex items-baseline gap-1.5">
              <span
                className={`text-2xl font-extrabold tracking-tight tabular-nums ${
                  examCounts.locked > 0
                    ? 'text-danger'
                    : examCounts.withViolations > 0
                      ? 'text-warn'
                      : 'text-ink'
                }`}
              >
                {examCounts.locked}
              </span>
              <span className="text-xs font-semibold text-ink-3">/ {examCounts.withViolations}</span>
            </div>
          </button>

          <div className="rounded-2xl bg-sheet border border-line p-4 flex flex-col gap-1 shadow-[0_1px_3px_rgba(24,33,44,0.03)]">
            <span className="text-xs font-semibold text-ink-3">Tunggu Koreksi Esai</span>
            <span className="text-2xl font-extrabold tracking-tight tabular-nums text-warn">
              {examCounts.grading}
            </span>
          </div>

          <div className="rounded-2xl bg-sheet border border-line border-t-[3px] border-t-ok p-4 flex flex-col gap-1 shadow-[0_1px_3px_rgba(24,33,44,0.03)]">
            <span className="text-xs font-semibold text-ink-3">Selesai</span>
            <span className="text-2xl font-extrabold tracking-tight tabular-nums text-ok">
              {examCounts.finished}
            </span>
          </div>
        </div>
      ) : (
        stats && (
          <div className="grid grid-cols-2 sm:grid-cols-3 lg:grid-cols-5 gap-3">
            {[
              { label: 'Total Santri', val: stats.students, cls: 'text-ink' },
              { label: 'Sedang Mengerjakan', val: stats.running_sessions, cls: 'text-brand' },
              { label: 'Unduh Paket', val: stats.waiting_sessions, cls: 'text-warn' },
              { label: 'Tunggu Koreksi Esai', val: stats.needs_grading_sessions, cls: 'text-warn' },
              { label: 'Selesai', val: stats.finished_sessions, cls: 'text-ok' },
            ].map((k) => (
              <div
                key={k.label}
                className="rounded-2xl bg-sheet border border-line p-4 flex flex-col gap-1 shadow-[0_1px_3px_rgba(24,33,44,0.03)]"
              >
                <span className="text-xs font-semibold text-ink-3">{k.label}</span>
                <span className={`text-2xl font-extrabold tracking-tight tabular-nums ${k.cls}`}>
                  {k.val}
                </span>
              </div>
            ))}
          </div>
        )
      )}

      {/* Main Content Card */}
      {exams.length === 0 ? (
        <section className="rounded-2xl bg-sheet border border-line p-6 sm:p-7 shadow-[0_2px_12px_rgba(24,33,44,0.04)] space-y-5">
          <div>
            <span className="inline-flex items-center px-2.5 py-0.5 rounded-full text-xs font-bold bg-brand-soft border border-brand-border text-brand">
              Siap Digunakan
            </span>
            <h2 className="mt-2.5 text-lg sm:text-xl font-bold tracking-tight text-ink m-0">
              Mulai Persiapan Ujian Pertama Anda
            </h2>
            <p className="mt-1 text-sm text-ink-2 max-w-[58ch] m-0">
              Server lokal sudah aktif. Ikuti dua langkah singkat berikut sebelum membuka pintu token untuk santri.
            </p>
          </div>

          <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
            <div className="flex items-start gap-3.5 p-4 sm:p-5 rounded-2xl bg-canvas border border-line">
              <span className="w-8 h-8 rounded-full bg-brand text-sheet font-extrabold text-sm flex items-center justify-center shrink-0">
                1
              </span>
              <div className="space-y-2">
                <div className="font-bold text-ink text-sm">Siapkan Daftar Santri &amp; Kartu PIN</div>
                <p className="text-xs text-ink-2 leading-relaxed m-0">
                  Impor daftar santri dari Excel/CSV, bagi ke Sesi 1 / Sesi 2 secara otomatis, lalu cetak kartu ujian berlogo Ainul Huda.
                </p>
                {onNavigateTab && (
                  <button
                    type="button"
                    onClick={() => onNavigateTab('users')}
                    className="inline-flex items-center h-9 px-3.5 rounded-lg border border-line-strong bg-sheet text-xs font-semibold text-ink hover:bg-subtle transition"
                  >
                    Buka Santri &amp; Kartu PIN →
                  </button>
                )}
              </div>
            </div>

            <div className="flex items-start gap-3.5 p-4 sm:p-5 rounded-2xl bg-canvas border border-line">
              <span className="w-8 h-8 rounded-full bg-brand text-sheet font-extrabold text-sm flex items-center justify-center shrink-0">
                2
              </span>
              <div className="space-y-2">
                <div className="font-bold text-ink text-sm">Buat Ujian &amp; Bank Soal</div>
                <p className="text-xs text-ink-2 leading-relaxed m-0">
                  Atur durasi, jadwal sesi 24 jam, pengawasan anti-curang, dan isi soal Pilihan Ganda maupun Esai.
                </p>
                {canManageExams && onNavigateTab ? (
                  <button
                    type="button"
                    onClick={() => onNavigateTab('exams')}
                    className="inline-flex items-center h-9 px-4 rounded-lg bg-brand text-sheet text-xs font-bold hover:bg-brand-hover transition"
                  >
                    + Buat Ujian Pertama
                  </button>
                ) : (
                  <span className="block text-xs text-ink-3">
                    Minta Admin atau Guru membuat jadwal ujian terlebih dahulu.
                  </span>
                )}
              </div>
            </div>
          </div>
        </section>
      ) : (
        <section className="rounded-2xl bg-sheet border border-line p-4 sm:p-6 shadow-[0_2px_12px_rgba(24,33,44,0.04)] space-y-4">
          {/* Exam Selector */}
          <div className="flex flex-wrap items-center gap-3">
            <label htmlFor="mon-exam" className="text-sm font-bold text-ink">
              Pilih Ujian:
            </label>
            <select
              id="mon-exam"
              value={selectedExamId ?? ''}
              onChange={(e) => onSelectExam(Number(e.target.value))}
              className="h-10 px-3 rounded-xl border border-line-strong bg-[#fffefa] text-sm font-medium text-ink focus:outline-none focus:border-brand focus:ring-4 focus:ring-brand-soft"
            >
              {exams.map((ex) => (
                <option key={ex.id} value={ex.id}>
                  {ex.judul} ({ex.question_count} soal)
                </option>
              ))}
            </select>
          </div>

          {/* Token Gate Control Banner */}
          {monitor &&
            (() => {
              const hasExpiry = Boolean(monitor.exam.token_expires_at && monitor.exam.token_expires_at > 0);
              const isExpired = monitor.exam.token_active && hasExpiry && tokenRemSec <= 0;
              const isEffectivelyOpen = monitor.exam.token_active && !isExpired;
              const ttlMinLabel = tokenTTL > 0 ? `${Math.round(tokenTTL / 60)} Mnt` : 'Tanpa Batas';

              return (
                <div
                  className={`flex flex-wrap items-center justify-between gap-4 p-4 sm:p-5 rounded-2xl border ${
                    isExpired
                      ? 'bg-danger-soft/50 border-danger-border'
                      : 'bg-brand-soft/80 border-brand-border'
                  }`}
                >
                  <div>
                    <div className="text-[11px] font-bold uppercase tracking-wider text-ink-2 mb-1">
                      Token Ujian {isExpired ? '(Sudah Kedaluwarsa)' : 'Aktif'}
                    </div>
                    <div className="flex items-center gap-3 flex-wrap">
                      <span
                        className={`font-mono text-2xl sm:text-3xl font-extrabold tracking-[0.16em] leading-none ${
                          isExpired ? 'text-danger/60 line-through' : 'text-brand'
                        }`}
                      >
                        {monitor.exam.token}
                      </span>

                      {isExpired ? (
                        <span className="inline-flex items-center gap-1.5 px-3 py-1 rounded-full text-xs font-bold border bg-danger-soft border-danger-border text-danger">
                          <span className="w-1.5 h-1.5 rounded-full bg-danger" />
                          Kedaluwarsa (00:00)
                        </span>
                      ) : isEffectivelyOpen ? (
                        <span
                          className={`inline-flex items-center gap-1.5 px-3 py-1 rounded-full text-xs font-bold border font-mono ${
                            hasExpiry && tokenRemSec <= 30
                              ? 'bg-warn-soft border-warn-border text-warn animate-pulse'
                              : 'bg-ok-soft border-ok-border text-ok'
                          }`}
                        >
                          <span
                            className={`w-1.5 h-1.5 rounded-full ${
                              hasExpiry && tokenRemSec <= 30 ? 'bg-warn' : 'bg-ok'
                            }`}
                          />
                          {hasExpiry
                            ? `Aktif · Sisa ${formatCountdown(tokenRemSec)}`
                            : 'Aktif (Tanpa Batas)'}
                        </span>
                      ) : (
                        <span className="inline-flex items-center gap-1.5 px-3 py-1 rounded-full text-xs font-bold border bg-warn-soft border-warn-border text-warn">
                          <span className="w-1.5 h-1.5 rounded-full bg-warn" />
                          Pintu Tertutup
                        </span>
                      )}
                    </div>

                    {monitor.exam.shifts && monitor.exam.shifts.length > 0 && (
                      <div className="flex flex-wrap gap-1.5 mt-3">
                        {monitor.exam.shifts.map((sh) => {
                          const pad = (n: number) => String(n).padStart(2, '0');
                          const d1 = new Date(sh.mulai * 1000);
                          const d2 = new Date(sh.selesai * 1000);
                          const sStr = `${pad(d1.getHours())}:${pad(d1.getMinutes())}`;
                          const eStr = `${pad(d2.getHours())}:${pad(d2.getMinutes())}`;
                          const active = sesiFilter === String(sh.sesi);
                          return (
                            <button
                              key={sh.sesi}
                              type="button"
                              onClick={() => {
                                const nextSesi = sesiFilter === String(sh.sesi) ? 'all' : String(sh.sesi);
                                setSesiFilter(nextSesi);
                                if (nextSesi !== 'all' && statusFilter === 'joined' && examCounts.joined === 0) {
                                  setStatusFilter('all');
                                }
                              }}
                              title="Klik untuk memfilter tabel khusus sesi ini"
                              className={`px-2.5 py-1 rounded-full text-xs font-semibold border transition ${
                                active
                                  ? 'bg-brand border-brand text-sheet'
                                  : 'bg-sheet/80 border-brand-border text-ink hover:bg-sheet'
                              }`}
                            >
                              Sesi {sh.sesi}
                              {sh.label ? ` (${sh.label})` : ''}: {sStr}–{eStr}
                            </button>
                          );
                        })}
                      </div>
                    )}
                  </div>

                  <div className="flex flex-wrap items-center gap-2">
                    <select
                      aria-label="Masa berlaku token"
                      value={tokenTTL}
                      onChange={(e) => setTokenTTL(Number(e.target.value))}
                      className="h-10 px-2.5 rounded-xl bg-sheet border border-line-strong text-xs font-bold text-ink focus:outline-none focus:border-brand"
                      title="Masa berlaku token setiap kali dibuka atau diacak"
                    >
                      <option value={180}>Berlaku 3 Menit</option>
                      <option value={300}>Berlaku 5 Menit</option>
                      <option value={600}>Berlaku 10 Menit</option>
                      <option value={0}>Tanpa Batas</option>
                    </select>

                    {isEffectivelyOpen ? (
                      <>
                        <button
                          type="button"
                          disabled={busyAction === 'token'}
                          onClick={() => void handleToggleToken(false)}
                          className="h-10 px-4 rounded-xl text-xs font-bold bg-sheet border border-danger-border text-danger hover:bg-danger-soft transition"
                        >
                          Tutup Pintu Token
                        </button>
                        <button
                          type="button"
                          disabled={busyAction === 'token'}
                          onClick={() =>
                            void handleToggleToken(true, randomToken(6, monitor.exam.token))
                          }
                          className="h-10 px-3.5 rounded-xl bg-sheet border border-line-strong text-xs font-bold text-ink hover:bg-subtle transition"
                        >
                          Acak Token Baru ({ttlMinLabel})
                        </button>
                      </>
                    ) : (
                      <button
                        type="button"
                        disabled={busyAction === 'token'}
                        onClick={() =>
                          void handleToggleToken(true, randomToken(6, monitor.exam.token))
                        }
                        className="h-10 px-4 rounded-xl text-xs font-bold bg-brand text-sheet hover:bg-brand-hover transition"
                      >
                        {isExpired
                          ? `Rilis Token Acak Baru (${ttlMinLabel})`
                          : `Buka & Acak Token (${ttlMinLabel})`}
                      </button>
                    )}
                  </div>
                </div>
              );
            })()}

          {/* Live Anti-Cheat Incident Queue */}
          {liveAlerts.length > 0 &&
            (() => {
              const lockedInFeed = liveAlerts.filter((a) => a.locked).length;
              return (
                <div
                  role="region"
                  aria-live="polite"
                  aria-label="Notifikasi Anti-Curang Langsung"
                  className={`rounded-2xl border overflow-hidden shadow-sm ${
                    lockedInFeed > 0 ? 'border-danger-border' : 'border-warn-border'
                  }`}
                >
                  <div
                    className={`flex flex-wrap items-center justify-between gap-2.5 px-4 py-2.5 border-b ${
                      lockedInFeed > 0
                        ? 'bg-danger-soft border-danger-border text-danger'
                        : 'bg-warn-soft border-warn-border text-warn'
                    }`}
                  >
                    <div className="flex items-center gap-2 text-sm font-bold">
                      <span className="w-2.5 h-2.5 rounded-full bg-current animate-pulse" />
                      <span>
                        Peringatan Anti-Curang: {liveAlerts.length} Santri Keluar Ujian
                        {lockedInFeed > 0 ? ` (${lockedInFeed} Terkunci)` : ''}
                      </span>
                    </div>
                    <div className="flex items-center gap-1.5">
                      <button
                        type="button"
                        onClick={() => setStatusFilter(lockedInFeed > 0 ? 'locked' : 'violations')}
                        className="h-8 px-2.5 rounded-lg bg-sheet/90 border border-line-strong text-xs font-semibold text-ink hover:bg-sheet transition"
                      >
                        Lihat di Tabel
                      </button>
                      <button
                        type="button"
                        onClick={() => setLiveAlerts([])}
                        className="h-8 px-2.5 rounded-lg bg-sheet/90 border border-line-strong text-xs font-semibold text-ink hover:bg-sheet transition"
                      >
                        Tandai Semua Dibaca
                      </button>
                    </div>
                  </div>

                  <div className="max-h-[230px] overflow-y-auto divide-y divide-line bg-sheet">
                    {liveAlerts.map((alert) => {
                      const matched = allParticipants.find((p) => p.user_id === alert.userId);
                      return (
                        <div
                          key={alert.userId}
                          className={`flex flex-wrap items-center justify-between gap-2.5 px-4 py-2.5 ${
                            alert.locked ? 'bg-[#fff8f8]' : 'bg-sheet'
                          }`}
                        >
                          <div className="flex flex-wrap items-center gap-2 min-w-0">
                            <span className="font-mono text-xs text-ink-3 bg-subtle px-1.5 py-0.5 rounded">
                              {formatClock(alert.at)}
                            </span>
                            <span className="font-bold text-sm text-ink">{alert.nama}</span>
                            <span className="font-mono text-xs text-ink-2">({alert.nis})</span>
                            {alert.locked ? (
                              <span className="px-2.5 py-0.5 rounded-full text-xs font-bold bg-danger-soft border border-danger-border text-danger">
                                Terkunci · {alert.violationCount}x
                              </span>
                            ) : (
                              <span className="px-2.5 py-0.5 rounded-full text-xs font-bold bg-warn-soft border border-warn-border text-warn">
                                Keluar {alert.violationCount}x
                              </span>
                            )}
                          </div>
                          <div className="flex items-center gap-1.5 shrink-0">
                            {alert.sessionId && (
                              <button
                                type="button"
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
                                className="h-8 px-2.5 rounded-lg border border-line-strong bg-sheet text-xs font-semibold text-ink hover:bg-subtle transition"
                              >
                                Log
                              </button>
                            )}
                            {alert.locked && alert.sessionId && (
                              <button
                                type="button"
                                disabled={busyAction === `unlock-${alert.sessionId}`}
                                onClick={() =>
                                  void handleUnlock(alert.sessionId!, alert.nis, alert.nama)
                                }
                                className="h-8 px-3 rounded-lg bg-danger text-sheet text-xs font-bold hover:bg-danger-hover transition"
                              >
                                {busyAction === `unlock-${alert.sessionId}`
                                  ? 'Membuka...'
                                  : 'Buka Kunci'}
                              </button>
                            )}
                            <button
                              type="button"
                              title="Tutup notifikasi santri ini"
                              aria-label={`Tutup notifikasi ${alert.nama}`}
                              onClick={() =>
                                setLiveAlerts((prev) =>
                                  prev.filter((item) => item.userId !== alert.userId),
                                )
                              }
                              className="w-7 h-7 rounded-lg text-ink-3 hover:bg-subtle hover:text-ink flex items-center justify-center text-base leading-none"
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
            <div
              role="status"
              className="rounded-xl border border-brand-border bg-brand-soft px-4 py-3 text-sm text-brand font-medium"
            >
              {msg}
            </div>
          )}

          {/* Filter Toolbar */}
          <div className="flex flex-wrap items-center gap-2.5">
            <input
              type="search"
              placeholder="Cari NIS, nama, atau kelas..."
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              className="h-10 w-full sm:w-64 px-3.5 rounded-xl border border-line-strong bg-[#fffefa] text-sm text-ink placeholder:text-ink-3/70 focus:outline-none focus:border-brand focus:ring-4 focus:ring-brand-soft"
            />
            <select
              value={statusFilter}
              onChange={(e) => setStatusFilter(e.target.value)}
              className="h-10 px-3 rounded-xl border border-line-strong bg-[#fffefa] text-sm text-ink focus:outline-none focus:border-brand"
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
                value={sesiFilter}
                onChange={(e) => setSesiFilter(e.target.value)}
                className="h-10 px-3 rounded-xl border border-line-strong bg-[#fffefa] text-sm text-ink focus:outline-none focus:border-brand"
              >
                <option value="all">Semua Sesi</option>
                {availableSessions.map((s) => (
                  <option key={s} value={String(s)}>
                    Sesi {s} ({allParticipants.filter((p) => (p.sesi || 0) === s).length})
                  </option>
                ))}
                {allParticipants.some((p) => !p.sesi) && <option value="0">Tanpa Sesi</option>}
              </select>
            )}
            {loading && <span className="text-xs text-ink-3">Memperbarui...</span>}
          </div>

          {/* Participant Table */}
          <div className="overflow-x-auto rounded-xl border border-line">
            <table className="w-full border-collapse text-sm">
              <thead>
                <tr className="bg-subtle/80 text-left text-[11px] font-bold uppercase tracking-wider text-ink-2 border-b border-line">
                  <th className="py-2.5 px-3 whitespace-nowrap">NIS</th>
                  <th className="py-2.5 px-3 whitespace-nowrap">Nama Santri</th>
                  <th className="py-2.5 px-3 whitespace-nowrap">Status Ujian</th>
                  <th className="py-2.5 px-3 whitespace-nowrap">Progres</th>
                  <th className="py-2.5 px-3 whitespace-nowrap">Sisa Waktu</th>
                  <th className="py-2.5 px-3 whitespace-nowrap">Koneksi</th>
                  <th className="py-2.5 px-3 whitespace-nowrap">Pelanggaran</th>
                  <th className="py-2.5 px-3 whitespace-nowrap">Skor</th>
                  <th className="py-2.5 px-3 whitespace-nowrap">Aksi Proktor</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-line">
                {filtered.length === 0 ? (
                  <tr>
                    <td colSpan={9} className="text-center text-ink-3 py-8 px-4 text-sm">
                      {statusFilter === 'joined' && !search.trim() ? (
                        <div className="flex flex-col items-center gap-2.5">
                          <span>
                            Belum ada santri yang login ke ujian ini (terdaftar{' '}
                            <strong className="text-ink">{allParticipants.length}</strong> santri).
                          </span>
                          {allParticipants.length > 0 && (
                            <button
                              type="button"
                              onClick={() => setStatusFilter('all')}
                              className="h-9 px-4 rounded-xl border border-line-strong bg-sheet text-xs font-semibold text-ink hover:bg-subtle transition"
                            >
                              Tampilkan Semua Santri Terdaftar ({allParticipants.length})
                            </button>
                          )}
                        </div>
                      ) : (
                        'Tidak ada peserta yang cocok dengan filter.'
                      )}
                    </td>
                  </tr>
                ) : (
                  filtered.map((p) => {
                    const st = STATUS_LABELS[p.status] ?? {
                      label: p.status,
                      cls: 'bg-subtle border-line text-ink-2',
                    };
                    return (
                      <tr
                        key={p.user_id}
                        className={`transition ${
                          p.locked ? 'bg-danger-soft/50 hover:bg-danger-soft/75' : 'hover:bg-canvas/70'
                        }`}
                      >
                        <td className="py-2.5 px-3 font-mono font-semibold text-ink whitespace-nowrap">
                          {p.nis}
                        </td>
                        <td className="py-2.5 px-3">
                          <div className="font-semibold text-ink">{p.nama}</div>
                          {((p.sesi && p.sesi > 0) || p.kelas) && (
                            <div className="flex items-center gap-1.5 mt-0.5 text-xs text-ink-3">
                              {p.sesi && p.sesi > 0 ? (
                                <span className="px-1.5 py-0.2 rounded-full text-[11px] font-bold bg-brand-soft border border-brand-border text-brand">
                                  Sesi {p.sesi}
                                </span>
                              ) : null}
                              {p.kelas ? <span>{p.kelas}</span> : null}
                            </div>
                          )}
                        </td>
                        <td className="py-2.5 px-3 whitespace-nowrap">
                          <span
                            className={`inline-flex items-center px-2.5 py-0.5 rounded-full text-xs font-semibold border ${st.cls}`}
                          >
                            {st.label}
                          </span>
                        </td>
                        <td className="py-2.5 px-3 tabular-nums whitespace-nowrap">
                          {p.answered_count} / {p.total_questions}
                        </td>
                        <td className="py-2.5 px-3 font-mono tabular-nums whitespace-nowrap">
                          {p.status === 'berjalan' ? formatCountdown(p.remaining_seconds) : '—'}
                        </td>
                        <td className="py-2.5 px-3 whitespace-nowrap">
                          {p.online ? (
                            <span className="inline-flex items-center gap-1.5 px-2.5 py-0.5 rounded-full text-xs font-semibold bg-ok-soft border border-ok-border text-ok">
                              <span className="w-1.5 h-1.5 rounded-full bg-ok" />
                              Online
                            </span>
                          ) : p.has_active_login ? (
                            <span className="inline-flex items-center px-2.5 py-0.5 rounded-full text-xs font-semibold bg-subtle border border-line text-ink-2">
                              Terdaftar
                            </span>
                          ) : (
                            <span className="text-xs text-ink-3">Offline</span>
                          )}
                        </td>
                        <td className="py-2.5 px-3 whitespace-nowrap">
                          {p.locked && p.session_id ? (
                            <button
                              type="button"
                              onClick={() => void openViolationLog(p)}
                              title="Klik untuk melihat log pelanggaran detail"
                              className="px-2.5 py-0.5 rounded-full text-xs font-bold bg-danger-soft border border-danger-border text-danger hover:brightness-95 transition"
                            >
                              Terkunci ({p.violation_count}x)
                            </button>
                          ) : p.violation_count > 0 && p.session_id ? (
                            <button
                              type="button"
                              onClick={() => void openViolationLog(p)}
                              title="Klik untuk melihat log pelanggaran detail"
                              className="px-2.5 py-0.5 rounded-full text-xs font-bold bg-warn-soft border border-warn-border text-warn hover:brightness-95 transition"
                            >
                              {p.violation_count}x keluar
                            </button>
                          ) : p.session_id ? (
                            <span className="text-xs font-semibold text-ok">Aman</span>
                          ) : (
                            <span className="text-xs text-ink-3">—</span>
                          )}
                        </td>
                        <td className="py-2.5 px-3 font-bold tabular-nums whitespace-nowrap">
                          {typeof p.skor === 'number'
                            ? Number.isInteger(p.skor)
                              ? p.skor
                              : p.skor.toFixed(1)
                            : '—'}
                        </td>
                        <td className="py-2.5 px-3 whitespace-nowrap">
                          <div className="flex items-center gap-1.5">
                            {p.locked && p.session_id && (
                              <button
                                type="button"
                                disabled={busyAction === `unlock-${p.session_id}`}
                                onClick={() => void handleUnlock(p.session_id!, p.nis, p.nama)}
                                className="h-8 px-2.5 rounded-lg bg-danger text-sheet text-xs font-bold hover:bg-danger-hover transition"
                              >
                                {busyAction === `unlock-${p.session_id}`
                                  ? 'Membuka...'
                                  : 'Buka Kunci'}
                              </button>
                            )}
                            {p.has_active_login && (
                              <button
                                type="button"
                                disabled={busyAction === `rel-${p.user_id}`}
                                onClick={() => void handleRelease(p.user_id, p.nis, p.nama)}
                                className="h-8 px-2.5 rounded-lg border border-line-strong bg-sheet text-xs font-semibold text-ink hover:bg-subtle transition"
                              >
                                {busyAction === `rel-${p.user_id}` ? 'Melepas...' : 'Release Sesi'}
                              </button>
                            )}
                            {!p.locked && !p.has_active_login && (
                              <span className="text-xs text-ink-3">—</span>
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
        </section>
      )}

      {/* Violation Log Modal */}
      {logTarget && (
        <div
          className="fixed inset-0 z-50 bg-ink/50 backdrop-blur-[2px] flex items-center justify-center p-4"
          role="dialog"
          aria-modal="true"
          aria-label="Riwayat Pelanggaran Anti-Curang"
          onClick={() => setLogTarget(null)}
        >
          <div
            className="w-full max-w-[560px] max-h-[90dvh] overflow-y-auto rounded-2xl bg-sheet border border-line p-6 shadow-2xl space-y-4"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="flex items-start justify-between gap-3">
              <div>
                <h3 className="text-lg font-bold text-ink m-0">Log Pelanggaran Anti-Curang</h3>
                <div className="text-sm text-ink-2 mt-0.5">
                  <strong>{logTarget.nama}</strong> ({logTarget.nis}) — Total{' '}
                  <strong>{logTarget.violation_count}x</strong> pelanggaran
                </div>
              </div>
              <button
                type="button"
                onClick={() => setLogTarget(null)}
                className="h-8 px-3 rounded-lg border border-line-strong bg-sheet text-xs font-semibold text-ink hover:bg-subtle"
              >
                Tutup
              </button>
            </div>

            {logTarget.locked && (
              <div className="rounded-xl border border-danger-border bg-danger-soft px-4 py-3 text-sm text-danger">
                <div className="font-bold">Sesi Sedang Terkunci</div>
                <div>
                  Santri tidak dapat mengirim jawaban sampai pengawas menekan tombol{' '}
                  <strong>Buka Kunci</strong>.
                </div>
              </div>
            )}

            {logLoading ? (
              <div className="py-6 text-center text-sm text-ink-3">
                Memuat catatan pelanggaran...
              </div>
            ) : logError ? (
              <div className="rounded-xl border border-danger-border bg-danger-soft px-4 py-3 text-sm text-danger">
                {logError}
              </div>
            ) : logRows.length === 0 ? (
              <div className="py-6 text-center text-sm text-ink-3">
                Tidak ada detail pelanggaran yang tercatat.
              </div>
            ) : (
              <div className="max-h-[300px] overflow-y-auto rounded-xl border border-line">
                <table className="w-full border-collapse text-sm">
                  <thead>
                    <tr className="bg-subtle/80 text-left text-[11px] font-bold uppercase tracking-wider text-ink-2 border-b border-line">
                      <th className="py-2 px-3">Waktu</th>
                      <th className="py-2 px-3">Jenis Pelanggaran</th>
                      <th className="py-2 px-3">Durasi</th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-line">
                    {logRows.map((row) => (
                      <tr key={row.id}>
                        <td className="py-2 px-3 font-mono whitespace-nowrap">
                          {formatClock(row.created_at)}
                        </td>
                        <td className="py-2 px-3">
                          <div className="font-semibold text-ink">
                            {violationKindLabel(row.kind)}
                          </div>
                          {row.detail && (
                            <div className="text-xs text-ink-3">{row.detail}</div>
                          )}
                        </td>
                        <td className="py-2 px-3 tabular-nums whitespace-nowrap">
                          {row.duration_sec > 0 ? `${row.duration_sec} dtk` : '< 1 dtk'}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}

            <div className="flex flex-wrap justify-end gap-2 pt-2">
              {logTarget.locked && logTarget.session_id && (
                <button
                  type="button"
                  disabled={busyAction === `unlock-${logTarget.session_id}`}
                  onClick={() =>
                    void handleUnlock(logTarget.session_id!, logTarget.nis, logTarget.nama)
                  }
                  className="h-10 px-4 rounded-xl bg-danger text-sheet text-sm font-bold hover:bg-danger-hover transition"
                >
                  {busyAction === `unlock-${logTarget.session_id}`
                    ? 'Membuka Kunci...'
                    : 'Buka Kunci Ujian'}
                </button>
              )}
              <button
                type="button"
                onClick={() => setLogTarget(null)}
                className="h-10 px-4 rounded-xl border border-line-strong bg-sheet text-sm font-semibold text-ink hover:bg-subtle transition"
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
