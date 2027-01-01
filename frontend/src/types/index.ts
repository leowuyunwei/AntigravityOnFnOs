export type ActiveTab = 'chat' | 'terminal' | 'settings';
export type ThemeMode = 'light' | 'dark' | 'system';

export type PermissionMode = 'default' | 'accept-edits' | 'auto-safe' | 'plan' | 'bypass';
export type UserMode = 'expert' | 'novice';
export type StudyMode = 'explore' | 'review';

export interface CurrentUser {
  id: string;
  uid?: string;
  username?: string;
  is_admin: boolean;
  from_gateway: boolean;
}

export interface AuthStatus {
  initialized: boolean;
  authenticated: boolean;
  auth_disabled?: boolean;
  user?: CurrentUser;
}

export interface ModelOption {
  id: string;
  label: string;
}

export interface QuotaBucket {
  id: string;
  name: string;
  window: string;
  remaining_fraction: number;
  remaining_percent: number;
  reset_time?: string;
}

export interface QuotaGroup {
  name: string;
  description?: string;
  models?: string[];
  buckets: QuotaBucket[];
}

export interface AgyUsage {
  available: boolean;
  fetched_at?: string;
  groups?: QuotaGroup[];
  error?: string;
}

export interface NASUser {
  id: string;
  uid?: string;
  username?: string;
  is_current?: boolean;
  source?: string;
}

export interface ScopedFolder {
  name: string;
  updated_at?: string;
}

export interface ScopedFoldersResponse {
  scoped: boolean;
  root_name?: string;
  folders: ScopedFolder[];
}

export interface CourseFolderResult {
  course_name: string;
  workspace: string;
  workspace_folder: string;
  workspace_label: string;
  created: boolean;
}

export interface WorkspaceFileEntry {
  name: string;
  rel_path: string;
  is_dir: boolean;
  size: number;
  mod_time?: string;
  is_image?: boolean;
  is_text?: boolean;
}

export interface WorkspaceFilesResponse {
  root_name: string;
  current_rel: string;
  parent_rel: string;
  entries: WorkspaceFileEntry[];
}

export interface WorkspaceFilePreview {
  name: string;
  rel_path: string;
  size: number;
  content: string;
  truncated?: boolean;
  is_binary?: boolean;
}

export interface AppSettings {
  http_proxy: string;
  https_proxy: string;
  no_proxy: string;
  default_model: string;
  default_effort: string;
  default_permission_mode: PermissionMode;
  allow_dangerous_skip: boolean;
  default_workspace: string;
  agy_binary_path: string;
  persistent_idle_minutes: number;
  auth_disabled: boolean;
  remote_control_enabled: boolean;
  user_workspaces?: Record<string, string>;
  user_modes?: Record<string, UserMode>;
  user_auto_approve?: Record<string, boolean>;
  auto_approve_extra_blocked?: string[];
  user_mode?: UserMode;
  auto_approve?: boolean;
  workspace_scoped?: boolean;
  workspace_root_name?: string;
  password_set: boolean;
  data_dir: string;
  home_dir: string;
  bin_dir: string;
}

export interface AutoApproveAuditEntry {
  id: string;
  timestamp: string;
  session_id?: string;
  title: string;
  kind?: string;
  summary?: string;
  decision: 'approved' | 'blocked';
  reason?: string;
  workspace?: string;
}

export interface RemoteControlStatus {
  enabled: boolean;
  running: boolean;
  pid?: number;
  state: 'stopped' | 'starting' | 'running' | 'restarting' | 'error';
  started_at?: string;
  restart_count: number;
  last_error?: string;
  logs: string[];
}

export interface QQBotPublicConfig {
  configured: boolean;
  enabled: boolean;
  app_id: string;
  app_id_masked: string;
  has_app_secret: boolean;
  owner_user_openid?: string;
  workspace?: string;
  model?: string;
  effort?: string;
  permission_mode?: string;
  allow_c2c: boolean;
  allow_group: boolean;
  restrict_to_owner: boolean;
  allowed_users: string[];
  allowed_groups: string[];
  created_at?: string;
  connected_at?: string;
}

