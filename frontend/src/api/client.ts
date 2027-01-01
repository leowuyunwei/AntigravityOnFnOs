import type {
  AgyStatus,
  AgyUsage,
  AppSettings,
  Attachment,
  AuthStatus,
  AutoApproveAuditEntry,
  BrowseResponse,
  ChatSSEEvent,
  ChatSession,
  CourseFolderResult,
  ModelOption,
  NASUser,
  ProxyTestResult,
  QQBotConfigPatch,
  QQBotQRStatus,
  QQBotStatus,
  RemoteControlStatus,
  ScopedFolder,
  ScopedFoldersResponse,
  SessionSearchHit,
  SessionSummary,
  StudyMode,
  TelegramConfigPatch,
  TelegramStatus,
  WeChatConfigPatch,
  WeChatQRStatus,
  WeChatStatus,
  WorkspaceFileEntry,
  WorkspaceFilePreview,
  WorkspaceFilesResponse,
} from '../types';

const GATEWAY_PREFIX = '/app/antigravity-cli';

export function getBasePrefix(): string {
  const p = window.location.pathname;
  if (p === GATEWAY_PREFIX || p.startsWith(`${GATEWAY_PREFIX}/`)) {
    return GATEWAY_PREFIX;
  }
  return '';
}

export function apiUrl(path: string): string {
  return `${getBasePrefix()}${path}`;
}

export function wsUrl(path: string): string {
  const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
  return `${proto}//${window.location.host}${apiUrl(path)}`;
}

export function sessionFileDownloadUrl(
  sessionId: string,
  relPath: string,
  inline = false
): string {
  const qs = `path=${encodeURIComponent(relPath)}${inline ? '&inline=1' : ''}`;
  return apiUrl(`/api/sessions/${encodeURIComponent(sessionId)}/files/download?${qs}`);
}

export class HTTPError extends Error {
  status: number;
  constructor(status: number, message: string) {
    super(message);
    this.name = 'HTTPError';
    this.status = status;
  }
}

async function request<T>(url: string, init?: RequestInit): Promise<T> {
  const res = await fetch(apiUrl(url), {
    credentials: 'include',
    headers: {
      'Content-Type': 'application/json',
      ...(init?.headers ?? {}),
    },
    ...init,
  });

  if (!res.ok) {
    let msg = `请求失败 (${res.status})`;
    try {
      const errBody = await res.json();
      if (errBody?.error) msg = errBody.error;
    } catch {
      // ignore
    }
    throw new HTTPError(res.status, msg);
  }
  return res.json() as Promise<T>;
}

