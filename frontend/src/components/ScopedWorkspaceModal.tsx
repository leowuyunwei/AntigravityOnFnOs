import React, { useEffect, useMemo, useRef, useState } from 'react';
import { Folder, FolderPlus, FolderOpen, X, Loader2, Check, Search, MessageCircle } from 'lucide-react';
import { api } from '../api/client';
import type { ScopedFolder } from '../types';

export interface ScopedWorkspaceModalProps {
  open: boolean;
  mode: 'create' | 'switch';
  currentLabel?: string;
  allowNoWorkspace?: boolean;
  onSelectNoWorkspace?: () => void | Promise<void>;
  onSelectFolder: (folderName: string, label: string) => void | Promise<void>;
  onClose: () => void;
}

function formatFolderUpdated(iso?: string): string {
  if (!iso) return '';
  const ts = Date.parse(iso);
  if (Number.isNaN(ts)) return '';
  const now = new Date();
  const todayStart = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime();
  const d = new Date(ts);
  const targetStart = new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();
  const diffDays = Math.round((todayStart - targetStart) / 86400000);
  if (diffDays <= 0) return '今天';
  if (diffDays === 1) return '昨天';
  if (diffDays < 30) return `${diffDays}天前`;
  return `${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
}

export const ScopedWorkspaceModal: React.FC<ScopedWorkspaceModalProps> = ({
  open,
  mode,
  currentLabel,
  allowNoWorkspace = false,
  onSelectNoWorkspace,
  onSelectFolder,
  onClose,
}) => {
  const [rootName, setRootName] = useState('');
  const [folders, setFolders] = useState<ScopedFolder[]>([]);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');

  const [newName, setNewName] = useState('');
  const [creating, setCreating] = useState(false);
  const [selecting, setSelecting] = useState<string | null>(null);
  const [filterQuery, setFilterQuery] = useState('');

  const inputRef = useRef<HTMLInputElement | null>(null);
  const mountedRef = useRef(true);
  const isBusy = creating || selecting !== null;

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);

  const loadFolders = async () => {
    setLoading(true);
    setError('');
    try {
      const resp = await api.listWorkspaceFolders();
      if (!mountedRef.current) return;
      setRootName(resp.root_name || '我的工作区');
      setFolders(Array.isArray(resp.folders) ? resp.folders : []);
    } catch (err) {
      if (!mountedRef.current) return;
      setError(err instanceof Error ? err.message : '暂时无法读取你的工作文件夹');
    } finally {
      if (mountedRef.current) {
        setLoading(false);
      }
    }
  };

  useEffect(() => {
    if (!open) return;
    setNewName('');
    setFilterQuery('');
    setSelecting(null);
    void loadFolders();
    const timer = window.setTimeout(() => {
      inputRef.current?.focus();
    }, 60);
    return () => window.clearTimeout(timer);
  }, [open]);

  useEffect(() => {
    if (!open) return;
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !isBusy) {
        onClose();
      }
    };
    document.addEventListener('keydown', handleKeyDown);
    return () => document.removeEventListener('keydown', handleKeyDown);
  }, [open, onClose, isBusy]);

  const filteredFolders = useMemo(() => {
    const q = filterQuery.trim().toLowerCase();
    if (!q) return folders;
    return folders.filter((f) => f.name.toLowerCase().includes(q));
  }, [folders, filterQuery]);

  if (!open) return null;

  const effectiveRoot = rootName || '我的工作区';

  const handleChoose = async (folderName: string, label: string) => {
    if (creating || selecting !== null) return;
    setSelecting(folderName);
    setError('');
    try {
      await onSelectFolder(folderName, label);
    } catch (err) {
      setError(err instanceof Error ? err.message : '选择失败，请重试');
    } finally {
      setSelecting(null);
    }
  };

  const handleCreateAndUse = async (e: React.FormEvent) => {
    e.preventDefault();
    const trimmed = newName.trim();
    if (!trimmed || creating || selecting !== null) return;
    setCreating(true);
    setError('');
    try {
      const res = await api.createWorkspaceFolder(trimmed);
      setNewName('');
      setFolders((prev) =>
        prev.some((f) => f.name === res.folder.name) ? prev : [...prev, res.folder]
      );
      await onSelectFolder(res.folder.name, res.label);
    } catch (err) {
      setError(err instanceof Error ? err.message : '新建文件夹失败，请换个名字试试');
    } finally {
      setCreating(false);
    }
  };

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/50 p-4 backdrop-blur-sm dark:bg-black/70"
      onClick={() => {
        if (!isBusy) onClose();
      }}
      role="dialog"
      aria-modal="true"
      aria-label={mode === 'create' ? '新建对话并选择文件夹' : '切换工作文件夹'}
    >
      <div
        className="ui-pop-in flex max-h-[84vh] w-full max-w-lg flex-col overflow-hidden rounded-2xl border border-slate-200 bg-white shadow-2xl dark:border-slate-700 dark:bg-slate-900"
        onClick={(e) => e.stopPropagation()}
      >
        {/* Header */}
        <div className="flex items-start justify-between gap-3 border-b border-slate-200 px-5 py-4 dark:border-slate-800">
          <div className="flex items-start gap-2.5">
            <span className="mt-0.5 flex h-9 w-9 shrink-0 items-center justify-center rounded-xl bg-amber-50 text-amber-500 dark:bg-amber-500/15 dark:text-amber-400">
              <FolderOpen className="h-5 w-5" />
            </span>
            <div>
              <h3 className="text-sm font-semibold text-slate-900 dark:text-white">
                {mode === 'create' ? '新建对话 — 选择工作文件夹' : '切换工作文件夹'}
              </h3>
              <p className="mt-0.5 text-xs text-slate-500 dark:text-slate-400">
                所有文件都保存在「{effectiveRoot}」中，选一个或新建一个即可开始。
              </p>
            </div>
          </div>
          <button
            type="button"
            onClick={onClose}
            aria-label="关闭"
            className="rounded-lg p-1 text-slate-400 transition hover:bg-slate-100 hover:text-slate-700 dark:hover:bg-slate-800 dark:hover:text-white"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        {/* New folder quick input */}
        <form
          onSubmit={handleCreateAndUse}
          className="border-b border-slate-200 bg-slate-50/70 px-5 py-3.5 dark:border-slate-800 dark:bg-slate-950/50"
        >
          <label className="mb-1.5 block text-xs font-medium text-slate-700 dark:text-slate-200">
            新建一个文件夹
          </label>
          <div className="flex items-center gap-2">
            <input
              ref={inputRef}
              type="text"
              value={newName}
              onChange={(e) => {
                setNewName(e.target.value);
                if (error) setError('');
              }}
              placeholder="例如：旅行计划、菜谱整理、工作周报"
              maxLength={80}
              className={`min-w-0 flex-1 rounded-xl border bg-white px-3 py-2 text-sm text-slate-900 placeholder-slate-400 transition focus:border-indigo-500 focus:outline-none dark:bg-slate-900 dark:text-white dark:placeholder-slate-500 ${
                newName.trim()
                  ? 'border-indigo-400 ring-2 ring-indigo-500/20'
                  : 'border-slate-300 dark:border-slate-700'
              }`}
            />
            <button
              type="submit"
              disabled={!newName.trim() || creating || selecting !== null}
              className="flex shrink-0 items-center gap-1.5 rounded-xl bg-indigo-600 px-3.5 py-2 text-xs font-medium text-white shadow-xs transition hover:bg-indigo-500 disabled:opacity-40"
            >
              {creating ? (
                <Loader2 className="h-3.5 w-3.5 animate-spin" />
              ) : (
                <FolderPlus className="h-3.5 w-3.5" />
              )}
              <span>新建并使用</span>
            </button>
          </div>
        </form>

        {/* Existing folders list */}
        <div className="min-h-[180px] flex-1 space-y-3 overflow-y-auto px-5 py-4">
          {error && (
            <div className="rounded-xl border border-rose-200 bg-rose-50 px-3 py-2 text-xs text-rose-600 dark:border-rose-500/30 dark:bg-rose-500/10 dark:text-rose-300">
              {error}
            </div>
          )}

          {/* Optional: No-workspace pure chat mode */}
          {allowNoWorkspace && onSelectNoWorkspace && (
            <button
              type="button"
              disabled={creating || selecting !== null}
              onClick={async () => {
                if (creating || selecting !== null) return;
                setSelecting('__none__');
                setError('');
                try {
                  await onSelectNoWorkspace();
                } catch (err) {
                  setError(err instanceof Error ? err.message : '切换失败，请重试');
                } finally {
                  setSelecting(null);
                }
              }}
              className="flex w-full items-center justify-between gap-3 rounded-xl border border-indigo-200/90 bg-indigo-50/50 px-3.5 py-3 text-left text-indigo-900 transition duration-150 hover:-translate-y-0.5 hover:border-indigo-400 hover:bg-indigo-50 hover:shadow-xs dark:border-indigo-500/30 dark:bg-indigo-500/10 dark:text-indigo-100 dark:hover:border-indigo-400/60"
            >
              <div className="flex min-w-0 items-center gap-2.5">
                <MessageCircle className="h-5 w-5 shrink-0 text-indigo-500 dark:text-indigo-400" />
                <div className="min-w-0">
                  <div className="truncate text-sm font-medium">暂不关联文件夹（纯对话）</div>
                  <div className="text-[11px] text-indigo-700/80 dark:text-indigo-300/80">
                    只聊天、问答或发图，不访问 NAS 文件夹
                  </div>
                </div>
              </div>
              {selecting === '__none__' && (
                <Loader2 className="h-4 w-4 shrink-0 animate-spin text-indigo-500" />
              )}
            </button>
          )}

          {/* Option: root of Folder A */}
          <button
            type="button"
            disabled={creating || selecting !== null}
            onClick={() => void handleChoose('', effectiveRoot)}
            className={`flex w-full items-center justify-between gap-3 rounded-xl border px-3.5 py-3 text-left transition duration-150 hover:-translate-y-0.5 hover:shadow-xs ${
              currentLabel === effectiveRoot
                ? 'border-indigo-400 bg-indigo-50/70 text-indigo-800 dark:border-indigo-500/60 dark:bg-indigo-500/15 dark:text-indigo-200'
                : 'border-slate-200 bg-white text-slate-800 hover:border-indigo-300 hover:bg-indigo-50/30 dark:border-slate-800 dark:bg-slate-950/60 dark:text-slate-100 dark:hover:border-slate-600'
            }`}
          >
            <div className="flex min-w-0 items-center gap-2.5">
              <FolderOpen className="h-5 w-5 shrink-0 text-amber-500 dark:text-amber-400" />
              <div className="min-w-0">
                <div className="truncate text-sm font-medium">
                  直接使用「{effectiveRoot}」
                </div>
                <div className="text-[11px] text-slate-500 dark:text-slate-400">
                  不建子文件夹，直接放在这里
                </div>
              </div>
            </div>
            {selecting === '' ? (
              <Loader2 className="h-4 w-4 shrink-0 animate-spin text-indigo-500" />
            ) : currentLabel === effectiveRoot ? (
              <Check className="h-4 w-4 shrink-0 text-indigo-600 dark:text-indigo-300" />
            ) : null}
          </button>

          {/* Subfolders section */}
          <div className="space-y-2">
            <div className="flex items-center justify-between gap-2">
              <span className="flex items-center gap-1.5 text-xs font-medium text-slate-500 dark:text-slate-400">
                <span>已有文件夹</span>
                <span className="rounded-full bg-slate-100 px-2 py-0.5 text-[11px] font-semibold tabular-nums text-slate-600 dark:bg-slate-800 dark:text-slate-300">
                  {folders.length}
                </span>
              </span>
              {folders.length > 6 && (
                <div className="relative w-40">
                  <Search className="pointer-events-none absolute top-1/2 left-2 h-3.5 w-3.5 -translate-y-1/2 text-slate-400" />
                  <input
                    type="text"
                    value={filterQuery}
                    onChange={(e) => setFilterQuery(e.target.value)}
                    placeholder="查找..."
                    className="w-full rounded-lg border border-slate-200 bg-slate-50 py-1 pr-2 pl-7 text-xs text-slate-700 placeholder-slate-400 focus:border-indigo-400 focus:bg-white focus:outline-none dark:border-slate-700 dark:bg-slate-950 dark:text-slate-200"
                  />
                </div>
              )}
            </div>

            {loading ? (
              <div className="flex items-center justify-center gap-2 py-8 text-xs text-slate-400">
                <Loader2 className="h-4 w-4 animate-spin" />
                <span>正在加载文件夹...</span>
              </div>
            ) : filteredFolders.length > 0 ? (
              <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                {filteredFolders.map((folder) => {
                  const label = `${effectiveRoot} / ${folder.name}`;
                  const isCurrent = currentLabel === label;
                  const isBusy = selecting === folder.name;
                  return (
                    <button
                      key={folder.name}
                      type="button"
                      disabled={creating || selecting !== null}
                      onClick={() => void handleChoose(folder.name, label)}
                      className={`flex items-center gap-2.5 rounded-xl border px-3 py-2.5 text-left text-sm transition duration-150 hover:-translate-y-0.5 hover:shadow-xs ${
                        isCurrent
                          ? 'border-indigo-400 bg-indigo-50/70 font-medium text-indigo-800 dark:border-indigo-500/60 dark:bg-indigo-500/15 dark:text-indigo-200'
                          : 'border-slate-200 bg-slate-50/60 text-slate-700 hover:border-indigo-300 hover:bg-white dark:border-slate-800 dark:bg-slate-950/40 dark:text-slate-200 dark:hover:border-slate-600 dark:hover:bg-slate-800/80'
                      }`}
                    >
                      <Folder className="h-4 w-4 shrink-0 text-amber-500 dark:text-amber-400" />
                      <div className="min-w-0 flex-1">
                        <div className="truncate">{folder.name}</div>
                        {folder.updated_at && (
                          <div className="text-[10px] font-normal text-slate-400 dark:text-slate-500">
                            {formatFolderUpdated(folder.updated_at)}
                          </div>
                        )}
                      </div>
                      {isBusy ? (
                        <Loader2 className="h-3.5 w-3.5 shrink-0 animate-spin text-indigo-500" />
                      ) : isCurrent ? (
                        <Check className="h-3.5 w-3.5 shrink-0 text-indigo-600 dark:text-indigo-300" />
                      ) : null}
                    </button>
                  );
                })}
              </div>
            ) : folders.length > 0 ? (
              <div className="py-6 text-center text-xs text-slate-400">
                没有找到匹配的文件夹
              </div>
            ) : (
              <div className="rounded-xl border border-dashed border-slate-200 px-4 py-6 text-center text-xs text-slate-400 dark:border-slate-800 dark:text-slate-500">
                还没有子文件夹，在上方输入名称就能创建一个，或者直接点击「直接使用「{effectiveRoot}」」。
              </div>
            )}
          </div>
        </div>

        {/* Footer */}
        <div className="flex items-center justify-end border-t border-slate-200 bg-slate-50 px-5 py-3 dark:border-slate-800 dark:bg-slate-950/60">
          <button
            type="button"
            onClick={onClose}
            className="rounded-xl border border-slate-200 bg-white px-4 py-1.5 text-xs font-medium text-slate-600 transition hover:bg-slate-100 dark:border-slate-700 dark:bg-transparent dark:text-slate-300 dark:hover:bg-slate-800"
          >
            取消
          </button>
        </div>
      </div>
    </div>
  );
};
