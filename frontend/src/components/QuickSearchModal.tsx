import React, { useEffect, useMemo, useRef, useState } from 'react';
import {
  Archive,
  GraduationCap,
  Keyboard,
  Loader2,
  MessageSquare,
  Plus,
  Search,
  Settings,
  Terminal,
  X,
} from 'lucide-react';
import { api } from '../api/client';
import type { SessionSearchHit, SessionSummary } from '../types';

export interface QuickSearchModalProps {
  open: boolean;
  sessions: SessionSummary[];
  isAdmin: boolean;
  workspaceScoped?: boolean;
  onSelectSession: (sessionId: string, messageId?: string) => void;
  onNewSession: () => void;
  onStartStudy?: () => void;
  onGoToTerminal: () => void;
  onGoToSettings: () => void;
  onOpenShortcuts: () => void;
  onClose: () => void;
}

type PaletteEntry =
  | {
      kind: 'hit';
      key: string;
      sessionId: string;
      messageId?: string;
      title: string;
      subtitle?: string;
      badge?: string;
      archived?: boolean;
    }
  | {
      kind: 'action';
      key: string;
      label: string;
      desc: string;
      icon: React.ReactNode;
      onRun: () => void;
    };

function formatRoleBadge(role?: string): string {
  switch (role) {
    case 'title':
      return '标题';
    case 'user':
      return '我';
    case 'assistant':
      return 'AI';
    case 'workspace':
      return '目录';
    default:
      return '';
  }
}

