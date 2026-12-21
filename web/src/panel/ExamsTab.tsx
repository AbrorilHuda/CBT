import { useCallback, useEffect, useState, type ChangeEvent, type FormEvent } from 'react';
import { MathContent } from '../components/MathContent';
import { formatExamWindow } from '../lib/format';
import type { AntiCheatConfig, ExamShift } from '../types';
import { panelApi, type PanelExam, type PanelQuestion } from './panelApi';
import { RichTextEditor } from './RichTextEditor';

const DEFAULT_ANTICHEAT: AntiCheatConfig = {
  enabled: true,
  require_fullscreen: true,
  sound_alert: true,
  grace_seconds: 3,
  max_violations: 3,
};

interface ExamsTabProps {
  exams: PanelExam[];
  isAdmin: boolean;
  onRefreshExams: () => Promise<void>;
}

interface OptionDraft {
  kode: string;
  teks: string; // clean readable text (no HTML tags!)
  imageUrl: string; // optional /media/... image attached to this option
}

interface ShiftDraft {
  sesi: number;
  label: string;
  mulai: string;
  selesai: string;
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

/**
 * Splits a stored option HTML string into clean plain text + optional inline /media/... image URL,
 * so non-IT teachers never have to look at <p> or <img> tags when editing options.
 */
function parseOptionForEditor(kode: string, rawHtml: string): OptionDraft {
  if (!rawHtml) return { kode, teks: '', imageUrl: '' };
  const doc = new DOMParser().parseFromString(rawHtml, 'text/html');
  const img = doc.querySelector('img');
  let imageUrl = '';
  if (img) {
    const src = img.getAttribute('src') || '';
    if (src.startsWith('/media/')) imageUrl = src;
    img.remove();
  }
  const plain = (doc.body.textContent || '').trim();
  return { kode, teks: plain, imageUrl };
}

function serializeOptionToHTML(draft: OptionDraft): string {
  const escapedText = draft.teks
    .trim()
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;');
  const parts: string[] = [];
  if (escapedText) parts.push(`<p>${escapedText}</p>`);
  if (draft.imageUrl) {
    parts.push(`<p><img src="${draft.imageUrl}" alt="Pilihan ${draft.kode}"></p>`);
  }
  return parts.join('');
}

const EMPTY_OPTIONS = (): OptionDraft[] =>
  ['A', 'B', 'C', 'D', 'E'].map((kode) => ({ kode, teks: '', imageUrl: '' }));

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
  const [exAntiCheat, setExAntiCheat] = useState<AntiCheatConfig>(DEFAULT_ANTICHEAT);
  const [exShiftsEnabled, setExShiftsEnabled] = useState(false);
  const [exShifts, setExShifts] = useState<ShiftDraft[]>([]);
  const [savingExam, setSavingExam] = useState(false);

