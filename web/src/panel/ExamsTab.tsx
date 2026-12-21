import { useCallback, useEffect, useState, type ChangeEvent, type FormEvent } from 'react';
import { MathContent } from '../components/MathContent';
import { formatExamWindow } from '../lib/format';
import { panelApi, type PanelExam, type PanelQuestion } from './panelApi';

interface ExamsTabProps {
  exams: PanelExam[];
  isAdmin: boolean;
  onRefreshExams: () => Promise<void>;
}

function toDatetimeLocalValue(unixSec: number): string {
  const d = new Date(unixSec * 1000);
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

function fromDatetimeLocalValue(val: string, fallbackUnix: number): number {
  const ms = Date.parse(val);
  return Number.isFinite(ms) ? Math.floor(ms / 1000) : fallbackUnix;
}

const DEFAULT_OPTS = ['A', 'B', 'C', 'D', 'E'].map((kode) => ({ kode, teks: '' }));

export function ExamsTab({ exams, isAdmin, onRefreshExams }: ExamsTabProps) {
  const [activeExam, setActiveExam] = useState<PanelExam | null>(null);
  const [questions, setQuestions] = useState<PanelQuestion[]>([]);
  const [loadingQ, setLoadingQ] = useState(false);
  const [msg, setMsg] = useState('');
  const [errMsg, setErrMsg] = useState('');

  // Exam form modal
  const [examModalOpen, setExamModalOpen] = useState(false);
  const [editingExam, setEditingExam] = useState<PanelExam | null>(null);
  const [exJudul, setExJudul] = useState('');
  const [exDurasi, setExDurasi] = useState(90);
  const [exMulai, setExMulai] = useState('');
  const [exSelesai, setExSelesai] = useState('');
  const [exToken, setExToken] = useState('');
  const [exTokenActive, setExTokenActive] = useState(false);
  const [exAturan, setExAturan] = useState('');
  const [savingExam, setSavingExam] = useState(false);

  // Question form modal
  const [qModalOpen, setQModalOpen] = useState(false);
  const [editingQ, setEditingQ] = useState<PanelQuestion | null>(null);
  const [qTipe, setQTipe] = useState<'pilihan_ganda' | 'esai'>('pilihan_ganda');
  const [qIsi, setQIsi] = useState('');
  const [qOpsi, setQOpsi] = useState<{ kode: string; teks: string }[]>(DEFAULT_OPTS);
  const [qKunci, setQKunci] = useState('A');
  const [qPoin, setQPoin] = useState(2.5);
  const [qGroup, setQGroup] = useState('');
  const [qMedia, setQMedia] = useState('');
  const [uploadingMedia, setUploadingMedia] = useState(false);
  const [savingQ, setSavingQ] = useState(false);

  const loadQuestions = useCallback(async (examId: number) => {
    setLoadingQ(true);
    try {
      const res = await panelApi.listQuestions(examId);
      setQuestions(res.questions || []);
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : 'Gagal memuat bank soal');
    } finally {
      setLoadingQ(false);
    }
  }, []);

  useEffect(() => {
    if (activeExam) {
      void loadQuestions(activeExam.id);
    }
  }, [activeExam, loadQuestions]);

  const openCreateExam = () => {
    const now = Math.floor(Date.now() / 1000);
    setEditingExam(null);
    setExJudul('');
    setExDurasi(90);
    setExMulai(toDatetimeLocalValue(now));
    setExSelesai(toDatetimeLocalValue(now + 86400));
    setExToken('');
    setExTokenActive(false);
    setExAturan(
      '<p><strong>Petunjuk Ujian:</strong></p><ol><li>Bacalah basmalah sebelum memulai.</li><li>Jawaban tersimpan otomatis ke server sekolah.</li><li>Jangan berpindah perangkat tanpa izin pengawas.</li></ol>',
    );
    setExamModalOpen(true);
  };

  const openEditExam = (ex: PanelExam) => {
    setEditingExam(ex);
    setExJudul(ex.judul);
    setExDurasi(ex.durasi_menit);
    setExMulai(toDatetimeLocalValue(ex.mulai));
    setExSelesai(toDatetimeLocalValue(ex.selesai));
    setExToken(ex.token);
    setExTokenActive(ex.token_active);
    setExAturan(ex.aturan || '');
    setExamModalOpen(true);
  };

  const handleSaveExam = async (e: FormEvent) => {
    e.preventDefault();
    setSavingExam(true);
    setErrMsg('');
    setMsg('');
    const now = Math.floor(Date.now() / 1000);
    const payload = {
      judul: exJudul.trim(),
      durasi_menit: Number(exDurasi) || 60,
      mulai: fromDatetimeLocalValue(exMulai, now),
      selesai: fromDatetimeLocalValue(exSelesai, now + 86400),
      token: exToken.trim().toUpperCase(),
      token_active: exTokenActive,
      aturan: exAturan,
    };
    try {
      if (editingExam) {
        await panelApi.updateExam(editingExam.id, payload);
        setMsg(`Ujian "${payload.judul}" berhasil diperbarui.`);
      } else {
        await panelApi.createExam(payload);
        setMsg(`Ujian baru "${payload.judul}" berhasil dibuat.`);
      }
      setExamModalOpen(false);
      await onRefreshExams();
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : 'Gagal menyimpan ujian');
    } finally {
      setSavingExam(false);
    }
  };

  const handleDeleteExam = async (ex: PanelExam) => {
    if (!window.confirm(`Hapus ujian "${ex.judul}" beserta seluruh soalnya?`)) return;
    setErrMsg('');
    setMsg('');
    try {
      await panelApi.deleteExam(ex.id, false);
      setMsg(`Ujian "${ex.judul}" dihapus.`);
      if (activeExam?.id === ex.id) setActiveExam(null);
      await onRefreshExams();
    } catch (err) {
      const m = err instanceof Error ? err.message : '';
      if (m.includes('sesi') && window.confirm(`${m}\n\nYakin ingin tetap menghapus paksa termasuk semua sesi & jawaban peserta?`)) {
        await panelApi.deleteExam(ex.id, true);
        setMsg(`Ujian "${ex.judul}" dihapus permanen.`);
        if (activeExam?.id === ex.id) setActiveExam(null);
        await onRefreshExams();
      } else {
        setErrMsg(m || 'Gagal menghapus ujian');
      }
    }
  };

  const openCreateQuestion = () => {
    setEditingQ(null);
    setQTipe('pilihan_ganda');
    setQIsi('<p></p>');
    setQOpsi(DEFAULT_OPTS.map((o) => ({ ...o })));
    setQKunci('A');
    setQPoin(2.5);
    setQGroup('');
    setQMedia('');
    setQModalOpen(true);
  };

  const openEditQuestion = (q: PanelQuestion) => {
    setEditingQ(q);
    setQTipe(q.tipe === 'esai' ? 'esai' : 'pilihan_ganda');
    setQIsi(q.isi);
    const existingOpts = Array.isArray(q.opsi) && q.opsi.length > 0 ? q.opsi : DEFAULT_OPTS;
    setQOpsi(
      ['A', 'B', 'C', 'D', 'E'].map((kode, idx) => ({
        kode,
        teks: existingOpts[idx]?.teks ?? '',
      })),
    );
    setQKunci(q.kunci || (q.tipe === 'esai' ? '' : 'A'));
    setQPoin(q.poin || 1);
    setQGroup(q.group_id || '');
    setQMedia(q.media || '');
    setQModalOpen(true);
  };

  const handleUploadImage = async (
    e: ChangeEvent<HTMLInputElement>,
    target: 'media' | 'isi' | number,
  ) => {
    const file = e.target.files?.[0];
    e.target.value = '';
    if (!file) return;
    setUploadingMedia(true);
    setErrMsg('');
    try {
      const uploaded = await panelApi.uploadMedia(file);
      if (target === 'media') {
        setQMedia(uploaded.name);
      } else if (target === 'isi') {
        setQIsi((prev) => `${prev}\n<p><img src="${uploaded.url}" alt="Gambar soal"></p>`);
      } else {
        setQOpsi((prev) =>
          prev.map((o, idx) =>
            idx === target
              ? { ...o, teks: `${o.teks} <img src="${uploaded.url}" alt="Pilihan ${o.kode}">` }
              : o,
          ),
        );
      }
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : 'Gagal mengunggah gambar');
    } finally {
      setUploadingMedia(false);
    }
  };

  const handleSaveQuestion = async (e: FormEvent) => {
    e.preventDefault();
    if (!activeExam) return;
    setSavingQ(true);
    setErrMsg('');
    setMsg('');

    const cleanOpts =
      qTipe === 'pilihan_ganda'
        ? qOpsi.filter((o) => o.teks.trim().length > 0)
        : [];
    const payload = {
      tipe: qTipe,
      isi: qIsi,
      opsi: cleanOpts,
      kunci: qKunci,
      poin: Number(qPoin) || 1,
      group_id: qGroup.trim(),
      media: qMedia.trim(),
    };
    try {
      if (editingQ) {
        await panelApi.updateQuestion(editingQ.id, payload);
        setMsg('Soal berhasil diperbarui.');
      } else {
        await panelApi.createQuestion(activeExam.id, payload);
        setMsg('Soal baru berhasil ditambahkan ke bank soal.');
      }
      setQModalOpen(false);
      await Promise.all([loadQuestions(activeExam.id), onRefreshExams()]);
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : 'Gagal menyimpan soal');
    } finally {
      setSavingQ(false);
    }
  };

  const handleDeleteQuestion = async (q: PanelQuestion) => {
    if (!activeExam || !window.confirm('Hapus soal ini dari bank soal?')) return;
    try {
      await panelApi.deleteQuestion(q.id);
      setMsg('Soal dihapus.');
      await Promise.all([loadQuestions(activeExam.id), onRefreshExams()]);
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : 'Gagal menghapus soal');
    }
  };

  return (
    <>
      <div className="panel-section-head">
        <div>
          <h1>{activeExam ? `Bank Soal — ${activeExam.judul}` : 'Ujian & Bank Soal'}</h1>
          <p className="panel-section-sub">
            {activeExam
              ? 'Kelola soal pilihan ganda, esai, rumus TeX, dan gambar (otomatis disanitasi server).'
              : 'Buat jadwal ujian, atur durasi & peraturan, lalu isi bank soalnya.'}
          </p>
        </div>
        <div className="toolbar-row">
          {activeExam ? (
            <>
              <button type="button" className="btn btn-secondary btn-sm" onClick={() => setActiveExam(null)}>
                ← Daftar Ujian
              </button>
              <button type="button" className="btn btn-primary btn-sm" onClick={openCreateQuestion}>
                + Tambah Soal
              </button>
            </>
          ) : (
            <button type="button" className="btn btn-primary btn-sm" onClick={openCreateExam}>
              + Buat Ujian Baru
            </button>
          )}
        </div>
      </div>

      {msg && <div className="alert alert-ok">{msg}</div>}
      {errMsg && <div className="alert alert-error">{errMsg}</div>}

      {!activeExam ? (
        <div className="panel-card">
          <div className="table-scroll">
            <table className="data-table">
              <thead>
                <tr>
                  <th>Judul Ujian</th>
                  <th>Durasi</th>
                  <th>Jendela Waktu</th>
                  <th>Token</th>
                  <th>Jumlah Soal</th>
                  <th>Aksi</th>
                </tr>
              </thead>
              <tbody>
                {exams.length === 0 ? (
                  <tr>
                    <td colSpan={6} style={{ textAlign: 'center', padding: 28, color: 'var(--ink-muted)' }}>
                      Belum ada ujian. Klik <strong>+ Buat Ujian Baru</strong> untuk memulai.
                    </td>
                  </tr>
                ) : (
                  exams.map((ex) => (
                    <tr key={ex.id}>
                      <td style={{ fontWeight: 700 }}>{ex.judul}</td>
                      <td>{ex.durasi_menit} mnt</td>
                      <td style={{ fontSize: '0.84rem', color: 'var(--ink-secondary)' }}>
                        {formatExamWindow(ex.mulai, ex.selesai)}
                      </td>
                      <td>
                        {ex.token ? (
                          <span style={{ fontFamily: 'var(--font-mono)', fontWeight: 700, marginRight: 6 }}>
                            {ex.token}
                          </span>
                        ) : null}
                        <span className={`badge ${ex.token_active ? 'badge-ok' : ''}`}>
                          {ex.token_active ? 'Pintu Buka' : 'Pintu Tutup'}
                        </span>
                      </td>
                      <td>
                        <strong>{ex.question_count}</strong>{' '}
                        <span style={{ fontSize: '0.82rem', color: 'var(--ink-muted)' }}>
                          ({ex.question_count - ex.essay_count} PG, {ex.essay_count} Esai)
                        </span>
                      </td>
                      <td>
                        <div className="toolbar-row" style={{ gap: 6 }}>
                          <button
                            type="button"
                            className="btn btn-primary btn-sm"
                            onClick={() => setActiveExam(ex)}
                          >
                            Bank Soal
                          </button>
                          <button
                            type="button"
                            className="btn btn-secondary btn-sm"
                            onClick={() => openEditExam(ex)}
                          >
                            Edit
                          </button>
                          {isAdmin && (
                            <button
                              type="button"
                              className="btn btn-danger-outline btn-sm"
                              onClick={() => void handleDeleteExam(ex)}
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
      ) : (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
          {loadingQ ? (
            <div className="panel-card">Memuat daftar soal...</div>
          ) : questions.length === 0 ? (
            <div className="panel-card">
              <div className="alert alert-info">
                <span>Belum ada soal pada ujian ini. Klik <strong>+ Tambah Soal</strong> di kanan atas.</span>
              </div>
            </div>
          ) : (
            questions.map((q, idx) => (
              <article key={q.id} className="panel-card" style={{ gap: 10 }}>
                <div className="toolbar-row" style={{ justifyContent: 'space-between' }}>
                  <div className="toolbar-row" style={{ gap: 8 }}>
                    <strong>Soal #{idx + 1}</strong>
                    <span className="badge badge-accent">
                      {q.tipe === 'esai' ? 'Esai' : 'Pilihan Ganda'}
                    </span>
                    <span className="badge">{q.poin} poin</span>
                    {q.group_id && <span className="badge badge-warn">Wacana: {q.group_id}</span>}
                    {q.tipe !== 'esai' && (
                      <span className="badge badge-ok">Kunci: {q.kunci}</span>
                    )}
                  </div>
                  <div className="toolbar-row" style={{ gap: 6 }}>
                    <button type="button" className="btn btn-secondary btn-sm" onClick={() => openEditQuestion(q)}>
                      Edit
                    </button>
                    <button
                      type="button"
                      className="btn btn-danger-outline btn-sm"
                      onClick={() => void handleDeleteQuestion(q)}
                    >
                      Hapus
                    </button>
                  </div>
                </div>

                {q.media && (
                  <img
                    src={`/media/${q.media}`}
                    alt="Media soal"
                    style={{ maxHeight: 160, maxWidth: '100%', objectFit: 'contain', alignSelf: 'flex-start', borderRadius: 8, border: '1px solid var(--border)' }}
                  />
                )}

                <MathContent html={q.isi} />

                {q.tipe !== 'esai' && Array.isArray(q.opsi) && (
                  <div style={{ display: 'grid', gap: 6, marginTop: 4 }}>
                    {q.opsi.map((o) => (
                      <div
                        key={o.kode}
                        style={{
                          display: 'flex',
                          gap: 8,
                          padding: '6px 10px',
                          borderRadius: 8,
                          background: o.kode === q.kunci ? 'var(--ok-soft)' : 'var(--bg-canvas)',
                          border: `1px solid ${o.kode === q.kunci ? 'var(--ok-border)' : 'var(--border)'}`,
                        }}
                      >
                        <strong>{o.kode}.</strong>
                        <MathContent html={o.teks} />
                      </div>
                    ))}
                  </div>
                )}

                {q.tipe === 'esai' && q.kunci && (
                  <div className="preview-box" style={{ fontSize: '0.86rem' }}>
                    <strong>Rubrik Penilaian Guru:</strong> {q.kunci}
                  </div>
                )}
              </article>
            ))
          )}
        </div>
      )}

      {/* Exam Create/Edit Modal */}
      {examModalOpen && (
        <div className="overlay-backdrop is-centered" onClick={() => !savingExam && setExamModalOpen(false)}>
          <div className="modal-card" style={{ maxWidth: 560 }} onClick={(e) => e.stopPropagation()}>
            <div className="drawer-header">
              <h3>{editingExam ? 'Edit Pengaturan Ujian' : 'Buat Ujian Baru'}</h3>
              <button type="button" className="btn btn-ghost btn-sm" onClick={() => setExamModalOpen(false)}>
                Tutup
              </button>
            </div>
            <form onSubmit={handleSaveExam} style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
              <div className="field">
                <label>Judul Ujian</label>
                <input
                  className="input"
                  value={exJudul}
                  onChange={(e) => setExJudul(e.target.value)}
                  placeholder="Contoh: PAS Matematika Kelas IX"
                  required
                />
              </div>

              <div className="form-grid-2">
                <div className="field">
                  <label>Durasi (Menit)</label>
                  <input
                    className="input"
                    type="number"
                    min={5}
                    max={300}
                    value={exDurasi}
                    onChange={(e) => setExDurasi(Number(e.target.value))}
                    required
                  />
                </div>
                {isAdmin && (
                  <div className="field">
                    <label>Token Ujian (kosong = acak otomatis)</label>
                    <input
                      className="input input-code"
                      value={exToken}
                      onChange={(e) => setExToken(e.target.value.toUpperCase())}
                      placeholder="Otomatis 6 huruf"
                      maxLength={12}
                    />
                  </div>
                )}
              </div>

              <div className="form-grid-2">
                <div className="field">
                  <label>Jendela Dibuka</label>
                  <input
                    className="input"
                    type="datetime-local"
                    value={exMulai}
                    onChange={(e) => setExMulai(e.target.value)}
                    required
                  />
                </div>
                <div className="field">
                  <label>Jendela Ditutup</label>
                  <input
                    className="input"
                    type="datetime-local"
                    value={exSelesai}
                    onChange={(e) => setExSelesai(e.target.value)}
                    required
                  />
                </div>
              </div>

              {isAdmin && (
                <label style={{ display: 'flex', alignItems: 'center', gap: 8, fontSize: '0.9rem', fontWeight: 600 }}>
                  <input
                    type="checkbox"
                    checked={exTokenActive}
                    onChange={(e) => setExTokenActive(e.target.checked)}
                  />
                  Langsung buka pintu token (santri bisa segera login)
                </label>
              )}

              <div className="field">
                <label>Aturan &amp; Petunjuk Ujian (boleh HTML sederhana)</label>
                <textarea
                  className="textarea-input"
                  value={exAturan}
                  onChange={(e) => setExAturan(e.target.value)}
                />
              </div>

              <div className="modal-actions">
                <button type="button" className="btn btn-secondary" onClick={() => setExamModalOpen(false)}>
                  Batal
                </button>
                <button type="submit" className="btn btn-primary" disabled={savingExam}>
                  {savingExam ? 'Menyimpan...' : 'Simpan Ujian'}
                </button>
              </div>
            </form>
          </div>
        </div>
      )}

      {/* Question Create/Edit Modal */}
      {qModalOpen && (
        <div className="overlay-backdrop is-centered" onClick={() => !savingQ && setQModalOpen(false)}>
          <div className="modal-card" style={{ maxWidth: 680 }} onClick={(e) => e.stopPropagation()}>
            <div className="drawer-header">
              <h3>{editingQ ? 'Edit Soal' : 'Tambah Soal Baru'}</h3>
              <button type="button" className="btn btn-ghost btn-sm" onClick={() => setQModalOpen(false)}>
                Tutup
              </button>
            </div>
            <form onSubmit={handleSaveQuestion} style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
              <div className="form-grid-2">
                <div className="field">
                  <label>Tipe Soal</label>
                  <select
                    className="select-input"
                    value={qTipe}
                    onChange={(e) => setQTipe(e.target.value === 'esai' ? 'esai' : 'pilihan_ganda')}
                  >
                    <option value="pilihan_ganda">Pilihan Ganda</option>
                    <option value="esai">Esai (Koreksi Guru)</option>
                  </select>
                </div>
                <div className="form-grid-2">
                  <div className="field">
                    <label>Poin</label>
                    <input
                      className="input"
                      type="number"
                      step="0.5"
                      min="0.5"
                      value={qPoin}
                      onChange={(e) => setQPoin(Number(e.target.value))}
                      required
                    />
                  </div>
                  <div className="field">
                    <label>Blok Wacana (opsional)</label>
                    <input
                      className="input"
                      value={qGroup}
                      onChange={(e) => setQGroup(e.target.value)}
                      placeholder="mis. wacana-1"
                    />
                  </div>
                </div>
              </div>

              <div className="field">
                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: 6 }}>
                  <label>Isi Soal (mendukung HTML &amp; rumus TeX `\( ... \)`)</label>
                  <div className="toolbar-row" style={{ gap: 4 }}>
                    <button
                      type="button"
                      className="btn btn-secondary btn-sm"
                      onClick={() => setQIsi((p) => `${p} \\(x^2 + y^2\\)`)}
                    >
                      + Rumus TeX
                    </button>
                    <label className="btn btn-secondary btn-sm" style={{ cursor: 'pointer' }}>
                      {uploadingMedia ? 'Mengunggah...' : '+ Sisip Gambar'}
                      <input
                        type="file"
                        accept=".webp,.png,.jpg,.jpeg,.gif"
                        style={{ display: 'none' }}
                        onChange={(e) => void handleUploadImage(e, 'isi')}
                      />
                    </label>
                  </div>
                </div>
                <textarea
                  className="textarea-input"
                  value={qIsi}
                  onChange={(e) => setQIsi(e.target.value)}
                  required
                />
                {qIsi.trim() && (
                  <div className="preview-box">
                    <div style={{ fontSize: '0.75rem', fontWeight: 700, color: 'var(--ink-muted)', marginBottom: 4 }}>
                      PRATINJAU TAMPILAN MURID:
                    </div>
                    <MathContent html={qIsi} />
                  </div>
                )}
              </div>

              <div className="field">
                <label>Gambar Utama Soal (opsional)</label>
                <div className="toolbar-row">
                  <input
                    className="input"
                    style={{ flex: 1, minHeight: 40 }}
                    value={qMedia}
                    onChange={(e) => setQMedia(e.target.value)}
                    placeholder="Nama berkas di /media/ atau unggah"
                  />
                  <label className="btn btn-secondary btn-sm" style={{ cursor: 'pointer' }}>
                    Unggah Gambar
                    <input
                      type="file"
                      accept=".webp,.png,.jpg,.jpeg,.gif"
                      style={{ display: 'none' }}
                      onChange={(e) => void handleUploadImage(e, 'media')}
                    />
                  </label>
                </div>
              </div>

              {qTipe === 'pilihan_ganda' ? (
                <>
                  <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
                    <label style={{ fontWeight: 700, fontSize: '0.88rem' }}>
                      Pilihan Jawaban (minimal 2 terisi)
                    </label>
                    {qOpsi.map((o, idx) => (
                      <div key={o.kode} style={{ display: 'flex', gap: 8, alignItems: 'center' }}>
                        <strong style={{ width: 22 }}>{o.kode}.</strong>
                        <input
                          className="input"
                          style={{ minHeight: 40, flex: 1 }}
                          value={o.teks}
                          placeholder={`Teks pilihan ${o.kode} (boleh HTML/TeX)`}
                          onChange={(e) =>
                            setQOpsi((prev) =>
                              prev.map((item, i) => (i === idx ? { ...item, teks: e.target.value } : item)),
                            )
                          }
                        />
                        <label className="btn btn-secondary btn-sm" title="Sisipkan gambar ke pilihan" style={{ cursor: 'pointer' }}>
                          Img
                          <input
                            type="file"
                            accept=".webp,.png,.jpg,.jpeg,.gif"
                            style={{ display: 'none' }}
                            onChange={(e) => void handleUploadImage(e, idx)}
                          />
                        </label>
                      </div>
                    ))}
                  </div>
                  <div className="field">
                    <label>Kunci Jawaban Benar</label>
                    <select className="select-input" value={qKunci} onChange={(e) => setQKunci(e.target.value)}>
                      {['A', 'B', 'C', 'D', 'E'].map((k) => (
                        <option key={k} value={k}>
                          Pilihan {k}
                        </option>
                      ))}
                    </select>
                  </div>
                </>
              ) : (
                <div className="field">
                  <label>Rubrik / Kunci Penilaian Guru (tidak pernah dikirim ke murid)</label>
                  <textarea
                    className="textarea-input"
                    value={qKunci}
                    onChange={(e) => setQKunci(e.target.value)}
                    placeholder="Poin-poin penting yang harus ada pada jawaban santri..."
                  />
                </div>
              )}

              <div className="modal-actions">
                <button type="button" className="btn btn-secondary" onClick={() => setQModalOpen(false)}>
                  Batal
                </button>
                <button type="submit" className="btn btn-primary" disabled={savingQ}>
                  {savingQ ? 'Menyimpan...' : 'Simpan Soal'}
                </button>
              </div>
            </form>
          </div>
        </div>
      )}
    </>
  );
}