export interface QQBotQRStatus {
  attempt_id: string;
  status: 'idle' | 'starting' | 'pending' | 'refreshing' | 'connecting' | 'connected' | 'failed' | 'cancelled';
  qr_revision: number;
  verification_url?: string;
  expires_at?: number;
  error?: string;
  poll_interval_ms: number;
}

export interface QQBotStatus {
  config: QQBotPublicConfig;
  connection_state: 'idle' | 'connecting' | 'connected' | 'reconnecting' | 'error';
  connected: boolean;
  bot_username?: string;
  bot_user_id?: string;
  last_connected_at?: string;
  last_error?: string;
  can_send_test: boolean;
  qr?: QQBotQRStatus;
  logs: string[];
}

export interface QQBotConfigPatch {
  enabled?: boolean;
  owner_user_openid?: string;
  workspace?: string;
  model?: string;
  effort?: string;
  permission_mode?: string;
  allow_c2c?: boolean;
  allow_group?: boolean;
  restrict_to_owner?: boolean;
  allowed_users?: string[];
  allowed_groups?: string[];
}

export interface WeChatPublicConfig {
  configured: boolean;
  enabled: boolean;
  account_id: string;
  account_id_masked: string;
  base_url?: string;
  owner_user_id?: string;
  workspace?: string;
  model?: string;
  effort?: string;
  permission_mode?: string;
  restrict_to_owner: boolean;
  allowed_users: string[];
  created_at?: string;
  connected_at?: string;
}

export interface WeChatQRStatus {
  attempt_id: string;
  status: 'starting' | 'pending' | 'scanned' | 'connecting' | 'connected' | 'expired' | 'failed' | 'cancelled';
  verification_url?: string;
  error?: string;
  poll_interval_ms: number;
}

export interface WeChatStatus {
  config: WeChatPublicConfig;
  connection_state: 'idle' | 'connecting' | 'connected' | 'reconnecting' | 'error';
  connected: boolean;
  last_connected_at?: string;
  last_error?: string;
  can_send_test: boolean;
  qr?: WeChatQRStatus;
  logs: string[];
}

export interface WeChatConfigPatch {
  enabled?: boolean;
  owner_user_id?: string;
  workspace?: string;
  model?: string;
  effort?: string;
  permission_mode?: string;
  restrict_to_owner?: boolean;
  allowed_users?: string[];
}

export interface TelegramPublicConfig {
  configured: boolean;
  enabled: boolean;
  bot_id?: number;
  bot_username?: string;
  token_masked?: string;
  owner_user_id?: string;
  workspace?: string;
  model?: string;
  effort?: string;
  permission_mode?: string;
  allow_private: boolean;
  allow_group: boolean;
  restrict_to_owner: boolean;
  allowed_users: string[];
  allowed_chats: string[];
  created_at?: string;
  connected_at?: string;
}

export interface TelegramStatus {
  config: TelegramPublicConfig;
  connection_state: 'idle' | 'connecting' | 'connected' | 'reconnecting' | 'error';
  connected: boolean;
  last_connected_at?: string;
  last_error?: string;
  can_send_test: boolean;
  logs: string[];
}

export interface TelegramConfigPatch {
  enabled?: boolean;
  owner_user_id?: string;
  workspace?: string;
  model?: string;
  effort?: string;
  permission_mode?: string;
  allow_private?: boolean;
  allow_group?: boolean;
  restrict_to_owner?: boolean;
  allowed_users?: string[];
  allowed_chats?: string[];
}

export interface AgyStatus {
  installed: boolean;
  binary_path: string;
  version: string;
  latest_version?: string;
  update_available?: boolean;
  version_check_error?: string;
  authenticated: boolean;
  home_dir: string;
  proxy_active: boolean;
  warm_sessions?: string[];
}

export interface ProxyTestResult {
  ok: boolean;
  status_code?: number;
  latency_ms: number;
  error?: string;
  target_url: string;
}

