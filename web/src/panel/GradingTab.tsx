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
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-xl sm:text-2xl font-bold tracking-tight text-ink m-0">
            Koreksi Esai &amp; Rekap Nilai
          </h1>
          <p className="text-sm text-ink-3 mt-0.5 m-0">
            Beri nilai jawaban esai (otomatis memperbarui skor total) dan unduh rekap nilai siap buka di Excel.
          </p>
        </div>

        <div className="inline-flex flex-wrap gap-1 p-1 rounded-xl bg-subtle border border-line">
          <button
            type="button"
            onClick={() => setSubTab('essays')}
            className={`px-3.5 py-1.5 rounded-lg text-xs font-bold transition ${
              subTab === 'essays'
                ? 'bg-sheet text-brand shadow-xs'
                : 'text-ink-2 hover:text-ink'
            }`}
          >
            Koreksi Esai ({pendingEssayCount} belum)
          </button>
          <button
            type="button"
            onClick={() => setSubTab('results')}
            className={`px-3.5 py-1.5 rounded-lg text-xs font-bold transition ${
              subTab === 'results'
                ? 'bg-sheet text-brand shadow-xs'
                : 'text-ink-2 hover:text-ink'
            }`}
          >
            Rekap Nilai ({results.length})
          </button>
        </div>
      </div>

      {exams.length === 0 ? (
        <div className="rounded-2xl bg-sheet border border-line p-6 text-sm text-ink-2">
          Belum ada ujian tersedia.
        </div>
      ) : (
        <>
          <section className="rounded-2xl bg-sheet border border-line p-4 sm:p-5 shadow-[0_2px_10px_rgba(24,33,44,0.04)] space-y-3">
            <div className="flex flex-wrap items-center justify-between gap-3">
              <div className="flex flex-wrap items-center gap-2.5">
                <label htmlFor="gr-exam" className="text-sm font-bold text-ink">
                  Ujian:
                </label>
                <select
                  id="gr-exam"
                  value={selectedExamId ?? ''}
                  onChange={(e) => onSelectExam(Number(e.target.value))}
                  className="h-10 px-3 rounded-xl border border-line-strong bg-[#fffefa] text-sm font-medium text-ink focus:outline-none focus:border-brand"
                >
                  {exams.map((ex) => (
                    <option key={ex.id} value={ex.id}>
                      {ex.judul}
                    </option>
                  ))}
                </select>
              </div>

              <div className="flex flex-wrap items-center gap-2.5">
                {subTab === 'essays' && (
                  <label className="inline-flex items-center gap-1.5 text-xs font-semibold text-ink-2 px-3 h-9 rounded-xl bg-canvas border border-line">
                    <input
                      type="checkbox"
                      checked={onlyPending}
                      onChange={(e) => setOnlyPending(e.target.checked)}
                      className="accent-brand"
                    />
                    Hanya yang belum dikoreksi
                  </label>
                )}
                {selectedExamId && (
                  <a
                    href={panelApi.resultsCsvUrl(selectedExamId)}
                    className="inline-flex items-center h-9 px-4 rounded-xl bg-brand text-sheet text-xs font-bold hover:bg-brand-hover transition no-underline"
                  >
                    Unduh Rekap Excel (.CSV)
                  </a>
                )}
              </div>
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
          </section>

          {loading ? (
            <div className="rounded-2xl bg-sheet border border-line p-6 text-sm text-ink-3">
              Memuat data...
            </div>
          ) : subTab === 'essays' ? (
            visibleEssays.length === 0 ? (
              <div className="rounded-2xl bg-sheet border border-line p-6">
                <div className="rounded-xl border border-ok-border bg-ok-soft px-4 py-3.5 text-sm text-ok">
                  <div className="font-bold">Semua Esai Sudah Dikoreksi</div>
                  <div className="mt-0.5 text-ink-2">
                    {essays.length === 0
                      ? 'Belum ada sesi terkumpul yang memuat soal esai pada ujian ini.'
                      : 'Seluruh jawaban esai peserta telah dinilai.'}
                  </div>
                </div>
              </div>
            ) : (
              <div className="space-y-4">
                {visibleEssays.map((row) => {
                  const k = `${row.session_id}:${row.question_id}`;
                  const d = drafts[k] || { nilai: '', catatan: '' };
                  return (
                    <article
                      key={k}
                      className="rounded-2xl bg-sheet border border-line p-5 shadow-[0_2px_10px_rgba(24,33,44,0.04)] space-y-3.5"
                    >
                      <div className="flex flex-wrap items-center justify-between gap-2">
                        <div>
                          <strong className="text-ink">{row.nama}</strong>{' '}
                          <span className="font-mono text-xs text-ink-3">({row.nis})</span>
                        </div>
                        <div className="flex flex-wrap items-center gap-1.5">
                          <span
                            className={`px-2.5 py-0.5 rounded-full text-xs font-bold border ${
                              row.koreksi_status === 'selesai'
                                ? 'bg-ok-soft border-ok-border text-ok'
                                : 'bg-warn-soft border-warn-border text-warn'
                            }`}
                          >
                            {row.koreksi_status === 'selesai' ? 'Sudah Dinilai' : 'Menunggu Koreksi'}
                          </span>
                          <span className="px-2.5 py-0.5 rounded-full text-xs font-semibold bg-subtle border border-line text-ink-2">
                            Maks {row.poin_maks} poin
                          </span>
                        </div>
                      </div>

                      <div className="p-3.5 rounded-xl border border-dashed border-line-strong bg-canvas">
                        <div className="text-[11px] font-bold uppercase tracking-wider text-ink-3 mb-1">
                          Pertanyaan Esai
                        </div>
                        <MathContent html={row.question_isi} />
                        {row.rubrik_kunci && (
                          <div className="mt-2.5 pt-2.5 border-t border-line text-xs text-ok">
                            <strong>Rubrik Kunci:</strong> {row.rubrik_kunci}
                          </div>
                        )}
                      </div>

                      <div>
                        <div className="text-[11px] font-bold uppercase tracking-wider text-ink-2 mb-1">
                          Jawaban Santri
                        </div>
                        <div className="p-3.5 rounded-xl border border-line bg-[#fffefa] whitespace-pre-wrap text-sm leading-relaxed text-ink">
                          {row.jawaban.trim() ? (
                            row.jawaban
                          ) : (
                            <em className="text-ink-3">(Tidak dijawab / kosong)</em>
                          )}
                        </div>
                      </div>

                      <div className="flex flex-wrap items-end gap-3 pt-1">
                        <div className="w-36 space-y-1">
                          <label className="block text-xs font-semibold text-ink">
                            Nilai (0 – {row.poin_maks})
                          </label>
                          <input
                            type="number"
                            step="0.5"
                            min={0}
                            max={row.poin_maks}
                            value={d.nilai}
                            onChange={(e) =>
                              setDrafts((prev) => ({ ...prev, [k]: { ...d, nilai: e.target.value } }))
                            }
                            className="w-full h-10 px-3 rounded-xl border border-line-strong bg-[#fffefa] text-sm font-bold text-ink focus:outline-none focus:border-brand focus:ring-4 focus:ring-brand-soft"
                          />
                        </div>
                        <div className="flex-1 min-w-[200px] space-y-1">
                          <label className="block text-xs font-semibold text-ink">
                            Catatan Guru (opsional)
                          </label>
                          <input
                            placeholder="Contoh: Penjelasan sudah tepat"
                            value={d.catatan}
                            onChange={(e) =>
                              setDrafts((prev) => ({ ...prev, [k]: { ...d, catatan: e.target.value } }))
                            }
                            className="w-full h-10 px-3 rounded-xl border border-line-strong bg-[#fffefa] text-sm text-ink focus:outline-none focus:border-brand focus:ring-4 focus:ring-brand-soft"
                          />
                        </div>
                        <button
                          type="button"
                          disabled={savingKey === k}
                          onClick={() => void handleSaveGrade(row)}
                          className="h-10 px-5 rounded-xl bg-brand text-sheet text-sm font-bold hover:bg-brand-hover disabled:opacity-60 transition"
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
            <section className="rounded-2xl bg-sheet border border-line p-4 sm:p-5 shadow-[0_2px_10px_rgba(24,33,44,0.04)]">
              <div className="overflow-x-auto rounded-xl border border-line">
                <table className="w-full border-collapse text-sm">
                  <thead>
                    <tr className="bg-subtle/80 text-left text-[11px] font-bold uppercase tracking-wider text-ink-2 border-b border-line">
                      <th className="py-2.5 px-3">NIS</th>
                      <th className="py-2.5 px-3">Nama Santri</th>
                      <th className="py-2.5 px-3">Status</th>
                      <th className="py-2.5 px-3">Terjawab</th>
                      <th className="py-2.5 px-3">Skor</th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-line">
                    {results.length === 0 ? (
                      <tr>
                        <td colSpan={5} className="text-center py-8 text-ink-3">
                          Belum ada santri yang memulai ujian ini.
                        </td>
                      </tr>
                    ) : (
                      results.map((r) => (
                        <tr key={r.session_id} className="hover:bg-canvas/70 transition">
                          <td className="py-2.5 px-3 font-mono font-semibold">{r.nis}</td>
                          <td className="py-2.5 px-3 font-semibold text-ink">{r.nama}</td>
                          <td className="py-2.5 px-3">
                            <span
                              className={`inline-flex px-2.5 py-0.5 rounded-full text-xs font-semibold border ${
                                r.status === 'selesai'
                                  ? 'bg-ok-soft border-ok-border text-ok'
                                  : r.status === 'menunggu_koreksi'
                                    ? 'bg-warn-soft border-warn-border text-warn'
                                    : 'bg-brand-soft border-brand-border text-brand'
                              }`}
                            >
                              {r.status}
                            </span>
                          </td>
                          <td className="py-2.5 px-3 tabular-nums">
                            {r.answered_count} / {r.total_questions}
                          </td>
                          <td className="py-2.5 px-3 font-bold tabular-nums">
                            {r.skor !== null ? r.skor.toFixed(1) : '—'}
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
      )}
    </>
  );
}
