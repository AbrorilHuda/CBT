import { useCallback, useEffect, useState } from 'react';
import type { UserSummary } from '../types';
import { ExamsTab } from './ExamsTab';
import { GradingTab } from './GradingTab';
import { MonitorTab } from './MonitorTab';
import { panelApi, type OverviewResponse, type PanelExam } from './panelApi';
import { PanelLoginView } from './PanelLoginView';
import { SystemTab } from './SystemTab';
import { UsersTab } from './UsersTab';

type PanelTab = 'monitor' | 'exams' | 'users' | 'grading' | 'system';

const ALL_NAV_ITEMS: { id: PanelTab; label: string; roles: string[] }[] = [
  { id: 'monitor', label: 'Ruang Proktor', roles: ['admin', 'proktor'] },
  { id: 'exams', label: 'Ujian & Bank Soal', roles: ['admin', 'guru'] },
  { id: 'users', label: 'Santri & Kartu PIN', roles: ['admin', 'proktor'] },
  { id: 'grading', label: 'Koreksi Esai & Nilai', roles: ['admin', 'guru'] },
  { id: 'system', label: 'Sistem & Gladi', roles: ['admin', 'proktor'] },
];

function navItemsForRole(role: string) {
  return ALL_NAV_ITEMS.filter((item) => item.roles.includes(role)).map((item) =>
    item.id === 'system' && role === 'admin' ? { ...item, label: 'Sistem & Backup' } : item,
  );
}

function defaultTabForRole(role: string): PanelTab {
  if (role === 'guru') return 'exams';
  return 'monitor';
}

