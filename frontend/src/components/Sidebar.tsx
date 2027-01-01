import React, { useEffect, useMemo, useRef, useState } from 'react';
import {
  MessageSquare,
  Terminal,
  Settings,
  Plus,
  Trash2,
  LogOut,
  CheckCircle2,
  AlertCircle,
  Globe,
  Sun,
  Moon,
  Monitor,
  X,
  Loader2,
  User,
  Search,
  Pencil,
  PanelLeftClose,
  PanelLeftOpen,
  Archive,
  ArchiveRestore,
  Pin,
  PinOff,
  Keyboard,
  ShieldCheck,
  GraduationCap,
  FolderOpen,
  Clock,
  ChevronDown,
  ChevronRight,
  MessageCircle,
} from 'lucide-react';
import type {
  ActiveTab,
  AgyStatus,
  AgyUsage,
  CurrentUser,
  SessionSummary,
  StudyMode,
  ThemeMode,
  UserMode,
} from '../types';
import { WeChatIcon, TelegramIcon } from './ChannelIcons';
import { formatGroupTooltip, getGroupShortName, getQuotaTone, pickTightestBucket } from '../utils/quota';

interface SidebarProps {
  activeTab: ActiveTab;
  onSelectTab: (tab: ActiveTab) => void;
  sessions: SessionSummary[];
  runningCount?: number;
  activeSessionId: string | null;
  onSelectSession: (id: string) => void;
  onNewSession: () => void;
  onStartStudy?: () => void;
  onNewSessionInWorkspace?: (target: {
    noWorkspace?: boolean;
    workspace?: string;
    workspaceFolder?: string;
    studyCourse?: string;
    studyMode?: StudyMode;
  }) => void;
  onRenameSession: (id: string, title: string) => Promise<void>;
  onDeleteSession: (id: string) => void;
  sessionFilter?: 'active' | 'archived';
  archivedCount?: number;
  onChangeSessionFilter?: (filter: 'active' | 'archived') => void;
  onArchiveSession?: (id: string, archived: boolean) => Promise<void>;
  onPinSession?: (id: string, pinned: boolean) => Promise<void>;
  onClearArchived?: () => Promise<void>;
  onQuickSearch?: () => void;
  onOpenShortcuts?: () => void;
  collapsed?: boolean;
  onToggleCollapse?: () => void;
  agyStatus: AgyStatus | null;
  usage?: AgyUsage | null;
  workspaceScoped?: boolean;
  workspaceRootName?: string;
  searchInputRef?: React.RefObject<HTMLInputElement | null>;
  theme: ThemeMode;
  onToggleTheme: () => void;
  onLogout: () => void;
  authDisabled: boolean;
  currentUser?: CurrentUser | null;
  isAdmin?: boolean;
  userMode?: UserMode;
  autoApprove?: boolean;
  mobileOpen: boolean;
  onCloseMobile: () => void;
}

type DateGroupKey = 'pinned' | 'today' | 'week' | 'earlier';

const DATE_GROUP_LABELS: Record<DateGroupKey, string> = {
  pinned: '已置顶',
  today: '今天',
  week: '最近 7 天',
  earlier: '更早',
};

function getSessionDisplayParts(sess: SessionSummary) {
  const rawTitle = sess.title || '新对话';
  const isQQSession = sess.channel === 'qq' || rawTitle.startsWith('[QQ] ');
  const isWeChatSession = sess.channel === 'wechat' || rawTitle.startsWith('[微信] ');
  const isTelegramSession = sess.channel === 'telegram' || rawTitle.startsWith('[TG] ');
  const displayTitle = isQQSession
    ? rawTitle.replace(/^\[QQ\]\s*/, '') || '新对话'
    : isWeChatSession
      ? rawTitle.replace(/^\[微信\]\s*/, '') || '新对话'
      : isTelegramSession
        ? rawTitle.replace(/^\[TG\]\s*/, '') || '新对话'
        : rawTitle;
  return { rawTitle, displayTitle, isQQSession, isWeChatSession, isTelegramSession };
}

function getDateGroup(iso?: string): DateGroupKey {
  if (!iso) return 'earlier';
  const ts = Date.parse(iso);
  if (Number.isNaN(ts)) return 'earlier';
  const now = new Date();
  const todayStart = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime();
  if (ts >= todayStart) return 'today';
  const weekStart = todayStart - 6 * 24 * 60 * 60 * 1000;
  if (ts >= weekStart) return 'week';
  return 'earlier';
}

