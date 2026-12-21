import { useCallback, useEffect, useState, type ChangeEvent, type FormEvent } from 'react';
import type { UserSummary } from '../types';
import { panelApi, type StudentCardPIN } from './panelApi';

interface UsersTabProps {
  currentUser: UserSummary;
  onRefreshOverview: () => Promise<void>;
}

function parseStudentsText(raw: string): { nis: string; nama: string }[] {
  const lines = raw.split(/\r?\n/);
  const out: { nis: string; nama: string }[] = [];
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i].trim();
    if (!line) continue;
    const sep = line.includes('\t') ? '\t' : line.includes(';') ? ';' : ',';
    const parts = line.split(sep).map((s) => s.trim().replace(/^"|"$/g, ''));
    if (parts.length < 2) continue;
    const [nis, nama] = parts;
    if (i === 0 && nis.toLowerCase() === 'nis' && nama.toLowerCase().includes('nama')) {
      continue;
    }
    if (nis && nama) {
      out.push({ nis, nama });
    }
  }
  return out;
}

function downloadCardsCSV(cards: StudentCardPIN[]) {
  const header = 'nis,nama,pin\n';
  const rows = cards
    .map((c) => `"${c.nis.replace(/"/g, '""')}","${c.nama.replace(/"/g, '""')}","${c.pin}"`)
    .join('\n');
  const blob = new Blob(['\uFEFF' + header + rows], { type: 'text/csv;charset=utf-8;' });
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = `kartu-ujian-ainul-huda-${new Date().toISOString().slice(0, 10)}.csv`;
  a.click();
  URL.revokeObjectURL(url);
}

