import { useState } from 'react';
import type { AnswerMap } from '../lib/answerQueue';
import type { StudentQuestion } from '../types';

type NavFilter = 'all' | 'unanswered' | 'flagged';

interface QuestionNavigatorProps {
  questions: StudentQuestion[];
  answers: AnswerMap;
  flagged: Set<number>;
  currentIndex: number;
  onSelect: (index: number) => void;
  onOpenSubmit: () => void;
}

export function isQuestionAnswered(answers: AnswerMap, qid: number): boolean {
  const entry = answers[qid];
  return Boolean(entry && entry.jawaban.trim().length > 0);
}

export function QuestionNavigator({
  questions,
  answers,
  flagged,
  currentIndex,
  onSelect,
  onOpenSubmit,
}: QuestionNavigatorProps) {
  const [filter, setFilter] = useState<NavFilter>('all');

  let answeredCount = 0;
  let flaggedCount = 0;
  for (const q of questions) {
    if (isQuestionAnswered(answers, q.id)) answeredCount++;
    if (flagged.has(q.id)) flaggedCount++;
  }
  const unansweredCount = questions.length - answeredCount;

  const visibleIndices: number[] = [];
  for (let i = 0; i < questions.length; i++) {
    const q = questions[i];
    if (filter === 'unanswered' && isQuestionAnswered(answers, q.id)) continue;
    if (filter === 'flagged' && !flagged.has(q.id)) continue;
    visibleIndices.push(i);
  }

  return (
    <div className="flex flex-col gap-3.5">
      {/* Progress Summary */}
      <div className="grid grid-cols-3 gap-2" aria-label="Ringkasan pengerjaan">
        <div className="rounded-xl bg-ok-soft/60 border border-ok-border/70 py-2 px-2 text-center">
          <div className="text-lg font-extrabold tabular-nums text-ok leading-tight">
            {answeredCount}
          </div>
          <div className="text-[11px] font-semibold text-ink-2">Dijawab</div>
        </div>
        <div className="rounded-xl bg-warn-soft/60 border border-warn-border/70 py-2 px-2 text-center">
          <div className="text-lg font-extrabold tabular-nums text-warn leading-tight">
            {flaggedCount}
          </div>
          <div className="text-[11px] font-semibold text-ink-2">Ragu</div>
        </div>
        <div className="rounded-xl bg-subtle/80 border border-line py-2 px-2 text-center">
          <div className="text-lg font-extrabold tabular-nums text-ink leading-tight">
            {unansweredCount}
          </div>
          <div className="text-[11px] font-semibold text-ink-2">Belum</div>
        </div>
      </div>

      {/* Filter Chips */}
      <div className="grid grid-cols-3 gap-1 p-1 rounded-xl bg-subtle border border-line" role="tablist" aria-label="Filter nomor soal">
        {[
          { id: 'all' as NavFilter, label: `Semua (${questions.length})` },
          { id: 'unanswered' as NavFilter, label: `Belum (${unansweredCount})` },
          { id: 'flagged' as NavFilter, label: `Ragu (${flaggedCount})` },
        ].map((chip) => (
          <button
            key={chip.id}
            type="button"
            role="tab"
            aria-selected={filter === chip.id}
            onClick={() => setFilter(chip.id)}
            className={`py-1.5 px-1 rounded-lg text-[11px] font-bold transition truncate ${
              filter === chip.id
                ? 'bg-sheet text-brand shadow-xs'
                : 'text-ink-2 hover:text-ink'
            }`}
          >
            {chip.label}
          </button>
        ))}
      </div>

      {/* Number Grid */}
      {visibleIndices.length === 0 ? (
        <div className="py-5 px-3 text-center text-xs text-ink-3 bg-canvas rounded-xl border border-line">
          {filter === 'unanswered'
            ? 'Semua soal sudah dijawab.'
            : 'Tidak ada soal yang ditandai ragu-ragu.'}
        </div>
      ) : (
        <div
          className="grid grid-cols-5 gap-1.5 max-h-[340px] overflow-y-auto p-0.5"
          role="navigation"
          aria-label="Daftar nomor soal"
        >
          {visibleIndices.map((idx) => {
            const q = questions[idx];
            const answered = isQuestionAnswered(answers, q.id);
            const isFlag = flagged.has(q.id);
            const isCurrent = idx === currentIndex;

            let tone = 'bg-[#fffefa] border-line text-ink-2 hover:border-line-strong';
            if (isFlag) {
              tone = 'bg-warn-soft border-warn-border text-warn';
            } else if (answered) {
              tone = 'bg-ok-soft border-ok-border text-ok';
            }
            if (isCurrent) {
              tone = answered
                ? 'bg-brand border-brand text-sheet ring-2 ring-brand/30'
                : 'bg-brand-soft border-brand text-brand ring-2 ring-brand/30';
            }

            const stateDesc = [
              `Soal ${idx + 1}`,
              answered ? 'sudah dijawab' : 'belum dijawab',
              isFlag ? 'ragu-ragu' : '',
              isCurrent ? 'sedang dibuka' : '',
            ]
              .filter(Boolean)
              .join(', ');

            return (
              <button
                key={q.id}
                type="button"
                aria-label={stateDesc}
                aria-current={isCurrent ? 'step' : undefined}
                onClick={() => onSelect(idx)}
                className={`h-10 rounded-lg border text-sm font-bold tabular-nums flex items-center justify-center transition ${tone}`}
              >
                {idx + 1}
              </button>
            );
          })}
        </div>
      )}

      {/* Legend */}
      <div className="flex flex-wrap gap-3 text-[11px] text-ink-3" aria-hidden="true">
        <span className="inline-flex items-center gap-1.5">
          <span className="w-2.5 h-2.5 rounded-xs bg-ok-soft border border-ok-border" /> Dijawab
        </span>
        <span className="inline-flex items-center gap-1.5">
          <span className="w-2.5 h-2.5 rounded-xs bg-warn-soft border border-warn-border" /> Ragu
        </span>
        <span className="inline-flex items-center gap-1.5">
          <span className="w-2.5 h-2.5 rounded-xs border-2 border-brand" /> Aktif
        </span>
      </div>

      <button
        type="button"
        onClick={onOpenSubmit}
        className="w-full h-11 rounded-xl border border-danger-border bg-sheet text-danger text-sm font-bold hover:bg-danger-soft transition"
      >
        Kumpulkan Ujian
      </button>
    </div>
  );
}
