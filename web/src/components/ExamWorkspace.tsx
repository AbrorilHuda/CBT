import { useCallback, useEffect, useRef, useState, type FormEvent } from 'react';
import {
  ApiError,
  isSessionRevokedError,
  loginStudent,
  reportViolation,
  saveAnswers,
  sendHeartbeat,
  submitExam,
} from '../lib/api';
import { playStudentWarningBeep, unlockAudio } from '../lib/sound';
import {
  applySyncResults,
  clearLocalAnswers,
  getPendingAnswers,
  loadLocalAnswers,
  mergeServerAnswers,
  persistLocalAnswers,
  recordLocalEdit,
  type AnswerMap,
} from '../lib/answerQueue';
import {
  clearSessionUIState,
  loadFlaggedQuestions,
  loadLastQuestionIndex,
  saveFlaggedQuestions,
  saveLastQuestionIndex,
  type FontScale,
} from '../lib/device';
import { formatCountdown, friendlyErrorMessage } from '../lib/format';
import type {
  ReadyResponse,
  StartResponse,
  SubmitResponse,
  UserSummary,
} from '../types';
import { MathContent } from './MathContent';
import { isQuestionAnswered, QuestionNavigator } from './QuestionNavigator';

interface ExamWorkspaceProps {
  user: UserSummary;
  deviceId: string;
  startData: StartResponse;
  readyData: ReadyResponse;
  fontScale: FontScale;
  onChangeFontScale: (scale: FontScale) => void;
  onSubmitted: (res: SubmitResponse) => void;
}

type SyncState = 'saved' | 'saving' | 'offline';

