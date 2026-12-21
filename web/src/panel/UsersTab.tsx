import { useCallback, useEffect, useState, type ChangeEvent, type FormEvent } from 'react';
import type { ExamShift, UserSummary } from '../types';
import { panelApi, type PanelExam, type StudentCardPIN } from './panelApi';

interface UsersTabProps {
  currentUser: UserSummary;
  exams: PanelExam[];
  onRefreshOverview: () => Promise<void>;
}

const MAX_SESI_OPTIONS = [1, 2, 3, 4, 5, 6];

function parseSesiNum(raw: string | undefined): number {
  if (!raw) return 0;
  const cleaned = raw.trim().toLowerCase().replace(/^sesi\s*/i, '').replace(/^gelombang\s*/i, '');
  const n = Number.parseInt(cleaned, 10);
  if (!Number.isFinite(n) || n < 0 || n > 20) return 0;
  return n;
}

function parseStudentsText(
  raw: string,
): { nis: string; nama: string; kelas: string; sesi: number }[] {
  const lines = raw.split(/\r?\n/);
  const out: { nis: string; nama: string; kelas: string; sesi: number }[] = [];
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i].trim();
    if (!line) continue;
    const sep = line.includes('\t') ? '\t' : line.includes(';') ? ';' : ',';
    const parts = line.split(sep).map((s) => s.trim().replace(/^"|"$/g, ''));
    if (parts.length < 2) continue;
    const [nis, nama, col3, col4] = parts;
    if (i === 0 && nis.toLowerCase() === 'nis' && nama.toLowerCase().includes('nama')) {
      continue;
    }
    if (!nis || !nama) continue;

    let kelas = '';
    let sesi = 0;
    if (parts.length === 3) {
      // If 3rd column looks like "1" or "Sesi 1", treat it as sesi; otherwise as kelas
      if (/^(sesi\s*)?\d+$/i.test(col3)) {
        sesi = parseSesiNum(col3);
      } else {
        kelas = col3;
      }
    } else if (parts.length >= 4) {
      kelas = col3;
      sesi = parseSesiNum(col4);
    }
    out.push({ nis, nama, kelas, sesi });
  }
  return out;
}

function formatShiftClockRange(sh: ExamShift): string {
  try {
    const start = new Date(sh.mulai * 1000);
    const end = new Date(sh.selesai * 1000);
    const fmt = (d: Date) =>
      d.toLocaleTimeString('id-ID', { hour: '2-digit', minute: '2-digit', hour12: false });
    const base = `${fmt(start)} – ${fmt(end)}`;
    return sh.label ? `${sh.label} (${base})` : base;
  } catch {
    return '';
  }
}

function downloadCardsCSV(cards: StudentCardPIN[], shiftTimeMap: Record<number, string>) {
  const header = 'nis,nama,kelas,sesi,jadwal_sesi,pin\n';
  const rows = cards
    .map((c) => {
      const sesiNum = c.sesi || 0;
      const sesiLabel = sesiNum > 0 ? `Sesi ${sesiNum}` : '';
      const jadwal = sesiNum > 0 ? (shiftTimeMap[sesiNum] || '').trim() : '';
      return [
        c.nis,
        c.nama,
        c.kelas || '',
        sesiLabel,
        jadwal,
        c.pin,
      ]
        .map((v) => `"${String(v).replace(/"/g, '""')}"`)
        .join(',');
    })
    .join('\n');
  const blob = new Blob(['\uFEFF' + header + rows], { type: 'text/csv;charset=utf-8;' });
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = `kartu-ujian-ainul-huda-${new Date().toISOString().slice(0, 10)}.csv`;
  a.click();
  URL.revokeObjectURL(url);
}

