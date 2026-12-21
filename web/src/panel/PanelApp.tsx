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
      <main className="min-h-dvh bg-canvas flex flex-col items-center justify-center gap-3.5 text-ink-2">
        <div className="spinner" aria-hidden="true" />
        <span className="text-sm font-medium">Memuat Panel CAT Ainul Huda...</span>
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

  const renderNavBtn = (item: NavItem) => {
    const isActive = activeTab === item.id;
    return (
      <button
        key={item.id}
        type="button"
        onClick={() => setTab(item.id)}
        className={`group relative w-full flex items-center justify-between gap-2 px-3 py-2.5 rounded-xl text-left text-[0.9rem] font-semibold transition border ${
          isActive
            ? 'bg-brand-soft border-brand-border text-brand shadow-[0_1px_2px_rgba(15,92,110,0.06)]'
            : 'bg-transparent border-transparent text-ink-2 hover:bg-subtle hover:text-ink'
        }`}
      >
        {isActive && (
          <span className="absolute left-0 top-2 bottom-2 w-[3px] rounded-r-full bg-brand" />
        )}
        <span className="flex items-center gap-2.5 min-w-0">
          <span
            className={`shrink-0 transition ${
              isActive ? 'text-brand' : 'text-ink-3 group-hover:text-brand'
            }`}
          >
            {item.icon}
          </span>
          <span className="truncate">{item.label}</span>
        </span>
        {item.id === 'grading' && pendingGrading > 0 && (
          <span className="shrink-0 px-2 py-0.5 rounded-full text-[11px] font-bold bg-warn-soft border border-warn-border text-warn">
            {pendingGrading}
          </span>
        )}
      </button>
    );
  };

  return (
    <div className="min-h-dvh bg-canvas grid grid-cols-1 lg:grid-cols-[268px_minmax(0,1fr)]">
      {/* Desktop Sidebar */}
      <aside
        className="hidden lg:flex flex-col justify-between bg-sheet border-r border-line px-3.5 py-5 sticky top-0 h-dvh overflow-y-auto no-print"
        aria-label="Menu Panel"
      >
        <div>
          <div className="flex items-center gap-3 px-1.5 pb-4 mb-4 border-b border-line">
            <div className="w-11 h-11 rounded-xl bg-brand-soft border border-brand-border flex items-center justify-center p-1 shrink-0">
              <img src="/logo.png" alt="Logo Ainul Huda" className="w-full h-full object-contain" />
            </div>
            <div className="min-w-0">
              <div className="font-bold text-[0.98rem] text-ink tracking-tight leading-tight">
                CAT Ainul Huda
              </div>
              <div className="text-[11px] font-bold uppercase tracking-[0.06em] text-brand mt-0.5">
                Panel {user.role}
              </div>
            </div>
          </div>

          <nav className="space-y-5">
            {ujianGroup.length > 0 && (
              <div className="space-y-1">
                <div className="px-2.5 pb-1 text-[11px] font-bold uppercase tracking-[0.08em] text-ink-3">
                  Pelaksanaan Ujian
                </div>
                {ujianGroup.map(renderNavBtn)}
              </div>
            )}
            {sistemGroup.length > 0 && (
              <div className="space-y-1">
                <div className="px-2.5 pb-1 text-[11px] font-bold uppercase tracking-[0.08em] text-ink-3">
                  Peserta &amp; Sistem
                </div>
                {sistemGroup.map(renderNavBtn)}
              </div>
            )}
          </nav>
        </div>

        <div className="pt-4 border-t border-line space-y-2.5">
          <div className="flex items-center gap-2.5 px-2.5 py-2 rounded-xl bg-canvas border border-line">
            <div
              className="w-9 h-9 rounded-full bg-brand text-sheet text-xs font-bold flex items-center justify-center shrink-0"
              aria-hidden="true"
            >
              {userInitials(user.nama)}
            </div>
            <div className="min-w-0">
              <div className="font-bold text-[0.85rem] text-ink truncate leading-tight">
                {user.nama}
              </div>
              <div className="font-mono text-[11px] text-ink-3 truncate mt-0.5">
                {user.nis} • {user.role}
              </div>
            </div>
          </div>

          <div className="grid grid-cols-[1fr_auto] gap-1.5">
            <a
              href="/"
              className="inline-flex items-center justify-center h-9 px-3 rounded-lg border border-line-strong bg-sheet text-ink text-xs font-semibold hover:bg-subtle transition no-underline"
            >
              Halaman Murid
            </a>
            <button
              type="button"
              onClick={() => void handleLogout()}
              className="inline-flex items-center justify-center h-9 px-3 rounded-lg text-ink-2 text-xs font-semibold hover:bg-danger-soft hover:text-danger transition"
            >
              Keluar
            </button>
          </div>
        </div>
      </aside>

      {/* Mobile / Tablet Sticky Header + Horizontal Tab Strip */}
      <header className="lg:hidden sticky top-0 z-30 bg-sheet/95 backdrop-blur-md border-b border-line no-print">
        <div className="flex items-center justify-between gap-2.5 px-3.5 py-2.5">
          <div className="flex items-center gap-2.5 min-w-0">
            <img src="/logo.png" alt="Ainul Huda" className="w-8 h-8 object-contain shrink-0" />
            <div className="min-w-0">
              <div className="font-bold text-sm text-ink truncate leading-tight">
                CAT Ainul Huda
              </div>
              <div className="text-[11px] text-ink-3 truncate">
                {user.nama} • {user.role}
              </div>
            </div>
          </div>
          <button
            type="button"
            onClick={() => void handleLogout()}
            className="px-2.5 py-1.5 rounded-lg text-xs font-semibold text-ink-2 hover:bg-danger-soft hover:text-danger transition"
          >
            Keluar
          </button>
        </div>

        <nav
          className="flex gap-1.5 overflow-x-auto px-3 pb-2.5 [scrollbar-width:none]"
          aria-label="Menu mobile"
        >
          {navItems.map((item) => {
            const isActive = activeTab === item.id;
            return (
              <button
                key={item.id}
                type="button"
                onClick={() => setTab(item.id)}
                className={`shrink-0 px-3.5 py-1.5 rounded-full text-xs font-semibold border transition ${
                  isActive
                    ? 'bg-brand border-brand text-sheet'
                    : 'bg-sheet border-line text-ink-2 hover:bg-subtle'
                }`}
              >
                {item.label}
                {item.id === 'grading' && pendingGrading > 0 ? ` (${pendingGrading})` : ''}
              </button>
            );
          })}
        </nav>
      </header>

      {/* Main Content */}
      <main
        className="w-full max-w-[1180px] mx-auto px-4 sm:px-6 lg:px-8 py-5 sm:py-7 flex flex-col gap-5"
        key={activeTab}
      >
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
