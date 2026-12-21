import { useCallback, useEffect, useState } from 'react';
import { MathContent } from '../components/MathContent';
import {
  panelApi,
  type EssayGradeRow,
  type ExamResultRow,
  type PanelExam,
} from './panelApi';

interface GradingTabProps {
  exams: PanelExam[];
  selectedExamId: number | null;
  onSelectExam: (id: number) => void;
  onRefreshAll: () => Promise<void>;
}

export function GradingTab({
  exams,
  selectedExamId,
  onSelectExam,
  onRefreshAll,
}: GradingTabProps) {
  const [subTab, setSubTab] = useState<'essays' | 'results'>('essays');
  const [onlyPending, setOnlyPending] = useState(true);
  const [essays, setEssays] = useState<EssayGradeRow[]>([]);
  const [results, setResults] = useState<ExamResultRow[]>([]);
  const [drafts, setDrafts] = useState<Record<string, { nilai: string; catatan: string }>>({});
  const [savingKey, setSavingKey] = useState('');
  const [loading, setLoading] = useState(false);
  const [msg, setMsg] = useState('');
  const [errMsg, setErrMsg] = useState('');

  const loadData = useCallback(async () => {
    if (!selectedExamId) return;
    setLoading(true);
    setErrMsg('');
    try {
      const [essRes, resRes] = await Promise.all([
        panelApi.listEssays(selectedExamId),
        panelApi.listResults(selectedExamId),
      ]);
      const list = essRes.essays || [];
      setEssays(list);
      setResults(resRes.results || []);
      setDrafts((prev) => {
        const next = { ...prev };
        for (const e of list) {
          const k = `${e.session_id}:${e.question_id}`;
          if (!next[k]) {
            next[k] = {
              nilai: e.nilai_manual !== null ? String(e.nilai_manual) : '',
              catatan: e.catatan_koreksi || '',
            };
          }
        }
        return next;
      });
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : 'Gagal memuat data koreksi');
    } finally {
      setLoading(false);
    }
  }, [selectedExamId]);

  useEffect(() => {
    void loadData();
  }, [loadData]);

  const handleSaveGrade = async (row: EssayGradeRow) => {
    const k = `${row.session_id}:${row.question_id}`;
    const d = drafts[k];
    const num = Number(d?.nilai);
    if (!Number.isFinite(num) || num < 0 || num > row.poin_maks) {
      setErrMsg(`Nilai untuk ${row.nama} harus antara 0 dan ${row.poin_maks}.`);
      return;
    }
    setSavingKey(k);
    setMsg('');
    setErrMsg('');
    try {
      const out = await panelApi.gradeEssay(row.session_id, row.question_id, num, d?.catatan || '');
      setMsg(
        `Nilai esai ${row.nama} (${row.nis}) disimpan: ${num}/${row.poin_maks}. Total skor sesi sekarang: ${out.session_skor.toFixed(1)} (${out.session_status}).`,
      );
      await Promise.all([loadData(), onRefreshAll()]);
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : 'Gagal menyimpan nilai esai');
    } finally {
      setSavingKey('');
    }
  };

  const pendingEssayCount = essays.filter((e) => e.koreksi_status !== 'selesai').length;
  const visibleEssays = onlyPending ? essays.filter((e) => e.koreksi_status !== 'selesai') : essays;

  return (
    <>
      <div className="panel-section-head">
        <div>
          <h1>Koreksi Esai &amp; Rekap Nilai</h1>
          <p className="panel-section-sub">
            Beri nilai jawaban esai (otomatis memperbarui skor total) dan unduh rekap nilai siap buka di Excel.
          </p>
        </div>
        <div className="subtab-bar">
          <button
            type="button"
            className={`subtab-btn ${subTab === 'essays' ? 'is-active' : ''}`}
            onClick={() => setSubTab('essays')}
          >
            Koreksi Esai ({pendingEssayCount} belum)
          </button>
          <button
            type="button"
            className={`subtab-btn ${subTab === 'results' ? 'is-active' : ''}`}
            onClick={() => setSubTab('results')}
          >
            Rekap Nilai ({results.length})
          </button>
        </div>
      </div>

      {exams.length === 0 ? (
        <div className="panel-card">
          <div className="alert alert-info">Belum ada ujian tersedia.</div>
        </div>
      ) : (
        <>
          <div className="panel-card" style={{ gap: 12 }}>
            <div className="toolbar-row" style={{ justifyContent: 'space-between' }}>
              <div className="toolbar-row">
                <label htmlFor="gr-exam" style={{ fontWeight: 700, fontSize: '0.9rem' }}>
                  Ujian:
                </label>
                <select
                  id="gr-exam"
                  className="select-input"
                  value={selectedExamId ?? ''}
                  onChange={(e) => onSelectExam(Number(e.target.value))}
                >
                  {exams.map((ex) => (
                    <option key={ex.id} value={ex.id}>
                      {ex.judul}
                    </option>
                  ))}
                </select>
              </div>

              <div className="toolbar-row">
                {subTab === 'essays' && (
                  <label style={{ display: 'inline-flex', alignItems: 'center', gap: 6, fontSize: '0.86rem', fontWeight: 600 }}>
                    <input
                      type="checkbox"
                      checked={onlyPending}
                      onChange={(e) => setOnlyPending(e.target.checked)}
                    />
                    Hanya yang belum dikoreksi
                  </label>
                )}
                {selectedExamId && (
                  <a
                    href={panelApi.resultsCsvUrl(selectedExamId)}
                    className="btn btn-primary btn-sm"
                    style={{ textDecoration: 'none' }}
                  >
                    Unduh Rekap Excel (.CSV)
                  </a>
                )}
              </div>
            </div>

            {msg && <div className="alert alert-ok">{msg}</div>}
            {errMsg && <div className="alert alert-error">{errMsg}</div>}
          </div>

          {loading ? (
            <div className="panel-card">Memuat data...</div>
          ) : subTab === 'essays' ? (
            visibleEssays.length === 0 ? (
              <div className="panel-card">
                <div className="alert alert-ok">
                  <span className="alert-title">Semua Esai Sudah Dikoreksi</span>
                  <span>
                    {essays.length === 0
                      ? 'Belum ada sesi terkumpul yang memuat soal esai pada ujian ini.'
                      : 'Seluruh jawaban esai peserta telah dinilai.'}
                  </span>
                </div>
              </div>
            ) : (
              <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
                {visibleEssays.map((row) => {
                  const k = `${row.session_id}:${row.question_id}`;
                  const d = drafts[k] || { nilai: '', catatan: '' };
                  return (
                    <article key={k} className="panel-card" style={{ gap: 12 }}>
                      <div className="toolbar-row" style={{ justifyContent: 'space-between' }}>
                        <div>
                          <strong>{row.nama}</strong>{' '}
                          <span style={{ fontFamily: 'var(--font-mono)', color: 'var(--ink-muted)', fontSize: '0.86rem' }}>
                            ({row.nis})
                          </span>
                        </div>
                        <div className="toolbar-row" style={{ gap: 6 }}>
                          <span className={`badge ${row.koreksi_status === 'selesai' ? 'badge-ok' : 'badge-warn'}`}>
                            {row.koreksi_status === 'selesai' ? 'Sudah Dinilai' : 'Menunggu Koreksi'}
                          </span>
                          <span className="badge">Maks {row.poin_maks} poin</span>
                        </div>
                      </div>

                      <div className="preview-box">
                        <div style={{ fontSize: '0.75rem', fontWeight: 700, color: 'var(--ink-muted)', marginBottom: 4 }}>
                          PERTANYAAN ESAI:
                        </div>
                        <MathContent html={row.question_isi} />
                        {row.rubrik_kunci && (
                          <div style={{ marginTop: 8, paddingTop: 8, borderTop: '1px solid var(--border)', fontSize: '0.85rem', color: 'var(--ok)' }}>
                            <strong>Rubrik Kunci:</strong> {row.rubrik_kunci}
                          </div>
                        )}
                      </div>

                      <div>
                        <div style={{ fontSize: '0.78rem', fontWeight: 700, color: 'var(--ink-secondary)', marginBottom: 4 }}>
                          JAWABAN SANTRI:
                        </div>
                        <div
                          style={{
                            padding: '12px 14px',
                            borderRadius: 8,
                            border: '1px solid var(--border)',
                            background: '#fffefa',
                            whiteSpace: 'pre-wrap',
                            lineHeight: 1.55,
                          }}
                        >
                          {row.jawaban.trim() ? row.jawaban : <em style={{ color: 'var(--ink-muted)' }}>(Tidak dijawab / kosong)</em>}
                        </div>
                      </div>

                      <div className="toolbar-row" style={{ alignItems: 'flex-end' }}>
                        <div className="field" style={{ width: 150 }}>
                          <label>Nilai (0 – {row.poin_maks})</label>
                          <input
                            className="input"
                            style={{ minHeight: 42 }}
                            type="number"
                            step="0.5"
                            min={0}
                            max={row.poin_maks}
                            value={d.nilai}
                            onChange={(e) =>
                              setDrafts((prev) => ({ ...prev, [k]: { ...d, nilai: e.target.value } }))
                            }
                          />
                        </div>
                        <div className="field" style={{ flex: 1, minWidth: 200 }}>
                          <label>Catatan Guru (opsional)</label>
                          <input
                            className="input"
                            style={{ minHeight: 42 }}
                            placeholder="Contoh: Penjelasan sudah tepat"
                            value={d.catatan}
                            onChange={(e) =>
                              setDrafts((prev) => ({ ...prev, [k]: { ...d, catatan: e.target.value } }))
                            }
                          />
                        </div>
                        <button
                          type="button"
                          className="btn btn-primary"
                          style={{ minHeight: 42 }}
                          disabled={savingKey === k}
                          onClick={() => void handleSaveGrade(row)}
                        >
                          {savingKey === k ? 'Menyimpan...' : 'Simpan Nilai'}
                        </button>
                      </div>
                    </article>
                  );
                })}
              </div>
            )
          ) : (
            <div className="panel-card">
              <div className="table-scroll">
                <table className="data-table">
                  <thead>
                    <tr>
                      <th>NIS</th>
                      <th>Nama Santri</th>
                      <th>Status</th>
                      <th>Terjawab</th>
                      <th>Skor</th>
                    </tr>
                  </thead>
                  <tbody>
                    {results.length === 0 ? (
                      <tr>
                        <td colSpan={5} style={{ textAlign: 'center', padding: 24, color: 'var(--ink-muted)' }}>
                          Belum ada santri yang memulai ujian ini.
                        </td>
                      </tr>
                    ) : (
                      results.map((r) => (
                        <tr key={r.session_id}>
                          <td style={{ fontFamily: 'var(--font-mono)', fontWeight: 600 }}>{r.nis}</td>
                          <td style={{ fontWeight: 600 }}>{r.nama}</td>
                          <td>
                            <span className={`badge ${r.status === 'selesai' ? 'badge-ok' : r.status === 'menunggu_koreksi' ? 'badge-warn' : 'badge-accent'}`}>
                              {r.status}
                            </span>
                          </td>
                          <td>
                            {r.answered_count} / {r.total_questions}
                          </td>
                          <td style={{ fontWeight: 700, fontVariantNumeric: 'tabular-nums' }}>
                            {r.skor !== null ? r.skor.toFixed(1) : '—'}
                          </td>
                        </tr>
                      ))
                    )}
                  </tbody>
                </table>
              </div>
            </div>
          )}
        </>
      )}
    </>
  );
}