export function PanelApp() {
  const [booting, setBooting] = useState(true);
  const [user, setUser] = useState<UserSummary | null>(null);
  const [tab, setTab] = useState<PanelTab>('monitor');
  const [overview, setOverview] = useState<OverviewResponse | null>(null);
  const [exams, setExams] = useState<PanelExam[]>([]);
  const [selectedExamId, setSelectedExamId] = useState<number | null>(null);

  const loadWorkspaceData = useCallback(async () => {
    try {
      const [ov, exRes] = await Promise.all([panelApi.getOverview(), panelApi.listExams()]);
      setOverview(ov);
      const list = exRes.exams || [];
      setExams(list);
      setSelectedExamId((cur) => {
        if (cur && list.some((e) => e.id === cur)) return cur;
        return list.length > 0 ? list[0].id : null;
      });
    } catch {
      // handled on tab actions if auth expired
    }
  }, []);

  const bootstrap = useCallback(async () => {
    setBooting(true);
    try {
      const me = await panelApi.getMe();
      if (me.user && me.user.role !== 'murid') {
        setUser(me.user);
        setTab(defaultTabForRole(me.user.role));
        await loadWorkspaceData();
      } else {
        setUser(null);
      }
    } catch {
      setUser(null);
    } finally {
      setBooting(false);
    }
  }, [loadWorkspaceData]);

  useEffect(() => {
    void bootstrap();
  }, [bootstrap]);

  const handleLogout = async () => {
    try {
      await panelApi.logout();
    } catch {
      // ignore
    }
    setUser(null);
    setOverview(null);
    setExams([]);
  };

  if (booting) {
    return (
      <main className="boot-screen">
        <div className="spinner" aria-hidden="true" />
        <span>Memuat Panel CAT Ainul Huda...</span>
      </main>
    );
  }

  if (!user) {
    return (
      <PanelLoginView
        onSuccess={(u) => {
          setUser(u);
          setTab(defaultTabForRole(u.role));
          void loadWorkspaceData();
        }}
      />
    );
  }

  const navItems = navItemsForRole(user.role);
  const activeTab: PanelTab = navItems.some((n) => n.id === tab) ? tab : defaultTabForRole(user.role);
  const pendingGrading = overview?.stats.needs_grading_sessions ?? 0;

  return (
    <div className="panel-layout">
      {/* Desktop Sidebar */}
      <aside className="panel-sidebar no-print" aria-label="Menu Panel">
        <div>
          <div className="panel-brand">
            <img src="/logo.png" alt="Logo Ainul Huda" />
            <div>
              <div className="panel-brand-name">CAT Ainul Huda</div>
              <div className="panel-brand-role">Panel {user.role}</div>
            </div>
          </div>

          <nav className="panel-nav">
            {navItems.map((item) => (
              <button
                key={item.id}
                type="button"
                className={`panel-nav-btn ${activeTab === item.id ? 'is-active' : ''}`}
                onClick={() => setTab(item.id)}
              >
                <span>{item.label}</span>
                {item.id === 'grading' && pendingGrading > 0 && (
                  <span className="badge badge-warn">{pendingGrading}</span>
                )}
              </button>
            ))}
          </nav>
        </div>

        <div className="panel-sidebar-foot">
          <div style={{ fontSize: '0.84rem' }}>
            <div style={{ fontWeight: 700 }}>{user.nama}</div>
            <div style={{ color: 'var(--ink-muted)', fontFamily: 'var(--font-mono)', fontSize: '0.78rem' }}>
              {user.nis} • {user.role}
            </div>
          </div>
          <a
            href="/"
            className="btn btn-secondary btn-sm btn-block"
            style={{ textDecoration: 'none' }}
          >
            Buka Halaman Murid
          </a>
          <button
            type="button"
            className="btn btn-ghost btn-sm btn-block"
            onClick={() => void handleLogout()}
          >
            Keluar Panel
          </button>
        </div>
      </aside>

      {/* Mobile / Tablet Top Header + Horizontal Tab Strip */}
      <header className="panel-mobile-top no-print">
        <div className="panel-mobile-bar">
          <div style={{ display: 'flex', alignItems: 'center', gap: 10 }}>
            <img src="/logo.png" alt="Ainul Huda" style={{ width: 34, height: 34, objectFit: 'contain' }} />
            <div>
              <div style={{ fontWeight: 700, fontSize: '0.94rem', lineHeight: 1.2 }}>
                Panel CAT Ainul Huda
              </div>
              <div style={{ fontSize: '0.74rem', color: 'var(--ink-muted)' }}>
                {user.nama} ({user.role})
              </div>
            </div>
          </div>
          <button
            type="button"
            className="btn btn-ghost btn-sm"
            onClick={() => void handleLogout()}
          >
            Keluar
          </button>
        </div>

        <nav className="panel-mobile-tabs" aria-label="Menu mobile">
          {navItems.map((item) => (
            <button
              key={item.id}
              type="button"
              className={`panel-tab-pill ${activeTab === item.id ? 'is-active' : ''}`}
              onClick={() => setTab(item.id)}
            >
              {item.label}
              {item.id === 'grading' && pendingGrading > 0 ? ` (${pendingGrading})` : ''}
            </button>
          ))}
        </nav>
      </header>

      {/* Main Content */}
      <main className="panel-main">
        {activeTab === 'monitor' && (
          <MonitorTab
            exams={exams}
            overview={overview}
            selectedExamId={selectedExamId}
            onSelectExam={setSelectedExamId}
            onRefreshAll={loadWorkspaceData}
          />
        )}

        {activeTab === 'exams' && (
          <ExamsTab
            exams={exams}
            isAdmin={user.role === 'admin'}
            onRefreshExams={loadWorkspaceData}
          />
        )}

        {activeTab === 'users' && (
          <UsersTab currentUser={user} exams={exams} onRefreshOverview={loadWorkspaceData} />
        )}

        {activeTab === 'grading' && (
          <GradingTab
            exams={exams}
            selectedExamId={selectedExamId}
            onSelectExam={setSelectedExamId}
            onRefreshAll={loadWorkspaceData}
          />
        )}

        {activeTab === 'system' && (
          <SystemTab
            isAdmin={user.role === 'admin'}
            overview={overview}
            exams={exams}
            onRefreshOverview={loadWorkspaceData}
          />
        )}
      </main>
    </div>
  );
}
