import { useCallback, useEffect, useState } from 'react';
import { getMe, markReady, startExam, type JoinExamResponse } from './lib/api';
import { getDeviceId, getSavedFontScale, saveFontScale, type FontScale } from './lib/device';
import type {
  ExamInfo,
  LoginResponse,
  MeSessionSummary,
  ReadyResponse,
  SessionStatus,
  StartResponse,
  SubmitResponse,
  UserSummary,
} from './types';
import { CompletedView } from './components/CompletedView';
import { ExamWorkspace } from './components/ExamWorkspace';
import { InstructionView } from './components/InstructionView';
import { LoginView } from './components/LoginView';
import { StandbyView } from './components/StandbyView';

type AppView =
  | { kind: 'booting' }
  | { kind: 'login' }
  | { kind: 'standby'; user: UserSummary }
  | {
      kind: 'instruction';
      user: UserSummary;
      exam: ExamInfo;
      session?: MeSessionSummary;
    }
  | {
      kind: 'exam';
      user: UserSummary;
      startData: StartResponse;
      readyData: ReadyResponse;
    }
  | {
      kind: 'completed';
      user: UserSummary;
      examTitle: string;
      status: SessionStatus;
      skor?: number;
      needsManualGrading?: boolean;
    };

export function App() {
  const [deviceId] = useState(() => getDeviceId());
  const [fontScale, setFontScale] = useState<FontScale>(() => getSavedFontScale());
  const [view, setView] = useState<AppView>({ kind: 'booting' });

  const handleChangeFontScale = useCallback((next: FontScale) => {
    setFontScale(next);
    saveFontScale(next);
  }, []);

  const enterExamFlow = useCallback(
    async (user: UserSummary, exam: ExamInfo, sess?: MeSessionSummary) => {
      if (sess && (sess.status === 'selesai' || sess.status === 'menunggu_koreksi')) {
        setView({
          kind: 'completed',
          user,
          examTitle: exam.judul,
          status: sess.status,
          needsManualGrading: sess.status === 'menunggu_koreksi',
        });
        return;
      }

      if (sess && sess.status === 'berjalan') {
        try {
          const [startRes, readyRes] = await Promise.all([
            startExam(exam.id),
            markReady(sess.session_id),
          ]);
          setView({
            kind: 'exam',
            user,
            startData: startRes,
            readyData: readyRes,
          });
          return;
        } catch {
          // Fall back to instruction view so student can click "Lanjutkan"
        }
      }

      setView({
        kind: 'instruction',
        user,
        exam,
        session: sess,
      });
    },
    [],
  );

  const bootstrap = useCallback(async () => {
    setView({ kind: 'booting' });
    try {
      const me = await getMe();
      if (!me.user || me.user.role !== 'murid') {
        setView({ kind: 'login' });
        return;
      }

      if (!me.exam) {
        // Student is logged in and waiting in Standby Mode (no exam joined yet)
        setView({ kind: 'standby', user: me.user });
        return;
      }

      await enterExamFlow(me.user, me.exam, me.session);
    } catch {
      setView({ kind: 'login' });
    }
  }, [enterExamFlow]);

  useEffect(() => {
    void bootstrap();
  }, [bootstrap]);

  const handleLoginSuccess = async (res: LoginResponse) => {
    if (res.user.role !== 'murid') {
      window.location.href = '/panel';
      return;
    }
    await bootstrap();
  };

  const handleJoinedExam = async (user: UserSummary, res: JoinExamResponse) => {
    await enterExamFlow(user, res.exam, res.session);
  };

  return (
    <div className={`font-scale-${fontScale}`}>
      {view.kind === 'booting' && (
        <main className="min-h-dvh bg-canvas flex flex-col items-center justify-center gap-3.5 text-ink-2">
          <div className="spinner" aria-hidden="true" />
          <span className="text-sm font-medium">Menyiapkan aplikasi ujian...</span>
        </main>
      )}

      {view.kind === 'login' && (
        <LoginView deviceId={deviceId} onSuccess={(res) => void handleLoginSuccess(res)} />
      )}

      {view.kind === 'standby' && (
        <StandbyView
          user={view.user}
          deviceId={deviceId}
          onJoinedExam={(res) => void handleJoinedExam(view.user, res)}
          onLoggedOut={() => setView({ kind: 'login' })}
          onSessionRevoked={() => setView({ kind: 'login' })}
        />
      )}

      {view.kind === 'instruction' && (
        <InstructionView
          user={view.user}
          exam={view.exam}
          existingSession={view.session}
          onExamReady={(startData, readyData) =>
            setView({
              kind: 'exam',
              user: view.user,
              startData,
              readyData,
            })
          }
          onBackToStandby={() => setView({ kind: 'standby', user: view.user })}
          onLoggedOut={() => setView({ kind: 'login' })}
          onSessionRevoked={() => setView({ kind: 'login' })}
        />
      )}

      {view.kind === 'exam' && (
        <ExamWorkspace
          user={view.user}
          deviceId={deviceId}
          startData={view.startData}
          readyData={view.readyData}
          fontScale={fontScale}
          onChangeFontScale={handleChangeFontScale}
          onSubmitted={(sub: SubmitResponse) =>
            setView({
              kind: 'completed',
              user: view.user,
              examTitle: view.startData.judul,
              status: sub.status,
              skor: sub.skor,
              needsManualGrading: sub.needs_manual_grading,
            })
          }
        />
      )}

      {view.kind === 'completed' && (
        <CompletedView
          user={view.user}
          examTitle={view.examTitle}
          status={view.status}
          skor={view.skor}
          needsManualGrading={view.needsManualGrading}
          onBackToStandby={() => setView({ kind: 'standby', user: view.user })}
          onLoggedOut={() => setView({ kind: 'login' })}
        />
      )}
    </div>
  );
}