export interface RootItem {
  label: string;
  path: string;
  kind: 'share' | 'volume' | 'home';
}

export interface DirEntry {
  name: string;
  path: string;
  is_dir: boolean;
}

export interface BrowseResponse {
  path: string;
  parent: string;
  entries: DirEntry[];
  roots: RootItem[];
}

export interface ToolCall {
  id: string;
  name: string;
  input?: string;
  output?: string;
  status: 'running' | 'done' | 'error';
}

export interface TokenUsage {
  input_tokens?: number;
  output_tokens?: number;
  total_tokens?: number;
}

export interface Attachment {
  id: string;
  name: string;
  path: string;
  url: string;
  mime_type: string;
  size: number;
  is_image: boolean;
}

export interface ChatMessage {
  id: string;
  role: 'user' | 'assistant';
  content: string;
  attachments?: Attachment[];
  thinking?: string;
  tool_calls?: ToolCall[];
  usage?: TokenUsage;
  error?: string;
  created_at: string;
}

export interface SessionSummary {
  id: string;
  title: string;
  channel?: string;
  owner_id?: string;
  owner_username?: string;
  conversation_id?: string;
  workspace: string;
  workspace_label?: string;
  no_workspace?: boolean;
  extra_dirs?: string[];
  model?: string;
  effort?: string;
  permission_mode?: string;
  study_mode?: StudyMode;
  study_course?: string;
  pinned?: boolean;
  archived?: boolean;
  archived_at?: string;
  message_count: number;
  running?: boolean;
  created_at: string;
  updated_at: string;
}

export interface SessionSearchHit {
  session_id: string;
  title: string;
  channel?: string;
  workspace?: string;
  workspace_label?: string;
  no_workspace?: boolean;
  archived?: boolean;
  pinned?: boolean;
  message_id?: string;
  match_role?: string;
  snippet?: string;
  updated_at: string;
}

export interface ChatRunSnapshot {
  run_id: string;
  session_id: string;
  status: 'running' | 'done' | 'error' | 'cancelled';
  conversation_id?: string;
  content: string;
  thinking?: string;
  tool_calls?: ToolCall[];
  pending_permissions?: PermissionRequest[];
  usage?: TokenUsage;
  error?: string;
  started_at: string;
  finished_at?: string;
  seq: number;
}

export interface ChatSession {
  id: string;
  title: string;
  channel?: string;
  owner_id?: string;
  owner_username?: string;
  conversation_id?: string;
  workspace: string;
  workspace_label?: string;
  no_workspace?: boolean;
  extra_dirs?: string[];
  model?: string;
  effort?: string;
  permission_mode?: string;
  study_mode?: StudyMode;
  study_course?: string;
  study_exam_date?: string;
  study_exam_scope?: string;
  pinned?: boolean;
  archived?: boolean;
  archived_at?: string;
  messages: ChatMessage[];
  active_run?: ChatRunSnapshot | null;
  created_at: string;
  updated_at: string;
}

export interface PermissionOption {
  option_id: string;
  name: string;
  kind: string; // allow_once | allow_always | reject_once | reject_always
}

export interface PermissionRequest {
  request_id: string;
  session_id: string;
  tool_call_id?: string;
  title: string;
  kind?: string;
  input?: string;
  reason?: string;
  options: PermissionOption[];
}

export interface ChatSSEEvent {
  type:
    | 'snapshot'
    | 'meta'
    | 'thinking'
    | 'text'
    | 'tool_call'
    | 'tool_result'
    | 'permission_request'
    | 'permission_resolved'
    | 'usage'
    | 'error'
    | 'done';
  run_id?: string;
  seq?: number;
  conversation_id?: string;
  delta?: string;
  tool_call?: ToolCall;
  permission_request?: PermissionRequest;
  usage?: TokenUsage;
  error?: string;
  snapshot?: ChatRunSnapshot;
}

export interface TerminalLaunchRequest {
  mode: 'agy' | 'shell' | 'login';
  workspace?: string;
  conversationId?: string;
  nonce: number;
}