export function UsersTab({ currentUser, onRefreshOverview }: UsersTabProps) {
  const isAdmin = currentUser.role === 'admin';
  const [subTab, setSubTab] = useState<'students' | 'import' | 'staff'>('students');
  const [users, setUsers] = useState<UserSummary[]>([]);
  const [search, setSearch] = useState('');
  const [loading, setLoading] = useState(false);
  const [msg, setMsg] = useState('');
  const [errMsg, setErrMsg] = useState('');

  // Newly generated / reset PIN cards ready to print or download CSV
  const [pinCards, setPinCards] = useState<StudentCardPIN[]>([]);

  // Single add form
  const [newNis, setNewNis] = useState('');
  const [newNama, setNewNama] = useState('');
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
      setUsers(res.users || []);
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
        role: 'murid',
      });
      if (res.pin) {
        setPinCards((prev) => [{ id: res.user.id, nis: res.user.nis, nama: res.user.nama, pin: res.pin! }, ...prev]);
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
        { id: u.id, nis: u.nis, nama: u.nama, pin: res.pin },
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

  return (
    <>
      <div className="panel-section-head no-print">
        <div>
          <h1>Peserta Santri, Staf &amp; Kartu Ujian</h1>
          <p className="panel-section-sub">
            Tambahkan atau impor santri dari Excel/CSV, reset PIN yang hilang, dan cetak kartu ujian Ainul Huda.
          </p>
        </div>
        <div className="subtab-bar">
          <button
            type="button"
            className={`subtab-btn ${subTab === 'students' ? 'is-active' : ''}`}
            onClick={() => setSubTab('students')}
          >
            Daftar Santri
          </button>
          <button
            type="button"
            className={`subtab-btn ${subTab === 'import' ? 'is-active' : ''}`}
            onClick={() => setSubTab('import')}
          >
            Impor Massal &amp; Cetak Kartu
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
              <strong>Kartu Ujian Siap Cetak ({pinCards.length} santri)</strong>
              <p className="panel-section-sub">
                PIN hanya ditampilkan saat dibuat/direset (di database hanya tersimpan hash HMAC). Segera cetak atau unduh CSV!
              </p>
            </div>
            <div className="toolbar-row">
              <button type="button" className="btn btn-secondary btn-sm" onClick={() => downloadCardsCSV(pinCards)}>
                Unduh CSV PIN
              </button>
              <button type="button" className="btn btn-primary btn-sm" onClick={() => window.print()}>
                Cetak Kartu Ujian
              </button>
              <button type="button" className="btn btn-ghost btn-sm" onClick={() => setPinCards([])}>
                Bersihkan
              </button>
            </div>
          </div>

          <div className="print-cards-grid">
            {pinCards.map((c) => (
              <div key={`${c.nis}-${c.pin}`} className="exam-card-ticket">
                <div className="ticket-head">
                  <img src="/logo.png" alt="Logo Ainul Huda" />
                  <div>
                    <div style={{ fontSize: '0.7rem', fontWeight: 700, textTransform: 'uppercase', color: 'var(--accent)' }}>
                      Pondok Pesantren Ainul Huda
                    </div>
                    <div style={{ fontSize: '0.88rem', fontWeight: 700 }}>Kartu Peserta CAT</div>
                  </div>
                </div>
                <div style={{ fontSize: '0.88rem' }}>
                  <div>
                    <span style={{ color: 'var(--ink-muted)' }}>Nama: </span>
                    <strong>{c.nama}</strong>
                  </div>
                  <div>
                    <span style={{ color: 'var(--ink-muted)' }}>NIS: </span>
                    <strong style={{ fontFamily: 'var(--font-mono)' }}>{c.nis}</strong>
                  </div>
                </div>
                <div className="ticket-pin-box">
                  <span style={{ fontSize: '0.78rem', fontWeight: 600 }}>PIN LOGIN</span>
                  <span className="ticket-pin-val">{c.pin}</span>
                </div>
              </div>
            ))}
          </div>
        </section>
      )}

      {subTab === 'students' && (
        <div className="panel-card no-print">
          <form onSubmit={handleAddStudent} className="toolbar-row">
            <input
              className="input"
              style={{ maxWidth: 180, minHeight: 42 }}
              placeholder="NIS (mis. 2026001)"
              value={newNis}
              onChange={(e) => setNewNis(e.target.value)}
              required
            />
            <input
              className="input"
              style={{ flex: 1, minWidth: 200, minHeight: 42 }}
              placeholder="Nama lengkap santri"
              value={newNama}
              onChange={(e) => setNewNama(e.target.value)}
              required
            />
            <button type="submit" className="btn btn-primary btn-sm" style={{ minHeight: 42 }} disabled={busy}>
              + Tambah Santri &amp; Buat PIN
            </button>
          </form>

          <div className="toolbar-row">
            <input
              type="search"
              className="input"
              style={{ maxWidth: 300, minHeight: 40 }}
              placeholder="Cari NIS atau nama..."
              value={search}
              onChange={(e) => setSearch(e.target.value)}
            />
            <span style={{ fontSize: '0.84rem', color: 'var(--ink-muted)' }}>
              {loading ? 'Memuat...' : `${users.length} santri terdaftar`}
            </span>
          </div>

          <div className="table-scroll">
            <table className="data-table">
              <thead>
                <tr>
                  <th>NIS</th>
                  <th>Nama Santri</th>
                  <th>Aksi</th>
                </tr>
              </thead>
              <tbody>
                {users.length === 0 ? (
                  <tr>
                    <td colSpan={3} style={{ textAlign: 'center', padding: 24, color: 'var(--ink-muted)' }}>
                      Belum ada data santri. Tambahkan di atas atau gunakan tab Impor Massal.
                    </td>
                  </tr>
                ) : (
                  users.map((u) => (
                    <tr key={u.id}>
                      <td style={{ fontFamily: 'var(--font-mono)', fontWeight: 600 }}>{u.nis}</td>
                      <td style={{ fontWeight: 600 }}>{u.nama}</td>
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
                Format satu baris per santri: <code>NIS,Nama Lengkap</code> (boleh dipisahkan koma, titik koma, atau tab langsung copy-paste dari Excel).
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
            placeholder={'NIS,Nama\n2026001,Ahmad Fauzi\n2026002,Siti Rahmawati'}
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
