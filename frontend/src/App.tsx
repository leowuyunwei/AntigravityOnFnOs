import React, { useCallback, useEffect, useRef, useState } from 'react';
import { Menu, Plus, Sun, Moon } from 'lucide-react';
import { api } from './api/client';
import { AuthGate } from './components/AuthGate';
import { Sidebar } from './components/Sidebar';
import { ChatView } from './components/ChatView';
import { TerminalView } from './components/TerminalView';
import { SettingsView } from './components/SettingsView';
import type {
  ActiveTab,
  AgyStatus,
  AppSettings,
  AuthStatus,
  ChatSession,
  ModelOption,
  SessionSummary,
  TerminalLaunchRequest,
  ThemeMode,
} from './types';

function readInitialTheme(): ThemeMode {
  try {
    const saved = window.localStorage.getItem('agy_theme');
    if (saved === 'dark' || saved === 'light') return saved;
  } catch {
    // ignore
  }
  return 'light';
}

function readInitialSidebarCollapsed(): boolean {
  try {
    return window.localStorage.getItem('agy_sidebar_collapsed') === '1';
  } catch {
    return false;
  }
}

export default function App() {
  const [theme, setTheme] = useState<ThemeMode>(readInitialTheme);
  const [sidebarCollapsed, setSidebarCollapsed] = useState<boolean>(readInitialSidebarCollapsed);
  const [auth, setAuth] = useState<AuthStatus | null>(null);
  const [activeTab, setActiveTab] = useState<ActiveTab>('chat');
  const [mobileMenuOpen, setMobileMenuOpen] = useState(false);

  const [settings, setSettings] = useState<AppSettings | null>(null);
  const [agyStatus, setAgyStatus] = useState<AgyStatus | null>(null);
  const [models, setModels] = useState<ModelOption[]>([]);

  const [sessions, setSessions] = useState<SessionSummary[]>([]);
  const [activeSession, setActiveSession] = useState<ChatSession | null>(null);

  const [termLaunch, setTermLaunch] = useState<TerminalLaunchRequest | null>(null);

  const activeSessionIdRef = useRef<string | null>(null);
  const prevTabRef = useRef<ActiveTab>(activeTab);
  const prevStatusTabRef = useRef<ActiveTab>(activeTab);
  const selectSeqRef = useRef(0);
  const modelsCountRef = useRef(0);
  const modelsLoadingRef = useRef(false);

  useEffect(() => {
    activeSessionIdRef.current = activeSession?.id ?? null;
  }, [activeSession?.id]);

  useEffect(() => {
    modelsCountRef.current = models.length;
  }, [models.length]);

  const isAdmin = !auth?.user?.from_gateway || auth.user.is_admin;

  useEffect(() => {
    if (auth?.authenticated && !isAdmin && activeTab !== 'chat') {
      setActiveTab('chat');
    }
  }, [auth?.authenticated, isAdmin, activeTab]);

  useEffect(() => {
    document.documentElement.classList.toggle('dark', theme === 'dark');
    try {
      window.localStorage.setItem('agy_theme', theme);
    } catch {
      // ignore
    }
  }, [theme]);

  useEffect(() => {
    try {
      window.localStorage.setItem('agy_sidebar_collapsed', sidebarCollapsed ? '1' : '0');
    } catch {
      // ignore
    }
  }, [sidebarCollapsed]);

  const toggleTheme = useCallback(() => {
    setTheme((prev) => (prev === 'light' ? 'dark' : 'light'));
  }, []);

  const loadAuth = useCallback(async () => {
    try {
      const st = await api.authStatus();
      setAuth(st);
    } catch {
      setAuth({ initialized: false, authenticated: false });
    }
  }, []);

  const refreshModels = useCallback(async () => {
    if (modelsLoadingRef.current) return;
    modelsLoadingRef.current = true;
    try {
      const res = await api.agyModels();
      if (Array.isArray(res.models)) {
        setModels(res.models);
      }
    } catch {
      // ignore
    } finally {
      modelsLoadingRef.current = false;
    }
  }, []);

  const loadAppData = useCallback(async () => {
    try {
      const [cfg, agySt, sessList] = await Promise.all([
        api.getSettings(),
        api.agyStatus(),
        api.listSessions(),
      ]);
      setSettings(cfg);
      setAgyStatus(agySt);
      setSessions(sessList.sessions);
      if (agySt.installed) {
        refreshModels();
      }

      if (sessList.sessions.length > 0) {
        const first = await api.getSession(sessList.sessions[0].id);
        setActiveSession(first);
      } else {
        setActiveSession(null);
      }
    } catch {
      loadAuth();
    }
  }, [loadAuth, refreshModels]);

  useEffect(() => {
    loadAuth();
  }, [loadAuth]);

  useEffect(() => {
    if (auth?.authenticated) {
      loadAppData();
    }
  }, [auth?.authenticated, loadAppData]);

  useEffect(() => {
    const prev = prevStatusTabRef.current;
    prevStatusTabRef.current = activeTab;
    if (!auth?.authenticated || prev === activeTab) return;
    api
      .agyStatus(prev === 'terminal')
      .then((st) => {
        setAgyStatus(st);
        if (st.installed && modelsCountRef.current === 0) {
          refreshModels();
        }
      })
      .catch(() => {});
  }, [auth?.authenticated, activeTab, refreshModels]);

  const refreshSessionsList = useCallback(async () => {
    try {
      const { sessions: list } = await api.listSessions();
      setSessions(list);
    } catch {
      // ignore
    }
  }, []);

  // Re-sync the active session and running indicators only when returning to the Chat tab.
  useEffect(() => {
    const prevTab = prevTabRef.current;
    prevTabRef.current = activeTab;
    if (!auth?.authenticated || activeTab !== 'chat' || prevTab === 'chat') return;
    void refreshSessionsList();
    const sid = activeSessionIdRef.current;
    if (sid) {
      const seq = ++selectSeqRef.current;
      api
        .getSession(sid)
        .then((fresh) => {
          if (selectSeqRef.current === seq) {
            setActiveSession((cur) => (cur?.id === sid ? fresh : cur));
          }
        })
        .catch(() => {});
    }
  }, [auth?.authenticated, activeTab, refreshSessionsList]);

  const handleSelectSession = async (id: string) => {
    const seq = ++selectSeqRef.current;
    try {
      const sess = await api.getSession(id);
      if (selectSeqRef.current === seq) {
        setActiveSession(sess);
      }
    } catch {
      // ignore
    }
  };

  const handleNewSession = async (): Promise<ChatSession | null> => {
    const seq = ++selectSeqRef.current;
    try {
      const created = await api.createSession({
        workspace: settings?.default_workspace,
        model: settings?.default_model,
        effort: settings?.default_effort,
        permission_mode: settings?.default_permission_mode,
      });
      if (selectSeqRef.current === seq) {
        setActiveSession(created);
      }
      await refreshSessionsList();
      setActiveTab('chat');
      setMobileMenuOpen(false);
      return created;
    } catch {
      return null;
    }
  };

  const handleRenameSession = async (id: string, title: string) => {
    try {
      const updated = await api.updateSession(id, { title });
      if (activeSessionIdRef.current === id) {
        setActiveSession(updated);
      }
      await refreshSessionsList();
    } catch {
      // ignore
    }
  };

  const handleDeleteSession = async (id: string) => {
    const seq = ++selectSeqRef.current;
    try {
      await api.deleteSession(id);
      const { sessions: list } = await api.listSessions();
      if (selectSeqRef.current !== seq) return;
      setSessions(list);
      if (activeSessionIdRef.current === id) {
        if (list.length > 0) {
          const next = await api.getSession(list[0].id);
          if (selectSeqRef.current === seq) {
            setActiveSession(next);
          }
        } else {
          setActiveSession(null);
        }
      }
    } catch {
      // ignore
    }
  };

  const handleSessionUpdated = (updated: ChatSession) => {
    setActiveSession(updated);
    refreshSessionsList();
  };

  const handleOpenInTerminal = (workspace: string, conversationId?: string) => {
    setTermLaunch({
      mode: 'agy',
      workspace,
      conversationId,
      nonce: Date.now(),
    });
    setActiveTab('terminal');
    setMobileMenuOpen(false);
  };

  const handleOpenLoginTerminal = () => {
    setTermLaunch({
      mode: 'login',
      workspace: settings?.default_workspace,
      nonce: Date.now(),
    });
    setActiveTab('terminal');
    setMobileMenuOpen(false);
  };

  const handleLogout = async () => {
    try {
      await api.logout();
    } finally {
      setAuth({ initialized: true, authenticated: false });
      setActiveSession(null);
      setSessions([]);
      setMobileMenuOpen(false);
    }
  };

  if (!auth) {
    return (
      <div className="flex h-full items-center justify-center bg-slate-50 text-xs text-slate-500 dark:bg-slate-950 dark:text-slate-400">
        正在加载 Antigravity for fnOS...
      </div>
    );
  }

  if (!auth.authenticated) {
    return (
      <AuthGate
        initialized={auth.initialized}
        theme={theme}
        onToggleTheme={toggleTheme}
        onAuthenticated={() => {
          setAuth((prev) => ({
            initialized: true,
            authenticated: true,
            auth_disabled: prev?.auth_disabled,
            user: prev?.user,
          }));
          void loadAuth();
        }}
      />
    );
  }

  const mobileTitle =
    activeTab === 'chat'
      ? activeSession?.title || 'Antigravity 对话'
      : activeTab === 'terminal'
      ? '内置 Web 终端'
      : '设置中心';

  return (
    <div className="flex h-full w-full flex-col overflow-hidden bg-slate-50 text-slate-900 lg:flex-row dark:bg-slate-950 dark:text-slate-100">
      {/* Mobile / narrow-window top bar (< 1024px) */}
      <div className="flex shrink-0 items-center gap-2 border-b border-slate-200 bg-white px-3 py-2.5 lg:hidden dark:border-slate-800 dark:bg-slate-900">
        <button
          onClick={() => setMobileMenuOpen(true)}
          aria-label="打开菜单"
          className="rounded-lg p-1.5 text-slate-600 hover:bg-slate-100 dark:text-slate-300 dark:hover:bg-slate-800"
        >
          <Menu className="h-5 w-5" />
        </button>

        <img src="./icon.png" alt="Antigravity" className="h-5 w-5 shrink-0 object-contain" />
        <span className="min-w-0 flex-1 truncate text-sm font-semibold text-slate-900 dark:text-white">
          {mobileTitle}
        </span>

        {activeTab === 'chat' && (
          <button
            onClick={handleNewSession}
            title="新建对话"
            className="rounded-lg p-1.5 text-slate-600 hover:bg-slate-100 dark:text-slate-300 dark:hover:bg-slate-800"
          >
            <Plus className="h-5 w-5" />
          </button>
        )}

        <button
          onClick={toggleTheme}
          title={theme === 'light' ? '深色模式' : '浅色模式'}
          className="rounded-lg p-1.5 text-slate-600 hover:bg-slate-100 dark:text-slate-300 dark:hover:bg-slate-800"
        >
          {theme === 'light' ? (
            <Moon className="h-4 w-4" />
          ) : (
            <Sun className="h-4 w-4 text-amber-400" />
          )}
        </button>
      </div>

      {/* Desktop persistent sidebar + Mobile slide-over drawer */}
      <Sidebar
        activeTab={activeTab}
        onSelectTab={(tab) => {
          setActiveTab(tab);
          setMobileMenuOpen(false);
        }}
        sessions={sessions}
        activeSessionId={activeSession?.id || null}
        onSelectSession={(id) => {
          handleSelectSession(id);
          setMobileMenuOpen(false);
        }}
        onNewSession={handleNewSession}
        onRenameSession={handleRenameSession}
        onDeleteSession={handleDeleteSession}
        collapsed={sidebarCollapsed}
        onToggleCollapse={() => setSidebarCollapsed((v) => !v)}
        agyStatus={agyStatus}
        theme={theme}
        onToggleTheme={toggleTheme}
        onLogout={handleLogout}
        authDisabled={Boolean(settings?.auth_disabled ?? auth.auth_disabled)}
        currentUser={auth.user ?? null}
        isAdmin={isAdmin}
        mobileOpen={mobileMenuOpen}
        onCloseMobile={() => setMobileMenuOpen(false)}
      />

      <main className="min-h-0 min-w-0 flex-1 overflow-hidden">
        {activeTab === 'chat' && (
          <ChatView
            session={activeSession}
            settings={settings}
            agyStatus={agyStatus}
            models={models}
            isAdmin={isAdmin}
            onRefreshModels={refreshModels}
            onRefreshStatus={async () => {
              try {
                const st = await api.agyStatus();
                setAgyStatus(st);
              } catch {
                // ignore
              }
            }}
            onSessionUpdated={handleSessionUpdated}
            onCreateSession={handleNewSession}
            onOpenInTerminal={handleOpenInTerminal}
            onGoToSettings={() => isAdmin && setActiveTab('settings')}
            onGoToTerminal={handleOpenLoginTerminal}
          />
        )}

        {isAdmin && activeTab === 'terminal' && (
          <TerminalView
            settings={settings}
            theme={theme}
            launchRequest={termLaunch}
            onStatusRefresh={async () => {
              try {
                const st = await api.agyStatus(true);
                setAgyStatus(st);
                if (st.installed) refreshModels();
              } catch {
                // ignore
              }
            }}
          />
        )}

        {isAdmin && activeTab === 'settings' && (
          <SettingsView
            settings={settings}
            agyStatus={agyStatus}
            models={models}
            onRefreshModels={refreshModels}
            onSettingsSaved={setSettings}
            onAgyStatusUpdated={(st) => {
              setAgyStatus(st);
              if (st.installed) refreshModels();
            }}
            onGoToTerminal={handleOpenLoginTerminal}
          />
        )}
      </main>
    </div>
  );
}
