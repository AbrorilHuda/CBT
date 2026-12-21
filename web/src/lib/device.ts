const DEVICE_KEY = 'cat_device_id';
const FONT_SCALE_KEY = 'cat_font_scale';
const LAST_NIS_KEY = 'cat_last_nis';

export type FontScale = 'sm' | 'md' | 'lg';

function randomHex(len: number): string {
  try {
    const bytes = new Uint8Array(Math.ceil(len / 2));
    crypto.getRandomValues(bytes);
    return Array.from(bytes, (b) => b.toString(16).padStart(2, '0'))
      .join('')
      .slice(0, len);
  } catch {
    return Math.random().toString(36).slice(2, 2 + len);
  }
}

export function getDeviceId(): string {
  try {
    const existing = localStorage.getItem(DEVICE_KEY);
    if (existing && existing.trim().length >= 6) {
      return existing.trim();
    }
    const created = `web-${randomHex(12)}`;
    localStorage.setItem(DEVICE_KEY, created);
    return created;
  } catch {
    return `web-mem-${randomHex(10)}`;
  }
}

export function getSavedFontScale(): FontScale {
  try {
    const v = localStorage.getItem(FONT_SCALE_KEY);
    if (v === 'sm' || v === 'md' || v === 'lg') return v;
  } catch {
    // ignore storage errors
  }
  return 'md';
}

export function saveFontScale(scale: FontScale): void {
  try {
    localStorage.setItem(FONT_SCALE_KEY, scale);
  } catch {
    // ignore
  }
}

export function getLastNIS(): string {
  try {
    return localStorage.getItem(LAST_NIS_KEY) || '';
  } catch {
    return '';
  }
}

export function saveLastNIS(nis: string): void {
  try {
    localStorage.setItem(LAST_NIS_KEY, nis);
  } catch {
    // ignore
  }
}

export function loadFlaggedQuestions(sessionId: number): Set<number> {
  try {
    const raw = localStorage.getItem(`cat_flags_${sessionId}`);
    if (!raw) return new Set();
    const arr = JSON.parse(raw);
    if (Array.isArray(arr)) {
      return new Set(arr.filter((n): n is number => typeof n === 'number'));
    }
  } catch {
    // ignore
  }
  return new Set();
}

export function saveFlaggedQuestions(sessionId: number, flags: Set<number>): void {
  try {
    localStorage.setItem(`cat_flags_${sessionId}`, JSON.stringify(Array.from(flags)));
  } catch {
    // ignore
  }
}

export function loadLastQuestionIndex(sessionId: number): number {
  try {
    const raw = localStorage.getItem(`cat_qidx_${sessionId}`);
    const n = raw ? parseInt(raw, 10) : 0;
    return Number.isFinite(n) && n >= 0 ? n : 0;
  } catch {
    return 0;
  }
}

export function saveLastQuestionIndex(sessionId: number, idx: number): void {
  try {
    localStorage.setItem(`cat_qidx_${sessionId}`, String(idx));
  } catch {
    // ignore
  }
}

export function clearSessionUIState(sessionId: number): void {
  try {
    localStorage.removeItem(`cat_flags_${sessionId}`);
    localStorage.removeItem(`cat_qidx_${sessionId}`);
  } catch {
    // ignore
  }
}
