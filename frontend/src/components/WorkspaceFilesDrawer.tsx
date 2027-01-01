import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  ArrowUp,
  AtSign,
  Check,
  ChevronRight,
  Copy,
  Download,
  Eye,
  EyeOff,
  File,
  FileCode,
  FileText,
  Folder,
  FolderOpen,
  FolderPlus,
  Image as ImageIcon,
  Loader2,
  RefreshCw,
  Search,
  Upload,
  X,
} from 'lucide-react';
import { api, sessionFileDownloadUrl } from '../api/client';
import { copyToClipboard } from '../utils/fnosBridge';
import type { WorkspaceFileEntry, WorkspaceFilePreview, WorkspaceFilesResponse } from '../types';

export interface WorkspaceFilesDrawerProps {
  open: boolean;
  sessionId: string | null;
  isNovice?: boolean;
  onInsertFileRef: (relPath: string) => void;
  onPreviewImage: (url: string, name: string) => void;
  onClose: () => void;
}

function formatBytes(bytes: number): string {
  if (!bytes || bytes < 1024) return `${bytes || 0} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  if (bytes < 1024 * 1024 * 1024) return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
  return `${(bytes / (1024 * 1024 * 1024)).toFixed(2)} GB`;
}

function isCodeFile(name: string): boolean {
  return /\.(ts|tsx|js|jsx|mjs|cjs|go|py|rs|java|c|h|cpp|hpp|sh|bash|zsh|json|yaml|yml|toml|sql|css|scss|html|htm|vue|svelte)$/i.test(
    name
  );
}

export const WorkspaceFilesDrawer: React.FC<WorkspaceFilesDrawerProps> = ({
  open,
  sessionId,
  isNovice = false,
  onInsertFileRef,
  onPreviewImage,
  onClose,
}) => {
  const [currentRel, setCurrentRel] = useState('');
  const [showHidden, setShowHidden] = useState(false);
  const [data, setData] = useState<WorkspaceFilesResponse | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');
  const [filterQuery, setFilterQuery] = useState('');

  const [creatingDir, setCreatingDir] = useState(false);
  const [newDirName, setNewDirName] = useState('');
  const [mkdirBusy, setMkdirBusy] = useState(false);
  const [uploading, setUploading] = useState(false);
  const fileInputRef = useRef<HTMLInputElement | null>(null);

  const [preview, setPreview] = useState<WorkspaceFilePreview | null>(null);
  const [previewLoading, setPreviewLoading] = useState(false);
  const [previewErr, setPreviewErr] = useState('');
  const [copiedPreview, setCopiedPreview] = useState(false);

  const loadSeqRef = useRef(0);
  const previewSeqRef = useRef(0);
  const lastSessionIdRef = useRef<string | null>(null);
  const copyTimerRef = useRef<number | null>(null);

  const loadDir = useCallback(
    async (relPath: string, hidden = showHidden) => {
      if (!sessionId) return;
      const seq = ++loadSeqRef.current;
      setLoading(true);
      setError('');
      setFilterQuery('');
      try {
        const resp = await api.listSessionFiles(sessionId, relPath, hidden);
        if (loadSeqRef.current !== seq) return;
        setData(resp);
        setCurrentRel(resp.current_rel || '');
      } catch (err) {
        if (loadSeqRef.current !== seq) return;
        setError(err instanceof Error ? err.message : '无法读取工作区文件');
      } finally {
        if (loadSeqRef.current === seq) {
          setLoading(false);
        }
      }
    },
    [sessionId, showHidden]
  );

  useEffect(() => {
    const sessionChanged = lastSessionIdRef.current !== sessionId;
    if (sessionChanged) {
      lastSessionIdRef.current = sessionId;
      setCurrentRel('');
      setData(null);
      setPreview(null);
      setPreviewErr('');
      setCreatingDir(false);
      setNewDirName('');
    }
    if (!open || !sessionId) return;
    if (!sessionChanged) {
      setPreview(null);
      setPreviewErr('');
      setCreatingDir(false);
      setNewDirName('');
    }
    void loadDir(sessionChanged ? '' : currentRel, showHidden);
  }, [open, sessionId]);

  useEffect(() => {
    return () => {
      if (copyTimerRef.current !== null) {
        window.clearTimeout(copyTimerRef.current);
        copyTimerRef.current = null;
      }
    };
  }, []);

  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        if (preview) setPreview(null);
        else onClose();
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [open, preview, onClose]);

  const filteredEntries = useMemo(() => {
    if (!data) return [];
    const q = filterQuery.trim().toLowerCase();
    if (!q) return data.entries;
    return data.entries.filter((e) => e.name.toLowerCase().includes(q));
  }, [data, filterQuery]);

  const breadcrumbs = useMemo(() => {
    const items: { label: string; rel: string }[] = [
      { label: data?.root_name || '根目录', rel: '' },
    ];
    if (!currentRel) return items;
    const parts = currentRel.split('/').filter(Boolean);
    let acc = '';
    for (const part of parts) {
      acc = acc ? `${acc}/${part}` : part;
      items.push({ label: part, rel: acc });
    }
    return items;
  }, [data?.root_name, currentRel]);

  if (!open || !sessionId) return null;

  const handleOpenEntry = async (entry: WorkspaceFileEntry) => {
    if (entry.is_dir) {
      setPreview(null);
      void loadDir(entry.rel_path, showHidden);
      return;
    }
    if (entry.is_image) {
      onPreviewImage(sessionFileDownloadUrl(sessionId, entry.rel_path, true), entry.name);
      return;
    }
    if (entry.is_text) {
      const seq = ++previewSeqRef.current;
      setPreviewLoading(true);
      setPreviewErr('');
      setPreview({ name: entry.name, rel_path: entry.rel_path, size: entry.size, content: '' });
      try {
        const res = await api.previewSessionFile(sessionId, entry.rel_path);
        if (previewSeqRef.current !== seq) return;
        setPreview(res);
      } catch (err) {
        if (previewSeqRef.current !== seq) return;
        setPreviewErr(err instanceof Error ? err.message : '预览失败');
      } finally {
        if (previewSeqRef.current === seq) {
          setPreviewLoading(false);
        }
      }
    }
  };

  const handleCreateDir = async (e: React.FormEvent) => {
    e.preventDefault();
    const trimmed = newDirName.trim();
    if (!trimmed || mkdirBusy) return;
    setMkdirBusy(true);
    setError('');
    try {
      await api.mkdirSessionFile(sessionId, currentRel, trimmed);
      setNewDirName('');
      setCreatingDir(false);
      await loadDir(currentRel, showHidden);
    } catch (err) {
      setError(err instanceof Error ? err.message : '新建文件夹失败');
    } finally {
      setMkdirBusy(false);
    }
  };

  const handleUploadFiles = async (fileList: FileList | File[]) => {
    const files = Array.from(fileList);
    if (files.length === 0 || uploading) return;
    setUploading(true);
    setError('');
    try {
      for (const f of files) {
        await api.uploadSessionFile(sessionId, f, currentRel);
      }
      await loadDir(currentRel, showHidden);
    } catch (err) {
      setError(err instanceof Error ? err.message : '上传文件失败');
    } finally {
      setUploading(false);
    }
  };

  return (
    <div
      className="fixed inset-0 z-40 flex justify-end bg-black/40 backdrop-blur-xs dark:bg-black/60"
      onClick={onClose}
      role="dialog"
      aria-modal="true"
      aria-label="工作区文件浏览器"
    >
      <div
        className="ui-fade-up flex h-full w-full max-w-md flex-col border-l border-slate-200 bg-white shadow-2xl dark:border-slate-800 dark:bg-slate-900"
        onClick={(e) => e.stopPropagation()}
      >
        {/* Header */}
        <div className="flex items-center justify-between gap-2 border-b border-slate-200 px-4 py-3 dark:border-slate-800">
          <div className="flex min-w-0 items-center gap-2">
            <FolderOpen className="h-4 w-4 shrink-0 text-amber-500 dark:text-amber-400" />
            <div className="min-w-0">
              <div className="truncate text-sm font-semibold text-slate-900 dark:text-white">
                工作区文件
              </div>
              <div className="truncate text-[10px] text-slate-500 dark:text-slate-400">
                {data?.root_name || '加载中...'}
              </div>
            </div>
          </div>
          <div className="flex shrink-0 items-center gap-1">
            {!isNovice && (
              <button
                type="button"
                onClick={() => {
                  const next = !showHidden;
                  setShowHidden(next);
                  void loadDir(currentRel, next);
                }}
                title={showHidden ? '隐藏点文件' : '显示隐藏文件'}
                className="rounded-lg p-1.5 text-slate-500 transition hover:bg-slate-100 hover:text-slate-800 dark:text-slate-400 dark:hover:bg-slate-800 dark:hover:text-slate-100"
              >
                {showHidden ? <Eye className="h-4 w-4 text-indigo-500" /> : <EyeOff className="h-4 w-4" />}
              </button>
            )}
            <input
              ref={fileInputRef}
              type="file"
              multiple
              className="hidden"
              onChange={(e) => {
                if (e.target.files) void handleUploadFiles(e.target.files);
                e.target.value = '';
              }}
            />
            <button
              type="button"
              disabled={uploading}
              onClick={() => fileInputRef.current?.click()}
              title="上传文件或电子教材到当前目录 (≤100MB)"
              aria-label="上传文件到当前目录"
              className="rounded-lg p-1.5 text-slate-500 transition hover:bg-slate-100 hover:text-emerald-600 disabled:opacity-40 dark:text-slate-400 dark:hover:bg-slate-800 dark:hover:text-emerald-300"
            >
              {uploading ? <Loader2 className="h-4 w-4 animate-spin" /> : <Upload className="h-4 w-4" />}
            </button>
            <button
              type="button"
              onClick={() => setCreatingDir((v) => !v)}
              title="新建文件夹"
              className="rounded-lg p-1.5 text-slate-500 transition hover:bg-slate-100 hover:text-indigo-600 dark:text-slate-400 dark:hover:bg-slate-800 dark:hover:text-indigo-300"
            >
              <FolderPlus className="h-4 w-4" />
            </button>
            <button
              type="button"
              onClick={() => void loadDir(currentRel, showHidden)}
              title="刷新"
              className="rounded-lg p-1.5 text-slate-500 transition hover:bg-slate-100 hover:text-slate-800 dark:text-slate-400 dark:hover:bg-slate-800 dark:hover:text-slate-100"
            >
              <RefreshCw className={`h-4 w-4 ${loading ? 'animate-spin' : ''}`} />
            </button>
            <button
              type="button"
              onClick={onClose}
              aria-label="关闭文件面板"
              className="rounded-lg p-1.5 text-slate-400 transition hover:bg-slate-100 hover:text-slate-700 dark:hover:bg-slate-800 dark:hover:text-white"
            >
              <X className="h-4 w-4" />
            </button>
          </div>
        </div>

        {/* Inline mkdir form */}
        {creatingDir && (
          <form
            onSubmit={handleCreateDir}
            className="flex items-center gap-2 border-b border-slate-200 bg-slate-50 px-4 py-2.5 dark:border-slate-800 dark:bg-slate-950/60"
          >
            <input
              type="text"
              autoFocus
              value={newDirName}
              onChange={(e) => setNewDirName(e.target.value)}
              placeholder="输入新文件夹名称..."
              maxLength={80}
              className="min-w-0 flex-1 rounded-lg border border-slate-300 bg-white px-2.5 py-1.5 text-xs text-slate-900 focus:border-indigo-500 focus:outline-none dark:border-slate-700 dark:bg-slate-900 dark:text-white"
            />
            <button
              type="submit"
              disabled={!newDirName.trim() || mkdirBusy}
              className="rounded-lg bg-indigo-600 px-3 py-1.5 text-xs font-medium text-white hover:bg-indigo-500 disabled:opacity-40"
            >
              {mkdirBusy ? '创建中...' : '创建'}
            </button>
          </form>
        )}

        {/* Breadcrumbs */}
        <div className="flex items-center gap-0.5 overflow-x-auto border-b border-slate-200/80 bg-slate-50/70 px-3 py-1.5 text-[11px] [scrollbar-width:none] [&::-webkit-scrollbar]:hidden dark:border-slate-800/80 dark:bg-slate-950/40">
          {currentRel && (
            <button
              type="button"
              onClick={() => {
                setPreview(null);
                void loadDir(data?.parent_rel || '', showHidden);
              }}
              title="返回上一级"
              className="mr-1 shrink-0 rounded p-1 text-slate-500 hover:bg-slate-200/70 hover:text-slate-800 dark:text-slate-400 dark:hover:bg-slate-800"
            >
              <ArrowUp className="h-3.5 w-3.5" />
            </button>
          )}
          {breadcrumbs.map((crumb, idx) => {
            const isLast = idx === breadcrumbs.length - 1;
            return (
              <React.Fragment key={crumb.rel || 'root'}>
                {idx > 0 && <ChevronRight className="h-3 w-3 shrink-0 text-slate-300 dark:text-slate-600" />}
                <button
                  type="button"
                  disabled={isLast && !preview}
                  onClick={() => {
                    setPreview(null);
                    void loadDir(crumb.rel, showHidden);
                  }}
                  className={`shrink-0 rounded px-1.5 py-0.5 transition ${
                    isLast && !preview
                      ? 'font-semibold text-slate-800 dark:text-slate-100'
                      : 'text-slate-500 hover:bg-slate-200/70 hover:text-indigo-600 dark:text-slate-400 dark:hover:bg-slate-800'
                  }`}
                >
                  {crumb.label}
                </button>
              </React.Fragment>
            );
          })}
        </div>

        {/* Inline text preview view */}
        {preview ? (
          <div className="flex min-h-0 flex-1 flex-col">
            <div className="flex items-center justify-between gap-2 border-b border-slate-200 bg-slate-50 px-4 py-2 dark:border-slate-800 dark:bg-slate-950/60">
              <div className="min-w-0 flex-1">
                <div className="truncate text-xs font-semibold text-slate-800 dark:text-slate-100">
                  {preview.name}
                </div>
                <div className="text-[10px] text-slate-400 tabular-nums">
                  {formatBytes(preview.size)}
                  {preview.truncated ? ' · 仅显示前 256 KB' : ''}
                </div>
              </div>
              <div className="flex shrink-0 items-center gap-1">
                {!preview.is_binary && preview.content && (
                  <button
                    type="button"
                    onClick={async () => {
                      const ok = await copyToClipboard(preview.content);
                      if (ok) {
                        setCopiedPreview(true);
                        if (copyTimerRef.current !== null) {
                          window.clearTimeout(copyTimerRef.current);
                        }
                        copyTimerRef.current = window.setTimeout(() => {
                          setCopiedPreview(false);
                          copyTimerRef.current = null;
                        }, 1600);
                      }
                    }}
                    className="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-2 py-1 text-[11px] text-slate-600 hover:bg-slate-100 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-300"
                  >
                    {copiedPreview ? (
                      <Check className="h-3 w-3 text-emerald-500" />
                    ) : (
                      <Copy className="h-3 w-3" />
                    )}
                    <span>{copiedPreview ? '已复制' : '复制'}</span>
                  </button>
                )}
                <a
                  href={sessionFileDownloadUrl(sessionId, preview.rel_path)}
                  download={preview.name}
                  className="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-2 py-1 text-[11px] text-slate-600 hover:bg-slate-100 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-300"
                >
                  <Download className="h-3 w-3" />
                  <span>下载</span>
                </a>
                <button
                  type="button"
                  onClick={() => setPreview(null)}
                  className="rounded-lg border border-slate-200 bg-white px-2 py-1 text-[11px] text-slate-600 hover:bg-slate-100 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-300"
                >
                  返回
                </button>
              </div>
            </div>
            <div className="min-h-0 flex-1 overflow-auto p-4">
              {previewLoading ? (
                <div className="flex items-center justify-center gap-2 py-12 text-xs text-slate-400">
                  <Loader2 className="h-4 w-4 animate-spin" />
                  <span>正在加载预览...</span>
                </div>
              ) : previewErr ? (
                <div className="rounded-xl border border-rose-200 bg-rose-50 px-3 py-2 text-xs text-rose-600 dark:border-rose-500/30 dark:bg-rose-500/10 dark:text-rose-300">
                  {previewErr}
                </div>
              ) : preview.is_binary ? (
                <div className="py-12 text-center text-xs text-slate-400">
                  该文件为二进制格式，暂不支持文本预览，请点击右上角下载查看。
                </div>
              ) : (
                <pre className="font-mono text-[11px] leading-relaxed whitespace-pre-wrap break-words text-slate-800 dark:text-slate-200">
                  {preview.content || '（空文件）'}
                </pre>
              )}
            </div>
          </div>
        ) : (
          <div className="min-h-0 flex-1 overflow-y-auto p-3">
            {error && (
              <div className="mb-2 rounded-xl border border-rose-200 bg-rose-50 px-3 py-2 text-xs text-rose-600 dark:border-rose-500/30 dark:bg-rose-500/10 dark:text-rose-300">
                {error}
              </div>
            )}

            {data && data.entries.length > 0 && !loading && (
              <div className="relative mb-2">
                <Search className="pointer-events-none absolute top-1/2 left-2.5 h-3.5 w-3.5 -translate-y-1/2 text-slate-400" />
                <input
                  type="text"
                  value={filterQuery}
                  onChange={(e) => setFilterQuery(e.target.value)}
                  placeholder="筛选当前目录..."
                  className="w-full rounded-lg border border-slate-200 bg-slate-50 py-1.5 pr-7 pl-8 text-xs text-slate-700 placeholder-slate-400 focus:border-indigo-400 focus:bg-white focus:outline-none dark:border-slate-700 dark:bg-slate-950 dark:text-slate-200"
                />
                {filterQuery && (
                  <button
                    type="button"
                    onClick={() => setFilterQuery('')}
                    className="absolute top-1/2 right-2 -translate-y-1/2 rounded p-0.5 text-slate-400 hover:text-slate-600"
                  >
                    <X className="h-3 w-3" />
                  </button>
                )}
              </div>
            )}

            {loading ? (
              <div className="space-y-1.5">
                {Array.from({ length: 7 }).map((_, i) => (
                  <div
                    key={i}
                    className="ui-skeleton h-10 rounded-xl border border-slate-100 dark:border-slate-800/60"
                  />
                ))}
              </div>
            ) : filteredEntries.length === 0 ? (
              <div className="py-12 text-center text-xs text-slate-400 dark:text-slate-500">
                {data && data.entries.length > 0 ? '没有匹配的文件或文件夹' : '当前文件夹为空'}
              </div>
            ) : (
              <div className="space-y-1">
                {filteredEntries.map((entry) => (
                  <div
                    key={entry.rel_path}
                    className="group flex items-center gap-2 rounded-xl px-2.5 py-2 transition hover:bg-slate-100/80 dark:hover:bg-slate-800/60"
                  >
                    <button
                      type="button"
                      onClick={() => void handleOpenEntry(entry)}
                      className="flex min-w-0 flex-1 items-center gap-2.5 text-left"
                    >
                      {entry.is_dir ? (
                        <Folder className="h-4 w-4 shrink-0 text-amber-500 dark:text-amber-400" />
                      ) : entry.is_image ? (
                        <ImageIcon className="h-4 w-4 shrink-0 text-emerald-500 dark:text-emerald-400" />
                      ) : isCodeFile(entry.name) ? (
                        <FileCode className="h-4 w-4 shrink-0 text-indigo-500 dark:text-indigo-400" />
                      ) : entry.is_text ? (
                        <FileText className="h-4 w-4 shrink-0 text-sky-500 dark:text-sky-400" />
                      ) : (
                        <File className="h-4 w-4 shrink-0 text-slate-400" />
                      )}
                      <div className="min-w-0 flex-1">
                        <div className="truncate text-xs font-medium text-slate-800 dark:text-slate-100">
                          {entry.name}
                        </div>
                        {!entry.is_dir && (
                          <div className="text-[10px] text-slate-400 tabular-nums">
                            {formatBytes(entry.size)}
                          </div>
                        )}
                      </div>
                    </button>

                    <div className="flex shrink-0 items-center gap-0.5">
                      {!entry.is_dir && (entry.is_text || entry.is_image) && (
                        <button
                          type="button"
                          onClick={() => void handleOpenEntry(entry)}
                          title="预览"
                          className="rounded-lg p-1.5 text-slate-400 transition hover:bg-white hover:text-indigo-600 dark:hover:bg-slate-700 dark:hover:text-indigo-300"
                        >
                          <Eye className="h-3.5 w-3.5" />
                        </button>
                      )}
                      <button
                        type="button"
                        onClick={() => onInsertFileRef(entry.rel_path)}
                        title="引用到对话输入框"
                        className="rounded-lg p-1.5 text-slate-400 transition hover:bg-white hover:text-indigo-600 dark:hover:bg-slate-700 dark:hover:text-indigo-300"
                      >
                        <AtSign className="h-3.5 w-3.5" />
                      </button>
                      {!entry.is_dir && (
                        <a
                          href={sessionFileDownloadUrl(sessionId, entry.rel_path)}
                          download={entry.name}
                          title="下载"
                          className="rounded-lg p-1.5 text-slate-400 transition hover:bg-white hover:text-emerald-600 dark:hover:bg-slate-700 dark:hover:text-emerald-300"
                        >
                          <Download className="h-3.5 w-3.5" />
                        </a>
                      )}
                    </div>
                  </div>
                ))}
              </div>
            )}
          </div>
        )}
      </div>
    </div>
  );
};