export const QuickSearchModal: React.FC<QuickSearchModalProps> = ({
  open,
  sessions,
  isAdmin,
  workspaceScoped = false,
  onSelectSession,
  onNewSession,
  onStartStudy,
  onGoToTerminal,
  onGoToSettings,
  onOpenShortcuts,
  onClose,
}) => {
  const [query, setQuery] = useState('');
  const [hits, setHits] = useState<SessionSearchHit[]>([]);
  const [loading, setLoading] = useState(false);
  const [activeIdx, setActiveIdx] = useState(0);
  const inputRef = useRef<HTMLInputElement | null>(null);
  const seqRef = useRef(0);

  useEffect(() => {
    if (!open) return;
    setQuery('');
    setHits([]);
    setLoading(false);
    setActiveIdx(0);
    const t = window.setTimeout(() => {
      inputRef.current?.focus();
    }, 30);
    return () => window.clearTimeout(t);
  }, [open]);

  useEffect(() => {
    if (!open) return;
    const trimmed = query.trim();
    if (!trimmed) {
      seqRef.current += 1;
      setHits([]);
      setLoading(false);
      setActiveIdx(0);
      return;
    }
    const seq = ++seqRef.current;
    setLoading(true);
    const timer = window.setTimeout(() => {
      api
        .searchSessions(trimmed)
        .then((res) => {
          if (seqRef.current !== seq) return;
          setHits(Array.isArray(res.hits) ? res.hits : []);
          setActiveIdx(0);
        })
        .catch(() => {
          if (seqRef.current !== seq) return;
          setHits([]);
        })
        .finally(() => {
          if (seqRef.current === seq) {
            setLoading(false);
          }
        });
    }, 180);
    return () => window.clearTimeout(timer);
  }, [open, query]);

  const entries = useMemo<PaletteEntry[]>(() => {
    const trimmed = query.trim();
    if (trimmed) {
      return hits.map((h) => ({
        kind: 'hit' as const,
        key: `hit-${h.session_id}-${h.message_id || 'top'}`,
        sessionId: h.session_id,
        messageId: h.message_id,
        title: h.title || '新对话',
        subtitle:
          h.snippet ||
          (h.no_workspace
            ? '纯对话（无工作区）'
            : workspaceScoped
              ? h.workspace_label || ''
              : h.workspace || ''),
        badge: formatRoleBadge(h.match_role),
        archived: h.archived,
      }));
    }

    const recent: PaletteEntry[] = sessions.slice(0, 8).map((s) => ({
      kind: 'hit' as const,
      key: `recent-${s.id}`,
      sessionId: s.id,
      title: s.title || '新对话',
      subtitle: s.no_workspace
        ? '纯对话（无工作区）'
        : workspaceScoped
          ? s.workspace_label || ''
          : s.workspace || '',
      archived: s.archived,
    }));

    const actions: PaletteEntry[] = [
      {
        kind: 'action',
        key: 'act-new',
        label: '新建对话',
        desc: '开启一个新的聊天会话',
        icon: <Plus className="h-4 w-4 text-indigo-500" />,
        onRun: () => {
          onClose();
          onNewSession();
        },
      },
      ...(onStartStudy
        ? [
            {
              kind: 'action' as const,
              key: 'act-study',
              label: '进入学习模式',
              desc: '按课程建立文件夹、放入教材并开始探索或考前复习',
              icon: <GraduationCap className="h-4 w-4 text-emerald-500" />,
              onRun: () => {
                onClose();
                onStartStudy();
              },
            },
          ]
        : []),
      ...(isAdmin
        ? [
            {
              kind: 'action' as const,
              key: 'act-term',
              label: '打开内置 Web 终端',
              desc: '进入 TUI 或 Shell 终端',
              icon: <Terminal className="h-4 w-4 text-emerald-500" />,
              onRun: () => {
                onClose();
                onGoToTerminal();
              },
            },
            {
              kind: 'action' as const,
              key: 'act-settings',
              label: '打开设置中心',
              desc: '配置代理、模型、用户权限与远程通道',
              icon: <Settings className="h-4 w-4 text-amber-500" />,
              onRun: () => {
                onClose();
                onGoToSettings();
              },
            },
          ]
        : []),
      {
        kind: 'action',
        key: 'act-shortcuts',
        label: '快捷键与使用技巧',
        desc: '查看全部键盘快捷键',
        icon: <Keyboard className="h-4 w-4 text-slate-500" />,
        onRun: () => {
          onClose();
          onOpenShortcuts();
        },
      },
    ];

    return [...recent, ...actions];
  }, [
    query,
    hits,
    sessions,
    isAdmin,
    workspaceScoped,
    onClose,
    onNewSession,
    onGoToTerminal,
    onGoToSettings,
    onOpenShortcuts,
  ]);

  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault();
        onClose();
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [open, onClose]);

  if (!open) return null;

  const executeEntry = (entry: PaletteEntry) => {
    if (entry.kind === 'hit') {
      onSelectSession(entry.sessionId, entry.messageId);
      onClose();
    } else {
      entry.onRun();
    }
  };

  return (
    <div
      className="fixed inset-0 z-50 flex items-start justify-center bg-black/50 p-4 pt-[12vh] backdrop-blur-xs dark:bg-black/70"
      onClick={onClose}
      role="dialog"
      aria-modal="true"
      aria-label="全局搜索与快捷跳转"
    >
      <div
        className="ui-pop-in flex max-h-[72vh] w-full max-w-xl flex-col overflow-hidden rounded-2xl border border-slate-200 bg-white shadow-2xl dark:border-slate-700 dark:bg-slate-900"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="flex items-center gap-2.5 border-b border-slate-200 px-4 py-3 dark:border-slate-800">
          <Search className="h-4 w-4 shrink-0 text-slate-400" />
          <input
            ref={inputRef}
            type="text"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            onKeyDown={(e) => {
              const isComposing = e.nativeEvent.isComposing || e.keyCode === 229;
              if (isComposing || entries.length === 0) return;
              if (e.key === 'ArrowDown') {
                e.preventDefault();
                setActiveIdx((i) => (i + 1) % entries.length);
              } else if (e.key === 'ArrowUp') {
                e.preventDefault();
                setActiveIdx((i) => (i - 1 + entries.length) % entries.length);
              } else if (e.key === 'Enter') {
                e.preventDefault();
                const target = entries[Math.min(activeIdx, entries.length - 1)];
                if (target) executeEntry(target);
              }
            }}
            placeholder="搜索全部对话标题与聊天内容..."
            className="min-w-0 flex-1 bg-transparent text-sm text-slate-900 placeholder-slate-400 focus:outline-none dark:text-white dark:placeholder-slate-500"
          />
          {loading && <Loader2 className="h-4 w-4 shrink-0 animate-spin text-indigo-500" />}
          {query && (
            <button
              type="button"
              onClick={() => setQuery('')}
              aria-label="清空"
              className="rounded p-0.5 text-slate-400 hover:bg-slate-100 hover:text-slate-600 dark:hover:bg-slate-800"
            >
              <X className="h-3.5 w-3.5" />
            </button>
          )}
          <kbd className="hidden rounded border border-slate-200 bg-slate-50 px-1.5 py-0.5 font-mono text-[10px] text-slate-400 sm:inline-block dark:border-slate-700 dark:bg-slate-800">
            Esc
          </kbd>
        </div>

        <div className="flex-1 overflow-y-auto p-2">
          {query.trim() && !loading && entries.length === 0 ? (
            <div className="py-10 text-center text-xs text-slate-400 dark:text-slate-500">
              未找到包含「{query.trim()}」的对话或消息
            </div>
          ) : (
            <div className="space-y-0.5">
              {entries.map((entry, idx) => {
                const active = idx === Math.min(activeIdx, entries.length - 1);
                const showActionsHeader =
                  !query.trim() &&
                  entry.kind === 'action' &&
                  (idx === 0 || entries[idx - 1].kind === 'hit');
                const showRecentHeader = !query.trim() && idx === 0 && entry.kind === 'hit';
                return (
                  <React.Fragment key={entry.key}>
                    {showRecentHeader && (
                      <div className="px-2.5 pt-1 pb-1 text-[10px] font-semibold tracking-wider text-slate-400 uppercase dark:text-slate-500">
                        最近对话
                      </div>
                    )}
                    {showActionsHeader && (
                      <div className="mt-2 border-t border-slate-100 px-2.5 pt-2.5 pb-1 text-[10px] font-semibold tracking-wider text-slate-400 uppercase dark:border-slate-800 dark:text-slate-500">
                        快捷操作
                      </div>
                    )}
                    <button
                      type="button"
                      onMouseEnter={() => setActiveIdx(idx)}
                      onClick={() => executeEntry(entry)}
                      className={`flex w-full items-center gap-2.5 rounded-xl px-3 py-2 text-left text-xs transition ${
                        active
                          ? 'bg-indigo-50 text-indigo-800 dark:bg-indigo-500/20 dark:text-indigo-200'
                          : 'text-slate-700 hover:bg-slate-100 dark:text-slate-200 dark:hover:bg-slate-800/70'
                      }`}
                    >
                      {entry.kind === 'hit' ? (
                        <>
                          {entry.archived ? (
                            <Archive className="h-4 w-4 shrink-0 text-slate-400" />
                          ) : (
                            <MessageSquare className="h-4 w-4 shrink-0 text-indigo-500/80 dark:text-indigo-400" />
                          )}
                          <div className="min-w-0 flex-1">
                            <div className="flex items-center gap-1.5">
                              <span className="truncate font-medium">{entry.title}</span>
                              {entry.archived && (
                                <span className="shrink-0 rounded bg-slate-100 px-1.5 py-0.5 text-[9px] text-slate-500 dark:bg-slate-800 dark:text-slate-400">
                                  已归档
                                </span>
                              )}
                              {entry.badge && (
                                <span className="shrink-0 rounded bg-indigo-100/80 px-1.5 py-0.5 text-[9px] font-medium text-indigo-700 dark:bg-indigo-500/25 dark:text-indigo-200">
                                  {entry.badge}
                                </span>
                              )}
                            </div>
                            {entry.subtitle && (
                              <div className="mt-0.5 truncate text-[11px] text-slate-400 dark:text-slate-500">
                                {entry.subtitle}
                              </div>
                            )}
                          </div>
                        </>
                      ) : (
                        <>
                          <span className="flex h-7 w-7 shrink-0 items-center justify-center rounded-lg bg-slate-100 dark:bg-slate-800">
                            {entry.icon}
                          </span>
                          <div className="min-w-0 flex-1">
                            <div className="font-medium">{entry.label}</div>
                            <div className="truncate text-[10px] text-slate-400">
                              {entry.desc}
                            </div>
                          </div>
                        </>
                      )}
                    </button>
                  </React.Fragment>
                );
              })}
            </div>
          )}
        </div>
      </div>
    </div>
  );
};
