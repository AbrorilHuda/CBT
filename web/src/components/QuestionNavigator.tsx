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
    <>
      <div className="nav-stats" aria-label="Ringkasan pengerjaan">
        <div className="nav-stat-box">
          <div className="nav-stat-val ok">{answeredCount}</div>
          <div className="nav-stat-lbl">Dijawab</div>
        </div>
        <div className="nav-stat-box">
          <div className="nav-stat-val warn">{flaggedCount}</div>
          <div className="nav-stat-lbl">Ragu</div>
        </div>
        <div className="nav-stat-box">
          <div className="nav-stat-val">{unansweredCount}</div>
          <div className="nav-stat-lbl">Belum</div>
        </div>
      </div>

      <div className="nav-filters" role="tablist" aria-label="Filter nomor soal">
        <button
          type="button"
          role="tab"
          aria-selected={filter === 'all'}
          className={`filter-chip ${filter === 'all' ? 'is-active' : ''}`}
          onClick={() => setFilter('all')}
        >
          Semua ({questions.length})
        </button>
        <button
          type="button"
          role="tab"
          aria-selected={filter === 'unanswered'}
          className={`filter-chip ${filter === 'unanswered' ? 'is-active' : ''}`}
          onClick={() => setFilter('unanswered')}
        >
          Belum ({unansweredCount})
        </button>
        <button
          type="button"
          role="tab"
          aria-selected={filter === 'flagged'}
          className={`filter-chip ${filter === 'flagged' ? 'is-active' : ''}`}
          onClick={() => setFilter('flagged')}
        >
          Ragu ({flaggedCount})
        </button>
      </div>

      {visibleIndices.length === 0 ? (
        <div
          style={{
            padding: '16px 10px',
            textAlign: 'center',
            fontSize: '0.86rem',
            color: 'var(--ink-muted)',
            background: 'var(--bg-subtle)',
            borderRadius: 'var(--radius-sm)',
          }}
        >
          {filter === 'unanswered'
            ? 'Semua soal sudah dijawab.'
            : 'Tidak ada soal yang ditandai ragu-ragu.'}
        </div>
      ) : (
        <div className="nav-grid" role="navigation" aria-label="Daftar nomor soal">
          {visibleIndices.map((idx) => {
            const q = questions[idx];
            const answered = isQuestionAnswered(answers, q.id);
            const isFlag = flagged.has(q.id);
            const isCurrent = idx === currentIndex;
            const classes = [
              'nav-num',
              answered ? 'is-answered' : '',
              isFlag ? 'is-flagged' : '',
              isCurrent ? 'is-current' : '',
            ]
              .filter(Boolean)
              .join(' ');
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
                className={classes}
                aria-label={stateDesc}
                aria-current={isCurrent ? 'step' : undefined}
                onClick={() => onSelect(idx)}
              >
                {idx + 1}
              </button>
            );
          })}
        </div>
      )}

      <div className="nav-legend" aria-hidden="true">
        <span className="legend-item">
          <span className="legend-swatch ok" /> Dijawab
        </span>
        <span className="legend-item">
          <span className="legend-swatch warn" /> Ragu
        </span>
        <span className="legend-item">
          <span className="legend-swatch cur" /> Aktif
        </span>
      </div>

      <button
        type="button"
        className="btn btn-danger-outline btn-block"
        onClick={onOpenSubmit}
      >
        Kumpulkan Ujian
      </button>
    </>
  );
}
