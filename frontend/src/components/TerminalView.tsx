import React, { useEffect, useRef, useState } from 'react';
import { Terminal as XTerm } from '@xterm/xterm';
import { FitAddon } from '@xterm/addon-fit';
import { WebLinksAddon } from '@xterm/addon-web-links';
import {
  RefreshCw,
  Trash2,
  FolderOpen,
  Terminal,
  Sparkles,
  Info,
  LogIn,
  X,
  Zap,
} from 'lucide-react';
import { api, wsUrl } from '../api/client';
import type { AppSettings, TerminalLaunchRequest } from '../types';
import { DirPickerModal } from './DirPickerModal';

interface TerminalViewProps {
  settings: AppSettings | null;
  theme: 'light' | 'dark';
  launchRequest: TerminalLaunchRequest | null;
  onStatusRefresh: () => void;
}

const LIGHT_XTERM_THEME = {
  background: '#ffffff',
  foreground: '#0f172a',
  cursor: '#4f46e5',
  cursorAccent: '#ffffff',
  selectionBackground: 'rgba(99, 102, 241, 0.22)',
  black: '#0f172a',
  red: '#dc2626',
  green: '#15803d',
  yellow: '#a16207',
  blue: '#2563eb',
  magenta: '#9333ea',
  cyan: '#0e7490',
  white: '#475569',
  brightBlack: '#64748b',
  brightRed: '#ef4444',
  brightGreen: '#16a34a',
  brightYellow: '#ca8a04',
  brightBlue: '#3b82f6',
  brightMagenta: '#a855f7',
  brightCyan: '#0891b2',
  brightWhite: '#1e293b',
};

const DARK_XTERM_THEME = {
  background: '#090d16',
  foreground: '#e2e8f0',
  cursor: '#818cf8',
  cursorAccent: '#090d16',
  selectionBackground: 'rgba(99, 102, 241, 0.35)',
  black: '#1e293b',
  red: '#f87171',
  green: '#4ade80',
  yellow: '#facc15',
  blue: '#60a5fa',
  magenta: '#c084fc',
  cyan: '#22d3ee',
  white: '#e2e8f0',
  brightBlack: '#64748b',
  brightRed: '#fca5a5',
  brightGreen: '#86efac',
  brightYellow: '#fde047',
  brightBlue: '#93c5fd',
  brightMagenta: '#d8b4fe',
  brightCyan: '#67e8f9',
  brightWhite: '#f8fafc',
};

