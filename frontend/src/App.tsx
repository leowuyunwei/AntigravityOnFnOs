import React, { useCallback, useEffect, useRef, useState } from 'react';
import { Menu, Plus, Sun, Moon, Monitor, X } from 'lucide-react';
import { api } from './api/client';
import { AuthGate } from './components/AuthGate';
import { Sidebar } from './components/Sidebar';
import { ChatView } from './components/ChatView';
import { TerminalView } from './components/TerminalView';
import { SettingsView } from './components/SettingsView';
import { ScopedWorkspaceModal } from './components/ScopedWorkspaceModal';
import { ShortcutsModal } from './components/ShortcutsModal';
import { QuickSearchModal } from './components/QuickSearchModal';
import { resolveNovicePresets, type NovicePresetId } from './utils/modelCatalog';
import type {
  ActiveTab,
  AgyStatus,
  AgyUsage,
  AppSettings,
  AuthStatus,
  ChatSession,
  ModelOption,
  SessionSummary,
  StudyMode,
  TerminalLaunchRequest,
  ThemeMode,
} from './types';

function readInitialTheme(): ThemeMode {
  try {
    const saved = window.localStorage.getItem('agy_theme');
    if (saved === 'dark' || saved === 'light' || saved === 'system') return saved;
  } catch {
    // ignore
  }
  return 'light';
}

