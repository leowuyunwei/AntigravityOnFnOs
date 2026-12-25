import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  KeyRound,
  RefreshCw,
  RotateCw,
  Send,
  Trash2,
  Loader2,
  Save,
  FolderOpen,
  CheckCircle2,
  AlertCircle,
  ChevronDown,
  Sparkles,
} from 'lucide-react';
import { api } from '../api/client';
import type { AgyUsage, ModelOption, TelegramStatus } from '../types';
import { DirPickerModal } from './DirPickerModal';
import { ModelEffortMenu } from './ModelEffortMenu';
import { TelegramIcon } from './ChannelIcons';
import { resolveSelectionDisplay } from '../utils/modelCatalog';

interface TelegramSettingsCardProps {
  models: ModelOption[];
  usage?: AgyUsage | null;
  usageLoading?: boolean;
  onRefreshModels?: () => void;
  onRefreshUsage?: () => void;
  defaultWorkspace?: string;
}

function splitList(raw: string): string[] {
  return raw
    .split(/[\n,，]+/)
    .map((s) => s.trim())
    .filter(Boolean);
}

export const TelegramSettingsCard: React.FC<TelegramSettingsCardProps> = ({
  models,
  usage,
  usageLoading = false,
  onRefreshModels,
  onRefreshUsage,
  defaultWorkspace,
}) => {
  const [status, setStatus] = useState<TelegramStatus | null>(null);
  const [busy, setBusy] = useState(false);
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null);
  const [showLogs, setShowLogs] = useState(false);

  const [botToken, setBotToken] = useState('');
  const [bindOwnerID, setBindOwnerID] = useState('');

  const [cfgForm, setCfgForm] = useState({
    workspace: '',
    model: '',
    effort: '',
    permission_mode: '',
    owner_user_id: '',
    allow_private: true,
    allow_group: true,
    restrict_to_owner: false,
    allowed_users_text: '',
    allowed_chats_text: '',
  });
  const [cfgDirty, setCfgDirty] = useState(false);
  const [pickerOpen, setPickerOpen] = useState(false);
  const [modelMenuOpen, setModelMenuOpen] = useState(false);
  const modelMenuAnchorRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    if (!modelMenuOpen) return;
    const handlePointerDown = (e: MouseEvent | TouchEvent) => {
      if (modelMenuAnchorRef.current && !modelMenuAnchorRef.current.contains(e.target as Node)) {
        setModelMenuOpen(false);
      }
    };
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setModelMenuOpen(false);
    };
    document.addEventListener('mousedown', handlePointerDown);
    document.addEventListener('touchstart', handlePointerDown);
    document.addEventListener('keydown', handleKeyDown);
    return () => {
      document.removeEventListener('mousedown', handlePointerDown);
      document.removeEventListener('touchstart', handlePointerDown);
      document.removeEventListener('keydown', handleKeyDown);
    };
  }, [modelMenuOpen]);

  const modelSelectionDisplay = useMemo(
    () => resolveSelectionDisplay(cfgForm.model, cfgForm.effort, models),
    [cfgForm.model, cfgForm.effort, models]
  );

  const syncFormFromStatus = useCallback((st: TelegramStatus, force = false) => {
    setCfgDirty((dirty) => {
      if (dirty && !force) return dirty;
      setCfgForm({
        workspace: st.config.workspace || '',
        model: st.config.model || '',
        effort: st.config.effort || '',
        permission_mode: st.config.permission_mode || '',
        owner_user_id: st.config.owner_user_id || '',
        allow_private: st.config.allow_private,
        allow_group: st.config.allow_group,
        restrict_to_owner: st.config.restrict_to_owner,
        allowed_users_text: (st.config.allowed_users || []).join('\n'),
        allowed_chats_text: (st.config.allowed_chats || []).join('\n'),
      });
      return false;
    });
  }, []);

  const fetchStatus = useCallback(
    async (forceForm = false) => {
      try {
        const st = await api.telegramStatus();
        setStatus(st);
        syncFormFromStatus(st, forceForm);
      } catch {
        // ignore
      }
    },
    [syncFormFromStatus]
  );

  useEffect(() => {
    fetchStatus(true);
  }, [fetchStatus]);

  useEffect(() => {
    if (!status?.config.configured) return;
    const timer = window.setInterval(() => fetchStatus(false), 4500);
    return () => window.clearInterval(timer);
  }, [status?.config.configured, fetchStatus]);

  const handleBind = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!botToken.trim()) return;
    setBusy(true);
    setMsg(null);
    try {
      const st = await api.bindTelegram({
        bot_token: botToken.trim(),
        owner_user_id: bindOwnerID.trim() || undefined,
      });
      setStatus(st);
      setBotToken('');
      setBindOwnerID('');
      syncFormFromStatus(st, true);
      setMsg({ ok: true, text: `已成功绑定 @${st.config.bot_username || 'Telegram Bot'} 并启动长轮询` });
    } catch (err) {
      setMsg({ ok: false, text: err instanceof Error ? err.message : '绑定失败' });
    } finally {
      setBusy(false);
    }
  };

  const handleToggleEnabled = async (enabled: boolean) => {
    setBusy(true);
    setMsg(null);
    try {
      const st = await api.updateTelegramConfig({ enabled });
      setStatus(st);
      setMsg({ ok: true, text: enabled ? '已开启 Telegram 通道' : '已暂停 Telegram 通道' });
    } catch (err) {
      setMsg({ ok: false, text: err instanceof Error ? err.message : '切换失败' });
    } finally {
      setBusy(false);
    }
  };

  const handleSaveConfig = async () => {
    setBusy(true);
    setMsg(null);
    try {
      const st = await api.updateTelegramConfig({
        workspace: cfgForm.workspace,
        model: cfgForm.model,
        effort: cfgForm.effort,
        permission_mode: cfgForm.permission_mode,
        owner_user_id: cfgForm.owner_user_id,
        allow_private: cfgForm.allow_private,
        allow_group: cfgForm.allow_group,
        restrict_to_owner: cfgForm.restrict_to_owner,
        allowed_users: splitList(cfgForm.allowed_users_text),
        allowed_chats: splitList(cfgForm.allowed_chats_text),
      });
      setStatus(st);
      syncFormFromStatus(st, true);
      setMsg({ ok: true, text: 'Telegram 通道配置已保存' });
    } catch (err) {
      setMsg({ ok: false, text: err instanceof Error ? err.message : '保存失败' });
    } finally {
      setBusy(false);
    }
  };

  const handleRestart = async () => {
    setBusy(true);
    setMsg(null);
    try {
      const st = await api.restartTelegram();
      setStatus(st);
      setMsg({ ok: true, text: '已重启 Telegram 长轮询服务' });
    } catch (err) {
      setMsg({ ok: false, text: err instanceof Error ? err.message : '重启失败' });
    } finally {
      setBusy(false);
    }
  };

  const handleTest = async () => {
    setBusy(true);
    setMsg(null);
    try {
      await api.testTelegram();
      setMsg({ ok: true, text: '测试消息已发送到 Telegram' });
    } catch (err) {
      setMsg({ ok: false, text: err instanceof Error ? err.message : '发送测试消息失败' });
    } finally {
      setBusy(false);
    }
  };

  const handleUnbind = async () => {
    if (!window.confirm('确认解除当前 Telegram 机器人绑定？')) return;
    setBusy(true);
    setMsg(null);
    try {
      const st = await api.unbindTelegram();
      setStatus(st);
      syncFormFromStatus(st, true);
      setMsg({ ok: true, text: '已解除 Telegram 机器人绑定' });
    } catch (err) {
      setMsg({ ok: false, text: err instanceof Error ? err.message : '解绑失败' });
    } finally {
      setBusy(false);
    }
  };

  const configured = Boolean(status?.config.configured);

  const badgeClass = status?.connected
    ? 'bg-emerald-50 text-emerald-700 dark:bg-emerald-500/15 dark:text-emerald-300'
    : status?.connection_state === 'connecting' || status?.connection_state === 'reconnecting'
      ? 'bg-amber-50 text-amber-700 dark:bg-amber-500/15 dark:text-amber-300'
      : status?.connection_state === 'error'
        ? 'bg-rose-50 text-rose-700 dark:bg-rose-500/15 dark:text-rose-300'
        : 'bg-slate-100 text-slate-600 dark:bg-slate-800 dark:text-slate-300';

  const badgeLabel = status?.connected
    ? '在线运行中'
    : status?.connection_state === 'connecting'
      ? '连接中...'
      : status?.connection_state === 'reconnecting'
        ? '自动重连中...'
        : status?.connection_state === 'error'
          ? '连接异常'
          : configured
            ? status?.config.enabled
              ? '等待连接'
              : '已暂停'
            : '未绑定';

  return (
    <section className="rounded-2xl border border-slate-200 bg-white p-5 shadow-xs dark:border-slate-800 dark:bg-slate-900/70">
      <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2.5">
          <TelegramIcon className="h-7 w-7 shrink-0" />
          <h3 className="text-sm font-semibold text-slate-900 dark:text-white">
            Telegram 机器人接入（私聊 / 群聊 @ / 按钮审批）
          </h3>
        </div>
        <div className="flex items-center gap-2">
          <span className={`rounded-full px-2.5 py-0.5 text-[11px] font-medium ${badgeClass}`}>
            {badgeLabel}
          </span>
          <button
            type="button"
            onClick={() => fetchStatus(false)}
            className="flex items-center gap-1 rounded-lg border border-slate-200 bg-slate-50 px-2.5 py-1 text-xs text-slate-700 hover:bg-slate-100 dark:border-slate-700 dark:bg-transparent dark:text-slate-300 dark:hover:bg-slate-800"
          >
            <RefreshCw className="h-3 w-3" />
            <span>刷新</span>
          </button>
        </div>
      </div>

      <p className="mb-4 text-xs text-slate-500 dark:text-slate-400">
        纯 Go 原生接入官方 Telegram Bot API，自动继承「网络与代理」配置，无需公网 Webhook。支持私聊、群聊 @ 提及、图片/文档附件，以及内联按钮一键审批工具权限。
      </p>

      {/* Bind Form when Unbound */}
      {!configured && (
        <form
          onSubmit={handleBind}
          className="space-y-3 rounded-xl border border-slate-200 bg-slate-50/80 p-4 dark:border-slate-800 dark:bg-slate-950/60"
        >
          <div className="text-xs">
            <div className="font-medium text-slate-800 dark:text-slate-200">
              使用 @BotFather 凭据连接
            </div>
            <div className="mt-0.5 text-slate-500 dark:text-slate-400">
              在 Telegram 中向 <code className="font-mono">@BotFather</code> 发送{' '}
              <code className="font-mono">/newbot</code> 获取 Bot Token，粘贴到下方即可校验并上线。
            </div>
          </div>

          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div className="sm:col-span-2">
              <label className="mb-1 block text-xs text-slate-700 dark:text-slate-300">
                Bot Token
              </label>
              <input
                type="password"
                value={botToken}
                onChange={(e) => setBotToken(e.target.value)}
                placeholder="例如 123456789:AAHxxxxxxxxxxxxxxxxxxxxxxxx"
                className="w-full rounded-xl border border-slate-300 bg-white px-3 py-2 font-mono text-xs text-slate-900 placeholder-slate-400 focus:border-sky-500 focus:outline-none dark:border-slate-700 dark:bg-slate-950 dark:text-white"
              />
            </div>
            <div className="sm:col-span-2">
              <label className="mb-1 block text-xs text-slate-700 dark:text-slate-300">
                可选：限定主人 Telegram User ID（填写后自动开启仅限主人）
              </label>
              <input
                type="text"
                value={bindOwnerID}
                onChange={(e) => setBindOwnerID(e.target.value)}
                placeholder="例如 123456789（留空则不限制）"
                className="w-full rounded-xl border border-slate-300 bg-white px-3 py-2 font-mono text-xs text-slate-900 placeholder-slate-400 focus:border-sky-500 focus:outline-none dark:border-slate-700 dark:bg-slate-950 dark:text-white"
              />
            </div>
          </div>

          <div className="flex justify-end">
            <button
              type="submit"
              disabled={busy || !botToken.trim()}
              className="flex items-center gap-1.5 rounded-xl bg-sky-600 px-4 py-2 text-xs font-medium text-white transition hover:bg-sky-500 disabled:opacity-40"
            >
              {busy ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <KeyRound className="h-3.5 w-3.5" />}
              <span>校验并连接</span>
            </button>
          </div>
        </form>
      )}

      {/* Bound Management & Config */}
      {configured && status && (
        <div className="space-y-4">
          <div className="flex flex-col gap-3 rounded-xl border border-slate-200 bg-slate-50/80 p-3.5 sm:flex-row sm:items-center sm:justify-between dark:border-slate-800 dark:bg-slate-950/60">
            <div className="space-y-0.5 text-xs">
              <div className="flex items-center gap-1.5 font-medium text-slate-800 dark:text-slate-200">
                {status.connected ? (
                  <CheckCircle2 className="h-4 w-4 text-emerald-500" />
                ) : (
                  <AlertCircle className="h-4 w-4 text-amber-500" />
                )}
                <span>
                  @{status.config.bot_username || 'Telegram Bot'}{' '}
                  {status.config.bot_id ? `(ID: ${status.config.bot_id})` : ''}
                </span>
              </div>
              {status.config.token_masked && (
                <div className="font-mono text-[11px] text-slate-500">
                  Token: {status.config.token_masked}
                </div>
              )}
            </div>

            <div className="flex flex-wrap items-center gap-2">
              <button
                type="button"
                disabled={busy}
                onClick={() => handleToggleEnabled(!status.config.enabled)}
                className={`rounded-xl px-3 py-1.5 text-xs font-medium transition ${
                  status.config.enabled
                    ? 'border border-amber-300 bg-white text-amber-700 hover:bg-amber-50 dark:border-amber-500/40 dark:bg-slate-900 dark:text-amber-300'
                    : 'bg-sky-600 text-white hover:bg-sky-500'
                }`}
              >
                {status.config.enabled ? '暂停服务' : '启用服务'}
              </button>
              <button
                type="button"
                disabled={busy}
                onClick={handleRestart}
                className="flex items-center gap-1 rounded-xl border border-slate-300 bg-white px-3 py-1.5 text-xs text-slate-700 hover:bg-slate-100 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-200"
              >
                <RotateCw className="h-3.5 w-3.5" />
                <span>重连</span>
              </button>
              <button
                type="button"
                disabled={busy || !status.can_send_test}
                onClick={handleTest}
                title={status.can_send_test ? '发送测试消息到 Telegram' : '请先在 Telegram 中给机器人发一条消息'}
                className="flex items-center gap-1 rounded-xl border border-sky-200 bg-sky-50 px-3 py-1.5 text-xs font-medium text-sky-700 hover:bg-sky-100 disabled:opacity-40 dark:border-sky-500/30 dark:bg-sky-500/10 dark:text-sky-300"
              >
                <Send className="h-3.5 w-3.5" />
                <span>测试消息</span>
              </button>
              <button
                type="button"
                disabled={busy}
                onClick={handleUnbind}
                className="flex items-center gap-1 rounded-xl border border-rose-200 bg-white px-3 py-1.5 text-xs text-rose-600 hover:bg-rose-50 dark:border-rose-500/30 dark:bg-slate-900 dark:text-rose-400"
              >
                <Trash2 className="h-3.5 w-3.5" />
                <span>解绑</span>
              </button>
            </div>
          </div>

          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div className="sm:col-span-2">
              <label className="mb-1 block text-xs text-slate-700 dark:text-slate-300">
                Telegram 默认工作区（留空继承全局：{defaultWorkspace || '/vol1'}）
              </label>
              <div className="flex gap-2">
                <input
                  type="text"
                  value={cfgForm.workspace}
                  onChange={(e) => {
                    setCfgForm({ ...cfgForm, workspace: e.target.value });
                    setCfgDirty(true);
                  }}
                  placeholder={defaultWorkspace || '/vol1'}
                  className="flex-1 rounded-xl border border-slate-300 bg-white px-3 py-2 font-mono text-xs text-slate-900 focus:border-indigo-500 focus:outline-none dark:border-slate-700 dark:bg-slate-950 dark:text-white"
                />
                <button
                  type="button"
                  onClick={() => setPickerOpen(true)}
                  className="flex shrink-0 items-center gap-1.5 rounded-xl border border-slate-200 bg-slate-50 px-3 py-2 text-xs text-slate-700 hover:bg-slate-100 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200"
                >
                  <FolderOpen className="h-3.5 w-3.5 text-amber-500" />
                  <span>浏览</span>
                </button>
              </div>
            </div>

            <div className="sm:col-span-2">
              <label className="mb-1 block text-xs text-slate-700 dark:text-slate-300">
                模型与思考强度（留空跟随全局默认）
              </label>
              <div ref={modelMenuAnchorRef} className="relative">
                <button
                  type="button"
                  onClick={() => setModelMenuOpen((v) => !v)}
                  title={modelSelectionDisplay.fullTitle}
                  className={`flex w-full items-center justify-between gap-2 rounded-xl border px-3 py-2 text-left text-xs transition ${
                    modelMenuOpen
                      ? 'border-indigo-500 bg-indigo-50/40 text-slate-900 ring-2 ring-indigo-500/15 dark:border-indigo-500/70 dark:bg-indigo-500/10 dark:text-white'
                      : 'border-slate-300 bg-white text-slate-900 hover:border-indigo-400 dark:border-slate-700 dark:bg-slate-950 dark:text-white dark:hover:border-slate-600'
                  }`}
                >
                  <div className="flex min-w-0 items-center gap-2">
                    <Sparkles className="h-3.5 w-3.5 shrink-0 text-indigo-500 dark:text-indigo-400" />
                    <span className="truncate font-medium">
                      {cfgForm.model || cfgForm.effort
                        ? modelSelectionDisplay.modelName
                        : '跟随全局默认'}
                    </span>
                    {modelSelectionDisplay.effortBadge && (
                      <span className="shrink-0 rounded-md bg-indigo-100/80 px-1.5 py-0.5 text-[10px] font-medium text-indigo-700 dark:bg-indigo-500/20 dark:text-indigo-300">
                        {modelSelectionDisplay.effortBadge}
                      </span>
                    )}
                  </div>
                  <ChevronDown
                    className={`h-4 w-4 shrink-0 text-slate-400 transition-transform ${
                      modelMenuOpen ? 'rotate-180' : ''
                    }`}
                  />
                </button>
                <ModelEffortMenu
                  open={modelMenuOpen}
                  placement="bottom"
                  model={cfgForm.model}
                  effort={cfgForm.effort}
                  models={models}
                  usage={usage}
                  usageLoading={usageLoading}
                  onSelect={(nextModel, nextEffort) => {
                    setCfgForm((prev) => ({
                      ...prev,
                      model: nextModel,
                      effort: nextEffort,
                    }));
                    setCfgDirty(true);
                  }}
                  onClose={() => setModelMenuOpen(false)}
                  onRefreshModels={onRefreshModels}
                  onRefreshUsage={onRefreshUsage}
                />
              </div>
            </div>

            <div>
              <label className="mb-1 block text-xs text-slate-700 dark:text-slate-300">权限模式</label>
              <select
                value={cfgForm.permission_mode}
                onChange={(e) => {
                  setCfgForm({ ...cfgForm, permission_mode: e.target.value });
                  setCfgDirty(true);
                }}
                className="w-full rounded-xl border border-slate-300 bg-white px-3 py-2 text-xs text-slate-900 dark:border-slate-700 dark:bg-slate-950 dark:text-white"
              >
                <option value="">跟随全局默认</option>
                <option value="default">标准模式 (default)</option>
                <option value="accept-edits">自动接受编辑 (accept-edits)</option>
                <option value="plan">仅规划 (plan)</option>
                <option value="bypass">跳过权限确认 (危险)</option>
              </select>
            </div>

            <div>
              <label className="mb-1 block text-xs text-slate-700 dark:text-slate-300">
                主人 User ID
              </label>
              <input
                type="text"
                value={cfgForm.owner_user_id}
                onChange={(e) => {
                  setCfgForm({ ...cfgForm, owner_user_id: e.target.value });
                  setCfgDirty(true);
                }}
                placeholder="例如 123456789"
                className="w-full rounded-xl border border-slate-300 bg-white px-3 py-2 font-mono text-xs text-slate-900 dark:border-slate-700 dark:bg-slate-950 dark:text-white"
              />
            </div>

            <div className="flex flex-wrap items-center gap-3 sm:col-span-2">
              <label className="flex cursor-pointer items-center gap-2 text-xs text-slate-700 dark:text-slate-300">
                <input
                  type="checkbox"
                  checked={cfgForm.allow_private}
                  onChange={(e) => {
                    setCfgForm({ ...cfgForm, allow_private: e.target.checked });
                    setCfgDirty(true);
                  }}
                />
                <span>允许私聊</span>
              </label>
              <label className="flex cursor-pointer items-center gap-2 text-xs text-slate-700 dark:text-slate-300">
                <input
                  type="checkbox"
                  checked={cfgForm.allow_group}
                  onChange={(e) => {
                    setCfgForm({ ...cfgForm, allow_group: e.target.checked });
                    setCfgDirty(true);
                  }}
                />
                <span>允许群聊 (@提及或回复)</span>
              </label>
              <label className="flex cursor-pointer items-center gap-2 text-xs text-slate-700 dark:text-slate-300">
                <input
                  type="checkbox"
                  checked={cfgForm.restrict_to_owner}
                  onChange={(e) => {
                    setCfgForm({ ...cfgForm, restrict_to_owner: e.target.checked });
                    setCfgDirty(true);
                  }}
                />
                <span>启用主人/白名单访问限制</span>
              </label>
            </div>

            <div>
              <label className="mb-1 block text-xs text-slate-700 dark:text-slate-300">
                允许的用户 ID 白名单
              </label>
              <textarea
                rows={2}
                value={cfgForm.allowed_users_text}
                onChange={(e) => {
                  setCfgForm({ ...cfgForm, allowed_users_text: e.target.value });
                  setCfgDirty(true);
                }}
                placeholder="每行或逗号分隔"
                className="w-full rounded-xl border border-slate-300 bg-white px-3 py-2 font-mono text-xs text-slate-900 dark:border-slate-700 dark:bg-slate-950 dark:text-white"
              />
            </div>

            <div>
              <label className="mb-1 block text-xs text-slate-700 dark:text-slate-300">
                允许的群组 Chat ID 白名单
              </label>
              <textarea
                rows={2}
                value={cfgForm.allowed_chats_text}
                onChange={(e) => {
                  setCfgForm({ ...cfgForm, allowed_chats_text: e.target.value });
                  setCfgDirty(true);
                }}
                placeholder="例如 -1001234567890"
                className="w-full rounded-xl border border-slate-300 bg-white px-3 py-2 font-mono text-xs text-slate-900 dark:border-slate-700 dark:bg-slate-950 dark:text-white"
              />
            </div>
          </div>

          <div className="flex items-center justify-end">
            <button
              type="button"
              disabled={busy || !cfgDirty}
              onClick={handleSaveConfig}
              className="flex items-center gap-1.5 rounded-xl bg-indigo-600 px-4 py-2 text-xs font-medium text-white transition hover:bg-indigo-500 disabled:opacity-40"
            >
              <Save className="h-3.5 w-3.5" />
              <span>保存 Telegram 配置</span>
            </button>
          </div>
        </div>
      )}

      {status?.last_error && (
        <div className="mt-3 rounded-xl border border-amber-200 bg-amber-50 px-3 py-2 text-xs text-amber-800 dark:border-amber-500/30 dark:bg-amber-500/10 dark:text-amber-300">
          最近异常：{status.last_error}
        </div>
      )}

      {msg && (
        <div className={`mt-2 text-xs ${msg.ok ? 'text-emerald-600 dark:text-emerald-400' : 'text-rose-600 dark:text-rose-400'}`}>
          {msg.text}
        </div>
      )}

      {status && status.logs && status.logs.length > 0 && (
        <div className="mt-3">
          <button
            type="button"
            onClick={() => setShowLogs((v) => !v)}
            className="text-xs font-medium text-slate-600 hover:text-indigo-600 dark:text-slate-400"
          >
            {showLogs ? '隐藏运行日志 ▲' : `查看运行日志（最近 ${status.logs.length} 行）▼`}
          </button>
          {showLogs && (
            <div className="mt-2 rounded-xl border border-slate-200 bg-slate-900 p-3 font-mono text-[11px] dark:border-slate-800 dark:bg-black/70">
              <div className="max-h-48 space-y-0.5 overflow-y-auto text-slate-200">
                {status.logs.map((l, i) => (
                  <div key={i} className="whitespace-pre-wrap break-all">
                    {l}
                  </div>
                ))}
              </div>
            </div>
          )}
        </div>
      )}

      <DirPickerModal
        open={pickerOpen}
        title="选择 Telegram 通道默认工作区目录"
        initialPath={cfgForm.workspace || defaultWorkspace || '/vol1'}
        onClose={() => setPickerOpen(false)}
        onSelect={(chosen) => {
          setCfgForm({ ...cfgForm, workspace: chosen });
          setCfgDirty(true);
          setPickerOpen(false);
        }}
      />
    </section>
  );
};
