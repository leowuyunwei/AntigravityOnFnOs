import React, { useEffect, useMemo, useRef, useState } from 'react';
import ReactMarkdown, { defaultUrlTransform } from 'react-markdown';
import remarkGfm from 'remark-gfm';
import {
  ArrowDown,
  ArrowUp,
  ArchiveRestore,
  Square,
  FolderOpen,
  FolderPlus,
  Plus,
  X,
  Terminal,
  Brain,
  Wrench,
  ChevronDown,
  ChevronRight,
  Copy,
  Download,
  ExternalLink,
  Pencil,
  Pin,
  PinOff,
  RotateCcw,
  Sparkles,
  AlertTriangle,
  Briefcase,
  Shield,
  ShieldCheck,
  Check,
  CheckCircle2,
  Loader2,
  MessageCircle,
  Paperclip,
  FileText,
  Zap,
  Slash,
  Search,
  ChevronUp,
  Bookmark,
  Trash2,
  GitBranch,
  MoreHorizontal,
  Eraser,
  Bell,
  BellOff,
  GraduationCap,
  Compass,
  ClipboardCheck,
  Calendar,
  Upload,
} from 'lucide-react';
import { api, apiUrl, HTTPError, streamSessionChat, subscribeSessionStream } from '../api/client';
import type {
  AgyStatus,
  AgyUsage,
  AppSettings,
  Attachment,
  ChatMessage,
  ChatRunSnapshot,
  ChatSSEEvent,
  ChatSession,
  CourseFolderResult,
  CurrentUser,
  ModelOption,
  PermissionRequest,
  ScopedFolder,
  StudyMode,
  ToolCall,
} from '../types';
import { DirPickerModal } from './DirPickerModal';
import { ModelEffortMenu } from './ModelEffortMenu';
import { ScopedWorkspaceModal } from './ScopedWorkspaceModal';
import { StudySetupPanel } from './StudySetupPanel';
import { WorkspaceFilesDrawer } from './WorkspaceFilesDrawer';
import { copyToClipboard, extractLocalFilePath, openPathInFnOS } from '../utils/fnosBridge';
import {
  detectNovicePreset,
  resolveNovicePresets,
  resolveSelectionDisplay,
  type NovicePresetId,
} from '../utils/modelCatalog';
import {
  formatGroupTooltip,
  getQuotaTone,
  matchQuotaGroupForModel,
  pickTightestBucket,
} from '../utils/quota';

