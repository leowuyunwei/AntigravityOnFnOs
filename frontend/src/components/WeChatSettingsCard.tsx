import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import QRCode from 'qrcode';
import {
  QrCode,
  RefreshCw,
  RotateCw,
  Send,
  Trash2,
  Loader2,
  Save,
  FolderOpen,
  CheckCircle2,
  AlertCircle,
  X,
  ChevronDown,
  Sparkles,
} from 'lucide-react';
import { api } from '../api/client';
import type { AgyUsage, ModelOption, WeChatQRStatus, WeChatStatus } from '../types';
import { DirPickerModal } from './DirPickerModal';
import { ModelEffortMenu } from './ModelEffortMenu';
import { WeChatIcon } from './ChannelIcons';
import { resolveSelectionDisplay } from '../utils/modelCatalog';

interface WeChatSettingsCardProps {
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

export const WeChatSettingsCard: React.FC<WeChatSettingsCardProps> = ({
  models,
  usage,
  usageLoading = false,
  onRefreshModels,
  onRefreshUsage,
  defaultWorkspace,
}) => {
  const [status, setStatus] = useState<WeChatStatus | null>(null);
  const [busy, setBusy] = useState(false);
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null);
  const [showLogs, setShowLogs] = useState(false);

  const [qr, setQr] = useState<WeChatQRStatus | null>(null);
  const [qrDataURL, setQrDataURL] = useState('');