export function ExamWorkspace({
  user,
  deviceId,
  startData,
  readyData,
  fontScale,
  onChangeFontScale,
  onSubmitted,
}: ExamWorkspaceProps) {
  const sessionId = startData.session_id;
  const questions = startData.questions;

  const [currentIndex, setCurrentIndex] = useState(() => {
    const savedIdx = loadLastQuestionIndex(sessionId);
    return Math.min(Math.max(0, savedIdx), Math.max(0, questions.length - 1));
  });

  const [answers, setAnswers] = useState<AnswerMap>(() => {
    const local = loadLocalAnswers(sessionId);
    const merged = mergeServerAnswers(local, startData.answers || []);
    persistLocalAnswers(sessionId, merged);
    return merged;
  });
  const answersRef = useRef<AnswerMap>(answers);
  answersRef.current = answers;

  const [flagged, setFlagged] = useState<Set<number>>(() => loadFlaggedQuestions(sessionId));
  const [syncState, setSyncState] = useState<SyncState>(() =>
    getPendingAnswers(answers).length > 0 ? 'saving' : 'saved',
  );
  const [pendingCount, setPendingCount] = useState(() => getPendingAnswers(answers).length);

  // Server-synced countdown: offset = serverUnix - clientUnix
  const serverOffsetRef = useRef<number>(
    readyData.server_time - Math.floor(Date.now() / 1000),
  );
  const deadlineRef = useRef<number>(readyData.deadline_at);
  const [remainingSec, setRemainingSec] = useState<number>(() =>
    Math.max(0, readyData.remaining_seconds),
  );

  // Overlays
  const [mobileNavOpen, setMobileNavOpen] = useState(false);
  const [submitOpen, setSubmitOpen] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [submitError, setSubmitError] = useState('');
  const [lightbox, setLightbox] = useState<{ src: string; alt: string } | null>(null);
  const [toastMsg, setToastMsg] = useState('');

  // Anti-cheat state (config from server, lock persists across refreshes)
  const antiCheat = readyData.anti_cheat ??
    startData.anti_cheat ?? {
      enabled: true,
      require_fullscreen: true,
      sound_alert: true,
      grace_seconds: 3,
      max_violations: 3,
    };
  const supportsFullscreen =
    typeof document !== 'undefined' &&
    typeof document.documentElement?.requestFullscreen === 'function';

  const [violationCount, setViolationCount] = useState<number>(
    readyData.violation_count ?? startData.violation_count ?? 0,
  );
  const [locked, setLocked] = useState<boolean>(
    Boolean(readyData.locked || startData.locked),
  );
  const [lockedReason, setLockedReason] = useState<string>(
    readyData.locked_reason || startData.locked_reason || '',
  );
  const [warningDialog, setWarningDialog] = useState<{
    title: string;
    message: string;
    count: number;
  } | null>(null);
  const [isFullscreen, setIsFullscreen] = useState<boolean>(
    () => typeof document !== 'undefined' && Boolean(document.fullscreenElement),
  );

  // Session revocation recovery (401 session_replaced / session_released)
  const [revokedCode, setRevokedCode] = useState<string | null>(null);
  const [reloginPin, setReloginPin] = useState('');
  const [reloginBusy, setReloginBusy] = useState(false);
  const [reloginErr, setReloginErr] = useState('');

  const isFlushingRef = useRef(false);
  const autoSubmittedRef = useRef(false);
  const essayDebounceRef = useRef<number | null>(null);

  // Persist current index
  useEffect(() => {
    saveLastQuestionIndex(sessionId, currentIndex);
  }, [sessionId, currentIndex]);

  // Show ephemeral status toast
  const showToast = useCallback((msg: string) => {
    setToastMsg(msg);
    window.setTimeout(() => {
      setToastMsg((cur) => (cur === msg ? '' : cur));
    }, 3500);
  }, []);

  // Flush any unsynced answers (seq > syncedSeq) to server
  const flushPending = useCallback(async () => {
    if (isFlushingRef.current || revokedCode) return;
    const pending = getPendingAnswers(answersRef.current);
    setPendingCount(pending.length);
    if (pending.length === 0) {
      setSyncState('saved');
      return;
    }

    isFlushingRef.current = true;
    setSyncState('saving');
    try {
      const res = await saveAnswers(sessionId, pending);
      setAnswers((prev) => {
        const next = applySyncResults(prev, res.results || []);
        persistLocalAnswers(sessionId, next);
        answersRef.current = next;
        const stillPending = getPendingAnswers(next).length;
        setPendingCount(stillPending);
        setSyncState(stillPending > 0 ? 'saving' : 'saved');
        return next;
      });
    } catch (err) {
      if (isSessionRevokedError(err)) {
        setRevokedCode(err.code);
        setSyncState('offline');
      } else if (err instanceof ApiError && err.code === 'session_closed') {
        // Session already closed on server (e.g. deadline passed)
        if (!autoSubmittedRef.current) {
          autoSubmittedRef.current = true;
          try {
            const sub = await submitExam(sessionId);
            clearLocalAnswers(sessionId);
            clearSessionUIState(sessionId);
            onSubmitted(sub);
            return;
          } catch {
            // fall through
          }
        }
      } else if (err instanceof ApiError && err.code === 'session_locked') {
        setLocked(true);
        setLockedReason(err.message);
        setSyncState('offline');
      } else if (err instanceof ApiError && err.code === 'answer_too_long') {
        setSyncState('offline');
        showToast(friendlyErrorMessage(err));
      } else {
        setSyncState('offline');
      }
    } finally {
      isFlushingRef.current = false;
      // If user made another edit while request was in flight, flush again
      if (!revokedCode && getPendingAnswers(answersRef.current).length > 0 && navigator.onLine) {
        window.setTimeout(() => {
          void flushPending();
        }, 400);
      }
    }
  }, [sessionId, revokedCode, onSubmitted, showToast]);

  // Initial flush on mount (e.g. if browser reloaded with unsynced answers) + online listener + retry ticker
  useEffect(() => {
    void flushPending();

    const onOnline = () => {
      showToast('Koneksi kembali terhubung — menyinkronkan jawaban...');
      void flushPending();
    };
    const onOffline = () => {
      setSyncState('offline');
    };
    window.addEventListener('online', onOnline);
    window.addEventListener('offline', onOffline);

    const retryTimer = window.setInterval(() => {
      if (getPendingAnswers(answersRef.current).length > 0) {
        void flushPending();
      }
    }, 6000);

    return () => {
      window.removeEventListener('online', onOnline);
      window.removeEventListener('offline', onOffline);
      window.clearInterval(retryTimer);
    };
  }, [flushPending, showToast]);

  // Atomic final submit handler (sends any remaining pending answers together)
  const executeFinalSubmit = useCallback(
    async (isAuto = false) => {
      if (submitting) return;
      setSubmitting(true);
      setSubmitError('');

      if (essayDebounceRef.current) {
        window.clearTimeout(essayDebounceRef.current);
        essayDebounceRef.current = null;
      }

      try {
        const pending = getPendingAnswers(answersRef.current);
        const res = await submitExam(sessionId, pending);
        clearLocalAnswers(sessionId);
        clearSessionUIState(sessionId);
        onSubmitted(res);
      } catch (err) {
        if (isSessionRevokedError(err)) {
          setSubmitOpen(false);
          setRevokedCode(err.code);
          setSubmitting(false);
          return;
        }
        const msg = friendlyErrorMessage(err);
        setSubmitError(msg);
        if (isAuto) {
          setSubmitOpen(true);
        }
        setSubmitting(false);
      }
    },
    [sessionId, submitting, onSubmitted],
  );

  // Countdown tick synced with server clock
  useEffect(() => {
    const tick = () => {
      const serverNow = Math.floor(Date.now() / 1000) + serverOffsetRef.current;
      const rem = Math.max(0, deadlineRef.current - serverNow);
      setRemainingSec(rem);
      if (rem === 0 && !autoSubmittedRef.current && !revokedCode) {
        autoSubmittedRef.current = true;
        void executeFinalSubmit(true);
      }
    };
    tick();
    const id = window.setInterval(tick, 1000);
    return () => window.clearInterval(id);
  }, [executeFinalSubmit, revokedCode]);

  // Periodic lightweight heartbeat (every 25s normal, every 5s while locked so unlock is instant!)
  useEffect(() => {
    const intervalMs = locked ? 5000 : 25000;
    const id = window.setInterval(async () => {
      if (revokedCode) return;
      try {
        const hb = await sendHeartbeat(sessionId);
        serverOffsetRef.current = hb.server_time - Math.floor(Date.now() / 1000);
        if (typeof hb.violation_count === 'number') {
          setViolationCount(hb.violation_count);
        }
        if (hb.locked) {
          setLocked(true);
          setLockedReason(hb.locked_reason || 'Layar ujian dikunci karena pelanggaran.');
        } else if (locked && hb.locked === false) {
          setLocked(false);
          setLockedReason('');
          setWarningDialog(null);
          showToast('Layar ujian telah dibuka kembali oleh Pengawas. Silakan lanjutkan.');
          void flushPending();
        }
        if (hb.status === 'selesai' || hb.status === 'menunggu_koreksi') {
          if (!autoSubmittedRef.current) {
            autoSubmittedRef.current = true;
            void executeFinalSubmit(true);
          }
        }
      } catch (err) {
        if (isSessionRevokedError(err)) {
          setRevokedCode(err.code);
        }
      }
    }, intervalMs);
    return () => window.clearInterval(id);
  }, [sessionId, revokedCode, locked, executeFinalSubmit, flushPending, showToast]);

  // Trigger violation report + offline alarm beep + warning modal / lock
  const triggerViolation = useCallback(
    async (kind: string, durationSec: number, humanReason: string) => {
      if (!antiCheat.enabled || autoSubmittedRef.current || revokedCode) return;
      if (antiCheat.sound_alert) {
        playStudentWarningBeep();
      }
      try {
        const res = await reportViolation(sessionId, {
          kind,
          duration_sec: durationSec,
          detail: humanReason,
        });
        setViolationCount(res.violation_count);
        if (res.locked) {
          setLocked(true);
          setLockedReason(
            res.locked_reason ||
              `Layar terkunci otomatis setelah ${res.violation_count} pelanggaran.`,
          );
          setWarningDialog(null);
        } else {
          setWarningDialog({
            title: `Peringatan Pelanggaran #${res.violation_count}${
              res.max_violations > 0 ? ` dari ${res.max_violations}` : ''
            }`,
            message: `${humanReason}. Kejadian ini telah dicatat dan dilaporkan secara langsung ke Pengawas Ruang.${
              res.max_violations > 0
                ? ` Jika mencapai ${res.max_violations} kali, layar ujian akan terkunci otomatis.`
                : ''
            }`,
            count: res.violation_count,
          });
        }
      } catch (err) {
        if (isSessionRevokedError(err)) {
          setRevokedCode(err.code);
          return;
        }
        setWarningDialog({
          title: 'Peringatan Pengawasan Ujian',
          message: `${humanReason}. Mohon tetap berada di halaman ujian sampai selesai.`,
          count: violationCount + 1,
        });
      }
    },
    [antiCheat.enabled, antiCheat.sound_alert, sessionId, revokedCode, violationCount],
  );

  // Anti-cheat listeners: visibilitychange (tab/app switch), fullscreenchange, & copy/contextmenu block
  useEffect(() => {
    if (!antiCheat.enabled) return;

    const graceMs = Math.max(1, antiCheat.grace_seconds || 3) * 1000;
    let hiddenAt: number | null = null;
    let hiddenTimer: number | null = null;
    let reportedForCurrentHide = false;
    let fsExitTimer: number | null = null;

    const onVisibilityChange = () => {
      if (document.hidden) {
        hiddenAt = Date.now();
        reportedForCurrentHide = false;
        if (hiddenTimer) window.clearTimeout(hiddenTimer);
        hiddenTimer = window.setTimeout(() => {
          if (document.hidden && !reportedForCurrentHide) {
            reportedForCurrentHide = true;
            const secs = Math.max(antiCheat.grace_seconds || 3, Math.round((Date.now() - (hiddenAt ?? Date.now())) / 1000));
            void triggerViolation(
              'tab_hidden',
              secs,
              `Anda terdeteksi meninggalkan tab/aplikasi ujian selama ${secs} detik`,
            );
          }
        }, graceMs);
      } else {
        if (hiddenTimer) {
          window.clearTimeout(hiddenTimer);
          hiddenTimer = null;
        }
        if (hiddenAt !== null) {
          const elapsedSec = Math.round((Date.now() - hiddenAt) / 1000);
          hiddenAt = null;
          if (elapsedSec >= (antiCheat.grace_seconds || 3) && !reportedForCurrentHide) {
            reportedForCurrentHide = true;
            void triggerViolation(
              'tab_hidden',
              elapsedSec,
              `Anda terdeteksi meninggalkan layar ujian selama ${elapsedSec} detik`,
            );
          } else if (reportedForCurrentHide && antiCheat.sound_alert) {
            // Mobile Chrome suspends audio in background; replay beep immediately on return!
            playStudentWarningBeep();
          }
        }
      }
    };

    const onFullscreenChange = () => {
      const nowFs = Boolean(document.fullscreenElement);
      setIsFullscreen(nowFs);
      if (fsExitTimer) {
        window.clearTimeout(fsExitTimer);
        fsExitTimer = null;
      }
      if (!nowFs && antiCheat.require_fullscreen && supportsFullscreen && !document.hidden) {
        fsExitTimer = window.setTimeout(() => {
          if (!document.fullscreenElement && !document.hidden) {
            void triggerViolation(
              'fullscreen_exit',
              antiCheat.grace_seconds || 3,
              'Anda keluar dari mode layar penuh (Fullscreen) saat ujian berlangsung',
            );
          }
        }, graceMs);
      }
    };

    const onContextMenu = (e: MouseEvent) => {
      const tag = (e.target as HTMLElement | null)?.tagName;
      if (tag === 'TEXTAREA' || tag === 'INPUT') return;
      e.preventDefault();
    };

    const onCopyOrCut = (e: ClipboardEvent) => {
      const tag = (e.target as HTMLElement | null)?.tagName;
      if (tag === 'TEXTAREA' || tag === 'INPUT') return;
      e.preventDefault();
      showToast('Menyalin teks soal dinonaktifkan selama ujian.');
    };

    document.addEventListener('visibilitychange', onVisibilityChange);
    document.addEventListener('fullscreenchange', onFullscreenChange);
    document.addEventListener('contextmenu', onContextMenu);
    document.addEventListener('copy', onCopyOrCut);
    document.addEventListener('cut', onCopyOrCut);

    return () => {
      if (hiddenTimer) window.clearTimeout(hiddenTimer);
      if (fsExitTimer) window.clearTimeout(fsExitTimer);
      document.removeEventListener('visibilitychange', onVisibilityChange);
      document.removeEventListener('fullscreenchange', onFullscreenChange);
      document.removeEventListener('contextmenu', onContextMenu);
      document.removeEventListener('copy', onCopyOrCut);
      document.removeEventListener('cut', onCopyOrCut);
    };
  }, [
    antiCheat.enabled,
    antiCheat.grace_seconds,
    antiCheat.require_fullscreen,
    antiCheat.sound_alert,
    supportsFullscreen,
    triggerViolation,
    showToast,
  ]);

  const enterFullscreen = async () => {
    unlockAudio();
    if (!supportsFullscreen) return;
    try {
      await document.documentElement.requestFullscreen();
      setIsFullscreen(true);
    } catch {
      showToast('Browser menolak layar penuh; lanjutkan di jendela ini tanpa pindah tab.');
    }
  };

  // Record answer edit (optimistic UI + localStorage + debounced or immediate flush)
  const updateAnswer = useCallback(
    (questionId: number, jawaban: string, immediate: boolean) => {
      setAnswers((prev) => {
        const { nextMap } = recordLocalEdit(prev, questionId, jawaban);
        persistLocalAnswers(sessionId, nextMap);
        answersRef.current = nextMap;
        setPendingCount(getPendingAnswers(nextMap).length);
        return nextMap;
      });
      setSyncState('saving');

      if (essayDebounceRef.current) {
        window.clearTimeout(essayDebounceRef.current);
        essayDebounceRef.current = null;
      }

      if (immediate) {
        void flushPending();
      } else {
        essayDebounceRef.current = window.setTimeout(() => {
          essayDebounceRef.current = null;
          void flushPending();
        }, 650);
      }
    },
    [sessionId, flushPending],
  );

  const toggleFlag = useCallback(
    (qid: number) => {
      setFlagged((prev) => {
        const next = new Set(prev);
        if (next.has(qid)) next.delete(qid);
        else next.add(qid);
        saveFlaggedQuestions(sessionId, next);
        return next;
      });
    },
    [sessionId],
  );

  const goToQuestion = useCallback(
    (idx: number) => {
      const clamped = Math.min(Math.max(0, idx), Math.max(0, questions.length - 1));
      setCurrentIndex(clamped);
      setMobileNavOpen(false);
      // Flush any debounced essay edit immediately when changing question
      if (essayDebounceRef.current) {
        window.clearTimeout(essayDebounceRef.current);
        essayDebounceRef.current = null;
        void flushPending();
      }
      window.scrollTo({ top: 0, behavior: 'smooth' });
    },
    [questions.length, flushPending],
  );

  const currentQuestion = questions[currentIndex];
  const currentAnswer = currentQuestion ? answers[currentQuestion.id]?.jawaban ?? '' : '';
  const currentFlagged = currentQuestion ? flagged.has(currentQuestion.id) : false;

  // Keyboard shortcuts on Desktop (when not focused in input/textarea and no modal open)
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (submitOpen || mobileNavOpen || lightbox || revokedCode) {
        if (e.key === 'Escape') {
          setLightbox(null);
          setMobileNavOpen(false);
          if (!submitting) setSubmitOpen(false);
        }
        return;
      }
      const tag = (e.target as HTMLElement | null)?.tagName;
      if (tag === 'INPUT' || tag === 'TEXTAREA' || e.ctrlKey || e.metaKey || e.altKey) return;

      if (e.key === 'ArrowRight' && currentIndex < questions.length - 1) {
        e.preventDefault();
        goToQuestion(currentIndex + 1);
      } else if (e.key === 'ArrowLeft' && currentIndex > 0) {
        e.preventDefault();
        goToQuestion(currentIndex - 1);
      } else if (currentQuestion?.tipe === 'pilihan_ganda' && currentQuestion.opsi) {
        const upper = e.key.toUpperCase();
        const matchByCode = currentQuestion.opsi.find((o) => o.kode.toUpperCase() === upper);
        if (matchByCode) {
          e.preventDefault();
          updateAnswer(currentQuestion.id, matchByCode.kode, true);
          return;
        }
        const numIdx = Number.parseInt(e.key, 10) - 1;
        if (numIdx >= 0 && numIdx < currentQuestion.opsi.length) {
          e.preventDefault();
          updateAnswer(currentQuestion.id, currentQuestion.opsi[numIdx].kode, true);
        }
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [
    currentIndex,
    currentQuestion,
    questions.length,
    submitOpen,
    mobileNavOpen,
    lightbox,
    revokedCode,
    submitting,
    goToQuestion,
    updateAnswer,
  ]);

  // Handle re-login inside recovery overlay without losing local answer queue (PIN only -> auto-resumes running exam)
  const handleRelogin = async (e: FormEvent) => {
    e.preventDefault();
    if (reloginBusy) return;
    setReloginBusy(true);
    setReloginErr('');
    try {
      await loginStudent({
        nis: user.nis,
        pin: reloginPin.replace(/\s+/g, '').toUpperCase(),
        device_id: deviceId,
      });
      setRevokedCode(null);
      setReloginPin('');
      showToast('Berhasil masuk kembali — menyinkronkan jawaban lokal Anda...');
      window.setTimeout(() => {
        void flushPending();
      }, 150);
    } catch (err) {
      setReloginErr(friendlyErrorMessage(err));
    } finally {
      setReloginBusy(false);
    }
  };

  let answeredCount = 0;
  let flaggedCount = 0;
  for (const q of questions) {
    if (isQuestionAnswered(answers, q.id)) answeredCount++;
    if (flagged.has(q.id)) flaggedCount++;
  }
  const unansweredCount = questions.length - answeredCount;
  const firstUnansweredIdx = questions.findIndex((q) => !isQuestionAnswered(answers, q.id));
  const firstFlaggedIdx = questions.findIndex((q) => flagged.has(q.id));

  const timerTone =
    remainingSec <= 300
      ? 'bg-danger-soft border-danger-border text-danger animate-pulse'
      : remainingSec <= 600
        ? 'bg-warn-soft border-warn-border text-warn'
        : 'bg-brand-soft border-brand-border text-brand';

  const syncInfo = (() => {
    if (syncState === 'offline') {
      return {
        dot: 'bg-danger',
        cls: 'bg-danger-soft border-danger-border text-danger',
        text: pendingCount > 0 ? `Offline (${pendingCount} antre)` : 'Offline',
      };
    }
    if (syncState === 'saving' || pendingCount > 0) {
      return {
        dot: 'bg-warn',
        cls: 'bg-warn-soft border-warn-border text-warn',
        text: pendingCount > 1 ? `Menyimpan (${pendingCount})` : 'Menyimpan...',
      };
    }
    return {
      dot: 'bg-ok',
      cls: 'bg-ok-soft border-ok-border text-ok',
      text: 'Tersimpan',
    };
  })();

  if (!currentQuestion) {
    return (
      <main className="min-h-dvh bg-canvas flex items-center justify-center p-6 text-ink-2">
        <p>Paket ujian tidak memuat soal.</p>
      </main>
    );
  }

  const essayMax = currentQuestion.max_length || 5000;
  const essayLen = Array.from(currentAnswer).length;

  return (
    <div
      className={`min-h-dvh bg-canvas flex flex-col ${antiCheat.enabled ? 'anti-cheat-nosel' : ''}`}
      onPointerDown={() => unlockAudio()}
    >
      {/* Sticky Top Header */}
      <header className="sticky top-0 z-30 bg-sheet/95 backdrop-blur-md border-b border-line">
        <div className="max-w-[1180px] mx-auto px-3 sm:px-6 py-2.5 flex items-center justify-between gap-2.5">
          <div className="flex items-center gap-2.5 min-w-0">
            <img
              src="/logo.png"
              alt="Ainul Huda"
              className="w-8 h-8 sm:w-9 sm:h-9 object-contain shrink-0"
            />
            <div className="min-w-0">
              <h1 className="text-sm sm:text-base font-bold text-ink truncate m-0 leading-tight">
                {startData.judul}
              </h1>
              <div className="text-[11px] sm:text-xs text-ink-3 flex items-center gap-1.5 truncate">
                <span className="truncate">{user.nama}</span>
                <span>•</span>
                <span className="font-semibold text-ink-2 shrink-0">
                  Terjawab {answeredCount}/{questions.length}
                </span>
              </div>
            </div>
          </div>

          <div className="flex items-center gap-2 shrink-0">
            <div
              role="status"
              aria-live="polite"
              title={syncInfo.text}
              className={`inline-flex items-center gap-1.5 px-2.5 py-1 rounded-full text-xs font-semibold border ${syncInfo.cls}`}
            >
              <span className={`w-2 h-2 rounded-full ${syncInfo.dot}`} />
              <span className="hidden sm:inline">{syncInfo.text}</span>
            </div>

            <div
              className="hidden md:inline-flex items-center gap-0.5 p-0.5 rounded-lg bg-subtle border border-line"
              role="group"
              aria-label="Ukuran teks soal"
            >
              {(['sm', 'md', 'lg'] as FontScale[]).map((sc, i) => (
                <button
                  key={sc}
                  type="button"
                  onClick={() => onChangeFontScale(sc)}
                  aria-label={`Ukuran teks ${sc === 'sm' ? 'kecil' : sc === 'md' ? 'sedang' : 'besar'}`}
                  className={`px-2 py-1 rounded-md text-xs font-bold transition ${
                    fontScale === sc
                      ? 'bg-sheet text-brand shadow-xs'
                      : 'text-ink-2 hover:text-ink'
                  }`}
                >
                  {i === 0 ? 'A-' : i === 1 ? 'A' : 'A+'}
                </button>
              ))}
            </div>

            <div
              aria-label={`Sisa waktu ${formatCountdown(remainingSec)}`}
              className={`px-3 py-1.5 rounded-xl border font-mono font-extrabold text-sm sm:text-base tabular-nums tracking-tight ${timerTone}`}
            >
              {formatCountdown(remainingSec)}
            </div>
          </div>
        </div>
      </header>

      {/* Main Content Grid */}
      <main className="flex-1 w-full max-w-[1180px] mx-auto px-3 sm:px-6 pt-4 sm:pt-6 pb-24 lg:pb-10 grid grid-cols-1 lg:grid-cols-[minmax(0,1fr)_308px] gap-5 items-start">
        <article
          aria-label={`Soal nomor ${currentIndex + 1}`}
          className="rounded-2xl bg-sheet border border-line p-4 sm:p-7 shadow-[0_2px_12px_rgba(24,33,44,0.04)] flex flex-col gap-5"
        >
          {antiCheat.enabled &&
            antiCheat.require_fullscreen &&
            supportsFullscreen &&
            !isFullscreen &&
            !locked && (
              <div className="rounded-xl border border-warn-border bg-warn-soft px-4 py-3 text-sm text-warn flex flex-wrap items-center justify-between gap-2.5">
                <span>
                  Ujian ini menggunakan <strong>Mode Layar Penuh</strong>. Klik tombol di samping agar tidak tercatat keluar layar.
                </span>
                <button
                  type="button"
                  onClick={() => void enterFullscreen()}
                  className="h-9 px-3.5 rounded-lg bg-brand text-sheet text-xs font-bold hover:bg-brand-hover transition"
                >
                  Masuk Layar Penuh
                </button>
              </div>
            )}

          {toastMsg && (
            <div
              role="status"
              className="rounded-xl border border-brand-border bg-brand-soft px-4 py-2.5 text-sm text-brand font-medium"
            >
              {toastMsg}
            </div>
          )}

          {syncState === 'offline' && pendingCount > 0 && (
            <div
              role="status"
              className="rounded-xl border border-warn-border bg-warn-soft px-4 py-3 text-sm text-warn"
            >
              Koneksi ke server sedang terganggu. <strong>{pendingCount} jawaban Anda aman</strong>{' '}
              di perangkat ini dan akan terkirim otomatis begitu WiFi kembali stabil.
            </div>
          )}

          {/* Question Metadata Row */}
          <div className="flex flex-wrap items-center justify-between gap-2 pb-3.5 border-b border-line">
            <div className="flex flex-wrap items-center gap-2">
              <span className="text-base sm:text-lg font-extrabold text-ink">
                Soal {currentIndex + 1}{' '}
                <span className="text-ink-3 font-medium text-sm">dari {questions.length}</span>
              </span>
              <span className="px-2.5 py-0.5 rounded-full text-xs font-bold bg-brand-soft border border-brand-border text-brand">
                {currentQuestion.tipe === 'pilihan_ganda'
                  ? 'Pilihan Ganda'
                  : currentQuestion.tipe === 'esai'
                    ? 'Esai'
                    : currentQuestion.tipe}
              </span>
              {currentQuestion.poin > 0 && (
                <span className="px-2.5 py-0.5 rounded-full text-xs font-semibold bg-subtle border border-line text-ink-2">
                  {Number.isInteger(currentQuestion.poin)
                    ? `${currentQuestion.poin} poin`
                    : `${currentQuestion.poin.toFixed(1)} poin`}
                </span>
              )}
              {currentQuestion.group_id && (
                <span className="px-2.5 py-0.5 rounded-full text-xs font-bold bg-warn-soft border border-warn-border text-warn">
                  Wacana: {currentQuestion.group_id}
                </span>
              )}
            </div>

            {/* Compact mobile font switcher */}
            <div
              className="inline-flex md:hidden items-center gap-0.5 p-0.5 rounded-lg bg-subtle border border-line"
              aria-label="Ukuran huruf"
            >
              {(['sm', 'md', 'lg'] as FontScale[]).map((sc, i) => (
                <button
                  key={sc}
                  type="button"
                  onClick={() => onChangeFontScale(sc)}
                  className={`px-2 py-0.5 rounded-md text-xs font-bold ${
                    fontScale === sc ? 'bg-sheet text-brand shadow-xs' : 'text-ink-2'
                  }`}
                >
                  {i === 0 ? 'A-' : i === 1 ? 'A' : 'A+'}
                </button>
              ))}
            </div>
          </div>

          {/* Dedicated question media image */}
          {currentQuestion.media && (
            <figure className="m-0 flex flex-col items-start gap-1.5">
              <img
                src={`/media/${currentQuestion.media}`}
                alt={`Gambar soal nomor ${currentIndex + 1}`}
                loading="eager"
                onClick={() =>
                  setLightbox({
                    src: `/media/${currentQuestion.media}`,
                    alt: `Gambar soal nomor ${currentIndex + 1}`,
                  })
                }
                className="max-h-[340px] max-w-full rounded-xl border border-line bg-white cursor-zoom-in"
              />
              <figcaption className="text-xs text-ink-3">Ketuk gambar untuk memperbesar</figcaption>
            </figure>
          )}

          {/* Question HTML + KaTeX body */}
          <MathContent
            html={currentQuestion.isi}
            onImageClick={(src, alt) => setLightbox({ src, alt })}
          />

          {/* Answer Input Area */}
          {currentQuestion.tipe === 'pilihan_ganda' && Array.isArray(currentQuestion.opsi) ? (
            <div className="space-y-2.5" role="radiogroup" aria-label="Pilihan jawaban">
              {currentQuestion.opsi.map((opt) => {
                const selected = currentAnswer === opt.kode;
                return (
                  <button
                    key={opt.kode}
                    type="button"
                    role="radio"
                    aria-checked={selected}
                    onClick={() => updateAnswer(currentQuestion.id, opt.kode, true)}
                    className={`w-full text-left flex items-start gap-3.5 p-3.5 sm:p-4 rounded-xl border-2 transition ${
                      selected
                        ? 'bg-brand-soft/80 border-brand shadow-xs'
                        : 'bg-[#fffefa] border-line hover:border-brand-border hover:bg-canvas/60'
                    }`}
                  >
                    <span
                      className={`w-8 h-8 rounded-full text-sm font-extrabold flex items-center justify-center shrink-0 mt-0.5 transition ${
                        selected
                          ? 'bg-brand text-sheet'
                          : 'bg-subtle text-ink-2 border border-line-strong'
                      }`}
                    >
                      {opt.kode}
                    </span>
                    <div className="flex-1 min-w-0 pt-0.5">
                      <MathContent
                        html={opt.teks}
                        onImageClick={(src, alt) => setLightbox({ src, alt })}
                      />
                    </div>
                  </button>
                );
              })}
            </div>
          ) : currentQuestion.tipe === 'esai' ? (
            <div className="space-y-2">
              <label
                htmlFor={`essay-${currentQuestion.id}`}
                className="block text-sm font-bold text-ink"
              >
                Jawaban Esai Anda
              </label>
              <textarea
                id={`essay-${currentQuestion.id}`}
                placeholder="Ketik jawaban esai Anda dengan jelas di sini..."
                value={currentAnswer}
                maxLength={essayMax}
                onChange={(e) => updateAnswer(currentQuestion.id, e.target.value, false)}
                onBlur={() => {
                  if (essayDebounceRef.current) {
                    window.clearTimeout(essayDebounceRef.current);
                    essayDebounceRef.current = null;
                    void flushPending();
                  }
                }}
                className="w-full min-h-[190px] p-4 rounded-xl border-2 border-line-strong bg-[#fffefa] text-base leading-relaxed text-ink focus:outline-none focus:border-brand focus:ring-4 focus:ring-brand-soft resize-y"
              />
              <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-ink-3">
                <span>Tersimpan otomatis beberapa saat setelah Anda berhenti mengetik.</span>
                <span className={essayLen > essayMax ? 'text-danger font-bold' : 'font-mono'}>
                  {essayLen.toLocaleString('id-ID')} / {essayMax.toLocaleString('id-ID')} karakter
                </span>
              </div>
            </div>
          ) : (
            <div
              role="status"
              className="rounded-xl border border-warn-border bg-warn-soft px-4 py-3 text-sm text-warn"
            >
              <div className="font-bold">Tipe Soal Belum Didukung</div>
              <div className="mt-0.5">
                Tipe soal <code className="font-mono">{currentQuestion.tipe}</code> belum didukung oleh versi aplikasi ini. Anda tetap dapat melanjutkan mengerjakan soal lainnya dan melapor ke pengawas ruang.
              </div>
            </div>
          )}

          {/* Desktop Action Footer */}
          <div className="hidden lg:flex items-center justify-between gap-3 pt-4 border-t border-line">
            <button
              type="button"
              disabled={currentIndex === 0}
              onClick={() => goToQuestion(currentIndex - 1)}
              className="h-11 px-4 rounded-xl border border-line-strong bg-sheet text-sm font-semibold text-ink hover:bg-subtle disabled:opacity-40 transition"
            >
              ← Sebelumnya
            </button>

            <button
              type="button"
              onClick={() => toggleFlag(currentQuestion.id)}
              aria-pressed={currentFlagged}
              className={`h-11 px-4 rounded-xl border text-sm font-bold transition ${
                currentFlagged
                  ? 'bg-warn-soft border-warn-border text-warn'
                  : 'bg-sheet border-line-strong text-ink-2 hover:bg-warn-soft/50 hover:text-warn'
              }`}
            >
              {currentFlagged ? '★ Ditandai Ragu-ragu' : '☆ Tandai Ragu-ragu'}
            </button>

            {currentIndex < questions.length - 1 ? (
              <button
                type="button"
                onClick={() => goToQuestion(currentIndex + 1)}
                className="h-11 px-5 rounded-xl bg-brand text-sheet text-sm font-bold hover:bg-brand-hover transition"
              >
                Berikutnya →
              </button>
            ) : (
              <button
                type="button"
                onClick={() => setSubmitOpen(true)}
                className="h-11 px-5 rounded-xl bg-danger text-sheet text-sm font-bold hover:bg-danger-hover transition"
              >
                Periksa &amp; Kumpulkan
              </button>
            )}
          </div>

          <div className="hidden lg:block text-xs text-ink-3">
            Pintasan keyboard: tombol <strong className="text-ink-2">A–E</strong> (atau 1–5) untuk memilih jawaban, panah{' '}
            <strong className="text-ink-2">← / →</strong> untuk berpindah soal.
          </div>
        </article>

        {/* Desktop Sticky Navigator Sidebar */}
        <aside
          aria-label="Navigasi nomor soal"
          className="hidden lg:block sticky top-[76px] rounded-2xl bg-sheet border border-line p-4 shadow-[0_2px_12px_rgba(24,33,44,0.04)]"
        >
          <QuestionNavigator
            questions={questions}
            answers={answers}
            flagged={flagged}
            currentIndex={currentIndex}
            onSelect={goToQuestion}
            onOpenSubmit={() => setSubmitOpen(true)}
          />
        </aside>
      </main>

      {/* Mobile Sticky Thumb Bar */}
      <nav
        aria-label="Navigasi cepat mobile"
        className="lg:hidden fixed bottom-0 left-0 right-0 z-35 bg-sheet/97 backdrop-blur-md border-t border-line px-2.5 pt-2 pb-[calc(8px+env(safe-area-inset-bottom,0px))] grid grid-cols-[auto_1fr_auto_auto] gap-2 items-center"
      >
        <button
          type="button"
          disabled={currentIndex === 0}
          onClick={() => goToQuestion(currentIndex - 1)}
          aria-label="Soal sebelumnya"
          className="h-11 px-3 rounded-xl border border-line-strong bg-sheet text-sm font-semibold text-ink disabled:opacity-40"
        >
          ‹ Prev
        </button>

        <button
          type="button"
          onClick={() => setMobileNavOpen(true)}
          className="h-11 px-3 rounded-xl border border-line-strong bg-canvas text-sm font-bold text-ink truncate"
        >
          Daftar ({answeredCount}/{questions.length})
        </button>

        <button
          type="button"
          onClick={() => toggleFlag(currentQuestion.id)}
          aria-pressed={currentFlagged}
          className={`h-11 px-3 rounded-xl border text-sm font-bold ${
            currentFlagged
              ? 'bg-warn-soft border-warn-border text-warn'
              : 'bg-sheet border-line-strong text-ink-2'
          }`}
        >
          {currentFlagged ? '★ Ragu' : '☆ Ragu'}
        </button>

        {currentIndex < questions.length - 1 ? (
          <button
            type="button"
            onClick={() => goToQuestion(currentIndex + 1)}
            aria-label="Soal berikutnya"
            className="h-11 px-3.5 rounded-xl bg-brand text-sheet text-sm font-bold"
          >
            Next ›
          </button>
        ) : (
          <button
            type="button"
            onClick={() => setSubmitOpen(true)}
            className="h-11 px-3.5 rounded-xl bg-danger text-sheet text-sm font-bold"
          >
            Selesai
          </button>
        )}
      </nav>

      {/* Mobile Bottom Drawer: Full Question Navigator */}
      {mobileNavOpen && (
        <div
          className="overlay-backdrop"
          role="dialog"
          aria-modal="true"
          aria-label="Daftar Nomor Soal"
          onClick={() => setMobileNavOpen(false)}
        >
          <div className="bottom-drawer" onClick={(e) => e.stopPropagation()}>
            <div className="drawer-header">
              <h3>Daftar Nomor Soal</h3>
              <button
                type="button"
                className="btn btn-ghost"
                style={{ minHeight: 36, padding: '6px 12px' }}
                onClick={() => setMobileNavOpen(false)}
              >
                Tutup
              </button>
            </div>
            <QuestionNavigator
              questions={questions}
              answers={answers}
              flagged={flagged}
              currentIndex={currentIndex}
              onSelect={goToQuestion}
              onOpenSubmit={() => {
                setMobileNavOpen(false);
                setSubmitOpen(true);
              }}
            />
          </div>
        </div>
      )}

      {/* Submit Review & Confirmation Modal */}
      {submitOpen && (
        <div
          className="overlay-backdrop is-centered"
          role="dialog"
          aria-modal="true"
          aria-labelledby="submit-dialog-title"
          onClick={() => !submitting && setSubmitOpen(false)}
        >
          <div className="modal-card" onClick={(e) => e.stopPropagation()}>
            <div className="drawer-header">
              <h3 id="submit-dialog-title">Periksa Sebelum Mengumpulkan</h3>
            </div>

            <div className="nav-stats">
              <div className="nav-stat-box">
                <div className="nav-stat-val ok">{answeredCount}</div>
                <div className="nav-stat-lbl">Dijawab</div>
              </div>
              <div className="nav-stat-box">
                <div className="nav-stat-val warn">{flaggedCount}</div>
                <div className="nav-stat-lbl">Ragu-ragu</div>
              </div>
              <div className="nav-stat-box">
                <div className="nav-stat-val">{unansweredCount}</div>
                <div className="nav-stat-lbl">Belum Dijawab</div>
              </div>
            </div>

            {(unansweredCount > 0 || flaggedCount > 0) && (
              <div className="alert alert-warn">
                <span className="alert-title">Masih ada soal yang perlu diperiksa</span>
                <span>
                  {unansweredCount > 0 && `${unansweredCount} soal belum dijawab. `}
                  {flaggedCount > 0 && `${flaggedCount} soal masih ditandai ragu-ragu.`}
                </span>
                <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8, marginTop: 6 }}>
                  {firstUnansweredIdx >= 0 && (
                    <button
                      type="button"
                      className="btn btn-secondary"
                      style={{ minHeight: 34, padding: '4px 12px', fontSize: '0.82rem' }}
                      onClick={() => {
                        setSubmitOpen(false);
                        goToQuestion(firstUnansweredIdx);
                      }}
                    >
                      Buka Soal Belum Dijawab (#{firstUnansweredIdx + 1})
                    </button>
                  )}
                  {firstFlaggedIdx >= 0 && (
                    <button
                      type="button"
                      className="btn btn-secondary"
                      style={{ minHeight: 34, padding: '4px 12px', fontSize: '0.82rem' }}
                      onClick={() => {
                        setSubmitOpen(false);
                        goToQuestion(firstFlaggedIdx);
                      }}
                    >
                      Buka Soal Ragu (#{firstFlaggedIdx + 1})
                    </button>
                  )}
                </div>
              </div>
            )}

            {pendingCount > 0 && (
              <div className="alert alert-info">
                <span>
                  {pendingCount} jawaban terakhir yang belum terkirim akan dikirim otomatis bersama
                  pengumpulan ujian ini.
                </span>
              </div>
            )}

            {submitError && (
              <div className="alert alert-error" role="alert">
                <span>{submitError}</span>
              </div>
            )}

            <p className="cta-note">
              Setelah dikumpulkan, Anda tidak dapat mengubah jawaban lagi. Sisa waktu saat ini:{' '}
              <strong>{formatCountdown(remainingSec)}</strong>.
            </p>

            <div className="modal-actions">
              <button
                type="button"
                className="btn btn-secondary"
                disabled={submitting}
                onClick={() => setSubmitOpen(false)}
              >
                Kembali ke Soal
              </button>
              <button
                type="button"
                className="btn btn-danger"
                disabled={submitting}
                onClick={() => void executeFinalSubmit(false)}
              >
                {submitting ? 'Mengumpulkan...' : 'Ya, Kumpulkan Sekarang'}
              </button>
            </div>
          </div>
        </div>
      )}

      {/* Session Replaced / Released Recovery Overlay — preserves local answer queue! */}
      {revokedCode && (
        <div
          className="overlay-backdrop is-centered"
          role="dialog"
          aria-modal="true"
          aria-labelledby="relogin-title"
        >
          <div className="modal-card">
            <span className="badge badge-warn">Perlu Login Ulang</span>
            <h3 id="relogin-title" style={{ margin: 0, fontSize: '1.15rem' }}>
              {revokedCode === 'session_released'
                ? 'Sesi Anda Dilepas oleh Pengawas'
                : 'Sesi Digantikan oleh Login Baru'}
            </h3>

            <div className="alert alert-ok">
              <span className="alert-title">Jawaban Anda Tetap Aman</span>
              <span>
                Seluruh jawaban lokal Anda ({answeredCount} terjawab
                {pendingCount > 0 ? `, ${pendingCount} menunggu sinkronisasi` : ''}) TIDAK dihapus.
                Login ulang di bawah ini untuk melanjutkan dan mengirim sisa jawaban.
              </span>
            </div>

            {reloginErr && (
              <div className="alert alert-error" role="alert">
                <span>{reloginErr}</span>
              </div>
            )}

            <form
              onSubmit={handleRelogin}
              style={{ display: 'flex', flexDirection: 'column', gap: 12 }}
            >
              <div className="field">
                <label>NIS</label>
                <input className="input" value={user.nis} disabled />
              </div>
              <div className="field">
                <label htmlFor="relogin-pin">PIN Kartu Ujian</label>
                <input
                  id="relogin-pin"
                  type="password"
                  className="input input-code"
                  placeholder="8 karakter PIN"
                  value={reloginPin}
                  onChange={(e) => setReloginPin(e.target.value.toUpperCase())}
                  required
                />
              </div>
              <button
                type="submit"
                className="btn btn-primary btn-block"
                disabled={reloginBusy}
              >
                {reloginBusy ? 'Memverifikasi...' : 'Masuk Kembali & Lanjutkan'}
              </button>
            </form>
          </div>
        </div>
      )}

      {/* Anti-Cheat Warning Dialog (Dismissible when not yet locked) */}
      {warningDialog && !locked && (
        <div
          className="overlay-backdrop is-centered"
          role="alertdialog"
          aria-modal="true"
          aria-labelledby="ac-warn-title"
        >
          <div className="modal-card" style={{ borderColor: 'var(--danger)' }}>
            <span className="badge" style={{ background: 'var(--danger-soft)', borderColor: 'var(--danger-border)', color: 'var(--danger)', alignSelf: 'flex-start' }}>
              Pengawasan Aktif
            </span>
            <h3 id="ac-warn-title" style={{ margin: 0, color: 'var(--danger)' }}>
              {warningDialog.title}
            </h3>
            <p style={{ margin: 0, lineHeight: 1.55, color: 'var(--ink)' }}>
              {warningDialog.message}
            </p>
            <div className="modal-actions">
              {antiCheat.require_fullscreen && supportsFullscreen && !isFullscreen ? (
                <button
                  type="button"
                  className="btn btn-primary btn-block"
                  onClick={() => {
                    setWarningDialog(null);
                    void enterFullscreen();
                  }}
                >
                  Saya Mengerti — Kembali ke Layar Penuh
                </button>
              ) : (
                <button
                  type="button"
                  className="btn btn-primary btn-block"
                  onClick={() => setWarningDialog(null)}
                >
                  Saya Mengerti &amp; Lanjutkan Ujian
                </button>
              )}
            </div>
          </div>
        </div>
      )}

      {/* Anti-Cheat Hard Lock Overlay (Requires Proktor Unlock from /panel) */}
      {locked && !revokedCode && (
        <div
          className="overlay-backdrop is-centered"
          role="alertdialog"
          aria-modal="true"
          aria-labelledby="ac-lock-title"
          style={{ background: 'rgba(27, 36, 48, 0.86)' }}
        >
          <div className="modal-card" style={{ borderColor: 'var(--danger)' }}>
            <span className="badge" style={{ background: 'var(--danger-soft)', borderColor: 'var(--danger-border)', color: 'var(--danger)', alignSelf: 'flex-start' }}>
              Layar Ujian Terkunci
            </span>
            <h3 id="ac-lock-title" style={{ margin: 0, color: 'var(--danger)' }}>
              Panggil Pengawas Ruang untuk Membuka Kunci
            </h3>
            <div className="alert alert-error">
              <span>
                {lockedReason ||
                  `Anda tercatat meninggalkan layar ujian sebanyak ${violationCount} kali.`}
              </span>
            </div>
            <div className="alert alert-ok">
              <span>
                <strong>Tenang, jawaban Anda tetap aman.</strong> Sisa waktu ujian:{' '}
                <strong>{formatCountdown(remainingSec)}</strong>. Setelah Pengawas menekan tombol{' '}
                <em>Buka Kunci</em> di panel, layar ini akan terbuka otomatis dalam beberapa detik.
              </span>
            </div>
          </div>
        </div>
      )}

      {/* Zoomable Image Lightbox */}
      {lightbox && (
        <div
          className="overlay-backdrop is-centered"
          role="dialog"
          aria-modal="true"
          aria-label="Perbesar gambar soal"
          onClick={() => setLightbox(null)}
        >
          <button
            type="button"
            className="lightbox-close"
            onClick={() => setLightbox(null)}
          >
            Tutup ✕
          </button>
          <img
            src={lightbox.src}
            alt={lightbox.alt}
            className="lightbox-img"
            onClick={(e) => e.stopPropagation()}
          />
        </div>
      )}
    </div>
  );
}
