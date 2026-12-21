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
  const pad = (n: number) => String(n).padStart(2, '0');
  const start = new Date(sh.mulai * 1000);
  const end = new Date(sh.selesai * 1000);
  const base = `${pad(start.getHours())}:${pad(start.getMinutes())} – ${pad(end.getHours())}:${pad(end.getMinutes())}`;
  return sh.label ? `${sh.label} (${base})` : base;
}

function downloadCardsCSV(cards: StudentCardPIN[], shiftTimeMap: Record<number, string>) {
  const header = 'nis,nama,kelas,sesi,jadwal_sesi,pin\n';
  const rows = cards
    .map((c) => {
      const sesiNum = c.sesi || 0;
      const sesiLabel = sesiNum > 0 ? `Sesi ${sesiNum}` : '';
      const jadwal = sesiNum > 0 ? (shiftTimeMap[sesiNum] || '').trim() : '';
      return [c.nis, c.nama, c.kelas || '', sesiLabel, jadwal, c.pin]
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
  const [students, setStudents] = useState<UserSummary[]>([]);
  const [staffList, setStaffList] = useState<UserSummary[]>([]);
  const [showAdminInStaff, setShowAdminInStaff] = useState(false);
  const [search, setSearch] = useState('');
  const [sesiFilter, setSesiFilter] = useState('all');
  const [loading, setLoading] = useState(false);
  const [msg, setMsg] = useState('');
  const [errMsg, setErrMsg] = useState('');

  // Protected Delete All Students modal state
  const [deleteAllOpen, setDeleteAllOpen] = useState(false);
  const [deleteAllChecked, setDeleteAllChecked] = useState(false);
  const [deleteAllConfirmText, setDeleteAllConfirmText] = useState('');
  const [deletingAll, setDeletingAll] = useState(false);

  const [pinCards, setPinCards] = useState<StudentCardPIN[]>([]);
  const [cardTitle, setCardTitle] = useState('Kartu Peserta CAT');
  const [cardPrintSesiFilter, setCardPrintSesiFilter] = useState('all');
  const [shiftTimeLabels, setShiftTimeLabels] = useState<Record<number, string>>({
    1: '07:30 – 09:00',
    2: '09:30 – 11:00',
    3: '13:00 – 14:30',
  });

  const [splitCount, setSplitCount] = useState(2);

  const [newNis, setNewNis] = useState('');
  const [newNama, setNewNama] = useState('');
  const [newKelas, setNewKelas] = useState('');
  const [newSesi, setNewSesi] = useState(0);
  const [newRole, setNewRole] = useState('proktor');
  const [newPassword, setNewPassword] = useState('');
  const [busy, setBusy] = useState(false);

  const [bulkText, setBulkText] = useState('');

  const loadUsers = useCallback(async () => {
    if (subTab === 'import') return;
    setLoading(true);
    try {
      if (subTab === 'staff') {
        const res = await panelApi.listUsers('staff', '');
        const onlyStaff = (res.users || []).filter(
          (u) => u.role === 'guru' || u.role === 'proktor' || u.role === 'admin',
        );
        setStaffList(onlyStaff);
      } else {
        const res = await panelApi.listUsers('murid', search);
        const fetched = (res.users || []).filter((u) => u.role === 'murid');
        setStudents(fetched);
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
      setStudents((prev) => prev.map((item) => (item.id === u.id ? res.user : item)));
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

  const openDeleteAllModal = () => {
    setDeleteAllChecked(false);
    setDeleteAllConfirmText('');
    setDeleteAllOpen(true);
  };

  const handleConfirmDeleteAllStudents = async () => {
    if (!deleteAllChecked || deleteAllConfirmText.trim().toUpperCase() !== 'HAPUS SEMUA') return;
    setDeletingAll(true);
    setErrMsg('');
    setMsg('');
    try {
      const res = await panelApi.deleteAllStudents(deleteAllConfirmText.trim().toUpperCase());
      setDeleteAllOpen(false);
      setPinCards([]);
      setMsg(
        `Berhasil menghapus permanen ${res.deleted_count} santri. Akun Admin, Guru, dan Proktor tetap aman.`,
      );
      await Promise.all([loadUsers(), onRefreshOverview()]);
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : 'Gagal menghapus seluruh santri');
    } finally {
      setDeletingAll(false);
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

  const sesiCounts = students.reduce<Record<number, number>>((acc, u) => {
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

  const filteredStudents = students.filter((u) => {
    if (sesiFilter === 'all') return true;
    if (sesiFilter === '0') return !u.sesi || u.sesi === 0;
    return String(u.sesi || 0) === sesiFilter;
  });

  const visibleStaff = staffList.filter((u) =>
    showAdminInStaff
      ? u.role === 'guru' || u.role === 'proktor' || u.role === 'admin'
      : u.role === 'guru' || u.role === 'proktor',
  );

  const examsWithShifts = exams.filter((ex) => ex.shifts && ex.shifts.length > 0);

  return (
    <>
      <div className="flex flex-wrap items-center justify-between gap-3 no-print">
        <div>
          <h1 className="text-xl sm:text-2xl font-bold tracking-tight text-ink m-0">
            Peserta Santri, Sesi &amp; Kartu Ujian
          </h1>
          <p className="text-sm text-ink-3 mt-0.5 m-0">
            Atur santri, bagi gelombang Sesi 1 / Sesi 2 secara fleksibel, reset PIN, dan cetak kartu ujian Ainul Huda.
          </p>
        </div>

        <div className="inline-flex flex-wrap gap-1 p-1 rounded-xl bg-subtle border border-line">
          <button
            type="button"
            onClick={() => setSubTab('students')}
            className={`px-3.5 py-1.5 rounded-lg text-xs font-bold transition ${
              subTab === 'students' ? 'bg-sheet text-brand shadow-xs' : 'text-ink-2 hover:text-ink'
            }`}
          >
            Daftar Santri &amp; Sesi
          </button>
          <button
            type="button"
            onClick={() => setSubTab('import')}
            className={`px-3.5 py-1.5 rounded-lg text-xs font-bold transition ${
              subTab === 'import' ? 'bg-sheet text-brand shadow-xs' : 'text-ink-2 hover:text-ink'
            }`}
          >
            Impor Massal &amp; Kartu PIN
          </button>
          {isAdmin && (
            <button
              type="button"
              onClick={() => setSubTab('staff')}
              className={`px-3.5 py-1.5 rounded-lg text-xs font-bold transition ${
                subTab === 'staff' ? 'bg-sheet text-brand shadow-xs' : 'text-ink-2 hover:text-ink'
              }`}
            >
              Akun Staf
            </button>
          )}
        </div>
      </div>

      {msg && (
        <div className="rounded-xl border border-ok-border bg-ok-soft px-4 py-3 text-sm text-ok font-medium no-print">
          {msg}
        </div>
      )}
      {errMsg && (
        <div className="rounded-xl border border-danger-border bg-danger-soft px-4 py-3 text-sm text-danger font-medium no-print">
          {errMsg}
        </div>
      )}

      {/* Printable Cards Batch */}
      {pinCards.length > 0 && (
        <section className="panel-card rounded-2xl bg-sheet border border-line p-5 shadow-[0_2px_10px_rgba(24,33,44,0.04)] space-y-4">
          <div className="flex flex-wrap items-start justify-between gap-3 no-print">
            <div>
              <strong className="text-ink text-base">
                Kartu Ujian Siap Cetak ({visibleCards.length}
                {visibleCards.length !== pinCards.length ? ` dari ${pinCards.length}` : ''} santri)
              </strong>
              <p className="text-xs text-ink-3 mt-0.5 m-0">
                PIN hanya ditampilkan saat dibuat/direset. Atur jam sesi di bawah secara bebas sebelum mencetak atau unduh CSV.
              </p>
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <button
                type="button"
                onClick={() => downloadCardsCSV(visibleCards, shiftTimeLabels)}
                className="h-9 px-3.5 rounded-xl border border-line-strong bg-sheet text-xs font-semibold text-ink hover:bg-subtle transition"
              >
                Unduh CSV PIN
              </button>
              <button
                type="button"
                onClick={() => window.print()}
                className="h-9 px-4 rounded-xl bg-brand text-sheet text-xs font-bold hover:bg-brand-hover transition"
              >
                Cetak Kartu ({visibleCards.length})
              </button>
              <button
                type="button"
                onClick={() => setPinCards([])}
                className="h-9 px-3 rounded-xl text-xs font-semibold text-ink-2 hover:bg-subtle transition"
              >
                Bersihkan
              </button>
            </div>
          </div>

          <div className="p-4 rounded-xl border border-dashed border-line-strong bg-canvas space-y-3 no-print">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <strong className="text-xs font-bold uppercase tracking-wider text-ink-2">
                Pengaturan Tampilan Sesi &amp; Jam di Kartu (Fleksibel)
              </strong>
              <div className="flex flex-wrap items-center gap-2">
                <select
                  value={cardPrintSesiFilter}
                  onChange={(e) => setCardPrintSesiFilter(e.target.value)}
                  className="h-9 px-2.5 rounded-lg border border-line-strong bg-[#fffefa] text-xs font-semibold text-ink"
                >
                  <option value="all">Cetak Semua ({pinCards.length})</option>
                  {activeCardSessions.map((s) => (
                    <option key={s} value={String(s)}>
                      Hanya Sesi {s} ({pinCards.filter((c) => (c.sesi || 0) === s).length})
                    </option>
                  ))}
                  {pinCards.some((c) => !c.sesi) && (
                    <option value="0">Tanpa Sesi ({pinCards.filter((c) => !c.sesi).length})</option>
                  )}
                </select>
                {examsWithShifts.length > 0 && (
                  <select
                    defaultValue=""
                    onChange={(e) => handleLoadTimesFromExam(e.target.value)}
                    className="h-9 px-2.5 rounded-lg border border-line-strong bg-[#fffefa] text-xs font-semibold text-ink"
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

            <div className="grid grid-cols-1 md:grid-cols-2 gap-3 items-end">
              <div className="space-y-1">
                <label className="block text-xs font-semibold text-ink">Judul Kartu</label>
                <input
                  value={cardTitle}
                  onChange={(e) => setCardTitle(e.target.value)}
                  placeholder="Kartu Peserta CAT"
                  className="w-full h-9 px-3 rounded-lg border border-line-strong bg-[#fffefa] text-sm text-ink focus:outline-none focus:border-brand"
                />
              </div>
              {activeCardSessions.length === 0 ? (
                <div>
                  <button
                    type="button"
                    disabled={busy}
                    onClick={() => void handleAutoSplitShifts(2)}
                    className="h-9 px-3.5 rounded-lg border border-line-strong bg-sheet text-xs font-semibold text-ink hover:bg-subtle transition"
                  >
                    Bagi Otomatis ke Sesi 1 &amp; Sesi 2
                  </button>
                </div>
              ) : (
                <div className="text-xs text-ink-3 leading-relaxed">
                  Kosongkan kolom jam jika ingin kartu hanya mencetak tulisan <strong>SESI 1 / SESI 2</strong> saja (fleksibel untuk semua mapel).
                </div>
              )}
            </div>

            {activeCardSessions.length > 0 && (
              <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-2.5">
                {activeCardSessions.map((sesiNum) => (
                  <div key={sesiNum} className="space-y-1">
                    <label className="block text-xs font-semibold text-ink">
                      Jam Sesi {sesiNum} (bebas edit / kosongkan)
                    </label>
                    <input
                      placeholder="Contoh: 07:30 – 09:00"
                      value={shiftTimeLabels[sesiNum] ?? ''}
                      onChange={(e) =>
                        setShiftTimeLabels((prev) => ({ ...prev, [sesiNum]: e.target.value }))
                      }
                      className="w-full h-9 px-3 rounded-lg border border-line-strong bg-[#fffefa] text-sm font-mono text-ink focus:outline-none focus:border-brand"
                    />
                  </div>
                ))}
              </div>
            )}
          </div>

          <div className="print-cards-grid grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-3">
            {visibleCards.map((c) => {
              const sesiNum = c.sesi || 0;
              const jamLabel = sesiNum > 0 ? (shiftTimeLabels[sesiNum] || '').trim() : '';
              return (
                <div
                  key={`${c.nis}-${c.pin}`}
                  className="exam-card-ticket rounded-xl border border-line-strong bg-white p-3.5 flex flex-col gap-2"
                >
                  <div className="flex items-center gap-2.5 pb-2 border-b border-line">
                    <img src="/logo.png" alt="Logo Ainul Huda" className="w-8 h-8 object-contain" />
                    <div>
                      <div className="text-[10px] font-bold uppercase tracking-wider text-brand">
                        Pondok Pesantren Ainul Huda
                      </div>
                      <div className="text-sm font-bold text-ink leading-tight">
                        {cardTitle || 'Kartu Peserta CAT'}
                      </div>
                    </div>
                  </div>
                  <div className="text-sm space-y-0.5">
                    <div>
                      <span className="text-ink-3">Nama: </span>
                      <strong className="text-ink">{c.nama}</strong>
                    </div>
                    <div className="flex flex-wrap justify-between gap-2">
                      <span>
                        <span className="text-ink-3">NIS: </span>
                        <strong className="font-mono text-ink">{c.nis}</strong>
                      </span>
                      {c.kelas && (
                        <span>
                          <span className="text-ink-3">Kelas/Ruang: </span>
                          <strong className="text-ink">{c.kelas}</strong>
                        </span>
                      )}
                    </div>
                  </div>
                  {sesiNum > 0 && (
                    <div className="ticket-shift-print flex flex-wrap items-center justify-between gap-1.5 px-2.5 py-1.5 rounded-lg bg-brand-soft border border-brand-border">
                      <span className="text-xs font-extrabold tracking-wider text-brand">
                        SESI {sesiNum}
                      </span>
                      {jamLabel && (
                        <span className="text-xs font-bold font-mono text-ink">{jamLabel}</span>
                      )}
                    </div>
                  )}
                  <div className="ticket-pin-print px-2.5 py-2 rounded-lg bg-subtle flex items-center justify-between font-mono">
                    <span className="text-[11px] font-bold text-ink-2">PIN LOGIN</span>
                    <span className="text-lg font-extrabold tracking-[0.14em] text-brand">
                      {c.pin}
                    </span>
                  </div>
                </div>
              );
            })}
          </div>
        </section>
      )}

      {subTab === 'students' && (
        <section className="rounded-2xl bg-sheet border border-line p-4 sm:p-6 shadow-[0_2px_10px_rgba(24,33,44,0.04)] space-y-4 no-print">
          <form onSubmit={handleAddStudent} className="flex flex-wrap items-center gap-2.5">
            <input
              placeholder="NIS (mis. 2026001)"
              value={newNis}
              onChange={(e) => setNewNis(e.target.value)}
              required
              className="h-10 w-36 px-3 rounded-xl border border-line-strong bg-[#fffefa] text-sm text-ink focus:outline-none focus:border-brand focus:ring-4 focus:ring-brand-soft"
            />
            <input
              placeholder="Nama lengkap santri"
              value={newNama}
              onChange={(e) => setNewNama(e.target.value)}
              required
              className="h-10 flex-1 min-w-[180px] px-3 rounded-xl border border-line-strong bg-[#fffefa] text-sm text-ink focus:outline-none focus:border-brand focus:ring-4 focus:ring-brand-soft"
            />
            <input
              placeholder="Kelas/Ruang (opsional)"
              value={newKelas}
              onChange={(e) => setNewKelas(e.target.value)}
              className="h-10 w-40 px-3 rounded-xl border border-line-strong bg-[#fffefa] text-sm text-ink focus:outline-none focus:border-brand"
            />
            <select
              value={newSesi}
              onChange={(e) => setNewSesi(Number(e.target.value))}
              className="h-10 px-3 rounded-xl border border-line-strong bg-[#fffefa] text-sm text-ink"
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
              disabled={busy}
              className="h-10 px-4 rounded-xl bg-brand text-sheet text-xs font-bold hover:bg-brand-hover disabled:opacity-60 transition"
            >
              + Tambah Santri
            </button>
          </form>

          {/* Auto-split shift toolbar */}
          <div className="flex flex-wrap items-center justify-between gap-3 p-3.5 rounded-xl border border-dashed border-line-strong bg-canvas">
            <div className="text-xs sm:text-sm">
              <strong className="text-ink">Pembagian Sesi Otomatis:</strong>{' '}
              <span className="text-ink-2">
                Bagi rata semua santri menjadi beberapa gelombang (tetap bisa diubah manual kapan saja).
              </span>
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <select
                value={splitCount}
                onChange={(e) => setSplitCount(Number(e.target.value))}
                className="h-9 px-2.5 rounded-lg border border-line-strong bg-[#fffefa] text-xs font-semibold text-ink"
              >
                <option value={2}>2 Sesi (Sesi 1 &amp; 2)</option>
                <option value={3}>3 Sesi (Sesi 1, 2 &amp; 3)</option>
                <option value={4}>4 Sesi (Sesi 1 – 4)</option>
                <option value={5}>5 Sesi (Sesi 1 – 5)</option>
              </select>
              <button
                type="button"
                disabled={busy || students.length === 0}
                onClick={() => void handleAutoSplitShifts(splitCount)}
                className="h-9 px-3.5 rounded-lg bg-brand text-sheet text-xs font-bold hover:bg-brand-hover disabled:opacity-50 transition"
              >
                Bagi Otomatis
              </button>
              <button
                type="button"
                disabled={busy || students.length === 0}
                onClick={() => void handleAutoSplitShifts(0)}
                className="h-9 px-3 rounded-lg text-xs font-semibold text-ink-2 hover:bg-subtle disabled:opacity-50 transition"
              >
                Reset Bebas
              </button>
            </div>
          </div>

          <div className="flex flex-wrap items-center justify-between gap-2.5">
            <div className="flex flex-wrap items-center gap-2.5">
              <input
                type="search"
                placeholder="Cari NIS, nama, atau kelas..."
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                className="h-10 w-60 px-3 rounded-xl border border-line-strong bg-[#fffefa] text-sm text-ink focus:outline-none focus:border-brand focus:ring-4 focus:ring-brand-soft"
              />
              <select
                value={sesiFilter}
                onChange={(e) => setSesiFilter(e.target.value)}
                className="h-10 px-3 rounded-xl border border-line-strong bg-[#fffefa] text-sm text-ink"
              >
                <option value="all">Semua Sesi ({students.length})</option>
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

            <div className="flex flex-wrap items-center gap-2.5">
              <span className="text-xs text-ink-3">
                {loading
                  ? 'Memuat...'
                  : `Menampilkan ${filteredStudents.length} dari ${students.length} santri`}
              </span>
              {isAdmin && students.length > 0 && (
                <button
                  type="button"
                  onClick={openDeleteAllModal}
                  className="h-9 px-3 rounded-xl border border-danger-border bg-sheet text-xs font-bold text-danger hover:bg-danger-soft transition"
                >
                  Hapus Semua Santri...
                </button>
              )}
            </div>
          </div>

          <div className="overflow-x-auto rounded-xl border border-line">
            <table className="w-full border-collapse text-sm">
              <thead>
                <tr className="bg-subtle/80 text-left text-[11px] font-bold uppercase tracking-wider text-ink-2 border-b border-line">
                  <th className="py-2.5 px-3">NIS</th>
                  <th className="py-2.5 px-3">Nama Santri</th>
                  <th className="py-2.5 px-3">Kelas / Ruang</th>
                  <th className="py-2.5 px-3">Sesi Gelombang</th>
                  <th className="py-2.5 px-3">Aksi</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-line">
                {filteredStudents.length === 0 ? (
                  <tr>
                    <td colSpan={5} className="text-center py-8 text-ink-3">
                      {students.length === 0
                        ? 'Belum ada data santri. Tambahkan di atas atau gunakan tab Impor Massal.'
                        : 'Tidak ada santri yang cocok dengan filter.'}
                    </td>
                  </tr>
                ) : (
                  filteredStudents.map((u) => (
                    <tr key={u.id} className="hover:bg-canvas/70 transition">
                      <td className="py-2.5 px-3 font-mono font-semibold text-ink">{u.nis}</td>
                      <td className="py-2.5 px-3 font-semibold text-ink">{u.nama}</td>
                      <td className="py-2.5 px-3">
                        <input
                          defaultValue={u.kelas || ''}
                          key={`${u.id}-k-${u.kelas || ''}`}
                          placeholder="—"
                          onBlur={(e) => {
                            const val = e.target.value.trim();
                            if (val !== (u.kelas || '')) {
                              void handleQuickUpdateStudent(u, val, u.sesi || 0);
                            }
                          }}
                          className="h-8 w-28 px-2.5 rounded-lg border border-line-strong bg-[#fffefa] text-xs text-ink focus:outline-none focus:border-brand"
                        />
                      </td>
                      <td className="py-2.5 px-3">
                        <select
                          value={u.sesi || 0}
                          onChange={(e) =>
                            void handleQuickUpdateStudent(u, u.kelas || '', Number(e.target.value))
                          }
                          className="h-8 px-2 rounded-lg border border-line-strong bg-[#fffefa] text-xs font-semibold text-ink focus:outline-none focus:border-brand"
                        >
                          <option value={0}>Bebas</option>
                          {MAX_SESI_OPTIONS.map((n) => (
                            <option key={n} value={n}>
                              Sesi {n}
                            </option>
                          ))}
                        </select>
                      </td>
                      <td className="py-2.5 px-3 whitespace-nowrap">
                        <div className="flex items-center gap-1.5">
                          <button
                            type="button"
                            onClick={() => void handleResetPin(u)}
                            className="h-8 px-2.5 rounded-lg border border-line-strong bg-sheet text-xs font-semibold text-ink hover:bg-subtle transition"
                          >
                            Reset PIN
                          </button>
                          {isAdmin && (
                            <button
                              type="button"
                              onClick={() => void handleDeleteUser(u)}
                              className="h-8 px-2.5 rounded-lg border border-danger-border bg-sheet text-xs font-semibold text-danger hover:bg-danger-soft transition"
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
        </section>
      )}

      {subTab === 'import' && (
        <section className="rounded-2xl bg-sheet border border-line p-5 sm:p-6 shadow-[0_2px_10px_rgba(24,33,44,0.04)] space-y-4 no-print">
          <div className="flex flex-wrap items-start justify-between gap-3">
            <div>
              <h2 className="text-base font-bold text-ink m-0">
                Impor Massal Santri (CSV atau Salin dari Excel)
              </h2>
              <p className="text-xs text-ink-3 mt-1 m-0">
                Format fleksibel: <code className="font-mono text-ink">NIS,Nama</code> atau{' '}
                <code className="font-mono text-ink">NIS,Nama,Kelas,Sesi</code> (boleh koma, titik koma, atau copy-paste langsung dari Excel). Sesi juga bisa dibagi otomatis setelah impor.
              </p>
            </div>
            <label className="inline-flex items-center h-9 px-3.5 rounded-xl border border-line-strong bg-sheet text-xs font-semibold text-ink hover:bg-subtle cursor-pointer transition">
              Pilih Berkas .CSV
              <input type="file" accept=".csv,.txt" className="hidden" onChange={handleCSVFile} />
            </label>
          </div>

          <textarea
            placeholder={'NIS,Nama,Kelas,Sesi\n2026001,Ahmad Fauzi,IX-A,1\n2026002,Siti Rahmawati,IX-A,2'}
            value={bulkText}
            onChange={(e) => setBulkText(e.target.value)}
            className="w-full min-h-[170px] p-3.5 rounded-xl border border-line-strong bg-[#fffefa] font-mono text-sm text-ink focus:outline-none focus:border-brand focus:ring-4 focus:ring-brand-soft"
          />

          <div className="flex flex-wrap items-center justify-between gap-3">
            <span className="text-sm font-semibold text-ink">
              Terdeteksi: <strong className="text-brand">{parsedBulk.length}</strong> baris santri valid
            </span>
            <button
              type="button"
              disabled={busy || parsedBulk.length === 0}
              onClick={() => void handleImportSubmit()}
              className="h-11 px-5 rounded-xl bg-brand text-sheet text-sm font-bold hover:bg-brand-hover disabled:opacity-50 transition"
            >
              {busy ? 'Mengimpor...' : `Impor ${parsedBulk.length} Santri & Buat Kartu PIN`}
            </button>
          </div>
        </section>
      )}

      {subTab === 'staff' && isAdmin && (
        <section className="rounded-2xl bg-sheet border border-line p-5 sm:p-6 shadow-[0_2px_10px_rgba(24,33,44,0.04)] space-y-5 no-print">
          <form onSubmit={handleAddStaff} className="grid grid-cols-1 md:grid-cols-2 gap-3.5">
            <div className="space-y-1">
              <label className="block text-xs font-semibold text-ink">Username Staf</label>
              <input
                value={newNis}
                onChange={(e) => setNewNis(e.target.value)}
                placeholder="Contoh: proktor1"
                required
                className="w-full h-10 px-3 rounded-xl border border-line-strong bg-[#fffefa] text-sm text-ink focus:outline-none focus:border-brand focus:ring-4 focus:ring-brand-soft"
              />
            </div>
            <div className="space-y-1">
              <label className="block text-xs font-semibold text-ink">Nama Lengkap</label>
              <input
                value={newNama}
                onChange={(e) => setNewNama(e.target.value)}
                placeholder="Contoh: Ustadz Hasan"
                required
                className="w-full h-10 px-3 rounded-xl border border-line-strong bg-[#fffefa] text-sm text-ink focus:outline-none focus:border-brand focus:ring-4 focus:ring-brand-soft"
              />
            </div>
            <div className="space-y-1">
              <label className="block text-xs font-semibold text-ink">Peran (Role)</label>
              <select
                value={newRole}
                onChange={(e) => setNewRole(e.target.value)}
                className="w-full h-10 px-3 rounded-xl border border-line-strong bg-[#fffefa] text-sm text-ink"
              >
                <option value="proktor">Proktor (Pengawas Ruang)</option>
                <option value="guru">Guru (Bank Soal &amp; Koreksi Esai)</option>
                <option value="admin">Admin (Akses Penuh)</option>
              </select>
            </div>
            <div className="space-y-1">
              <label className="block text-xs font-semibold text-ink">
                Password (minimal 8 karakter)
              </label>
              <input
                type="password"
                minLength={8}
                value={newPassword}
                onChange={(e) => setNewPassword(e.target.value)}
                required
                className="w-full h-10 px-3 rounded-xl border border-line-strong bg-[#fffefa] text-sm text-ink focus:outline-none focus:border-brand focus:ring-4 focus:ring-brand-soft"
              />
            </div>
            <div className="md:col-span-2">
              <button
                type="submit"
                disabled={busy}
                className="h-10 px-5 rounded-xl bg-brand text-sheet text-sm font-bold hover:bg-brand-hover disabled:opacity-60 transition"
              >
                + Tambah Akun Staf
              </button>
            </div>
          </form>

          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="text-xs font-bold uppercase tracking-wider text-ink-2">
              Daftar Akun Guru &amp; Proktor ({visibleStaff.length})
            </div>
            <label className="inline-flex items-center gap-1.5 text-xs font-semibold text-ink-2">
              <input
                type="checkbox"
                checked={showAdminInStaff}
                onChange={(e) => setShowAdminInStaff(e.target.checked)}
                className="accent-brand"
              />
              Tampilkan juga akun Admin
            </label>
          </div>

          <div className="overflow-x-auto rounded-xl border border-line">
            <table className="w-full border-collapse text-sm">
              <thead>
                <tr className="bg-subtle/80 text-left text-[11px] font-bold uppercase tracking-wider text-ink-2 border-b border-line">
                  <th className="py-2.5 px-3">Username</th>
                  <th className="py-2.5 px-3">Nama</th>
                  <th className="py-2.5 px-3">Role</th>
                  <th className="py-2.5 px-3">Aksi</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-line">
                {visibleStaff.length === 0 ? (
                  <tr>
                    <td colSpan={4} className="text-center py-8 text-ink-3">
                      Belum ada akun Guru atau Proktor. Tambahkan menggunakan formulir di atas.
                    </td>
                  </tr>
                ) : (
                  visibleStaff.map((u) => (
                    <tr key={u.id} className="hover:bg-canvas/70 transition">
                      <td className="py-2.5 px-3 font-mono font-semibold text-ink">{u.nis}</td>
                      <td className="py-2.5 px-3 font-semibold text-ink">{u.nama}</td>
                      <td className="py-2.5 px-3">
                        <span className="inline-flex px-2.5 py-0.5 rounded-full text-xs font-bold bg-brand-soft border border-brand-border text-brand uppercase">
                          {u.role}
                        </span>
                      </td>
                      <td className="py-2.5 px-3">
                        {u.id === currentUser.id ? (
                          <span className="inline-flex px-2.5 py-0.5 rounded-full text-xs font-semibold bg-subtle border border-line text-ink-2">
                            Akun Anda
                          </span>
                        ) : (
                          <button
                            type="button"
                            onClick={() => void handleDeleteUser(u)}
                            className="h-8 px-3 rounded-lg border border-danger-border bg-sheet text-xs font-semibold text-danger hover:bg-danger-soft transition"
                          >
                            Hapus
                          </button>
                        )}
                      </td>
                    </tr>
                  ))
                )}
              </tbody>
            </table>
          </div>
        </section>
      )}

      {/* Protected Confirmation Modal: Delete All Students */}
      {deleteAllOpen && (
        <div
          className="fixed inset-0 z-50 bg-ink/60 backdrop-blur-[2px] flex items-center justify-center p-4 no-print"
          role="alertdialog"
          aria-modal="true"
          aria-labelledby="del-all-title"
          onClick={() => !deletingAll && setDeleteAllOpen(false)}
        >
          <div
            className="w-full max-w-[490px] rounded-2xl bg-sheet border-2 border-danger-border p-6 shadow-2xl space-y-4"
            onClick={(e) => e.stopPropagation()}
          >
            <div>
              <span className="inline-flex px-2.5 py-0.5 rounded-full text-xs font-bold bg-danger-soft border border-danger-border text-danger">
                Konfirmasi Penghapusan Massal
              </span>
              <h3 id="del-all-title" className="mt-2 text-lg font-bold text-danger m-0">
                Hapus Permanen Seluruh {students.length} Santri?
              </h3>
            </div>

            <div className="rounded-xl border border-danger-border bg-danger-soft/70 px-4 py-3 text-sm text-danger space-y-1">
              <div className="font-bold">Tindakan ini tidak dapat dibatalkan!</div>
              <p className="m-0 text-xs leading-relaxed text-ink">
                Semua akun santri ({students.length} peserta) beserta sesi ujian, jawaban, dan log pelanggarannya akan dihapus permanen. Akun <strong>Admin, Guru, dan Proktor</strong> tidak akan ikut terhapus.
              </p>
            </div>

            <label className="flex items-start gap-2.5 text-xs text-ink-2 cursor-pointer select-none">
              <input
                type="checkbox"
                checked={deleteAllChecked}
                onChange={(e) => setDeleteAllChecked(e.target.checked)}
                className="mt-0.5 accent-danger"
              />
              <span>
                Saya mengerti seluruh data santri akan hilang permanen (disarankan membuat Backup di tab Sistem terlebih dahulu).
              </span>
            </label>

            <div className="space-y-1.5">
              <label htmlFor="del-all-input" className="block text-xs font-bold text-ink">
                Ketik <code className="font-mono bg-subtle px-1.5 py-0.5 rounded text-danger">HAPUS SEMUA</code> untuk membuka tombol hapus:
              </label>
              <input
                id="del-all-input"
                type="text"
                autoComplete="off"
                placeholder="Ketik HAPUS SEMUA"
                value={deleteAllConfirmText}
                onChange={(e) => setDeleteAllConfirmText(e.target.value)}
                disabled={deletingAll}
                className="w-full h-10 px-3 rounded-xl border border-line-strong bg-[#fffefa] font-mono text-sm font-bold text-ink uppercase focus:outline-none focus:border-danger focus:ring-4 focus:ring-danger-soft"
              />
            </div>

            <div className="flex flex-wrap justify-end gap-2 pt-2">
              <button
                type="button"
                disabled={deletingAll}
                onClick={() => setDeleteAllOpen(false)}
                className="h-10 px-4 rounded-xl border border-line-strong bg-sheet text-sm font-semibold text-ink hover:bg-subtle transition"
              >
                Batal
              </button>
              <button
                type="button"
                disabled={
                  deletingAll ||
                  !deleteAllChecked ||
                  deleteAllConfirmText.trim().toUpperCase() !== 'HAPUS SEMUA'
                }
                onClick={() => void handleConfirmDeleteAllStudents()}
                className="h-10 px-4 rounded-xl bg-danger text-sheet text-sm font-bold hover:bg-danger-hover disabled:opacity-40 disabled:cursor-not-allowed transition"
              >
                {deletingAll ? 'Menghapus...' : `Hapus Permanen (${students.length} Santri)`}
              </button>
            </div>
          </div>
        </div>
      )}
    </>
  );
}
