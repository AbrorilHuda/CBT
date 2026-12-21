import type { AnswerApplyResult, SavedAnswer } from '../types';

export interface LocalAnswerEntry {
  jawaban: string;
  seq: number;
  syncedSeq: number;
}

export type AnswerMap = Record<number, LocalAnswerEntry>;

function storageKey(sessionId: number): string {
  return `cat_answers_v1_${sessionId}`;
}

export function loadLocalAnswers(sessionId: number): AnswerMap {
  try {
    const raw = localStorage.getItem(storageKey(sessionId));
    if (!raw) return {};
    const parsed = JSON.parse(raw) as Record<string, LocalAnswerEntry>;
    const out: AnswerMap = {};
    for (const [k, v] of Object.entries(parsed)) {
      const qid = Number(k);
      if (
        Number.isFinite(qid) &&
        v &&
        typeof v.jawaban === 'string' &&
        typeof v.seq === 'number' &&
        typeof v.syncedSeq === 'number'
      ) {
        out[qid] = v;
      }
    }
    return out;
  } catch {
    return {};
  }
}

export function persistLocalAnswers(sessionId: number, map: AnswerMap): void {
  try {
    localStorage.setItem(storageKey(sessionId), JSON.stringify(map));
  } catch {
    // ignore quota errors
  }
}

export function clearLocalAnswers(sessionId: number): void {
  try {
    localStorage.removeItem(storageKey(sessionId));
  } catch {
    // ignore
  }
}

/**
 * Merges server-confirmed answers into local state without discarding newer unsynced local edits.
 */
export function mergeServerAnswers(
  local: AnswerMap,
  serverSaved: SavedAnswer[],
): AnswerMap {
  const next: AnswerMap = { ...local };
  for (const s of serverSaved) {
    const cur = next[s.question_id];
    if (!cur || s.seq >= cur.seq) {
      next[s.question_id] = {
        jawaban: s.jawaban,
        seq: Math.max(1, s.seq),
        syncedSeq: Math.max(1, s.seq),
      };
    } else if (s.seq > cur.syncedSeq) {
      next[s.question_id] = {
        ...cur,
        syncedSeq: s.seq,
      };
    }
  }
  return next;
}

/**
 * Records a new local edit with a strictly monotonic seq >= 1.
 */
export function recordLocalEdit(
  current: AnswerMap,
  questionId: number,
  jawaban: string,
): { nextMap: AnswerMap; item: SavedAnswer } {
  const prev = current[questionId];
  const nextSeq = Math.max(prev?.seq ?? 0, prev?.syncedSeq ?? 0) + 1;
  const nextMap: AnswerMap = {
    ...current,
    [questionId]: {
      jawaban,
      seq: nextSeq,
      syncedSeq: prev?.syncedSeq ?? 0,
    },
  };
  return {
    nextMap,
    item: { question_id: questionId, jawaban, seq: nextSeq },
  };
}

export function getPendingAnswers(map: AnswerMap): SavedAnswer[] {
  const pending: SavedAnswer[] = [];
  for (const [k, entry] of Object.entries(map)) {
    if (entry.seq > entry.syncedSeq) {
      pending.push({
        question_id: Number(k),
        jawaban: entry.jawaban,
        seq: entry.seq,
      });
    }
  }
  return pending;
}

export function applySyncResults(
  current: AnswerMap,
  results: AnswerApplyResult[],
): AnswerMap {
  if (!results.length) return current;
  let changed = false;
  const next: AnswerMap = { ...current };
  for (const r of results) {
    const cur = next[r.question_id];
    if (!cur) continue;
    const confirmedSeq = Math.max(cur.syncedSeq, r.seq);
    if (confirmedSeq !== cur.syncedSeq) {
      next[r.question_id] = { ...cur, syncedSeq: confirmedSeq };
      changed = true;
    }
  }
  return changed ? next : current;
}