  // Question form modal (zero-HTML visual UX!)
  const [qModalOpen, setQModalOpen] = useState(false);
  const [editingQ, setEditingQ] = useState<PanelQuestion | null>(null);
  const [qTipe, setQTipe] = useState<'pilihan_ganda' | 'esai'>('pilihan_ganda');
  const [qIsi, setQIsi] = useState('');
  const [qOpsi, setQOpsi] = useState<OptionDraft[]>(EMPTY_OPTIONS);
  const [qKunci, setQKunci] = useState('A');
  const [qPoin, setQPoin] = useState(2.5);
  const [qGroup, setQGroup] = useState('');
  const [qMedia, setQMedia] = useState('');
  const [showAdvancedGroup, setShowAdvancedGroup] = useState(false);
  const [uploadingMedia, setUploadingMedia] = useState('');
  const [savingQ, setSavingQ] = useState(false);
  const [qFormErr, setQFormErr] = useState('');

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
    setExAntiCheat({ ...DEFAULT_ANTICHEAT });
    setExShiftsEnabled(false);
    setExShifts([]);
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
    setExAntiCheat(ex.anti_cheat ? { ...ex.anti_cheat } : { ...DEFAULT_ANTICHEAT });
    const existingShifts = ex.shifts || [];
    setExShiftsEnabled(existingShifts.length > 0);
    setExShifts(
      existingShifts.map((sh) => ({
        sesi: sh.sesi,
        label: sh.label || '',
        mulai: toDatetimeLocalValue(sh.mulai),
        selesai: toDatetimeLocalValue(sh.selesai),
      })),
    );
    setExamModalOpen(true);
  };

  const generateShiftPreset = (count: number) => {
    const now = Math.floor(Date.now() / 1000);
    const baseStart = fromDatetimeLocalValue(exMulai, now);
    const durSec = Math.max(30, Number(exDurasi) || 90) * 60;
    const gapSec = 30 * 60; // 30 min gap between shifts
    const presets: ShiftDraft[] = [];
    for (let i = 0; i < count; i++) {
      const sStart = baseStart + i * (durSec + gapSec);
      const sEnd = sStart + durSec;
      presets.push({
        sesi: i + 1,
        label: i === 0 ? 'Gelombang 1' : i === 1 ? 'Gelombang 2' : `Gelombang ${i + 1}`,
        mulai: toDatetimeLocalValue(sStart),
        selesai: toDatetimeLocalValue(sEnd),
      });
    }
    setExShiftsEnabled(true);
    setExShifts(presets);
  };

  const addShiftRow = () => {
    const now = Math.floor(Date.now() / 1000);
    const durSec = Math.max(30, Number(exDurasi) || 90) * 60;
    const nextNum = exShifts.length > 0 ? Math.max(...exShifts.map((s) => s.sesi)) + 1 : 1;
    const prevEnd =
      exShifts.length > 0
        ? fromDatetimeLocalValue(exShifts[exShifts.length - 1].selesai, now)
        : fromDatetimeLocalValue(exMulai, now);
    const start = exShifts.length > 0 ? prevEnd + 1800 : prevEnd;
    setExShifts((prev) => [
      ...prev,
      {
        sesi: nextNum,
        label: '',
        mulai: toDatetimeLocalValue(start),
        selesai: toDatetimeLocalValue(start + durSec),
      },
    ]);
  };

  const handleSaveExam = async (e: FormEvent) => {
    e.preventDefault();
    setSavingExam(true);
    setErrMsg('');
    setMsg('');
    const now = Math.floor(Date.now() / 1000);
    const parsedShifts: ExamShift[] = exShiftsEnabled
      ? exShifts
          .map((sh) => ({
            sesi: Number(sh.sesi) || 0,
            label: sh.label.trim(),
            mulai: fromDatetimeLocalValue(sh.mulai, now),
            selesai: fromDatetimeLocalValue(sh.selesai, now + 3600),
          }))
          .filter((sh) => sh.sesi > 0 && sh.selesai > sh.mulai)
      : [];
    const payload = {
      judul: exJudul.trim(),
      durasi_menit: Number(exDurasi) || 60,
      mulai: fromDatetimeLocalValue(exMulai, now),
      selesai: fromDatetimeLocalValue(exSelesai, now + 86400),
      token: exToken.trim().toUpperCase(),
      token_active: exTokenActive,
      aturan: exAturan,
      anti_cheat: exAntiCheat,
      shifts: parsedShifts,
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
      if (
        m.includes('sesi') &&
        window.confirm(
          `${m}\n\nYakin ingin tetap menghapus paksa termasuk semua sesi & jawaban peserta?`,
        )
      ) {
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
    setQIsi('');
    setQOpsi(EMPTY_OPTIONS());
    setQKunci('A');
    setQPoin(2.5);
    setQGroup('');
    setQMedia('');
    setShowAdvancedGroup(false);
    setQFormErr('');
    setQModalOpen(true);
  };

  const openEditQuestion = (q: PanelQuestion) => {
    setEditingQ(q);
    setQTipe(q.tipe === 'esai' ? 'esai' : 'pilihan_ganda');
    setQIsi(q.isi);
    const byCode = new Map((Array.isArray(q.opsi) ? q.opsi : []).map((o) => [o.kode.toUpperCase(), o.teks]));
    setQOpsi(
      ['A', 'B', 'C', 'D', 'E'].map((kode) => parseOptionForEditor(kode, byCode.get(kode) || '')),
    );
    setQKunci(q.kunci || (q.tipe === 'esai' ? '' : 'A'));
    setQPoin(q.poin || 1);
    setQGroup(q.group_id || '');
    setQMedia(q.media || '');
    setShowAdvancedGroup(Boolean(q.group_id));
    setQFormErr('');
    setQModalOpen(true);
  };

  const handleUploadImage = async (
    e: ChangeEvent<HTMLInputElement>,
    target: 'media' | number,
  ) => {
    const file = e.target.files?.[0];
    e.target.value = '';
    if (!file) return;
    setUploadingMedia(String(target));
    setQFormErr('');
    try {
      const uploaded = await panelApi.uploadMedia(file);
      if (target === 'media') {
        setQMedia(uploaded.name);
      } else {
        setQOpsi((prev) =>
          prev.map((o, idx) => (idx === target ? { ...o, imageUrl: uploaded.url } : o)),
        );
      }
    } catch (err) {
      setQFormErr(err instanceof Error ? err.message : 'Gagal mengunggah gambar');
    } finally {
      setUploadingMedia('');
    }
  };

  const handleSaveQuestion = async (e: FormEvent) => {
    e.preventDefault();
    if (!activeExam) return;
    setQFormErr('');

    const plainCheck = new DOMParser()
      .parseFromString(qIsi, 'text/html')
      .body.textContent?.trim();
    if (!plainCheck && !qIsi.includes('<img')) {
      setQFormErr('Silakan ketik pertanyaan soal terlebih dahulu.');
      return;
    }

    const serializedOpts =
      qTipe === 'pilihan_ganda'
        ? qOpsi
            .filter((o) => o.teks.trim().length > 0 || o.imageUrl !== '')
            .map((o) => ({ kode: o.kode, teks: serializeOptionToHTML(o) }))
        : [];

    if (qTipe === 'pilihan_ganda') {
      if (serializedOpts.length < 2) {
        setQFormErr('Isi minimal 2 pilihan jawaban (misal A dan B).');
        return;
      }
      if (!serializedOpts.some((o) => o.kode === qKunci)) {
        setQFormErr(`Pilihan ${qKunci} masih kosong. Pilih kunci jawaban dari opsi yang sudah terisi.`);
        return;
      }
    }

    setSavingQ(true);
    setErrMsg('');
    setMsg('');

    const payload = {
      tipe: qTipe,
      isi: qIsi.includes('<') ? qIsi : `<p>${qIsi}</p>`,
      opsi: serializedOpts,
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
      setQFormErr(err instanceof Error ? err.message : 'Gagal menyimpan soal');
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
              ? 'Tambahkan soal pilihan ganda atau esai dengan mudah — cukup ketik seperti di Word.'
              : 'Buat jadwal ujian, atur durasi & petunjuk, lalu isi bank soalnya.'}
          </p>
        </div>
        <div className="toolbar-row">
          {activeExam ? (
            <>
              <button
                type="button"
                className="btn btn-secondary btn-sm"
                onClick={() => setActiveExam(null)}
              >
                ← Daftar Ujian
              </button>
              <button type="button" className="btn btn-primary btn-sm" onClick={openCreateQuestion}>
                + Tambah Soal Baru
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
                  <th>Status Pintu</th>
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
                        <div>{formatExamWindow(ex.mulai, ex.selesai)}</div>
                        {ex.shifts && ex.shifts.length > 0 && (
                          <span
                            className="badge badge-accent"
                            style={{ marginTop: 4, fontSize: '0.72rem' }}
                          >
                            {ex.shifts.length} Sesi Fleksibel
                          </span>
                        )}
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
                            Kelola Soal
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
                <span>
                  Belum ada soal pada ujian ini. Klik tombol <strong>+ Tambah Soal Baru</strong> di kanan atas.
                </span>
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
                    {q.tipe !== 'esai' && <span className="badge badge-ok">Kunci: {q.kunci}</span>}
                  </div>
                  <div className="toolbar-row" style={{ gap: 6 }}>
                    <button
                      type="button"
                      className="btn btn-secondary btn-sm"
                      onClick={() => openEditQuestion(q)}
                    >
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
                    style={{
                      maxHeight: 160,
                      maxWidth: '100%',
                      objectFit: 'contain',
                      alignSelf: 'flex-start',
                      borderRadius: 8,
                      border: '1px solid var(--border)',
                    }}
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
        <div
          className="overlay-backdrop is-centered"
          onClick={() => !savingExam && setExamModalOpen(false)}
        >
          <div className="modal-card" style={{ maxWidth: 580 }} onClick={(e) => e.stopPropagation()}>
            <div className="drawer-header">
              <h3>{editingExam ? 'Edit Pengaturan Ujian' : 'Buat Ujian Baru'}</h3>
              <button
                type="button"
                className="btn btn-ghost btn-sm"
                onClick={() => setExamModalOpen(false)}
              >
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
                  placeholder="Contoh: PAS Fiqih Kelas IX"
                  required
                />
              </div>

              <div className="form-grid-2">
                <div className="field">
                  <label>Durasi Pengerjaan (Menit)</label>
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
                    <label>Token Ujian (kosong = otomatis)</label>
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
                  <label>Jadwal Dibuka</label>
                  <input
                    className="input"
                    type="datetime-local"
                    value={exMulai}
                    onChange={(e) => setExMulai(e.target.value)}
                    required
                  />
                </div>
                <div className="field">
                  <label>Jadwal Ditutup</label>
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
                <label>Aturan &amp; Petunjuk untuk Santri</label>
                <RichTextEditor
                  value={exAturan}
                  onChange={setExAturan}
                  placeholder="Tulis petunjuk ujian di sini..."
                  minHeight={95}
                  allowImages={false}
                  allowMath={false}
                  allowTable={false}
                />
              </div>

              <div className="preview-box" style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
                <div className="toolbar-row" style={{ justifyContent: 'space-between' }}>
                  <strong style={{ fontSize: '0.88rem' }}>
                    Pembagian Sesi / Gelombang (Opsional — Waktu Fleksibel)
                  </strong>
                  <label style={{ display: 'inline-flex', alignItems: 'center', gap: 6, fontSize: '0.84rem', fontWeight: 600 }}>
                    <input
                      type="checkbox"
                      checked={exShiftsEnabled}
                      onChange={(e) => {
                        const checked = e.target.checked;
                        setExShiftsEnabled(checked);
                        if (checked && exShifts.length === 0) {
                          generateShiftPreset(2);
                        }
                      }}
                    />
                    Aktifkan
                  </label>
                </div>

                {!exShiftsEnabled ? (
                  <p style={{ margin: 0, fontSize: '0.8rem', color: 'var(--ink-muted)' }}>
                    Jika nonaktif, semua santri mengikuti Jadwal Dibuka – Ditutup di atas. Aktifkan bila ingin membagi jam masuk berbeda untuk Sesi 1, Sesi 2, dst (bisa diubah kapan saja).
                  </p>
                ) : (
                  <>
                    <div className="toolbar-row" style={{ gap: 6 }}>
                      <button
                        type="button"
                        className="btn btn-secondary btn-sm"
                        onClick={() => generateShiftPreset(2)}
                      >
                        Preset 2 Sesi
                      </button>
                      <button
                        type="button"
                        className="btn btn-secondary btn-sm"
                        onClick={() => generateShiftPreset(3)}
                      >
                        Preset 3 Sesi
                      </button>
                      <button
                        type="button"
                        className="btn btn-secondary btn-sm"
                        onClick={addShiftRow}
                      >
                        + Tambah Sesi
                      </button>
                    </div>

                    <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
                      {exShifts.map((sh, idx) => (
                        <div
                          key={idx}
                          style={{
                            border: '1px solid var(--border)',
                            borderRadius: 8,
                            padding: 10,
                            background: 'var(--bg-sheet)',
                            display: 'flex',
                            flexDirection: 'column',
                            gap: 8,
                          }}
                        >
                          <div className="toolbar-row" style={{ justifyContent: 'space-between', gap: 8 }}>
                            <div className="toolbar-row" style={{ gap: 8, flex: 1 }}>
                              <strong style={{ fontSize: '0.84rem', whiteSpace: 'nowrap' }}>
                                Sesi
                              </strong>
                              <input
                                className="input"
                                type="number"
                                min={1}
                                max={20}
                                style={{ width: 64, minHeight: 34, padding: '4px 8px' }}
                                value={sh.sesi}
                                onChange={(e) =>
                                  setExShifts((prev) =>
                                    prev.map((item, i) =>
                                      i === idx ? { ...item, sesi: Number(e.target.value) || 1 } : item,
                                    ),
                                  )
                                }
                              />
                              <input
                                className="input"
                                style={{ flex: 1, minWidth: 120, minHeight: 34, padding: '4px 8px', fontSize: '0.84rem' }}
                                placeholder="Label opsional (mis. Pagi / Siang)"
                                value={sh.label}
                                onChange={(e) =>
                                  setExShifts((prev) =>
                                    prev.map((item, i) =>
                                      i === idx ? { ...item, label: e.target.value } : item,
                                    ),
                                  )
                                }
                              />
                            </div>
                            <button
                              type="button"
                              className="btn btn-ghost btn-sm"
                              onClick={() =>
                                setExShifts((prev) => prev.filter((_, i) => i !== idx))
                              }
                            >
                              Hapus
                            </button>
                          </div>
                          <div className="form-grid-2" style={{ gap: 8 }}>
                            <div className="field">
                              <label style={{ fontSize: '0.76rem' }}>Mulai Sesi {sh.sesi}</label>
                              <input
                                className="input"
                                style={{ minHeight: 34, fontSize: '0.84rem' }}
                                type="datetime-local"
                                value={sh.mulai}
                                onChange={(e) =>
                                  setExShifts((prev) =>
                                    prev.map((item, i) =>
                                      i === idx ? { ...item, mulai: e.target.value } : item,
                                    ),
                                  )
                                }
                                required
                              />
                            </div>
                            <div className="field">
                              <label style={{ fontSize: '0.76rem' }}>Selesai Sesi {sh.sesi}</label>
                              <input
                                className="input"
                                style={{ minHeight: 34, fontSize: '0.84rem' }}
                                type="datetime-local"
                                value={sh.selesai}
                                onChange={(e) =>
                                  setExShifts((prev) =>
                                    prev.map((item, i) =>
                                      i === idx ? { ...item, selesai: e.target.value } : item,
                                    ),
                                  )
                                }
                                required
                              />
                            </div>
                          </div>
                        </div>
                      ))}
                    </div>

                    <p style={{ margin: 0, fontSize: '0.78rem', color: 'var(--ink-muted)' }}>
                      Jam tiap sesi fleksibel dan dapat diubah kapan saja. Santri Sesi 2 otomatis ditolak saat jam Sesi 1; santri berstatus <strong>Bebas</strong> tetap mengikuti jadwal utama ujian.
                    </p>
                  </>
                )}
              </div>

              <div className="preview-box" style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
                <strong style={{ fontSize: '0.88rem' }}>Pengawasan &amp; Anti-Curang</strong>
                <label style={{ display: 'flex', alignItems: 'center', gap: 8, fontSize: '0.88rem' }}>
                  <input
                    type="checkbox"
                    checked={exAntiCheat.enabled}
                    onChange={(e) => setExAntiCheat((p) => ({ ...p, enabled: e.target.checked }))}
                  />
                  Deteksi pindah tab/aplikasi &amp; blokir copy-paste soal
                </label>

                {exAntiCheat.enabled && (
                  <>
                    <label style={{ display: 'flex', alignItems: 'center', gap: 8, fontSize: '0.88rem' }}>
                      <input
                        type="checkbox"
                        checked={exAntiCheat.require_fullscreen}
                        onChange={(e) =>
                          setExAntiCheat((p) => ({ ...p, require_fullscreen: e.target.checked }))
                        }
                      />
                      Wajib Layar Penuh (Fullscreen di Laptop &amp; Android)
                    </label>
                    <label style={{ display: 'flex', alignItems: 'center', gap: 8, fontSize: '0.88rem' }}>
                      <input
                        type="checkbox"
                        checked={exAntiCheat.sound_alert}
                        onChange={(e) =>
                          setExAntiCheat((p) => ({ ...p, sound_alert: e.target.checked }))
                        }
                      />
                      Bunyikan suara peringatan di HP/laptop santri saat keluar layar
                    </label>
                    <div className="form-grid-2">
                      <div className="field">
                        <label>Toleransi keluar sebentar (detik)</label>
                        <input
                          className="input"
                          style={{ minHeight: 38 }}
                          type="number"
                          min={1}
                          max={30}
                          value={exAntiCheat.grace_seconds}
                          onChange={(e) =>
                            setExAntiCheat((p) => ({
                              ...p,
                              grace_seconds: Math.max(1, Number(e.target.value) || 3),
                            }))
                          }
                        />
                      </div>
                      <div className="field">
                        <label>Kunci layar otomatis setelah (0 = hanya peringatan)</label>
                        <input
                          className="input"
                          style={{ minHeight: 38 }}
                          type="number"
                          min={0}
                          max={20}
                          value={exAntiCheat.max_violations}
                          onChange={(e) =>
                            setExAntiCheat((p) => ({
                              ...p,
                              max_violations: Math.max(0, Number(e.target.value) || 0),
                            }))
                          }
                        />
                      </div>
                    </div>
                  </>
                )}
              </div>

              <div className="modal-actions">
                <button
                  type="button"
                  className="btn btn-secondary"
                  onClick={() => setExamModalOpen(false)}
                >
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

      {/* Friendly Zero-HTML Question Create/Edit Modal */}
      {qModalOpen && (
        <div
          className="overlay-backdrop is-centered"
          onClick={() => !savingQ && setQModalOpen(false)}
        >
          <div className="modal-card" style={{ maxWidth: 720 }} onClick={(e) => e.stopPropagation()}>
            <div className="drawer-header">
              <div>
                <h3 style={{ margin: 0 }}>{editingQ ? 'Edit Soal' : 'Tambah Soal Baru'}</h3>
                <span style={{ fontSize: '0.82rem', color: 'var(--ink-muted)' }}>
                  Ketik langsung seperti di Word — tidak perlu menulis kode apa pun.
                </span>
              </div>
              <button
                type="button"
                className="btn btn-ghost btn-sm"
                onClick={() => setQModalOpen(false)}
              >
                Tutup
              </button>
            </div>

            {qFormErr && (
              <div className="alert alert-error" role="alert">
                <span>{qFormErr}</span>
              </div>
            )}

            <form
              onSubmit={handleSaveQuestion}
              style={{ display: 'flex', flexDirection: 'column', gap: 16 }}
            >
              {/* Step 1: Tipe Soal & Bobot Nilai */}
              <div className="form-grid-2" style={{ alignItems: 'end' }}>
                <div className="field">
                  <label>1. Pilih Jenis Soal</label>
                  <div className="type-toggle-row">
                    <button
                      type="button"
                      className={`type-toggle-btn ${qTipe === 'pilihan_ganda' ? 'is-active' : ''}`}
                      onClick={() => {
                        setQTipe('pilihan_ganda');
                        if (!['A', 'B', 'C', 'D', 'E'].includes(qKunci)) setQKunci('A');
                      }}
                    >
                      Pilihan Ganda
                    </button>
                    <button
                      type="button"
                      className={`type-toggle-btn ${qTipe === 'esai' ? 'is-active' : ''}`}
                      onClick={() => setQTipe('esai')}
                    >
                      Esai / Uraian
                    </button>
                  </div>
                </div>

                <div className="field">
                  <label htmlFor="q-poin">Bobot Nilai (Poin)</label>
                  <input
                    id="q-poin"
                    className="input"
                    style={{ minHeight: 42 }}
                    type="number"
                    step="0.5"
                    min="0.5"
                    value={qPoin}
                    onChange={(e) => setQPoin(Number(e.target.value))}
                    required
                  />
                </div>
              </div>

              {/* Step 2: Pertanyaan Soal (Word-like editor) */}
              <div className="field">
                <label>2. Tulis Pertanyaan Soal</label>
                <RichTextEditor
                  value={qIsi}
                  onChange={setQIsi}
                  placeholder="Ketik pertanyaan di sini... (gunakan tombol di atas untuk huruf tebal, tabel, gambar, atau rumus)"
                  minHeight={130}
                />
              </div>

              {/* Optional Main Question Image (Visual Card — no file path typing!) */}
              <div className="media-upload-box">
                {qMedia ? (
                  <div className="media-preview-row">
                    <img
                      src={`/media/${qMedia}`}
                      alt="Gambar utama soal"
                      className="media-thumb-lg"
                    />
                    <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
                      <strong style={{ fontSize: '0.88rem' }}>Gambar Utama Soal Terpasang</strong>
                      <div className="toolbar-row" style={{ gap: 6 }}>
                        <label className="btn btn-secondary btn-sm" style={{ cursor: 'pointer' }}>
                          Ganti Gambar
                          <input
                            type="file"
                            accept=".webp,.png,.jpg,.jpeg,.gif"
                            style={{ display: 'none' }}
                            onChange={(e) => void handleUploadImage(e, 'media')}
                          />
                        </label>
                        <button
                          type="button"
                          className="btn btn-danger-outline btn-sm"
                          onClick={() => setQMedia('')}
                        >
                          Hapus Gambar
                        </button>
                      </div>
                    </div>
                  </div>
                ) : (
                  <div className="toolbar-row" style={{ justifyContent: 'space-between' }}>
                    <div>
                      <strong style={{ fontSize: '0.88rem' }}>Gambar Soal (Opsional)</strong>
                      <div style={{ fontSize: '0.8rem', color: 'var(--ink-muted)' }}>
                        Tambahkan gambar diagram/foto di atas soal (JPG, PNG, atau WebP, maks. 2 MB).
                      </div>
                    </div>
                    <label className="btn btn-secondary btn-sm" style={{ cursor: 'pointer' }}>
                      {uploadingMedia === 'media' ? 'Mengunggah...' : '+ Pilih Gambar'}
                      <input
                        type="file"
                        accept=".webp,.png,.jpg,.jpeg,.gif"
                        style={{ display: 'none' }}
                        onChange={(e) => void handleUploadImage(e, 'media')}
                      />
                    </label>
                  </div>
                )}
              </div>

              {/* Step 3: Pilihan Jawaban + Klik Kunci Langsung OR Rubrik Esai */}
              {qTipe === 'pilihan_ganda' ? (
                <div className="field">
                  <label>3. Isi Pilihan Jawaban &amp; Klik Huruf Jawaban yang Benar</label>
                  <span className="field-hint" style={{ marginBottom: 4 }}>
                    Klik lingkaran huruf <strong>A–E</strong> di sebelah kiri untuk menandai kunci jawaban benar (berwarna hijau). Pilihan D atau E boleh dikosongkan jika hanya memakai 3–4 opsi.
                  </span>

                  <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
                    {qOpsi.map((o, idx) => {
                      const isCorrect = qKunci === o.kode;
                      return (
                        <div
                          key={o.kode}
                          className={`option-editor-row ${isCorrect ? 'is-correct' : ''}`}
                        >
                          <button
                            type="button"
                            className={`key-pick-btn ${isCorrect ? 'is-correct' : ''}`}
                            title={`Tandai ${o.kode} sebagai jawaban benar`}
                            onClick={() => setQKunci(o.kode)}
                          >
                            {o.kode}
                          </button>

                          <div style={{ flex: 1, display: 'flex', flexDirection: 'column', gap: 6 }}>
                            <div style={{ display: 'flex', gap: 8, alignItems: 'center' }}>
                              <input
                                className="input"
                                style={{ minHeight: 42, flex: 1 }}
                                value={o.teks}
                                placeholder={`Ketik jawaban pilihan ${o.kode}...`}
                                onChange={(e) =>
                                  setQOpsi((prev) =>
                                    prev.map((item, i) =>
                                      i === idx ? { ...item, teks: e.target.value } : item,
                                    ),
                                  )
                                }
                              />
                              <label
                                className="btn btn-secondary btn-sm"
                                title="Tambahkan gambar ke pilihan ini"
                                style={{ cursor: 'pointer', flexShrink: 0 }}
                              >
                                {uploadingMedia === String(idx) ? '...' : '+ Foto'}
                                <input
                                  type="file"
                                  accept=".webp,.png,.jpg,.jpeg,.gif"
                                  style={{ display: 'none' }}
                                  onChange={(e) => void handleUploadImage(e, idx)}
                                />
                              </label>
                            </div>

                            {o.imageUrl && (
                              <div className="option-img-chip">
                                <img src={o.imageUrl} alt={`Gambar pilihan ${o.kode}`} />
                                <button
                                  type="button"
                                  className="btn btn-ghost btn-sm"
                                  onClick={() =>
                                    setQOpsi((prev) =>
                                      prev.map((item, i) =>
                                        i === idx ? { ...item, imageUrl: '' } : item,
                                      ),
                                    )
                                  }
                                >
                                  Hapus Foto
                                </button>
                              </div>
                            )}

                            {isCorrect && (
                              <span style={{ fontSize: '0.78rem', fontWeight: 700, color: 'var(--ok)' }}>
                                ✓ Ditandai sebagai Kunci Jawaban Benar
                              </span>
                            )}
                          </div>
                        </div>
                      );
                    })}
                  </div>
                </div>
              ) : (
                <div className="field">
                  <label>3. Panduan / Kunci Penilaian Guru (Opsional)</label>
                  <textarea
                    className="textarea-input"
                    value={qKunci}
                    onChange={(e) => setQKunci(e.target.value)}
                    placeholder="Tulis poin-poin jawaban yang diharapkan sebagai acuan saat mengoreksi esai (tidak pernah dilihat santri)..."
                  />
                </div>
              )}

              {/* Progressive Disclosure for Kelompok Wacana */}
              <div>
                <button
                  type="button"
                  className="btn btn-ghost btn-sm"
                  style={{ paddingLeft: 4 }}
                  onClick={() => setShowAdvancedGroup((v) => !v)}
                >
                  {showAdvancedGroup
                    ? '▾ Sembunyikan Pengelompokan Wacana'
                    : '▸ Soal ini bagian dari satu bacaan / wacana? (Opsional)'}
                </button>
                {showAdvancedGroup && (
                  <div className="field" style={{ marginTop: 8 }}>
                    <label>Nama Kelompok Bacaan / Wacana</label>
                    <input
                      className="input"
                      style={{ minHeight: 40 }}
                      value={qGroup}
                      onChange={(e) => setQGroup(e.target.value)}
                      placeholder="Contoh: Bacaan 1"
                    />
                    <span className="field-hint">
                      Beberapa soal dengan nama kelompok yang sama akan selalu tampil berurutan walau soal diacak.
                    </span>
                  </div>
                )}
              </div>

              <div className="modal-actions">
                <button
                  type="button"
                  className="btn btn-secondary"
                  onClick={() => setQModalOpen(false)}
                >
                  Batal
                </button>
                <button type="submit" className="btn btn-primary" disabled={savingQ}>
                  {savingQ ? 'Menyimpan...' : editingQ ? 'Simpan Perubahan' : 'Simpan Soal'}
                </button>
              </div>
            </form>
          </div>
        </div>
      )}
    </>
  );
}