export function UsersTab({ currentUser, exams, onRefreshOverview }: UsersTabProps) {
  const isAdmin = currentUser.role === 'admin';
  const [subTab, setSubTab] = useState<'students' | 'import' | 'staff'>('students');
  const [users, setUsers] = useState<UserSummary[]>([]);
  const [search, setSearch] = useState('');
  const [sesiFilter, setSesiFilter] = useState('all');
  const [loading, setLoading] = useState(false);
  const [msg, setMsg] = useState('');
  const [errMsg, setErrMsg] = useState('');

  // Newly generated / reset PIN cards ready to print or download CSV
  const [pinCards, setPinCards] = useState<StudentCardPIN[]>([]);
  const [cardTitle, setCardTitle] = useState('Kartu Peserta CAT');
  const [cardPrintSesiFilter, setCardPrintSesiFilter] = useState('all');
  const [shiftTimeLabels, setShiftTimeLabels] = useState<Record<number, string>>({
    1: '07:30 – 09:00',
    2: '09:30 – 11:00',
    3: '13:00 – 14:30',
  });

  // Bulk shift split state
  const [splitCount, setSplitCount] = useState(2);

  // Single add form
  const [newNis, setNewNis] = useState('');
  const [newNama, setNewNama] = useState('');
  const [newKelas, setNewKelas] = useState('');
  const [newSesi, setNewSesi] = useState(0);
  const [newRole, setNewRole] = useState('proktor');
  const [newPassword, setNewPassword] = useState('');
  const [busy, setBusy] = useState(false);

  // Bulk import text
  const [bulkText, setBulkText] = useState('');

  const loadUsers = useCallback(async () => {
    if (subTab === 'import') return;
    setLoading(true);
    try {
      const roleParam = subTab === 'staff' ? 'staff' : 'murid';
      const res = await panelApi.listUsers(roleParam, search);
      const fetched = res.users || [];
      setUsers(fetched);
      // Keep printable cards synced with latest student sesi/kelas changes
      if (roleParam === 'murid') {
        const byId = new Map(fetched.map((u) => [u.id, u]));
        setPinCards((prev) =>
          prev.length === 0
            ? prev
            : prev.map((c) => {
                const fresh = byId.get(c.id);
                if (!fresh) return c;
                return { ...c, nama: fresh.nama, kelas: fresh.kelas || '', sesi: fresh.sesi || 0 };
              }),
        );
      }
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : 'Gagal memuat daftar pengguna');
    } finally {
      setLoading(false);
    }
  }, [subTab, search]);

  useEffect(() => {
    void loadUsers();
  }, [loadUsers]);

  const handleAddStudent = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setMsg('');
    setErrMsg('');
    try {
      const res = await panelApi.createUser({
        nis: newNis.trim(),
        nama: newNama.trim(),
        kelas: newKelas.trim(),
        sesi: newSesi,
        role: 'murid',
      });
      if (res.pin) {
        setPinCards((prev) => [
          {
            id: res.user.id,
            nis: res.user.nis,
            nama: res.user.nama,
            kelas: res.user.kelas || '',
            sesi: res.user.sesi || 0,
            pin: res.pin!,
          },
          ...prev,
        ]);
        setMsg(`Santri ${res.user.nama} (${res.user.nis}) berhasil ditambahkan. PIN: ${res.pin}`);
      }
      setNewNis('');
      setNewNama('');
      await Promise.all([loadUsers(), onRefreshOverview()]);
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : 'Gagal menambah santri');
    } finally {
      setBusy(false);
    }
  };

  const handleQuickUpdateStudent = async (u: UserSummary, nextKelas: string, nextSesi: number) => {
    setErrMsg('');
    try {
      const res = await panelApi.updateStudent(u.id, {
        nama: u.nama,
        kelas: nextKelas,
        sesi: nextSesi,
      });
      setUsers((prev) => prev.map((item) => (item.id === u.id ? res.user : item)));
      setPinCards((prev) =>
        prev.map((c) =>
          c.id === u.id ? { ...c, kelas: res.user.kelas || '', sesi: res.user.sesi || 0 } : c,
        ),
      );
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : 'Gagal mengubah sesi/kelas santri');
    }
  };

  const handleAutoSplitShifts = async (numShifts: number) => {
    const label =
      numShifts > 0
        ? `Bagi rata seluruh santri menjadi ${numShifts} sesi (Sesi 1 s.d. Sesi ${numShifts}) sesuai urutan NIS?`
        : 'Reset seluruh santri ke mode "Bebas" (tanpa pembagian sesi)?';
    if (!window.confirm(label)) return;
    setBusy(true);
    setMsg('');
    setErrMsg('');
    try {
      const res = await panelApi.assignShifts({ num_shifts: numShifts, sesi: 0 });
      setMsg(
        numShifts > 0
          ? `${res.updated_count} santri berhasil dibagi rata ke Sesi 1 – Sesi ${numShifts}.`
          : `${res.updated_count} santri berhasil direset ke mode Bebas (tanpa sesi).`,
      );
      await loadUsers();
      // If user is currently on import tab, also refresh cards directly from latest student list
      if (subTab === 'import') {
        const latest = await panelApi.listUsers('murid', '');
        const byId = new Map((latest.users || []).map((u) => [u.id, u]));
        setPinCards((prev) =>
          prev.map((c) => {
            const fresh = byId.get(c.id);
            return fresh ? { ...c, kelas: fresh.kelas || '', sesi: fresh.sesi || 0 } : c;
          }),
        );
      }
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : 'Gagal membagi sesi santri');
    } finally {
      setBusy(false);
    }
  };

  const handleLoadTimesFromExam = (examIdStr: string) => {
    const ex = exams.find((e) => String(e.id) === examIdStr);
    if (!ex) return;
    setCardTitle(`Kartu Ujian — ${ex.judul}`);
    if (ex.shifts && ex.shifts.length > 0) {
      const next: Record<number, string> = { ...shiftTimeLabels };
      for (const sh of ex.shifts) {
        next[sh.sesi] = formatShiftClockRange(sh);
      }
      setShiftTimeLabels(next);
    }
  };

  const handleAddStaff = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setMsg('');
    setErrMsg('');
    try {
      const res = await panelApi.createUser({
        nis: newNis.trim(),
        nama: newNama.trim(),
        role: newRole,
        password: newPassword,
      });
      setMsg(`Akun staf ${res.user.nama} (${res.user.role}) berhasil dibuat.`);
      setNewNis('');
      setNewNama('');
      setNewPassword('');
      await Promise.all([loadUsers(), onRefreshOverview()]);
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : 'Gagal menambah staf');
    } finally {
      setBusy(false);
    }
  };

  const handleResetPin = async (u: UserSummary) => {
    if (!window.confirm(`Buat PIN baru untuk ${u.nama} (${u.nis})? PIN lama tidak akan berlaku lagi.`)) {
      return;
    }
    setErrMsg('');
    setMsg('');
    try {
      const res = await panelApi.resetStudentPin(u.id);
      setPinCards((prev) => [
        {
          id: u.id,
          nis: u.nis,
          nama: u.nama,
          kelas: u.kelas || '',
          sesi: u.sesi || 0,
          pin: res.pin,
        },
        ...prev.filter((c) => c.id !== u.id),
      ]);
      setMsg(`PIN baru untuk ${u.nama} (${u.nis}): ${res.pin} — siap dicetak di bawah.`);
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : 'Gagal mereset PIN');
    }
  };

  const handleDeleteUser = async (u: UserSummary) => {
    if (!window.confirm(`Hapus akun ${u.nama} (${u.nis}) secara permanen?`)) return;
    setErrMsg('');
    try {
      await panelApi.deleteUser(u.id);
      setMsg(`Akun ${u.nis} dihapus.`);
      await Promise.all([loadUsers(), onRefreshOverview()]);
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : 'Gagal menghapus akun');
    }
  };

  const handleCSVFile = (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    e.target.value = '';
    if (!file) return;
    const reader = new FileReader();
    reader.onload = () => {
      if (typeof reader.result === 'string') {
        setBulkText(reader.result);
      }
    };
    reader.readAsText(file);
  };

  const parsedBulk = parseStudentsText(bulkText);

  const handleImportSubmit = async () => {
    if (parsedBulk.length === 0) return;
    setBusy(true);
    setMsg('');
    setErrMsg('');
    try {
      const res = await panelApi.importStudents(parsedBulk);
      if (res.created.length > 0) {
        setPinCards((prev) => [...res.created, ...prev]);
      }
      setMsg(
        `Impor selesai: ${res.created_count} santri baru ditambahkan (${res.skipped_count} dilewati karena NIS sudah ada).`,
      );
      setBulkText('');
      await onRefreshOverview();
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : 'Gagal mengimpor santri');
    } finally {
      setBusy(false);
    }
  };

  // Compute unique sessions present in students & printable cards
  const sesiCounts = users.reduce<Record<number, number>>((acc, u) => {
    const s = u.sesi || 0;
    acc[s] = (acc[s] || 0) + 1;
    return acc;
  }, {});

  const activeCardSessions = Array.from(
    new Set(pinCards.map((c) => c.sesi || 0).filter((n) => n > 0)),
  ).sort((a, b) => a - b);

  const visibleCards = pinCards.filter((c) => {
    if (cardPrintSesiFilter === 'all') return true;
    if (cardPrintSesiFilter === '0') return !c.sesi || c.sesi === 0;
    return String(c.sesi || 0) === cardPrintSesiFilter;
  });

  const filteredStudents = users.filter((u) => {
    if (sesiFilter === 'all') return true;
    if (sesiFilter === '0') return !u.sesi || u.sesi === 0;
    return String(u.sesi || 0) === sesiFilter;
  });

  const examsWithShifts = exams.filter((ex) => ex.shifts && ex.shifts.length > 0);

  return (
    <>
      <div className="panel-section-head no-print">
        <div>
          <h1>Peserta Santri, Sesi &amp; Kartu Ujian</h1>
          <p className="panel-section-sub">
            Atur santri, bagi gelombang Sesi 1 / Sesi 2 secara fleksibel, reset PIN, dan cetak kartu ujian Ainul Huda.
          </p>
        </div>
        <div className="subtab-bar">
          <button
            type="button"
            className={`subtab-btn ${subTab === 'students' ? 'is-active' : ''}`}
            onClick={() => setSubTab('students')}
          >
            Daftar Santri &amp; Sesi
          </button>
          <button
            type="button"
            className={`subtab-btn ${subTab === 'import' ? 'is-active' : ''}`}
            onClick={() => setSubTab('import')}
          >
            Impor Massal &amp; Kartu PIN
          </button>
          {isAdmin && (
            <button
              type="button"
              className={`subtab-btn ${subTab === 'staff' ? 'is-active' : ''}`}
              onClick={() => setSubTab('staff')}
            >
              Akun Staf
            </button>
          )}
        </div>
      </div>

      {msg && <div className="alert alert-ok no-print">{msg}</div>}
      {errMsg && <div className="alert alert-error no-print">{errMsg}</div>}

      {/* Printable Cards Batch (visible whenever PINs were generated/reset in this session) */}
      {pinCards.length > 0 && (
        <section className="panel-card">
          <div className="toolbar-row no-print" style={{ justifyContent: 'space-between' }}>
            <div>
              <strong>
                Kartu Ujian Siap Cetak ({visibleCards.length}
                {visibleCards.length !== pinCards.length ? ` dari ${pinCards.length}` : ''} santri)
              </strong>
              <p className="panel-section-sub">
                PIN hanya ditampilkan saat dibuat/direset. Atur jam sesi di bawah secara bebas sebelum mencetak atau unduh CSV.
              </p>
            </div>
            <div className="toolbar-row">
              <button
                type="button"
                className="btn btn-secondary btn-sm"
                onClick={() => downloadCardsCSV(visibleCards, shiftTimeLabels)}
              >
                Unduh CSV PIN
              </button>
              <button type="button" className="btn btn-primary btn-sm" onClick={() => window.print()}>
                Cetak Kartu ({visibleCards.length})
              </button>
              <button type="button" className="btn btn-ghost btn-sm" onClick={() => setPinCards([])}>
                Bersihkan
              </button>
            </div>
          </div>

          {/* Flexible Schedule Configurator for Printed Cards */}
          <div className="preview-box no-print" style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
            <div className="toolbar-row" style={{ justifyContent: 'space-between' }}>
              <strong style={{ fontSize: '0.88rem' }}>
                Pengaturan Tampilan Sesi &amp; Jam di Kartu (Fleksibel)
              </strong>
              <div className="toolbar-row" style={{ gap: 6 }}>
                <select
                  className="select-input"
                  style={{ minHeight: 34, fontSize: '0.82rem' }}
                  value={cardPrintSesiFilter}
                  onChange={(e) => setCardPrintSesiFilter(e.target.value)}
                  title="Filter kartu berdasarkan sesi"
                >
                  <option value="all">Cetak Semua ({pinCards.length})</option>
                  {activeCardSessions.map((s) => (
                    <option key={s} value={String(s)}>
                      Hanya Sesi {s} ({pinCards.filter((c) => (c.sesi || 0) === s).length})
                    </option>
                  ))}
                  {pinCards.some((c) => !c.sesi) && (
                    <option value="0">
                      Tanpa Sesi ({pinCards.filter((c) => !c.sesi).length})
                    </option>
                  )}
                </select>
                {examsWithShifts.length > 0 && (
                  <select
                    className="select-input"
                    style={{ minHeight: 34, fontSize: '0.82rem' }}
                    defaultValue=""
                    onChange={(e) => handleLoadTimesFromExam(e.target.value)}
                  >
                    <option value="">Isi jam dari jadwal ujian...</option>
                    {examsWithShifts.map((ex) => (
                      <option key={ex.id} value={String(ex.id)}>
                        {ex.judul} ({ex.shifts?.length} sesi)
                      </option>
                    ))}
                  </select>
                )}
              </div>
            </div>

            <div className="form-grid-2" style={{ gap: 8 }}>
              <div className="field">
                <label style={{ fontSize: '0.78rem' }}>Judul Kartu</label>
                <input
                  className="input"
                  style={{ minHeight: 36, fontSize: '0.86rem' }}
                  value={cardTitle}
                  onChange={(e) => setCardTitle(e.target.value)}
                  placeholder="Kartu Peserta CAT"
                />
              </div>
              {activeCardSessions.length === 0 ? (
                <div style={{ display: 'flex', alignItems: 'flex-end', gap: 8 }}>
                  <button
                    type="button"
                    className="btn btn-secondary btn-sm"
                    disabled={busy}
                    onClick={() => void handleAutoSplitShifts(2)}
                  >
                    Bagi Otomatis ke Sesi 1 &amp; Sesi 2
                  </button>
                </div>
              ) : (
                <div style={{ fontSize: '0.8rem', color: 'var(--ink-muted)', alignSelf: 'center' }}>
                  Kosongkan kolom jam jika ingin kartu hanya mencetak tulisan <strong>SESI 1 / SESI 2</strong> saja (fleksibel untuk semua mapel).
                </div>
              )}
            </div>

            {activeCardSessions.length > 0 && (
              <div
                style={{
                  display: 'grid',
                  gridTemplateColumns: 'repeat(auto-fit, minmax(190px, 1fr))',
                  gap: 8,
                }}
              >
                {activeCardSessions.map((sesiNum) => (
                  <div key={sesiNum} className="field">
                    <label style={{ fontSize: '0.78rem' }}>Jam Sesi {sesiNum} (bebas edit / kosongkan)</label>
                    <input
                      className="input"
                      style={{ minHeight: 36, fontSize: '0.86rem' }}
                      placeholder="Contoh: 07:30 – 09:00"
                      value={shiftTimeLabels[sesiNum] ?? ''}
                      onChange={(e) =>
                        setShiftTimeLabels((prev) => ({ ...prev, [sesiNum]: e.target.value }))
                      }
                    />
                  </div>
                ))}
              </div>
            )}
          </div>

          <div className="print-cards-grid">
            {visibleCards.map((c) => {
              const sesiNum = c.sesi || 0;
              const jamLabel = sesiNum > 0 ? (shiftTimeLabels[sesiNum] || '').trim() : '';
              return (
                <div key={`${c.nis}-${c.pin}`} className="exam-card-ticket">
                  <div className="ticket-head">
                    <img src="/logo.png" alt="Logo Ainul Huda" />
                    <div>
                      <div
                        style={{
                          fontSize: '0.7rem',
                          fontWeight: 700,
                          textTransform: 'uppercase',
                          color: 'var(--accent)',
                        }}
                      >
                        Pondok Pesantren Ainul Huda
                      </div>
                      <div style={{ fontSize: '0.88rem', fontWeight: 700 }}>
                        {cardTitle || 'Kartu Peserta CAT'}
                      </div>
                    </div>
                  </div>
                  <div style={{ fontSize: '0.88rem', display: 'flex', flexDirection: 'column', gap: 2 }}>
                    <div>
                      <span style={{ color: 'var(--ink-muted)' }}>Nama: </span>
                      <strong>{c.nama}</strong>
                    </div>
                    <div style={{ display: 'flex', justifyContent: 'space-between', gap: 8, flexWrap: 'wrap' }}>
                      <span>
                        <span style={{ color: 'var(--ink-muted)' }}>NIS: </span>
                        <strong style={{ fontFamily: 'var(--font-mono)' }}>{c.nis}</strong>
                      </span>
                      {c.kelas && (
                        <span>
                          <span style={{ color: 'var(--ink-muted)' }}>Kelas: </span>
                          <strong>{c.kelas}</strong>
                        </span>
                      )}
                    </div>
                  </div>
                  {sesiNum > 0 && (
                    <div className="ticket-shift-box">
                      <span className="ticket-shift-badge">SESI {sesiNum}</span>
                      {jamLabel && <span className="ticket-shift-time">{jamLabel}</span>}
                    </div>
                  )}
                  <div className="ticket-pin-box">
                    <span style={{ fontSize: '0.78rem', fontWeight: 600 }}>PIN LOGIN</span>
                    <span className="ticket-pin-val">{c.pin}</span>
                  </div>
                </div>
              );
            })}
          </div>
        </section>
      )}

      {subTab === 'students' && (
        <div className="panel-card no-print">
          <form onSubmit={handleAddStudent} className="toolbar-row">
            <input
              className="input"
              style={{ maxWidth: 155, minHeight: 42 }}
              placeholder="NIS (mis. 2026001)"
              value={newNis}
              onChange={(e) => setNewNis(e.target.value)}
              required
            />
            <input
              className="input"
              style={{ flex: 1, minWidth: 180, minHeight: 42 }}
              placeholder="Nama lengkap santri"
              value={newNama}
              onChange={(e) => setNewNama(e.target.value)}
              required
            />
            <input
              className="input"
              style={{ maxWidth: 120, minHeight: 42 }}
              placeholder="Kelas (opsional)"
              value={newKelas}
              onChange={(e) => setNewKelas(e.target.value)}
            />
            <select
              className="select-input"
              style={{ minHeight: 42 }}
              value={newSesi}
              onChange={(e) => setNewSesi(Number(e.target.value))}
              title="Sesi gelombang santri"
            >
              <option value={0}>Sesi: Bebas</option>
              {MAX_SESI_OPTIONS.map((n) => (
                <option key={n} value={n}>
                  Sesi {n}
                </option>
              ))}
            </select>
            <button
              type="submit"
              className="btn btn-primary btn-sm"
              style={{ minHeight: 42 }}
              disabled={busy}
            >
              + Tambah Santri
            </button>
          </form>

          {/* Auto-split shift toolbar */}
          <div
            className="preview-box"
            style={{
              display: 'flex',
              flexWrap: 'wrap',
              alignItems: 'center',
              justifyContent: 'space-between',
              gap: 10,
            }}
          >
            <div style={{ fontSize: '0.86rem' }}>
              <strong>Pembagian Sesi Otomatis:</strong>{' '}
              <span style={{ color: 'var(--ink-secondary)' }}>
                Bagi rata semua santri menjadi beberapa gelombang (tetap bisa diubah manual per santri kapan saja).
              </span>
            </div>
            <div className="toolbar-row" style={{ gap: 8 }}>
              <select
                className="select-input"
                style={{ minHeight: 36, fontSize: '0.84rem' }}
                value={splitCount}
                onChange={(e) => setSplitCount(Number(e.target.value))}
              >
                <option value={2}>2 Sesi (Sesi 1 &amp; 2)</option>
                <option value={3}>3 Sesi (Sesi 1, 2 &amp; 3)</option>
                <option value={4}>4 Sesi (Sesi 1 – 4)</option>
                <option value={5}>5 Sesi (Sesi 1 – 5)</option>
              </select>
              <button
                type="button"
                className="btn btn-primary btn-sm"
                disabled={busy || users.length === 0}
                onClick={() => void handleAutoSplitShifts(splitCount)}
              >
                Bagi Otomatis
              </button>
              <button
                type="button"
                className="btn btn-ghost btn-sm"
                disabled={busy || users.length === 0}
                onClick={() => void handleAutoSplitShifts(0)}
              >
                Reset Bebas
              </button>
            </div>
          </div>

          <div className="toolbar-row" style={{ justifyContent: 'space-between' }}>
            <div className="toolbar-row">
              <input
                type="search"
                className="input"
                style={{ maxWidth: 260, minHeight: 40 }}
                placeholder="Cari NIS, nama, atau kelas..."
                value={search}
                onChange={(e) => setSearch(e.target.value)}
              />
              <select
                className="select-input"
                style={{ minHeight: 40 }}
                value={sesiFilter}
                onChange={(e) => setSesiFilter(e.target.value)}
              >
                <option value="all">Semua Sesi ({users.length})</option>
                {MAX_SESI_OPTIONS.filter((n) => (sesiCounts[n] || 0) > 0).map((n) => (
                  <option key={n} value={String(n)}>
                    Sesi {n} ({sesiCounts[n]})
                  </option>
                ))}
                {(sesiCounts[0] || 0) > 0 && (
                  <option value="0">Bebas / Belum Diatur ({sesiCounts[0]})</option>
                )}
              </select>
            </div>
            <span style={{ fontSize: '0.84rem', color: 'var(--ink-muted)' }}>
              {loading ? 'Memuat...' : `Menampilkan ${filteredStudents.length} dari ${users.length} santri`}
            </span>
          </div>

          <div className="table-scroll">
            <table className="data-table">
              <thead>
                <tr>
                  <th>NIS</th>
                  <th>Nama Santri</th>
                  <th>Kelas / Ruang</th>
                  <th>Sesi Gelombang</th>
                  <th>Aksi</th>
                </tr>
              </thead>
              <tbody>
                {filteredStudents.length === 0 ? (
                  <tr>
                    <td colSpan={5} style={{ textAlign: 'center', padding: 24, color: 'var(--ink-muted)' }}>
                      {users.length === 0
                        ? 'Belum ada data santri. Tambahkan di atas atau gunakan tab Impor Massal.'
                        : 'Tidak ada santri yang cocok dengan filter.'}
                    </td>
                  </tr>
                ) : (
                  filteredStudents.map((u) => (
                    <tr key={u.id}>
                      <td style={{ fontFamily: 'var(--font-mono)', fontWeight: 600 }}>{u.nis}</td>
                      <td style={{ fontWeight: 600 }}>{u.nama}</td>
                      <td>
                        <input
                          className="input"
                          style={{ minHeight: 34, maxWidth: 120, padding: '4px 8px', fontSize: '0.84rem' }}
                          defaultValue={u.kelas || ''}
                          key={`${u.id}-k-${u.kelas || ''}`}
                          placeholder="—"
                          onBlur={(e) => {
                            const val = e.target.value.trim();
                            if (val !== (u.kelas || '')) {
                              void handleQuickUpdateStudent(u, val, u.sesi || 0);
                            }
                          }}
                        />
                      </td>
                      <td>
                        <select
                          className="select-input"
                          style={{ minHeight: 34, padding: '4px 8px', fontSize: '0.84rem' }}
                          value={u.sesi || 0}
                          onChange={(e) =>
                            void handleQuickUpdateStudent(u, u.kelas || '', Number(e.target.value))
                          }
                        >
                          <option value={0}>Bebas</option>
                          {MAX_SESI_OPTIONS.map((n) => (
                            <option key={n} value={n}>
                              Sesi {n}
                            </option>
                          ))}
                        </select>
                      </td>
                      <td>
                        <div className="toolbar-row" style={{ gap: 6 }}>
                          <button
                            type="button"
                            className="btn btn-secondary btn-sm"
                            onClick={() => void handleResetPin(u)}
                          >
                            Reset PIN
                          </button>
                          {isAdmin && (
                            <button
                              type="button"
                              className="btn btn-danger-outline btn-sm"
                              onClick={() => void handleDeleteUser(u)}
                            >
                              Hapus
                            </button>
                          )}
                        </div>
                      </td>
                    </tr>
                  ))
                )}
              </tbody>
            </table>
          </div>
        </div>
      )}

      {subTab === 'import' && (
        <div className="panel-card no-print">
          <div className="toolbar-row" style={{ justifyContent: 'space-between' }}>
            <div>
              <strong>Impor Massal Santri (CSV atau Salin dari Excel)</strong>
              <p className="panel-section-sub">
                Format fleksibel: <code>NIS,Nama</code> atau <code>NIS,Nama,Kelas,Sesi</code> (boleh koma, titik koma, atau copy-paste langsung dari Excel). Sesi juga bisa dibagi otomatis setelah impor.
              </p>
            </div>
            <label className="btn btn-secondary btn-sm" style={{ cursor: 'pointer' }}>
              Pilih Berkas .CSV
              <input type="file" accept=".csv,.txt" style={{ display: 'none' }} onChange={handleCSVFile} />
            </label>
          </div>

          <textarea
            className="textarea-input"
            style={{ minHeight: 160, fontFamily: 'var(--font-mono)', fontSize: '0.88rem' }}
            placeholder={'NIS,Nama,Kelas,Sesi\n2026001,Ahmad Fauzi,IX-A,1\n2026002,Siti Rahmawati,IX-A,2'}
            value={bulkText}
            onChange={(e) => setBulkText(e.target.value)}
          />

          <div className="toolbar-row" style={{ justifyContent: 'space-between' }}>
            <span style={{ fontSize: '0.88rem', fontWeight: 600 }}>
              Terdeteksi: {parsedBulk.length} baris santri valid
            </span>
            <button
              type="button"
              className="btn btn-primary"
              disabled={busy || parsedBulk.length === 0}
              onClick={() => void handleImportSubmit()}
            >
              {busy ? 'Mengimpor...' : `Impor ${parsedBulk.length} Santri & Buat Kartu PIN`}
            </button>
          </div>
        </div>
      )}

      {subTab === 'staff' && isAdmin && (
        <div className="panel-card no-print">
          <form onSubmit={handleAddStaff} className="form-grid-2">
            <div className="field">
              <label>Username Staf</label>
              <input
                className="input"
                value={newNis}
                onChange={(e) => setNewNis(e.target.value)}
                placeholder="Contoh: proktor1"
                required
              />
            </div>
            <div className="field">
              <label>Nama Lengkap</label>
              <input
                className="input"
                value={newNama}
                onChange={(e) => setNewNama(e.target.value)}
                placeholder="Contoh: Ustadz Hasan"
                required
              />
            </div>
            <div className="field">
              <label>Peran (Role)</label>
              <select className="select-input" value={newRole} onChange={(e) => setNewRole(e.target.value)}>
                <option value="proktor">Proktor (Pengawas Ruang)</option>
                <option value="guru">Guru (Bank Soal &amp; Koreksi Esai)</option>
                <option value="admin">Admin (Akses Penuh)</option>
              </select>
            </div>
            <div className="field">
              <label>Password (minimal 8 karakter)</label>
              <input
                className="input"
                type="password"
                minLength={8}
                value={newPassword}
                onChange={(e) => setNewPassword(e.target.value)}
                required
              />
            </div>
            <div>
              <button type="submit" className="btn btn-primary" disabled={busy}>
                + Tambah Akun Staf
              </button>
            </div>
          </form>

          <div className="table-scroll">
            <table className="data-table">
              <thead>
                <tr>
                  <th>Username</th>
                  <th>Nama</th>
                  <th>Role</th>
                  <th>Aksi</th>
                </tr>
              </thead>
              <tbody>
                {users.map((u) => (
                  <tr key={u.id}>
                    <td style={{ fontFamily: 'var(--font-mono)', fontWeight: 600 }}>{u.nis}</td>
                    <td style={{ fontWeight: 600 }}>{u.nama}</td>
                    <td>
                      <span className="badge badge-accent">{u.role}</span>
                    </td>
                    <td>
                      {u.id === currentUser.id ? (
                        <span className="badge">Akun Anda</span>
                      ) : (
                        <button
                          type="button"
                          className="btn btn-danger-outline btn-sm"
                          onClick={() => void handleDeleteUser(u)}
                        >
                          Hapus
                        </button>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      )}
    </>
  );
}