const markdownUrlTransform = (url: string): string => {
  if (/^file:\/\//i.test(url)) return url;
  return defaultUrlTransform(url);
};

interface SlashCommandItem {
  cmd: string;
  desc: string;
  category: 'workflow' | 'session' | 'tools';
}

const SLASH_COMMANDS: SlashCommandItem[] = [
  { cmd: '/plan', desc: '先制定详细实现计划再执行', category: 'workflow' },
  { cmd: '/grill-me', desc: '交互式追问并对齐方案细节', category: 'workflow' },
  { cmd: '/goal', desc: '设定长期目标并持续推进', category: 'workflow' },
  { cmd: '/boost', desc: '增强当前任务的推理与规划深度', category: 'workflow' },
  { cmd: '/swarm', desc: '多代理并行协作处理复杂任务', category: 'workflow' },
  { cmd: '/teamwork', desc: '启动团队协作模式拆分执行', category: 'workflow' },
  { cmd: '/learn', desc: '学习当前工作区规范与项目结构', category: 'workflow' },
  { cmd: '/compact', desc: '压缩当前对话上下文释放空间', category: 'session' },
  { cmd: '/btw', desc: '顺带提问而不打断当前主线', category: 'session' },
  { cmd: '/context', desc: '查看当前上下文占用情况', category: 'session' },
  { cmd: '/usage', desc: '查看 Token 与配额使用统计', category: 'session' },
  { cmd: '/model', desc: '查看或切换当前对话模型', category: 'session' },
  { cmd: '/effort', desc: '查看或调整当前思考强度', category: 'session' },
  { cmd: '/agents', desc: '查看可用的子代理列表', category: 'tools' },
  { cmd: '/diff', desc: '查看当前工作区代码变更', category: 'tools' },
  { cmd: '/codesearch', desc: '在工作区中快速检索代码', category: 'tools' },
  { cmd: '/permissions', desc: '查看当前权限与工具执行策略', category: 'tools' },
];

const PROMPT_TEMPLATES_STORAGE_KEY = 'agy_prompt_templates_v1';

interface PromptTemplate {
  id: string;
  title: string;
  content: string;
  builtin?: boolean;
}

const DEFAULT_PROMPT_TEMPLATES: PromptTemplate[] = [
  {
    id: 'tpl-nas-audit',
    title: 'NAS 目录排查',
    content:
      '请检查当前工作区的目录结构、磁盘占用与大文件分布，给出整理建议（先不要删除或移动任何文件）。',
    builtin: true,
  },
  {
    id: 'tpl-code-review',
    title: '代码评审与风险排查',
    content:
      '请全面审查当前项目近期修改的代码，重点排查安全漏洞、并发竞态、边界条件和可维护性问题，并给出具体修复建议。',
    builtin: true,
  },
  {
    id: 'tpl-docker-compose',
    title: 'Docker Compose 体检',
    content:
      '请检查当前目录中的 docker-compose / compose.yaml 配置，优化卷挂载、端口安全、健康检查与环境变量管理。',
    builtin: true,
  },
  {
    id: 'tpl-log-diagnose',
    title: '日志报错诊断',
    content:
      '请分析我接下来提供的日志或错误信息，定位根因，按可能性从高到低列出排查步骤与修复方案。',
    builtin: true,
  },
];

function loadCustomPromptTemplates(): PromptTemplate[] {
  try {
    const raw = window.localStorage.getItem(PROMPT_TEMPLATES_STORAGE_KEY);
    if (!raw) return [];
    const parsed = JSON.parse(raw);
    if (!Array.isArray(parsed)) return [];
    return parsed
      .filter(
        (item): item is PromptTemplate =>
          Boolean(
            item &&
              typeof item.id === 'string' &&
              typeof item.title === 'string' &&
              typeof item.content === 'string'
          )
      )
      .map((item) => ({ id: item.id, title: item.title, content: item.content }));
  } catch {
    return [];
  }
}

function saveCustomPromptTemplates(list: PromptTemplate[]): void {
  try {
    window.localStorage.setItem(PROMPT_TEMPLATES_STORAGE_KEY, JSON.stringify(list));
  } catch {
    // ignore storage errors
  }
}

function formatElapsed(sec: number): string {
  if (sec < 60) return `${sec}s`;
  const m = Math.floor(sec / 60);
  const s = sec % 60;
  return `${m}m ${String(s).padStart(2, '0')}s`;
}

function getTimeGreeting(): string {
  const h = new Date().getHours();
  if (h >= 5 && h < 9) return '早上好';
  if (h >= 9 && h < 12) return '上午好';
  if (h >= 12 && h < 14) return '中午好';
  if (h >= 14 && h < 18) return '下午好';
  return '晚上好';
}

function formatChineseElapsed(sec: number): string {
  if (sec < 60) return `${sec} 秒`;
  const m = Math.floor(sec / 60);
  const s = sec % 60;
  return `${m} 分 ${s} 秒`;
}

function describeNoviceActivity(
  msg: ChatMessage,
  stopping: boolean
): { text: string; completedCount: number; hasRunningTool: boolean } {
  const tools = msg.tool_calls || [];
  let completedCount = 0;
  let activeTool: ToolCall | null = null;
  for (const tc of tools) {
    if (tc.status === 'done') completedCount += 1;
    if (tc.status === 'running') activeTool = tc;
  }
  if (stopping) {
    return { text: '正在停止当前任务…', completedCount, hasRunningTool: Boolean(activeTool) };
  }
  if (activeTool) {
    const name = (activeTool.name || '').toLowerCase();
    let text = '正在处理你的请求…';
    if (/read|view|cat|list|ls|glob|stat|dir/.test(name)) {
      text = '正在查看文件与资料…';
    } else if (/search|grep|find|web|fetch|browse|query/.test(name)) {
      text = '正在查找相关信息…';
    } else if (/write|edit|patch|create|save|mkdir|move|mv|cp|copy|rename|delete|rm|remove/.test(name)) {
      text = '正在整理并更新文件…';
    } else if (/run|exec|bash|sh|cmd|command|shell|terminal|python|script/.test(name)) {
      text = '正在后台处理任务…';
    } else if (/agent|subagent|task|plan|swarm/.test(name)) {
      text = '正在拆解并处理步骤…';
    }
    return { text, completedCount, hasRunningTool: true };
  }
  if (msg.thinking && !msg.content) {
    return { text: '正在构思回答…', completedCount, hasRunningTool: false };
  }
  if (!msg.content) {
    return { text: '正在准备回复…', completedCount, hasRunningTool: false };
  }
  return { text: '正在回复…', completedCount, hasRunningTool: false };
}

function formatPermissionKindLabel(kind?: string): string {
  switch ((kind || '').toLowerCase()) {
    case 'execute':
      return '执行命令';
    case 'delete':
      return '删除文件';
    case 'edit':
      return '编辑文件';
    case 'write':
      return '写入文件';
    case 'move':
      return '移动文件';
    case 'read':
      return '读取文件';
    case 'search':
      return '检索内容';
    case 'fetch':
      return '网络请求';
    default:
      return kind || '';
  }
}

function extractReactText(node: React.ReactNode): string {
  if (node === null || node === undefined || typeof node === 'boolean') return '';
  if (typeof node === 'string' || typeof node === 'number') return String(node);
  if (Array.isArray(node)) return node.map(extractReactText).join('');
  if (React.isValidElement<{ children?: React.ReactNode }>(node)) {
    return extractReactText(node.props.children);
  }
  return '';
}

function summarizeToolInput(input?: string): string {
  if (!input) return '';
  const trimmed = input.trim();
  if (!trimmed) return '';
  if (trimmed.startsWith('{')) {
    try {
      const parsed = JSON.parse(trimmed) as Record<string, unknown>;
      const preferredKeys = [
        'command',
        'CommandLine',
        'cmd',
        'file_path',
        'path',
        'Path',
        'url',
        'query',
        'pattern',
        'description',
      ];
      for (const k of preferredKeys) {
        const val = parsed[k];
        if (typeof val === 'string' && val.trim()) {
          const single = val.replace(/\s+/g, ' ').trim();
          return single.length > 64 ? `${single.slice(0, 64)}…` : single;
        }
      }
    } catch {
      // fall through to plain line summary
    }
  }
  const firstLine = trimmed
    .split(/\r?\n/)
    .map((line) => line.trim())
    .find(Boolean);
  if (!firstLine) return '';
  const single = firstLine.replace(/\s+/g, ' ');
  return single.length > 64 ? `${single.slice(0, 64)}…` : single;
}

const CopyButton: React.FC<{
  text: string;
  label?: string;
  copiedLabel?: string;
  title?: string;
  className?: string;
}> = ({ text, label = '复制', copiedLabel = '已复制', title, className = '' }) => {
  const [copied, setCopied] = useState(false);
  const timerRef = useRef<number | null>(null);

  useEffect(() => {
    return () => {
      if (timerRef.current !== null) {
        window.clearTimeout(timerRef.current);
      }
    };
  }, []);

  const handleCopy = async (e: React.MouseEvent<HTMLButtonElement>) => {
    e.stopPropagation();
    const ok = await copyToClipboard(text);
    if (!ok) return;
    setCopied(true);
    if (timerRef.current !== null) {
      window.clearTimeout(timerRef.current);
    }
    timerRef.current = window.setTimeout(() => {
      setCopied(false);
      timerRef.current = null;
    }, 1800);
  };

  return (
    <button
      type="button"
      onClick={handleCopy}
      title={title || label}
      className={`inline-flex items-center gap-1 rounded-md px-1.5 py-0.5 text-[11px] font-medium transition ${className}`}
    >
      {copied ? (
        <Check className="h-3 w-3 shrink-0 text-emerald-500 dark:text-emerald-400" />
      ) : (
        <Copy className="h-3 w-3 shrink-0" />
      )}
      <span>{copied ? copiedLabel : label}</span>
    </button>
  );
};

const CodeBlock: React.FC<{ children?: React.ReactNode }> = ({ children }) => {
  const childEl = React.isValidElement<{ className?: string; children?: React.ReactNode }>(children)
    ? children
    : null;
  const className = childEl?.props?.className || '';
  const langMatch = /language-([^\s]+)/i.exec(className);
  const lang = langMatch ? langMatch[1] : '';
  const rawCode = extractReactText(childEl ? childEl.props.children : children).replace(/\n$/, '');
  const lineCount = rawCode ? rawCode.split('\n').length : 0;
  const isLong = lineCount > 28;
  const [collapsed, setCollapsed] = useState(isLong);

  return (
    <div className="my-3 overflow-hidden rounded-xl border border-slate-200 bg-slate-100/90 dark:border-slate-700/80 dark:bg-[#0b1120]">
      <div className="flex items-center justify-between gap-2 border-b border-slate-200/80 bg-slate-200/50 px-3 py-1.5 dark:border-slate-800/80 dark:bg-slate-900/80">
        <div className="flex min-w-0 items-center gap-1.5">
          <span className="truncate font-mono text-[10px] font-medium uppercase tracking-wide text-slate-500 dark:text-slate-400">
            {lang || 'code'}
          </span>
          {lineCount >= 10 && (
            <span className="shrink-0 rounded bg-slate-200/80 px-1.5 py-0.5 font-mono text-[10px] text-slate-500 tabular-nums dark:bg-slate-800 dark:text-slate-400">
              {lineCount} 行
            </span>
          )}
        </div>
        <div className="flex shrink-0 items-center gap-1">
          {isLong && (
            <button
              type="button"
              onClick={() => setCollapsed((v) => !v)}
              className="inline-flex items-center gap-0.5 rounded-md px-1.5 py-0.5 text-[11px] font-medium text-slate-600 transition hover:bg-white hover:text-slate-900 dark:text-slate-400 dark:hover:bg-slate-800 dark:hover:text-slate-100"
            >
              {collapsed ? (
                <>
                  <ChevronDown className="h-3 w-3" />
                  <span>展开</span>
                </>
              ) : (
                <>
                  <ChevronUp className="h-3 w-3" />
                  <span>收起</span>
                </>
              )}
            </button>
          )}
          <CopyButton
            text={rawCode}
            title="复制代码"
            className="text-slate-600 hover:bg-white hover:text-slate-900 dark:text-slate-400 dark:hover:bg-slate-800 dark:hover:text-slate-100"
          />
        </div>
      </div>
      <div className="relative">
        <pre
          className={`code-block-pre overflow-x-auto px-3.5 py-3 text-[0.82rem] leading-relaxed text-slate-900 dark:text-slate-200 ${
            collapsed ? 'max-h-72 overflow-y-hidden' : ''
          }`}
        >
          {children}
        </pre>
        {collapsed && (
          <div className="pointer-events-none absolute inset-x-0 bottom-0 flex items-end justify-center bg-gradient-to-t from-slate-100 via-slate-100/90 to-transparent pt-12 pb-2.5 dark:from-[#0b1120] dark:via-[#0b1120]/90">
            <button
              type="button"
              onClick={() => setCollapsed(false)}
              className="pointer-events-auto inline-flex items-center gap-1 rounded-full border border-slate-300/90 bg-white/95 px-3 py-1 text-[11px] font-medium text-slate-700 shadow-xs transition hover:border-indigo-400 hover:text-indigo-600 dark:border-slate-700 dark:bg-slate-900/95 dark:text-slate-200 dark:hover:border-indigo-500/60 dark:hover:text-indigo-300"
            >
              <ChevronDown className="h-3 w-3" />
              <span>展开全部 ({lineCount} 行)</span>
            </button>
          </div>
        )}
      </div>
    </div>
  );
};

const PERMISSION_OPTIONS: {
  value: string;
  label: string;
  shortLabel: string;
  desc: string;
  safeAuto?: boolean;
  danger?: boolean;
}[] = [
  {
    value: 'default',
    label: '标准模式 (default)',
    shortLabel: '标准',
    desc: '执行敏感操作前询问确认',
  },
  {
    value: 'accept-edits',
    label: '自动接受编辑 (accept-edits)',
    shortLabel: '自动编辑',
    desc: '自动批准文件修改，命令仍需确认',
  },
  {
    value: 'auto-safe',
    label: '安全自动批准 (auto-safe)',
    shortLabel: '自动批准',
    desc: '自动批准常规读写与安全命令，拦截影响系统运行的操作',
    safeAuto: true,
  },
  {
    value: 'plan',
    label: '仅规划 (plan)',
    shortLabel: '仅规划',
    desc: '只读分析与方案规划，不改文件',
  },
  {
    value: 'bypass',
    label: '跳过权限确认 (危险)',
    shortLabel: '跳过确认',
    desc: '自动执行所有编辑与终端命令',
    danger: true,
  },
];

function formatFileSize(bytes: number): string {
  if (!bytes || bytes < 1024) return `${bytes || 0} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

function formatMsgTime(iso?: string): string {
  if (!iso) return '';
  const ts = Date.parse(iso);
  if (Number.isNaN(ts)) return '';
  const d = new Date(ts);
  const now = new Date();
  const sameDay =
    d.getFullYear() === now.getFullYear() &&
    d.getMonth() === now.getMonth() &&
    d.getDate() === now.getDate();
  const hh = String(d.getHours()).padStart(2, '0');
  const mm = String(d.getMinutes()).padStart(2, '0');
  if (sameDay) return `${hh}:${mm}`;
  const mo = String(d.getMonth() + 1).padStart(2, '0');
  const day = String(d.getDate()).padStart(2, '0');
  return `${mo}-${day} ${hh}:${mm}`;
}

function getDayKey(iso?: string): string {
  if (!iso) return '';
  const ts = Date.parse(iso);
  if (Number.isNaN(ts)) return '';
  const d = new Date(ts);
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
}

function formatDateDivider(iso?: string): string {
  if (!iso) return '';
  const ts = Date.parse(iso);
  if (Number.isNaN(ts)) return '';
  const d = new Date(ts);
  const now = new Date();
  const todayStart = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime();
  const targetStart = new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();
  const diffDays = Math.round((todayStart - targetStart) / 86400000);
  if (diffDays === 0) return '今天';
  if (diffDays === 1) return '昨天';
  if (d.getFullYear() === now.getFullYear()) {
    return `${d.getMonth() + 1}月${d.getDate()}日`;
  }
  return `${d.getFullYear()}年${d.getMonth() + 1}月${d.getDate()}日`;
}

interface ChatViewProps {
  session: ChatSession | null;
  settings: AppSettings | null;
  agyStatus: AgyStatus | null;
  models: ModelOption[];
  usage?: AgyUsage | null;
  usageLoading?: boolean;
  isAdmin?: boolean;
  currentUser?: CurrentUser | null;
  searchTriggerNonce?: number;
  studyEntryNonce?: number;
  jumpToMessage?: { sessionId: string; messageId: string; nonce: number } | null;
  onRefreshModels: () => void;
  onRefreshUsage?: () => void;
  onRefreshStatus: () => void;
  onSessionUpdated: (sess: ChatSession) => void;
  onCreateSession: (opts?: {
    title?: string;
    workspace?: string;
    workspaceFolder?: string;
    novicePreset?: NovicePresetId;
    noWorkspace?: boolean;
    studyMode?: StudyMode;
    studyCourse?: string;
    studyExamDate?: string;
    studyExamScope?: string;
  }) => Promise<ChatSession | null>;
  onRenameSession?: (id: string, title: string) => Promise<void>;
  onArchiveSession?: (id: string, archived: boolean) => Promise<void>;
  onPinSession?: (id: string, pinned: boolean) => Promise<void>;
  onForkSession?: (id: string, upToMessageId?: string) => Promise<void>;
  onClearSession?: (id: string) => Promise<void>;
  notifyEnabled?: boolean;
  onToggleNotify?: () => void;
  onPendingPermCountChange?: (count: number) => void;
  onStreamingChange?: (streaming: boolean) => void;
  onOpenInTerminal: (workspace: string, conversationId?: string) => void;
  onGoToSettings: () => void;
  onGoToTerminal: () => void;
}

const ThinkingBlock: React.FC<{
  thinking: string;
  isStreaming?: boolean;
  hasContent?: boolean;
}> = ({ thinking, isStreaming = false, hasContent = false }) => {
  const userToggledRef = useRef(false);
  const [open, setOpen] = useState(Boolean(isStreaming && !hasContent));

  useEffect(() => {
    if (userToggledRef.current) return;
    if (hasContent || !isStreaming) {
      setOpen(false);
    } else {
      setOpen(true);
    }
  }, [hasContent, isStreaming]);

  if (!thinking) return null;

  const activelyThinking = isStreaming && !hasContent;

  return (
    <div className="mb-3 overflow-hidden rounded-xl border border-indigo-200 bg-indigo-50/70 dark:border-indigo-500/20 dark:bg-indigo-950/20">
      <button
        type="button"
        onClick={() => {
          userToggledRef.current = true;
          setOpen((v) => !v);
        }}
        className="flex w-full items-center gap-2 px-3 py-2 text-left text-xs font-medium text-indigo-700 hover:bg-indigo-100/70 dark:text-indigo-300 dark:hover:bg-indigo-500/10"
      >
        <Brain className="h-3.5 w-3.5 shrink-0" />
        <span>{activelyThinking ? '正在深度思考...' : '思考过程'}</span>
        {activelyThinking && (
          <span className="h-1.5 w-1.5 shrink-0 animate-pulse rounded-full bg-indigo-500 dark:bg-indigo-400" />
        )}
        {!open && (
          <span className="rounded bg-indigo-100/80 px-1.5 py-0.5 font-mono text-[10px] font-normal text-indigo-600/80 dark:bg-indigo-500/15 dark:text-indigo-300/80">
            {thinking.length} 字
          </span>
        )}
        <span className="ml-auto text-slate-400">
          {open ? <ChevronDown className="h-3.5 w-3.5" /> : <ChevronRight className="h-3.5 w-3.5" />}
        </span>
      </button>
      {open && (
        <div className="border-t border-indigo-200/80 px-3 py-2.5 dark:border-indigo-500/15">
          <div className="mb-1.5 flex items-center justify-between text-[10px] text-indigo-600/80 dark:text-indigo-300/80">
            <span className="font-mono tabular-nums">{thinking.length} 字</span>
            <CopyButton
              text={thinking}
              title="复制思考过程"
              className="text-indigo-600 hover:bg-indigo-100/80 hover:text-indigo-800 dark:text-indigo-300 dark:hover:bg-indigo-500/20 dark:hover:text-indigo-100"
            />
          </div>
          <div className="font-mono text-xs whitespace-pre-wrap text-slate-700 dark:text-slate-300/90">
            {thinking}
          </div>
        </div>
      )}
    </div>
  );
};

const ToolCallCard: React.FC<{ tool: ToolCall }> = ({ tool }) => {
  const [open, setOpen] = useState(false);
  const inputPreview = useMemo(() => summarizeToolInput(tool.input), [tool.input]);

  return (
    <div className="overflow-hidden rounded-xl border border-slate-200 bg-slate-50 text-xs dark:border-slate-700/80 dark:bg-slate-950/70">
      <button
        type="button"
        onClick={() => setOpen(!open)}
        className="flex w-full items-center gap-2 px-3 py-2 text-left hover:bg-slate-100 dark:hover:bg-slate-800/60"
      >
        {tool.status === 'running' ? (
          <Loader2 className="h-3.5 w-3.5 shrink-0 animate-spin text-amber-500 dark:text-amber-400" />
        ) : tool.status === 'error' ? (
          <AlertTriangle className="h-3.5 w-3.5 shrink-0 text-rose-500 dark:text-rose-400" />
        ) : (
          <CheckCircle2 className="h-3.5 w-3.5 shrink-0 text-emerald-500 dark:text-emerald-400" />
        )}
        <Wrench className="h-3.5 w-3.5 shrink-0 text-slate-400" />
        <span className="shrink-0 font-mono font-medium text-slate-800 dark:text-slate-200">
          {tool.name || 'Tool'}
        </span>
        {!open && inputPreview && (
          <span className="min-w-0 flex-1 truncate font-mono text-[11px] text-slate-400 dark:text-slate-500">
            {inputPreview}
          </span>
        )}
        <span
          className={`${!open && inputPreview ? 'shrink-0' : 'ml-auto shrink-0'} text-[10px] uppercase text-slate-400 dark:text-slate-500`}
        >
          {tool.status}
        </span>
        {open ? (
          <ChevronDown className="h-3.5 w-3.5 shrink-0 text-slate-400" />
        ) : (
          <ChevronRight className="h-3.5 w-3.5 shrink-0 text-slate-400" />
        )}
      </button>
      {open && (
        <div className="space-y-2 border-t border-slate-200 p-3 font-mono text-[11px] dark:border-slate-800">
          {tool.input && (
            <div>
              <div className="mb-1 flex items-center justify-between gap-2 text-slate-500">
                <span>输入参数</span>
                <CopyButton
                  text={tool.input}
                  title="复制输入参数"
                  className="font-sans text-slate-500 hover:bg-slate-200/70 hover:text-slate-800 dark:text-slate-400 dark:hover:bg-slate-800 dark:hover:text-slate-100"
                />
              </div>
              <pre className="max-h-48 overflow-auto rounded-lg bg-white p-2 text-slate-800 ring-1 ring-slate-200 dark:bg-slate-900 dark:text-slate-300 dark:ring-0">
                {tool.input}
              </pre>
            </div>
          )}
          {tool.output && (
            <div>
              <div className="mb-1 flex items-center justify-between gap-2 text-slate-500">
                <span>执行输出</span>
                <CopyButton
                  text={tool.output}
                  title="复制执行输出"
                  className="font-sans text-slate-500 hover:bg-slate-200/70 hover:text-slate-800 dark:text-slate-400 dark:hover:bg-slate-800 dark:hover:text-slate-100"
                />
              </div>
              <pre className="max-h-56 overflow-auto rounded-lg bg-white p-2 text-slate-800 ring-1 ring-slate-200 dark:bg-slate-900 dark:text-slate-300 dark:ring-0">
                {tool.output}
              </pre>
            </div>
          )}
        </div>
      )}
    </div>
  );
};

const ToolCallsGroup: React.FC<{
  toolCalls: ToolCall[];
  isStreaming?: boolean;
}> = ({ toolCalls, isStreaming = false }) => {
  const [open, setOpen] = useState(false);

  if (toolCalls.length === 0) return null;
  if (toolCalls.length <= 2) {
    return (
      <div className="mb-3 space-y-2">
        {toolCalls.map((tc) => (
          <ToolCallCard key={tc.id} tool={tc} />
        ))}
      </div>
    );
  }

  let completedCount = 0;
  let errorCount = 0;
  let runningCount = 0;
  let activeTool: ToolCall | null = null;
  for (const tc of toolCalls) {
    if (tc.status === 'running') {
      runningCount += 1;
      activeTool = tc;
    } else if (tc.status === 'error') {
      errorCount += 1;
    } else {
      completedCount += 1;
    }
  }
  const hasRunning = runningCount > 0 || (isStreaming && completedCount + errorCount < toolCalls.length);
  const activePreview = activeTool ? summarizeToolInput(activeTool.input) : '';

  return (
    <div className="mb-3 overflow-hidden rounded-xl border border-slate-200 bg-slate-50/80 text-xs dark:border-slate-700/80 dark:bg-slate-950/60">
      <button
        type="button"
        onClick={() => setOpen((v) => !v)}
        className="flex w-full items-center gap-2 px-3 py-2 text-left transition hover:bg-slate-100/80 dark:hover:bg-slate-800/60"
      >
        {hasRunning ? (
          <Loader2 className="h-3.5 w-3.5 shrink-0 animate-spin text-amber-500 dark:text-amber-400" />
        ) : errorCount > 0 ? (
          <AlertTriangle className="h-3.5 w-3.5 shrink-0 text-rose-500 dark:text-rose-400" />
        ) : (
          <CheckCircle2 className="h-3.5 w-3.5 shrink-0 text-emerald-500 dark:text-emerald-400" />
        )}
        <span className="min-w-0 truncate font-medium text-slate-800 dark:text-slate-200">
          {hasRunning
            ? `正在执行操作 · 已完成 ${completedCount}/${toolCalls.length} 步`
            : `已完成 ${toolCalls.length} 项操作`}
        </span>
        {errorCount > 0 && (
          <span className="shrink-0 rounded-full bg-rose-100 px-1.5 py-0.5 text-[10px] font-medium text-rose-700 dark:bg-rose-500/20 dark:text-rose-300">
            {errorCount} 项异常
          </span>
        )}
        <span className="ml-auto flex shrink-0 items-center gap-1 text-[11px] text-slate-500 dark:text-slate-400">
          <span>{open ? '收起' : '查看明细'}</span>
          {open ? (
            <ChevronDown className="h-3.5 w-3.5" />
          ) : (
            <ChevronRight className="h-3.5 w-3.5" />
          )}
        </span>
      </button>

      {!open && activeTool && (
        <div className="flex items-center gap-1.5 border-t border-slate-200/70 bg-white/70 px-3 py-1.5 font-mono text-[11px] text-slate-500 dark:border-slate-800/80 dark:bg-slate-900/50 dark:text-slate-400">
          <Wrench className="h-3 w-3 shrink-0 text-amber-500 dark:text-amber-400" />
          <span className="shrink-0 font-medium text-slate-700 dark:text-slate-300">
            {activeTool.name || 'Tool'}
          </span>
          {activePreview && <span className="min-w-0 truncate">{activePreview}</span>}
        </div>
      )}

      {open && (
        <div className="max-h-96 space-y-2 overflow-y-auto border-t border-slate-200/80 p-2.5 dark:border-slate-800">
          {toolCalls.map((tc) => (
            <ToolCallCard key={tc.id} tool={tc} />
          ))}
        </div>
      )}
    </div>
  );
};

const PermissionCard: React.FC<{
  perm: PermissionRequest;
  isNovice: boolean;
  busy: boolean;
  onDecide: (perm: PermissionRequest, optionId?: string, cancelled?: boolean) => void;
}> = ({ perm, isNovice, busy, onDecide }) => {
  const [detailsOpen, setDetailsOpen] = useState(!isNovice);
  const kindLabel = formatPermissionKindLabel(perm.kind);

  return (
    <div className="rounded-2xl border-2 border-amber-300 bg-amber-50/90 p-4 shadow-sm dark:border-amber-500/50 dark:bg-amber-950/30">
      <div className="flex items-start gap-2.5">
        <Shield className="mt-0.5 h-4 w-4 shrink-0 text-amber-600 dark:text-amber-400" />
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-2">
            <span className="text-xs font-semibold text-amber-900 dark:text-amber-200">
              {isNovice ? '需要你的确认' : '请求操作权限确认'}
            </span>
            {kindLabel && (
              <span
                className={`rounded-md bg-amber-200/70 px-1.5 py-0.5 text-[10px] font-medium text-amber-900 dark:bg-amber-500/20 dark:text-amber-300 ${
                  isNovice ? '' : 'font-mono'
                }`}
              >
                {kindLabel}
              </span>
            )}
          </div>
          {isNovice && perm.reason ? (
            <>
              <div className="mt-1.5 flex items-start gap-1.5 rounded-xl border border-amber-300/80 bg-amber-100/80 px-2.5 py-1.5 text-xs font-medium text-amber-900 dark:border-amber-500/35 dark:bg-amber-500/15 dark:text-amber-200">
                <AlertTriangle className="mt-0.5 h-3.5 w-3.5 shrink-0" />
                <span>{perm.reason}</span>
              </div>
              <div className="mt-1.5 text-xs text-slate-700 dark:text-slate-300">
                {perm.title}
              </div>
            </>
          ) : (
            <>
              <div className="mt-1 text-xs font-medium text-slate-900 dark:text-slate-100">
                {perm.title}
              </div>
              {perm.reason && (
                <div className="mt-1.5 flex items-start gap-1.5 rounded-xl border border-amber-300/80 bg-amber-100/80 px-2.5 py-1.5 text-[11px] font-medium text-amber-900 dark:border-amber-500/35 dark:bg-amber-500/15 dark:text-amber-200">
                  <AlertTriangle className="mt-0.5 h-3.5 w-3.5 shrink-0" />
                  <span>安全自动批准已拦截：{perm.reason}</span>
                </div>
              )}
            </>
          )}
          {perm.input && (
            isNovice ? (
              <div className="mt-2">
                <button
                  type="button"
                  onClick={() => setDetailsOpen((v) => !v)}
                  className="inline-flex items-center gap-1 rounded-lg px-1.5 py-0.5 text-[11px] font-medium text-amber-800 transition hover:bg-amber-200/60 dark:text-amber-300 dark:hover:bg-amber-500/20"
                >
                  {detailsOpen ? (
                    <ChevronDown className="h-3 w-3" />
                  ) : (
                    <ChevronRight className="h-3 w-3" />
                  )}
                  <span>{detailsOpen ? '收起详情' : '查看操作详情'}</span>
                </button>
                {detailsOpen && (
                  <pre className="mt-1.5 max-h-40 overflow-auto rounded-xl border border-amber-200/80 bg-white/90 p-2.5 font-mono text-[11px] whitespace-pre-wrap text-slate-800 dark:border-amber-500/20 dark:bg-slate-950/80 dark:text-slate-200">
                    {perm.input}
                  </pre>
                )}
              </div>
            ) : (
              <pre className="mt-2 max-h-40 overflow-auto rounded-xl border border-amber-200/80 bg-white/90 p-2.5 font-mono text-[11px] whitespace-pre-wrap text-slate-800 dark:border-amber-500/20 dark:bg-slate-950/80 dark:text-slate-200">
                {perm.input}
              </pre>
            )
          )}
          <div className="mt-3 flex flex-wrap items-center gap-2">
            {perm.options && perm.options.length > 0 ? (
              perm.options.map((opt) => {
                const isAllowOnce = opt.kind === 'allow_once';
                const isAllowAlways = opt.kind === 'allow_always';
                const isReject =
                  opt.kind === 'reject_once' || opt.kind === 'reject_always';
                const btnClass = isAllowOnce
                  ? 'bg-emerald-600 text-white hover:bg-emerald-500'
                  : isAllowAlways
                    ? 'bg-indigo-600 text-white hover:bg-indigo-500'
                    : isReject
                      ? 'border border-rose-300 bg-white text-rose-700 hover:bg-rose-50 dark:border-rose-500/40 dark:bg-slate-900 dark:text-rose-300 dark:hover:bg-rose-500/10'
                      : 'border border-slate-300 bg-white text-slate-700 hover:bg-slate-100 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-200';
                return (
                  <button
                    key={opt.option_id}
                    type="button"
                    disabled={busy}
                    onClick={() => onDecide(perm, opt.option_id, false)}
                    className={`flex items-center gap-1.5 rounded-xl px-3 py-1.5 text-xs font-medium transition disabled:opacity-50 ${btnClass}`}
                  >
                    {busy && <Loader2 className="h-3 w-3 animate-spin" />}
                    <span>{opt.name || opt.option_id}</span>
                  </button>
                );
              })
            ) : (
              <button
                type="button"
                disabled={busy}
                onClick={() => onDecide(perm, undefined, true)}
                className="rounded-xl border border-rose-300 bg-white px-3 py-1.5 text-xs font-medium text-rose-700 hover:bg-rose-50 disabled:opacity-50 dark:border-rose-500/40 dark:bg-slate-900 dark:text-rose-300"
              >
                取消 / 拒绝
              </button>
            )}
          </div>
        </div>
      </div>
    </div>
  );
};

export const ChatView: React.FC<ChatViewProps> = ({
  session,
  settings,
  agyStatus,
  models,
  usage,
  usageLoading = false,
  isAdmin = true,
  currentUser,
  searchTriggerNonce = 0,
  studyEntryNonce = 0,
  jumpToMessage = null,
  onRefreshModels,
  onRefreshUsage,
  onRefreshStatus,
  onSessionUpdated,
  onCreateSession,
  onRenameSession,
  onArchiveSession,
  onPinSession,
  onForkSession,
  onClearSession,
  notifyEnabled = false,
  onToggleNotify,
  onPendingPermCountChange,
  onStreamingChange,
  onOpenInTerminal,
  onGoToSettings,
  onGoToTerminal,
}) => {
  const [input, setInput] = useState('');
  const [streaming, setStreaming] = useState(false);
  const [reconnecting, setReconnecting] = useState(false);
  const [stopping, setStopping] = useState(false);
  const [draftMsg, setDraftMsg] = useState<ChatMessage | null>(null);
  const [pickerMode, setPickerMode] = useState<'workspace' | 'extra' | null>(null);
  const [scopedPickerOpen, setScopedPickerOpen] = useState(false);
  const [filesDrawerOpen, setFilesDrawerOpen] = useState(false);
  const [openMenu, setOpenMenu] = useState<'plus' | 'model' | 'perm' | 'prompts' | null>(null);
  const [moreMenuOpen, setMoreMenuOpen] = useState(false);
  const [confirmClearInMenu, setConfirmClearInMenu] = useState(false);
  const [highlightedMsgId, setHighlightedMsgId] = useState<string | null>(null);
  const moreMenuRef = useRef<HTMLDivElement | null>(null);
  const highlightTimerRef = useRef<number | null>(null);
  const lastJumpNonceRef = useRef<number>(0);

  // In-chat message search state
  const [searchOpen, setSearchOpen] = useState(false);
  const [searchQuery, setSearchQuery] = useState('');
  const [activeMatchIdx, setActiveMatchIdx] = useState(0);
  const searchInputRef = useRef<HTMLInputElement | null>(null);
  const msgRefs = useRef<Map<string, HTMLDivElement>>(new Map());
  const lastSearchNonceRef = useRef<number>(searchTriggerNonce);

  // Prompt templates library state (expert mode only)
  const [customTemplates, setCustomTemplates] = useState<PromptTemplate[]>(loadCustomPromptTemplates);
  const [addingTpl, setAddingTpl] = useState(false);
  const [newTplTitle, setNewTplTitle] = useState('');
  const [newTplContent, setNewTplContent] = useState('');

  // Streaming elapsed timer state
  const [streamElapsedSec, setStreamElapsedSec] = useState(0);
  const streamStartedAtRef = useRef<number | null>(null);
  const skipAttachmentClearForRef = useRef<string | null>(null);

  // Scoped folder A inline welcome onboarding state
  const [inlineRootName, setInlineRootName] = useState('');
  const [inlineFolders, setInlineFolders] = useState<ScopedFolder[]>([]);
  const [inlineFoldersLoading, setInlineFoldersLoading] = useState(false);
  const [inlineFolderErr, setInlineFolderErr] = useState('');
  const [inlineNewName, setInlineNewName] = useState('');
  const [inlineCreating, setInlineCreating] = useState(false);
  const [pendingFolder, setPendingFolder] = useState<string | null>(null);
  const [pendingNovicePreset, setPendingNovicePreset] = useState<NovicePresetId>('chat');
  const [pendingNoWorkspace, setPendingNoWorkspace] = useState(true);

  // Study mode state
  const [studyDraftActive, setStudyDraftActive] = useState(false);
  const [studyDraftSubMode, setStudyDraftSubMode] = useState<StudyMode>('explore');
  const [editingExamInfo, setEditingExamInfo] = useState(false);
  const [examDateDraft, setExamDateDraft] = useState('');
  const [examScopeDraft, setExamScopeDraft] = useState('');
  const [uploadingTextbook, setUploadingTextbook] = useState(false);
  const studyUploadInputRef = useRef<HTMLInputElement | null>(null);
  const lastStudyNonceRef = useRef<number>(studyEntryNonce);

  // Attachments state
  const [pendingAttachments, setPendingAttachments] = useState<Attachment[]>([]);
  const [uploadingCount, setUploadingCount] = useState(0);
  const [uploadError, setUploadError] = useState<string | null>(null);
  const [dragOver, setDragOver] = useState(false);

  // Slash command palette state
  const [slashManualOpen, setSlashManualOpen] = useState(false);
  const [slashDismissed, setSlashDismissed] = useState(false);
  const [slashIndex, setSlashIndex] = useState(0);

  // Interactive ACP permission approval state
  const [pendingPerms, setPendingPerms] = useState<PermissionRequest[]>([]);
  const [submittingPermId, setSubmittingPermId] = useState<string | null>(null);

  useEffect(() => {
    onPendingPermCountChange?.(pendingPerms.length);
  }, [pendingPerms.length, onPendingPermCountChange]);

  useEffect(() => {
    return () => {
      onPendingPermCountChange?.(0);
    };
  }, [onPendingPermCountChange]);

  useEffect(() => {
    onStreamingChange?.(streaming);
  }, [streaming, onStreamingChange]);

  useEffect(() => {
    return () => {
      onStreamingChange?.(false);
    };
  }, [onStreamingChange]);

  // Scroll & lightbox UI state
  const [showScrollBottom, setShowScrollBottom] = useState(false);
  const [lightboxImg, setLightboxImg] = useState<{ url: string; name: string } | null>(null);

  // Header inline session rename state
  const [editingHeaderTitle, setEditingHeaderTitle] = useState(false);
  const [headerTitleDraft, setHeaderTitleDraft] = useState('');
  const headerInputRef = useRef<HTMLInputElement | null>(null);
  const headerRenameCommittedRef = useRef(false);

  const abortRef = useRef<AbortController | null>(null);
  const streamTokenRef = useRef(0);
  const attachedRunRef = useRef<{ sessionId: string; runId?: string } | null>(null);
  const userStoppedRef = useRef(false);
  const reconnectingRef = useRef(false);
  const wakeReconnectRef = useRef<(() => void) | null>(null);
  const stopTimerRef = useRef<number | null>(null);
  const scrollContainerRef = useRef<HTMLDivElement | null>(null);
  const isNearBottomRef = useRef(true);
  const bottomRef = useRef<HTMLDivElement | null>(null);
  const textareaRef = useRef<HTMLTextAreaElement | null>(null);
  const fileInputRef = useRef<HTMLInputElement | null>(null);
  const composerAreaRef = useRef<HTMLDivElement | null>(null);
  const slashPopoverRef = useRef<HTMLDivElement | null>(null);

  const setReconnectingState = (val: boolean) => {
    reconnectingRef.current = val;
    setReconnecting(val);
  };

  const clearStopTimer = () => {
    if (stopTimerRef.current !== null) {
      window.clearTimeout(stopTimerRef.current);
      stopTimerRef.current = null;
    }
  };

  const hydrateFromSnapshot = (snap: ChatRunSnapshot, target: ChatMessage) => {
    target.content = snap.content || '';
    target.thinking = snap.thinking || '';
    target.tool_calls = snap.tool_calls ? snap.tool_calls.map((t) => ({ ...t })) : [];
    target.usage = snap.usage ? { ...snap.usage } : undefined;
    target.error = snap.error || undefined;
    setDraftMsg({ ...target });
    setPendingPerms(
      snap.pending_permissions
        ? snap.pending_permissions.map((p) => ({
            ...p,
            options: p.options ? p.options.map((o) => ({ ...o })) : [],
          }))
        : []
    );
  };

  const applySSEEvent = (ev: ChatSSEEvent, target: ChatMessage) => {
    if (ev.type === 'snapshot' && ev.snapshot) {
      hydrateFromSnapshot(ev.snapshot, target);
      return;
    }
    if (ev.type === 'thinking' && ev.delta) {
      target.thinking = (target.thinking || '') + ev.delta;
      setDraftMsg({ ...target });
    } else if (ev.type === 'text' && ev.delta) {
      target.content += ev.delta;
      setDraftMsg({ ...target });
    } else if ((ev.type === 'tool_call' || ev.type === 'tool_result') && ev.tool_call) {
      const list = [...(target.tool_calls || [])];
      const idx = list.findIndex((t) => t.id === ev.tool_call!.id);
      if (idx >= 0) {
        list[idx] = { ...list[idx], ...ev.tool_call };
      } else {
        list.push(ev.tool_call);
      }
      target.tool_calls = list;
      setDraftMsg({ ...target });
    } else if (ev.type === 'permission_request' && ev.permission_request) {
      const req = ev.permission_request;
      setPendingPerms((prev) =>
        prev.some((p) => p.request_id === req.request_id) ? prev : [...prev, req]
      );
    } else if (ev.type === 'permission_resolved' && ev.permission_request) {
      const rid = ev.permission_request.request_id;
      setPendingPerms((prev) => prev.filter((p) => p.request_id !== rid));
    } else if (ev.type === 'usage' && ev.usage) {
      target.usage = ev.usage;
      setDraftMsg({ ...target });
    } else if (ev.type === 'error' && ev.error) {
      target.error = ev.error;
      setDraftMsg({ ...target });
    }
  };

  const waitForReconnect = (delayMs: number, signal: AbortSignal): Promise<void> => {
    return new Promise((resolve, reject) => {
      if (signal.aborted) {
        reject(new DOMException('Aborted', 'AbortError'));
        return;
      }

      let timer: number | null = null;
      let settled = false;

      const cleanup = () => {
        if (timer !== null) {
          window.clearTimeout(timer);
          timer = null;
        }
        document.removeEventListener('visibilitychange', onVisible);
        window.removeEventListener('online', onWake);
        signal.removeEventListener('abort', onAbort);
        if (wakeReconnectRef.current === onWake) {
          wakeReconnectRef.current = null;
        }
      };

      const finish = () => {
        if (settled) return;
        settled = true;
        cleanup();
        resolve();
      };

      const onAbort = () => {
        if (settled) return;
        settled = true;
        cleanup();
        reject(new DOMException('Aborted', 'AbortError'));
      };

      const onWake = () => finish();

      const onVisible = () => {
        if (document.visibilityState === 'visible') {
          finish();
        }
      };

      wakeReconnectRef.current = onWake;
      signal.addEventListener('abort', onAbort, { once: true });
      document.addEventListener('visibilitychange', onVisible);
      window.addEventListener('online', onWake);

      // Pause backoff timer while the mobile WebView or tab is hidden so
      // backgrounding does not exhaust reconnect attempts.
      if (document.visibilityState !== 'hidden') {
        timer = window.setTimeout(finish, delayMs);
      }
    });
  };

  const finalizeStream = async (sessionId: string, token: number) => {
    clearStopTimer();
    if (streamTokenRef.current !== token) return;
    abortRef.current = null;
    attachedRunRef.current = null;
    userStoppedRef.current = false;
    setReconnectingState(false);
    setStopping(false);
    setStreaming(false);
    setDraftMsg(null);
    setPendingPerms([]);
    setSubmittingPermId(null);
    try {
      const fresh = await api.getSession(sessionId);
      if (streamTokenRef.current === token) {
        onSessionUpdated(fresh);
      }
    } catch {
      // ignore
    }
    if (streamTokenRef.current === token) {
      onRefreshStatus();
      onRefreshUsage?.();
    }
  };

  const runReconnectLoop = async (
    sessionId: string,
    token: number,
    liveAssistant: ChatMessage,
    controller: AbortController,
    initialConnect = false
  ) => {
    const backoffMs = [800, 1500, 3000, 5000];
    const maxConsecutiveErrors = 60;
    let attempt = 0;
    let lastProgressSeq = -1;
    let firstAttempt = initialConnect;

    while (!controller.signal.aborted && streamTokenRef.current === token) {
      if (!firstAttempt) {
        setReconnectingState(true);
        const delay = backoffMs[Math.min(attempt, backoffMs.length - 1)];
        try {
          await waitForReconnect(delay, controller.signal);
        } catch {
          return;
        }
        if (controller.signal.aborted || streamTokenRef.current !== token) {
          return;
        }
      }
      firstAttempt = false;

      let receivedDone = false;
      try {
        await subscribeSessionStream(
          sessionId,
          (ev) => {
            if (streamTokenRef.current !== token) return;
            const evSeq = typeof ev.seq === 'number' ? ev.seq : -1;
            const isProgress =
              ev.type !== 'snapshot' ||
              (evSeq >= 0 && lastProgressSeq >= 0 && evSeq > lastProgressSeq);
            if (isProgress) {
              attempt = 0;
            }
            if (evSeq > lastProgressSeq) {
              lastProgressSeq = evSeq;
            }
            if (reconnectingRef.current) {
              setReconnectingState(false);
            }
            if (ev.type === 'snapshot' && ev.run_id) {
              attachedRunRef.current = { sessionId, runId: ev.run_id };
            }
            if (ev.type === 'done') {
              receivedDone = true;
            }
            applySSEEvent(ev, liveAssistant);
          },
          controller.signal
        );
        if (receivedDone) {
          return;
        }
        // Stream reached EOF without a terminal done event; reconnect.
        attempt += 1;
        if (attempt >= maxConsecutiveErrors) {
          setUploadError('流式连接持续异常中断，请刷新页面查看最新结果');
          return;
        }
      } catch (err) {
        if (
          (err as Error).name === 'AbortError' ||
          controller.signal.aborted ||
          streamTokenRef.current !== token
        ) {
          return;
        }
        if (err instanceof HTTPError && (err.status === 401 || err.status === 403 || err.status === 404)) {
          setUploadError(err.message);
          return;
        }
        attempt += 1;
        if (attempt >= maxConsecutiveErrors) {
          setUploadError(err instanceof Error ? err.message : '流式连接已断开，请刷新页面查看最新结果');
          return;
        }
      }
    }
  };

  useEffect(() => {
    if (!openMenu) return;
    const handlePointerDown = (e: MouseEvent | TouchEvent) => {
      if (composerAreaRef.current && !composerAreaRef.current.contains(e.target as Node)) {
        setOpenMenu(null);
      }
    };
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setOpenMenu(null);
      }
    };
    document.addEventListener('mousedown', handlePointerDown);
    document.addEventListener('touchstart', handlePointerDown);
    document.addEventListener('keydown', handleKeyDown);
    return () => {
      document.removeEventListener('mousedown', handlePointerDown);
      document.removeEventListener('touchstart', handlePointerDown);
      document.removeEventListener('keydown', handleKeyDown);
    };
  }, [openMenu]);

  // Auto-grow textarea height between 44px and 160px
  useEffect(() => {
    const el = textareaRef.current;
    if (!el) return;
    el.style.height = 'auto';
    const nextHeight = Math.min(Math.max(el.scrollHeight, 44), 160);
    el.style.height = `${nextHeight}px`;
    el.style.overflowY = el.scrollHeight > 160 ? 'auto' : 'hidden';
  }, [input]);

  // Close image lightbox on Escape
  useEffect(() => {
    if (!lightboxImg) return;
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setLightboxImg(null);
      }
    };
    document.addEventListener('keydown', handleKeyDown);
    return () => document.removeEventListener('keydown', handleKeyDown);
  }, [lightboxImg]);

  useEffect(() => {
    if (editingHeaderTitle && headerInputRef.current) {
      headerInputRef.current.focus();
      headerInputRef.current.select();
    }
  }, [editingHeaderTitle]);

  const startHeaderRename = () => {
    if (!session || !onRenameSession) return;
    headerRenameCommittedRef.current = false;
    setHeaderTitleDraft(session.title || '');
    setEditingHeaderTitle(true);
  };

  const cancelHeaderRename = () => {
    headerRenameCommittedRef.current = true;
    setEditingHeaderTitle(false);
    setHeaderTitleDraft('');
  };

  const commitHeaderRename = async () => {
    if (headerRenameCommittedRef.current) return;
    headerRenameCommittedRef.current = true;
    setEditingHeaderTitle(false);
    if (!session || !onRenameSession) return;
    const trimmed = headerTitleDraft.trim();
    const prev = (session.title || '').trim();
    setHeaderTitleDraft('');
    if (!trimmed || trimmed === prev) return;
    await onRenameSession(session.id, trimmed);
  };

  const handleMessagesScroll = () => {
    const el = scrollContainerRef.current;
    if (!el) return;
    const dist = el.scrollHeight - el.scrollTop - el.clientHeight;
    isNearBottomRef.current = dist < 120;
    setShowScrollBottom(dist >= 160);
  };

  const scrollToBottom = (behavior: ScrollBehavior = 'smooth') => {
    isNearBottomRef.current = true;
    setShowScrollBottom(false);
    bottomRef.current?.scrollIntoView({ behavior });
  };

  useEffect(() => {
    if (!isNearBottomRef.current) return;
    bottomRef.current?.scrollIntoView({ behavior: streaming ? 'auto' : 'smooth' });
  }, [
    session?.messages.length,
    draftMsg?.content,
    draftMsg?.thinking,
    draftMsg?.tool_calls?.length,
    pendingPerms.length,
    streaming,
  ]);

  // Clear session-scoped UI state & detach any previous SSE listener (never cancels backend run)
  useEffect(() => {
    const ownedByCurrent =
      session?.id && attachedRunRef.current && attachedRunRef.current.sessionId === session.id;
    if (!ownedByCurrent) {
      streamTokenRef.current += 1;
      clearStopTimer();
      abortRef.current?.abort();
      abortRef.current = null;
      attachedRunRef.current = null;
      userStoppedRef.current = false;
      setReconnectingState(false);
      setStopping(false);
      setStreaming(false);
      setDraftMsg(null);
      setPendingPerms([]);
      setSubmittingPermId(null);
    }
    if (session?.id && skipAttachmentClearForRef.current === session.id) {
      skipAttachmentClearForRef.current = null;
    } else {
      setPendingAttachments([]);
      setUploadError(null);
    }
    setOpenMenu(null);
    setLightboxImg(null);
    setEditingHeaderTitle(false);
    setHeaderTitleDraft('');
    setScopedPickerOpen(false);
    setPendingFolder(null);
    setSearchOpen(false);
    setSearchQuery('');
    setActiveMatchIdx(0);
    if (!session?.id) {
      setPendingNovicePreset('chat');
      setPendingNoWorkspace(true);
      setFilesDrawerOpen(false);
    } else if (session.no_workspace) {
      setFilesDrawerOpen(false);
    }
    if (session?.id && !session.study_mode) {
      setStudyDraftActive(false);
    }
    setEditingExamInfo(false);
    setExamDateDraft(session?.study_exam_date || '');
    setExamScopeDraft(session?.study_exam_scope || '');
    isNearBottomRef.current = true;
    setShowScrollBottom(false);
    requestAnimationFrame(() => {
      bottomRef.current?.scrollIntoView({ behavior: 'auto' });
    });
  }, [session?.id]);

  // Auto-attach to an in-flight background run after page refresh or session switch.
  useEffect(() => {
    const activeRun = session?.active_run;
    if (!session?.id || !activeRun || activeRun.status !== 'running') {
      return;
    }
    if (
      attachedRunRef.current &&
      attachedRunRef.current.sessionId === session.id &&
      (attachedRunRef.current.runId === activeRun.run_id || !attachedRunRef.current.runId)
    ) {
      return;
    }
    if (abortRef.current && attachedRunRef.current?.sessionId === session.id) {
      return;
    }

    const token = streamTokenRef.current;
    const controller = new AbortController();
    abortRef.current = controller;
    attachedRunRef.current = { sessionId: session.id, runId: activeRun.run_id };
    userStoppedRef.current = false;
    setStopping(false);
    setReconnectingState(false);
    const parsedStart = Date.parse(activeRun.started_at || '');
    streamStartedAtRef.current = Number.isNaN(parsedStart) ? Date.now() : parsedStart;
    setStreamElapsedSec(
      Math.max(0, Math.floor((Date.now() - streamStartedAtRef.current) / 1000))
    );
    setStreaming(true);

    const liveAssistant: ChatMessage = {
      id: `stream-${activeRun.run_id}`,
      role: 'assistant',
      content: '',
      thinking: '',
      tool_calls: [],
      created_at: activeRun.started_at || new Date().toISOString(),
    };
    hydrateFromSnapshot(activeRun, liveAssistant);

    void (async () => {
      try {
        await runReconnectLoop(session.id, token, liveAssistant, controller, true);
      } finally {
        if (streamTokenRef.current === token && !controller.signal.aborted) {
          await finalizeStream(session.id, token);
        }
      }
    })();
  }, [session?.id, session?.active_run?.run_id, session?.active_run?.status]);

  useEffect(() => {
    if (!streaming) {
      streamStartedAtRef.current = null;
      setStreamElapsedSec(0);
      return;
    }
    if (streamStartedAtRef.current === null) {
      const parsed = session?.active_run?.started_at
        ? Date.parse(session.active_run.started_at)
        : NaN;
      streamStartedAtRef.current = Number.isNaN(parsed) ? Date.now() : parsed;
    }
    const update = () => {
      if (streamStartedAtRef.current === null) return;
      setStreamElapsedSec(
        Math.max(0, Math.floor((Date.now() - streamStartedAtRef.current) / 1000))
      );
    };
    update();
    const timer = window.setInterval(update, 1000);
    return () => window.clearInterval(timer);
  }, [streaming, session?.active_run?.started_at]);

  // Detach SSE listener on unmount without cancelling background tasks.
  useEffect(() => {
    return () => {
      streamTokenRef.current += 1;
      clearStopTimer();
      abortRef.current?.abort();
      abortRef.current = null;
      attachedRunRef.current = null;
    };
  }, []);

  const handlePermissionDecision = async (
    req: PermissionRequest,
    optionId?: string,
    cancelled = false
  ) => {
    if (submittingPermId === req.request_id) return;
    setSubmittingPermId(req.request_id);
    try {
      await api.respondPermission(req.session_id, {
        request_id: req.request_id,
        option_id: optionId,
        cancelled,
      });
      setPendingPerms((prev) => prev.filter((p) => p.request_id !== req.request_id));
    } catch {
      // Remove stale prompt if already expired
      setPendingPerms((prev) => prev.filter((p) => p.request_id !== req.request_id));
    } finally {
      setSubmittingPermId(null);
    }
  };

  const [fileToast, setFileToast] = useState<{ ok: boolean; text: string } | null>(null);
  const fileToastTimerRef = useRef<number | null>(null);

  const showFileToast = (ok: boolean, text: string) => {
    setFileToast({ ok, text });
    if (fileToastTimerRef.current) {
      window.clearTimeout(fileToastTimerRef.current);
    }
    fileToastTimerRef.current = window.setTimeout(() => {
      setFileToast(null);
      fileToastTimerRef.current = null;
    }, 3500);
  };

  useEffect(() => {
    return () => {
      if (fileToastTimerRef.current) {
        window.clearTimeout(fileToastTimerRef.current);
      }
    };
  }, []);

  const handleOpenLocalFile = async (path: string, isDir: boolean) => {
    const res = await openPathInFnOS(path, { isDir });
    showFileToast(res.ok, res.message);
  };

  const markdownComponents = useMemo(
    () => ({
      pre: ({ children }: React.ComponentPropsWithoutRef<'pre'>) => (
        <CodeBlock>{children}</CodeBlock>
      ),
      table: ({ children, ...props }: React.ComponentPropsWithoutRef<'table'>) => (
        <div className="my-3 overflow-x-auto rounded-lg border border-slate-200 dark:border-slate-700/80">
          <table className="!my-0" {...props}>
            {children}
          </table>
        </div>
      ),
      img: ({ src, alt, ...props }: React.ComponentPropsWithoutRef<'img'>) => {
        const imgSrc = typeof src === 'string' ? src : '';
        if (!imgSrc) return null;
        return (
          <img
            src={imgSrc}
            alt={alt || '图片'}
            onClick={() => setLightboxImg({ url: imgSrc, name: alt || '图片' })}
            title="点击放大预览"
            className="my-2.5 max-h-80 max-w-full cursor-zoom-in rounded-xl border border-slate-200 object-contain shadow-2xs transition hover:opacity-95 dark:border-slate-700/80"
            {...props}
          />
        );
      },
      a: ({
        href,
        children,
        ...props
      }: React.AnchorHTMLAttributes<HTMLAnchorElement> & { children?: React.ReactNode }) => {
        const local = extractLocalFilePath(href);
        if (local) {
          return (
            <button
              type="button"
              onClick={(e) => {
                e.preventDefault();
                e.stopPropagation();
                void handleOpenLocalFile(local.path, local.isDir);
              }}
              title={`点击用飞牛系统打开：${local.path}${local.lineRange ? ` (${local.lineRange})` : ''}`}
              className="mx-0.5 inline-flex max-w-full cursor-pointer items-center gap-1 rounded-md border border-indigo-200 bg-indigo-50/80 px-1.5 py-0.5 align-baseline font-mono text-[0.85em] text-indigo-700 transition hover:border-indigo-400 hover:bg-indigo-100 dark:border-indigo-500/30 dark:bg-indigo-500/15 dark:text-indigo-300 dark:hover:border-indigo-400/60 dark:hover:bg-indigo-500/25"
            >
              {local.isDir ? (
                <FolderOpen className="h-3 w-3 shrink-0 text-amber-500 dark:text-amber-400" />
              ) : (
                <FileText className="h-3 w-3 shrink-0 text-indigo-500 dark:text-indigo-400" />
              )}
              <span className="truncate">{children}</span>
            </button>
          );
        }
        return (
          <a href={href} target="_blank" rel="noopener noreferrer" {...props}>
            {children}
          </a>
        );
      },
    }),
    []
  );

  const isNovice = settings?.user_mode === 'novice';

  // Determine whether slash command popover should be shown (disabled in novice mode)
  const slashQuery = useMemo(() => {
    if (isNovice) return null;
    if (/^\/\S*$/.test(input)) {
      return input.toLowerCase();
    }
    return null;
  }, [input, isNovice]);

  const slashOpen = !isNovice && (slashManualOpen || (slashQuery !== null && !slashDismissed));

  useEffect(() => {
    if (!slashOpen) return;
    const handlePointerDown = (e: MouseEvent | TouchEvent) => {
      const target = e.target as Node;
      if (slashPopoverRef.current && !slashPopoverRef.current.contains(target)) {
        setSlashManualOpen(false);
        setSlashDismissed(true);
      }
    };
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setSlashManualOpen(false);
        setSlashDismissed(true);
      }
    };
    document.addEventListener('mousedown', handlePointerDown);
    document.addEventListener('touchstart', handlePointerDown);
    document.addEventListener('keydown', handleKeyDown);
    return () => {
      document.removeEventListener('mousedown', handlePointerDown);
      document.removeEventListener('touchstart', handlePointerDown);
      document.removeEventListener('keydown', handleKeyDown);
    };
  }, [slashOpen]);

  const filteredCommands = useMemo(() => {
    const q = slashQuery ?? '/';
    if (q === '/') return SLASH_COMMANDS;
    return SLASH_COMMANDS.filter(
      (c) => c.cmd.toLowerCase().includes(q) || c.desc.toLowerCase().includes(q.slice(1))
    );
  }, [slashQuery]);

  useEffect(() => {
    setSlashIndex(0);
  }, [slashQuery, slashManualOpen]);

  const applySlashCommand = (cmd: string) => {
    setInput(`${cmd} `);
    setSlashManualOpen(false);
    setSlashDismissed(false);
    requestAnimationFrame(() => {
      textareaRef.current?.focus();
    });
  };

  useEffect(() => {
    if (studyEntryNonce === lastStudyNonceRef.current) return;
    lastStudyNonceRef.current = studyEntryNonce;
    setStudyDraftActive(true);
    setStudyDraftSubMode('explore');
    setPendingNoWorkspace(false);
  }, [studyEntryNonce]);

  const updateMeta = async (patch: {
    workspace?: string;
    workspace_folder?: string;
    no_workspace?: boolean;
    extra_dirs?: string[];
    model?: string;
    effort?: string;
    permission_mode?: string;
    study_mode?: StudyMode | '';
    study_course?: string;
    study_exam_date?: string;
    study_exam_scope?: string;
  }) => {
    let target = session;
    if (!target) {
      const wantNoWS =
        patch.no_workspace !== undefined
          ? patch.no_workspace
          : patch.workspace_folder !== undefined || patch.workspace !== undefined
            ? false
            : isNovice && pendingNoWorkspace;
      target = await onCreateSession({
        ...(patch.workspace_folder !== undefined
          ? { workspaceFolder: patch.workspace_folder }
          : {}),
        ...(isNovice ? { novicePreset: pendingNovicePreset } : {}),
        noWorkspace: wantNoWS,
      });
      if (!target) return;
      const rest = { ...patch };
      if (patch.workspace_folder !== undefined) {
        delete rest.workspace_folder;
      }
      if (wantNoWS && patch.no_workspace) {
        delete rest.no_workspace;
      }
      if (Object.keys(rest).length === 0) return;
      patch = rest;
    }
    try {
      const updated = await api.updateSession(target.id, patch);
      onSessionUpdated(updated);
    } catch {
      // ignore
    }
  };

  const handleUploadFiles = async (fileList: FileList | File[]) => {
    const files = Array.from(fileList);
    if (files.length === 0) return;

    setUploadError(null);
    let active = session;
    if (!active) {
      skipAttachmentClearForRef.current = null;
      const wantNoWS = isNovice && pendingNoWorkspace;
      active = await onCreateSession({
        ...(isScoped && !wantNoWS ? { workspaceFolder: pendingFolder ?? '' } : {}),
        ...(isNovice ? { novicePreset: pendingNovicePreset } : {}),
        noWorkspace: wantNoWS,
      });
      if (!active) {
        setUploadError('无法创建会话以保存附件');
        return;
      }
      skipAttachmentClearForRef.current = active.id;
    }

    setUploadingCount((c) => c + files.length);
    for (const file of files) {
      try {
        const uploaded = await api.uploadFile(file, active.id);
        setPendingAttachments((prev) => [...prev, uploaded]);
      } catch (err) {
        setUploadError(err instanceof Error ? err.message : `上传 ${file.name} 失败`);
      } finally {
        setUploadingCount((c) => Math.max(0, c - 1));
      }
    }
  };

  const handleRemoveAttachment = (id: string) => {
    setPendingAttachments((prev) => prev.filter((a) => a.id !== id));
  };

  const handlePaste = (e: React.ClipboardEvent<HTMLTextAreaElement>) => {
    const items = e.clipboardData?.files;
    if (items && items.length > 0) {
      e.preventDefault();
      handleUploadFiles(items);
    }
  };

  const handleDrop = (e: React.DragEvent<HTMLDivElement>) => {
    e.preventDefault();
    setDragOver(false);
    if (e.dataTransfer?.files && e.dataTransfer.files.length > 0) {
      handleUploadFiles(e.dataTransfer.files);
    }
  };

  const handleSend = async (
    overridePrompt?: string,
    overrideAttachments?: Attachment[]
  ) => {
    const prompt = (overridePrompt ?? input).trim();
    const attachmentsToSend =
      overrideAttachments !== undefined
        ? overrideAttachments
        : overridePrompt !== undefined
          ? []
          : pendingAttachments;
    if ((!prompt && attachmentsToSend.length === 0) || streaming || uploadingCount > 0) return;

    let active = session;
    if (!active) {
      const wantNoWS = isNovice && pendingNoWorkspace;
      active = await onCreateSession({
        ...(isScoped && !wantNoWS ? { workspaceFolder: pendingFolder ?? '' } : {}),
        ...(isNovice ? { novicePreset: pendingNovicePreset } : {}),
        noWorkspace: wantNoWS,
      });
      if (!active) return;
    }

    const prevInput = overridePrompt === undefined ? input : null;
    const prevAttachments =
      overridePrompt === undefined && overrideAttachments === undefined
        ? pendingAttachments
        : null;

    setInput('');
    setSlashManualOpen(false);
    setOpenMenu(null);
    if (overridePrompt === undefined && overrideAttachments === undefined) {
      setPendingAttachments([]);
      setUploadError(null);
    }
    isNearBottomRef.current = true;
    setShowScrollBottom(false);
    const token = ++streamTokenRef.current;
    const controller = new AbortController();
    abortRef.current = controller;
    attachedRunRef.current = { sessionId: active.id };
    userStoppedRef.current = false;
    clearStopTimer();
    setReconnectingState(false);
    setStopping(false);
    streamStartedAtRef.current = Date.now();
    setStreamElapsedSec(0);
    setStreaming(true);

    const optimisticUser: ChatMessage = {
      id: `local-${Date.now()}`,
      role: 'user',
      content: prompt,
      attachments: attachmentsToSend.length > 0 ? attachmentsToSend : undefined,
      created_at: new Date().toISOString(),
    };
    const updatedLocal: ChatSession = {
      ...active,
      messages: [...active.messages, optimisticUser],
    };
    onSessionUpdated(updatedLocal);

    const liveAssistant: ChatMessage = {
      id: `stream-${Date.now()}`,
      role: 'assistant',
      content: '',
      thinking: '',
      tool_calls: [],
      created_at: new Date().toISOString(),
    };
    setDraftMsg({ ...liveAssistant });

    let receivedDone = false;
    let receivedAnyEvent = false;
    let shouldFinalize = true;

    const sendModel = isNovice
      ? active.model || novicePresets[pendingNovicePreset].model
      : active.model;
    const sendEffort = isNovice
      ? active.model
        ? active.effort
        : novicePresets[pendingNovicePreset].effort
      : active.effort;
    const sendPermMode = isNovice
      ? settings?.auto_approve
        ? 'auto-safe'
        : 'default'
      : active.permission_mode;

    try {
      await streamSessionChat(
        active.id,
        {
          prompt,
          ...(isScoped || active.no_workspace
            ? {}
            : {
                workspace: active.workspace,
                extra_dirs: active.extra_dirs,
              }),
          model: sendModel,
          effort: sendEffort,
          permission_mode: sendPermMode,
          attachments: attachmentsToSend.length > 0 ? attachmentsToSend : undefined,
        },
        (ev) => {
          if (streamTokenRef.current !== token) return;
          receivedAnyEvent = true;
          if (ev.type === 'snapshot' && ev.run_id) {
            attachedRunRef.current = { sessionId: active.id, runId: ev.run_id };
          }
          if (ev.type === 'done') {
            receivedDone = true;
          }
          applySSEEvent(ev, liveAssistant);
        },
        controller.signal
      );

      // Stream ended cleanly without a terminal done event (e.g. FN Connect timeout).
      if (!receivedDone && !userStoppedRef.current && streamTokenRef.current === token && !controller.signal.aborted) {
        await runReconnectLoop(active.id, token, liveAssistant, controller, false);
      }
    } catch (err) {
      if ((err as Error).name === 'AbortError' || controller.signal.aborted || streamTokenRef.current !== token) {
        shouldFinalize = false;
        return;
      }
      if (err instanceof HTTPError) {
        if (err.status === 409) {
          // Another tab/device already has an active run; finalizing fetches active_run so we auto-attach.
          return;
        }
        if (prevInput !== null) setInput(prevInput);
        if (prevAttachments !== null) setPendingAttachments(prevAttachments);
        onSessionUpdated(active);
        setUploadError(err.message);
        return;
      }

      if (!userStoppedRef.current) {
        if (!receivedAnyEvent) {
          try {
            const fresh = await api.getSession(active.id);
            if (streamTokenRef.current !== token) {
              shouldFinalize = false;
              return;
            }
            if (fresh.active_run?.status === 'running') {
              hydrateFromSnapshot(fresh.active_run, liveAssistant);
              attachedRunRef.current = { sessionId: active.id, runId: fresh.active_run.run_id };
              await runReconnectLoop(active.id, token, liveAssistant, controller, false);
              return;
            }
            if (fresh.messages.length >= updatedLocal.messages.length + 1) {
              return;
            }
          } catch {
            // Fall through to show original network error
          }
          if (prevInput !== null) setInput(prevInput);
          if (prevAttachments !== null) setPendingAttachments(prevAttachments);
          onSessionUpdated(active);
          setUploadError(err instanceof Error ? err.message : '请求失败，请检查网络连接');
          return;
        }
        await runReconnectLoop(active.id, token, liveAssistant, controller, false);
      }
    } finally {
      if (shouldFinalize && streamTokenRef.current === token) {
        await finalizeStream(active.id, token);
      }
    }
  };

  const handleStop = async () => {
    if (!session?.id || stopping) return;
    const sessionId = session.id;
    const token = streamTokenRef.current;
    userStoppedRef.current = true;
    setStopping(true);
    clearStopTimer();

    try {
      const res = await api.cancelSession(sessionId);
      if (streamTokenRef.current !== token) return;
      if (reconnectingRef.current || !res.cancelled) {
        abortRef.current?.abort();
        await finalizeStream(sessionId, token);
        return;
      }
      // Give the live SSE stream a short window to receive final done; otherwise force refresh.
      stopTimerRef.current = window.setTimeout(() => {
        if (streamTokenRef.current === token) {
          abortRef.current?.abort();
          void finalizeStream(sessionId, token);
        }
      }, 2500);
    } catch {
      if (streamTokenRef.current === token) {
        setStopping(false);
        userStoppedRef.current = false;
      }
    }
  };

  const isScoped = Boolean(settings?.workspace_scoped);
  const activeStudyMode: StudyMode | null =
    session?.study_mode || (studyDraftActive ? studyDraftSubMode : null);
  const isStudyMode = activeStudyMode !== null;
  const isNoWorkspace = isStudyMode
    ? false
    : session
      ? Boolean(session.no_workspace)
      : isNovice && pendingNoWorkspace;
  const hasWorkspace = !isNoWorkspace;
  const workspace = session?.workspace || settings?.default_workspace || '/vol1';
  const effectiveRootName =
    inlineRootName || settings?.workspace_root_name || '我的工作区';
  const workspaceLabel =
    session?.workspace_label ||
    (pendingFolder
      ? `${effectiveRootName} / ${pendingFolder}`
      : effectiveRootName);
  const friendlyWorkspaceName = useMemo(() => {
    if (isNoWorkspace) return '纯对话（无工作区）';
    if (isScoped) return workspaceLabel;
    const parts = workspace.split('/').filter(Boolean);
    return parts[parts.length - 1] || workspace;
  }, [isNoWorkspace, isScoped, workspaceLabel, workspace]);
  const extraDirs = session?.extra_dirs || [];
  const model = session?.model ?? settings?.default_model ?? '';
  const effort = session?.effort ?? settings?.default_effort ?? '';
  const permMode =
    session?.permission_mode ||
    (settings?.auto_approve ? 'auto-safe' : settings?.default_permission_mode) ||
    'default';
  const idleMinutes = settings?.persistent_idle_minutes ?? 10;
  const isWarm = Boolean(session?.id && agyStatus?.warm_sessions?.includes(session.id));

  const messages = session?.messages || [];
  const displayedMessages = useMemo(
    () => [...messages, ...(draftMsg ? [draftMsg] : [])],
    [messages, draftMsg]
  );

  const hasMultipleDays = useMemo(() => {
    const keys = new Set<string>();
    for (const m of displayedMessages) {
      const k = getDayKey(m.created_at);
      if (k) {
        keys.add(k);
        if (keys.size > 1) return true;
      }
    }
    return false;
  }, [displayedMessages]);

  const searchMatches = useMemo(() => {
    if (!searchOpen) return [] as string[];
    const q = searchQuery.trim().toLowerCase();
    if (!q) return [] as string[];
    const ids: string[] = [];
    for (const m of displayedMessages) {
      const inContent = Boolean(m.content && m.content.toLowerCase().includes(q));
      if (isNovice) {
        const inAttachments = Boolean(
          m.attachments && m.attachments.some((a) => (a.name || '').toLowerCase().includes(q))
        );
        if (inContent || inAttachments) {
          ids.push(m.id);
        }
        continue;
      }
      const inThinking = Boolean(m.thinking && m.thinking.toLowerCase().includes(q));
      const inTools = Boolean(
        m.tool_calls && m.tool_calls.some((tc) => (tc.name || '').toLowerCase().includes(q))
      );
      if (inContent || inThinking || inTools) {
        ids.push(m.id);
      }
    }
    return ids;
  }, [searchOpen, searchQuery, displayedMessages, isNovice]);

  const searchMatchSet = useMemo(() => new Set(searchMatches), [searchMatches]);
  const activeSearchMatchId =
    searchOpen && searchMatches.length > 0
      ? searchMatches[Math.min(activeMatchIdx, searchMatches.length - 1)]
      : null;

  useEffect(() => {
    if (searchTriggerNonce === lastSearchNonceRef.current) return;
    lastSearchNonceRef.current = searchTriggerNonce;
    if (displayedMessages.length === 0) return;
    setSearchOpen(true);
    requestAnimationFrame(() => {
      searchInputRef.current?.focus();
      searchInputRef.current?.select();
    });
  }, [searchTriggerNonce, displayedMessages.length]);

  useEffect(() => {
    if (activeMatchIdx >= searchMatches.length && searchMatches.length > 0) {
      setActiveMatchIdx(0);
    }
  }, [searchMatches.length, activeMatchIdx]);

  useEffect(() => {
    if (!activeSearchMatchId) return;
    const el = msgRefs.current.get(activeSearchMatchId);
    el?.scrollIntoView({ behavior: 'smooth', block: 'center' });
  }, [activeSearchMatchId]);

  useEffect(() => {
    if (!searchOpen) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setSearchOpen(false);
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [searchOpen]);

  const handleOpenSearch = () => {
    setSearchOpen(true);
    requestAnimationFrame(() => {
      searchInputRef.current?.focus();
      searchInputRef.current?.select();
    });
  };

  const handleStepMatch = (delta: number) => {
    if (searchMatches.length === 0) return;
    setActiveMatchIdx((cur) => (cur + delta + searchMatches.length) % searchMatches.length);
  };

  const handleInsertTemplate = (content: string) => {
    setInput((prev) => (prev.trim() ? `${prev.trimEnd()}\n\n${content}` : content));
    setSlashDismissed(true);
    setOpenMenu(null);
    requestAnimationFrame(() => {
      textareaRef.current?.focus();
    });
  };

  const handleAddTemplate = (e: React.FormEvent) => {
    e.preventDefault();
    const title = newTplTitle.trim();
    const content = newTplContent.trim();
    if (!title || !content) return;
    const next: PromptTemplate[] = [
      ...customTemplates,
      { id: `tpl-${Date.now()}`, title, content },
    ];
    setCustomTemplates(next);
    saveCustomPromptTemplates(next);
    setNewTplTitle('');
    setNewTplContent('');
    setAddingTpl(false);
  };

  const handleDeleteTemplate = (id: string) => {
    const next = customTemplates.filter((t) => t.id !== id);
    setCustomTemplates(next);
    saveCustomPromptTemplates(next);
  };

  const sessionTokenStats = useMemo(() => {
    let inputTok = 0;
    let outputTok = 0;
    let totalTok = 0;
    for (const m of messages) {
      if (m.usage) {
        inputTok += m.usage.input_tokens ?? 0;
        outputTok += m.usage.output_tokens ?? 0;
        totalTok += m.usage.total_tokens ?? 0;
      }
    }
    if (totalTok === 0) totalTok = inputTok + outputTok;
    return { inputTok, outputTok, totalTok };
  }, [messages]);

  // Load direct subfolders of Folder A for the friendly welcome screen when scoped
  useEffect(() => {
    if (!isScoped || !hasWorkspace || messages.length > 0) return;
    let cancelled = false;
    setInlineFoldersLoading(true);
    setInlineFolderErr('');
    api
      .listWorkspaceFolders()
      .then((resp) => {
        if (cancelled) return;
        setInlineRootName(resp.root_name || settings?.workspace_root_name || '我的工作区');
        setInlineFolders(Array.isArray(resp.folders) ? resp.folders : []);
      })
      .catch((err) => {
        if (!cancelled) {
          setInlineFolderErr(err instanceof Error ? err.message : '暂时无法读取你的工作文件夹');
        }
      })
      .finally(() => {
        if (!cancelled) setInlineFoldersLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [isScoped, hasWorkspace, messages.length, session?.id, settings?.workspace_root_name]);

  const handleInlinePickFolder = async (folderName: string) => {
    setInlineFolderErr('');
    setPendingFolder(folderName);
    setPendingNoWorkspace(false);
    if (!session) {
      await onCreateSession({
        workspaceFolder: folderName,
        noWorkspace: false,
        ...(isNovice ? { novicePreset: pendingNovicePreset } : {}),
      });
    } else {
      await updateMeta({ no_workspace: false, workspace_folder: folderName });
    }
  };

  const handleInlineCreateFolder = async (e: React.FormEvent) => {
    e.preventDefault();
    const trimmed = inlineNewName.trim();
    if (!trimmed || inlineCreating) return;
    setInlineCreating(true);
    setInlineFolderErr('');
    try {
      const res = await api.createWorkspaceFolder(trimmed);
      setInlineNewName('');
      setInlineFolders((prev) =>
        prev.some((f) => f.name === res.folder.name) ? prev : [...prev, res.folder]
      );
      await handleInlinePickFolder(res.folder.name);
    } catch (err) {
      setInlineFolderErr(err instanceof Error ? err.message : '新建文件夹失败，请换个名字试试');
    } finally {
      setInlineCreating(false);
    }
  };

  useEffect(() => {
    if (!moreMenuOpen) {
      setConfirmClearInMenu(false);
      return;
    }
    const onDown = (e: MouseEvent) => {
      if (moreMenuRef.current && !moreMenuRef.current.contains(e.target as Node)) {
        setMoreMenuOpen(false);
      }
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setMoreMenuOpen(false);
    };
    document.addEventListener('mousedown', onDown);
    document.addEventListener('keydown', onKey);
    return () => {
      document.removeEventListener('mousedown', onDown);
      document.removeEventListener('keydown', onKey);
    };
  }, [moreMenuOpen]);

  useEffect(() => {
    return () => {
      if (highlightTimerRef.current !== null) {
        window.clearTimeout(highlightTimerRef.current);
      }
    };
  }, []);

  useEffect(() => {
    if (!jumpToMessage || jumpToMessage.nonce === lastJumpNonceRef.current) return;
    if (session?.id !== jumpToMessage.sessionId) return;
    const el = msgRefs.current.get(jumpToMessage.messageId);
    if (!el) return;
    lastJumpNonceRef.current = jumpToMessage.nonce;
    el.scrollIntoView({ behavior: 'smooth', block: 'center' });
    setHighlightedMsgId(jumpToMessage.messageId);
    if (highlightTimerRef.current !== null) {
      window.clearTimeout(highlightTimerRef.current);
    }
    highlightTimerRef.current = window.setTimeout(() => {
      setHighlightedMsgId(null);
      highlightTimerRef.current = null;
    }, 2200);
  }, [jumpToMessage, session?.id, messages.length]);

  const handleExportJSON = () => {
    if (messages.length === 0) return;
    const title = session?.title || '新对话';
    const payload = {
      title,
      workspace: isNoWorkspace ? '无工作区（纯对话）' : isScoped ? workspaceLabel : workspace,
      model: isNovice
        ? activeNovicePreset === 'work'
          ? novicePresets.work.resolvedLabel
          : novicePresets.chat.resolvedLabel
        : selectionDisplay.fullTitle,
      exported_at: new Date().toISOString(),
      messages: messages.map((m) => ({
        id: m.id,
        role: m.role,
        content: m.content,
        created_at: m.created_at,
        ...(m.attachments && m.attachments.length > 0 ? { attachments: m.attachments.map((a) => ({ name: a.name, size: a.size, is_image: a.is_image })) } : {}),
        ...(!isNovice && m.thinking ? { thinking: m.thinking } : {}),
        ...(!isNovice && m.tool_calls && m.tool_calls.length > 0 ? { tool_calls: m.tool_calls } : {}),
        ...(!isNovice && m.usage ? { usage: m.usage } : {}),
        ...(m.error ? { error: m.error } : {}),
      })),
    };
    const blob = new Blob([JSON.stringify(payload, null, 2)], { type: 'application/json;charset=utf-8' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    const safeName = title.replace(/[\\/:*?"<>|]+/g, '_').trim() || 'chat';
    a.href = url;
    a.download = `${safeName}.json`;
    document.body.appendChild(a);
    a.click();
    document.body.removeChild(a);
    window.setTimeout(() => URL.revokeObjectURL(url), 1000);
  };

  const handleExportMarkdown = () => {
    if (messages.length === 0) return;
    const title = session?.title || '新对话';
    const modelLabel = isNovice
      ? activeNovicePreset === 'work'
        ? `Work 工作 (${novicePresets.work.resolvedLabel})`
        : `Chat 对话 (${novicePresets.chat.resolvedLabel})`
      : selectionDisplay.fullTitle;
    const lines: string[] = [
      `# ${title}`,
      '',
      `- 工作区：\`${isNoWorkspace ? '无工作区（纯对话）' : isScoped ? workspaceLabel : workspace}\``,
      `- 模型：${modelLabel}`,
      `- 导出时间：${new Date().toLocaleString()}`,
      '',
      '---',
      '',
    ];
    for (const msg of messages) {
      lines.push(msg.role === 'user' ? '## 我' : '## Antigravity');
      lines.push('');
      if (msg.content) {
        lines.push(msg.content);
        lines.push('');
      }
      if (msg.attachments && msg.attachments.length > 0) {
        lines.push('附件：' + msg.attachments.map((a) => `\`${a.name}\``).join('、'));
        lines.push('');
      }
      if (msg.error) {
        lines.push(`> 错误：${msg.error}`);
        lines.push('');
      }
    }
    const blob = new Blob([lines.join('\n')], { type: 'text/markdown;charset=utf-8' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    const safeName = title.replace(/[\\/:*?"<>|]+/g, '_').trim() || 'chat';
    a.href = url;
    a.download = `${safeName}.md`;
    document.body.appendChild(a);
    a.click();
    document.body.removeChild(a);
    window.setTimeout(() => URL.revokeObjectURL(url), 1000);
  };

  const selectionDisplay = useMemo(
    () => resolveSelectionDisplay(model, effort, models),
    [model, effort, models]
  );

  const novicePresets = useMemo(() => resolveNovicePresets(models), [models]);

  const activeNovicePreset = useMemo<NovicePresetId | null>(() => {
    if (!isNovice) return null;
    if (!session || !session.model) return pendingNovicePreset;
    return detectNovicePreset(session.model, session.effort || '', models);
  }, [isNovice, session, pendingNovicePreset, models]);

  const noviceChatQuotaGroup = useMemo(
    () =>
      isNovice && novicePresets.chat.model
        ? matchQuotaGroupForModel(novicePresets.chat.model, models, usage)
        : null,
    [isNovice, novicePresets.chat.model, models, usage]
  );
  const noviceWorkQuotaGroup = useMemo(
    () =>
      isNovice && novicePresets.work.model
        ? matchQuotaGroupForModel(novicePresets.work.model, models, usage)
        : null,
    [isNovice, novicePresets.work.model, models, usage]
  );
  const noviceActiveTightBucket = useMemo(() => {
    if (!isNovice) return null;
    const grp =
      activeNovicePreset === 'work' ? noviceWorkQuotaGroup : noviceChatQuotaGroup;
    return grp ? pickTightestBucket(grp) : null;
  }, [isNovice, activeNovicePreset, noviceChatQuotaGroup, noviceWorkQuotaGroup]);

  const handleSelectNovicePreset = async (preset: NovicePresetId) => {
    setStudyDraftActive(false);
    setPendingNovicePreset(preset);
    const target = novicePresets[preset];
    if (preset === 'chat') {
      if (!session) {
        setPendingNoWorkspace(true);
        return;
      }
      if (messages.length === 0) {
        setPendingNoWorkspace(true);
        setFilesDrawerOpen(false);
        await updateMeta({
          model: target.model,
          effort: target.effort,
          permission_mode: settings?.auto_approve ? 'auto-safe' : 'default',
          no_workspace: true,
          study_mode: '',
        });
      } else {
        await updateMeta({
          model: target.model,
          effort: target.effort,
          permission_mode: settings?.auto_approve ? 'auto-safe' : 'default',
          ...(session.study_mode ? { study_mode: '' } : {}),
        });
      }
      return;
    }

    // Switching to Work mode requires a workspace.
    setPendingNoWorkspace(false);
    if (!session) return;
    await updateMeta({
      model: target.model,
      effort: target.effort,
      permission_mode: settings?.auto_approve ? 'auto-safe' : 'default',
      ...(session.study_mode ? { study_mode: '' } : {}),
      ...(session.no_workspace
        ? {
            no_workspace: false,
            ...(isScoped ? { workspace_folder: pendingFolder ?? '' } : {}),
          }
        : {}),
    });
  };

  const handleEnterStudyMode = () => {
    setPendingNoWorkspace(false);
    setStudyDraftActive(true);
    setStudyDraftSubMode(session?.study_mode || 'explore');
    if (session && messages.length > 0 && !session.study_mode && !session.no_workspace) {
      void updateMeta({
        study_mode: 'explore',
        study_course: friendlyWorkspaceName,
      });
    }
  };

  const handleSelectOrCreateCourse = async (
    courseName: string,
    folderResult: CourseFolderResult
  ): Promise<ChatSession | null> => {
    const mode: StudyMode = activeStudyMode || 'explore';
    setPendingNoWorkspace(false);
    setStudyDraftActive(true);
    setStudyDraftSubMode(mode);
    if (isScoped) {
      setPendingFolder(folderResult.workspace_folder);
    }
    if (!session || messages.length === 0) {
      if (session) {
        try {
          const updated = await api.updateSession(session.id, {
            title: `${courseName}学习`,
            no_workspace: false,
            ...(isScoped
              ? { workspace_folder: folderResult.workspace_folder }
              : { workspace: folderResult.workspace }),
            study_mode: mode,
            study_course: courseName,
          });
          onSessionUpdated(updated);
          return updated;
        } catch {
          return null;
        }
      }
      return onCreateSession({
        title: `${courseName}学习`,
        noWorkspace: false,
        ...(isScoped
          ? { workspaceFolder: folderResult.workspace_folder }
          : { workspace: folderResult.workspace }),
        studyMode: mode,
        studyCourse: courseName,
        novicePreset: 'work',
      });
    }
    return onCreateSession({
      title: `${courseName}学习`,
      noWorkspace: false,
      ...(isScoped
        ? { workspaceFolder: folderResult.workspace_folder }
        : { workspace: folderResult.workspace }),
      studyMode: mode,
      studyCourse: courseName,
      novicePreset: 'work',
    });
  };

  const handleChangeStudySubMode = async (mode: StudyMode) => {
    setStudyDraftSubMode(mode);
    if (session && session.study_mode !== mode) {
      await updateMeta({ study_mode: mode });
    }
  };

  const handleSaveExamAndStartReview = async (
    examDate: string,
    examScope: string,
    readiness: string
  ) => {
    if (!session) return;
    setStudyDraftSubMode('review');
    const updated = await api
      .updateSession(session.id, {
        study_mode: 'review',
        study_exam_date: examDate,
        study_exam_scope: examScope,
      })
      .catch(() => null);
    if (updated) {
      onSessionUpdated(updated);
    }
    const course = session.study_course || friendlyWorkspaceName || '当前课程';
    const lines = [
      `请开启《${course}》的考试复习模式。`,
      examDate ? `- 考试时间：${examDate}` : '- 考试时间：暂未确定（请先帮我按合理周期规划，也欢迎继续确认）',
      examScope ? `- 考试范围：${examScope}` : '- 考试范围：教材全部章节',
      readiness ? `- 当前掌握程度：${readiness}` : '',
      '',
      '请先结合课程文件夹里的电子教材为我制定清晰的分阶段复习计划，然后再开始第 1 题问答复习。',
    ].filter(Boolean);
    void handleSend(lines.join('\n'));
  };

  const handleQuickUploadTextbook = async (fileList: FileList | File[]) => {
    if (!session?.id || uploadingTextbook) return;
    const files = Array.from(fileList);
    if (files.length === 0) return;
    setUploadingTextbook(true);
    try {
      for (const f of files) {
        await api.uploadSessionFile(session.id, f, '');
      }
      showFileToast(true, `已上传 ${files.length} 份教材资料到「${session.study_course || '课程文件夹'}」`);
    } catch (err) {
      showFileToast(false, err instanceof Error ? err.message : '教材上传失败');
    } finally {
      setUploadingTextbook(false);
    }
  };

  const examCountdownLabel = useMemo(() => {
    const raw = session?.study_exam_date?.trim();
    if (!raw) return '';
    const target = Date.parse(`${raw}T00:00:00`);
    if (Number.isNaN(target)) return raw;
    const now = new Date();
    const today = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime();
    const diffDays = Math.round((target - today) / 86400000);
    if (diffDays > 0) return `距考试 ${diffDays} 天`;
    if (diffDays === 0) return '今天考试';
    return `已过 ${Math.abs(diffDays)} 天`;
  }, [session?.study_exam_date]);

  const selectedQuotaGroup = useMemo(
    () => matchQuotaGroupForModel(model, models, usage),
    [model, models, usage]
  );
  const selectedTightBucket = useMemo(
    () => (selectedQuotaGroup ? pickTightestBucket(selectedQuotaGroup) : null),
    [selectedQuotaGroup]
  );

  const visiblePermissionOptions = useMemo(
    () =>
      PERMISSION_OPTIONS.filter(
        (opt) => !opt.danger || settings?.allow_dangerous_skip || permMode === 'bypass'
      ),
    [settings?.allow_dangerous_skip, permMode]
  );

  const currentPermMeta = useMemo(
    () => PERMISSION_OPTIONS.find((opt) => opt.value === permMode) || PERMISSION_OPTIONS[0],
    [permMode]
  );

  const hasMobileHeaderActions =
    !isNovice || Boolean(session) || messages.length > 0 || isAdmin;

  return (
    <div className="flex h-full flex-col bg-slate-50 dark:bg-slate-950">
      {/* Slim single-row top status bar */}
      <header
        className={`shrink-0 border-b border-slate-200/80 bg-white/90 px-3 py-2 backdrop-blur sm:px-4 dark:border-slate-800/80 dark:bg-slate-900/80 ${
          hasMobileHeaderActions ? '' : 'hidden lg:block'
        }`}
      >
        <div className="flex items-center justify-between gap-2">
          {/* Session title (desktop only; mobile already displays title in App top bar) */}
          <div className="group hidden min-w-0 items-center gap-2 lg:flex">
            <span
              className={`inline-flex h-6 w-6 shrink-0 items-center justify-center rounded-lg ${
                isNovice && hasWorkspace
                  ? 'bg-amber-50 text-amber-600 dark:bg-amber-500/15 dark:text-amber-400'
                  : 'bg-indigo-50 text-indigo-600 dark:bg-indigo-500/15 dark:text-indigo-400'
              }`}
            >
              {isNovice ? (
                hasWorkspace ? (
                  <FolderOpen className="h-3.5 w-3.5" />
                ) : (
                  <MessageCircle className="h-3.5 w-3.5" />
                )
              ) : (
                <Sparkles className="h-3.5 w-3.5" />
              )}
            </span>
            {editingHeaderTitle && session ? (
              <input
                ref={headerInputRef}
                type="text"
                value={headerTitleDraft}
                onChange={(e) => setHeaderTitleDraft(e.target.value)}
                onBlur={() => void commitHeaderRename()}
                onKeyDown={(e) => {
                  const isComposing = e.nativeEvent.isComposing || e.keyCode === 229;
                  if (e.key === 'Enter' && !isComposing) {
                    e.preventDefault();
                    void commitHeaderRename();
                  } else if (e.key === 'Escape') {
                    e.preventDefault();
                    cancelHeaderRename();
                  }
                }}
                aria-label="重命名当前会话"
                className="w-56 rounded-lg border border-indigo-400 bg-white px-2 py-0.5 text-xs font-medium text-slate-900 focus:outline-none dark:border-indigo-500 dark:bg-slate-950 dark:text-white"
              />
            ) : (
              <>
                <span
                  onDoubleClick={() => {
                    if (session && onRenameSession) startHeaderRename();
                  }}
                  title={session && onRenameSession ? '双击重命名会话' : undefined}
                  className={`truncate text-xs font-medium text-slate-700 dark:text-slate-200 ${
                    session && onRenameSession ? 'cursor-text' : ''
                  }`}
                >
                  {session?.title || '新对话'}
                </span>
                {session && onRenameSession && (
                  <button
                    type="button"
                    onClick={startHeaderRename}
                    title="重命名当前会话"
                    aria-label="重命名当前会话"
                    className="shrink-0 rounded-md p-1 text-slate-400 opacity-0 transition group-hover:opacity-100 hover:bg-slate-100 hover:text-slate-700 focus:opacity-100 dark:hover:bg-slate-800 dark:hover:text-slate-200"
                  >
                    <Pencil className="h-3 w-3" />
                  </button>
                )}
              </>
            )}
          </div>

          {/* Right actions: connection status & open in terminal */}
          <div className="flex w-full items-center justify-end gap-2 lg:w-auto">
            {!isNovice && (
              <button
                type="button"
                onClick={isAdmin ? onGoToSettings : undefined}
                disabled={!isAdmin}
                title={isAdmin ? '点击前往设置调整长连接空闲超时时间' : '长连接空闲超时时间'}
                className={`mr-auto flex min-w-0 items-center gap-1.5 rounded-full border px-2.5 py-1 text-[11px] transition lg:mr-0 ${
                  idleMinutes > 0 && isWarm
                    ? 'border-emerald-200 bg-emerald-50 text-emerald-700 hover:bg-emerald-100/80 dark:border-emerald-500/30 dark:bg-emerald-500/10 dark:text-emerald-300'
                    : 'border-slate-200 bg-slate-50 text-slate-500 hover:border-slate-300 hover:text-slate-700 dark:border-slate-800 dark:bg-slate-950 dark:text-slate-400 dark:hover:text-slate-200'
                } ${!isAdmin ? 'cursor-default' : ''}`}
              >
                <Zap
                  className={`h-3 w-3 shrink-0 ${
                    idleMinutes > 0 && isWarm
                      ? 'text-emerald-500 dark:text-emerald-400'
                      : 'text-slate-400'
                  }`}
                />
                {idleMinutes > 0 ? (
                  isWarm ? (
                    <>
                      <span className="hidden truncate sm:inline">
                        长连接就绪 · {idleMinutes}m 空闲释放
                      </span>
                      <span className="truncate sm:hidden">长连接就绪 · {idleMinutes}m</span>
                    </>
                  ) : (
                    <>
                      <span className="hidden truncate sm:inline">
                        长连接按需启动 · {idleMinutes}m 超时
                      </span>
                      <span className="truncate sm:hidden">长连接 · {idleMinutes}m</span>
                    </>
                  )
                ) : (
                  <span className="truncate">单次执行模式</span>
                )}
              </button>
            )}

            {!isNovice && messages.length > 0 && (
              <span
                title={`累计输入 ${sessionTokenStats.inputTok} · 输出 ${sessionTokenStats.outputTok} · 总计 ${sessionTokenStats.totalTok} tokens`}
                className="hidden shrink-0 items-center rounded-full border border-slate-200/90 bg-slate-50 px-2.5 py-1 font-mono text-[11px] text-slate-500 tabular-nums md:inline-flex dark:border-slate-800 dark:bg-slate-950 dark:text-slate-400"
              >
                {messages.length} 条
                {sessionTokenStats.totalTok > 0
                  ? ` · ${
                      sessionTokenStats.totalTok >= 1000
                        ? `${(sessionTokenStats.totalTok / 1000).toFixed(1)}k`
                        : sessionTokenStats.totalTok
                    } tok`
                  : ''}
              </span>
            )}

            {!isNovice && onToggleNotify && (
              <button
                type="button"
                onClick={onToggleNotify}
                className={`flex shrink-0 items-center justify-center rounded-full border p-1.5 transition ${
                  notifyEnabled
                    ? 'border-emerald-300 bg-emerald-50 text-emerald-600 dark:border-emerald-500/40 dark:bg-emerald-500/15 dark:text-emerald-300'
                    : 'border-slate-200 bg-white text-slate-500 hover:border-indigo-300 hover:text-indigo-600 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-400 dark:hover:border-indigo-500/50 dark:hover:text-indigo-300'
                }`}
                title={
                  notifyEnabled
                    ? '已开启后台任务完成与审批通知（点击关闭）'
                    : '开启浏览器通知（离开页面后任务完成或需确认时提醒）'
                }
                aria-label={notifyEnabled ? '关闭浏览器通知' : '开启浏览器通知'}
              >
                {notifyEnabled ? (
                  <Bell className="h-3.5 w-3.5" />
                ) : (
                  <BellOff className="h-3.5 w-3.5" />
                )}
              </button>
            )}

            {session && hasWorkspace && (
              <button
                type="button"
                onClick={() => setFilesDrawerOpen(true)}
                className="flex shrink-0 items-center gap-1 rounded-full border border-slate-200 bg-white px-2.5 py-1 text-xs font-medium text-slate-600 transition hover:border-amber-300 hover:text-amber-700 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-300 dark:hover:border-amber-500/50 dark:hover:text-amber-300"
                title={isNovice ? '查看文件夹里的内容' : '浏览、预览和下载工作区文件'}
              >
                <FolderOpen className="h-3.5 w-3.5 shrink-0 text-amber-500 dark:text-amber-400" />
                <span className="hidden sm:inline">文件</span>
              </button>
            )}

            {!isNovice && session && !session.archived && onPinSession && (
              <button
                type="button"
                onClick={() => void onPinSession(session.id, !session.pinned)}
                className={`flex shrink-0 items-center justify-center rounded-full border p-1.5 transition ${
                  session.pinned
                    ? 'border-amber-300 bg-amber-50 text-amber-600 dark:border-amber-500/40 dark:bg-amber-500/15 dark:text-amber-400'
                    : 'border-slate-200 bg-white text-slate-500 hover:border-amber-300 hover:text-amber-600 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-400 dark:hover:border-amber-500/40'
                }`}
                title={session.pinned ? '取消置顶会话' : '置顶当前会话'}
                aria-label={session.pinned ? '取消置顶会话' : '置顶当前会话'}
              >
                {session.pinned ? (
                  <PinOff className="h-3.5 w-3.5" />
                ) : (
                  <Pin className="h-3.5 w-3.5" />
                )}
              </button>
            )}

            {messages.length > 0 && (
              <button
                type="button"
                onClick={handleOpenSearch}
                className={`flex shrink-0 items-center justify-center rounded-full border p-1.5 transition ${
                  searchOpen
                    ? 'border-indigo-400 bg-indigo-50 text-indigo-600 dark:border-indigo-500/60 dark:bg-indigo-500/15 dark:text-indigo-300'
                    : 'border-slate-200 bg-white text-slate-500 hover:border-indigo-300 hover:text-indigo-600 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-400 dark:hover:border-indigo-500/50 dark:hover:text-indigo-300'
                }`}
                title="搜索当前对话消息 (Ctrl/⌘+Shift+F)"
                aria-label="搜索当前对话消息"
              >
                <Search className="h-3.5 w-3.5" />
              </button>
            )}

            {session && (
              <div ref={moreMenuRef} className="relative shrink-0">
                <button
                  type="button"
                  onClick={() => setMoreMenuOpen((v) => !v)}
                  className={`flex shrink-0 items-center justify-center rounded-full border p-1.5 transition ${
                    moreMenuOpen
                      ? 'border-indigo-400 bg-indigo-50 text-indigo-600 dark:border-indigo-500/60 dark:bg-indigo-500/15 dark:text-indigo-300'
                      : 'border-slate-200 bg-white text-slate-500 hover:border-indigo-300 hover:text-indigo-600 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-400 dark:hover:border-indigo-500/50 dark:hover:text-indigo-300'
                  }`}
                  title="更多会话操作"
                  aria-label="更多会话操作"
                >
                  <MoreHorizontal className="h-3.5 w-3.5" />
                </button>
                {moreMenuOpen && (
                  <div className="ui-pop-in absolute top-full right-0 z-30 mt-1.5 w-48 rounded-2xl border border-slate-200 bg-white p-1.5 shadow-xl dark:border-slate-700 dark:bg-slate-900">
                    {isNovice && !session.archived && onPinSession && (
                      <button
                        type="button"
                        onClick={() => {
                          setMoreMenuOpen(false);
                          void onPinSession(session.id, !session.pinned);
                        }}
                        className="flex w-full items-center gap-2 rounded-xl px-2.5 py-2 text-left text-xs text-slate-700 transition hover:bg-slate-100 dark:text-slate-200 dark:hover:bg-slate-800"
                      >
                        {session.pinned ? (
                          <PinOff className="h-3.5 w-3.5 text-amber-500" />
                        ) : (
                          <Pin className="h-3.5 w-3.5 text-amber-500" />
                        )}
                        <span>{session.pinned ? '取消置顶' : '置顶对话'}</span>
                      </button>
                    )}
                    {isNovice && onToggleNotify && (
                      <button
                        type="button"
                        onClick={() => {
                          setMoreMenuOpen(false);
                          onToggleNotify();
                        }}
                        className="flex w-full items-center gap-2 rounded-xl px-2.5 py-2 text-left text-xs text-slate-700 transition hover:bg-slate-100 dark:text-slate-200 dark:hover:bg-slate-800"
                      >
                        {notifyEnabled ? (
                          <Bell className="h-3.5 w-3.5 text-emerald-500" />
                        ) : (
                          <BellOff className="h-3.5 w-3.5 text-slate-400" />
                        )}
                        <span className="flex-1">{notifyEnabled ? '关闭完成提醒' : '开启完成提醒'}</span>
                        {notifyEnabled && (
                          <span className="h-1.5 w-1.5 rounded-full bg-emerald-500" />
                        )}
                      </button>
                    )}
                    {isNovice &&
                      ((!session.archived && onPinSession) || onToggleNotify) &&
                      (onForkSession || messages.length > 0) && (
                        <div className="my-1 border-t border-slate-100 dark:border-slate-800" />
                      )}
                    {isStudyMode && session.study_mode && (
                      <button
                        type="button"
                        onClick={() => {
                          setMoreMenuOpen(false);
                          setStudyDraftActive(false);
                          void updateMeta({ study_mode: '' });
                        }}
                        className="flex w-full items-center gap-2 rounded-xl px-2.5 py-2 text-left text-xs text-slate-700 transition hover:bg-slate-100 dark:text-slate-200 dark:hover:bg-slate-800"
                      >
                        <GraduationCap className="h-3.5 w-3.5 text-emerald-500" />
                        <span>退出学习模式</span>
                      </button>
                    )}
                    {onForkSession && (
                      <button
                        type="button"
                        onClick={() => {
                          setMoreMenuOpen(false);
                          void onForkSession(session.id);
                        }}
                        className="flex w-full items-center gap-2 rounded-xl px-2.5 py-2 text-left text-xs text-slate-700 transition hover:bg-slate-100 dark:text-slate-200 dark:hover:bg-slate-800"
                      >
                        <GitBranch className="h-3.5 w-3.5 text-indigo-500" />
                        <span>{isNovice ? '复制为新对话' : '分支 / 复制对话'}</span>
                      </button>
                    )}
                    {messages.length > 0 && (
                      <>
                        <button
                          type="button"
                          onClick={() => {
                            setMoreMenuOpen(false);
                            handleExportMarkdown();
                          }}
                          className="flex w-full items-center gap-2 rounded-xl px-2.5 py-2 text-left text-xs text-slate-700 transition hover:bg-slate-100 dark:text-slate-200 dark:hover:bg-slate-800"
                        >
                          <Download className="h-3.5 w-3.5 text-emerald-500" />
                          <span>{isNovice ? '导出聊天记录' : '导出 Markdown (.md)'}</span>
                        </button>
                        {!isNovice && (
                          <button
                            type="button"
                            onClick={() => {
                              setMoreMenuOpen(false);
                              handleExportJSON();
                            }}
                            className="flex w-full items-center gap-2 rounded-xl px-2.5 py-2 text-left text-xs text-slate-700 transition hover:bg-slate-100 dark:text-slate-200 dark:hover:bg-slate-800"
                          >
                            <FileText className="h-3.5 w-3.5 text-sky-500" />
                            <span>导出 JSON (.json)</span>
                          </button>
                        )}
                      </>
                    )}
                    {onClearSession && messages.length > 0 && !streaming && (
                      <>
                        <div className="my-1 border-t border-slate-100 dark:border-slate-800" />
                        <button
                          type="button"
                          onClick={() => {
                            if (!confirmClearInMenu) {
                              setConfirmClearInMenu(true);
                              return;
                            }
                            setMoreMenuOpen(false);
                            setConfirmClearInMenu(false);
                            void onClearSession(session.id);
                          }}
                          className={`flex w-full items-center gap-2 rounded-xl px-2.5 py-2 text-left text-xs transition ${
                            confirmClearInMenu
                              ? 'bg-rose-600 font-medium text-white hover:bg-rose-500'
                              : 'text-rose-600 hover:bg-rose-50 dark:text-rose-400 dark:hover:bg-rose-500/10'
                          }`}
                        >
                          <Eraser className="h-3.5 w-3.5 shrink-0" />
                          <span>
                            {confirmClearInMenu
                              ? '再次点击确认清空'
                              : isNovice
                                ? '清空对话记录'
                                : '清空消息记录'}
                          </span>
                        </button>
                      </>
                    )}
                  </div>
                )}
              </div>
            )}

            {isAdmin && (
              <button
                type="button"
                onClick={() => onOpenInTerminal(workspace, session?.conversation_id)}
                className="flex shrink-0 items-center gap-1.5 rounded-full border border-indigo-200 bg-indigo-50 px-2.5 py-1 text-xs font-medium text-indigo-700 transition hover:bg-indigo-100 sm:px-3 dark:border-indigo-500/30 dark:bg-indigo-500/10 dark:text-indigo-300 dark:hover:bg-indigo-500/20"
                title="在内置终端中继续当前工作区或会话"
              >
                <Terminal className="h-3.5 w-3.5 shrink-0" />
                <span>终端继续</span>
              </button>
            )}
          </div>
        </div>
      </header>

      {/* In-chat message search bar */}
      {searchOpen && (
        <div className="shrink-0 border-b border-slate-200 bg-white/95 px-3 py-2 sm:px-4 dark:border-slate-800 dark:bg-slate-900/95">
          <div className="mx-auto flex max-w-4xl items-center gap-2">
            <div className="relative flex min-w-0 flex-1 items-center">
              <Search className="pointer-events-none absolute left-2.5 h-3.5 w-3.5 text-slate-400" />
              <input
                ref={searchInputRef}
                type="text"
                value={searchQuery}
                onChange={(e) => {
                  setSearchQuery(e.target.value);
                  setActiveMatchIdx(0);
                }}
                onKeyDown={(e) => {
                  const isComposing = e.nativeEvent.isComposing || e.keyCode === 229;
                  if (e.key === 'Enter' && !isComposing) {
                    e.preventDefault();
                    handleStepMatch(e.shiftKey ? -1 : 1);
                  } else if (e.key === 'Escape') {
                    e.preventDefault();
                    setSearchOpen(false);
                  }
                }}
                placeholder={
                  isNovice
                    ? '搜索当前对话内容...'
                    : '搜索当前对话内容、思考过程或工具名称...'
                }
                aria-label="搜索当前对话内容"
                className="w-full rounded-xl border border-slate-200 bg-slate-50 py-1.5 pr-3 pl-8 text-xs text-slate-800 placeholder-slate-400 focus:border-indigo-400 focus:bg-white focus:outline-none dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100"
              />
            </div>
            <span className="shrink-0 font-mono text-[11px] text-slate-500 tabular-nums dark:text-slate-400">
              {searchQuery.trim()
                ? searchMatches.length > 0
                  ? `${Math.min(activeMatchIdx, searchMatches.length - 1) + 1} / ${searchMatches.length}`
                  : '0 / 0'
                : '—'}
            </span>
            <button
              type="button"
              disabled={searchMatches.length === 0}
              onClick={() => handleStepMatch(-1)}
              title="上一条 (Shift+Enter)"
              aria-label="上一条匹配"
              className="rounded-lg border border-slate-200 p-1 text-slate-600 transition hover:bg-slate-100 disabled:opacity-35 dark:border-slate-700 dark:text-slate-300 dark:hover:bg-slate-800"
            >
              <ChevronUp className="h-3.5 w-3.5" />
            </button>
            <button
              type="button"
              disabled={searchMatches.length === 0}
              onClick={() => handleStepMatch(1)}
              title="下一条 (Enter)"
              aria-label="下一条匹配"
              className="rounded-lg border border-slate-200 p-1 text-slate-600 transition hover:bg-slate-100 disabled:opacity-35 dark:border-slate-700 dark:text-slate-300 dark:hover:bg-slate-800"
            >
              <ChevronDown className="h-3.5 w-3.5" />
            </button>
            <button
              type="button"
              onClick={() => setSearchOpen(false)}
              title="关闭搜索 (Esc)"
              aria-label="关闭搜索"
              className="rounded-lg p-1 text-slate-400 transition hover:bg-slate-100 hover:text-slate-700 dark:hover:bg-slate-800 dark:hover:text-slate-200"
            >
              <X className="h-3.5 w-3.5" />
            </button>
          </div>
        </div>
      )}

      {/* Active Study Mode compact status bar */}
      {isStudyMode && session?.study_course && (
        <div className="shrink-0 border-b border-emerald-200/80 bg-emerald-50/70 px-3 py-2 sm:px-4 dark:border-emerald-500/20 dark:bg-emerald-950/30">
          <input
            ref={studyUploadInputRef}
            type="file"
            multiple
            className="hidden"
            onChange={(e) => {
              if (e.target.files) void handleQuickUploadTextbook(e.target.files);
              e.target.value = '';
            }}
          />
          <div className="mx-auto flex max-w-4xl flex-wrap items-center justify-between gap-2">
            <div className="flex min-w-0 flex-wrap items-center gap-2">
              <span className="inline-flex items-center gap-1.5 text-xs font-semibold text-emerald-800 dark:text-emerald-200">
                <GraduationCap className="h-4 w-4 shrink-0" />
                <span className="max-w-[160px] truncate">《{session.study_course}》</span>
              </span>
              <div className="inline-flex rounded-full border border-emerald-200 bg-white/90 p-0.5 text-[11px] dark:border-emerald-500/30 dark:bg-slate-900">
                <button
                  type="button"
                  onClick={() => void handleChangeStudySubMode('explore')}
                  className={`inline-flex items-center gap-1 rounded-full px-2.5 py-0.5 font-medium transition ${
                    activeStudyMode === 'explore'
                      ? 'bg-emerald-600 text-white'
                      : 'text-slate-600 hover:text-emerald-700 dark:text-slate-300'
                  }`}
                >
                  <Compass className="h-3 w-3" />
                  <span>自由探索</span>
                </button>
                <button
                  type="button"
                  onClick={() => void handleChangeStudySubMode('review')}
                  className={`inline-flex items-center gap-1 rounded-full px-2.5 py-0.5 font-medium transition ${
                    activeStudyMode === 'review'
                      ? 'bg-amber-500 text-white'
                      : 'text-slate-600 hover:text-amber-700 dark:text-slate-300'
                  }`}
                >
                  <ClipboardCheck className="h-3 w-3" />
                  <span>考试复习</span>
                </button>
              </div>
              {activeStudyMode === 'review' && (
                <button
                  type="button"
                  onClick={() => {
                    setExamDateDraft(session.study_exam_date || '');
                    setExamScopeDraft(session.study_exam_scope || '');
                    setEditingExamInfo((v) => !v);
                  }}
                  className="inline-flex items-center gap-1 rounded-full border border-amber-300/80 bg-amber-50 px-2 py-0.5 text-[10px] font-medium text-amber-800 transition hover:bg-amber-100 dark:border-amber-500/40 dark:bg-amber-500/15 dark:text-amber-200"
                >
                  <Calendar className="h-3 w-3" />
                  <span>
                    {examCountdownLabel || '补充考试信息'}
                  </span>
                </button>
              )}
            </div>
            <div className="flex shrink-0 items-center gap-1.5">
              <button
                type="button"
                disabled={uploadingTextbook}
                onClick={() => studyUploadInputRef.current?.click()}
                className="inline-flex items-center gap-1 rounded-full border border-emerald-300/80 bg-white px-2.5 py-1 text-[11px] font-medium text-emerald-700 transition hover:bg-emerald-50 disabled:opacity-50 dark:border-emerald-500/40 dark:bg-slate-900 dark:text-emerald-300"
              >
                {uploadingTextbook ? (
                  <Loader2 className="h-3 w-3 animate-spin" />
                ) : (
                  <Upload className="h-3 w-3" />
                )}
                <span>上传教材</span>
              </button>
              <button
                type="button"
                onClick={() => setFilesDrawerOpen(true)}
                className="inline-flex items-center gap-1 rounded-full border border-slate-200 bg-white px-2.5 py-1 text-[11px] font-medium text-slate-600 transition hover:border-amber-300 hover:text-amber-700 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-300"
              >
                <FolderOpen className="h-3 w-3 text-amber-500" />
                <span className="hidden sm:inline">教材文件夹</span>
              </button>
            </div>
          </div>
          {editingExamInfo && activeStudyMode === 'review' && (
            <form
              onSubmit={async (e) => {
                e.preventDefault();
                await updateMeta({
                  study_exam_date: examDateDraft.trim(),
                  study_exam_scope: examScopeDraft.trim(),
                });
                setEditingExamInfo(false);
              }}
              className="mx-auto mt-2 flex max-w-4xl flex-wrap items-center gap-2 rounded-xl border border-amber-200 bg-white/95 p-2.5 dark:border-amber-500/30 dark:bg-slate-900"
            >
              <input
                type="date"
                value={examDateDraft}
                onChange={(e) => setExamDateDraft(e.target.value)}
                className="rounded-lg border border-slate-300 bg-white px-2 py-1 text-xs text-slate-900 dark:border-slate-700 dark:bg-slate-950 dark:text-white"
              />
              <input
                type="text"
                value={examScopeDraft}
                onChange={(e) => setExamScopeDraft(e.target.value)}
                placeholder="考试范围，如：第1-4章"
                className="min-w-[180px] flex-1 rounded-lg border border-slate-300 bg-white px-2.5 py-1 text-xs text-slate-900 dark:border-slate-700 dark:bg-slate-950 dark:text-white"
              />
              <button
                type="submit"
                className="rounded-lg bg-amber-600 px-3 py-1 text-xs font-medium text-white hover:bg-amber-500"
              >
                保存
              </button>
              <button
                type="button"
                onClick={() => setEditingExamInfo(false)}
                className="rounded-lg px-2 py-1 text-xs text-slate-500 hover:bg-slate-100 dark:hover:bg-slate-800"
              >
                取消
              </button>
            </form>
          )}
        </div>
      )}

      {/* Archived session notice banner */}
      {session?.archived && (
        <div className="flex flex-wrap items-center justify-between gap-2 border-b border-slate-200 bg-slate-100/90 px-3 py-2 text-xs text-slate-600 sm:px-4 dark:border-slate-800 dark:bg-slate-900/90 dark:text-slate-300">
          <div className="flex items-center gap-2">
            <ArchiveRestore className="h-4 w-4 shrink-0 text-indigo-500 dark:text-indigo-400" />
            <span>该会话已归档；发送新消息将自动恢复到活跃列表，也可以手动取消归档。</span>
          </div>
          {onArchiveSession && (
            <button
              type="button"
              onClick={() => void onArchiveSession(session.id, false)}
              className="rounded-lg border border-slate-300 bg-white px-2.5 py-1 font-medium text-slate-700 transition hover:border-indigo-400 hover:text-indigo-600 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200 dark:hover:border-indigo-500/60"
            >
              取消归档
            </button>
          )}
        </div>
      )}

      {/* Setup warning banner if agy missing or unauthenticated */}
      {agyStatus && (!agyStatus.installed || !agyStatus.authenticated) && (
        <div className="flex flex-wrap items-center justify-between gap-2 border-b border-amber-200 bg-amber-50 px-3 py-2 text-xs text-amber-800 sm:px-4 dark:border-amber-500/20 dark:bg-amber-500/10 dark:text-amber-200">
          <div className="flex items-center gap-2">
            <AlertTriangle className="h-4 w-4 shrink-0 text-amber-500 dark:text-amber-400" />
            {!isAdmin ? (
              <span>AI 助手正在初始化或尚未就绪，请联系 NAS 管理员完成配置。</span>
            ) : !agyStatus.installed ? (
              <span>尚未检测到 Antigravity CLI (`agy`)，请先前往设置中心一键安装。</span>
            ) : (
              <span>尚未检测到登录凭据，请先在「内置 Web 终端」中运行一次 `agy` 完成 OAuth 登录。</span>
            )}
          </div>
          {isAdmin && (!agyStatus.installed ? (
            <button
              onClick={onGoToSettings}
              className="rounded-lg bg-amber-200/70 px-2.5 py-1 font-medium text-amber-900 hover:bg-amber-200 dark:bg-amber-500/20 dark:text-amber-100 dark:hover:bg-amber-500/30"
            >
              前往安装
            </button>
          ) : (
            <button
              onClick={onGoToTerminal}
              className="rounded-lg bg-amber-200/70 px-2.5 py-1 font-medium text-amber-900 hover:bg-amber-200 dark:bg-amber-500/20 dark:text-amber-100 dark:hover:bg-amber-500/30"
            >
              打开终端登录
            </button>
          ))}
        </div>
      )}

      {/* Messages area */}
      <div className="relative flex min-h-0 flex-1 flex-col">
        <div
          ref={scrollContainerRef}
          onScroll={handleMessagesScroll}
          className="flex-1 overflow-y-auto px-3 py-4 sm:px-4 sm:py-6"
        >
        <div className="mx-auto max-w-4xl space-y-4 sm:space-y-5">
          {messages.length === 0 && !draftMsg ? (
            isStudyMode ? (
              <StudySetupPanel
                session={session}
                isScoped={isScoped}
                isNovice={isNovice}
                defaultWorkspace={settings?.default_workspace || '/vol1'}
                workspaceRootName={effectiveRootName}
                activeSubMode={activeStudyMode || 'explore'}
                onChangeSubMode={handleChangeStudySubMode}
                onSelectOrCreateCourse={handleSelectOrCreateCourse}
                onSaveExamAndStartReview={handleSaveExamAndStartReview}
                onQuickSend={(text) => void handleSend(text)}
                onOpenFilesDrawer={() => setFilesDrawerOpen(true)}
                onExitStudy={() => {
                  setStudyDraftActive(false);
                  if (session?.study_mode) {
                    void updateMeta({ study_mode: '' });
                  }
                }}
              />
            ) : (
            <div className="flex flex-col items-center justify-center py-10 text-center sm:py-16">
              <div className="relative mb-4">
                <div className="pointer-events-none absolute -inset-3 rounded-full bg-indigo-500/12 blur-xl dark:bg-indigo-500/18" />
                <div className="relative flex h-14 w-14 items-center justify-center rounded-2xl bg-white p-2 shadow-sm ring-1 ring-slate-200 dark:bg-slate-900 dark:ring-slate-800">
                  <img
                    src="./icon.png"
                    alt="Antigravity"
                    className="h-full w-full object-contain"
                  />
                </div>
              </div>
              <h2 className="text-lg font-semibold text-slate-900 dark:text-white">
                {currentUser?.username
                  ? `${getTimeGreeting()}，${currentUser.username}`
                  : `${getTimeGreeting()}，开始与 Antigravity 对话`}
              </h2>
              <p className="mt-1.5 max-w-md text-xs text-slate-500 dark:text-slate-400">
                {isNovice
                  ? isNoWorkspace
                    ? '轻松聊天、提问、写文案或发图识别，无需选择文件夹'
                    : activeNovicePreset === 'chat'
                      ? `快速对话模式 · 已关联「${friendlyWorkspaceName}」`
                      : `深度工作模式 · 帮你整理「${friendlyWorkspaceName}」里的文件和资料`
                  : isScoped
                    ? '选择或新建一个文件夹，告诉我你想做什么即可开始'
                    : '直接提问、分析代码、处理 NAS 文件或输入 / 呼出快捷命令'}
              </p>

              {!isNovice && (
                <button
                  type="button"
                  onClick={handleEnterStudyMode}
                  className="mt-4 inline-flex items-center gap-1.5 rounded-full border border-emerald-200 bg-emerald-50/80 px-3.5 py-1.5 text-xs font-medium text-emerald-700 shadow-2xs transition hover:border-emerald-400 hover:bg-emerald-100/70 dark:border-emerald-500/30 dark:bg-emerald-500/15 dark:text-emerald-300"
                >
                  <GraduationCap className="h-3.5 w-3.5" />
                  <span>进入学习模式（按课程整理教材 · 探索与考前复习）</span>
                </button>
              )}

              {isNovice && (
                <div className="mt-5 grid w-full max-w-2xl grid-cols-1 gap-3 sm:grid-cols-3">
                  <button
                    type="button"
                    onClick={() => void handleSelectNovicePreset('chat')}
                    className={`flex items-start gap-2.5 rounded-2xl border p-3.5 text-left transition duration-150 ${
                      !isStudyMode && activeNovicePreset === 'chat'
                        ? 'border-indigo-400 bg-indigo-50/75 text-indigo-900 shadow-xs ring-1 ring-indigo-300/60 dark:border-indigo-500/60 dark:bg-indigo-500/15 dark:text-indigo-100 dark:ring-indigo-500/30'
                        : 'border-slate-200 bg-white text-slate-700 hover:border-indigo-300 hover:bg-slate-50 dark:border-slate-800 dark:bg-slate-900/70 dark:text-slate-300'
                    }`}
                  >
                    <span
                      className={`mt-0.5 flex h-8 w-8 shrink-0 items-center justify-center rounded-xl ${
                        !isStudyMode && activeNovicePreset === 'chat'
                          ? 'bg-indigo-600 text-white shadow-xs dark:bg-indigo-500'
                          : 'bg-indigo-50 text-indigo-500 dark:bg-indigo-500/15 dark:text-indigo-400'
                      }`}
                    >
                      <MessageCircle className="h-4 w-4" />
                    </span>
                    <div className="min-w-0 flex-1">
                      <div className="flex flex-wrap items-center gap-1.5">
                        <span className="text-xs font-semibold">Chat 对话</span>
                        <span className="rounded-full bg-indigo-100/90 px-1.5 py-0.5 text-[9px] font-medium text-indigo-700 dark:bg-indigo-500/25 dark:text-indigo-200">
                          免选文件夹
                        </span>
                      </div>
                      <div className="mt-1 text-[11px] leading-snug text-slate-500 dark:text-slate-400">
                        日常问答与写作，不访问 NAS 文件
                      </div>
                    </div>
                  </button>
                  <button
                    type="button"
                    onClick={() => void handleSelectNovicePreset('work')}
                    className={`flex items-start gap-2.5 rounded-2xl border p-3.5 text-left transition duration-150 ${
                      !isStudyMode && activeNovicePreset === 'work'
                        ? 'border-amber-400 bg-amber-50/75 text-amber-950 shadow-xs ring-1 ring-amber-300/60 dark:border-amber-500/60 dark:bg-amber-500/15 dark:text-amber-100 dark:ring-amber-500/30'
                        : 'border-slate-200 bg-white text-slate-700 hover:border-amber-300 hover:bg-slate-50 dark:border-slate-800 dark:bg-slate-900/70 dark:text-slate-300'
                    }`}
                  >
                    <span
                      className={`mt-0.5 flex h-8 w-8 shrink-0 items-center justify-center rounded-xl ${
                        !isStudyMode && activeNovicePreset === 'work'
                          ? 'bg-amber-500 text-white shadow-xs dark:bg-amber-500'
                          : 'bg-amber-50 text-amber-600 dark:bg-amber-500/15 dark:text-amber-400'
                      }`}
                    >
                      <Briefcase className="h-4 w-4" />
                    </span>
                    <div className="min-w-0 flex-1">
                      <div className="flex flex-wrap items-center gap-1.5">
                        <span className="text-xs font-semibold">Work 工作</span>
                        <span className="rounded-full bg-amber-100/90 px-1.5 py-0.5 text-[9px] font-medium text-amber-800 dark:bg-amber-500/25 dark:text-amber-200">
                          管理文件夹
                        </span>
                      </div>
                      <div className="mt-1 text-[11px] leading-snug text-slate-500 dark:text-slate-400">
                        读写 NAS 文件夹与复杂任务
                      </div>
                    </div>
                  </button>
                  <button
                    type="button"
                    onClick={handleEnterStudyMode}
                    className="flex items-start gap-2.5 rounded-2xl border border-slate-200 bg-white p-3.5 text-left text-slate-700 transition duration-150 hover:border-emerald-400 hover:bg-emerald-50/40 dark:border-slate-800 dark:bg-slate-900/70 dark:text-slate-300 dark:hover:border-emerald-500/50"
                  >
                    <span className="mt-0.5 flex h-8 w-8 shrink-0 items-center justify-center rounded-xl bg-emerald-50 text-emerald-600 dark:bg-emerald-500/15 dark:text-emerald-400">
                      <GraduationCap className="h-4 w-4" />
                    </span>
                    <div className="min-w-0 flex-1">
                      <div className="flex flex-wrap items-center gap-1.5">
                        <span className="text-xs font-semibold">Study 学习</span>
                        <span className="rounded-full bg-emerald-100/90 px-1.5 py-0.5 text-[9px] font-medium text-emerald-800 dark:bg-emerald-500/25 dark:text-emerald-200">
                          教材复习
                        </span>
                      </div>
                      <div className="mt-1 text-[11px] leading-snug text-slate-500 dark:text-slate-400">
                        建课程文件夹、自由探索与考前问答
                      </div>
                    </div>
                  </button>
                </div>
              )}

              {isScoped && hasWorkspace && (
                <div className="mt-5 w-full max-w-xl rounded-2xl border border-slate-200 bg-white p-4 text-left shadow-xs dark:border-slate-800 dark:bg-slate-900/80">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="flex items-center gap-2 text-xs font-semibold text-slate-800 dark:text-slate-100">
                      <FolderOpen className="h-4 w-4 text-amber-500 dark:text-amber-400" />
                      <span>
                        {session
                          ? `当前工作文件夹：${workspaceLabel}`
                          : `先在「${effectiveRootName}」里选一个工作文件夹`}
                      </span>
                    </div>
                    <div className="flex items-center gap-3">
                      {isNovice && activeNovicePreset === 'chat' && (
                        <button
                          type="button"
                          onClick={() => {
                            setPendingNoWorkspace(true);
                            if (session) void updateMeta({ no_workspace: true });
                          }}
                          className="text-xs font-medium text-slate-500 hover:text-indigo-600 hover:underline dark:text-slate-400 dark:hover:text-indigo-300"
                        >
                          切回纯对话
                        </button>
                      )}
                      {session && (
                        <button
                          type="button"
                          onClick={() => setScopedPickerOpen(true)}
                          className="text-xs font-medium text-indigo-600 hover:underline dark:text-indigo-400"
                        >
                          换一个
                        </button>
                      )}
                    </div>
                  </div>

                  <p className="mt-1 text-[11px] text-slate-500 dark:text-slate-400">
                    聊天时产生的文件和资料都会保存在这里，随时可以在下方创建新文件夹或切换。
                  </p>

                  <form onSubmit={handleInlineCreateFolder} className="mt-3 flex items-center gap-2">
                    <input
                      type="text"
                      value={inlineNewName}
                      onChange={(e) => {
                        setInlineNewName(e.target.value);
                        if (inlineFolderErr) setInlineFolderErr('');
                      }}
                      placeholder="新建文件夹名称，如：旅行计划、菜谱整理"
                      maxLength={80}
                      className="min-w-0 flex-1 rounded-xl border border-slate-300 bg-slate-50 px-3 py-1.5 text-xs text-slate-900 placeholder-slate-400 focus:border-indigo-500 focus:bg-white focus:outline-none dark:border-slate-700 dark:bg-slate-950 dark:text-white"
                    />
                    <button
                      type="submit"
                      disabled={!inlineNewName.trim() || inlineCreating}
                      className="flex shrink-0 items-center gap-1 rounded-xl bg-indigo-600 px-3 py-1.5 text-xs font-medium text-white transition hover:bg-indigo-500 disabled:opacity-40"
                    >
                      {inlineCreating ? (
                        <Loader2 className="h-3.5 w-3.5 animate-spin" />
                      ) : (
                        <FolderPlus className="h-3.5 w-3.5" />
                      )}
                      <span>新建</span>
                    </button>
                  </form>

                  {inlineFolderErr && (
                    <div className="mt-2 text-[11px] text-rose-600 dark:text-rose-400">
                      {inlineFolderErr}
                    </div>
                  )}

                  <div className="mt-3 flex flex-wrap gap-1.5">
                    <button
                      type="button"
                      onClick={() => void handleInlinePickFolder('')}
                      className={`inline-flex items-center gap-1 rounded-full border px-2.5 py-1 text-xs transition ${
                        workspaceLabel === effectiveRootName
                          ? 'border-indigo-400 bg-indigo-50 font-medium text-indigo-700 dark:border-indigo-500/60 dark:bg-indigo-500/15 dark:text-indigo-300'
                          : 'border-slate-200 bg-slate-50 text-slate-700 hover:border-indigo-300 dark:border-slate-700 dark:bg-slate-950 dark:text-slate-300'
                      }`}
                    >
                      <FolderOpen className="h-3 w-3 text-amber-500" />
                      <span>根目录 ({effectiveRootName})</span>
                    </button>
                    {inlineFoldersLoading ? (
                      <span className="inline-flex items-center gap-1 px-2 py-1 text-[11px] text-slate-400">
                        <Loader2 className="h-3 w-3 animate-spin" />
                        <span>读取中...</span>
                      </span>
                    ) : (
                      inlineFolders.map((f) => {
                        const label = `${effectiveRootName} / ${f.name}`;
                        const active = workspaceLabel === label;
                        return (
                          <button
                            key={f.name}
                            type="button"
                            onClick={() => void handleInlinePickFolder(f.name)}
                            className={`inline-flex items-center gap-1 rounded-full border px-2.5 py-1 text-xs transition ${
                              active
                                ? 'border-indigo-400 bg-indigo-50 font-medium text-indigo-700 dark:border-indigo-500/60 dark:bg-indigo-500/15 dark:text-indigo-300'
                                : 'border-slate-200 bg-slate-50 text-slate-700 hover:border-indigo-300 dark:border-slate-700 dark:bg-slate-950 dark:text-slate-300'
                            }`}
                          >
                            <span>{f.name}</span>
                          </button>
                        );
                      })
                    )}
                  </div>
                </div>
              )}

              {!isScoped && isNovice && hasWorkspace && (
                <div className="mt-5 flex w-full max-w-lg flex-wrap items-center justify-between gap-2 rounded-2xl border border-slate-200 bg-white px-4 py-3 text-left shadow-xs dark:border-slate-800 dark:bg-slate-900/80">
                  <div className="flex min-w-0 items-center gap-2.5">
                    <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-xl bg-amber-50 text-amber-600 dark:bg-amber-500/15 dark:text-amber-400">
                      <FolderOpen className="h-4 w-4" />
                    </span>
                    <div className="min-w-0">
                      <div className="truncate text-xs font-semibold text-slate-800 dark:text-slate-100">
                        当前工作文件夹：{friendlyWorkspaceName}
                      </div>
                      <div className="text-[11px] text-slate-500 dark:text-slate-400">
                        可帮你查看、总结或整理这个文件夹里的内容
                      </div>
                    </div>
                  </div>
                  <div className="flex shrink-0 items-center gap-3">
                    {activeNovicePreset === 'chat' && (
                      <button
                        type="button"
                        onClick={() => {
                          setPendingNoWorkspace(true);
                          if (session) void updateMeta({ no_workspace: true });
                        }}
                        className="text-xs font-medium text-slate-500 hover:text-indigo-600 hover:underline dark:text-slate-400 dark:hover:text-indigo-300"
                      >
                        切回纯对话
                      </button>
                    )}
                    <button
                      type="button"
                      onClick={() => setPickerMode('workspace')}
                      className="text-xs font-medium text-indigo-600 hover:underline dark:text-indigo-400"
                    >
                      更换文件夹
                    </button>
                  </div>
                </div>
              )}

              <div className="mt-6 grid w-full max-w-xl grid-cols-1 gap-2.5 sm:grid-cols-2">
                {(isNovice
                  ? isNoWorkspace
                    ? [
                        {
                          title: '规划周末旅行',
                          text: '帮我写一份详细的周末旅行计划',
                          icon: <Sparkles className="h-3.5 w-3.5" />,
                          tone: 'bg-indigo-50 text-indigo-600 dark:bg-indigo-500/15 dark:text-indigo-400',
                        },
                        {
                          title: '推荐快手家常菜',
                          text: '推荐几道简单好吃的快手家常菜谱',
                          icon: <Zap className="h-3.5 w-3.5" />,
                          tone: 'bg-emerald-50 text-emerald-600 dark:bg-emerald-500/15 dark:text-emerald-400',
                        },
                        {
                          title: '润色与写回复',
                          text: '帮我润色一段礼貌又清晰的微信回复',
                          icon: <MessageCircle className="h-3.5 w-3.5" />,
                          tone: 'bg-amber-50 text-amber-600 dark:bg-amber-500/15 dark:text-amber-400',
                        },
                        {
                          title: '长文提炼要点',
                          text: '帮我把一段长文字总结成几个核心要点',
                          icon: <FileText className="h-3.5 w-3.5" />,
                          tone: 'bg-sky-50 text-sky-600 dark:bg-sky-500/15 dark:text-sky-400',
                        },
                      ]
                    : [
                        {
                          title: '查看文件夹内容',
                          text: '帮我看看这个文件夹里现在有哪些文件',
                          icon: <FolderOpen className="h-3.5 w-3.5" />,
                          tone: 'bg-amber-50 text-amber-600 dark:bg-amber-500/15 dark:text-amber-400',
                        },
                        {
                          title: '按主题整理文档',
                          text: '帮我把文件夹里的文档按主题整理一下',
                          icon: <FileText className="h-3.5 w-3.5" />,
                          tone: 'bg-sky-50 text-sky-600 dark:bg-sky-500/15 dark:text-sky-400',
                        },
                        {
                          title: '总结资料要点',
                          text: '帮我总结这个文件夹里主要资料的核心内容',
                          icon: <Sparkles className="h-3.5 w-3.5" />,
                          tone: 'bg-indigo-50 text-indigo-600 dark:bg-indigo-500/15 dark:text-indigo-400',
                        },
                        {
                          title: '制定整理方案',
                          text: '帮我检查文件命名并给出整理建议（先不改动）',
                          icon: <Zap className="h-3.5 w-3.5" />,
                          tone: 'bg-emerald-50 text-emerald-600 dark:bg-emerald-500/15 dark:text-emerald-400',
                        },
                      ]
                  : isScoped
                    ? [
                        {
                          title: '',
                          text: '帮我看看这个文件夹里现在有哪些文件',
                          icon: <FolderOpen className="h-3.5 w-3.5" />,
                          tone: 'bg-amber-50 text-amber-600 dark:bg-amber-500/15 dark:text-amber-400',
                        },
                        {
                          title: '',
                          text: '帮我把文件夹里的文档按主题整理一下',
                          icon: <FileText className="h-3.5 w-3.5" />,
                          tone: 'bg-sky-50 text-sky-600 dark:bg-sky-500/15 dark:text-sky-400',
                        },
                        {
                          title: '',
                          text: '帮我写一份详细的周末旅行计划',
                          icon: <Sparkles className="h-3.5 w-3.5" />,
                          tone: 'bg-indigo-50 text-indigo-600 dark:bg-indigo-500/15 dark:text-indigo-400',
                        },
                        {
                          title: '',
                          text: '把我的零散笔记总结成清晰的清单',
                          icon: <Zap className="h-3.5 w-3.5" />,
                          tone: 'bg-emerald-50 text-emerald-600 dark:bg-emerald-500/15 dark:text-emerald-400',
                        },
                      ]
                    : [
                        {
                          title: '',
                          text: '总结当前工作区目录的结构和主要文件',
                          icon: <FolderOpen className="h-3.5 w-3.5" />,
                          tone: 'bg-amber-50 text-amber-600 dark:bg-amber-500/15 dark:text-amber-400',
                        },
                        {
                          title: '',
                          text: '检查当前目录的 Git 状态与最近提交记录',
                          icon: <Zap className="h-3.5 w-3.5" />,
                          tone: 'bg-emerald-50 text-emerald-600 dark:bg-emerald-500/15 dark:text-emerald-400',
                        },
                        {
                          title: '',
                          text: '帮我写一个自动整理当前目录文件的脚本',
                          icon: <Sparkles className="h-3.5 w-3.5" />,
                          tone: 'bg-indigo-50 text-indigo-600 dark:bg-indigo-500/15 dark:text-indigo-400',
                        },
                        {
                          title: '',
                          text: '分析当前项目中的配置文件并给出优化建议',
                          icon: <FileText className="h-3.5 w-3.5" />,
                          tone: 'bg-sky-50 text-sky-600 dark:bg-sky-500/15 dark:text-sky-400',
                        },
                      ]
                ).map((sample) => (
                  <button
                    key={sample.text}
                    onClick={() => handleSend(sample.text)}
                    className="group flex items-start gap-2.5 rounded-xl border border-slate-200 bg-white p-3 text-left text-xs leading-relaxed text-slate-700 shadow-xs transition duration-150 hover:-translate-y-0.5 hover:border-indigo-400 hover:text-indigo-700 hover:shadow-md dark:border-slate-800 dark:bg-slate-900/70 dark:text-slate-300 dark:hover:border-indigo-500/40 dark:hover:bg-slate-900 dark:hover:text-white"
                  >
                    <span
                      className={`mt-0.5 flex h-6 w-6 shrink-0 items-center justify-center rounded-lg ${sample.tone}`}
                    >
                      {sample.icon}
                    </span>
                    <span className="min-w-0 flex-1">
                      {sample.title ? (
                        <>
                          <span className="block font-semibold text-slate-800 group-hover:text-indigo-700 dark:text-slate-100 dark:group-hover:text-indigo-200">
                            {sample.title}
                          </span>
                          <span className="mt-0.5 block text-[11px] text-slate-500 dark:text-slate-400">
                            {sample.text}
                          </span>
                        </>
                      ) : (
                        sample.text
                      )}
                    </span>
                  </button>
                ))}
              </div>
            </div>
            )
          ) : (
            displayedMessages.map((msg, msgIdx) => {
              const isStreamingMsg = msg.id.startsWith('stream-');
              const isSearchMatch = searchMatchSet.has(msg.id);
              const isActiveMatch = activeSearchMatchId === msg.id;
              const curDay = hasMultipleDays ? getDayKey(msg.created_at) : '';
              const prevDay =
                hasMultipleDays && msgIdx > 0
                  ? getDayKey(displayedMessages[msgIdx - 1].created_at)
                  : '';
              const showDateDivider = Boolean(curDay && (msgIdx === 0 || curDay !== prevDay));
              return (
              <React.Fragment key={msg.id}>
              {showDateDivider && (
                <div className="flex items-center justify-center py-1">
                  <span className="rounded-full border border-slate-200/80 bg-white/85 px-3 py-0.5 text-[11px] font-medium text-slate-500 shadow-2xs dark:border-slate-800 dark:bg-slate-900/85 dark:text-slate-400">
                    {formatDateDivider(msg.created_at)}
                  </span>
                </div>
              )}
              <div
                ref={(el) => {
                  if (el) {
                    msgRefs.current.set(msg.id, el);
                  } else {
                    msgRefs.current.delete(msg.id);
                  }
                }}
                className={`flex rounded-2xl transition-all ${
                  msg.role === 'user' ? 'justify-end' : 'justify-start'
                } ${
                  isActiveMatch || highlightedMsgId === msg.id
                    ? 'bg-indigo-50/40 ring-2 ring-indigo-500 ring-offset-2 dark:bg-indigo-500/5 dark:ring-offset-slate-950'
                    : isSearchMatch
                      ? 'ring-1 ring-amber-400/70'
                      : ''
                }`}
              >
                {msg.role === 'user' ? (
                  <div className="group relative max-w-[88%] space-y-2 rounded-2xl rounded-tr-sm bg-gradient-to-br from-indigo-600 to-indigo-500 px-3.5 py-2.5 text-sm text-white shadow-sm shadow-indigo-500/15 sm:max-w-[82%] sm:px-4">
                    {msg.attachments && msg.attachments.length > 0 && (
                      <div className="flex flex-wrap gap-2">
                        {msg.attachments.map((att) =>
                          att.is_image ? (
                            <button
                              key={att.id}
                              type="button"
                              onClick={() =>
                                setLightboxImg({ url: apiUrl(att.url), name: att.name })
                              }
                              className="block cursor-zoom-in overflow-hidden rounded-xl border border-white/20 bg-black/15 transition hover:border-white/50"
                              title={`点击放大预览：${att.name}`}
                            >
                              <img
                                src={apiUrl(att.url)}
                                alt={att.name}
                                className="max-h-48 max-w-[220px] object-contain"
                              />
                            </button>
                          ) : (
                            <a
                              key={att.id}
                              href={apiUrl(att.url)}
                              target="_blank"
                              rel="noreferrer"
                              className="flex items-center gap-1.5 rounded-lg bg-white/15 px-2.5 py-1.5 text-xs text-white transition hover:bg-white/25"
                            >
                              <FileText className="h-3.5 w-3.5 shrink-0" />
                              <span className="max-w-[160px] truncate">{att.name}</span>
                              <span className="text-[10px] text-indigo-100/80">
                                {formatFileSize(att.size)}
                              </span>
                            </a>
                          )
                        )}
                      </div>
                    )}
                    {msg.content && <div className="whitespace-pre-wrap">{msg.content}</div>}
                    {(msg.content || msg.created_at) && (
                      <div className="flex items-center justify-end gap-2 pt-0.5 text-[10px] text-indigo-100/75 sm:opacity-0 sm:transition-opacity sm:group-hover:opacity-100">
                        {msg.created_at && (
                          <span className="mr-auto tabular-nums">{formatMsgTime(msg.created_at)}</span>
                        )}
                        {!streaming && msg.content && (
                          <button
                            type="button"
                            onClick={() => {
                              setInput(msg.content);
                              setSlashDismissed(true);
                              requestAnimationFrame(() => {
                                const el = textareaRef.current;
                                if (el) {
                                  el.focus();
                                  el.setSelectionRange(el.value.length, el.value.length);
                                }
                              });
                            }}
                            title="填入输入框编辑并重发"
                            className="inline-flex items-center gap-1 rounded-md px-1.5 py-0.5 text-[11px] font-medium text-indigo-100/85 transition hover:bg-white/15 hover:text-white"
                          >
                            <Pencil className="h-3 w-3 shrink-0" />
                            <span>编辑</span>
                          </button>
                        )}
                        {msg.content && (
                          <CopyButton
                            text={msg.content}
                            label="复制"
                            copiedLabel="已复制"
                            title="复制消息"
                            className="text-indigo-100/85 hover:bg-white/15 hover:text-white"
                          />
                        )}
                      </div>
                    )}
                  </div>
                ) : (
                  <div className="flex w-full max-w-full items-start gap-2.5 sm:max-w-[92%]">
                    <div className="mt-0.5 hidden h-7 w-7 shrink-0 items-center justify-center rounded-xl border border-slate-200/90 bg-white p-1 shadow-2xs sm:flex dark:border-slate-700/80 dark:bg-slate-900">
                      <img
                        src="./icon.png"
                        alt="Antigravity"
                        className="h-full w-full object-contain"
                      />
                    </div>
                    <div
                      className={`min-w-0 flex-1 rounded-2xl border bg-white p-3.5 text-sm text-slate-800 shadow-xs transition-colors sm:p-4 dark:bg-slate-900/80 dark:text-slate-100 ${
                        isStreamingMsg
                          ? 'border-indigo-200/90 dark:border-indigo-500/35'
                          : 'border-slate-200 dark:border-slate-800/90'
                      }`}
                    >
                    {!isNovice && msg.thinking && (
                      <ThinkingBlock
                        thinking={msg.thinking}
                        isStreaming={isStreamingMsg}
                        hasContent={Boolean(msg.content)}
                      />
                    )}

                    {!isNovice && msg.tool_calls && msg.tool_calls.length > 0 && (
                      <ToolCallsGroup
                        toolCalls={msg.tool_calls}
                        isStreaming={isStreamingMsg}
                      />
                    )}

                    {(() => {
                      const noviceAct =
                        isNovice && isStreamingMsg && !msg.error
                          ? describeNoviceActivity(msg, stopping)
                          : null;
                      if (msg.content) {
                        return (
                          <>
                            <div className="chat-markdown min-w-0 overflow-x-auto">
                              <ReactMarkdown
                                remarkPlugins={[remarkGfm]}
                                urlTransform={markdownUrlTransform}
                                components={markdownComponents}
                              >
                                {msg.content}
                              </ReactMarkdown>
                            </div>
                            {isStreamingMsg && !msg.error && (
                              <div className="mt-2.5 flex items-center gap-1.5 text-[11px] text-indigo-500/90 dark:text-indigo-400/90">
                                <span className="inline-flex items-center gap-0.5">
                                  <span className="ui-dot-bounce h-1 w-1 rounded-full bg-current" />
                                  <span className="ui-dot-bounce ui-dot-delay-1 h-1 w-1 rounded-full bg-current" />
                                  <span className="ui-dot-bounce ui-dot-delay-2 h-1 w-1 rounded-full bg-current" />
                                </span>
                                {isNovice && noviceAct ? (
                                  <span>
                                    {stopping
                                      ? '正在停止…'
                                      : noviceAct.hasRunningTool
                                        ? noviceAct.text
                                        : '正在输入中…'}
                                  </span>
                                ) : (
                                  <span>
                                    {stopping
                                      ? '正在停止当前任务...'
                                      : `正在生成回复... · 已耗时 ${formatElapsed(streamElapsedSec)}`}
                                  </span>
                                )}
                              </div>
                            )}
                          </>
                        );
                      }
                      if (isStreamingMsg && !msg.error) {
                        if (isNovice && noviceAct) {
                          return (
                            <div className="flex flex-wrap items-center gap-2 text-xs text-slate-600 dark:text-slate-300">
                              <span className="inline-flex items-center gap-1 text-indigo-500 dark:text-indigo-400">
                                <span className="ui-dot-bounce h-1.5 w-1.5 rounded-full bg-current" />
                                <span className="ui-dot-bounce ui-dot-delay-1 h-1.5 w-1.5 rounded-full bg-current" />
                                <span className="ui-dot-bounce ui-dot-delay-2 h-1.5 w-1.5 rounded-full bg-current" />
                              </span>
                              <span>{noviceAct.text}</span>
                              {noviceAct.completedCount > 0 && (
                                <span className="rounded-full bg-emerald-50 px-2 py-0.5 text-[10px] font-medium text-emerald-700 tabular-nums dark:bg-emerald-500/15 dark:text-emerald-300">
                                  已处理 {noviceAct.completedCount} 步
                                </span>
                              )}
                              {streamElapsedSec >= 4 && (
                                <span className="text-[11px] text-slate-400 tabular-nums dark:text-slate-500">
                                  · 已用 {formatChineseElapsed(streamElapsedSec)}
                                </span>
                              )}
                            </div>
                          );
                        }
                        return (
                          <div className="flex items-center gap-2 text-xs text-slate-500 dark:text-slate-400">
                            <span className="inline-flex items-center gap-1 text-indigo-500 dark:text-indigo-400">
                              <span className="ui-dot-bounce h-1.5 w-1.5 rounded-full bg-current" />
                              <span className="ui-dot-bounce ui-dot-delay-1 h-1.5 w-1.5 rounded-full bg-current" />
                              <span className="ui-dot-bounce ui-dot-delay-2 h-1.5 w-1.5 rounded-full bg-current" />
                            </span>
                            <span>
                              {stopping
                                ? '正在停止当前任务...'
                                : `Antigravity 正在思考与执行... · 已耗时 ${formatElapsed(streamElapsedSec)}`}
                            </span>
                          </div>
                        );
                      }
                      if (
                        isNovice &&
                        !isStreamingMsg &&
                        !msg.error &&
                        msg.tool_calls &&
                        msg.tool_calls.length > 0
                      ) {
                        return (
                          <div className="flex items-center gap-1.5 text-xs text-emerald-700 dark:text-emerald-300">
                            <CheckCircle2 className="h-4 w-4 shrink-0" />
                            <span>已完成相关操作。</span>
                          </div>
                        );
                      }
                      return null;
                    })()}

                    {msg.error && (
                      <div className="mt-3 rounded-xl border border-rose-200 bg-rose-50 px-3 py-2 text-xs text-rose-700 dark:border-rose-500/30 dark:bg-rose-500/10 dark:text-rose-300">
                        <div className="font-mono whitespace-pre-wrap">{msg.error}</div>
                        {isAdmin &&
                          (msg.error.includes('Authentication required') ||
                            msg.error.includes('-32000') ||
                            msg.error.includes('尚未登录')) && (
                          <div className="mt-2.5 flex flex-wrap items-center gap-2">
                            <button
                              type="button"
                              onClick={onGoToTerminal}
                              className="inline-flex items-center gap-1.5 rounded-lg bg-rose-600 px-3 py-1.5 text-xs font-medium text-white transition hover:bg-rose-500 dark:bg-rose-500 dark:hover:bg-rose-400"
                            >
                              <Terminal className="h-3.5 w-3.5" />
                              <span>前往内置终端登录</span>
                            </button>
                          </div>
                        )}
                        {isAdmin && msg.error.includes('网络或代理抖动') && (
                          <div className="mt-2.5 flex flex-wrap items-center gap-2">
                            <button
                              type="button"
                              onClick={onGoToSettings}
                              className="inline-flex items-center gap-1.5 rounded-lg border border-rose-300 bg-white px-3 py-1.5 text-xs font-medium text-rose-700 transition hover:bg-rose-100 dark:border-rose-500/40 dark:bg-slate-900 dark:text-rose-200 dark:hover:bg-rose-500/20"
                            >
                              <span>检查代理设置</span>
                            </button>
                          </div>
                        )}
                      </div>
                    )}

                    {((!isNovice && msg.usage) || (!isStreamingMsg && (msg.content || msg.error))) && (
                      <div className="mt-3 flex flex-wrap items-center gap-x-3 gap-y-1 border-t border-slate-200 pt-2 text-[11px] text-slate-400 dark:border-slate-800/80 dark:text-slate-500">
                        {!isStreamingMsg && msg.created_at && (
                          <span className="tabular-nums">{formatMsgTime(msg.created_at)}</span>
                        )}
                        {!isNovice && msg.usage && (
                          <>
                            <span>输入: {msg.usage.input_tokens ?? 0}</span>
                            <span>输出: {msg.usage.output_tokens ?? 0}</span>
                            <span>总计: {msg.usage.total_tokens ?? 0} tokens</span>
                          </>
                        )}
                        <div className="ml-auto flex items-center gap-1">
                          {!streaming &&
                            !isStreamingMsg &&
                            msgIdx === displayedMessages.length - 1 &&
                            (() => {
                              let lastUser: ChatMessage | undefined;
                              for (let i = msgIdx - 1; i >= 0; i--) {
                                if (displayedMessages[i].role === 'user') {
                                  lastUser = displayedMessages[i];
                                  break;
                                }
                              }
                              if (!lastUser || (!lastUser.content && !lastUser.attachments?.length)) {
                                return null;
                              }
                              const retryTarget = lastUser;
                              return (
                                <button
                                  type="button"
                                  onClick={() =>
                                    void handleSend(
                                      retryTarget.content,
                                      retryTarget.attachments
                                    )
                                  }
                                  title="使用上一条提问重新生成回复"
                                  className="inline-flex items-center gap-1 rounded-md px-1.5 py-0.5 text-[11px] font-medium text-slate-500 transition hover:bg-slate-100 hover:text-indigo-600 dark:text-slate-400 dark:hover:bg-slate-800 dark:hover:text-indigo-300"
                                >
                                  <RotateCcw className="h-3 w-3 shrink-0" />
                                  <span>重新生成</span>
                                </button>
                              );
                            })()}
                          {!isStreamingMsg && msg.content && (
                            <CopyButton
                              text={msg.content}
                              label="复制回答"
                              copiedLabel="已复制回答"
                              title="复制完整回答"
                              className="text-slate-500 hover:bg-slate-100 hover:text-slate-800 dark:text-slate-400 dark:hover:bg-slate-800 dark:hover:text-slate-100"
                            />
                          )}
                        </div>
                      </div>
                    )}
                    </div>
                  </div>
                )}
              </div>
              </React.Fragment>
              );
            })
          )}

          {/* Interactive ACP Permission Approval Cards */}
          {pendingPerms.map((perm) => (
            <PermissionCard
              key={perm.request_id}
              perm={perm}
              isNovice={isNovice}
              busy={submittingPermId === perm.request_id}
              onDecide={handlePermissionDecision}
            />
          ))}

          <div ref={bottomRef} />
        </div>
        </div>

        {/* Floating scroll-to-bottom button */}
        {showScrollBottom && (
          <button
            type="button"
            onClick={() => scrollToBottom('smooth')}
            aria-label="回到底部"
            className={`ui-fade-up absolute right-4 bottom-3 z-20 flex items-center gap-1.5 rounded-full border px-3 py-1.5 text-xs font-medium shadow-md backdrop-blur transition sm:right-6 ${
              streaming
                ? 'border-indigo-300 bg-indigo-600 text-white hover:bg-indigo-500 dark:border-indigo-500/60 dark:bg-indigo-500 dark:hover:bg-indigo-400'
                : 'border-slate-200 bg-white/95 text-slate-700 hover:border-indigo-300 hover:text-indigo-600 dark:border-slate-700 dark:bg-slate-900/95 dark:text-slate-200 dark:hover:border-indigo-500/60 dark:hover:text-indigo-300'
            }`}
          >
            {streaming && (
              <span className="h-1.5 w-1.5 animate-pulse rounded-full bg-white" />
            )}
            <ArrowDown className="h-3.5 w-3.5" />
            <span>{streaming ? '正在生成 · 回到底部' : '回到底部'}</span>
          </button>
        )}
      </div>

      {/* File link open feedback toast */}
      {fileToast && (
        <div className="shrink-0 px-3 pb-1.5 sm:px-4">
          <div
            className={`mx-auto flex max-w-4xl items-center justify-between gap-2 rounded-xl border px-3 py-1.5 text-xs ${
              fileToast.ok
                ? 'border-emerald-200 bg-emerald-50 text-emerald-700 dark:border-emerald-500/30 dark:bg-emerald-500/10 dark:text-emerald-300'
                : 'border-amber-200 bg-amber-50 text-amber-800 dark:border-amber-500/30 dark:bg-amber-500/10 dark:text-amber-300'
            }`}
          >
            <span className="truncate font-mono">{fileToast.text}</span>
            <button
              type="button"
              onClick={() => setFileToast(null)}
              className="shrink-0 opacity-70 hover:opacity-100"
            >
              <X className="h-3.5 w-3.5" />
            </button>
          </div>
        </div>
      )}

      {/* Reconnecting notice banner (background run stays alive) */}
      {streaming && reconnecting && (
        <div className="shrink-0 px-3 pb-1.5 sm:px-4">
          <div className="mx-auto flex max-w-4xl items-center justify-between gap-2 rounded-xl border border-amber-200 bg-amber-50 px-3 py-1.5 text-xs text-amber-800 dark:border-amber-500/30 dark:bg-amber-500/10 dark:text-amber-200">
            <div className="flex min-w-0 items-center gap-2">
              <Loader2 className="h-3.5 w-3.5 shrink-0 animate-spin" />
              <span className="truncate">网络暂时中断，后台任务仍在运行，正在自动重连...</span>
            </div>
            <button
              type="button"
              onClick={() => wakeReconnectRef.current?.()}
              className="shrink-0 rounded-lg bg-amber-200/70 px-2.5 py-0.5 font-medium text-amber-900 transition hover:bg-amber-200 dark:bg-amber-500/20 dark:text-amber-100 dark:hover:bg-amber-500/30"
            >
              立即重连
            </button>
          </div>
        </div>
      )}

      {/* Input composer with floating path pills, unified '+' menu, model/effort & permission popovers */}
      <div className="shrink-0 border-t border-slate-200/80 bg-slate-50/90 px-2.5 pt-2 pb-[max(0.625rem,env(safe-area-inset-bottom))] backdrop-blur sm:px-4 sm:pt-2.5 sm:pb-4 dark:border-slate-800/80 dark:bg-slate-950/90">
        <div
          ref={composerAreaRef}
          className="relative mx-auto max-w-4xl"
          onDragOver={(e) => {
            e.preventDefault();
            setDragOver(true);
          }}
          onDragLeave={(e) => {
            if (!e.currentTarget.contains(e.relatedTarget as Node | null)) {
              setDragOver(false);
            }
          }}
          onDrop={handleDrop}
        >
          {/* Floating Workspace & Extra Dirs Pill Row (above composer) */}
          <div className="mb-2 flex items-center gap-1.5 overflow-x-auto px-0.5 py-0.5 [scrollbar-width:none] [&::-webkit-scrollbar]:hidden">
            {isNovice ? (
              isNoWorkspace ? (
                <>
                  <span
                    className="flex shrink-0 items-center gap-1.5 rounded-full border border-indigo-200/80 bg-indigo-50/70 px-2.5 py-1 text-xs font-medium text-indigo-700 shadow-2xs dark:border-indigo-500/30 dark:bg-indigo-500/15 dark:text-indigo-200"
                    title="纯对话模式：不访问本地或 NAS 文件夹"
                  >
                    <MessageCircle className="h-3.5 w-3.5 shrink-0" />
                    <span>无工作区 · 纯对话</span>
                  </span>
                  <button
                    type="button"
                    onClick={() => {
                      setOpenMenu(null);
                      if (isScoped) setScopedPickerOpen(true);
                      else setPickerMode('workspace');
                    }}
                    className="flex shrink-0 items-center gap-1 rounded-full border border-slate-200 bg-white px-2.5 py-1 text-xs text-slate-500 shadow-2xs transition hover:border-amber-300 hover:text-amber-700 dark:border-slate-800 dark:bg-slate-900 dark:text-slate-400 dark:hover:border-amber-500/50 dark:hover:text-amber-300"
                    title="关联一个 NAS 文件夹以便 AI 协助查看和整理"
                  >
                    <Plus className="h-3.5 w-3.5 shrink-0" />
                    <span>关联文件夹</span>
                  </button>
                </>
              ) : (
                <>
                  <button
                    type="button"
                    onClick={() => {
                      setOpenMenu(null);
                      if (isScoped) setScopedPickerOpen(true);
                      else setPickerMode('workspace');
                    }}
                    className="flex shrink-0 items-center gap-1.5 rounded-full border border-slate-200 bg-white px-2.5 py-1 text-xs text-slate-700 shadow-2xs transition hover:border-amber-400/70 sm:px-3 dark:border-slate-800 dark:bg-slate-900 dark:text-slate-200 dark:hover:border-amber-500/60"
                    title="点击更换工作文件夹"
                  >
                    <FolderOpen className="h-3.5 w-3.5 shrink-0 text-amber-500 dark:text-amber-400" />
                    <span className="max-w-[200px] truncate font-medium sm:max-w-[300px]">
                      {friendlyWorkspaceName}
                    </span>
                    <ChevronDown className="h-3 w-3 shrink-0 text-slate-400" />
                  </button>
                  {activeNovicePreset === 'chat' && (
                    <button
                      type="button"
                      onClick={() => {
                        setPendingNoWorkspace(true);
                        setFilesDrawerOpen(false);
                        if (session) void updateMeta({ no_workspace: true });
                      }}
                      className="flex shrink-0 items-center gap-1 rounded-full border border-slate-200 bg-white px-2.5 py-1 text-xs text-slate-500 shadow-2xs transition hover:border-indigo-300 hover:text-indigo-600 dark:border-slate-800 dark:bg-slate-900 dark:text-slate-400 dark:hover:border-indigo-500/50 dark:hover:text-indigo-300"
                      title="解除文件夹关联，切回无工作区纯对话模式"
                    >
                      <X className="h-3 w-3 shrink-0" />
                      <span>取消关联</span>
                    </button>
                  )}
                </>
              )
            ) : isScoped ? (
              <button
                type="button"
                onClick={() => {
                  setOpenMenu(null);
                  setScopedPickerOpen(true);
                }}
                className="flex shrink-0 items-center gap-1.5 rounded-full border border-slate-200 bg-white px-2.5 py-1 text-xs text-slate-700 shadow-2xs transition hover:border-indigo-400/70 sm:px-3 dark:border-slate-800 dark:bg-slate-900 dark:text-slate-200 dark:hover:border-indigo-500/60"
                title="点击切换或新建工作文件夹"
              >
                <FolderOpen className="h-3.5 w-3.5 shrink-0 text-amber-500 dark:text-amber-400" />
                <span className="max-w-[200px] truncate font-medium sm:max-w-[300px]">
                  {workspaceLabel}
                </span>
                <ChevronDown className="h-3 w-3 shrink-0 text-slate-400" />
              </button>
            ) : (
              <>
                <button
                  type="button"
                  onClick={() => {
                    setOpenMenu(null);
                    setPickerMode('workspace');
                  }}
                  className="flex shrink-0 items-center gap-1.5 rounded-full border border-slate-200 bg-white px-2.5 py-1 text-xs text-slate-700 shadow-2xs transition hover:border-indigo-400/70 sm:px-3 dark:border-slate-800 dark:bg-slate-900 dark:text-slate-200 dark:hover:border-indigo-500/60"
                  title={`切换工作区目录 (cwd): ${workspace}`}
                >
                  <FolderOpen className="h-3.5 w-3.5 shrink-0 text-amber-500 dark:text-amber-400" />
                  <span className="max-w-[175px] truncate font-mono sm:max-w-[280px]">
                    {workspace}
                  </span>
                  <ChevronDown className="h-3 w-3 shrink-0 text-slate-400" />
                </button>

                {extraDirs.map((dir) => (
                  <span
                    key={dir}
                    className="flex shrink-0 items-center gap-1 rounded-full border border-slate-200 bg-white px-2.5 py-1 font-mono text-[11px] text-slate-700 shadow-2xs dark:border-slate-800 dark:bg-slate-900 dark:text-slate-300"
                    title={dir}
                  >
                    <span className="max-w-[120px] truncate sm:max-w-[160px]">+ {dir}</span>
                    <button
                      type="button"
                      onClick={() =>
                        updateMeta({ extra_dirs: extraDirs.filter((d) => d !== dir) })
                      }
                      className="rounded-full p-0.5 text-slate-400 transition hover:bg-slate-100 hover:text-rose-500 dark:hover:bg-slate-800"
                      title="移除附加目录"
                    >
                      <X className="h-3 w-3" />
                    </button>
                  </span>
                ))}

                <button
                  type="button"
                  onClick={() => {
                    setOpenMenu(null);
                    setPickerMode('extra');
                  }}
                  className="flex shrink-0 items-center gap-1 rounded-full border border-slate-200 bg-white px-2.5 py-1 text-xs text-slate-500 shadow-2xs transition hover:border-indigo-400/70 hover:text-indigo-600 sm:px-3 dark:border-slate-800 dark:bg-slate-900 dark:text-slate-400 dark:hover:border-slate-600 dark:hover:text-slate-200"
                  title="添加附加上下文目录 (--add-dir)"
                >
                  <Plus className="h-3.5 w-3.5 shrink-0" />
                  <span>附加目录</span>
                </button>
              </>
            )}
          </div>

          {/* Hidden file input (supports images, logs, docs, code, etc.) */}
          <input
            ref={fileInputRef}
            type="file"
            multiple
            className="hidden"
            onChange={(e) => {
              if (e.target.files) handleUploadFiles(e.target.files);
              e.target.value = '';
            }}
          />

          {/* Main Composer Card (anchor for mobile-safe popovers) */}
          <div
            className={`relative rounded-2xl border bg-white p-2.5 shadow-sm transition sm:p-3 dark:bg-slate-900 ${
              dragOver
                ? 'border-indigo-500 ring-2 ring-indigo-500/20'
                : 'border-slate-200 focus-within:border-indigo-400 focus-within:ring-2 focus-within:ring-indigo-500/10 dark:border-slate-700/80 dark:focus-within:border-indigo-500/70'
            }`}
          >
            {dragOver && (
              <div className="pointer-events-none absolute inset-0 z-40 flex flex-col items-center justify-center gap-1 rounded-2xl border-2 border-dashed border-indigo-400 bg-indigo-50/92 text-indigo-700 backdrop-blur-[2px] dark:border-indigo-400/80 dark:bg-indigo-950/88 dark:text-indigo-200">
                <Paperclip className="h-5 w-5" />
                <span className="text-xs font-semibold">松开以上传文件（单文件 ≤ 20MB）</span>
              </div>
            )}

            {/* Floating Slash Command Picker */}
            {slashOpen && filteredCommands.length > 0 && (
              <div
                ref={slashPopoverRef}
                className="ui-pop-in absolute right-0 bottom-full left-0 z-30 mb-2 max-h-64 overflow-y-auto rounded-2xl border border-slate-200 bg-white p-1.5 shadow-xl dark:border-slate-700 dark:bg-slate-900"
              >
                <div className="flex items-center justify-between px-2.5 py-1 text-[11px] font-medium text-slate-400">
                  <span>快捷 CLI 命令（方向键选择，Enter 填入）</span>
                  <button
                    type="button"
                    onClick={() => {
                      setSlashManualOpen(false);
                      setSlashDismissed(true);
                    }}
                    className="rounded p-0.5 hover:bg-slate-100 hover:text-slate-600 dark:hover:bg-slate-800"
                  >
                    <X className="h-3.5 w-3.5" />
                  </button>
                </div>
                <div className="space-y-0.5">
                  {filteredCommands.map((item, idx) => (
                    <button
                      type="button"
                      key={item.cmd}
                      onMouseDown={(e) => {
                        e.preventDefault();
                        applySlashCommand(item.cmd);
                      }}
                      className={`flex w-full items-center justify-between gap-3 rounded-xl px-2.5 py-1.5 text-left text-xs transition ${
                        idx === slashIndex
                          ? 'bg-indigo-50 text-indigo-700 dark:bg-indigo-500/20 dark:text-indigo-200'
                          : 'text-slate-700 hover:bg-slate-100 dark:text-slate-200 dark:hover:bg-slate-800/70'
                      }`}
                    >
                      <span className="font-mono font-semibold text-indigo-600 dark:text-indigo-400">
                        {item.cmd}
                      </span>
                      <span className="truncate text-[11px] text-slate-500 dark:text-slate-400">
                        {item.desc}
                      </span>
                    </button>
                  ))}
                </div>
              </div>
            )}

            {/* Unified [+] Menu Popover (File Upload / Slash Command) — expert mode only */}
            {!isNovice && openMenu === 'plus' && (
              <div className="ui-pop-in absolute bottom-full left-0 z-30 mb-2 w-56 max-w-[calc(100vw-1.5rem)] rounded-2xl border border-slate-200 bg-white p-1.5 shadow-xl dark:border-slate-700 dark:bg-slate-900">
                <button
                  type="button"
                  disabled={streaming}
                  onClick={() => {
                    setOpenMenu(null);
                    fileInputRef.current?.click();
                  }}
                  className="flex w-full items-center gap-2.5 rounded-xl px-2.5 py-2 text-left text-xs transition hover:bg-slate-100 disabled:opacity-40 dark:hover:bg-slate-800"
                >
                  <span className="flex h-7 w-7 shrink-0 items-center justify-center rounded-lg bg-emerald-50 text-emerald-600 dark:bg-emerald-500/15 dark:text-emerald-400">
                    <Paperclip className="h-4 w-4" />
                  </span>
                  <div className="min-w-0">
                    <div className="font-medium text-slate-800 dark:text-slate-100">上传文件</div>
                    <div className="truncate text-[11px] text-slate-400">图片、日志、文档、代码 (≤20MB)</div>
                  </div>
                </button>

                <div className="my-1 border-t border-slate-100 dark:border-slate-800" />

                <button
                  type="button"
                  disabled={streaming}
                  onClick={() => {
                    setOpenMenu(null);
                    setSlashDismissed(false);
                    setSlashManualOpen(true);
                    requestAnimationFrame(() => textareaRef.current?.focus());
                  }}
                  className="flex w-full items-center gap-2.5 rounded-xl px-2.5 py-2 text-left text-xs transition hover:bg-slate-100 disabled:opacity-40 dark:hover:bg-slate-800"
                >
                  <span className="flex h-7 w-7 shrink-0 items-center justify-center rounded-lg bg-indigo-50 text-indigo-600 dark:bg-indigo-500/15 dark:text-indigo-400">
                    <Slash className="h-3.5 w-3.5" />
                  </span>
                  <div className="min-w-0">
                    <div className="font-medium text-slate-800 dark:text-slate-100">快捷命令</div>
                    <div className="truncate text-[11px] text-slate-400">选择 Antigravity CLI 命令</div>
                  </div>
                </button>

                <div className="my-1 border-t border-slate-100 dark:border-slate-800" />

                <button
                  type="button"
                  disabled={streaming}
                  onClick={() => {
                    setAddingTpl(false);
                    setOpenMenu('prompts');
                  }}
                  className="flex w-full items-center gap-2.5 rounded-xl px-2.5 py-2 text-left text-xs transition hover:bg-slate-100 disabled:opacity-40 dark:hover:bg-slate-800"
                >
                  <span className="flex h-7 w-7 shrink-0 items-center justify-center rounded-lg bg-amber-50 text-amber-600 dark:bg-amber-500/15 dark:text-amber-400">
                    <Bookmark className="h-3.5 w-3.5" />
                  </span>
                  <div className="min-w-0">
                    <div className="font-medium text-slate-800 dark:text-slate-100">提示词模板</div>
                    <div className="truncate text-[11px] text-slate-400">插入常用指令或自定义模板</div>
                  </div>
                </button>
              </div>
            )}

            {/* Prompt Templates Library Popover — expert mode only */}
            {!isNovice && openMenu === 'prompts' && (
              <div className="ui-pop-in absolute bottom-full left-0 z-30 mb-2 w-80 max-w-[calc(100vw-1.5rem)] rounded-2xl border border-slate-200 bg-white p-2 shadow-xl dark:border-slate-700 dark:bg-slate-900">
                <div className="mb-1.5 flex items-center justify-between px-1.5">
                  <div className="flex items-center gap-1.5 text-xs font-semibold text-slate-800 dark:text-slate-100">
                    <Bookmark className="h-3.5 w-3.5 text-amber-500" />
                    <span>提示词模板</span>
                  </div>
                  <div className="flex items-center gap-1">
                    <button
                      type="button"
                      onClick={() => setAddingTpl((v) => !v)}
                      className="rounded-md px-2 py-0.5 text-[11px] font-medium text-indigo-600 transition hover:bg-indigo-50 dark:text-indigo-400 dark:hover:bg-indigo-500/15"
                    >
                      {addingTpl ? '取消' : '+ 新建模板'}
                    </button>
                    <button
                      type="button"
                      onClick={() => setOpenMenu(null)}
                      aria-label="关闭模板菜单"
                      className="rounded p-0.5 text-slate-400 hover:bg-slate-100 hover:text-slate-600 dark:hover:bg-slate-800"
                    >
                      <X className="h-3.5 w-3.5" />
                    </button>
                  </div>
                </div>

                {addingTpl && (
                  <form
                    onSubmit={handleAddTemplate}
                    className="mb-2 space-y-2 rounded-xl border border-slate-200 bg-slate-50 p-2.5 dark:border-slate-800 dark:bg-slate-950/70"
                  >
                    <input
                      type="text"
                      value={newTplTitle}
                      onChange={(e) => setNewTplTitle(e.target.value)}
                      placeholder="模板标题（如：排查内存占用）"
                      maxLength={40}
                      className="w-full rounded-lg border border-slate-300 bg-white px-2.5 py-1 text-xs text-slate-900 focus:border-indigo-500 focus:outline-none dark:border-slate-700 dark:bg-slate-900 dark:text-white"
                    />
                    <textarea
                      rows={3}
                      value={newTplContent}
                      onChange={(e) => setNewTplContent(e.target.value)}
                      placeholder="输入模板提示词内容..."
                      className="w-full resize-none rounded-lg border border-slate-300 bg-white px-2.5 py-1.5 text-xs text-slate-900 focus:border-indigo-500 focus:outline-none dark:border-slate-700 dark:bg-slate-900 dark:text-white"
                    />
                    <div className="flex justify-end">
                      <button
                        type="submit"
                        disabled={!newTplTitle.trim() || !newTplContent.trim()}
                        className="rounded-lg bg-indigo-600 px-3 py-1 text-[11px] font-medium text-white transition hover:bg-indigo-500 disabled:opacity-40"
                      >
                        保存模板
                      </button>
                    </div>
                  </form>
                )}

                <div className="max-h-64 space-y-1 overflow-y-auto pr-0.5">
                  {[...DEFAULT_PROMPT_TEMPLATES, ...customTemplates].map((tpl) => (
                    <div
                      key={tpl.id}
                      className="group flex items-start gap-1.5 rounded-xl border border-transparent p-2 transition hover:border-slate-200 hover:bg-slate-50 dark:hover:border-slate-800 dark:hover:bg-slate-800/60"
                    >
                      <button
                        type="button"
                        onClick={() => handleInsertTemplate(tpl.content)}
                        className="min-w-0 flex-1 text-left"
                      >
                        <div className="flex items-center gap-1.5 text-xs font-medium text-slate-800 dark:text-slate-100">
                          <span className="truncate">{tpl.title}</span>
                          {tpl.builtin && (
                            <span className="shrink-0 rounded bg-slate-100 px-1 py-0.5 text-[9px] font-normal text-slate-500 dark:bg-slate-800 dark:text-slate-400">
                              内置
                            </span>
                          )}
                        </div>
                        <div className="mt-0.5 line-clamp-2 text-[11px] leading-snug text-slate-500 dark:text-slate-400">
                          {tpl.content}
                        </div>
                      </button>
                      {!tpl.builtin && (
                        <button
                          type="button"
                          onClick={() => handleDeleteTemplate(tpl.id)}
                          title="删除模板"
                          aria-label={`删除模板 ${tpl.title}`}
                          className="shrink-0 rounded p-1 text-slate-400 transition hover:bg-rose-50 hover:text-rose-500 dark:hover:bg-rose-500/15"
                        >
                          <Trash2 className="h-3.5 w-3.5" />
                        </button>
                      )}
                    </div>
                  ))}
                </div>
              </div>
            )}

            {/* Two-level Model -> Thinking Effort Cascading Menu — expert mode only */}
            {!isNovice && (
              <ModelEffortMenu
                open={openMenu === 'model'}
                placement="top"
                model={model}
                effort={effort}
                models={models}
                usage={usage}
                usageLoading={usageLoading}
                onSelect={(nextModel, nextEffort) => {
                  void updateMeta({ model: nextModel, effort: nextEffort });
                }}
                onClose={() => setOpenMenu(null)}
                onRefreshModels={onRefreshModels}
                onRefreshUsage={onRefreshUsage}
              />
            )}

            {/* Permission Mode Popover (full-width on mobile, right-aligned w-64 on sm+) — expert mode only */}
            {!isNovice && openMenu === 'perm' && (
              <div className="ui-pop-in absolute right-0 bottom-full left-0 z-30 mb-2 space-y-0.5 rounded-2xl border border-slate-200 bg-white p-1.5 shadow-xl sm:left-auto sm:w-64 dark:border-slate-700 dark:bg-slate-900">
                {visiblePermissionOptions.map((opt) => {
                  const active = permMode === opt.value;
                  return (
                    <React.Fragment key={opt.value}>
                      {opt.danger && (
                        <div className="my-1 border-t border-slate-100 dark:border-slate-800" />
                      )}
                      <button
                        type="button"
                        onClick={() => {
                          updateMeta({ permission_mode: opt.value });
                          setOpenMenu(null);
                        }}
                        className={`flex w-full items-start justify-between gap-2 rounded-xl px-2.5 py-2 text-left text-xs transition ${
                          active
                            ? opt.danger
                              ? 'bg-amber-50 text-amber-800 dark:bg-amber-500/15 dark:text-amber-300'
                              : opt.safeAuto
                                ? 'bg-emerald-50 text-emerald-700 dark:bg-emerald-500/15 dark:text-emerald-300'
                                : 'bg-indigo-50 text-indigo-700 dark:bg-indigo-500/15 dark:text-indigo-300'
                            : 'hover:bg-slate-100 dark:hover:bg-slate-800'
                        }`}
                      >
                        <div className="min-w-0">
                          <div
                            className={`font-medium ${
                              opt.danger
                                ? 'text-amber-700 dark:text-amber-400'
                                : opt.safeAuto
                                  ? active
                                    ? 'text-emerald-700 dark:text-emerald-300'
                                    : 'text-emerald-700/90 dark:text-emerald-400'
                                  : active
                                    ? 'text-indigo-700 dark:text-indigo-300'
                                    : 'text-slate-800 dark:text-slate-100'
                            }`}
                          >
                            {opt.label}
                          </div>
                          <div className="mt-0.5 text-[11px] text-slate-400">{opt.desc}</div>
                        </div>
                        {active && <Check className="mt-0.5 h-3.5 w-3.5 shrink-0" />}
                      </button>
                    </React.Fragment>
                  );
                })}
              </div>
            )}

            {/* Pending attachments preview strip */}
            {(pendingAttachments.length > 0 || uploadingCount > 0 || uploadError) && (
              <div className="mb-2 flex flex-wrap items-center gap-2 border-b border-slate-100 pb-2 dark:border-slate-800">
                {pendingAttachments.map((att) =>
                  att.is_image ? (
                    <div
                      key={att.id}
                      className="group relative h-14 w-14 overflow-hidden rounded-xl border border-slate-200 bg-slate-100 dark:border-slate-700 dark:bg-slate-900"
                      title={att.name}
                    >
                      <img
                        src={apiUrl(att.url)}
                        alt={att.name}
                        className="h-full w-full object-cover"
                      />
                      <button
                        type="button"
                        onClick={() => handleRemoveAttachment(att.id)}
                        className="absolute top-0.5 right-0.5 rounded-full bg-black/65 p-0.5 text-white hover:bg-rose-600"
                        title="移除图片"
                      >
                        <X className="h-3 w-3" />
                      </button>
                    </div>
                  ) : (
                    <div
                      key={att.id}
                      className="flex items-center gap-1.5 rounded-xl border border-slate-200 bg-slate-50 px-2.5 py-1.5 text-xs text-slate-700 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-200"
                    >
                      <FileText className="h-3.5 w-3.5 shrink-0 text-indigo-500" />
                      <span className="max-w-[140px] truncate">{att.name}</span>
                      <span className="text-[10px] text-slate-400">
                        {formatFileSize(att.size)}
                      </span>
                      <button
                        type="button"
                        onClick={() => handleRemoveAttachment(att.id)}
                        className="text-slate-400 hover:text-rose-500"
                        title="移除文件"
                      >
                        <X className="h-3.5 w-3.5" />
                      </button>
                    </div>
                  )
                )}

                {uploadingCount > 0 && (
                  <div className="flex items-center gap-1.5 rounded-xl border border-indigo-200 bg-indigo-50 px-2.5 py-1.5 text-xs text-indigo-600 dark:border-indigo-500/30 dark:bg-indigo-500/10 dark:text-indigo-300">
                    <Loader2 className="h-3.5 w-3.5 animate-spin" />
                    <span>正在上传 ({uploadingCount})...</span>
                  </div>
                )}

                {uploadError && (
                  <div className="flex items-center gap-1.5 rounded-xl border border-rose-200 bg-rose-50 px-2.5 py-1 text-xs text-rose-600 dark:border-rose-500/30 dark:bg-rose-500/10 dark:text-rose-300">
                    <AlertTriangle className="h-3.5 w-3.5 shrink-0" />
                    <span>{uploadError}</span>
                    <button type="button" onClick={() => setUploadError(null)}>
                      <X className="h-3 w-3" />
                    </button>
                  </div>
                )}
              </div>
            )}

            {/* Textarea */}
            <textarea
              ref={textareaRef}
              rows={1}
              value={input}
              onChange={(e) => {
                setInput(e.target.value);
                setSlashDismissed(false);
              }}
              onPaste={handlePaste}
              onKeyDown={(e) => {
                const isComposing = e.nativeEvent.isComposing || e.keyCode === 229;
                if (slashOpen && filteredCommands.length > 0) {
                  if (e.key === 'ArrowDown') {
                    e.preventDefault();
                    setSlashIndex((i) => (i + 1) % filteredCommands.length);
                    return;
                  }
                  if (e.key === 'ArrowUp') {
                    e.preventDefault();
                    setSlashIndex((i) => (i - 1 + filteredCommands.length) % filteredCommands.length);
                    return;
                  }
                  if ((e.key === 'Enter' || e.key === 'Tab') && !isComposing) {
                    e.preventDefault();
                    applySlashCommand(filteredCommands[slashIndex].cmd);
                    return;
                  }
                  if (e.key === 'Escape') {
                    e.preventDefault();
                    setSlashManualOpen(false);
                    setSlashDismissed(true);
                    return;
                  }
                }
                if (e.key === 'Enter' && !e.shiftKey && !isComposing) {
                  e.preventDefault();
                  handleSend();
                }
              }}
              placeholder={
                isStudyMode
                  ? activeStudyMode === 'review'
                    ? '输入你的回答，或告诉 AI 需要调整复习计划...'
                    : '结合教材提出你的问题，或继续追问某个知识点...'
                  : isNovice
                    ? isNoWorkspace
                      ? '随便聊聊、问问题，或拖入图片和文件让我帮你看...'
                      : '告诉我你想怎么处理这个文件夹里的资料，支持拖入图片或文件...'
                    : '描述任务或提出问题，输入 / 选择命令，支持粘贴或拖拽图片/文件...'
              }
              className="max-h-40 min-h-[44px] w-full resize-none overflow-hidden bg-transparent px-1.5 py-1.5 text-base text-slate-900 placeholder-slate-400 focus:outline-none sm:text-sm dark:text-white dark:placeholder-slate-500"
            />

            {/* Bottom action bar inside composer */}
            <div className="mt-1.5 flex items-center justify-between gap-1.5 pt-1 sm:gap-2">
              {/* Left: novice => [Upload] + [Chat | Work]; expert => [+] + [Model · Effort pill] */}
              <div className="flex min-w-0 flex-1 items-center gap-1.5 sm:gap-2">
                {isNovice ? (
                  <>
                    <button
                      type="button"
                      disabled={streaming}
                      onClick={() => fileInputRef.current?.click()}
                      title="上传图片或文件 (≤20MB)"
                      aria-label="上传图片或文件"
                      className="flex h-8 w-8 shrink-0 items-center justify-center rounded-full border border-slate-200 bg-slate-50 text-slate-600 transition hover:border-indigo-300 hover:bg-indigo-50/60 hover:text-indigo-600 disabled:opacity-40 dark:border-slate-700/80 dark:bg-slate-950 dark:text-slate-300 dark:hover:border-slate-600 dark:hover:text-white"
                    >
                      <Paperclip className="h-4 w-4" />
                    </button>

                    <div
                      role="radiogroup"
                      aria-label="选择模式"
                      className="inline-flex h-8 shrink-0 items-center rounded-full border border-slate-200 bg-slate-100/90 p-0.5 text-xs dark:border-slate-700/80 dark:bg-slate-950"
                    >
                      <button
                        type="button"
                        role="radio"
                        aria-checked={!isStudyMode && activeNovicePreset === 'chat'}
                        onClick={() => void handleSelectNovicePreset('chat')}
                        title={[
                          `Chat 对话 · ${novicePresets.chat.resolvedLabel}`,
                          '响应更快、更省额度，适合日常问答与轻松聊天',
                          noviceChatQuotaGroup ? formatGroupTooltip(noviceChatQuotaGroup) : '',
                        ]
                          .filter(Boolean)
                          .join('\n')}
                        className={`flex h-7 items-center gap-1 rounded-full px-2 font-medium transition sm:px-2.5 ${
                          !isStudyMode && activeNovicePreset === 'chat'
                            ? 'bg-white text-indigo-700 shadow-xs dark:bg-slate-800 dark:text-indigo-300'
                            : 'text-slate-500 hover:text-slate-800 dark:text-slate-400 dark:hover:text-slate-200'
                        }`}
                      >
                        <MessageCircle className="h-3.5 w-3.5 shrink-0" />
                        <span>Chat</span>
                      </button>
                      <button
                        type="button"
                        role="radio"
                        aria-checked={!isStudyMode && activeNovicePreset === 'work'}
                        onClick={() => void handleSelectNovicePreset('work')}
                        title={[
                          `Work 工作 · ${novicePresets.work.resolvedLabel}`,
                          '先规划再执行，适合整理资料与复杂任务',
                          noviceWorkQuotaGroup ? formatGroupTooltip(noviceWorkQuotaGroup) : '',
                        ]
                          .filter(Boolean)
                          .join('\n')}
                        className={`flex h-7 items-center gap-1 rounded-full px-2 font-medium transition sm:px-2.5 ${
                          !isStudyMode && activeNovicePreset === 'work'
                            ? 'bg-indigo-600 text-white shadow-xs dark:bg-indigo-500'
                            : 'text-slate-500 hover:text-slate-800 dark:text-slate-400 dark:hover:text-slate-200'
                        }`}
                      >
                        <Briefcase className="h-3.5 w-3.5 shrink-0" />
                        <span>Work</span>
                      </button>
                      <button
                        type="button"
                        role="radio"
                        aria-checked={isStudyMode}
                        onClick={handleEnterStudyMode}
                        title="Study 学习模式：按课程建立文件夹、放入电子教材，支持自由探索与考试复习"
                        className={`flex h-7 items-center gap-1 rounded-full px-2 font-medium transition sm:px-2.5 ${
                          isStudyMode
                            ? 'bg-emerald-600 text-white shadow-xs dark:bg-emerald-500'
                            : 'text-slate-500 hover:text-emerald-700 dark:text-slate-400 dark:hover:text-emerald-300'
                        }`}
                      >
                        <GraduationCap className="h-3.5 w-3.5 shrink-0" />
                        <span>Study</span>
                      </button>
                    </div>

                    {(settings?.auto_approve || permMode === 'auto-safe') && (
                      <span
                        title="已开启安全自动批准：常规操作自动放行，涉及系统安全的操作仍会拦截确认"
                        className="inline-flex h-6 shrink-0 items-center gap-1 rounded-full border border-emerald-200 bg-emerald-50 px-2 text-[10px] font-medium text-emerald-700 dark:border-emerald-500/30 dark:bg-emerald-500/15 dark:text-emerald-300"
                      >
                        <ShieldCheck className="h-3 w-3 shrink-0" />
                        <span>自动批准</span>
                      </span>
                    )}

                    {noviceActiveTightBucket && noviceActiveTightBucket.remaining_percent < 20 && (
                      <span
                        title="当前模式可用额度偏低"
                        className={`shrink-0 rounded-full px-2 py-0.5 text-[10px] font-semibold tabular-nums ${
                          getQuotaTone(noviceActiveTightBucket.remaining_percent).badge
                        }`}
                      >
                        {noviceActiveTightBucket.remaining_percent}%
                      </span>
                    )}
                  </>
                ) : (
                  <>
                    <button
                      type="button"
                      disabled={streaming}
                      onClick={() => {
                        setSlashManualOpen(false);
                        setOpenMenu((prev) => (prev === 'plus' ? null : 'plus'));
                      }}
                      title="上传文件或快捷命令"
                      aria-label="上传文件或快捷命令"
                      className={`flex h-8 w-8 shrink-0 items-center justify-center rounded-full border transition disabled:opacity-40 ${
                        openMenu === 'plus'
                          ? 'border-indigo-400 bg-indigo-50 text-indigo-600 dark:border-indigo-500/60 dark:bg-indigo-500/15 dark:text-indigo-300'
                          : 'border-slate-200 bg-slate-50 text-slate-600 hover:border-indigo-300 hover:bg-indigo-50/60 hover:text-indigo-600 dark:border-slate-700/80 dark:bg-slate-950 dark:text-slate-300 dark:hover:border-slate-600 dark:hover:text-white'
                      }`}
                    >
                      <Plus
                        className={`h-4 w-4 transition-transform duration-150 ${
                          openMenu === 'plus' ? 'rotate-45' : ''
                        }`}
                      />
                    </button>

                    <button
                      type="button"
                      onClick={() => {
                        setSlashManualOpen(false);
                        setOpenMenu((prev) => (prev === 'model' ? null : 'model'));
                      }}
                      title={
                        selectedQuotaGroup
                          ? `${selectionDisplay.fullTitle}\n${formatGroupTooltip(selectedQuotaGroup)}`
                          : selectionDisplay.fullTitle
                      }
                      className={`flex h-8 min-w-0 max-w-full items-center gap-1 rounded-full border px-2.5 text-xs transition sm:gap-1.5 sm:px-3 ${
                        openMenu === 'model'
                          ? 'border-indigo-400 bg-indigo-50/70 text-indigo-700 dark:border-indigo-500/60 dark:bg-indigo-500/15 dark:text-indigo-200'
                          : 'border-slate-200 bg-slate-50 text-slate-700 hover:border-slate-300 dark:border-slate-700/80 dark:bg-slate-950 dark:text-slate-200 dark:hover:border-slate-600'
                      }`}
                    >
                      <Sparkles className="h-3.5 w-3.5 shrink-0 text-indigo-500 dark:text-indigo-400" />
                      <span className="min-w-0 truncate font-medium">
                        {selectionDisplay.modelName}
                      </span>
                      {selectionDisplay.effortBadge && (
                        <span className="shrink-0 rounded-md bg-indigo-100/80 px-1.5 py-0.5 text-[10px] font-medium text-indigo-700 dark:bg-indigo-500/20 dark:text-indigo-300">
                          {selectionDisplay.effortBadge}
                        </span>
                      )}
                      {selectedTightBucket && selectedTightBucket.remaining_percent < 20 && (
                        <span
                          className={`shrink-0 rounded-md px-1.5 py-0.5 text-[10px] font-semibold tabular-nums ${
                            getQuotaTone(selectedTightBucket.remaining_percent).badge
                          }`}
                        >
                          {selectedTightBucket.remaining_percent}%
                        </span>
                      )}
                      <ChevronDown className="h-3.5 w-3.5 shrink-0 text-slate-400" />
                    </button>
                  </>
                )}
              </div>

              {/* Right: [Char count] + [Permission selector (expert only)] + [Circular Send / Stop] */}
              <div className="flex shrink-0 items-center gap-1.5 sm:gap-2">
                {input.length >= 400 && (
                  <span className="hidden rounded-full bg-slate-100 px-2 py-0.5 font-mono text-[10px] text-slate-500 tabular-nums sm:inline-flex dark:bg-slate-800 dark:text-slate-400">
                    {input.length.toLocaleString()} 字
                  </span>
                )}
                {!isNovice && (
                  <button
                    type="button"
                    onClick={() => {
                      setSlashManualOpen(false);
                      setOpenMenu((prev) => (prev === 'perm' ? null : 'perm'));
                    }}
                    title={`权限模式: ${currentPermMeta.label}`}
                    className={`flex h-8 shrink-0 items-center gap-1 rounded-full px-2 text-xs transition sm:px-2.5 ${
                      currentPermMeta.danger
                        ? openMenu === 'perm'
                          ? 'bg-amber-100 text-amber-800 dark:bg-amber-500/20 dark:text-amber-300'
                          : 'text-amber-600 hover:bg-amber-50 dark:text-amber-400 dark:hover:bg-amber-500/10'
                        : currentPermMeta.safeAuto
                          ? openMenu === 'perm'
                            ? 'bg-emerald-100 text-emerald-800 dark:bg-emerald-500/20 dark:text-emerald-300'
                            : 'text-emerald-600 hover:bg-emerald-50 dark:text-emerald-400 dark:hover:bg-emerald-500/10'
                          : openMenu === 'perm'
                            ? 'bg-slate-100 text-slate-900 dark:bg-slate-800 dark:text-white'
                            : 'text-slate-500 hover:bg-slate-100 hover:text-slate-800 dark:text-slate-400 dark:hover:bg-slate-800 dark:hover:text-slate-200'
                    }`}
                  >
                    {currentPermMeta.safeAuto ? (
                      <ShieldCheck className="h-3.5 w-3.5 shrink-0" />
                    ) : (
                      <Shield className="h-3.5 w-3.5 shrink-0" />
                    )}
                    <span className="font-medium">{currentPermMeta.shortLabel}</span>
                    <ChevronDown className="h-3.5 w-3.5 shrink-0 opacity-70" />
                  </button>
                )}

                {streaming ? (
                  <button
                    type="button"
                    disabled={stopping}
                    onClick={handleStop}
                    title={stopping ? '正在停止...' : '停止生成'}
                    aria-label={stopping ? '正在停止...' : '停止生成'}
                    className="flex h-8 w-8 shrink-0 items-center justify-center rounded-full bg-rose-600 text-white shadow-xs transition hover:bg-rose-500 active:scale-95 disabled:opacity-60"
                  >
                    {stopping ? (
                      <Loader2 className="h-3.5 w-3.5 animate-spin" />
                    ) : (
                      <Square className="h-3.5 w-3.5 fill-current" />
                    )}
                  </button>
                ) : (
                  <button
                    type="button"
                    onClick={() => handleSend()}
                    disabled={(!input.trim() && pendingAttachments.length === 0) || uploadingCount > 0}
                    title="发送"
                    aria-label="发送"
                    className="flex h-8 w-8 shrink-0 items-center justify-center rounded-full bg-indigo-600 text-white shadow-xs transition hover:bg-indigo-500 active:scale-95 disabled:cursor-not-allowed disabled:bg-slate-200 disabled:text-slate-400 dark:disabled:bg-slate-800 dark:disabled:text-slate-500"
                  >
                    <ArrowUp className="h-4 w-4" />
                  </button>
                )}
              </div>
            </div>
          </div>

          <div className="hidden items-center justify-between px-1 pt-1.5 text-[10px] text-slate-400/90 sm:flex dark:text-slate-500">
            <span>{isNovice ? '按 Enter 发送 · Shift+Enter 换行' : 'Enter 发送 · Shift+Enter 换行'}</span>
            <span>
              {isNovice
                ? isNoWorkspace
                  ? '纯对话模式 · 不访问 NAS 文件'
                  : '已关联文件夹 · 可协助查看和整理资料'
                : 'Ctrl/⌘ + / 查看快捷键'}
            </span>
          </div>
        </div>
      </div>

      {/* In-page image lightbox modal */}
      {lightboxImg && (
        <div
          className="fixed inset-0 z-50 flex flex-col items-center justify-center bg-black/85 p-4 backdrop-blur-xs"
          onClick={() => setLightboxImg(null)}
          role="dialog"
          aria-modal="true"
          aria-label="图片预览"
        >
          <div
            className="mb-3 flex w-full max-w-4xl items-center justify-between gap-3 rounded-xl bg-slate-900/80 px-3 py-2 text-xs text-white"
            onClick={(e) => e.stopPropagation()}
          >
            <span className="min-w-0 flex-1 truncate font-medium">{lightboxImg.name}</span>
            <div className="flex shrink-0 items-center gap-1.5">
              <a
                href={lightboxImg.url}
                target="_blank"
                rel="noopener noreferrer"
                className="flex items-center gap-1 rounded-lg bg-white/10 px-2.5 py-1 text-white transition hover:bg-white/20"
              >
                <ExternalLink className="h-3.5 w-3.5" />
                <span className="hidden sm:inline">新标签打开</span>
              </a>
              <a
                href={lightboxImg.url}
                download={lightboxImg.name}
                className="flex items-center gap-1 rounded-lg bg-white/10 px-2.5 py-1 text-white transition hover:bg-white/20"
              >
                <Download className="h-3.5 w-3.5" />
                <span className="hidden sm:inline">下载</span>
              </a>
              <button
                type="button"
                onClick={() => setLightboxImg(null)}
                aria-label="关闭预览"
                className="rounded-lg bg-white/10 p-1 text-white transition hover:bg-white/25"
              >
                <X className="h-4 w-4" />
              </button>
            </div>
          </div>

          <img
            src={lightboxImg.url}
            alt={lightboxImg.name}
            onClick={(e) => e.stopPropagation()}
            className="ui-pop-in max-h-[82vh] max-w-[92vw] rounded-xl object-contain shadow-2xl"
          />
        </div>
      )}

      {/* Workspace file browser & preview drawer */}
      <WorkspaceFilesDrawer
        open={filesDrawerOpen && hasWorkspace}
        sessionId={session?.id || null}
        isNovice={isNovice}
        onClose={() => setFilesDrawerOpen(false)}
        onPreviewImage={(url, name) => setLightboxImg({ url, name })}
        onInsertFileRef={(relPath) => {
          const refText = isNovice ? `请帮我查看「${relPath}」` : `\`${relPath}\` `;
          setInput((prev) => (prev ? `${prev.trimEnd()} ${refText}` : refText));
          if (window.innerWidth < 768) {
            setFilesDrawerOpen(false);
          }
          requestAnimationFrame(() => textareaRef.current?.focus());
        }}
      />

      {/* Scoped Folder A picker modal (family-friendly mode) */}
      <ScopedWorkspaceModal
        open={scopedPickerOpen}
        mode="switch"
        currentLabel={isNoWorkspace ? undefined : workspaceLabel}
        allowNoWorkspace={isNovice && activeNovicePreset === 'chat'}
        onSelectNoWorkspace={async () => {
          setPendingNoWorkspace(true);
          setFilesDrawerOpen(false);
          if (session) {
            await updateMeta({ no_workspace: true });
          }
          setScopedPickerOpen(false);
        }}
        onClose={() => setScopedPickerOpen(false)}
        onSelectFolder={async (folderName) => {
          setPendingNoWorkspace(false);
          setPendingFolder(folderName);
          await updateMeta({ no_workspace: false, workspace_folder: folderName });
          setScopedPickerOpen(false);
        }}
      />

      {/* Directory picker modal (admin / unscoped mode) */}
      {!isScoped && (
        <DirPickerModal
          open={pickerMode !== null}
          title={
            pickerMode === 'workspace'
              ? isNovice
                ? '选择工作文件夹'
                : '选择主工作区目录 (cwd)'
              : '添加附加上下文目录 (--add-dir)'
          }
          initialPath={workspace}
          onClose={() => setPickerMode(null)}
          onSelect={(chosen) => {
            if (pickerMode === 'workspace') {
              setPendingNoWorkspace(false);
              void updateMeta({ no_workspace: false, workspace: chosen });
            } else if (pickerMode === 'extra' && !extraDirs.includes(chosen) && chosen !== workspace) {
              void updateMeta({ extra_dirs: [...extraDirs, chosen] });
            }
            setPickerMode(null);
          }}
        />
      )}
    </div>
  );
};