function formatRelativeTime(iso?: string): string {
  if (!iso) return '';
  const ts = Date.parse(iso);
  if (Number.isNaN(ts)) return '';
  const now = new Date();
  const diffSec = Math.floor((now.getTime() - ts) / 1000);
  if (diffSec < 60) return '刚刚';
  if (diffSec < 3600) return `${Math.floor(diffSec / 60)}分钟前`;
  const todayStart = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime();
  if (ts >= todayStart) return `${Math.floor(diffSec / 3600)}小时前`;
  const yesterdayStart = todayStart - 86400000;
  if (ts >= yesterdayStart) return '昨天';
  const d = new Date(ts);
  return `${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
}

function formatSessionWorkspaceSub(
  sess: SessionSummary,
  isNovice: boolean,
  workspaceScoped: boolean,
  workspaceRootName?: string
): string {
  if (sess.no_workspace) return '纯对话';
  if (workspaceScoped) return sess.workspace_label || workspaceRootName || '';
  if (isNovice && sess.workspace) {
    const parts = sess.workspace.split('/').filter(Boolean);
    return parts[parts.length - 1] || sess.workspace;
  }
  return sess.workspace || '';
}

const QQPenguinIcon: React.FC<{ className?: string }> = ({ className = 'h-4 w-4' }) => (
  <svg
    viewBox="0 0 24 24"
    fill="none"
    xmlns="http://www.w3.org/2000/svg"
    className={className}
    aria-label="QQ 会话"
  >
    <path
      d="M12 2.2C8.35 2.2 6.45 4.85 6.45 8.15C6.45 8.85 6.55 9.5 6.72 10.1C5.4 11.45 4.25 13.5 4.25 15.35C4.25 16.45 4.78 16.95 5.38 16.65C5.9 16.4 6.32 15.7 6.6 15.05C6.9 16.25 7.5 17.3 8.38 18.08C7.42 18.52 6.65 19.22 6.65 19.95C6.65 20.78 7.82 21.35 9.5 21.35C10.55 21.35 11.42 21.05 12 20.62C12.58 21.05 13.45 21.35 14.5 21.35C16.18 21.35 17.35 20.78 17.35 19.95C17.35 19.22 16.58 18.52 15.62 18.08C16.5 17.3 17.1 16.25 17.4 15.05C17.68 15.7 18.1 16.4 18.62 16.65C19.22 16.95 19.75 16.45 19.75 15.35C19.75 13.5 18.6 11.45 17.28 10.1C17.45 9.5 17.55 8.85 17.55 8.15C17.55 4.85 15.65 2.2 12 2.2Z"
      fill="#12B7F5"
    />
  </svg>
);

export const Sidebar: React.FC<SidebarProps> = ({
  activeTab,
  onSelectTab,
  sessions,
  runningCount = 0,
  activeSessionId,
  onSelectSession,
  onNewSession,
  onStartStudy,
  onNewSessionInWorkspace,
  onRenameSession,
  onDeleteSession,
  sessionFilter = 'active',
  archivedCount = 0,
  onChangeSessionFilter,
  onArchiveSession,
  onPinSession,
  onClearArchived,
  onQuickSearch,
  onOpenShortcuts,
  collapsed = false,
  onToggleCollapse,
  agyStatus,
  usage,
  workspaceScoped = false,
  workspaceRootName,
  searchInputRef,
  theme,
  onToggleTheme,
  onLogout,
  authDisabled,
  currentUser,
  isAdmin = true,
  userMode = 'expert',
  autoApprove = false,
  mobileOpen,
  onCloseMobile,
}) => {
  const isNovice = userMode === 'novice';
  const [searchQuery, setSearchQuery] = useState('');
  const [channelFilter, setChannelFilter] = useState<'all' | 'web' | 'qq' | 'wechat' | 'telegram'>('all');
  const [groupBy, setGroupBy] = useState<'workspace' | 'time'>(() => {
    try {
      const saved = window.localStorage.getItem('agy_sidebar_group_by');
      if (saved === 'time' || saved === 'workspace') return saved;
    } catch {
      // ignore
    }
    return 'workspace';
  });
  const [collapsedGroups, setCollapsedGroups] = useState<Record<string, boolean>>(() => {
    try {
      const saved = window.localStorage.getItem('agy_sidebar_collapsed_ws_groups');
      if (saved) {
        const parsed = JSON.parse(saved);
        if (parsed && typeof parsed === 'object') return parsed as Record<string, boolean>;
      }
    } catch {
      // ignore
    }
    return {};
  });
  const [editingId, setEditingId] = useState<string | null>(null);
  const [editingTitle, setEditingTitle] = useState('');
  const [confirmDeleteId, setConfirmDeleteId] = useState<string | null>(null);
  const [confirmClearArchived, setConfirmClearArchived] = useState(false);

  const editInputRef = useRef<HTMLInputElement | null>(null);
  const renameCommittedRef = useRef(false);
  const confirmTimerRef = useRef<number | null>(null);

  const clearConfirmTimer = () => {
    if (confirmTimerRef.current !== null) {
      window.clearTimeout(confirmTimerRef.current);
      confirmTimerRef.current = null;
    }
  };

  useEffect(() => {
    return () => {
      clearConfirmTimer();
    };
  }, []);

  useEffect(() => {
    if (!mobileOpen) return;
    const handleKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onCloseMobile();
    };
    window.addEventListener('keydown', handleKey);
    return () => window.removeEventListener('keydown', handleKey);
  }, [mobileOpen, onCloseMobile]);

  useEffect(() => {
    clearConfirmTimer();
    setEditingId(null);
    setEditingTitle('');
    setConfirmDeleteId(null);
    setChannelFilter('all');
  }, [sessionFilter]);

  useEffect(() => {
    if (editingId && editInputRef.current) {
      editInputRef.current.focus();
      editInputRef.current.select();
    }
  }, [editingId]);

  const startRename = (sess: SessionSummary) => {
    clearConfirmTimer();
    setConfirmDeleteId(null);
    renameCommittedRef.current = false;
    setEditingId(sess.id);
    setEditingTitle(sess.title || '');
  };

  const cancelRename = () => {
    renameCommittedRef.current = true;
    setEditingId(null);
    setEditingTitle('');
  };

  const commitRename = async (sess: SessionSummary) => {
    if (renameCommittedRef.current) return;
    renameCommittedRef.current = true;
    const trimmed = editingTitle.trim();
    const prev = (sess.title || '').trim();
    setEditingId(null);
    setEditingTitle('');
    if (!trimmed || trimmed === prev) return;
    await onRenameSession(sess.id, trimmed);
  };

  const requestDelete = (id: string) => {
    clearConfirmTimer();
    setEditingId(null);
    setConfirmDeleteId(id);
    confirmTimerRef.current = window.setTimeout(() => {
      setConfirmDeleteId((cur) => (cur === id ? null : cur));
      confirmTimerRef.current = null;
    }, 3500);
  };

  const cancelDelete = () => {
    clearConfirmTimer();
    setConfirmDeleteId(null);
  };

  const confirmDelete = (id: string) => {
    clearConfirmTimer();
    setConfirmDeleteId(null);
    onDeleteSession(id);
  };

  const availableChannels = useMemo(() => {
    let hasQQ = false;
    let hasWeChat = false;
    let hasTelegram = false;
    for (const sess of sessions) {
      const { isQQSession, isWeChatSession, isTelegramSession } = getSessionDisplayParts(sess);
      if (isQQSession) hasQQ = true;
      else if (isWeChatSession) hasWeChat = true;
      else if (isTelegramSession) hasTelegram = true;
    }
    return { hasQQ, hasWeChat, hasTelegram, hasAnyBot: hasQQ || hasWeChat || hasTelegram };
  }, [sessions]);

  useEffect(() => {
    if (channelFilter === 'qq' && !availableChannels.hasQQ) setChannelFilter('all');
    else if (channelFilter === 'wechat' && !availableChannels.hasWeChat) setChannelFilter('all');
    else if (channelFilter === 'telegram' && !availableChannels.hasTelegram) setChannelFilter('all');
  }, [channelFilter, availableChannels]);

  const handleChangeGroupBy = (next: 'workspace' | 'time') => {
    setGroupBy(next);
    try {
      window.localStorage.setItem('agy_sidebar_group_by', next);
    } catch {
      // ignore
    }
  };

  const toggleGroupCollapsed = (key: string) => {
    setCollapsedGroups((prev) => {
      const next = { ...prev, [key]: !prev[key] };
      try {
        window.localStorage.setItem('agy_sidebar_collapsed_ws_groups', JSON.stringify(next));
      } catch {
        // ignore
      }
      return next;
    });
  };

  const filteredSessions = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    return sessions.filter((sess) => {
      const { rawTitle, displayTitle, isQQSession, isWeChatSession, isTelegramSession } =
        getSessionDisplayParts(sess);
      if (channelFilter !== 'all') {
        if (channelFilter === 'qq' && !isQQSession) return false;
        if (channelFilter === 'wechat' && !isWeChatSession) return false;
        if (channelFilter === 'telegram' && !isTelegramSession) return false;
        if (channelFilter === 'web' && (isQQSession || isWeChatSession || isTelegramSession)) {
          return false;
        }
      }
      if (!q) return true;
      const subText = formatSessionWorkspaceSub(sess, isNovice, workspaceScoped, workspaceRootName);
      return (
        displayTitle.toLowerCase().includes(q) ||
        rawTitle.toLowerCase().includes(q) ||
        subText.toLowerCase().includes(q) ||
        (sess.study_course || '').toLowerCase().includes(q) ||
        (!sess.no_workspace &&
          (workspaceScoped
            ? (sess.workspace_label || workspaceRootName || '').toLowerCase().includes(q)
            : (sess.workspace || '').toLowerCase().includes(q)))
      );
    });
  }, [sessions, searchQuery, channelFilter, isNovice, workspaceScoped, workspaceRootName]);

  const groupedSessions = useMemo(() => {
    const groups: Record<DateGroupKey, SessionSummary[]> = {
      pinned: [],
      today: [],
      week: [],
      earlier: [],
    };
    for (const sess of filteredSessions) {
      if (sessionFilter === 'active' && sess.pinned) {
        groups.pinned.push(sess);
      } else {
        groups[getDateGroup(sess.updated_at || sess.created_at)].push(sess);
      }
    }

    return (['pinned', 'today', 'week', 'earlier'] as DateGroupKey[])
      .filter((key) => groups[key].length > 0)
      .map((key) => ({ key, label: DATE_GROUP_LABELS[key], items: groups[key] }));
  }, [filteredSessions, sessionFilter]);

  const workspaceGroups = useMemo(() => {
    interface WSGroup {
      key: string;
      label: string;
      tooltip: string;
      kind: 'chat' | 'study' | 'folder';
      items: SessionSummary[];
      hasPinned: boolean;
      latestTs: number;
      rawWorkspace?: string;
      workspaceFolder?: string;
      studyCourse?: string;
      studyMode?: StudyMode;
    }

    const map = new Map<string, WSGroup>();
    const rootFallback = workspaceRootName || '我的工作区';

    for (const sess of filteredSessions) {
      let key: string;
      let label: string;
      let tooltip: string;
      let kind: 'chat' | 'study' | 'folder' = 'folder';
      let rawWorkspace: string | undefined;
      let workspaceFolder: string | undefined;

      if (sess.no_workspace) {
        key = '__no_workspace__';
        label = '纯对话（无工作区）';
        tooltip = '未关联本地或 NAS 文件夹的纯对话会话';
        kind = 'chat';
      } else if (workspaceScoped) {
        const wsLabel = (sess.workspace_label || rootFallback).trim();
        key = `scoped:${wsLabel}`;
        tooltip = wsLabel;
        if (wsLabel.includes(' / ')) {
          const parts = wsLabel.split(' / ');
          const sub = parts.slice(1).join(' / ');
          label = sub;
          workspaceFolder = sub;
        } else {
          label = `${wsLabel} (根目录)`;
          workspaceFolder = '';
        }
      } else {
        const norm = (sess.workspace || '/').replace(/\/+$/, '') || '/';
        key = `abs:${norm}`;
        tooltip = norm;
        rawWorkspace = norm;
        const parts = norm.split('/').filter(Boolean);
        label = parts[parts.length - 1] || norm;
      }

      if (sess.study_mode && kind !== 'chat') {
        kind = 'study';
      }

      const ts = Date.parse(sess.updated_at || sess.created_at || '') || 0;
      const existing = map.get(key);
      if (existing) {
        existing.items.push(sess);
        if (sess.pinned && sessionFilter === 'active') existing.hasPinned = true;
        if (ts > existing.latestTs) existing.latestTs = ts;
        if (sess.study_mode && existing.kind !== 'chat') {
          existing.kind = 'study';
          if (!existing.studyCourse && sess.study_course) existing.studyCourse = sess.study_course;
          if (!existing.studyMode) existing.studyMode = sess.study_mode;
        }
      } else {
        map.set(key, {
          key,
          label,
          tooltip,
          kind,
          items: [sess],
          hasPinned: Boolean(sess.pinned && sessionFilter === 'active'),
          latestTs: ts,
          rawWorkspace,
          workspaceFolder,
          studyCourse: sess.study_course,
          studyMode: sess.study_mode,
        });
      }
    }

    const list = Array.from(map.values());

    // Disambiguate unscoped folders that share the same basename.
    if (!workspaceScoped) {
      const labelCounts = new Map<string, number>();
      for (const g of list) {
        if (g.rawWorkspace) {
          labelCounts.set(g.label, (labelCounts.get(g.label) || 0) + 1);
        }
      }
      for (const g of list) {
        if (g.rawWorkspace && (labelCounts.get(g.label) || 0) > 1) {
          const parts = g.rawWorkspace.split('/').filter(Boolean);
          if (parts.length >= 2) {
            g.label = `${parts[parts.length - 2]}/${parts[parts.length - 1]}`;
          }
        }
      }
    }

    for (const g of list) {
      g.items.sort((a, b) => {
        if (sessionFilter === 'active' && Boolean(a.pinned) !== Boolean(b.pinned)) {
          return a.pinned ? -1 : 1;
        }
        const ta = Date.parse(a.updated_at || a.created_at || '') || 0;
        const tb = Date.parse(b.updated_at || b.created_at || '') || 0;
        return tb - ta;
      });
    }

    list.sort((a, b) => {
      if (a.hasPinned !== b.hasPinned) return a.hasPinned ? -1 : 1;
      return b.latestTs - a.latestTs;
    });

    return list;
  }, [filteredSessions, sessionFilter, workspaceScoped, workspaceRootName]);

  const renderSidebarBody = (attachSearchRef: boolean) => (
    <aside className="flex h-full w-72 max-w-[82vw] shrink-0 flex-col border-r border-slate-200 bg-white lg:w-64 dark:border-slate-800/90 dark:bg-slate-900/95">
      {/* Brand */}
      <div className="flex items-center gap-2.5 border-b border-slate-200 px-4 py-3.5 dark:border-slate-800">
        <div className="flex h-8 w-8 items-center justify-center rounded-lg border border-slate-200 bg-white p-1 shadow-xs dark:border-slate-700 dark:bg-slate-800">
          <img src="./icon.png" alt="Antigravity" className="h-full w-full object-contain" />
        </div>
        <div className="min-w-0 flex-1">
          <div className="truncate text-sm font-semibold text-slate-900 dark:text-white">
            Antigravity
          </div>
          <div className="text-[11px] text-slate-500 dark:text-slate-400">
            {isNovice ? '智能助手 · v0.1.52' : 'fnOS 工作台 · v0.1.52'}
          </div>
        </div>
        {onToggleCollapse && (
          <button
            type="button"
            onClick={onToggleCollapse}
            title="收起侧栏"
            aria-label="收起侧栏"
            className="hidden rounded-lg p-1 text-slate-400 transition hover:bg-slate-100 hover:text-slate-700 lg:flex dark:hover:bg-slate-800 dark:hover:text-white"
          >
            <PanelLeftClose className="h-4 w-4" />
          </button>
        )}
        <button
          onClick={onCloseMobile}
          aria-label="关闭菜单"
          className="rounded-lg p-1 text-slate-400 hover:bg-slate-100 hover:text-slate-700 lg:hidden dark:hover:bg-slate-800 dark:hover:text-white"
        >
          <X className="h-4 w-4" />
        </button>
      </div>

      {/* Primary navigation (admin) or prominent New Chat CTA (non-admin) */}
      {isAdmin ? (
        <nav className="space-y-1 p-2.5">
          <button
            onClick={() => onSelectTab('chat')}
            className={`relative flex w-full items-center gap-2.5 rounded-xl px-3 py-2.5 text-sm font-medium transition md:py-2 ${
              activeTab === 'chat'
                ? 'bg-indigo-50 text-indigo-700 dark:bg-indigo-600/20 dark:text-indigo-300'
                : 'text-slate-600 hover:bg-slate-100 hover:text-slate-900 dark:text-slate-300 dark:hover:bg-slate-800/70 dark:hover:text-white'
            }`}
          >
            {activeTab === 'chat' && (
              <span className="absolute top-2 bottom-2 left-0 w-1 rounded-r-full bg-indigo-500 dark:bg-indigo-400" />
            )}
            <MessageSquare className="h-4 w-4" />
            <span>Web Chat 对话</span>
          </button>

          <button
            onClick={() => onSelectTab('terminal')}
            className={`relative flex w-full items-center gap-2.5 rounded-xl px-3 py-2.5 text-sm font-medium transition md:py-2 ${
              activeTab === 'terminal'
                ? 'bg-indigo-50 text-indigo-700 dark:bg-indigo-600/20 dark:text-indigo-300'
                : 'text-slate-600 hover:bg-slate-100 hover:text-slate-900 dark:text-slate-300 dark:hover:bg-slate-800/70 dark:hover:text-white'
            }`}
          >
            {activeTab === 'terminal' && (
              <span className="absolute top-2 bottom-2 left-0 w-1 rounded-r-full bg-indigo-500 dark:bg-indigo-400" />
            )}
            <Terminal className="h-4 w-4" />
            <span>内置 Web 终端</span>
          </button>

          <button
            onClick={() => onSelectTab('settings')}
            className={`relative flex w-full items-center gap-2.5 rounded-xl px-3 py-2.5 text-sm font-medium transition md:py-2 ${
              activeTab === 'settings'
                ? 'bg-indigo-50 text-indigo-700 dark:bg-indigo-600/20 dark:text-indigo-300'
                : 'text-slate-600 hover:bg-slate-100 hover:text-slate-900 dark:text-slate-300 dark:hover:bg-slate-800/70 dark:hover:text-white'
            }`}
          >
            {activeTab === 'settings' && (
              <span className="absolute top-2 bottom-2 left-0 w-1 rounded-r-full bg-indigo-500 dark:bg-indigo-400" />
            )}
            <Settings className="h-4 w-4" />
            <span>设置中心</span>
          </button>
        </nav>
      ) : (
        <div className="grid grid-cols-[1fr_auto] gap-1.5 p-2.5">
          <button
            type="button"
            onClick={onNewSession}
            title="新建对话 (Ctrl/Cmd+Shift+N)"
            className="flex items-center justify-center gap-1.5 rounded-xl bg-indigo-600 px-3 py-2.5 text-sm font-medium text-white shadow-xs transition hover:bg-indigo-500 active:scale-[0.99]"
          >
            <Plus className="h-4 w-4 shrink-0" />
            <span>新建对话</span>
          </button>
          {onStartStudy && (
            <button
              type="button"
              onClick={onStartStudy}
              title="进入学习模式（按课程整理教材 · 探索与考前复习）"
              className="flex items-center justify-center gap-1 rounded-xl border border-emerald-200 bg-emerald-50 px-3 py-2.5 text-xs font-semibold text-emerald-700 shadow-2xs transition hover:border-emerald-300 hover:bg-emerald-100/80 dark:border-emerald-500/30 dark:bg-emerald-500/15 dark:text-emerald-300"
            >
              <GraduationCap className="h-4 w-4 shrink-0" />
              <span>学习</span>
            </button>
          )}
        </div>
      )}

      {/* Current NAS user indicator (shown when accessed through fnOS unified gateway) */}
      {currentUser?.from_gateway && (
        <div className="px-3 pb-1 pt-2">
          <div
            title="当前仅显示此飞牛 NAS 账户下的历史会话"
            className="flex items-center gap-1.5 rounded-xl border border-slate-200/80 bg-slate-50 px-2.5 py-1.5 text-[11px] text-slate-600 dark:border-slate-800 dark:bg-slate-950/70 dark:text-slate-300"
          >
            <User className="h-3.5 w-3.5 shrink-0 text-indigo-500 dark:text-indigo-400" />
            <span className="min-w-0 flex-1 truncate font-medium">
              {currentUser.username || (currentUser.uid ? `UID ${currentUser.uid}` : currentUser.id)}
            </span>
            {currentUser.is_admin && (
              <span className="shrink-0 rounded bg-indigo-100 px-1.5 py-0.5 text-[10px] font-medium text-indigo-700 dark:bg-indigo-500/20 dark:text-indigo-300">
                管理员
              </span>
            )}
          </div>
        </div>
      )}

      {/* Sessions list */}
      <div className="flex items-center justify-between gap-1.5 border-t border-slate-200 px-3.5 pb-1.5 pt-3 dark:border-slate-800/80">
        <div className="flex min-w-0 items-center gap-1.5">
          <span className="text-[11px] font-semibold uppercase tracking-wider text-slate-400 dark:text-slate-500">
            历史会话
          </span>
          {!isAdmin && (
            <span className="rounded-full bg-slate-100 px-1.5 py-0.5 text-[10px] font-medium text-slate-500 tabular-nums dark:bg-slate-800 dark:text-slate-400">
              {sessions.length}
            </span>
          )}
        </div>
        <div className="flex shrink-0 items-center gap-1">
          {sessions.length > 0 && (
            <div
              role="group"
              aria-label="会话分组方式"
              className="inline-flex rounded-lg border border-slate-200/80 bg-slate-100/80 p-0.5 text-[10px] dark:border-slate-800 dark:bg-slate-950/70"
            >
              <button
                type="button"
                onClick={() => handleChangeGroupBy('workspace')}
                title="按工作区/课程分类"
                className={`inline-flex items-center gap-0.5 rounded-md px-1.5 py-0.5 font-medium transition ${
                  groupBy === 'workspace'
                    ? 'bg-white text-slate-800 shadow-2xs dark:bg-slate-800 dark:text-white'
                    : 'text-slate-400 hover:text-slate-700 dark:text-slate-500 dark:hover:text-slate-300'
                }`}
              >
                <FolderOpen className="h-3 w-3" />
                <span>目录</span>
              </button>
              <button
                type="button"
                onClick={() => handleChangeGroupBy('time')}
                title="按时间排序"
                className={`inline-flex items-center gap-0.5 rounded-md px-1.5 py-0.5 font-medium transition ${
                  groupBy === 'time'
                    ? 'bg-white text-slate-800 shadow-2xs dark:bg-slate-800 dark:text-white'
                    : 'text-slate-400 hover:text-slate-700 dark:text-slate-500 dark:hover:text-slate-300'
                }`}
              >
                <Clock className="h-3 w-3" />
                <span>时间</span>
              </button>
            </div>
          )}
          {isAdmin && onStartStudy && (
            <button
              type="button"
              onClick={onStartStudy}
              title="进入学习模式"
              className="flex items-center justify-center rounded-lg bg-emerald-50 p-1 text-emerald-700 transition hover:bg-emerald-600 hover:text-white dark:bg-emerald-500/15 dark:text-emerald-300"
            >
              <GraduationCap className="h-3.5 w-3.5" />
            </button>
          )}
          {isAdmin && (
            <button
              onClick={onNewSession}
              title="新建对话 (Ctrl/Cmd+Shift+N)"
              className="flex items-center gap-0.5 rounded-lg bg-slate-100 px-1.5 py-1 text-[11px] font-medium text-slate-700 transition hover:bg-indigo-600 hover:text-white dark:bg-slate-800 dark:text-slate-200"
            >
              <Plus className="h-3 w-3" />
              <span>新建</span>
            </button>
          )}
        </div>
      </div>

      {onChangeSessionFilter && (!isNovice || archivedCount > 0 || sessionFilter === 'archived') && (
        <div className="space-y-1.5 px-2.5 pb-1.5">
          <div className="grid grid-cols-2 gap-1 rounded-xl border border-slate-200/80 bg-slate-100/80 p-0.5 text-[11px] font-medium dark:border-slate-800 dark:bg-slate-950/70">
            <button
              type="button"
              onClick={() => {
                setConfirmClearArchived(false);
                onChangeSessionFilter('active');
              }}
              className={`rounded-lg py-1 transition ${
                sessionFilter === 'active'
                  ? 'bg-white text-slate-900 shadow-2xs dark:bg-slate-800 dark:text-white'
                  : 'text-slate-500 hover:text-slate-700 dark:text-slate-400 dark:hover:text-slate-200'
              }`}
            >
              活跃
            </button>
            <button
              type="button"
              onClick={() => onChangeSessionFilter('archived')}
              className={`flex items-center justify-center gap-1 rounded-lg py-1 transition ${
                sessionFilter === 'archived'
                  ? 'bg-white text-slate-900 shadow-2xs dark:bg-slate-800 dark:text-white'
                  : 'text-slate-500 hover:text-slate-700 dark:text-slate-400 dark:hover:text-slate-200'
              }`}
            >
              <span>归档</span>
              {archivedCount > 0 && (
                <span className="rounded-full bg-slate-200/90 px-1.5 text-[10px] tabular-nums text-slate-600 dark:bg-slate-700 dark:text-slate-200">
                  {archivedCount}
                </span>
              )}
            </button>
          </div>
          {sessionFilter === 'archived' && sessions.length > 0 && onClearArchived && (
            <div className="flex items-center justify-end gap-1.5 px-0.5 text-[11px]">
              {confirmClearArchived ? (
                <>
                  <button
                    type="button"
                    onClick={() => setConfirmClearArchived(false)}
                    className="rounded-md px-2 py-0.5 text-slate-500 hover:bg-slate-100 dark:text-slate-400 dark:hover:bg-slate-800"
                  >
                    取消
                  </button>
                  <button
                    type="button"
                    onClick={() => {
                      setConfirmClearArchived(false);
                      void onClearArchived();
                    }}
                    className="rounded-md bg-rose-600 px-2 py-0.5 font-medium text-white transition hover:bg-rose-500"
                  >
                    确认清空 ({sessions.length})
                  </button>
                </>
              ) : (
                <button
                  type="button"
                  onClick={() => setConfirmClearArchived(true)}
                  className="flex items-center gap-1 rounded-md px-1.5 py-0.5 text-rose-500 transition hover:bg-rose-50 dark:text-rose-400 dark:hover:bg-rose-500/10"
                >
                  <Trash2 className="h-3 w-3" />
                  <span>清空归档</span>
                </button>
              )}
            </div>
          )}
        </div>
      )}

      {sessions.length > 0 && (
        <div className="space-y-1.5 px-2.5 pb-1">
          <div className="relative flex items-center">
            <Search className="pointer-events-none absolute left-2.5 h-3.5 w-3.5 text-slate-400" />
            <input
              ref={attachSearchRef ? searchInputRef : undefined}
              type="text"
              value={searchQuery}
              onChange={(e) => setSearchQuery(e.target.value)}
              placeholder={
                isNovice
                  ? '搜索历史对话...'
                  : workspaceScoped
                    ? '搜索会话或文件夹...'
                    : '搜索会话或目录...'
              }
              aria-label="搜索历史会话"
              className={`w-full rounded-xl border border-slate-200 bg-slate-50 py-1.5 pl-8 text-xs text-slate-700 placeholder-slate-400 transition focus:border-indigo-400 focus:bg-white focus:outline-none dark:border-slate-800 dark:bg-slate-950/70 dark:text-slate-200 dark:placeholder-slate-500 dark:focus:border-indigo-500/60 ${
                isNovice ? 'pr-7' : 'pr-12'
              }`}
            />
            {searchQuery ? (
              <button
                type="button"
                onClick={() => setSearchQuery('')}
                aria-label="清除搜索"
                className="absolute right-2 rounded p-0.5 text-slate-400 hover:bg-slate-200/70 hover:text-slate-600 dark:hover:bg-slate-800 dark:hover:text-slate-200"
              >
                <X className="h-3 w-3" />
              </button>
            ) : !isNovice ? (
              <kbd className="pointer-events-none absolute right-2 hidden rounded border border-slate-200 bg-white px-1 py-0.5 font-mono text-[9px] text-slate-400 lg:inline-block dark:border-slate-700 dark:bg-slate-900 dark:text-slate-500">
                Ctrl K
              </kbd>
            ) : null}
          </div>

          {!isNovice && availableChannels.hasAnyBot && (
            <div className="flex items-center gap-1 overflow-x-auto pb-0.5 [scrollbar-width:none] [&::-webkit-scrollbar]:hidden">
              {(
                [
                  { id: 'all', label: '全部', show: true },
                  { id: 'web', label: 'Web', show: true },
                  { id: 'qq', label: 'QQ', show: availableChannels.hasQQ },
                  { id: 'wechat', label: '微信', show: availableChannels.hasWeChat },
                  { id: 'telegram', label: 'TG', show: availableChannels.hasTelegram },
                ] as const
              )
                .filter((chip) => chip.show)
                .map((chip) => (
                  <button
                    key={chip.id}
                    type="button"
                    onClick={() => setChannelFilter(chip.id)}
                    className={`shrink-0 rounded-full px-2 py-0.5 text-[10px] font-medium transition ${
                      channelFilter === chip.id
                        ? 'bg-indigo-600 text-white shadow-2xs dark:bg-indigo-500'
                        : 'bg-slate-100 text-slate-500 hover:bg-slate-200/80 hover:text-slate-700 dark:bg-slate-800/80 dark:text-slate-400 dark:hover:text-slate-200'
                    }`}
                  >
                    {chip.label}
                  </button>
                ))}
            </div>
          )}
        </div>
      )}

      <div className="flex-1 space-y-2 overflow-y-auto px-2.5 py-1.5">
        {sessions.length === 0 ? (
          <div className="px-2 py-6 text-center text-xs text-slate-400 dark:text-slate-500">
            {sessionFilter === 'archived' ? '暂无已归档会话' : '暂无历史会话'}
          </div>
        ) : filteredSessions.length === 0 ? (
          <div className="px-2 py-6 text-center text-xs text-slate-400 dark:text-slate-500">
            未找到匹配的会话
          </div>
        ) : (
          groupBy === 'workspace'
            ? workspaceGroups.map((wg) => {
                const isCollapsed = Boolean(collapsedGroups[wg.key]) && !searchQuery.trim();
                return (
                  <div key={wg.key} className="space-y-0.5">
                    <div
                      title={wg.tooltip}
                      className="group/ws flex items-center gap-1 rounded-lg px-1.5 py-1 text-[11px] font-medium text-slate-500 transition hover:bg-slate-100/80 dark:text-slate-400 dark:hover:bg-slate-800/60"
                    >
                      <button
                        type="button"
                        onClick={() => toggleGroupCollapsed(wg.key)}
                        className="flex min-w-0 flex-1 items-center gap-1.5 text-left"
                      >
                        {isCollapsed ? (
                          <ChevronRight className="h-3 w-3 shrink-0 text-slate-400" />
                        ) : (
                          <ChevronDown className="h-3 w-3 shrink-0 text-slate-400" />
                        )}
                        {wg.kind === 'study' ? (
                          <GraduationCap className="h-3.5 w-3.5 shrink-0 text-emerald-500 dark:text-emerald-400" />
                        ) : wg.kind === 'chat' ? (
                          <MessageCircle className="h-3.5 w-3.5 shrink-0 text-indigo-500 dark:text-indigo-400" />
                        ) : (
                          <FolderOpen className="h-3.5 w-3.5 shrink-0 text-amber-500 dark:text-amber-400" />
                        )}
                        <span className="min-w-0 flex-1 truncate text-slate-600 dark:text-slate-300">
                          {wg.label}
                        </span>
                        <span className="shrink-0 rounded-full bg-slate-100 px-1.5 text-[10px] font-medium text-slate-400 tabular-nums dark:bg-slate-800 dark:text-slate-500">
                          {wg.items.length}
                        </span>
                      </button>
                      {onNewSessionInWorkspace && sessionFilter === 'active' && (
                        <button
                          type="button"
                          onClick={(e) => {
                            e.stopPropagation();
                            onNewSessionInWorkspace({
                              noWorkspace: wg.kind === 'chat',
                              workspace: wg.rawWorkspace,
                              workspaceFolder: wg.workspaceFolder,
                              studyCourse: wg.kind === 'study' ? wg.studyCourse || wg.label : undefined,
                              studyMode: wg.kind === 'study' ? wg.studyMode || 'explore' : undefined,
                            });
                          }}
                          title={`在「${wg.label}」下新建对话`}
                          aria-label={`在「${wg.label}」下新建对话`}
                          className="shrink-0 rounded p-0.5 text-slate-400 opacity-0 transition hover:bg-indigo-100 hover:text-indigo-600 group-hover/ws:opacity-100 focus:opacity-100 dark:hover:bg-indigo-500/20 dark:hover:text-indigo-300"
                        >
                          <Plus className="h-3 w-3" />
                        </button>
                      )}
                    </div>
                    {!isCollapsed &&
                      wg.items.map((sess) => {
                        const isSelected = activeTab === 'chat' && sess.id === activeSessionId;
                        const { displayTitle, isQQSession, isWeChatSession, isTelegramSession } =
                          getSessionDisplayParts(sess);
                        const isEditing = editingId === sess.id;
                        const isConfirmingDelete = confirmDeleteId === sess.id;
                        return (
                          <div
                            key={sess.id}
                            onClick={() => {
                              if (isEditing || isConfirmingDelete) return;
                              onSelectSession(sess.id);
                            }}
                            className={`group relative ml-2 flex cursor-pointer items-center justify-between gap-1 rounded-xl px-2.5 py-1.5 text-xs transition ${
                              isSelected
                                ? 'bg-indigo-50/75 text-slate-900 ring-1 ring-indigo-200/70 dark:bg-indigo-500/15 dark:text-white dark:ring-indigo-500/25'
                                : 'text-slate-600 hover:bg-slate-100/70 hover:text-slate-900 dark:text-slate-400 dark:hover:bg-slate-800/50 dark:hover:text-slate-200'
                            }`}
                          >
                            {isSelected && (
                              <span className="absolute top-1.5 bottom-1.5 left-0 w-1 rounded-r-full bg-indigo-500 dark:bg-indigo-400" />
                            )}
                            <div className="min-w-0 flex-1 pr-1">
                              {isEditing ? (
                                <input
                                  ref={editInputRef}
                                  type="text"
                                  value={editingTitle}
                                  onChange={(e) => setEditingTitle(e.target.value)}
                                  onClick={(e) => e.stopPropagation()}
                                  onBlur={() => {
                                    void commitRename(sess);
                                  }}
                                  onKeyDown={(e) => {
                                    const isComposing = e.nativeEvent.isComposing || e.keyCode === 229;
                                    if (e.key === 'Enter' && !isComposing) {
                                      e.preventDefault();
                                      void commitRename(sess);
                                    } else if (e.key === 'Escape') {
                                      e.preventDefault();
                                      cancelRename();
                                    }
                                  }}
                                  className="w-full rounded-lg border border-indigo-400 bg-white px-1.5 py-0.5 text-xs font-medium text-slate-900 focus:outline-none dark:border-indigo-500 dark:bg-slate-950 dark:text-white"
                                />
                              ) : (
                                <div className="flex items-center gap-1">
                                  {sess.pinned && sessionFilter === 'active' && (
                                    <span title="已置顶" className="shrink-0 text-amber-500 dark:text-amber-400">
                                      <Pin className="h-3 w-3" />
                                    </span>
                                  )}
                                  {isQQSession && (
                                    <span title="QQ 机器人会话" className="shrink-0">
                                      <QQPenguinIcon className="h-3.5 w-3.5" />
                                    </span>
                                  )}
                                  {isWeChatSession && (
                                    <span title="微信通道会话" className="shrink-0">
                                      <WeChatIcon className="h-3.5 w-3.5" />
                                    </span>
                                  )}
                                  {isTelegramSession && (
                                    <span title="Telegram 通道会话" className="shrink-0">
                                      <TelegramIcon className="h-3.5 w-3.5" />
                                    </span>
                                  )}
                                  <div
                                    onDoubleClick={(e) => {
                                      e.stopPropagation();
                                      startRename(sess);
                                    }}
                                    title="双击重命名"
                                    className="truncate font-medium"
                                  >
                                    {displayTitle}
                                  </div>
                                  {sess.study_mode && (
                                    <span
                                      className={`shrink-0 rounded px-1 py-0.25 text-[9px] font-medium ${
                                        sess.study_mode === 'review'
                                          ? 'bg-amber-100 text-amber-700 dark:bg-amber-500/20 dark:text-amber-300'
                                          : 'bg-emerald-100 text-emerald-700 dark:bg-emerald-500/20 dark:text-emerald-300'
                                      }`}
                                    >
                                      {sess.study_mode === 'review' ? '复习' : '探索'}
                                    </span>
                                  )}
                                  {!isNovice && sess.permission_mode === 'auto-safe' && (
                                    <span
                                      title="安全自动批准"
                                      className="shrink-0 text-emerald-500 dark:text-emerald-400"
                                    >
                                      <ShieldCheck className="h-3 w-3" />
                                    </span>
                                  )}
                                  {sess.running && (
                                    <span
                                      title="任务正在后台运行"
                                      className="shrink-0 text-indigo-500 dark:text-indigo-400"
                                    >
                                      <Loader2 className="h-3 w-3 animate-spin" />
                                    </span>
                                  )}
                                </div>
                              )}
                              <div className="flex items-center gap-1 text-[10px] text-slate-400 dark:text-slate-500">
                                <span className="truncate tabular-nums">
                                  {sess.message_count > 0 ? `${sess.message_count} 条消息` : '新对话'}
                                </span>
                                <span className="ml-auto shrink-0 tabular-nums opacity-80">
                                  {formatRelativeTime(sess.updated_at || sess.created_at)}
                                </span>
                              </div>
                            </div>
                            {!isEditing &&
                              (isConfirmingDelete ? (
                                <div
                                  className="flex shrink-0 items-center gap-1"
                                  onClick={(e) => e.stopPropagation()}
                                >
                                  <button
                                    type="button"
                                    onClick={() => confirmDelete(sess.id)}
                                    className="rounded-md bg-rose-600 px-1.5 py-0.5 text-[10px] font-medium text-white transition hover:bg-rose-500"
                                  >
                                    确认
                                  </button>
                                  <button
                                    type="button"
                                    onClick={cancelDelete}
                                    title="取消删除"
                                    className="rounded p-0.5 text-slate-400 transition hover:bg-slate-200 hover:text-slate-700 dark:hover:bg-slate-700 dark:hover:text-slate-200"
                                  >
                                    <X className="h-3.5 w-3.5" />
                                  </button>
                                </div>
                              ) : (
                                <div className="flex shrink-0 items-center gap-0.5 md:opacity-0 md:group-hover:opacity-100 md:group-focus-within:opacity-100 [@media(hover:none)]:opacity-100">
                                  {onPinSession && sessionFilter === 'active' && (
                                    <button
                                      type="button"
                                      onClick={(e) => {
                                        e.stopPropagation();
                                        void onPinSession(sess.id, !sess.pinned);
                                      }}
                                      title={sess.pinned ? '取消置顶' : '置顶会话'}
                                      className="rounded p-1 text-slate-400 transition hover:bg-slate-200/80 hover:text-amber-600 dark:hover:bg-slate-700 dark:hover:text-amber-400"
                                    >
                                      {sess.pinned ? (
                                        <PinOff className="h-3 w-3" />
                                      ) : (
                                        <Pin className="h-3 w-3" />
                                      )}
                                    </button>
                                  )}
                                  {onArchiveSession && (
                                    <button
                                      type="button"
                                      onClick={(e) => {
                                        e.stopPropagation();
                                        void onArchiveSession(sess.id, !sess.archived);
                                      }}
                                      title={sess.archived ? '取消归档' : '归档会话'}
                                      className="rounded p-1 text-slate-400 transition hover:bg-slate-200/80 hover:text-indigo-600 dark:hover:bg-slate-700 dark:hover:text-indigo-300"
                                    >
                                      {sess.archived ? (
                                        <ArchiveRestore className="h-3 w-3" />
                                      ) : (
                                        <Archive className="h-3 w-3" />
                                      )}
                                    </button>
                                  )}
                                  <button
                                    type="button"
                                    onClick={(e) => {
                                      e.stopPropagation();
                                      startRename(sess);
                                    }}
                                    title="重命名会话"
                                    className="rounded p-1 text-slate-400 transition hover:bg-slate-200/80 hover:text-slate-700 dark:hover:bg-slate-700 dark:hover:text-slate-200"
                                  >
                                    <Pencil className="h-3 w-3" />
                                  </button>
                                  <button
                                    type="button"
                                    onClick={(e) => {
                                      e.stopPropagation();
                                      requestDelete(sess.id);
                                    }}
                                    title="删除会话"
                                    className="rounded p-1 text-slate-400 transition hover:bg-rose-500/15 hover:text-rose-500"
                                  >
                                    <Trash2 className="h-3.5 w-3.5" />
                                  </button>
                                </div>
                              ))}
                          </div>
                        );
                      })}
                  </div>
                );
              })
            : groupedSessions.map((group) => (
                <div key={group.key} className="space-y-0.5">
                  <div className="px-2 pb-0.5 text-[10px] font-medium text-slate-400 dark:text-slate-500">
                    {group.label}
                  </div>
                  {group.items.map((sess) => {
                    const isSelected = activeTab === 'chat' && sess.id === activeSessionId;
                    const { displayTitle, isQQSession, isWeChatSession, isTelegramSession } =
                      getSessionDisplayParts(sess);
                    const isEditing = editingId === sess.id;
                    const isConfirmingDelete = confirmDeleteId === sess.id;

                    return (
                      <div
                        key={sess.id}
                        onClick={() => {
                          if (isEditing || isConfirmingDelete) return;
                          onSelectSession(sess.id);
                        }}
                        className={`group relative flex cursor-pointer items-center justify-between gap-1 rounded-xl px-2.5 py-2 text-xs transition ${
                          isSelected
                            ? 'bg-indigo-50/75 text-slate-900 ring-1 ring-indigo-200/70 dark:bg-indigo-500/15 dark:text-white dark:ring-indigo-500/25'
                            : 'text-slate-600 hover:bg-slate-100/70 hover:text-slate-900 dark:text-slate-400 dark:hover:bg-slate-800/50 dark:hover:text-slate-200'
                        }`}
                      >
                        {isSelected && (
                          <span className="absolute top-1.5 bottom-1.5 left-0 w-1 rounded-r-full bg-indigo-500 dark:bg-indigo-400" />
                        )}
                        <div className="min-w-0 flex-1 pr-1">
                          {isEditing ? (
                            <input
                              ref={editInputRef}
                              type="text"
                              value={editingTitle}
                              onChange={(e) => setEditingTitle(e.target.value)}
                              onClick={(e) => e.stopPropagation()}
                              onBlur={() => {
                                void commitRename(sess);
                              }}
                              onKeyDown={(e) => {
                                const isComposing = e.nativeEvent.isComposing || e.keyCode === 229;
                                if (e.key === 'Enter' && !isComposing) {
                                  e.preventDefault();
                                  void commitRename(sess);
                                } else if (e.key === 'Escape') {
                                  e.preventDefault();
                                  cancelRename();
                                }
                              }}
                              className="w-full rounded-lg border border-indigo-400 bg-white px-1.5 py-0.5 text-xs font-medium text-slate-900 focus:outline-none dark:border-indigo-500 dark:bg-slate-950 dark:text-white"
                            />
                          ) : (
                            <div className="flex items-center gap-1.5">
                              {sess.pinned && sessionFilter === 'active' && (
                                <span title="已置顶" className="shrink-0 text-amber-500 dark:text-amber-400">
                                  <Pin className="h-3 w-3" />
                                </span>
                              )}
                              {isQQSession && (
                                <span title="QQ 机器人会话" className="shrink-0">
                                  <QQPenguinIcon className="h-3.5 w-3.5" />
                                </span>
                              )}
                              {isWeChatSession && (
                                <span title="微信通道会话" className="shrink-0">
                                  <WeChatIcon className="h-3.5 w-3.5" />
                                </span>
                              )}
                              {isTelegramSession && (
                                <span title="Telegram 通道会话" className="shrink-0">
                                  <TelegramIcon className="h-3.5 w-3.5" />
                                </span>
                              )}
                              <div
                                onDoubleClick={(e) => {
                                  e.stopPropagation();
                                  startRename(sess);
                                }}
                                title="双击重命名"
                                className="truncate font-medium"
                              >
                                {displayTitle}
                              </div>
                              {sess.study_mode && (
                                <span
                                  className={`shrink-0 rounded px-1 py-0.25 text-[9px] font-medium ${
                                    sess.study_mode === 'review'
                                      ? 'bg-amber-100 text-amber-700 dark:bg-amber-500/20 dark:text-amber-300'
                                      : 'bg-emerald-100 text-emerald-700 dark:bg-emerald-500/20 dark:text-emerald-300'
                                  }`}
                                >
                                  {sess.study_mode === 'review' ? '复习' : '探索'}
                                </span>
                              )}
                              {!isNovice && sess.permission_mode === 'auto-safe' && (
                                <span
                                  title="安全自动批准"
                                  className="shrink-0 text-emerald-500 dark:text-emerald-400"
                                >
                                  <ShieldCheck className="h-3 w-3" />
                                </span>
                              )}
                              {sess.running && (
                                <span
                                  title="任务正在后台运行"
                                  className="shrink-0 text-indigo-500 dark:text-indigo-400"
                                >
                                  <Loader2 className="h-3 w-3 animate-spin" />
                                </span>
                              )}
                            </div>
                          )}
                          <div
                            title={`${formatSessionWorkspaceSub(
                              sess,
                              isNovice,
                              workspaceScoped,
                              workspaceRootName
                            )} · ${sess.message_count} 条消息`}
                            className="flex items-center gap-1 text-[10px] text-slate-400 dark:text-slate-500"
                          >
                            <span className="min-w-0 truncate">
                              {formatSessionWorkspaceSub(
                                sess,
                                isNovice,
                                workspaceScoped,
                                workspaceRootName
                              )}
                            </span>
                            {sess.message_count > 0 && (
                              <span className="shrink-0 tabular-nums">· {sess.message_count}条</span>
                            )}
                            <span className="ml-auto shrink-0 tabular-nums opacity-80">
                              {formatRelativeTime(sess.updated_at || sess.created_at)}
                            </span>
                          </div>
                        </div>

                        {!isEditing &&
                          (isConfirmingDelete ? (
                            <div
                              className="flex shrink-0 items-center gap-1"
                              onClick={(e) => e.stopPropagation()}
                            >
                              <button
                                type="button"
                                onClick={() => confirmDelete(sess.id)}
                                className="rounded-md bg-rose-600 px-1.5 py-0.5 text-[10px] font-medium text-white transition hover:bg-rose-500"
                              >
                                确认
                              </button>
                              <button
                                type="button"
                                onClick={cancelDelete}
                                title="取消删除"
                                className="rounded p-0.5 text-slate-400 transition hover:bg-slate-200 hover:text-slate-700 dark:hover:bg-slate-700 dark:hover:text-slate-200"
                              >
                                <X className="h-3.5 w-3.5" />
                              </button>
                            </div>
                          ) : (
                            <div className="flex shrink-0 items-center gap-0.5 md:opacity-0 md:group-hover:opacity-100 md:group-focus-within:opacity-100 [@media(hover:none)]:opacity-100">
                              {onPinSession && sessionFilter === 'active' && (
                                <button
                                  type="button"
                                  onClick={(e) => {
                                    e.stopPropagation();
                                    void onPinSession(sess.id, !sess.pinned);
                                  }}
                                  title={sess.pinned ? '取消置顶' : '置顶会话'}
                                  className="rounded p-1 text-slate-400 transition hover:bg-slate-200/80 hover:text-amber-600 dark:hover:bg-slate-700 dark:hover:text-amber-400"
                                >
                                  {sess.pinned ? (
                                    <PinOff className="h-3 w-3" />
                                  ) : (
                                    <Pin className="h-3 w-3" />
                                  )}
                                </button>
                              )}
                              {onArchiveSession && (
                                <button
                                  type="button"
                                  onClick={(e) => {
                                    e.stopPropagation();
                                    void onArchiveSession(sess.id, !sess.archived);
                                  }}
                                  title={sess.archived ? '取消归档' : '归档会话'}
                                  className="rounded p-1 text-slate-400 transition hover:bg-slate-200/80 hover:text-indigo-600 dark:hover:bg-slate-700 dark:hover:text-indigo-300"
                                >
                                  {sess.archived ? (
                                    <ArchiveRestore className="h-3 w-3" />
                                  ) : (
                                    <Archive className="h-3 w-3" />
                                  )}
                                </button>
                              )}
                              <button
                                type="button"
                                onClick={(e) => {
                                  e.stopPropagation();
                                  startRename(sess);
                                }}
                                title="重命名会话"
                                className="rounded p-1 text-slate-400 transition hover:bg-slate-200/80 hover:text-slate-700 dark:hover:bg-slate-700 dark:hover:text-slate-200"
                              >
                                <Pencil className="h-3 w-3" />
                              </button>
                              <button
                                type="button"
                                onClick={(e) => {
                                  e.stopPropagation();
                                  requestDelete(sess.id);
                                }}
                                title="删除会话"
                                className="rounded p-1 text-slate-400 transition hover:bg-rose-500/15 hover:text-rose-500"
                              >
                                <Trash2 className="h-3.5 w-3.5" />
                              </button>
                            </div>
                          ))}
                      </div>
                    );
                  })}
                </div>
              )))
        }
      </div>

      {/* Bottom status, theme toggle & logout */}
      <div className="space-y-2 border-t border-slate-200 p-3 dark:border-slate-800">
        <button
          type="button"
          disabled={!isAdmin}
          onClick={() => {
            if (isAdmin) onSelectTab('settings');
          }}
          className={`w-full rounded-xl border border-slate-200 bg-slate-50 p-2.5 text-left text-[11px] transition dark:border-slate-800 dark:bg-slate-950/70 ${
            isAdmin ? 'cursor-pointer hover:border-slate-300 dark:hover:border-slate-700' : 'cursor-default'
          }`}
        >
          {isNovice ? (
            <>
              <div className="flex items-center justify-between">
                <span className="font-medium text-slate-700 dark:text-slate-300">AI 助手</span>
                {agyStatus?.installed && agyStatus?.authenticated ? (
                  <span className="flex items-center gap-1 rounded-full bg-emerald-100/80 px-2 py-0.5 text-[10px] font-medium text-emerald-700 dark:bg-emerald-500/15 dark:text-emerald-300">
                    <CheckCircle2 className="h-3 w-3" />
                    在线
                  </span>
                ) : (
                  <span className="flex items-center gap-1 rounded-full bg-amber-100/80 px-2 py-0.5 text-[10px] font-medium text-amber-700 dark:bg-amber-500/15 dark:text-amber-300">
                    <AlertCircle className="h-3 w-3" />
                    待配置
                  </span>
                )}
              </div>
              <div className="mt-1 flex items-center gap-1 text-slate-500 dark:text-slate-400">
                {agyStatus?.installed && agyStatus?.authenticated ? (
                  autoApprove ? (
                    <>
                      <ShieldCheck className="h-3 w-3 shrink-0 text-emerald-600 dark:text-emerald-400" />
                      <span className="truncate text-emerald-700 dark:text-emerald-300">
                        安全自动批准已开启
                      </span>
                    </>
                  ) : (
                    <span className="truncate">随时可开始对话</span>
                  )
                ) : (
                  <span className="truncate">等待管理员完成配置</span>
                )}
              </div>
            </>
          ) : (
            <>
              <div className="flex items-center justify-between">
                <span className="font-medium text-slate-700 dark:text-slate-300">agy 状态</span>
                {agyStatus?.installed ? (
                  <span className="flex items-center gap-1 rounded-full bg-emerald-100/80 px-2 py-0.5 text-[10px] font-medium text-emerald-700 dark:bg-emerald-500/15 dark:text-emerald-300">
                    <CheckCircle2 className="h-3 w-3" />
                    已就绪
                  </span>
                ) : (
                  <span className="flex items-center gap-1 rounded-full bg-amber-100/80 px-2 py-0.5 text-[10px] font-medium text-amber-700 dark:bg-amber-500/15 dark:text-amber-300">
                    <AlertCircle className="h-3 w-3" />
                    未安装
                  </span>
                )}
              </div>
              <div className="mt-1 flex items-center justify-between text-slate-500">
                <span className="truncate">
                  {agyStatus?.authenticated ? '已检测到登录凭据' : '请至终端完成登录'}
                </span>
                {agyStatus?.proxy_active && (
                  <span title="已启用代理" className="text-indigo-500 dark:text-indigo-400">
                    <Globe className="h-3 w-3" />
                  </span>
                )}
              </div>
              {usage?.available && usage.groups && usage.groups.length > 0 && (
                <div className="mt-2 space-y-1.5 border-t border-slate-200/70 pt-2 dark:border-slate-800">
                  {usage.groups.map((grp) => {
                    const tight = pickTightestBucket(grp);
                    if (!tight) return null;
                    const tone = getQuotaTone(tight.remaining_percent);
                    return (
                      <div key={grp.name} title={formatGroupTooltip(grp)} className="space-y-0.5">
                        <div className="flex items-center justify-between text-[10px]">
                          <span className="truncate text-slate-500 dark:text-slate-400">
                            {getGroupShortName(grp)}
                          </span>
                          <span className={`font-semibold tabular-nums ${tone.text}`}>
                            {tight.remaining_percent}%
                          </span>
                        </div>
                        <div className="h-1 w-full overflow-hidden rounded-full bg-slate-200/80 dark:bg-slate-800">
                          <div
                            className={`h-full rounded-full transition-all duration-300 ${tone.bar}`}
                            style={{
                              width: `${Math.max(0, Math.min(100, tight.remaining_percent))}%`,
                            }}
                          />
                        </div>
                      </div>
                    );
                  })}
                </div>
              )}
            </>
          )}
        </button>

        <div
          className={`grid gap-1.5 ${
            authDisabled && (isNovice || !onOpenShortcuts)
              ? 'grid-cols-1'
              : !authDisabled && !isNovice && onOpenShortcuts
                ? 'grid-cols-[1fr_auto_1fr]'
                : 'grid-cols-2'
          }`}
        >
          <button
            onClick={onToggleTheme}
            title={
              theme === 'light'
                ? '当前浅色 · 点击切换深色'
                : theme === 'dark'
                  ? '当前深色 · 点击跟随系统'
                  : '当前跟随系统 · 点击切换浅色'
            }
            className="flex items-center justify-center gap-1.5 rounded-xl border border-slate-200 bg-white py-2 text-xs text-slate-600 transition hover:bg-slate-100 hover:text-slate-900 md:py-1.5 dark:border-slate-800 dark:bg-slate-900 dark:text-slate-400 dark:hover:bg-slate-800 dark:hover:text-slate-200"
          >
            {theme === 'light' ? (
              <>
                <Sun className="h-3.5 w-3.5 text-amber-500" />
                <span>浅色</span>
              </>
            ) : theme === 'dark' ? (
              <>
                <Moon className="h-3.5 w-3.5 text-indigo-400" />
                <span>深色</span>
              </>
            ) : (
              <>
                <Monitor className="h-3.5 w-3.5 text-sky-500 dark:text-sky-400" />
                <span>自动</span>
              </>
            )}
          </button>

          {!isNovice && onOpenShortcuts && (
            <button
              type="button"
              onClick={onOpenShortcuts}
              title="快捷键与使用技巧 (Ctrl/Cmd+/)"
              aria-label="快捷键与使用技巧"
              className="flex items-center justify-center rounded-xl border border-slate-200 bg-white px-2.5 py-2 text-xs text-slate-500 transition hover:bg-slate-100 hover:text-slate-900 md:py-1.5 dark:border-slate-800 dark:bg-slate-900 dark:text-slate-400 dark:hover:bg-slate-800 dark:hover:text-slate-200"
            >
              <Keyboard className="h-3.5 w-3.5" />
            </button>
          )}

          {!authDisabled && (
            <button
              onClick={onLogout}
              className="flex items-center justify-center gap-1.5 rounded-xl border border-slate-200 bg-white py-2 text-xs text-slate-600 transition hover:bg-slate-100 hover:text-slate-900 md:py-1.5 dark:border-slate-800 dark:bg-slate-900 dark:text-slate-400 dark:hover:bg-slate-800 dark:hover:text-slate-200"
            >
              <LogOut className="h-3.5 w-3.5" />
              <span>锁定</span>
            </button>
          )}
        </div>
      </div>
    </aside>
  );

  const collapsedRail = (
    <aside className="hidden h-full w-14 shrink-0 flex-col items-center border-r border-slate-200 bg-white py-3 lg:flex dark:border-slate-800/90 dark:bg-slate-900/95">
      <button
        type="button"
        onClick={onToggleCollapse}
        title="展开侧栏"
        aria-label="展开侧栏"
        className="mb-3 flex h-9 w-9 items-center justify-center rounded-xl text-slate-500 transition hover:bg-slate-100 hover:text-slate-900 dark:text-slate-400 dark:hover:bg-slate-800 dark:hover:text-white"
      >
        <PanelLeftOpen className="h-4 w-4" />
      </button>

      <button
        type="button"
        onClick={onNewSession}
        title="新建对话 (Ctrl/Cmd+Shift+N)"
        aria-label="新建对话"
        className="mb-2 flex h-9 w-9 items-center justify-center rounded-xl bg-indigo-600 text-white shadow-xs transition hover:bg-indigo-500"
      >
        <Plus className="h-4 w-4" />
      </button>

      {onQuickSearch && (
        <button
          type="button"
          onClick={onQuickSearch}
          title="搜索会话 (Ctrl/Cmd+K)"
          aria-label="搜索会话"
          className="mb-3 flex h-9 w-9 items-center justify-center rounded-xl text-slate-500 transition hover:bg-slate-100 hover:text-slate-900 dark:text-slate-400 dark:hover:bg-slate-800 dark:hover:text-white"
        >
          <Search className="h-4 w-4" />
        </button>
      )}

      <nav className="flex flex-col items-center gap-1.5">
        <button
          type="button"
          onClick={() => onSelectTab('chat')}
          title={runningCount > 0 ? `Web Chat 对话 (${runningCount} 个后台运行中)` : 'Web Chat 对话'}
          aria-label="Web Chat 对话"
          className={`relative flex h-9 w-9 items-center justify-center rounded-xl transition ${
            activeTab === 'chat'
              ? 'bg-indigo-50 text-indigo-700 dark:bg-indigo-600/20 dark:text-indigo-300'
              : 'text-slate-500 hover:bg-slate-100 hover:text-slate-900 dark:text-slate-400 dark:hover:bg-slate-800 dark:hover:text-white'
          }`}
        >
          <MessageSquare className="h-4 w-4" />
          {runningCount > 0 && (
            <span
              title={`${runningCount} 个会话正在后台运行`}
              className="absolute -top-0.5 -right-0.5 flex h-4 min-w-4 items-center justify-center rounded-full bg-indigo-500 px-1 text-[9px] font-bold text-white shadow-xs ring-2 ring-white dark:ring-slate-900"
            >
              {runningCount > 9 ? '9+' : runningCount}
            </span>
          )}
        </button>

        {isAdmin && (
          <>
            <button
              type="button"
              onClick={() => onSelectTab('terminal')}
              title="内置 Web 终端"
              aria-label="内置 Web 终端"
              className={`flex h-9 w-9 items-center justify-center rounded-xl transition ${
                activeTab === 'terminal'
                  ? 'bg-indigo-50 text-indigo-700 dark:bg-indigo-600/20 dark:text-indigo-300'
                  : 'text-slate-500 hover:bg-slate-100 hover:text-slate-900 dark:text-slate-400 dark:hover:bg-slate-800 dark:hover:text-white'
              }`}
            >
              <Terminal className="h-4 w-4" />
            </button>

            <button
              type="button"
              onClick={() => onSelectTab('settings')}
              title="设置中心"
              aria-label="设置中心"
              className={`flex h-9 w-9 items-center justify-center rounded-xl transition ${
                activeTab === 'settings'
                  ? 'bg-indigo-50 text-indigo-700 dark:bg-indigo-600/20 dark:text-indigo-300'
                  : 'text-slate-500 hover:bg-slate-100 hover:text-slate-900 dark:text-slate-400 dark:hover:bg-slate-800 dark:hover:text-white'
              }`}
            >
              <Settings className="h-4 w-4" />
            </button>
          </>
        )}
      </nav>

      <div className="mt-auto flex flex-col items-center gap-1.5">
        <button
          type="button"
          onClick={() => {
            if (isAdmin) onSelectTab('settings');
          }}
          disabled={!isAdmin}
          title={
            isNovice
              ? agyStatus?.installed && agyStatus?.authenticated
                ? 'AI 助手在线'
                : '等待管理员配置'
              : [
                  agyStatus?.installed
                    ? agyStatus.authenticated
                      ? 'agy 已就绪'
                      : 'agy 已安装，请前往终端登录'
                    : 'agy 未安装',
                  ...(usage?.available && usage.groups
                    ? usage.groups.map((grp) => {
                        const t = pickTightestBucket(grp);
                        return t ? `${getGroupShortName(grp)} ${t.remaining_percent}%` : '';
                      }).filter(Boolean)
                    : []),
                ].join(' · ')
          }
          aria-label={isNovice ? 'AI 助手状态' : 'agy 状态'}
          className={`flex h-9 w-9 items-center justify-center rounded-xl transition ${
            isAdmin ? 'hover:bg-slate-100 dark:hover:bg-slate-800' : 'cursor-default'
          }`}
        >
          <span
            className={`h-2.5 w-2.5 rounded-full ${
              agyStatus?.installed && agyStatus.authenticated
                ? 'bg-emerald-500 shadow-[0_0_0_3px_rgba(16,185,129,0.2)]'
                : 'bg-amber-500 shadow-[0_0_0_3px_rgba(245,158,11,0.2)]'
            }`}
          />
        </button>

        {!isNovice && onOpenShortcuts && (
          <button
            type="button"
            onClick={onOpenShortcuts}
            title="快捷键说明 (Ctrl/Cmd+/)"
            aria-label="快捷键说明"
            className="flex h-9 w-9 items-center justify-center rounded-xl text-slate-500 transition hover:bg-slate-100 hover:text-slate-900 dark:text-slate-400 dark:hover:bg-slate-800 dark:hover:text-white"
          >
            <Keyboard className="h-4 w-4" />
          </button>
        )}

        <button
          type="button"
          onClick={onToggleTheme}
          title={
            theme === 'light'
              ? '当前浅色 · 点击切换深色'
              : theme === 'dark'
                ? '当前深色 · 点击跟随系统'
                : '当前跟随系统 · 点击切换浅色'
          }
          aria-label="切换主题模式"
          className="flex h-9 w-9 items-center justify-center rounded-xl text-slate-500 transition hover:bg-slate-100 hover:text-slate-900 dark:text-slate-400 dark:hover:bg-slate-800 dark:hover:text-white"
        >
          {theme === 'light' ? (
            <Sun className="h-4 w-4 text-amber-500" />
          ) : theme === 'dark' ? (
            <Moon className="h-4 w-4 text-indigo-400" />
          ) : (
            <Monitor className="h-4 w-4 text-sky-500 dark:text-sky-400" />
          )}
        </button>

        {!authDisabled && (
          <button
            type="button"
            onClick={onLogout}
            title="锁定"
            aria-label="锁定"
            className="flex h-9 w-9 items-center justify-center rounded-xl text-slate-500 transition hover:bg-slate-100 hover:text-slate-900 dark:text-slate-400 dark:hover:bg-slate-800 dark:hover:text-white"
          >
            <LogOut className="h-4 w-4" />
          </button>
        )}
      </div>
    </aside>
  );

  return (
    <>
      {/* Desktop persistent sidebar (>= 1024px) */}
      {collapsed ? collapsedRail : <div className="hidden h-full lg:flex">{renderSidebarBody(!mobileOpen)}</div>}

      {/* Mobile / narrow-window slide-over drawer (< 1024px) */}
      {mobileOpen && (
        <div className="fixed inset-0 z-40 flex lg:hidden">
          <div
            className="fixed inset-0 bg-black/50 backdrop-blur-xs"
            onClick={onCloseMobile}
          />
          <div className="ui-slide-in-left relative z-50 flex h-full">{renderSidebarBody(true)}</div>
        </div>
      )}
    </>
  );
};