export const TerminalView: React.FC<TerminalViewProps> = ({
  settings,
  theme,
  launchRequest,
  onStatusRefresh,
}) => {
  const [mode, setMode] = useState<'agy' | 'shell' | 'login'>(launchRequest?.mode || 'agy');
  const [workspace, setWorkspace] = useState(
    launchRequest?.workspace || settings?.default_workspace || '/vol1'
  );
  const [conversationId, setConversationId] = useState(launchRequest?.conversationId || '');
  const [connState, setConnState] = useState<'connecting' | 'connected' | 'disconnected'>(
    'connecting'
  );
  const [pickerOpen, setPickerOpen] = useState(false);
  const [reconnectNonce, setReconnectNonce] = useState(0);
  const [pasteError, setPasteError] = useState('');
  const [quickCmdOpen, setQuickCmdOpen] = useState(false);
  const [tipDismissed, setTipDismissed] = useState<boolean>(() => {
    try {
      return window.localStorage.getItem('agy_term_tip_dismissed') === '1';
    } catch {
      return false;
    }
  });
  const [fontSize, setFontSize] = useState<number>(() => {
    try {
      const saved = Number(window.localStorage.getItem('agy_term_font_size'));
      if (saved >= 10 && saved <= 20) return saved;
    } catch {
      // ignore
    }
    return window.innerWidth < 768 ? 12 : 13.5;
  });
  const quickCmdRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    if (!quickCmdOpen) return;
    const onDown = (e: MouseEvent) => {
      if (quickCmdRef.current && !quickCmdRef.current.contains(e.target as Node)) {
        setQuickCmdOpen(false);
      }
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setQuickCmdOpen(false);
    };
    document.addEventListener('mousedown', onDown);
    document.addEventListener('keydown', onKey);
    return () => {
      document.removeEventListener('mousedown', onDown);
      document.removeEventListener('keydown', onKey);
    };
  }, [quickCmdOpen]);

  const containerRef = useRef<HTMLDivElement | null>(null);
  const termRef = useRef<XTerm | null>(null);
  const fitAddonRef = useRef<FitAddon | null>(null);
  const wsRef = useRef<WebSocket | null>(null);
  const manualWorkspaceRef = useRef(Boolean(launchRequest?.workspace));
  const lastSizeRef = useRef({ cols: 0, rows: 0 });
  const pasteErrTimerRef = useRef<number | null>(null);

  useEffect(() => {
    return () => {
      if (pasteErrTimerRef.current !== null) {
        window.clearTimeout(pasteErrTimerRef.current);
      }
    };
  }, []);

  useEffect(() => {
    if (!manualWorkspaceRef.current && settings?.default_workspace) {
      setWorkspace(settings.default_workspace);
    }
  }, [settings?.default_workspace]);

  // Dynamically update xterm font size without reconnecting PTY
  useEffect(() => {
    try {
      window.localStorage.setItem('agy_term_font_size', String(fontSize));
    } catch {
      // ignore
    }
    const term = termRef.current;
    const fitAddon = fitAddonRef.current;
    if (!term) return;
    term.options.fontSize = fontSize;
    try {
      fitAddon?.fit();
      const ws = wsRef.current;
      if (ws && ws.readyState === WebSocket.OPEN) {
        ws.send(JSON.stringify({ type: 'resize', cols: term.cols, rows: term.rows }));
      }
    } catch {
      // ignore resize race
    }
  }, [fontSize]);

  // Dynamically update xterm palette when user toggles global theme without reconnecting PTY
  useEffect(() => {
    if (termRef.current) {
      termRef.current.options.theme = theme === 'dark' ? DARK_XTERM_THEME : LIGHT_XTERM_THEME;
    }
  }, [theme]);

  const lastHandledNonceRef = useRef<number | undefined>(launchRequest?.nonce);

  // Sync external handoff request (e.g., "Open in Terminal" from ChatView)
  useEffect(() => {
    if (!launchRequest) return;
    if (lastHandledNonceRef.current === launchRequest.nonce) return;
    lastHandledNonceRef.current = launchRequest.nonce;
    setMode(launchRequest.mode);
    if (launchRequest.workspace) {
      manualWorkspaceRef.current = true;
      setWorkspace(launchRequest.workspace);
    }
    setConversationId(launchRequest.conversationId || '');
    setReconnectNonce((n) => n + 1);
  }, [launchRequest?.nonce]);

  useEffect(() => {
    if (!containerRef.current) return;

    const term = new XTerm({
      cursorBlink: true,
      fontSize,
      fontFamily:
        'ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, "Liberation Mono", monospace',
      theme: theme === 'dark' ? DARK_XTERM_THEME : LIGHT_XTERM_THEME,
      scrollback: 5000,
    });

    const fitAddon = new FitAddon();
    const linksAddon = new WebLinksAddon();
    term.loadAddon(fitAddon);
    term.loadAddon(linksAddon);
    term.open(containerRef.current);
    fitAddon.fit();

    termRef.current = term;
    fitAddonRef.current = fitAddon;

    let disposed = false;

    const connect = async () => {
      setConnState('connecting');
      term.writeln('\x1b[90m正在建立终端连接...\x1b[0m');

      try {
        const { ticket } = await api.createWSTicket();
        if (disposed) return;

        const params = new URLSearchParams({
          ticket,
          mode,
          workspace,
          cols: String(term.cols || 120),
          rows: String(term.rows || 34),
        });
        if (conversationId) {
          params.set('conversation', conversationId);
        }

        const ws = new WebSocket(wsUrl(`/api/terminal/ws?${params}`));
        ws.binaryType = 'arraybuffer';
        wsRef.current = ws;

        ws.onopen = () => {
          if (disposed) return;
          setConnState('connected');
          term.clear();
          fitAddon.fit();
          term.focus();
          ws.send(JSON.stringify({ type: 'resize', cols: term.cols, rows: term.rows }));
        };

        ws.onmessage = (ev) => {
          if (disposed) return;
          if (ev.data instanceof ArrayBuffer) {
            term.write(new Uint8Array(ev.data));
          } else if (typeof ev.data === 'string') {
            term.write(ev.data);
          }
        };

        ws.onclose = () => {
          if (disposed) return;
          setConnState('disconnected');
          term.writeln(
            mode === 'login'
              ? '\r\n\x1b[32m[登录流程已结束；如已完成授权，可直接切回「Web 对话」开始使用]\x1b[0m'
              : '\r\n\x1b[33m[终端连接已关闭，点击右上角「重连」可重新启动]\x1b[0m'
          );
          onStatusRefresh();
        };

        ws.onerror = () => {
          if (disposed) return;
          setConnState('disconnected');
        };
      } catch (err) {
        if (disposed) return;
        setConnState('disconnected');
        term.writeln(
          `\r\n\x1b[31m[连接失败: ${err instanceof Error ? err.message : String(err)}]\x1b[0m`
        );
      }
    };

    const dataDisp = term.onData((data) => {
      const ws = wsRef.current;
      if (ws && ws.readyState === WebSocket.OPEN) {
        ws.send(JSON.stringify({ type: 'input', data }));
      }
    });

    let resizeRafId: number | null = null;
    const resizeObserver = new ResizeObserver(() => {
      if (resizeRafId !== null) return;
      resizeRafId = window.requestAnimationFrame(() => {
        resizeRafId = null;
        if (disposed) return;
        try {
          fitAddon.fit();
          const cols = term.cols;
          const rows = term.rows;
          if (cols === lastSizeRef.current.cols && rows === lastSizeRef.current.rows) {
            return;
          }
          lastSizeRef.current = { cols, rows };
          const ws = wsRef.current;
          if (ws && ws.readyState === WebSocket.OPEN) {
            ws.send(JSON.stringify({ type: 'resize', cols, rows }));
          }
        } catch {
          // ignore resize race
        }
      });
    });
    resizeObserver.observe(containerRef.current);

    connect();

    return () => {
      disposed = true;
      if (resizeRafId !== null) {
        window.cancelAnimationFrame(resizeRafId);
      }
      resizeObserver.disconnect();
      dataDisp.dispose();
      wsRef.current?.close();
      wsRef.current = null;
      term.dispose();
      termRef.current = null;
      fitAddonRef.current = null;
    };
  }, [mode, workspace, conversationId, reconnectNonce]);

  const sendKey = (data: string) => {
    const ws = wsRef.current;
    if (ws && ws.readyState === WebSocket.OPEN) {
      ws.send(JSON.stringify({ type: 'input', data }));
      termRef.current?.focus();
    }
  };

  return (
    <div className="flex h-full flex-col bg-slate-50 dark:bg-[#090d16]">
      {/* Toolbar */}
      <header className="flex flex-wrap items-center gap-1.5 border-b border-slate-200 bg-white px-3 py-2 sm:gap-2 sm:px-4 sm:py-2.5 dark:border-slate-800 dark:bg-slate-900/90">
        <div className="flex items-center rounded-lg border border-slate-200 bg-slate-100 p-0.5 text-xs dark:border-slate-800 dark:bg-slate-950">
          <button
            onClick={() => setMode('agy')}
            className={`flex items-center gap-1 rounded-md px-2 py-1 font-medium transition sm:gap-1.5 sm:px-2.5 ${
              mode === 'agy'
                ? 'bg-indigo-600 text-white'
                : 'text-slate-600 hover:text-slate-900 dark:text-slate-400 dark:hover:text-slate-200'
            }`}
          >
            <Sparkles className="h-3.5 w-3.5" />
            <span>TUI</span>
          </button>
          <button
            onClick={() => {
              setConversationId('');
              setMode('login');
              setReconnectNonce((n) => n + 1);
            }}
            title="启动无浏览器 OAuth 登录流程（agy login --no-browser）"
            className={`flex items-center gap-1 rounded-md px-2 py-1 font-medium transition sm:gap-1.5 sm:px-2.5 ${
              mode === 'login'
                ? 'bg-indigo-600 text-white'
                : 'text-slate-600 hover:text-slate-900 dark:text-slate-400 dark:hover:text-slate-200'
            }`}
          >
            <LogIn className="h-3.5 w-3.5" />
            <span>登录</span>
          </button>
          <button
            onClick={() => {
              setConversationId('');
              setMode('shell');
            }}
            className={`flex items-center gap-1 rounded-md px-2 py-1 font-medium transition sm:gap-1.5 sm:px-2.5 ${
              mode === 'shell'
                ? 'bg-indigo-600 text-white'
                : 'text-slate-600 hover:text-slate-900 dark:text-slate-400 dark:hover:text-slate-200'
            }`}
          >
            <Terminal className="h-3.5 w-3.5" />
            <span>Shell</span>
          </button>
        </div>

        <button
          onClick={() => setPickerOpen(true)}
          className="flex min-w-0 max-w-[42vw] items-center gap-1.5 rounded-lg border border-slate-200 bg-slate-50 px-2 py-1.5 text-xs text-slate-700 hover:border-indigo-500/60 sm:max-w-xs sm:px-2.5 dark:border-slate-700/80 dark:bg-slate-950 dark:text-slate-200"
        >
          <FolderOpen className="h-3.5 w-3.5 shrink-0 text-amber-500 dark:text-amber-400" />
          <span className="truncate font-mono">{workspace}</span>
        </button>

        {conversationId && (
          <span className="hidden rounded-lg border border-indigo-200 bg-indigo-50 px-2 py-1 font-mono text-[11px] text-indigo-700 sm:inline-block dark:border-indigo-500/30 dark:bg-indigo-500/10 dark:text-indigo-300">
            会话: {conversationId.slice(0, 10)}…
          </span>
        )}

        <div className="ml-auto flex items-center gap-1.5 sm:gap-2">
          <span
            className={`flex items-center gap-1.5 rounded-full px-2 py-1 text-[11px] font-medium sm:px-2.5 ${
              connState === 'connected'
                ? 'bg-emerald-50 text-emerald-700 dark:bg-emerald-500/15 dark:text-emerald-300'
                : connState === 'connecting'
                ? 'bg-amber-50 text-amber-700 dark:bg-amber-500/15 dark:text-amber-300'
                : 'bg-rose-50 text-rose-700 dark:bg-rose-500/15 dark:text-rose-300'
            }`}
          >
            <span
              className={`h-1.5 w-1.5 rounded-full ${
                connState === 'connected'
                  ? 'bg-emerald-500 dark:bg-emerald-400'
                  : connState === 'connecting'
                  ? 'animate-pulse bg-amber-500 dark:bg-amber-400'
                  : 'bg-rose-500 dark:bg-rose-400'
              }`}
            />
            <span className="hidden sm:inline">
              {connState === 'connected'
                ? '已连接'
                : connState === 'connecting'
                ? '连接中'
                : '已断开'}
            </span>
          </span>

          {connState === 'connected' && (mode === 'shell' || mode === 'agy') && (
            <div ref={quickCmdRef} className="relative hidden sm:block">
              <button
                type="button"
                onClick={() => setQuickCmdOpen((v) => !v)}
                title="插入常用快捷命令"
                className="flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-2 py-1.5 text-xs text-slate-600 transition hover:border-indigo-300 hover:text-indigo-600 dark:border-slate-700 dark:bg-slate-800/80 dark:text-slate-300 dark:hover:border-indigo-500/50 dark:hover:text-indigo-300"
              >
                <Zap className="h-3.5 w-3.5" />
                <span>快捷</span>
              </button>
              {quickCmdOpen && (
                <div className="ui-pop-in absolute top-full right-0 z-30 mt-1.5 w-48 rounded-xl border border-slate-200 bg-white p-1 shadow-xl dark:border-slate-700 dark:bg-slate-900">
                  {(mode === 'shell'
                    ? [
                        { label: '查询额度 (agy usage)', cmd: 'agy usage\r' },
                        { label: '模型列表 (agy models)', cmd: 'agy models\r' },
                        { label: '查看版本 (agy --version)', cmd: 'agy --version\r' },
                        { label: '清屏 (clear)', cmd: 'clear\r' },
                      ]
                    : [
                        { label: '配额用量 (/usage)', cmd: '/usage\r' },
                        { label: '切换模型 (/model)', cmd: '/model\r' },
                        { label: '查看状态 (/status)', cmd: '/status\r' },
                        { label: '查看变更 (/diff)', cmd: '/diff\r' },
                      ]
                  ).map((item) => (
                    <button
                      key={item.label}
                      type="button"
                      onClick={() => {
                        sendKey(item.cmd);
                        setQuickCmdOpen(false);
                      }}
                      className="flex w-full items-center rounded-lg px-2.5 py-1.5 text-left text-xs text-slate-700 transition hover:bg-indigo-50 hover:text-indigo-700 dark:text-slate-200 dark:hover:bg-indigo-500/15 dark:hover:text-indigo-300"
                    >
                      {item.label}
                    </button>
                  ))}
                </div>
              )}
            </div>
          )}

          <button
            onClick={() => setFontSize((s) => Math.max(10, s - 1))}
            disabled={fontSize <= 10}
            title="缩小字体"
            className="hidden rounded-lg border border-slate-200 bg-white px-2 py-1.5 font-mono text-xs text-slate-600 hover:bg-slate-100 disabled:opacity-40 sm:inline-flex dark:border-slate-700 dark:bg-slate-800/80 dark:text-slate-300 dark:hover:bg-slate-800"
          >
            A-
          </button>
          <button
            type="button"
            onClick={() => setFontSize(13.5)}
            title="点击恢复默认字号 (13.5px)"
            className="hidden rounded-lg border border-slate-200 bg-slate-50 px-1.5 py-1.5 font-mono text-[11px] text-slate-500 tabular-nums hover:border-indigo-300 hover:text-indigo-600 sm:inline-flex dark:border-slate-700 dark:bg-slate-900 dark:text-slate-400 dark:hover:text-indigo-300"
          >
            {fontSize}px
          </button>
          <button
            onClick={() => setFontSize((s) => Math.min(20, s + 1))}
            disabled={fontSize >= 20}
            title="放大字体"
            className="hidden rounded-lg border border-slate-200 bg-white px-2 py-1.5 font-mono text-xs text-slate-600 hover:bg-slate-100 disabled:opacity-40 sm:inline-flex dark:border-slate-700 dark:bg-slate-800/80 dark:text-slate-300 dark:hover:bg-slate-800"
          >
            A+
          </button>

          <button
            onClick={() => termRef.current?.clear()}
            title="清屏"
            className="flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-2 py-1.5 text-xs text-slate-600 hover:bg-slate-100 hover:text-slate-900 sm:px-2.5 dark:border-slate-700 dark:bg-slate-800/80 dark:text-slate-300 dark:hover:bg-slate-800 dark:hover:text-white"
          >
            <Trash2 className="h-3.5 w-3.5" />
            <span className="hidden sm:inline">清屏</span>
          </button>

          <button
            onClick={() => setReconnectNonce((n) => n + 1)}
            title="重连"
            className="flex items-center gap-1 rounded-lg bg-slate-100 px-2 py-1.5 text-xs text-slate-700 hover:bg-indigo-600 hover:text-white sm:px-2.5 dark:bg-slate-800 dark:text-slate-200"
          >
            <RefreshCw className="h-3.5 w-3.5" />
            <span className="hidden sm:inline">重连</span>
          </button>
        </div>
      </header>

      {/* Helpful tip for NAS headless OAuth (dismissible) */}
      {!tipDismissed && (
        <div className="hidden items-center justify-between gap-2 border-b border-slate-200/80 bg-slate-100/70 px-4 py-1.5 text-[11px] text-slate-600 sm:flex dark:border-slate-800/70 dark:bg-slate-900/40 dark:text-slate-400">
          <div className="flex min-w-0 items-center gap-2">
            <Info className="h-3.5 w-3.5 shrink-0 text-indigo-500 dark:text-indigo-400" />
            <span className="truncate">
              首次登录或使用 <code className="text-slate-800 dark:text-slate-300">/mcp</code>、
              <code className="text-slate-800 dark:text-slate-300">/skills</code>、
              <code className="text-slate-800 dark:text-slate-300">/diff</code> 等 TUI 命令请直接在此交互；已自动注入设置中心的代理与隔离 HOME 目录。
            </span>
          </div>
          <button
            type="button"
            onClick={() => {
              setTipDismissed(true);
              try {
                window.localStorage.setItem('agy_term_tip_dismissed', '1');
              } catch {
                // ignore
              }
            }}
            title="隐藏提示"
            aria-label="隐藏提示"
            className="shrink-0 rounded p-0.5 text-slate-400 transition hover:bg-slate-200/70 hover:text-slate-700 dark:hover:bg-slate-800 dark:hover:text-slate-200"
          >
            <X className="h-3.5 w-3.5" />
          </button>
        </div>
      )}

      {/* XTerm mount */}
      <div
        ref={containerRef}
        className={`min-h-0 flex-1 p-1.5 transition-colors sm:p-2 ${
          theme === 'dark' ? 'bg-[#090d16]' : 'bg-white'
        }`}
      />

      {/* Mobile terminal quick-key bar */}
      {pasteError && (
        <div className="border-t border-amber-200 bg-amber-50 px-3 py-1 text-[11px] text-amber-700 md:hidden dark:border-amber-500/30 dark:bg-amber-500/10 dark:text-amber-300">
          {pasteError}
        </div>
      )}
      <div className="flex shrink-0 items-center gap-1.5 overflow-x-auto border-t border-slate-200 bg-white px-2 pt-1.5 pb-[max(0.375rem,env(safe-area-inset-bottom))] md:hidden dark:border-slate-800 dark:bg-slate-900">
        {[
          { label: 'Esc', data: '\x1b' },
          { label: 'Tab', data: '\t' },
          { label: 'Ctrl+C', data: '\x03' },
          { label: 'Ctrl+D', data: '\x04' },
          { label: 'Ctrl+L', data: '\x0c' },
          { label: '↑', data: '\x1b[A' },
          { label: '↓', data: '\x1b[B' },
          { label: '←', data: '\x1b[D' },
          { label: '→', data: '\x1b[C' },
          { label: 'Enter', data: '\r' },
        ].map((k) => (
          <button
            key={k.label}
            onClick={() => sendKey(k.data)}
            className="shrink-0 rounded-lg border border-slate-200 bg-slate-50 px-2.5 py-1 font-mono text-xs text-slate-700 active:bg-indigo-600 active:text-white dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200"
          >
            {k.label}
          </button>
        ))}
        <button
          type="button"
          onClick={() => setFontSize((s) => Math.max(10, s - 1))}
          disabled={fontSize <= 10}
          aria-label="缩小字体"
          className="shrink-0 rounded-lg border border-slate-200 bg-slate-50 px-2 py-1 font-mono text-xs text-slate-700 disabled:opacity-40 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200"
        >
          A-
        </button>
        <button
          type="button"
          onClick={() => setFontSize((s) => Math.min(20, s + 1))}
          disabled={fontSize >= 20}
          aria-label="放大字体"
          className="shrink-0 rounded-lg border border-slate-200 bg-slate-50 px-2 py-1 font-mono text-xs text-slate-700 disabled:opacity-40 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200"
        >
          A+
        </button>
        <button
          type="button"
          onClick={async () => {
            try {
              const txt = await navigator.clipboard.readText();
              if (txt) {
                setPasteError('');
                sendKey(txt);
              }
            } catch {
              setPasteError('浏览器限制读取剪贴板，请长按终端区域粘贴。');
              if (pasteErrTimerRef.current !== null) {
                window.clearTimeout(pasteErrTimerRef.current);
              }
              pasteErrTimerRef.current = window.setTimeout(() => {
                setPasteError('');
                pasteErrTimerRef.current = null;
              }, 3500);
            }
          }}
          className="shrink-0 rounded-lg border border-indigo-200 bg-indigo-50 px-2.5 py-1 text-xs font-medium text-indigo-700 active:bg-indigo-600 active:text-white dark:border-indigo-500/30 dark:bg-indigo-500/15 dark:text-indigo-300"
        >
          粘贴
        </button>
      </div>

      <DirPickerModal
        open={pickerOpen}
        title="选择终端工作目录"
        initialPath={workspace}
        onClose={() => setPickerOpen(false)}
        onSelect={(chosen) => {
          manualWorkspaceRef.current = true;
          setWorkspace(chosen);
          setPickerOpen(false);
        }}
      />
    </div>
  );
};