function readSystemDark(): boolean {
  try {
    return window.matchMedia('(prefers-color-scheme: dark)').matches;
  } catch {
    return false;
  }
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
  const [systemDark, setSystemDark] = useState<boolean>(readSystemDark);
  const [sidebarCollapsed, setSidebarCollapsed] = useState<boolean>(readInitialSidebarCollapsed);
  const [auth, setAuth] = useState<AuthStatus | null>(null);
  const [activeTab, setActiveTab] = useState<ActiveTab>('chat');
  const [mobileMenuOpen, setMobileMenuOpen] = useState(false);

  const [settings, setSettings] = useState<AppSettings | null>(null);
  const [agyStatus, setAgyStatus] = useState<AgyStatus | null>(null);
  const [models, setModels] = useState<ModelOption[]>([]);
  const [usage, setUsage] = useState<AgyUsage | null>(null);
  const [usageLoading, setUsageLoading] = useState(false);
  const [scopedCreateOpen, setScopedCreateOpen] = useState(false);
  const [shortcutsOpen, setShortcutsOpen] = useState(false);
  const [quickSearchOpen, setQuickSearchOpen] = useState(false);
  const [jumpToMessage, setJumpToMessage] = useState<{
    sessionId: string;
    messageId: string;
    nonce: number;
  } | null>(null);
  const [searchTriggerNonce, setSearchTriggerNonce] = useState(0);
  const [studyEntryNonce, setStudyEntryNonce] = useState(0);
  const [waitingPermCount, setWaitingPermCount] = useState(0);
  const [activeChatStreaming, setActiveChatStreaming] = useState(false);
  const [bgDoneAlert, setBgDoneAlert] = useState(false);
  const [notifyEnabled, setNotifyEnabled] = useState<boolean>(() => {
    try {
      return window.localStorage.getItem('agy_browser_notify') === '1';
    } catch {
      return false;
    }
  });
  const prevRunningCountRef = useRef(0);
  const prevWaitingPermRef = useRef(0);
  const [toast, setToast] = useState<{
    message: string;
    actionLabel?: string;
    onAction?: () => void;
  } | null>(null);
  const toastTimerRef = useRef<number | null>(null);

  const showToast = useCallback(
    (message: string, action?: { label: string; onClick: () => void }) => {
      if (toastTimerRef.current !== null) {
        window.clearTimeout(toastTimerRef.current);
      }
      setToast({
        message,
        actionLabel: action?.label,
        onAction: action?.onClick,
      });
      toastTimerRef.current = window.setTimeout(() => {
        setToast(null);
        toastTimerRef.current = null;
      }, 4500);
    },
    []
  );

  useEffect(() => {
    return () => {
      if (toastTimerRef.current !== null) {
        window.clearTimeout(toastTimerRef.current);
      }
    };
  }, []);

  const [sessions, setSessions] = useState<SessionSummary[]>([]);
  const [activeSession, setActiveSession] = useState<ChatSession | null>(null);
  const [sessionFilter, setSessionFilter] = useState<'active' | 'archived'>('active');
  const [archivedCount, setArchivedCount] = useState(0);

  const [termLaunch, setTermLaunch] = useState<TerminalLaunchRequest | null>(null);

  const activeSessionIdRef = useRef<string | null>(null);
  const sessionFilterRef = useRef<'active' | 'archived'>('active');
  const prevTabRef = useRef<ActiveTab>(activeTab);
  const prevStatusTabRef = useRef<ActiveTab>(activeTab);
  const skipNextTabRefreshRef = useRef(false);
  const selectSeqRef = useRef(0);
  const modelsCountRef = useRef(0);
  const modelsLoadingRef = useRef(false);
  const usageLoadingRef = useRef(false);
  const sidebarSearchRef = useRef<HTMLInputElement | null>(null);

  useEffect(() => {
    activeSessionIdRef.current = activeSession?.id ?? null;
  }, [activeSession?.id]);

  useEffect(() => {
    sessionFilterRef.current = sessionFilter;
  }, [sessionFilter]);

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
    try {
      const mq = window.matchMedia('(prefers-color-scheme: dark)');
      const onChange = (e: MediaQueryListEvent) => setSystemDark(e.matches);
      setSystemDark(mq.matches);
      mq.addEventListener('change', onChange);
      return () => mq.removeEventListener('change', onChange);
    } catch {
      return undefined;
    }
  }, []);

  const resolvedTheme: 'light' | 'dark' =
    theme === 'system' ? (systemDark ? 'dark' : 'light') : theme;

  useEffect(() => {
    document.documentElement.classList.toggle('dark', resolvedTheme === 'dark');
    try {
      window.localStorage.setItem('agy_theme', theme);
    } catch {
      // ignore
    }
  }, [theme, resolvedTheme]);

  useEffect(() => {
    try {
      window.localStorage.setItem('agy_sidebar_collapsed', sidebarCollapsed ? '1' : '0');
    } catch {
      // ignore
    }
  }, [sidebarCollapsed]);

  const toggleTheme = useCallback(() => {
    setTheme((prev) =>
      prev === 'light' ? 'dark' : prev === 'dark' ? 'system' : 'light'
    );
  }, []);

  const loadAuth = useCallback(async () => {
    try {
      const st = await api.authStatus();
      setAuth(st);
    } catch {
      setAuth({ initialized: false, authenticated: false });
    }
  }, []);

  const refreshModels = useCallback(async (force = false) => {
    if (modelsLoadingRef.current && !force) return;
    modelsLoadingRef.current = true;
    try {
      const res = await api.agyModels(force);
      if (Array.isArray(res.models)) {
        setModels(res.models);
      }
    } catch {
      // ignore
    } finally {
      modelsLoadingRef.current = false;
    }
  }, []);

  const refreshUsage = useCallback(async (force = false) => {
    if (usageLoadingRef.current && !force) return;
    usageLoadingRef.current = true;
    setUsageLoading(true);
    try {
      const res = await api.agyUsage(force);
      setUsage(res);
    } catch {
      // ignore
    } finally {
      usageLoadingRef.current = false;
      setUsageLoading(false);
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
      setArchivedCount(sessList.archived_count ?? 0);
      if (agySt.installed) {
        void refreshModels(false);
        if (agySt.authenticated) {
          void refreshUsage(false);
        }
      }

      if (sessList.sessions.length > 0) {
        const seq = ++selectSeqRef.current;
        const first = await api.getSession(sessList.sessions[0].id);
        if (selectSeqRef.current === seq) {
          setActiveSession(first);
        }
      } else {
        setActiveSession(null);
      }
    } catch {
      loadAuth();
    }
  }, [loadAuth, refreshModels, refreshUsage]);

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
          void refreshModels(false);
        }
        if (st.installed && st.authenticated && prev === 'terminal') {
          void refreshUsage(true);
        }
      })
      .catch(() => {});
  }, [auth?.authenticated, activeTab, refreshModels, refreshUsage]);

  const refreshSessionsList = useCallback(async (filterOverride?: 'active' | 'archived') => {
    const f = filterOverride ?? sessionFilterRef.current;
    try {
      const res = await api.listSessions(f);
      setSessions(res.sessions);
      if (typeof res.archived_count === 'number') {
        setArchivedCount(res.archived_count);
      }
      return res.sessions;
    } catch {
      return [];
    }
  }, []);

  const handleChangeSessionFilter = useCallback(
    (next: 'active' | 'archived') => {
      setSessionFilter(next);
      sessionFilterRef.current = next;
      void refreshSessionsList(next);
    },
    [refreshSessionsList]
  );

  // Re-sync the active session and running indicators only when returning to the Chat tab.
  useEffect(() => {
    const prevTab = prevTabRef.current;
    prevTabRef.current = activeTab;
    if (!auth?.authenticated || activeTab !== 'chat' || prevTab === 'chat') return;
    void refreshSessionsList();
    if (skipNextTabRefreshRef.current) {
      skipNextTabRefreshRef.current = false;
      return;
    }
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
    activeSessionIdRef.current = id;
    if (activeTab !== 'chat') {
      skipNextTabRefreshRef.current = true;
      setActiveTab('chat');
    }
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

  const createSessionNow = useCallback(
    async (opts?: {
      title?: string;
      workspace?: string;
      workspaceFolder?: string;
      novicePreset?: NovicePresetId;
      noWorkspace?: boolean;
      studyMode?: StudyMode;
      studyCourse?: string;
      studyExamDate?: string;
      studyExamScope?: string;
    }): Promise<ChatSession | null> => {
      const seq = ++selectSeqRef.current;
      const isNovice = settings?.user_mode === 'novice';
      const effectivePreset = opts?.novicePreset ?? (opts?.studyMode ? 'work' : 'chat');
      const noviceTarget = isNovice
        ? resolveNovicePresets(models)[effectivePreset]
        : null;
      const effectiveNoWorkspace = opts?.studyMode
        ? false
        : opts?.noWorkspace ??
          (isNovice &&
            effectivePreset === 'chat' &&
            opts?.workspaceFolder === undefined &&
            opts?.workspace === undefined);
      try {
        const created = await api.createSession({
          ...(opts?.title ? { title: opts.title } : {}),
          ...(effectiveNoWorkspace
            ? { no_workspace: true }
            : {
                ...(settings?.workspace_scoped
                  ? { workspace_folder: opts?.workspaceFolder ?? '' }
                  : { workspace: opts?.workspace ?? settings?.default_workspace }),
                no_workspace: false,
              }),
          ...(opts?.studyMode ? { study_mode: opts.studyMode } : {}),
          ...(opts?.studyCourse ? { study_course: opts.studyCourse } : {}),
          ...(opts?.studyExamDate ? { study_exam_date: opts.studyExamDate } : {}),
          ...(opts?.studyExamScope ? { study_exam_scope: opts.studyExamScope } : {}),
          ...(isNovice && noviceTarget
            ? {
                model: noviceTarget.model,
                effort: noviceTarget.effort,
                permission_mode: settings?.auto_approve ? 'auto-safe' : 'default',
              }
            : {
                model: settings?.default_model,
                effort: settings?.default_effort,
                permission_mode: settings?.auto_approve
                  ? 'auto-safe'
                  : settings?.default_permission_mode,
              }),
        });
        if (selectSeqRef.current === seq) {
          setActiveSession(created);
        }
        setSessionFilter('active');
        sessionFilterRef.current = 'active';
        await refreshSessionsList('active');
        setActiveTab('chat');
        setMobileMenuOpen(false);
        return created;
      } catch {
        return null;
      }
    },
    [settings, models, refreshSessionsList]
  );

  const handleStartStudy = useCallback(() => {
    activeSessionIdRef.current = null;
    setActiveSession(null);
    setActiveTab('chat');
    setMobileMenuOpen(false);
    setStudyEntryNonce((n) => n + 1);
  }, []);

  const handleNewSessionInWorkspace = useCallback(
    (target: {
      noWorkspace?: boolean;
      workspace?: string;
      workspaceFolder?: string;
      studyCourse?: string;
      studyMode?: StudyMode;
    }) => {
      if (target.noWorkspace) {
        void createSessionNow({ noWorkspace: true, novicePreset: 'chat' });
        return;
      }
      void createSessionNow({
        noWorkspace: false,
        workspace: target.workspace,
        workspaceFolder: target.workspaceFolder,
        studyCourse: target.studyCourse,
        studyMode: target.studyMode,
        novicePreset: target.studyMode ? 'work' : undefined,
      });
    },
    [createSessionNow]
  );

  const handleNewSession = useCallback(() => {
    if (settings?.user_mode === 'novice') {
      void createSessionNow({ novicePreset: 'chat', noWorkspace: true });
      return;
    }
    if (settings?.workspace_scoped) {
      setMobileMenuOpen(false);
      setScopedCreateOpen(true);
      return;
    }
    void createSessionNow();
  }, [settings?.user_mode, settings?.workspace_scoped, createSessionNow]);

  // Global desktop shortcuts: Ctrl/Cmd+Shift+N (new chat), Ctrl/Cmd+K (search sessions)
  useEffect(() => {
    if (!auth?.authenticated) return;
    const handleKeyDown = (e: KeyboardEvent) => {
      const mod = e.metaKey || e.ctrlKey;
      if (!mod) return;
      const key = e.key.toLowerCase();
      if (e.shiftKey && key === 'n') {
        e.preventDefault();
        handleNewSession();
      } else if (!e.shiftKey && key === 'k') {
        e.preventDefault();
        setQuickSearchOpen(true);
      } else if (e.shiftKey && key === 'f') {
        if (activeTab === 'chat') {
          e.preventDefault();
          setSearchTriggerNonce((n) => n + 1);
        }
      } else if (!e.shiftKey && e.key === '/') {
        e.preventDefault();
        setShortcutsOpen((v) => !v);
      }
    };
    window.addEventListener('keydown', handleKeyDown);
    return () => window.removeEventListener('keydown', handleKeyDown);
  }, [auth?.authenticated, activeTab, handleNewSession]);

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

  const handlePinSession = useCallback(
    async (id: string, pinned: boolean) => {
      try {
        const updated = await api.updateSession(id, { pinned });
        if (activeSessionIdRef.current === id) {
          setActiveSession(updated);
        }
        await refreshSessionsList();
        showToast(pinned ? '已置顶会话' : '已取消置顶');
      } catch {
        // ignore
      }
    },
    [refreshSessionsList, showToast]
  );

  const handleArchiveSession = useCallback(
    async (id: string, archived: boolean) => {
      const seq = ++selectSeqRef.current;
      try {
        const updated = await api.updateSession(id, { archived });
        const list = await refreshSessionsList();
        if (selectSeqRef.current !== seq) return;
        const filter = sessionFilterRef.current;
        if (activeSessionIdRef.current === id) {
          if ((archived && filter === 'active') || (!archived && filter === 'archived')) {
            if (list.length > 0) {
              const next = await api.getSession(list[0].id);
              if (selectSeqRef.current === seq) {
                setActiveSession(next);
              }
            } else {
              setActiveSession(null);
            }
          } else {
            setActiveSession(updated);
          }
        }
        if (archived) {
          showToast('已归档会话', {
            label: '撤销',
            onClick: () => void handleArchiveSession(id, false),
          });
        } else {
          showToast('已恢复到活跃会话');
        }
      } catch {
        // ignore
      }
    },
    [refreshSessionsList, showToast]
  );

  const handleClearArchived = useCallback(async () => {
    const seq = ++selectSeqRef.current;
    try {
      const res = await api.clearArchivedSessions();
      if (selectSeqRef.current !== seq) return;
      setArchivedCount(0);
      if (sessionFilterRef.current === 'archived') {
        setSessions([]);
        setActiveSession(null);
      } else {
        await refreshSessionsList();
      }
      showToast(`已清空 ${res.deleted} 条归档会话`);
    } catch {
      // ignore
    }
  }, [refreshSessionsList, showToast]);

  const handleQuickSearch = useCallback(() => {
    setQuickSearchOpen(true);
  }, []);

  const handleSelectSearchHit = useCallback(
    async (sessionId: string, messageId?: string) => {
      await handleSelectSession(sessionId);
      if (messageId) {
        setJumpToMessage({ sessionId, messageId, nonce: Date.now() });
      }
      setMobileMenuOpen(false);
    },
    [handleSelectSession]
  );

  const handleForkSession = useCallback(
    async (id: string, upToMessageId?: string) => {
      const seq = ++selectSeqRef.current;
      try {
        const forked = await api.forkSession(
          id,
          upToMessageId ? { up_to_message_id: upToMessageId } : undefined
        );
        if (selectSeqRef.current === seq) {
          setActiveSession(forked);
        }
        setSessionFilter('active');
        sessionFilterRef.current = 'active';
        await refreshSessionsList('active');
        showToast('已创建分支对话');
      } catch (err) {
        showToast(err instanceof Error ? err.message : '创建分支失败');
      }
    },
    [refreshSessionsList, showToast]
  );

  const handleClearSession = useCallback(
    async (id: string) => {
      try {
        const cleared = await api.clearSession(id);
        if (activeSessionIdRef.current === id) {
          setActiveSession(cleared);
        }
        await refreshSessionsList();
        showToast('已清空对话记录');
      } catch (err) {
        showToast(err instanceof Error ? err.message : '清空失败');
      }
    },
    [refreshSessionsList, showToast]
  );

  const handleDeleteSession = async (id: string) => {
    const seq = ++selectSeqRef.current;
    try {
      await api.deleteSession(id);
      const list = await refreshSessionsList();
      if (selectSeqRef.current !== seq) return;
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
      setActiveChatStreaming(false);
      setWaitingPermCount(0);
      setBgDoneAlert(false);
      setMobileMenuOpen(false);
    }
  };

  const runningCount = sessions.filter((s) => s.running).length;
  const effectiveRunningCount = Math.max(runningCount, activeChatStreaming ? 1 : 0);

  useEffect(() => {
    if (auth?.authenticated && activeChatStreaming) {
      void refreshSessionsList();
    }
  }, [auth?.authenticated, activeChatStreaming, refreshSessionsList]);

  const handleToggleNotify = useCallback(async () => {
    if (notifyEnabled) {
      setNotifyEnabled(false);
      try {
        window.localStorage.setItem('agy_browser_notify', '0');
      } catch {
        // ignore
      }
      showToast('已关闭浏览器后台通知');
      return;
    }
    if (typeof window === 'undefined' || !('Notification' in window)) {
      showToast('当前浏览器不支持桌面通知');
      return;
    }
    let perm = Notification.permission;
    if (perm === 'default') {
      try {
        perm = await Notification.requestPermission();
      } catch {
        perm = 'denied';
      }
    }
    if (perm === 'granted') {
      setNotifyEnabled(true);
      try {
        window.localStorage.setItem('agy_browser_notify', '1');
      } catch {
        // ignore
      }
      showToast('已开启后台任务完成与审批通知');
    } else {
      showToast('通知权限未开启，请在浏览器地址栏中允许通知');
    }
  }, [notifyEnabled, showToast]);

  useEffect(() => {
    const clearAlert = () => {
      if (!document.hidden) setBgDoneAlert(false);
    };
    document.addEventListener('visibilitychange', clearAlert);
    window.addEventListener('focus', clearAlert);
    return () => {
      document.removeEventListener('visibilitychange', clearAlert);
      window.removeEventListener('focus', clearAlert);
    };
  }, []);

  useEffect(() => {
    const prevRun = prevRunningCountRef.current;
    prevRunningCountRef.current = effectiveRunningCount;
    if (prevRun > 0 && effectiveRunningCount === 0 && document.hidden && Boolean(auth?.authenticated)) {
      setBgDoneAlert(true);
      if (notifyEnabled && 'Notification' in window && Notification.permission === 'granted') {
        try {
          new Notification('Antigravity 任务已完成', {
            body: '后台对话任务已执行完毕，点击查看结果',
          });
        } catch {
          // ignore
        }
      }
    }
  }, [effectiveRunningCount, notifyEnabled, auth?.authenticated]);

  useEffect(() => {
    const prevPerm = prevWaitingPermRef.current;
    prevWaitingPermRef.current = waitingPermCount;
    if (prevPerm === 0 && waitingPermCount > 0 && document.hidden && Boolean(auth?.authenticated)) {
      if (notifyEnabled && 'Notification' in window && Notification.permission === 'granted') {
        try {
          new Notification('Antigravity 需要你的确认', {
            body: '有操作被安全策略拦截，等待你确认后继续执行',
          });
        } catch {
          // ignore
        }
      }
    }
  }, [waitingPermCount, notifyEnabled, auth?.authenticated]);

  useEffect(() => {
    if (!auth?.authenticated) {
      document.title = 'Antigravity for fnOS';
      return;
    }
    if (waitingPermCount > 0) {
      document.title = '⚠️ 等待确认 · Antigravity';
    } else if (effectiveRunningCount > 0) {
      document.title = `⏳ 处理中 (${effectiveRunningCount}) · Antigravity`;
    } else if (bgDoneAlert) {
      document.title = '✅ 任务完成 · Antigravity';
    } else {
      document.title = 'Antigravity for fnOS';
    }
  }, [auth?.authenticated, waitingPermCount, effectiveRunningCount, bgDoneAlert]);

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
      <div className="flex shrink-0 items-center gap-2 border-b border-slate-200 bg-white/90 px-3 py-2.5 backdrop-blur-md lg:hidden dark:border-slate-800 dark:bg-slate-900/90">
        <button
          onClick={() => setMobileMenuOpen(true)}
          aria-label="打开菜单"
          className="relative rounded-lg p-1.5 text-slate-600 hover:bg-slate-100 dark:text-slate-300 dark:hover:bg-slate-800"
        >
          <Menu className="h-5 w-5" />
          {effectiveRunningCount > 0 && (
            <span
              title={`${effectiveRunningCount} 个对话正在后台运行`}
              className="absolute top-1 right-1 h-2 w-2 animate-pulse rounded-full bg-indigo-500 ring-2 ring-white dark:ring-slate-900"
            />
          )}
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
          title={
            theme === 'light'
              ? '浅色模式（点击切深色）'
              : theme === 'dark'
                ? '深色模式（点击跟随系统）'
                : '跟随系统（点击切浅色）'
          }
          className="rounded-lg p-1.5 text-slate-600 hover:bg-slate-100 dark:text-slate-300 dark:hover:bg-slate-800"
        >
          {theme === 'light' ? (
            <Sun className="h-4 w-4 text-amber-500" />
          ) : theme === 'dark' ? (
            <Moon className="h-4 w-4 text-indigo-400" />
          ) : (
            <Monitor className="h-4 w-4 text-sky-500 dark:text-sky-400" />
          )}
        </button>
      </div>

      {/* Desktop persistent sidebar + Mobile slide-over drawer */}
      <Sidebar
        activeTab={activeTab}
        onSelectTab={(tab) => {
          if (tab === 'terminal') {
            setTermLaunch(null);
          }
          setActiveTab(tab);
          setMobileMenuOpen(false);
        }}
        sessions={sessions}
        runningCount={effectiveRunningCount}
        activeSessionId={activeSession?.id || null}
        onSelectSession={(id) => {
          handleSelectSession(id);
          setMobileMenuOpen(false);
        }}
        onNewSession={handleNewSession}
        onStartStudy={handleStartStudy}
        onNewSessionInWorkspace={handleNewSessionInWorkspace}
        onRenameSession={handleRenameSession}
        onDeleteSession={handleDeleteSession}
        sessionFilter={sessionFilter}
        archivedCount={archivedCount}
        onChangeSessionFilter={handleChangeSessionFilter}
        onArchiveSession={handleArchiveSession}
        onPinSession={handlePinSession}
        onClearArchived={handleClearArchived}
        onQuickSearch={handleQuickSearch}
        onOpenShortcuts={() => setShortcutsOpen(true)}
        collapsed={sidebarCollapsed}
        onToggleCollapse={() => setSidebarCollapsed((v) => !v)}
        agyStatus={agyStatus}
        usage={usage}
        workspaceScoped={Boolean(settings?.workspace_scoped)}
        workspaceRootName={settings?.workspace_root_name}
        searchInputRef={sidebarSearchRef}
        theme={theme}
        onToggleTheme={toggleTheme}
        onLogout={handleLogout}
        authDisabled={Boolean(settings?.auth_disabled ?? auth.auth_disabled)}
        currentUser={auth.user ?? null}
        isAdmin={isAdmin}
        userMode={settings?.user_mode}
        autoApprove={Boolean(settings?.auto_approve)}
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
            usage={usage}
            usageLoading={usageLoading}
            isAdmin={isAdmin}
            currentUser={auth.user ?? null}
            searchTriggerNonce={searchTriggerNonce}
            studyEntryNonce={studyEntryNonce}
            jumpToMessage={jumpToMessage}
            onRefreshModels={() => void refreshModels(true)}
            onRefreshUsage={() => void refreshUsage(true)}
            onRefreshStatus={async () => {
              try {
                const st = await api.agyStatus();
                setAgyStatus(st);
              } catch {
                // ignore
              }
            }}
            onSessionUpdated={handleSessionUpdated}
            onCreateSession={createSessionNow}
            onRenameSession={handleRenameSession}
            onArchiveSession={handleArchiveSession}
            onPinSession={handlePinSession}
            onForkSession={handleForkSession}
            onClearSession={handleClearSession}
            notifyEnabled={notifyEnabled}
            onToggleNotify={() => void handleToggleNotify()}
            onPendingPermCountChange={setWaitingPermCount}
            onStreamingChange={setActiveChatStreaming}
            onOpenInTerminal={handleOpenInTerminal}
            onGoToSettings={() => isAdmin && setActiveTab('settings')}
            onGoToTerminal={handleOpenLoginTerminal}
          />
        )}

        {isAdmin && activeTab === 'terminal' && (
          <TerminalView
            settings={settings}
            theme={resolvedTheme}
            launchRequest={termLaunch}
            onStatusRefresh={async () => {
              try {
                const st = await api.agyStatus(true);
                setAgyStatus(st);
                if (st.installed) {
                  void refreshModels(true);
                  if (st.authenticated) void refreshUsage(true);
                }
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
            usage={usage}
            usageLoading={usageLoading}
            onRefreshModels={() => void refreshModels(true)}
            onRefreshUsage={() => void refreshUsage(true)}
            onSettingsSaved={setSettings}
            onAgyStatusUpdated={(st) => {
              setAgyStatus(st);
              if (st.installed) {
                void refreshModels(true);
                if (st.authenticated) void refreshUsage(true);
              }
            }}
            onGoToTerminal={handleOpenLoginTerminal}
          />
        )}
      </main>

      <ScopedWorkspaceModal
        open={scopedCreateOpen}
        mode="create"
        onClose={() => setScopedCreateOpen(false)}
        onSelectFolder={async (folderName) => {
          const created = await createSessionNow({ workspaceFolder: folderName });
          if (created) {
            setScopedCreateOpen(false);
          } else {
            throw new Error('创建对话失败，请稍后重试');
          }
        }}
      />

      <QuickSearchModal
        open={quickSearchOpen}
        sessions={sessions}
        isAdmin={isAdmin}
        workspaceScoped={Boolean(settings?.workspace_scoped)}
        onSelectSession={(sid, mid) => void handleSelectSearchHit(sid, mid)}
        onNewSession={handleNewSession}
        onStartStudy={handleStartStudy}
        onGoToTerminal={() => isAdmin && setActiveTab('terminal')}
        onGoToSettings={() => isAdmin && setActiveTab('settings')}
        onOpenShortcuts={() => setShortcutsOpen(true)}
        onClose={() => setQuickSearchOpen(false)}
      />

      <ShortcutsModal
        open={shortcutsOpen}
        workspaceScoped={Boolean(settings?.workspace_scoped)}
        userMode={settings?.user_mode}
        onClose={() => setShortcutsOpen(false)}
      />

      {toast && (
        <div
          role="status"
          aria-live="polite"
          className="ui-fade-up fixed bottom-20 left-1/2 z-50 flex -translate-x-1/2 items-center gap-3 rounded-2xl border border-slate-700/80 bg-slate-900/95 px-4 py-2.5 text-xs text-white shadow-2xl backdrop-blur sm:bottom-6 dark:border-slate-600 dark:bg-slate-800/95"
        >
          <span>{toast.message}</span>
          {toast.actionLabel && toast.onAction && (
            <button
              type="button"
              onClick={() => {
                const fn = toast.onAction;
                if (toastTimerRef.current !== null) {
                  window.clearTimeout(toastTimerRef.current);
                  toastTimerRef.current = null;
                }
                setToast(null);
                fn?.();
              }}
              className="rounded-lg bg-indigo-500 px-2.5 py-1 font-medium text-white transition hover:bg-indigo-400"
            >
              {toast.actionLabel}
            </button>
          )}
          <button
            type="button"
            onClick={() => {
              if (toastTimerRef.current !== null) {
                window.clearTimeout(toastTimerRef.current);
                toastTimerRef.current = null;
              }
              setToast(null);
            }}
            aria-label="关闭提示"
            className="rounded p-0.5 text-slate-400 hover:bg-white/10 hover:text-white"
          >
            <X className="h-3.5 w-3.5" />
          </button>
        </div>
      )}
    </div>
  );
}
