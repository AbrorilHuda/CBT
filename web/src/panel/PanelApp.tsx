import { useCallback, useEffect, useState, type ReactNode } from 'react';
import type { UserSummary } from '../types';
import { ExamsTab } from './ExamsTab';
import { GradingTab } from './GradingTab';
import { MonitorTab } from './MonitorTab';
import { panelApi, type OverviewResponse, type PanelExam } from './panelApi';
import { PanelLoginView } from './PanelLoginView';
import { SystemTab } from './SystemTab';
import { UsersTab } from './UsersTab';

type PanelTab = 'monitor' | 'exams' | 'users' | 'grading' | 'system';

interface NavItem {
  id: PanelTab;
  label: string;
  group: 'ujian' | 'sistem';
  roles: string[];
  icon: ReactNode;
}

const ICONS: Record<PanelTab, ReactNode> = {
  monitor: (
    <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <rect x="2" y="3" width="20" height="14" rx="2" />
      <path d="M8 21h8M12 17v4" />
      <path d="M7 10h2l2-3 2 6 2-3h2" />
    </svg>
  ),
  exams: (
    <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z" />
      <path d="M14 2v6h6M9 13h6M9 17h4" />
    </svg>
  ),
  users: (
    <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2" />
      <circle cx="9" cy="7" r="4" />
      <path d="M22 21v-2a4 4 0 0 0-3-3.87M16 3.13a4 4 0 0 1 0 7.75" />
    </svg>
  ),
  grading: (
    <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <path d="M9 11l3 3L22 4" />
      <path d="M21 12v7a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h11" />
    </svg>
  ),
  system: (
    <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <rect x="2" y="4" width="20" height="6" rx="2" />
      <rect x="2" y="14" width="20" height="6" rx="2" />
      <path d="M6 7h.01M6 17h.01" />
    </svg>
  ),
};

const ALL_NAV_ITEMS: NavItem[] = [
  { id: 'monitor', label: 'Ruang Proktor', group: 'ujian', roles: ['admin', 'proktor'], icon: ICONS.monitor },
  { id: 'exams', label: 'Ujian & Bank Soal', group: 'ujian', roles: ['admin', 'guru'], icon: ICONS.exams },
  { id: 'grading', label: 'Koreksi Esai & Nilai', group: 'ujian', roles: ['admin', 'guru'], icon: ICONS.grading },
  { id: 'users', label: 'Santri & Kartu PIN', group: 'sistem', roles: ['admin', 'proktor'], icon: ICONS.users },
  { id: 'system', label: 'Sistem & Gladi', group: 'sistem', roles: ['admin', 'proktor'], icon: ICONS.system },
];

function navItemsForRole(role: string): NavItem[] {
  return ALL_NAV_ITEMS.filter((item) => item.roles.includes(role)).map((item) =>
    item.id === 'system' && role === 'admin' ? { ...item, label: 'Sistem & Backup' } : item,
  );
}

function defaultTabForRole(role: string): PanelTab {
  if (role === 'guru') return 'exams';
  return 'monitor';
}

function userInitials(nama: string): string {
  const parts = nama.trim().split(/\s+/).filter(Boolean);
  if (parts.length === 0) return 'ST';
  if (parts.length === 1) return parts[0].slice(0, 2).toUpperCase();
  return (parts[0][0] + parts[parts.length - 1][0]).toUpperCase();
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
  const ujianGroup = navItems.filter((n) => n.group === 'ujian');
  const sistemGroup = navItems.filter((n) => n.group === 'sistem');

  const renderNavBtn = (item: NavItem) => (
    <button
      key={item.id}
      type="button"
      className={`panel-nav-btn ${activeTab === item.id ? 'is-active' : ''}`}
      onClick={() => setTab(item.id)}
    >
      <span className="panel-nav-left">
        <span className="panel-nav-ico">{item.icon}</span>
        <span>{item.label}</span>
      </span>
      {item.id === 'grading' && pendingGrading > 0 && (
        <span className="badge badge-warn">{pendingGrading}</span>
      )}
    </button>
  );

  return (
    <div className="panel-layout">
      {/* Desktop Sidebar */}
      <aside className="panel-sidebar no-print" aria-label="Menu Panel">
        <div>
          <div className="panel-brand">
            <div className="panel-brand-logo">
              <img src="/logo.png" alt="Logo Ainul Huda" />
            </div>
            <div>
              <div className="panel-brand-name">CAT Ainul Huda</div>
              <div className="panel-brand-role">Panel {user.role}</div>
            </div>
          </div>

          <nav className="panel-nav">
            {ujianGroup.length > 0 && (
              <div className="panel-nav-group">
                <div className="panel-nav-heading">Pelaksanaan Ujian</div>
                {ujianGroup.map(renderNavBtn)}
              </div>
            )}
            {sistemGroup.length > 0 && (
              <div className="panel-nav-group">
                <div className="panel-nav-heading">Peserta &amp; Sistem</div>
                {sistemGroup.map(renderNavBtn)}
              </div>
            )}
          </nav>
        </div>

        <div className="panel-sidebar-foot">
          <div className="panel-user-card">
            <div className="panel-user-avatar" aria-hidden="true">
              {userInitials(user.nama)}
            </div>
            <div style={{ minWidth: 0 }}>
              <div className="panel-user-name">{user.nama}</div>
              <div className="panel-user-meta">
                {user.nis} • {user.role}
              </div>
            </div>
          </div>
          <div style={{ display: 'grid', gridTemplateColumns: '1fr auto', gap: 6 }}>
            <a
              href="/"
              className="btn btn-secondary btn-sm"
              style={{ textDecoration: 'none' }}
            >
              Halaman Murid
            </a>
            <button
              type="button"
              className="btn btn-ghost btn-sm"
              onClick={() => void handleLogout()}
            >
              Keluar
            </button>
          </div>
        </div>
      </aside>

      {/* Mobile / Tablet Top Header + Horizontal Tab Strip */}
      <header className="panel-mobile-top no-print">
        <div className="panel-mobile-bar">
          <div style={{ display: 'flex', alignItems: 'center', gap: 10 }}>
            <img
              src="/logo.png"
              alt="Ainul Huda"
              style={{ width: 34, height: 34, objectFit: 'contain' }}
            />
            <div>
              <div style={{ fontWeight: 700, fontSize: '0.94rem', lineHeight: 1.2 }}>
                CAT Ainul Huda
              </div>
              <div style={{ fontSize: '0.74rem', color: 'var(--ink-muted)' }}>
                {user.nama} • {user.role}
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
      <main className="panel-main" key={activeTab}>
        {activeTab === 'monitor' && (
          <MonitorTab
            exams={exams}
            overview={overview}
            selectedExamId={selectedExamId}
            onSelectExam={setSelectedExamId}
            onRefreshAll={loadWorkspaceData}
            canManageExams={user.role === 'admin'}
            onNavigateTab={(target) => setTab(target)}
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
