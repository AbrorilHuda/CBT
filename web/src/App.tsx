import { useCallback, useEffect, useState } from 'react';
import { getMe, markReady, startExam } from './lib/api';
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

type AppView =
  | { kind: 'booting' }
  | { kind: 'login' }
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

  const bootstrap = useCallback(async () => {
    setView({ kind: 'booting' });
    try {
      const me = await getMe();
      if (!me.user || me.user.role !== 'murid' || !me.exam) {
        // Non-student account or no exam attached -> send to login screen
        setView({ kind: 'login' });
        return;
      }

      const sess = me.session;
      if (sess && (sess.status === 'selesai' || sess.status === 'menunggu_koreksi')) {
        setView({
          kind: 'completed',
          user: me.user,
          examTitle: me.exam.judul,
          status: sess.status,
          needsManualGrading: sess.status === 'menunggu_koreksi',
        });
        return;
      }

      if (sess && sess.status === 'berjalan') {
        // Automatically resume running session (refresh / reopened tab)
        try {
          const [startRes, readyRes] = await Promise.all([
            startExam(me.exam.id),
            markReady(sess.session_id),
          ]);
          setView({
            kind: 'exam',
            user: me.user,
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
        user: me.user,
        exam: me.exam,
        session: sess,
      });
    } catch {
      setView({ kind: 'login' });
    }
  }, []);

  useEffect(() => {
    void bootstrap();
  }, [bootstrap]);

  const handleLoginSuccess = async (res: LoginResponse) => {
    if (res.user.role !== 'murid') {
      window.location.href = '/panel';
      return;
    }
    // Re-query /api/me so we immediately detect if student already has a running/finished session
    await bootstrap();
  };

  return (
    <div className={`font-scale-${fontScale}`}>
      {view.kind === 'booting' && (
        <main className="boot-screen">
          <div className="spinner" aria-hidden="true" />
          <span>Menyiapkan aplikasi ujian...</span>
        </main>
      )}

      {view.kind === 'login' && (
        <LoginView deviceId={deviceId} onSuccess={(res) => void handleLoginSuccess(res)} />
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
          onLoggedOut={() => setView({ kind: 'login' })}
        />
      )}
    </div>
  );
}