export const api = {
  authStatus: () => request<AuthStatus>('/api/auth/status'),
  setupPassword: (password: string) =>
    request<{ ok: boolean; token: string }>('/api/auth/setup', {
      method: 'POST',
      body: JSON.stringify({ password }),
    }),
  skipAuthSetup: () =>
    request<{ ok: boolean; auth_disabled: boolean }>('/api/auth/skip', {
      method: 'POST',
    }),
  login: (password: string) =>
    request<{ ok: boolean; token: string }>('/api/auth/login', {
      method: 'POST',
      body: JSON.stringify({ password }),
    }),
  logout: () => request<{ ok: boolean }>('/api/auth/logout', { method: 'POST' }),
  changePassword: (current_password: string, new_password: string) =>
    request<{ ok: boolean }>('/api/auth/change-password', {
      method: 'POST',
      body: JSON.stringify({ current_password, new_password }),
    }),
  createWSTicket: () => request<{ ticket: string }>('/api/auth/ws-ticket', { method: 'POST' }),

  getSettings: () => request<AppSettings>('/api/settings'),
  updateSettings: (patch: Partial<AppSettings>) =>
    request<AppSettings>('/api/settings', {
      method: 'PUT',
      body: JSON.stringify(patch),
    }),
  testProxy: (http_proxy: string, https_proxy: string) =>
    request<ProxyTestResult>('/api/settings/test-proxy', {
      method: 'POST',
      body: JSON.stringify({ http_proxy, https_proxy }),
    }),
  listUsers: () => request<{ users: NASUser[] }>('/api/users'),
  listAutoApproveAudit: (limit = 100) =>
    request<{ entries: AutoApproveAuditEntry[] }>(`/api/audit/auto-approve?limit=${limit}`),
  clearAutoApproveAudit: () =>
    request<{ ok: boolean }>('/api/audit/auto-approve', { method: 'DELETE' }),

  agyStatus: (refresh = false) =>
    request<AgyStatus>(refresh ? '/api/agy/status?refresh=1' : '/api/agy/status'),
  agyModels: (refresh = false) =>
    request<{ models: ModelOption[]; error?: string }>(
      refresh ? '/api/agy/models?refresh=1' : '/api/agy/models'
    ),
  agyUsage: (refresh = false) =>
    request<AgyUsage>(refresh ? '/api/agy/usage?refresh=1' : '/api/agy/usage'),

  remoteControlStatus: () => request<RemoteControlStatus>('/api/remote-control/status'),
  restartRemoteControl: () =>
    request<RemoteControlStatus>('/api/remote-control/restart', {
      method: 'POST',
    }),

  qqBotStatus: () => request<QQBotStatus>('/api/qqbot/status'),
  updateQQBotConfig: (patch: QQBotConfigPatch) =>
    request<QQBotStatus>('/api/qqbot/config', {
      method: 'PUT',
      body: JSON.stringify(patch),
    }),
  bindQQBot: (payload: { app_id: string; app_secret: string; owner_user_openid?: string }) =>
    request<QQBotStatus>('/api/qqbot/bind', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  unbindQQBot: () =>
    request<QQBotStatus>('/api/qqbot/unbind', {
      method: 'POST',
    }),
  restartQQBot: () =>
    request<QQBotStatus>('/api/qqbot/restart', {
      method: 'POST',
    }),
  testQQBot: (text?: string) =>
    request<{ ok: boolean }>('/api/qqbot/test', {
      method: 'POST',
      body: JSON.stringify({ text: text ?? '' }),
    }),
  startQQBotQR: () =>
    request<QQBotQRStatus>('/api/qqbot/qr/start', {
      method: 'POST',
    }),
  getQQBotQRStatus: () => request<QQBotQRStatus>('/api/qqbot/qr/status'),
  cancelQQBotQR: () =>
    request<QQBotQRStatus>('/api/qqbot/qr/cancel', {
      method: 'POST',
    }),

  wechatStatus: () => request<WeChatStatus>('/api/wechat/status'),
  updateWeChatConfig: (patch: WeChatConfigPatch) =>
    request<WeChatStatus>('/api/wechat/config', {
      method: 'PUT',
      body: JSON.stringify(patch),
    }),
  unbindWeChat: () =>
    request<WeChatStatus>('/api/wechat/unbind', {
      method: 'POST',
    }),
  restartWeChat: () =>
    request<WeChatStatus>('/api/wechat/restart', {
      method: 'POST',
    }),
  testWeChat: (text?: string) =>
    request<{ ok: boolean }>('/api/wechat/test', {
      method: 'POST',
      body: JSON.stringify({ text: text ?? '' }),
    }),
  startWeChatQR: () =>
    request<WeChatQRStatus>('/api/wechat/qr/start', {
      method: 'POST',
    }),
  getWeChatQRStatus: () => request<WeChatQRStatus>('/api/wechat/qr/status'),
  cancelWeChatQR: () =>
    request<WeChatQRStatus>('/api/wechat/qr/cancel', {
      method: 'POST',
    }),

  telegramStatus: () => request<TelegramStatus>('/api/telegram/status'),
  updateTelegramConfig: (patch: TelegramConfigPatch) =>
    request<TelegramStatus>('/api/telegram/config', {
      method: 'PUT',
      body: JSON.stringify(patch),
    }),
  bindTelegram: (payload: { bot_token: string; owner_user_id?: string }) =>
    request<TelegramStatus>('/api/telegram/bind', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  unbindTelegram: () =>
    request<TelegramStatus>('/api/telegram/unbind', {
      method: 'POST',
    }),
  restartTelegram: () =>
    request<TelegramStatus>('/api/telegram/restart', {
      method: 'POST',
    }),
  testTelegram: (text?: string) =>
    request<{ ok: boolean }>('/api/telegram/test', {
      method: 'POST',
      body: JSON.stringify({ text: text ?? '' }),
    }),

  browseFS: (path = '', hidden = false) =>
    request<BrowseResponse>(
      `/api/fs/browse?path=${encodeURIComponent(path)}&hidden=${hidden ? 'true' : 'false'}`
    ),
  listWorkspaceFolders: () => request<ScopedFoldersResponse>('/api/workspace/folders'),
  createWorkspaceFolder: (name: string) =>
    request<{ folder: ScopedFolder; root_name: string; label: string }>('/api/workspace/folders', {
      method: 'POST',
      body: JSON.stringify({ name }),
    }),
  createCourseFolder: (course_name: string, parent_workspace?: string) =>
    request<CourseFolderResult>('/api/workspace/course-folder', {
      method: 'POST',
      body: JSON.stringify({ course_name, parent_workspace }),
    }),

  listSessions: (filter: 'active' | 'archived' | 'all' = 'active') =>
    request<{ sessions: SessionSummary[]; archived_count?: number }>(
      filter === 'active'
        ? '/api/sessions'
        : `/api/sessions?archived=${filter === 'archived' ? 'true' : 'all'}`
    ),
  searchSessions: (q: string) =>
    request<{ hits: SessionSearchHit[] }>(`/api/sessions/search?q=${encodeURIComponent(q)}`),
  forkSession: (id: string, payload?: { title?: string; up_to_message_id?: string }) =>
    request<ChatSession>(`/api/sessions/${encodeURIComponent(id)}/fork`, {
      method: 'POST',
      body: JSON.stringify(payload || {}),
    }),
  clearSession: (id: string) =>
    request<ChatSession>(`/api/sessions/${encodeURIComponent(id)}/clear`, {
      method: 'POST',
    }),
  listSessionFiles: (id: string, relPath = '', hidden = false) =>
    request<WorkspaceFilesResponse>(
      `/api/sessions/${encodeURIComponent(id)}/files?path=${encodeURIComponent(relPath)}&hidden=${hidden ? 'true' : 'false'}`
    ),
  previewSessionFile: (id: string, relPath: string) =>
    request<WorkspaceFilePreview>(
      `/api/sessions/${encodeURIComponent(id)}/files/preview?path=${encodeURIComponent(relPath)}`
    ),
  mkdirSessionFile: (id: string, parent: string, name: string) =>
    request<WorkspaceFileEntry>(`/api/sessions/${encodeURIComponent(id)}/files/mkdir`, {
      method: 'POST',
      body: JSON.stringify({ parent, name }),
    }),
  uploadSessionFile: async (
    id: string,
    file: File,
    parent = ''
  ): Promise<WorkspaceFileEntry> => {
    const fd = new FormData();
    if (parent) fd.append('parent', parent);
    fd.append('file', file);
    const res = await fetch(
      apiUrl(`/api/sessions/${encodeURIComponent(id)}/files/upload`),
      {
        method: 'POST',
        credentials: 'include',
        body: fd,
      }
    );
    if (!res.ok) {
      let msg = `上传失败 (${res.status})`;
      try {
        const errBody = await res.json();
        if (errBody?.error) msg = errBody.error;
      } catch {
        // ignore
      }
      throw new Error(msg);
    }
    return res.json() as Promise<WorkspaceFileEntry>;
  },
  createSession: (payload: {
    title?: string;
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
  }) =>
    request<ChatSession>('/api/sessions', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  getSession: (id: string) => request<ChatSession>(`/api/sessions/${encodeURIComponent(id)}`),
  updateSession: (
    id: string,
    patch: {
      title?: string;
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
      pinned?: boolean;
      archived?: boolean;
    }
  ) =>
    request<ChatSession>(`/api/sessions/${encodeURIComponent(id)}`, {
      method: 'PATCH',
      body: JSON.stringify(patch),
    }),
  deleteSession: (id: string) =>
    request<{ ok: boolean }>(`/api/sessions/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),
  clearArchivedSessions: () =>
    request<{ ok: boolean; deleted: number }>('/api/sessions?archived=true', {
      method: 'DELETE',
    }),
  cancelSession: (id: string) =>
    request<{ ok: boolean; cancelled: boolean }>(`/api/sessions/${encodeURIComponent(id)}/cancel`, {
      method: 'POST',
    }),
  respondPermission: (
    sessionId: string,
    payload: { request_id: string; option_id?: string; cancelled?: boolean }
  ) =>
    request<{ ok: boolean }>(`/api/sessions/${encodeURIComponent(sessionId)}/permission`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  uploadFile: async (file: File, sessionId = 'shared'): Promise<Attachment> => {
    const fd = new FormData();
    fd.append('session_id', sessionId);
    fd.append('file', file);
    const res = await fetch(apiUrl('/api/uploads'), {
      method: 'POST',
      credentials: 'include',
      body: fd,
    });
    if (!res.ok) {
      let msg = `上传失败 (${res.status})`;
      try {
        const errBody = await res.json();
        if (errBody?.error) msg = errBody.error;
      } catch {
        // ignore
      }
      throw new Error(msg);
    }
    return res.json() as Promise<Attachment>;
  },
};

async function readSSEStream(
  res: Response,
  onEvent: (eventName: string, data: string) => void
): Promise<void> {
  if (!res.ok) {
    let msg = `流式请求失败 (${res.status})`;
    try {
      const errBody = await res.json();
      if (errBody?.error) msg = errBody.error;
    } catch {
      // ignore
    }
    throw new HTTPError(res.status, msg);
  }
  const reader = res.body?.getReader();
  if (!reader) throw new Error('浏览器不支持流式响应');

  const decoder = new TextDecoder();
  let buffer = '';

  const dispatchBlock = (block: string) => {
    let eventName = 'message';
    const dataLines: string[] = [];
    for (const rawLine of block.split('\n')) {
      const line = rawLine.trimEnd();
      if (line.startsWith('event:')) {
        eventName = line.slice(6).trim();
      } else if (line.startsWith('data:')) {
        dataLines.push(line.slice(5).trimStart());
      }
    }
    if (dataLines.length > 0) {
      onEvent(eventName, dataLines.join('\n'));
    }
  };

  while (true) {
    const { done, value } = await reader.read();
    if (done) {
      buffer = (buffer + decoder.decode()).replace(/\r\n/g, '\n');
      break;
    }
    buffer = (buffer + decoder.decode(value, { stream: true })).replace(/\r\n/g, '\n');

    let sepIdx: number;
    while ((sepIdx = buffer.indexOf('\n\n')) !== -1) {
      const block = buffer.slice(0, sepIdx);
      buffer = buffer.slice(sepIdx + 2);
      dispatchBlock(block);
    }
  }

  let sepIdx: number;
  while ((sepIdx = buffer.indexOf('\n\n')) !== -1) {
    const block = buffer.slice(0, sepIdx);
    buffer = buffer.slice(sepIdx + 2);
    dispatchBlock(block);
  }
  if (buffer.trim()) {
    dispatchBlock(buffer);
  }
}

export async function subscribeSessionStream(
  sessionId: string,
  onEvent: (ev: ChatSSEEvent) => void,
  signal?: AbortSignal
): Promise<void> {
  const res = await fetch(apiUrl(`/api/sessions/${encodeURIComponent(sessionId)}/stream`), {
    method: 'GET',
    credentials: 'include',
    headers: { Accept: 'text/event-stream' },
    signal,
  });

  await readSSEStream(res, (_eventName, data) => {
    try {
      const parsed = JSON.parse(data) as ChatSSEEvent;
      onEvent(parsed);
    } catch {
      // ignore malformed frame
    }
  });
}

export async function streamSessionChat(
  sessionId: string,
  payload: {
    prompt: string;
    attachments?: Attachment[];
    workspace?: string;
    extra_dirs?: string[];
    model?: string;
    effort?: string;
    permission_mode?: string;
  },
  onEvent: (ev: ChatSSEEvent) => void,
  signal?: AbortSignal
): Promise<void> {
  const res = await fetch(apiUrl(`/api/sessions/${encodeURIComponent(sessionId)}/chat`), {
    method: 'POST',
    credentials: 'include',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload),
    signal,
  });

  await readSSEStream(res, (_eventName, data) => {
    try {
      const parsed = JSON.parse(data) as ChatSSEEvent;
      onEvent(parsed);
    } catch {
      // ignore malformed frame
    }
  });
}

export async function streamAgyInstall(
  onLog: (line: string) => void,
  onDone: (result: { ok: boolean; error?: string; status?: AgyStatus }) => void,
  signal?: AbortSignal
): Promise<void> {
  const res = await fetch(apiUrl('/api/agy/install'), {
    method: 'POST',
    credentials: 'include',
    signal,
  });

  await readSSEStream(res, (eventName, data) => {
    try {
      const parsed = JSON.parse(data);
      if (eventName === 'log' && typeof parsed.line === 'string') {
        onLog(parsed.line);
      } else if (eventName === 'done') {
        onDone(parsed);
      }
    } catch {
      // ignore
    }
  });
}