  const [cfgForm, setCfgForm] = useState({
    workspace: '',
    model: '',
    effort: '',
    permission_mode: '',
    owner_user_id: '',
    restrict_to_owner: true,
    allowed_users_text: '',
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

  const syncFormFromStatus = useCallback((st: WeChatStatus, force = false) => {
    setCfgDirty((dirty) => {
      if (dirty && !force) return dirty;
      setCfgForm({
        workspace: st.config.workspace || '',
        model: st.config.model || '',
        effort: st.config.effort || '',
        permission_mode: st.config.permission_mode || '',
        owner_user_id: st.config.owner_user_id || '',
        restrict_to_owner: st.config.restrict_to_owner,
        allowed_users_text: (st.config.allowed_users || []).join('\n'),
      });
      return false;
    });
  }, []);

  const fetchStatus = useCallback(
    async (forceForm = false) => {
      try {
        const st = await api.wechatStatus();
        setStatus(st);
        if (st.qr) setQr(st.qr);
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

  // Poll QR login state while active
  useEffect(() => {
    const active = qr && (qr.status === 'pending' || qr.status === 'scanned' || qr.status === 'connecting' || qr.status === 'starting');
    if (!active) return;
    const timer = window.setInterval(async () => {
      try {
        const next = await api.getWeChatQRStatus();
        setQr(next);
        if (next.status === 'connected') {
          setMsg({ ok: true, text: '微信扫码绑定成功，长轮询服务已自动启动。' });
          await fetchStatus(true);
        } else if (next.status === 'expired' || next.status === 'failed') {
          setMsg({ ok: false, text: next.error || '二维码已失效，请重新扫码。' });
        }
      } catch {
        // ignore
      }
    }, 1800);
    return () => window.clearInterval(timer);
  }, [qr, fetchStatus]);

  useEffect(() => {
    const url = qr?.verification_url;
    if (!url) {
      setQrDataURL('');
      return;
    }
    let cancelled = false;
    QRCode.toDataURL(url, { width: 220, margin: 1 })
      .then((dataUrl) => {
        if (!cancelled) setQrDataURL(dataUrl);
      })
      .catch(() => {
        if (!cancelled) setQrDataURL('');
      });
    return () => {
      cancelled = true;
    };
  }, [qr?.verification_url]);

  const handleStartQR = async () => {
    setBusy(true);
    setMsg(null);
    try {
      const attempt = await api.startWeChatQR();
      setQr(attempt);
    } catch (err) {
      setMsg({ ok: false, text: err instanceof Error ? err.message : '申请微信二维码失败' });
    } finally {
      setBusy(false);
    }
  };

  const handleCancelQR = async () => {
    try {
      const next = await api.cancelWeChatQR();
      setQr(next);
    } catch {
      setQr(null);
    }
  };

  const handleToggleEnabled = async (enabled: boolean) => {
    setBusy(true);
    setMsg(null);
    try {
      const st = await api.updateWeChatConfig({ enabled });
      setStatus(st);
      setMsg({ ok: true, text: enabled ? '已开启微信通道' : '已暂停微信通道' });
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
      const st = await api.updateWeChatConfig({
        workspace: cfgForm.workspace,
        model: cfgForm.model,
        effort: cfgForm.effort,
        permission_mode: cfgForm.permission_mode,
        owner_user_id: cfgForm.owner_user_id,
        restrict_to_owner: cfgForm.restrict_to_owner,
        allowed_users: splitList(cfgForm.allowed_users_text),
      });
      setStatus(st);
      syncFormFromStatus(st, true);
      setMsg({ ok: true, text: '微信通道配置已保存' });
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
      const st = await api.restartWeChat();
      setStatus(st);
      setMsg({ ok: true, text: '已重启微信长轮询服务' });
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
      await api.testWeChat();
      setMsg({ ok: true, text: '测试消息已发送到微信' });
    } catch (err) {
      setMsg({ ok: false, text: err instanceof Error ? err.message : '发送测试消息失败' });
    } finally {
      setBusy(false);
    }
  };

  const handleUnbind = async () => {
    if (!window.confirm('确认解除当前微信绑定？解除后需重新扫码接入。')) return;
    setBusy(true);
    setMsg(null);
    try {
      const st = await api.unbindWeChat();
      setStatus(st);
      setQr(null);
      syncFormFromStatus(st, true);
      setMsg({ ok: true, text: '已解除微信绑定' });
    } catch (err) {
      setMsg({ ok: false, text: err instanceof Error ? err.message : '解绑失败' });
    } finally {
      setBusy(false);
    }
  };

  const configured = Boolean(status?.config.configured);
  const qrActive = Boolean(
    qr && (qr.status === 'pending' || qr.status === 'scanned' || qr.status === 'connecting' || qr.status === 'starting')
  );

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
          <WeChatIcon className="h-7 w-7 shrink-0" />
          <h3 className="text-sm font-semibold text-slate-900 dark:text-white">
            微信远程通道（iLink 扫码直连）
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
        采用微信官方 iLink AI Bot 协议（纯 Go 长轮询），无需公网域名与 Node.js。手机微信扫码确认后即可直接在微信中向飞牛 NAS 上的 Antigravity 下达任务、发送图片/文件与审批操作。
      </p>

      {/* Unbound Action Bar */}
      {!configured && !qrActive && (
        <div className="flex flex-col gap-3 rounded-xl border border-slate-200 bg-slate-50/80 p-4 sm:flex-row sm:items-center sm:justify-between dark:border-slate-800 dark:bg-slate-950/60">
          <div className="text-xs">
            <div className="font-medium text-slate-800 dark:text-slate-200">尚未绑定微信通道</div>
            <div className="mt-0.5 text-slate-500 dark:text-slate-400">
              点击「微信扫码连接」，使用手机微信扫一扫并点击确认即可自动完成绑定与上线。
            </div>
          </div>
          <button
            type="button"
            disabled={busy}
            onClick={handleStartQR}
            className="flex shrink-0 items-center justify-center gap-1.5 rounded-xl bg-emerald-600 px-4 py-2 text-xs font-medium text-white transition hover:bg-emerald-500 disabled:opacity-50"
          >
            {busy ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <QrCode className="h-3.5 w-3.5" />}
            <span>微信扫码连接</span>
          </button>
        </div>
      )}

      {/* Active QR Code Panel */}
      {qrActive && qr && (
        <div className="mb-4 rounded-xl border border-emerald-200 bg-emerald-50/60 p-4 dark:border-emerald-500/30 dark:bg-emerald-950/20">
          <div className="flex flex-col items-center gap-4 sm:flex-row sm:items-start">
            <div className="flex h-[200px] w-[200px] shrink-0 items-center justify-center rounded-xl border border-slate-200 bg-white p-2 shadow-xs dark:border-slate-700">
              {qr.status === 'connecting' ? (
                <div className="flex flex-col items-center gap-2 text-xs text-slate-600">
                  <Loader2 className="h-7 w-7 animate-spin text-emerald-600" />
                  <span>授权成功，连接中...</span>
                </div>
              ) : qrDataURL ? (
                <img src={qrDataURL} alt="微信扫码登录二维码" className="h-full w-full object-contain" />
              ) : (
                <Loader2 className="h-6 w-6 animate-spin text-emerald-600" />
              )}
            </div>
            <div className="flex-1 space-y-2 text-xs">
              <div className="flex items-center justify-between gap-2">
                <span className="font-semibold text-slate-900 dark:text-white">
                  {qr.status === 'scanned' ? '已扫码，请在手机微信上点击确认' : '请使用手机微信扫一扫'}
                </span>
                <button
                  type="button"
                  onClick={handleCancelQR}
                  className="rounded-lg p-1 text-slate-400 hover:bg-white/70 hover:text-slate-700 dark:hover:bg-slate-800"
                  title="取消扫码"
                >
                  <X className="h-4 w-4" />
                </button>
              </div>
              <p className="text-slate-600 dark:text-slate-300">
                扫码确认后，凭据将自动加密保存至应用隔离目录，后续应用重启也会自动重连。
              </p>
              <div className="flex items-center gap-2 pt-1">
                <button
                  type="button"
                  onClick={handleStartQR}
                  className="rounded-lg border border-slate-200 bg-white px-3 py-1.5 text-xs text-slate-700 hover:bg-slate-50 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-200"
                >
                  刷新二维码
                </button>
                <button
                  type="button"
                  onClick={handleCancelQR}
                  className="rounded-lg px-3 py-1.5 text-xs text-slate-500 hover:text-slate-800 dark:text-slate-400"
                >
                  取消
                </button>
              </div>
            </div>
          </div>
        </div>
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
                <span>已绑定账号：{status.config.account_id_masked || status.config.account_id}</span>
              </div>
              {status.config.owner_user_id && (
                <div className="font-mono text-[11px] text-slate-500">
                  Owner ID: {status.config.owner_user_id}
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
                    : 'bg-emerald-600 text-white hover:bg-emerald-500'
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
                title={status.can_send_test ? '发送测试消息到微信' : '请先在微信中给机器人发一条消息'}
                className="flex items-center gap-1 rounded-xl border border-emerald-200 bg-emerald-50 px-3 py-1.5 text-xs font-medium text-emerald-700 hover:bg-emerald-100 disabled:opacity-40 dark:border-emerald-500/30 dark:bg-emerald-500/10 dark:text-emerald-300"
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
                微信默认工作区（留空继承全局：{defaultWorkspace || '/vol1'}）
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

            <div className="flex items-end">
              <label className="flex cursor-pointer items-center gap-2 rounded-xl border border-slate-200 bg-slate-50 px-3 py-2 text-xs text-slate-700 dark:border-slate-800 dark:bg-slate-950 dark:text-slate-300">
                <input
                  type="checkbox"
                  checked={cfgForm.restrict_to_owner}
                  onChange={(e) => {
                    setCfgForm({ ...cfgForm, restrict_to_owner: e.target.checked });
                    setCfgDirty(true);
                  }}
                />
                <span>仅允许绑定主人与白名单用户触发</span>
              </label>
            </div>

            <div className="sm:col-span-2">
              <label className="mb-1 block text-xs text-slate-700 dark:text-slate-300">
                额外允许的用户 ID 白名单（每行或逗号分隔）
              </label>
              <textarea
                rows={2}
                value={cfgForm.allowed_users_text}
                onChange={(e) => {
                  setCfgForm({ ...cfgForm, allowed_users_text: e.target.value });
                  setCfgDirty(true);
                }}
                placeholder="可选，留空仅允许扫码绑定本人使用"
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
              <span>保存微信配置</span>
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
        title="选择微信通道默认工作区目录"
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
