import React, { useEffect, useMemo, useRef, useState } from 'react';
import {
  Download,
  Globe,
  ShieldAlert,
  ShieldCheck,
  CheckCircle2,
  AlertCircle,
  Loader2,
  Save,
  KeyRound,
  FolderOpen,
  RefreshCw,
  Terminal,
  Radio,
  ExternalLink,
  RotateCw,
  Share2,
  ArrowLeft,
  Users,
  Plus,
  X,
  Gauge,
  Copy,
  Check,
  RotateCcw,
  Eye,
  EyeOff,
} from 'lucide-react';
import { api, streamAgyInstall } from '../api/client';
import type {
  AgyStatus,
  AgyUsage,
  AppSettings,
  AutoApproveAuditEntry,
  ModelOption,
  NASUser,
  PermissionMode,
  ProxyTestResult,
  QQBotStatus,
  RemoteControlStatus,
  TelegramStatus,
  UserMode,
  WeChatStatus,
} from '../types';
import { DirPickerModal } from './DirPickerModal';
import { ModelPickerButton } from './ModelPickerButton';
import { QQBotSettingsCard } from './QQBotSettingsCard';
import { WeChatSettingsCard } from './WeChatSettingsCard';
import { TelegramSettingsCard } from './TelegramSettingsCard';
import { QQIcon, WeChatIcon, TelegramIcon } from './ChannelIcons';
import {
  formatResetCountdown,
  getBucketShortLabel,
  getQuotaTone,
} from '../utils/quota';
import { copyToClipboard } from '../utils/fnosBridge';

type SettingsTabId = 'cli' | 'remote' | 'channels' | 'proxy' | 'chat' | 'security';
type RemoteChannelId = 'qqbot' | 'wechat' | 'telegram';

function buildFormFromSettings(settings: AppSettings) {
  return {
    http_proxy: settings.http_proxy || '',
    https_proxy: settings.https_proxy || '',
    no_proxy: settings.no_proxy || 'localhost,127.0.0.1,::1',
    default_model: settings.default_model || '',
    default_effort: settings.default_effort || '',
    default_permission_mode: (settings.default_permission_mode || 'default') as PermissionMode,
    allow_dangerous_skip: !!settings.allow_dangerous_skip,
    default_workspace: settings.default_workspace || '',
    agy_binary_path: settings.agy_binary_path || '',
    persistent_idle_minutes: settings.persistent_idle_minutes ?? 10,
    user_workspaces: { ...(settings.user_workspaces || {}) },
    user_modes: { ...(settings.user_modes || {}) },
    user_auto_approve: { ...(settings.user_auto_approve || {}) },
    auto_approve_extra_blocked: [...(settings.auto_approve_extra_blocked || [])],
  };
}

interface SettingsViewProps {
  settings: AppSettings | null;
  agyStatus: AgyStatus | null;
  models: ModelOption[];
  usage?: AgyUsage | null;
  usageLoading?: boolean;
  onRefreshModels?: () => void;
  onRefreshUsage?: () => void;
  onSettingsSaved: (s: AppSettings) => void;
  onAgyStatusUpdated: (st: AgyStatus) => void;
  onGoToTerminal: () => void;
}

export const SettingsView: React.FC<SettingsViewProps> = ({
  settings,
  agyStatus,
  models,
  usage,
  usageLoading = false,
  onRefreshModels,
  onRefreshUsage,
  onSettingsSaved,
  onAgyStatusUpdated,
  onGoToTerminal,
}) => {
  const [activeTab, setActiveTab] = useState<SettingsTabId>('cli');
  const [activeChannel, setActiveChannel] = useState<RemoteChannelId | null>(null);
  const [qqStatus, setQqStatus] = useState<QQBotStatus | null>(null);
  const [wechatStatus, setWechatStatus] = useState<WeChatStatus | null>(null);
  const [tgStatus, setTgStatus] = useState<TelegramStatus | null>(null);
  const [checkingVersion, setCheckingVersion] = useState(false);

  const [form, setForm] = useState({
    http_proxy: '',
    https_proxy: '',
    no_proxy: 'localhost,127.0.0.1,::1',
    default_model: '',
    default_effort: '',
    default_permission_mode: 'default' as PermissionMode,
    allow_dangerous_skip: false,
    default_workspace: '',
    agy_binary_path: '',
    persistent_idle_minutes: 10,
    user_workspaces: {} as Record<string, string>,
    user_modes: {} as Record<string, UserMode>,
    user_auto_approve: {} as Record<string, boolean>,
    auto_approve_extra_blocked: [] as string[],
  });
  const [extraBlockedDraft, setExtraBlockedDraft] = useState('');
  const [auditOpen, setAuditOpen] = useState(false);
  const [auditEntries, setAuditEntries] = useState<AutoApproveAuditEntry[]>([]);
  const [auditLoading, setAuditLoading] = useState(false);
  const [auditFilter, setAuditFilter] = useState<'all' | 'approved' | 'blocked'>('all');
  const [auditClearing, setAuditClearing] = useState(false);

  const [nasUsers, setNasUsers] = useState<NASUser[]>([]);
  const [usersLoading, setUsersLoading] = useState(false);
  const [newUserKey, setNewUserKey] = useState('');
  const [diagCopied, setDiagCopied] = useState(false);
  const diagTimerRef = useRef<number | null>(null);
  const saveMsgTimerRef = useRef<number | null>(null);
  const formInitializedRef = useRef(false);
  const installAbortRef = useRef<AbortController | null>(null);

  useEffect(() => {
    return () => {
      if (diagTimerRef.current !== null) {
        window.clearTimeout(diagTimerRef.current);
      }
      if (saveMsgTimerRef.current !== null) {
        window.clearTimeout(saveMsgTimerRef.current);
      }
      installAbortRef.current?.abort();
    };
  }, []);

  const [saving, setSaving] = useState(false);
  const [saveMsg, setSaveMsg] = useState<{ ok: boolean; text: string } | null>(null);
  const [installLogsCopied, setInstallLogsCopied] = useState(false);
  const [rcLogsCopied, setRcLogsCopied] = useState(false);

  const [testingProxy, setTestingProxy] = useState(false);
  const [proxyResult, setProxyResult] = useState<ProxyTestResult | null>(null);

  const [installing, setInstalling] = useState(false);
  const [installLogs, setInstallLogs] = useState<string[]>([]);
  const [installErr, setInstallErr] = useState('');

  const [curPwd, setCurPwd] = useState('');
  const [newPwd, setNewPwd] = useState('');
  const [confirmNewPwd, setConfirmNewPwd] = useState('');
  const [showCurPwd, setShowCurPwd] = useState(false);
  const [showNewPwd, setShowNewPwd] = useState(false);
  const [showConfirmNewPwd, setShowConfirmNewPwd] = useState(false);
  const [pwdBusy, setPwdBusy] = useState(false);
  const [pwdMsg, setPwdMsg] = useState<{ ok: boolean; text: string } | null>(null);

  const [pickerTarget, setPickerTarget] = useState<
    null | { kind: 'global' } | { kind: 'user'; userId: string; title: string }
  >(null);

  const [rcStatus, setRcStatus] = useState<RemoteControlStatus | null>(null);
  const [rcBusy, setRcBusy] = useState(false);
  const [rcMsg, setRcMsg] = useState<{ ok: boolean; text: string } | null>(null);
  const [showRcLogs, setShowRcLogs] = useState(false);

  const fetchRcStatus = async () => {
    try {
      const st = await api.remoteControlStatus();
      setRcStatus(st);
    } catch {
      // ignore
    }
  };

  const fetchChannelStatuses = async () => {
    await Promise.allSettled([
      api.qqBotStatus().then(setQqStatus),
      api.wechatStatus().then(setWechatStatus),
      api.telegramStatus().then(setTgStatus),
    ]);
  };

  const fetchNASUsers = async () => {
    setUsersLoading(true);
    try {
      const res = await api.listUsers();
      setNasUsers(Array.isArray(res.users) ? res.users : []);
    } catch {
      // ignore
    } finally {
      setUsersLoading(false);
    }
  };

  useEffect(() => {
    fetchRcStatus();
    fetchChannelStatuses();
    fetchNASUsers();
  }, []);

  useEffect(() => {
    const active = settings?.remote_control_enabled || rcStatus?.enabled;
    if (!active || activeTab !== 'remote') return;
    const timer = window.setInterval(() => {
      fetchRcStatus();
    }, 4000);
    return () => window.clearInterval(timer);
  }, [settings?.remote_control_enabled, rcStatus?.enabled, activeTab]);

  useEffect(() => {
    if (!settings || formInitializedRef.current) return;
    formInitializedRef.current = true;
    const init = buildFormFromSettings(settings);
    setForm(init);
    setExtraBlockedDraft(init.auto_approve_extra_blocked.join(', '));
  }, [settings]);

  const showSaveNotice = (ok: boolean, text: string) => {
    setSaveMsg({ ok, text });
    if (saveMsgTimerRef.current !== null) {
      window.clearTimeout(saveMsgTimerRef.current);
    }
    saveMsgTimerRef.current = window.setTimeout(() => {
      setSaveMsg(null);
      saveMsgTimerRef.current = null;
    }, 3500);
  };

  const handleSave = async () => {
    setSaving(true);
    setSaveMsg(null);
    try {
      const updated = await api.updateSettings(form);
      onSettingsSaved(updated);
      setForm(buildFormFromSettings(updated));
      setExtraBlockedDraft((updated.auto_approve_extra_blocked || []).join(', '));
      const st = await api.agyStatus(true);
      onAgyStatusUpdated(st);
      await fetchRcStatus();
      showSaveNotice(true, '设置已保存并生效');
    } catch (err) {
      showSaveNotice(false, err instanceof Error ? err.message : '保存失败');
    } finally {
      setSaving(false);
    }
  };

  const handleDiscard = () => {
    if (!settings) return;
    const next = buildFormFromSettings(settings);
    setForm(next);
    setExtraBlockedDraft(next.auto_approve_extra_blocked.join(', '));
    setSaveMsg(null);
  };

  const fetchAuditEntries = async () => {
    setAuditLoading(true);
    try {
      const res = await api.listAutoApproveAudit(100);
      setAuditEntries(Array.isArray(res.entries) ? res.entries : []);
    } catch {
      // ignore
    } finally {
      setAuditLoading(false);
    }
  };

  const handleClearAudit = async () => {
    setAuditClearing(true);
    try {
      await api.clearAutoApproveAudit();
      setAuditEntries([]);
    } catch {
      // ignore
    } finally {
      setAuditClearing(false);
    }
  };

  const handleToggleRemoteControl = async (enabled: boolean) => {
    setRcBusy(true);
    setRcMsg(null);
    try {
      const updated = await api.updateSettings({ remote_control_enabled: enabled });
      onSettingsSaved(updated);
      const st = await api.remoteControlStatus();
      setRcStatus(st);
      if (enabled) setShowRcLogs(true);
      setRcMsg({
        ok: true,
        text: enabled
          ? '已开启后台常驻远程控制，关闭网页也不会断开'
          : '已停止后台远程控制守护进程',
      });
    } catch (err) {
      setRcMsg({ ok: false, text: err instanceof Error ? err.message : '操作失败' });
    } finally {
      setRcBusy(false);
    }
  };

  const handleRestartRemoteControl = async () => {
    setRcBusy(true);
    setRcMsg(null);
    try {
      const st = await api.restartRemoteControl();
      setRcStatus(st);
      setRcMsg({ ok: true, text: '已重启后台远程控制服务' });
    } catch (err) {
      setRcMsg({ ok: false, text: err instanceof Error ? err.message : '重启失败' });
    } finally {
      setRcBusy(false);
    }
  };

  const handleTestProxy = async () => {
    setTestingProxy(true);
    setProxyResult(null);
    try {
      const res = await api.testProxy(form.http_proxy, form.https_proxy);
      setProxyResult(res);
    } catch (err) {
      setProxyResult({
        ok: false,
        latency_ms: 0,
        target_url: 'https://antigravity.google',
        error: err instanceof Error ? err.message : '测试失败',
      });
    } finally {
      setTestingProxy(false);
    }
  };

  const handleInstallAgy = async () => {
    if (installing) return;
    const controller = new AbortController();
    installAbortRef.current = controller;
    setInstalling(true);
    setInstallLogs([]);
    setInstallErr('');
    try {
      await streamAgyInstall(
        (line) => setInstallLogs((prev) => [...prev, line]),
        (done) => {
          if (done.status) onAgyStatusUpdated(done.status);
          if (!done.ok && done.error) setInstallErr(done.error);
        },
        controller.signal
      );
    } catch (err) {
      if (!controller.signal.aborted) {
        setInstallErr(err instanceof Error ? err.message : '安装中断');
      }
    } finally {
      if (installAbortRef.current === controller) {
        installAbortRef.current = null;
      }
      setInstalling(false);
    }
  };

  const handleRefreshStatus = async () => {
    setCheckingVersion(true);
    try {
      const st = await api.agyStatus(true);
      onAgyStatusUpdated(st);
    } catch {
      // ignore
    } finally {
      setCheckingVersion(false);
    }
  };

  const [authToggling, setAuthToggling] = useState(false);

  const handleToggleAuthDisabled = async (disabled: boolean) => {
    setPwdMsg(null);
    setAuthToggling(true);
    try {
      const updated = await api.updateSettings({ auth_disabled: disabled });
      onSettingsSaved(updated);
      setPwdMsg({
        ok: true,
        text: disabled ? '已关闭启动密码，下次打开将直接进入' : '已开启启动密码保护',
      });
    } catch (err) {
      setPwdMsg({ ok: false, text: err instanceof Error ? err.message : '切换失败' });
    } finally {
      setAuthToggling(false);
    }
  };

  const handleChangePassword = async (e: React.FormEvent) => {
    e.preventDefault();
    if (pwdBusy) return;
    setPwdMsg(null);
    if (newPwd.length < 6) {
      setPwdMsg({ ok: false, text: '新密码至少需要 6 位字符' });
      return;
    }
    if (!settings?.password_set && newPwd !== confirmNewPwd) {
      setPwdMsg({ ok: false, text: '两次输入的密码不一致' });
      return;
    }
    setPwdBusy(true);
    try {
      await api.changePassword(curPwd, newPwd);
      setCurPwd('');
      setNewPwd('');
      setConfirmNewPwd('');
      const refreshed = await api.getSettings();
      onSettingsSaved(refreshed);
      setPwdMsg({
        ok: true,
        text: settings?.password_set ? '访问密码已更新' : '启动密码已设置并自动开启保护',
      });
    } catch (err) {
      setPwdMsg({ ok: false, text: err instanceof Error ? err.message : '修改失败' });
    } finally {
      setPwdBusy(false);
    }
  };

  const categories: {
    id: SettingsTabId;
    label: string;
    desc: string;
    icon: React.ReactNode;
    iconColor: string;
    dotColor?: string;
    hasSave?: boolean;
  }[] = [
    {
      id: 'cli',
      label: 'CLI 与环境',
      desc: 'Antigravity CLI (agy) 安装状态、版本与隔离目录',
      icon: <Terminal className="h-4 w-4" />,
      iconColor: 'text-indigo-500 dark:text-indigo-400',
      dotColor: agyStatus?.installed ? 'bg-emerald-500' : 'bg-amber-500',
      hasSave: true,
    },
    {
      id: 'remote',
      label: '远程控制',
      desc: '官方 Remote Control 常驻守护进程与运行日志',
      icon: <Radio className="h-4 w-4" />,
      iconColor: 'text-violet-500 dark:text-violet-400',
      dotColor: rcStatus?.running ? 'bg-emerald-500' : undefined,
    },
    {
      id: 'channels',
      label: '远程通道',
      desc: '连接第三方消息通道，即可远程指挥飞牛 NAS 上的 Antigravity 执行任务。',
      icon: <Share2 className="h-4 w-4" />,
      iconColor: 'text-sky-500 dark:text-sky-400',
      dotColor:
        qqStatus?.connected || wechatStatus?.connected || tgStatus?.connected
          ? 'bg-emerald-500'
          : undefined,
    },
    {
      id: 'proxy',
      label: '网络与代理',
      desc: '仅注入本应用拉起的 agy 子进程与终端，不影响飞牛宿主机全局网络',
      icon: <Globe className="h-4 w-4" />,
      iconColor: 'text-cyan-500 dark:text-cyan-400',
      hasSave: true,
    },
    {
      id: 'chat',
      label: '对话与权限',
      desc: '默认工作区、模型、思考强度、长连接空闲超时与权限策略',
      icon: <ShieldAlert className="h-4 w-4" />,
      iconColor: 'text-amber-500 dark:text-amber-400',
      hasSave: true,
    },
    {
      id: 'security',
      label: '访问安全',
      desc: '应用启动密码保护与无密码直进切换',
      icon: <KeyRound className="h-4 w-4" />,
      iconColor: 'text-emerald-500 dark:text-emerald-400',
    },
  ];

  const currentCat = categories.find((c) => c.id === activeTab) || categories[0];

  const handleSelectTab = (id: SettingsTabId) => {
    setActiveTab(id);
    setActiveChannel(null);
    if (id === 'channels') {
      fetchChannelStatuses();
    } else if (id === 'remote') {
      fetchRcStatus();
    } else if (id === 'chat') {
      fetchNASUsers();
    }
  };

  const mergedUsers = useMemo(() => {
    const list: NASUser[] = [...nasUsers];
    const known = new Set(list.map((u) => u.id));
    const extraKeys = [
      ...Object.keys(form.user_workspaces || {}),
      ...Object.keys(form.user_modes || {}),
      ...Object.keys(form.user_auto_approve || {}),
    ];
    for (const key of extraKeys) {
      if (!known.has(key)) {
        const isName = key.startsWith('name:');
        list.push({
          id: key,
          uid: !isName && /^\d+$/.test(key) ? key : undefined,
          username: isName ? key.slice(5) : undefined,
          source: 'config',
        });
        known.add(key);
      }
    }
    return list;
  }, [nasUsers, form.user_workspaces, form.user_modes, form.user_auto_approve]);

  const setUserWorkspaceValue = (userId: string, value: string) => {
    setForm((prev) => {
      const next = { ...prev.user_workspaces };
      if (!value) {
        delete next[userId];
      } else {
        next[userId] = value;
      }
      return { ...prev, user_workspaces: next };
    });
  };

  const setUserModeValue = (userId: string, mode: UserMode) => {
    setForm((prev) => {
      const next = { ...prev.user_modes };
      if (mode === 'expert') {
        delete next[userId];
      } else {
        next[userId] = 'novice';
      }
      return { ...prev, user_modes: next };
    });
  };

  const setUserAutoApproveValue = (userId: string, enabled: boolean) => {
    setForm((prev) => {
      const next = { ...prev.user_auto_approve };
      if (!enabled) {
        delete next[userId];
      } else {
        next[userId] = true;
      }
      return { ...prev, user_auto_approve: next };
    });
  };

  const handleAddManualUser = () => {
    const trimmed = newUserKey.trim();
    if (!trimmed) return;
    if (!nasUsers.some((u) => u.id === trimmed)) {
      const isName = trimmed.startsWith('name:');
      const isDigits = !isName && /^\d+$/.test(trimmed);
      setNasUsers((prev) => [
        ...prev,
        {
          id: trimmed,
          uid: isDigits ? trimmed : undefined,
          username: isName ? trimmed.slice(5) : isDigits ? undefined : trimmed,
          source: 'config',
        },
      ]);
    }
    setNewUserKey('');
  };

  const dirtyTabs = useMemo(() => {
    if (!settings) {
      return { cli: false, proxy: false, chat: false };
    }
    const base = buildFormFromSettings(settings);
    const cli = form.agy_binary_path !== base.agy_binary_path;
    const proxy =
      form.http_proxy !== base.http_proxy ||
      form.https_proxy !== base.https_proxy ||
      form.no_proxy !== base.no_proxy;

    let chat =
      form.default_model !== base.default_model ||
      form.default_effort !== base.default_effort ||
      form.default_permission_mode !== base.default_permission_mode ||
      form.allow_dangerous_skip !== base.allow_dangerous_skip ||
      form.default_workspace !== base.default_workspace ||
      form.persistent_idle_minutes !== base.persistent_idle_minutes;

    if (!chat) {
      const prevMap = settings.user_workspaces || {};
      const curMap = form.user_workspaces || {};
      const prevKeys = Object.keys(prevMap).filter((k) => Boolean(prevMap[k]));
      const curKeys = Object.keys(curMap).filter((k) => Boolean(curMap[k]));
      if (prevKeys.length !== curKeys.length) {
        chat = true;
      } else {
        for (const k of curKeys) {
          if ((prevMap[k] || '') !== (curMap[k] || '')) {
            chat = true;
            break;
          }
        }
      }
    }
    if (!chat) {
      const prevModes = settings.user_modes || {};
      const curModes = form.user_modes || {};
      const prevModeKeys = Object.keys(prevModes).filter((k) => prevModes[k] === 'novice');
      const curModeKeys = Object.keys(curModes).filter((k) => curModes[k] === 'novice');
      if (prevModeKeys.length !== curModeKeys.length) {
        chat = true;
      } else {
        for (const k of curModeKeys) {
          if (prevModes[k] !== 'novice') {
            chat = true;
            break;
          }
        }
      }
    }
    if (!chat) {
      const prevAuto = settings.user_auto_approve || {};
      const curAuto = form.user_auto_approve || {};
      const prevAutoKeys = Object.keys(prevAuto).filter((k) => Boolean(prevAuto[k]));
      const curAutoKeys = Object.keys(curAuto).filter((k) => Boolean(curAuto[k]));
      if (prevAutoKeys.length !== curAutoKeys.length) {
        chat = true;
      } else {
        for (const k of curAutoKeys) {
          if (!prevAuto[k]) {
            chat = true;
            break;
          }
        }
      }
    }
    if (!chat) {
      const prevBlocked = (settings.auto_approve_extra_blocked || []).join(',');
      const curBlocked = (form.auto_approve_extra_blocked || []).join(',');
      if (prevBlocked !== curBlocked) chat = true;
    }
    return { cli, proxy, chat };
  }, [form, settings]);

  const isDirty = dirtyTabs.cli || dirtyTabs.proxy || dirtyTabs.chat;

  useEffect(() => {
    if (!isDirty) return;
    const handler = (e: BeforeUnloadEvent) => {
      e.preventDefault();
      e.returnValue = '';
    };
    window.addEventListener('beforeunload', handler);
    return () => window.removeEventListener('beforeunload', handler);
  }, [isDirty]);

  const handleCopyDiagnostics = async () => {
    const lines = [
      '=== Antigravity for fnOS 诊断信息 ===',
      'App Version: 0.1.51',
      `CLI Installed: ${agyStatus?.installed ? 'yes' : 'no'}`,
      `CLI Version: ${agyStatus?.version || 'unknown'}`,
      `CLI Latest: ${agyStatus?.latest_version || 'unknown'}`,
      `CLI Authenticated: ${agyStatus?.authenticated ? 'yes' : 'no'}`,
      `Proxy Active: ${agyStatus?.proxy_active ? 'yes' : 'no'}`,
      `Warm Sessions: ${agyStatus?.warm_sessions?.length ?? 0}`,
      `Remote Control: ${rcStatus?.state || 'unknown'} (enabled=${Boolean(settings?.remote_control_enabled)})`,
      `QQ Bot: ${qqStatus?.connection_state || 'unknown'} (configured=${Boolean(qqStatus?.config?.configured)})`,
      `WeChat: ${wechatStatus?.connection_state || 'unknown'} (configured=${Boolean(wechatStatus?.config?.configured)})`,
      `Telegram: ${tgStatus?.connection_state || 'unknown'} (configured=${Boolean(tgStatus?.config?.configured)})`,
      `Auth Disabled: ${Boolean(settings?.auth_disabled)}`,
      `Time: ${new Date().toISOString()}`,
    ];
    const ok = await copyToClipboard(lines.join('\n'));
    if (!ok) return;
    setDiagCopied(true);
    if (diagTimerRef.current !== null) {
      window.clearTimeout(diagTimerRef.current);
    }
    diagTimerRef.current = window.setTimeout(() => {
      setDiagCopied(false);
      diagTimerRef.current = null;
    }, 2000);
  };

  const formatChannelBadge = (st: {
    connected?: boolean;
    connection_state?: string;
    config?: { configured?: boolean; enabled?: boolean };
  } | null): {
    configured: boolean;
    connected: boolean;
    tone: 'emerald' | 'amber' | 'rose' | 'slate';
    text: string;
  } => {
    if (!st) return { configured: false, connected: false, tone: 'slate', text: '' };
    const configured = Boolean(st.config?.configured);
    const connected = Boolean(st.connected);
    if (connected) {
      return { configured, connected, tone: 'emerald', text: '在线' };
    }
    if (st.connection_state === 'connecting' || st.connection_state === 'reconnecting') {
      return { configured, connected, tone: 'amber', text: '连接中' };
    }
    if (st.connection_state === 'error') {
      return { configured, connected, tone: 'rose', text: '异常' };
    }
    if (configured) {
      return {
        configured,
        connected,
        tone: 'slate',
        text: st.config?.enabled ? '未连接' : '已暂停',
      };
    }
    return { configured, connected, tone: 'slate', text: '' };
  };

  const qqInfo = formatChannelBadge(qqStatus);
  const wechatInfo = formatChannelBadge(wechatStatus);
  const tgInfo = formatChannelBadge(tgStatus);

  return (
    <div className="flex h-full flex-col bg-slate-50 md:flex-row dark:bg-slate-950">
      {/* Mobile horizontal category navigation (< md) */}
      <div className="shrink-0 border-b border-slate-200 bg-white/95 px-3 py-2.5 backdrop-blur md:hidden dark:border-slate-800 dark:bg-slate-900/90">
        <div className="mb-2 flex items-center justify-between gap-2">
          <div className="min-w-0">
            <h1 className="text-sm font-semibold text-slate-900 dark:text-white">设置中心</h1>
            {saveMsg ? (
              <p
                className={`truncate text-[11px] ${
                  saveMsg.ok
                    ? 'text-emerald-600 dark:text-emerald-400'
                    : 'text-rose-600 dark:text-rose-400'
                }`}
              >
                {saveMsg.text}
              </p>
            ) : isDirty ? (
              <p className="flex items-center gap-1 truncate text-[11px] text-amber-600 dark:text-amber-400">
                <span className="h-1.5 w-1.5 rounded-full bg-amber-500" />
                <span>有未保存更改</span>
              </p>
            ) : null}
          </div>
          <div className="flex shrink-0 items-center gap-1.5">
            {isDirty && (
              <button
                type="button"
                onClick={handleDiscard}
                disabled={saving}
                title="还原未保存更改"
                aria-label="还原更改"
                className="flex items-center gap-1 rounded-xl border border-slate-200 bg-white px-2.5 py-1.5 text-xs font-medium text-slate-600 transition hover:bg-slate-100 disabled:opacity-50 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-300"
              >
                <RotateCcw className="h-3.5 w-3.5" />
                <span>还原</span>
              </button>
            )}
            <button
              type="button"
              onClick={handleSave}
              disabled={saving}
              className={`flex shrink-0 items-center gap-1.5 rounded-xl px-3 py-1.5 text-xs font-medium text-white transition disabled:opacity-50 ${
                isDirty
                  ? 'bg-amber-600 hover:bg-amber-500'
                  : 'bg-indigo-600 hover:bg-indigo-500'
              }`}
            >
              {saving ? (
                <Loader2 className="h-3.5 w-3.5 animate-spin" />
              ) : (
                <Save className="h-3.5 w-3.5" />
              )}
              <span>{isDirty ? '保存更改' : '保存设置'}</span>
            </button>
          </div>
        </div>

        <div className="flex items-center gap-1.5 overflow-x-auto pb-0.5 [scrollbar-width:none] [&::-webkit-scrollbar]:hidden">
          {categories.map((cat) => {
            const active = cat.id === activeTab;
            const tabDirty =
              cat.id === 'cli'
                ? dirtyTabs.cli
                : cat.id === 'proxy'
                  ? dirtyTabs.proxy
                  : cat.id === 'chat'
                    ? dirtyTabs.chat
                    : false;
            return (
              <button
                type="button"
                key={cat.id}
                onClick={() => handleSelectTab(cat.id)}
                className={`flex shrink-0 items-center gap-1.5 rounded-full border px-3 py-1.5 text-xs font-medium transition ${
                  active
                    ? 'border-indigo-500 bg-indigo-50 text-indigo-700 dark:border-indigo-500/70 dark:bg-indigo-500/15 dark:text-indigo-200'
                    : 'border-slate-200 bg-slate-50 text-slate-600 hover:text-slate-900 dark:border-slate-800 dark:bg-slate-950 dark:text-slate-400 dark:hover:text-slate-200'
                }`}
              >
                <span className={cat.iconColor}>{cat.icon}</span>
                <span>{cat.label}</span>
                {tabDirty ? (
                  <span
                    title="本页有未保存更改"
                    className="h-1.5 w-1.5 shrink-0 rounded-full bg-amber-500 ring-2 ring-amber-500/20"
                  />
                ) : cat.dotColor ? (
                  <span className={`h-1.5 w-1.5 shrink-0 rounded-full ${cat.dotColor}`} />
                ) : null}
              </button>
            );
          })}
        </div>
      </div>

      {/* Desktop Windows-11-style left category sidebar (>= md) */}
      <aside className="hidden w-56 shrink-0 flex-col border-r border-slate-200/90 bg-white/75 p-3 md:flex lg:w-60 dark:border-slate-800/90 dark:bg-slate-900/60">
        <div className="px-2.5 pt-1 pb-3">
          <h1 className="text-base font-semibold text-slate-900 dark:text-white">设置中心</h1>
          <p className="mt-0.5 text-[11px] text-slate-500 dark:text-slate-400">
            管理 CLI、通道、代理与安全策略
          </p>
        </div>

        <nav className="flex-1 space-y-1 overflow-y-auto">
          {categories.map((cat) => {
            const active = cat.id === activeTab;
            const tabDirty =
              cat.id === 'cli'
                ? dirtyTabs.cli
                : cat.id === 'proxy'
                  ? dirtyTabs.proxy
                  : cat.id === 'chat'
                    ? dirtyTabs.chat
                    : false;
            return (
              <button
                type="button"
                key={cat.id}
                onClick={() => handleSelectTab(cat.id)}
                className={`relative flex w-full items-center gap-2.5 rounded-xl px-3 py-2.5 text-left text-xs font-medium transition ${
                  active
                    ? 'bg-white text-slate-900 shadow-xs ring-1 ring-slate-200/90 dark:bg-slate-800/90 dark:text-white dark:ring-slate-700/80'
                    : 'text-slate-600 hover:bg-slate-100/80 hover:text-slate-900 dark:text-slate-400 dark:hover:bg-slate-800/50 dark:hover:text-slate-100'
                }`}
              >
                {active && (
                  <span className="absolute top-1/2 left-1 h-4 w-1 -translate-y-1/2 rounded-full bg-indigo-600 dark:bg-indigo-400" />
                )}
                <span className={`${cat.iconColor} shrink-0`}>{cat.icon}</span>
                <span className="min-w-0 flex-1 truncate">{cat.label}</span>
                {tabDirty ? (
                  <span
                    title="本页有未保存更改"
                    className="h-1.5 w-1.5 shrink-0 rounded-full bg-amber-500 ring-2 ring-amber-500/20"
                  />
                ) : cat.dotColor ? (
                  <span className={`h-1.5 w-1.5 shrink-0 rounded-full ${cat.dotColor}`} />
                ) : null}
              </button>
            );
          })}
        </nav>

        <div className="mt-3 space-y-2 border-t border-slate-200/80 pt-3 dark:border-slate-800/80">
          {saveMsg ? (
            <div
              className={`px-1 text-center text-[11px] ${
                saveMsg.ok
                  ? 'text-emerald-600 dark:text-emerald-400'
                  : 'text-rose-600 dark:text-rose-400'
              }`}
            >
              {saveMsg.text}
            </div>
          ) : isDirty ? (
            <div className="flex items-center justify-center gap-1.5 px-1 text-[11px] font-medium text-amber-600 dark:text-amber-400">
              <span className="h-1.5 w-1.5 rounded-full bg-amber-500" />
              <span>有未保存更改</span>
            </div>
          ) : null}
          <button
            type="button"
            onClick={handleSave}
            disabled={saving}
            className={`flex w-full items-center justify-center gap-1.5 rounded-xl px-3.5 py-2 text-xs font-medium text-white shadow-xs transition disabled:opacity-50 ${
              isDirty
                ? 'bg-amber-600 hover:bg-amber-500'
                : 'bg-indigo-600 hover:bg-indigo-500'
            }`}
          >
            {saving ? (
              <Loader2 className="h-3.5 w-3.5 animate-spin" />
            ) : (
              <Save className="h-3.5 w-3.5" />
            )}
            <span>{isDirty ? '保存未保存更改' : '保存全部设置'}</span>
          </button>
          {isDirty && (
            <button
              type="button"
              onClick={handleDiscard}
              disabled={saving}
              className="flex w-full items-center justify-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-600 transition hover:bg-slate-100 disabled:opacity-50 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-300 dark:hover:bg-slate-700"
            >
              <RotateCcw className="h-3 w-3" />
              <span>还原更改</span>
            </button>
          )}
        </div>
      </aside>

      {/* Right detail content pane */}
      <main className="min-w-0 flex-1 overflow-y-auto p-4 sm:p-6">
        <div className="mx-auto max-w-3xl space-y-5 pb-12">
          {/* Category page header (hidden when inside a sub-channel drill-down) */}
          {!(activeTab === 'channels' && activeChannel) && (
            <div className="flex flex-wrap items-start justify-between gap-3">
              <div>
                <h2 className="text-lg font-semibold text-slate-900 dark:text-white">
                  {currentCat.label}
                </h2>
                <p className="mt-0.5 text-xs text-slate-500 dark:text-slate-400">
                  {currentCat.desc}
                </p>
              </div>
              {currentCat.hasSave && (
                <div className="hidden items-center gap-2 md:flex">
                  {isDirty && (
                    <button
                      type="button"
                      onClick={handleDiscard}
                      disabled={saving}
                      className="flex items-center gap-1 rounded-xl border border-slate-200 bg-white px-2.5 py-1.5 text-xs font-medium text-slate-600 shadow-2xs transition hover:bg-slate-100 disabled:opacity-50 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-300 dark:hover:bg-slate-800"
                    >
                      <RotateCcw className="h-3 w-3" />
                      <span>还原更改</span>
                    </button>
                  )}
                  <button
                    type="button"
                    onClick={handleSave}
                    disabled={saving}
                    className={`flex items-center gap-1.5 rounded-xl border px-3 py-1.5 text-xs font-medium shadow-2xs transition disabled:opacity-50 ${
                      isDirty
                        ? 'border-amber-300 bg-amber-50 text-amber-800 hover:bg-amber-100 dark:border-amber-500/40 dark:bg-amber-500/15 dark:text-amber-300'
                        : 'border-slate-200 bg-white text-slate-700 hover:border-indigo-400 hover:text-indigo-600 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-200 dark:hover:border-indigo-500/60'
                    }`}
                  >
                    {saving ? (
                      <Loader2 className="h-3.5 w-3.5 animate-spin" />
                    ) : (
                      <Save className="h-3.5 w-3.5" />
                    )}
                    <span>{isDirty ? '保存更改' : '保存本页设置'}</span>
                  </button>
                </div>
              )}
            </div>
          )}

          {/* 1. CLI 与环境 */}
          {activeTab === 'cli' && (
            <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-4">
              <div className="rounded-2xl border border-slate-200 bg-white p-3.5 shadow-xs dark:border-slate-800 dark:bg-slate-900/70">
                <div className="text-[11px] text-slate-500 dark:text-slate-400">CLI 状态</div>
                <div className="mt-1 flex items-center gap-1.5 text-xs font-semibold text-slate-900 dark:text-white">
                  <span
                    className={`h-2 w-2 shrink-0 rounded-full ${
                      agyStatus?.installed ? 'bg-emerald-500' : 'bg-amber-500'
                    }`}
                  />
                  <span className="truncate font-mono">
                    {agyStatus?.installed ? agyStatus.version || '已安装' : '未安装'}
                  </span>
                </div>
              </div>
              <div className="rounded-2xl border border-slate-200 bg-white p-3.5 shadow-xs dark:border-slate-800 dark:bg-slate-900/70">
                <div className="text-[11px] text-slate-500 dark:text-slate-400">账号登录</div>
                <div className="mt-1 flex items-center gap-1.5 text-xs font-semibold text-slate-900 dark:text-white">
                  <span
                    className={`h-2 w-2 shrink-0 rounded-full ${
                      agyStatus?.authenticated ? 'bg-emerald-500' : 'bg-amber-500'
                    }`}
                  />
                  <span className="truncate">
                    {agyStatus?.authenticated ? '已登录' : '待登录'}
                  </span>
                </div>
              </div>
              <div className="rounded-2xl border border-slate-200 bg-white p-3.5 shadow-xs dark:border-slate-800 dark:bg-slate-900/70">
                <div className="text-[11px] text-slate-500 dark:text-slate-400">热会话连接</div>
                <div className="mt-1 flex items-baseline gap-1 text-xs font-semibold text-slate-900 tabular-nums dark:text-white">
                  <span>{agyStatus?.warm_sessions?.length ?? 0} 个</span>
                  <span className="text-[10px] font-normal text-slate-400">
                    ({form.persistent_idle_minutes}m)
                  </span>
                </div>
              </div>
              <div className="rounded-2xl border border-slate-200 bg-white p-3.5 shadow-xs dark:border-slate-800 dark:bg-slate-900/70">
                <div className="text-[11px] text-slate-500 dark:text-slate-400">在线通道</div>
                <div className="mt-1 text-xs font-semibold text-slate-900 tabular-nums dark:text-white">
                  {
                    [
                      qqInfo.connected,
                      wechatInfo.connected,
                      tgInfo.connected,
                      Boolean(rcStatus?.running),
                    ].filter(Boolean).length
                  }{' '}
                  个在线
                </div>
              </div>
            </div>
          )}

          {activeTab === 'cli' && (
            <section className="rounded-2xl border border-slate-200 bg-white p-5 shadow-xs dark:border-slate-800 dark:bg-slate-900/70">
              <div className="mb-4 flex items-center justify-between">
                <div className="flex items-center gap-2">
                  <Download className="h-4 w-4 text-indigo-500 dark:text-indigo-400" />
                  <h3 className="text-sm font-semibold text-slate-900 dark:text-white">
                    Antigravity CLI (`agy`) 状态与版本
                  </h3>
                </div>
                <div className="flex items-center gap-2">
                  <button
                    type="button"
                    onClick={() => void handleCopyDiagnostics()}
                    title="复制脱敏诊断摘要（不含任何密钥或密码）"
                    className="flex items-center gap-1 rounded-lg border border-slate-200 bg-slate-50 px-2.5 py-1 text-xs text-slate-700 hover:bg-slate-100 dark:border-slate-700 dark:bg-transparent dark:text-slate-300 dark:hover:bg-slate-800"
                  >
                    {diagCopied ? (
                      <Check className="h-3 w-3 text-emerald-500" />
                    ) : (
                      <Copy className="h-3 w-3" />
                    )}
                    <span>{diagCopied ? '已复制诊断' : '复制诊断信息'}</span>
                  </button>
                  <button
                    type="button"
                    disabled={checkingVersion}
                    onClick={handleRefreshStatus}
                    className="flex items-center gap-1 rounded-lg border border-slate-200 bg-slate-50 px-2.5 py-1 text-xs text-slate-700 hover:bg-slate-100 disabled:opacity-50 dark:border-slate-700 dark:bg-transparent dark:text-slate-300 dark:hover:bg-slate-800"
                  >
                    <RefreshCw className={`h-3 w-3 ${checkingVersion ? 'animate-spin' : ''}`} />
                    <span>{checkingVersion ? '检测中...' : '刷新检测'}</span>
                  </button>
                </div>
              </div>

              <div className="grid grid-cols-1 gap-3 rounded-xl border border-slate-200 bg-slate-50 p-4 text-xs sm:grid-cols-2 dark:border-slate-800 dark:bg-slate-950/70">
                <div>
                  <div className="text-slate-500">当前已安装版本</div>
                  <div className="mt-1 flex flex-wrap items-center gap-1.5 font-medium">
                    {agyStatus?.installed ? (
                      <>
                        <CheckCircle2 className="h-4 w-4 shrink-0 text-emerald-500 dark:text-emerald-400" />
                        <span className="font-mono text-slate-900 dark:text-slate-100">
                          {agyStatus.version || '已安装（版本未知）'}
                        </span>
                        {agyStatus.latest_version && !agyStatus.update_available && (
                          <span className="rounded-full bg-emerald-50 px-2 py-0.5 text-[10px] font-medium text-emerald-700 dark:bg-emerald-500/15 dark:text-emerald-300">
                            已是最新
                          </span>
                        )}
                      </>
                    ) : (
                      <>
                        <AlertCircle className="h-4 w-4 shrink-0 text-amber-500 dark:text-amber-400" />
                        <span className="text-amber-700 dark:text-amber-300">未安装</span>
                      </>
                    )}
                  </div>
                </div>

                <div>
                  <div className="text-slate-500">官方最新版本</div>
                  <div className="mt-1 flex flex-wrap items-center gap-1.5 font-medium">
                    {agyStatus?.latest_version ? (
                      <>
                        <span className="font-mono text-slate-900 dark:text-slate-100">
                          v{agyStatus.latest_version}
                        </span>
                        {agyStatus.installed && agyStatus.update_available && (
                          <span className="rounded-full bg-amber-100 px-2 py-0.5 text-[10px] font-medium text-amber-800 dark:bg-amber-500/20 dark:text-amber-300">
                            有新版本
                          </span>
                        )}
                      </>
                    ) : (
                      <span className="text-slate-400">
                        {agyStatus?.version_check_error || '暂未获取到版本信息'}
                      </span>
                    )}
                  </div>
                </div>

                <div>
                  <div className="text-slate-500">登录凭据状态</div>
                  <div className="mt-1 flex items-center gap-1.5 font-medium">
                    {agyStatus?.authenticated ? (
                      <span className="text-emerald-700 dark:text-emerald-300">
                        已检测到本地凭据
                      </span>
                    ) : (
                      <button
                        type="button"
                        onClick={onGoToTerminal}
                        className="flex items-center gap-1 text-indigo-600 hover:underline dark:text-indigo-400"
                      >
                        <Terminal className="h-3.5 w-3.5" />
                        <span>前往终端完成首次登录</span>
                      </button>
                    )}
                  </div>
                </div>

                <div>
                  <div className="text-slate-500">可执行文件路径</div>
                  <div className="mt-1 break-all font-mono text-slate-700 dark:text-slate-300">
                    {agyStatus?.binary_path || '—'}
                  </div>
                </div>

                <div className="sm:col-span-2">
                  <div className="text-slate-500">持久化隔离目录 (TRIM_PKGVAR / HOME)</div>
                  <div className="mt-1 break-all font-mono text-slate-500 dark:text-slate-400">
                    {settings?.home_dir || agyStatus?.home_dir || '—'}
                  </div>
                </div>
              </div>

              <div className="mt-4 flex flex-col gap-3 sm:flex-row sm:items-center">
                {(!agyStatus?.installed || agyStatus?.update_available) && (
                  <button
                    type="button"
                    onClick={handleInstallAgy}
                    disabled={installing}
                    className="flex shrink-0 items-center justify-center gap-1.5 rounded-xl bg-emerald-600 px-4 py-2 text-xs font-medium text-white transition hover:bg-emerald-500 disabled:opacity-50"
                  >
                    {installing ? (
                      <Loader2 className="h-3.5 w-3.5 animate-spin" />
                    ) : (
                      <Download className="h-3.5 w-3.5" />
                    )}
                    <span>
                      {installing
                        ? '正在安装 / 升级...'
                        : agyStatus?.installed
                          ? `升级 agy (v${agyStatus.latest_version})`
                          : '一键安装 agy'}
                    </span>
                  </button>
                )}

                <div className="flex flex-1 items-center gap-2">
                  <input
                    type="text"
                    value={form.agy_binary_path}
                    onChange={(e) => setForm({ ...form, agy_binary_path: e.target.value })}
                    placeholder="可选：手动指定 agy 二进制路径（留空自动探测）"
                    className="w-full rounded-xl border border-slate-300 bg-white px-3 py-2 font-mono text-xs text-slate-800 placeholder-slate-400 focus:border-indigo-500 focus:outline-none dark:border-slate-700 dark:bg-slate-950 dark:text-slate-200 dark:placeholder-slate-500"
                  />
                </div>
              </div>

              {(installLogs.length > 0 || installErr) && (
                <div className="mt-4 rounded-xl border border-slate-200 bg-slate-900 p-3 font-mono text-[11px] dark:border-slate-800 dark:bg-black/70">
                  {installLogs.length > 0 && (
                    <div className="mb-2 flex justify-end border-b border-slate-800 pb-1.5">
                      <button
                        type="button"
                        onClick={async () => {
                          const ok = await copyToClipboard(
                            installLogs.join('\n') + (installErr ? `\n${installErr}` : '')
                          );
                          if (ok) {
                            setInstallLogsCopied(true);
                            window.setTimeout(() => setInstallLogsCopied(false), 1800);
                          }
                        }}
                        className="inline-flex items-center gap-1 rounded px-1.5 py-0.5 font-sans text-[10px] text-slate-300 transition hover:bg-slate-800 hover:text-white"
                      >
                        {installLogsCopied ? (
                          <Check className="h-3 w-3 text-emerald-400" />
                        ) : (
                          <Copy className="h-3 w-3" />
                        )}
                        <span>{installLogsCopied ? '已复制' : '复制日志'}</span>
                      </button>
                    </div>
                  )}
                  <div className="max-h-48 space-y-0.5 overflow-y-auto text-slate-200">
                    {installLogs.map((l, i) => (
                      <div key={i} className="whitespace-pre-wrap break-all">
                        {l}
                      </div>
                    ))}
                  </div>
                  {installErr && <div className="mt-2 text-rose-400">{installErr}</div>}
                </div>
              )}
            </section>
          )}

          {activeTab === 'cli' && (
            <section className="rounded-2xl border border-slate-200 bg-white p-5 shadow-xs dark:border-slate-800 dark:bg-slate-900/70">
              <div className="mb-4 flex items-center justify-between">
                <div className="flex items-center gap-2">
                  <Gauge className="h-4 w-4 text-indigo-500 dark:text-indigo-400" />
                  <h3 className="text-sm font-semibold text-slate-900 dark:text-white">
                    模型配额使用情况
                  </h3>
                </div>
                {onRefreshUsage && (
                  <button
                    type="button"
                    disabled={usageLoading}
                    onClick={onRefreshUsage}
                    className="flex items-center gap-1 rounded-lg border border-slate-200 bg-slate-50 px-2.5 py-1 text-xs text-slate-700 hover:bg-slate-100 disabled:opacity-50 dark:border-slate-700 dark:bg-transparent dark:text-slate-300 dark:hover:bg-slate-800"
                  >
                    <RefreshCw className={`h-3 w-3 ${usageLoading ? 'animate-spin' : ''}`} />
                    <span>{usageLoading ? '查询中...' : '刷新额度'}</span>
                  </button>
                )}
              </div>

              {usage?.available && usage.groups && usage.groups.length > 0 ? (
                <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                  {usage.groups.map((grp) => {
                    const orderedBuckets = [...grp.buckets].sort((a, b) => {
                      if (a.window === b.window) return 0;
                      if (a.window === '5h') return -1;
                      if (b.window === '5h') return 1;
                      return 0;
                    });
                    return (
                      <div
                        key={grp.name}
                        className="rounded-xl border border-slate-200 bg-slate-50/80 p-3.5 dark:border-slate-800 dark:bg-slate-950/60"
                      >
                        <div className="text-xs font-semibold text-slate-800 dark:text-slate-100">
                          {grp.name}
                        </div>
                        {grp.models && grp.models.length > 0 && (
                          <div className="mt-0.5 truncate text-[11px] text-slate-400" title={grp.models.join(', ')}>
                            {grp.models.join(' · ')}
                          </div>
                        )}
                        <div className="mt-3 space-y-2.5">
                          {orderedBuckets.map((bucket) => {
                            const tone = getQuotaTone(bucket.remaining_percent);
                            const reset = formatResetCountdown(
                              bucket.reset_time,
                              bucket.remaining_percent
                            );
                            return (
                              <div key={bucket.id || bucket.window || bucket.name} className="space-y-1">
                                <div className="flex items-center justify-between text-[11px]">
                                  <span className="text-slate-600 dark:text-slate-300">
                                    {getBucketShortLabel(bucket)}剩余
                                  </span>
                                  <span className={`font-semibold tabular-nums ${tone.text}`}>
                                    {bucket.remaining_percent}%
                                  </span>
                                </div>
                                <div className="h-2 w-full overflow-hidden rounded-full bg-slate-200/80 dark:bg-slate-800">
                                  <div
                                    className={`h-full rounded-full transition-all ${tone.bar}`}
                                    style={{
                                      width: `${Math.max(0, Math.min(100, bucket.remaining_percent))}%`,
                                    }}
                                  />
                                </div>
                                {reset && (
                                  <div className="text-right text-[10px] text-slate-400">
                                    {reset}
                                  </div>
                                )}
                              </div>
                            );
                          })}
                        </div>
                      </div>
                    );
                  })}
                </div>
              ) : (
                <div className="rounded-xl border border-dashed border-slate-200 px-4 py-6 text-center text-xs text-slate-400 dark:border-slate-800">
                  {usageLoading ? '正在查询模型配额...' : usage?.error || '暂无额度数据，请确认 agy 已登录后点击「刷新额度」'}
                </div>
              )}
            </section>
          )}

          {/* 2. 远程控制 */}
          {activeTab === 'remote' && (
            <section className="rounded-2xl border border-slate-200 bg-white p-5 shadow-xs dark:border-slate-800 dark:bg-slate-900/70">
              <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
                <div className="flex items-center gap-2">
                  <Radio className="h-4 w-4 text-indigo-500 dark:text-indigo-400" />
                  <h3 className="text-sm font-semibold text-slate-900 dark:text-white">
                    官方远程控制（Remote Control 常驻服务）
                  </h3>
                </div>
                <div className="flex items-center gap-2">
                  <span
                    className={`rounded-full px-2.5 py-0.5 text-[11px] font-medium ${
                      rcStatus?.running
                        ? 'bg-emerald-50 text-emerald-700 dark:bg-emerald-500/15 dark:text-emerald-300'
                        : rcStatus?.state === 'starting' || rcStatus?.state === 'restarting'
                          ? 'bg-amber-50 text-amber-700 dark:bg-amber-500/15 dark:text-amber-300'
                          : rcStatus?.state === 'error'
                            ? 'bg-rose-50 text-rose-700 dark:bg-rose-500/15 dark:text-rose-300'
                            : 'bg-slate-100 text-slate-600 dark:bg-slate-800 dark:text-slate-300'
                    }`}
                  >
                    {rcStatus?.running
                      ? `运行中${rcStatus.pid ? ` (PID ${rcStatus.pid})` : ''}`
                      : rcStatus?.state === 'starting'
                        ? '启动中...'
                        : rcStatus?.state === 'restarting'
                          ? `自动重连中（已重试 ${rcStatus.restart_count} 次）`
                          : rcStatus?.state === 'error'
                            ? '运行异常'
                            : '未开启'}
                  </span>
                  <button
                    type="button"
                    onClick={fetchRcStatus}
                    className="flex items-center gap-1 rounded-lg border border-slate-200 bg-slate-50 px-2.5 py-1 text-xs text-slate-700 hover:bg-slate-100 dark:border-slate-700 dark:bg-transparent dark:text-slate-300 dark:hover:bg-slate-800"
                  >
                    <RefreshCw className="h-3 w-3" />
                    <span>刷新</span>
                  </button>
                </div>
              </div>

              <p className="mb-4 text-xs text-slate-500 dark:text-slate-400">
                由后端直接托管常驻 <code className="font-mono">agy remote-control serve</code>
                ，解决在 Web 终端里执行 <code className="font-mono">/remote-control</code>{' '}
                切页面或关浏览器即断开的问题。自动继承本页的代理配置与登录凭据，异常退出自动拉起，开机随应用自启。
              </p>

              <div className="flex flex-col gap-3 rounded-xl border border-slate-200 bg-slate-50/80 p-3.5 sm:flex-row sm:items-center sm:justify-between dark:border-slate-800 dark:bg-slate-950/60">
                <div className="text-xs">
                  <div className="font-medium text-slate-800 dark:text-slate-200">
                    后台常驻远程控制守护进程
                  </div>
                  <div className="mt-0.5 text-slate-500 dark:text-slate-400">
                    开启后，在任意电脑或手机浏览器打开{' '}
                    <a
                      href="https://antigravity.google.com"
                      target="_blank"
                      rel="noopener noreferrer"
                      className="inline-flex items-center gap-0.5 font-medium text-indigo-600 hover:underline dark:text-indigo-400"
                    >
                      <span>antigravity.google.com</span>
                      <ExternalLink className="h-3 w-3" />
                    </a>{' '}
                    使用同一 Google 账号登录即可连接本台飞牛 NAS。
                  </div>
                </div>
                <div className="flex shrink-0 flex-wrap items-center gap-2">
                  {settings?.remote_control_enabled ? (
                    <>
                      <button
                        type="button"
                        disabled={rcBusy}
                        onClick={handleRestartRemoteControl}
                        className="flex items-center gap-1 rounded-xl border border-slate-300 bg-white px-3 py-2 text-xs font-medium text-slate-700 transition hover:bg-slate-100 disabled:opacity-40 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-200 dark:hover:bg-slate-800"
                      >
                        <RotateCw className={`h-3.5 w-3.5 ${rcBusy ? 'animate-spin' : ''}`} />
                        <span>重启服务</span>
                      </button>
                      <button
                        type="button"
                        disabled={rcBusy}
                        onClick={() => handleToggleRemoteControl(false)}
                        className="rounded-xl border border-rose-300 bg-white px-3.5 py-2 text-xs font-medium text-rose-700 transition hover:bg-rose-50 disabled:opacity-40 dark:border-rose-500/40 dark:bg-slate-900 dark:text-rose-300 dark:hover:bg-rose-500/10"
                      >
                        {rcBusy ? '处理中...' : '关闭远程控制'}
                      </button>
                    </>
                  ) : (
                    <button
                      type="button"
                      disabled={rcBusy || !agyStatus?.installed}
                      onClick={() => handleToggleRemoteControl(true)}
                      title={!agyStatus?.installed ? '请先在「CLI 与环境」中安装 agy CLI' : '开启后台常驻远程控制'}
                      className="flex items-center gap-1.5 rounded-xl bg-indigo-600 px-3.5 py-2 text-xs font-medium text-white transition hover:bg-indigo-500 disabled:cursor-not-allowed disabled:opacity-40"
                    >
                      {rcBusy ? (
                        <Loader2 className="h-3.5 w-3.5 animate-spin" />
                      ) : (
                        <Radio className="h-3.5 w-3.5" />
                      )}
                      <span>{rcBusy ? '启动中...' : '开启远程控制'}</span>
                    </button>
                  )}
                </div>
              </div>

              {rcStatus?.last_error && (
                <div className="mt-3 rounded-xl border border-amber-200 bg-amber-50 px-3 py-2 text-xs text-amber-800 dark:border-amber-500/30 dark:bg-amber-500/10 dark:text-amber-300">
                  最近异常：{rcStatus.last_error}
                </div>
              )}

              {rcMsg && (
                <div
                  className={`mt-2 text-xs ${
                    rcMsg.ok
                      ? 'text-emerald-600 dark:text-emerald-400'
                      : 'text-rose-600 dark:text-rose-400'
                  }`}
                >
                  {rcMsg.text}
                </div>
              )}

              {rcStatus && rcStatus.logs && rcStatus.logs.length > 0 && (
                <div className="mt-3">
                  <button
                    type="button"
                    onClick={() => setShowRcLogs((v) => !v)}
                    className="text-xs font-medium text-slate-600 hover:text-indigo-600 dark:text-slate-400 dark:hover:text-indigo-400"
                  >
                    {showRcLogs ? '隐藏运行日志 ▲' : `查看运行日志（最近 ${rcStatus.logs.length} 行）▼`}
                  </button>
                  {showRcLogs && (
                    <div className="mt-2 rounded-xl border border-slate-200 bg-slate-900 p-3 font-mono text-[11px] dark:border-slate-800 dark:bg-black/70">
                      <div className="mb-2 flex justify-end border-b border-slate-800 pb-1.5">
                        <button
                          type="button"
                          onClick={async () => {
                            const ok = await copyToClipboard(rcStatus.logs.join('\n'));
                            if (ok) {
                              setRcLogsCopied(true);
                              window.setTimeout(() => setRcLogsCopied(false), 1800);
                            }
                          }}
                          className="inline-flex items-center gap-1 rounded px-1.5 py-0.5 font-sans text-[10px] text-slate-300 transition hover:bg-slate-800 hover:text-white"
                        >
                          {rcLogsCopied ? (
                            <Check className="h-3 w-3 text-emerald-400" />
                          ) : (
                            <Copy className="h-3 w-3" />
                          )}
                          <span>{rcLogsCopied ? '已复制' : '复制日志'}</span>
                        </button>
                      </div>
                      <div className="max-h-48 space-y-0.5 overflow-y-auto text-slate-200">
                        {rcStatus.logs.map((l, i) => (
                          <div key={i} className="whitespace-pre-wrap break-all">
                            {l}
                          </div>
                        ))}
                      </div>
                    </div>
                  )}
                </div>
              )}
            </section>
          )}

          {/* 3. 远程通道 (Channel Cards Grid -> Drill-down into QQ / WeChat / Telegram) */}
          {activeTab === 'channels' &&
            (activeChannel ? (
              <div className="space-y-4">
                <div className="flex items-center justify-between gap-2">
                  <button
                    type="button"
                    onClick={() => {
                      setActiveChannel(null);
                      fetchChannelStatuses();
                    }}
                    className="flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 shadow-2xs transition hover:border-indigo-400 hover:text-indigo-600 dark:border-slate-800 dark:bg-slate-900 dark:text-slate-200 dark:hover:border-slate-600"
                  >
                    <ArrowLeft className="h-3.5 w-3.5" />
                    <span>返回远程通道</span>
                  </button>
                  <span className="text-xs text-slate-400">
                    远程通道 /{' '}
                    {activeChannel === 'qqbot'
                      ? 'QQ 机器人'
                      : activeChannel === 'wechat'
                        ? '微信'
                        : 'Telegram'}
                  </span>
                </div>

                {activeChannel === 'qqbot' && (
                  <QQBotSettingsCard
                    models={models}
                    usage={usage}
                    usageLoading={usageLoading}
                    onRefreshModels={onRefreshModels}
                    onRefreshUsage={onRefreshUsage}
                    defaultWorkspace={form.default_workspace}
                  />
                )}
                {activeChannel === 'wechat' && (
                  <WeChatSettingsCard
                    models={models}
                    usage={usage}
                    usageLoading={usageLoading}
                    onRefreshModels={onRefreshModels}
                    onRefreshUsage={onRefreshUsage}
                    defaultWorkspace={form.default_workspace}
                  />
                )}
                {activeChannel === 'telegram' && (
                  <TelegramSettingsCard
                    models={models}
                    usage={usage}
                    usageLoading={usageLoading}
                    onRefreshModels={onRefreshModels}
                    onRefreshUsage={onRefreshUsage}
                    defaultWorkspace={form.default_workspace}
                  />
                )}
              </div>
            ) : (
              <div className="grid grid-cols-1 gap-3.5 sm:grid-cols-2">
                {[
                  {
                    id: 'qqbot' as RemoteChannelId,
                    name: 'QQ 机器人',
                    desc: 'QQ 聊天窗口直接下达指令，随时查看执行进度，支持私聊、群聊 @、附件传输与 QQ 端权限审批。',
                    icon: <QQIcon className="h-9 w-9 shrink-0" />,
                    info: qqInfo,
                    hoverBorder: 'hover:border-sky-300/80 dark:hover:border-sky-500/40',
                  },
                  {
                    id: 'wechat' as RemoteChannelId,
                    name: '微信',
                    desc: '微信扫码一键绑定 iLink 通道，在微信里直接下发指令、发送图片/文件并实时接收执行结果。',
                    icon: <WeChatIcon className="h-9 w-9 shrink-0" />,
                    info: wechatInfo,
                    hoverBorder: 'hover:border-emerald-300/80 dark:hover:border-emerald-500/40',
                  },
                  {
                    id: 'telegram' as RemoteChannelId,
                    name: 'Telegram',
                    desc: '填写 @BotFather 凭据即可接入，支持私聊、群聊 @、附件分析与内联按钮一键审批权限。',
                    icon: <TelegramIcon className="h-9 w-9 shrink-0" />,
                    info: tgInfo,
                    hoverBorder: 'hover:border-sky-300/80 dark:hover:border-sky-500/40',
                  },
                ].map((ch) => (
                  <div
                    key={ch.id}
                    className={`flex flex-col justify-between rounded-2xl border border-slate-200 bg-white p-4 shadow-xs transition duration-150 hover:-translate-y-0.5 hover:shadow-sm dark:border-slate-800 dark:bg-slate-900/70 ${ch.hoverBorder}`}
                  >
                    <div className="flex items-center justify-between gap-3">
                      <div className="flex min-w-0 items-center gap-2.5">
                        {ch.icon}
                        <div className="min-w-0">
                          <div className="flex items-center gap-1.5">
                            <span className="truncate text-sm font-semibold text-slate-900 dark:text-white">
                              {ch.name}
                            </span>
                            {ch.info.text && (
                              <span
                                className={`inline-flex shrink-0 items-center gap-1 rounded-full px-2 py-0.5 text-[10px] font-medium ${
                                  ch.info.tone === 'emerald'
                                    ? 'bg-emerald-50 text-emerald-700 dark:bg-emerald-500/15 dark:text-emerald-300'
                                    : ch.info.tone === 'amber'
                                      ? 'bg-amber-50 text-amber-700 dark:bg-amber-500/15 dark:text-amber-300'
                                      : ch.info.tone === 'rose'
                                        ? 'bg-rose-50 text-rose-700 dark:bg-rose-500/15 dark:text-rose-300'
                                        : 'bg-slate-100 text-slate-600 dark:bg-slate-800 dark:text-slate-300'
                                }`}
                              >
                                <span
                                  className={`h-1.5 w-1.5 rounded-full ${
                                    ch.info.tone === 'emerald'
                                      ? 'bg-emerald-500'
                                      : ch.info.tone === 'amber'
                                        ? 'bg-amber-500'
                                        : ch.info.tone === 'rose'
                                          ? 'bg-rose-500'
                                          : 'bg-slate-400'
                                  }`}
                                />
                                <span>{ch.info.text}</span>
                              </span>
                            )}
                          </div>
                        </div>
                      </div>

                      <button
                        type="button"
                        onClick={() => setActiveChannel(ch.id)}
                        className={`shrink-0 rounded-lg px-3.5 py-1.5 text-xs font-medium transition ${
                          ch.info.configured
                            ? 'border border-slate-300 bg-slate-50 text-slate-800 hover:bg-slate-100 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-100 dark:hover:bg-slate-700'
                            : 'bg-slate-900 text-white hover:bg-slate-700 dark:bg-white dark:text-slate-900 dark:hover:bg-slate-200'
                        }`}
                      >
                        {ch.info.configured ? '配置' : '连接'}
                      </button>
                    </div>

                    <p className="mt-3 text-xs leading-relaxed text-slate-500 dark:text-slate-400">
                      {ch.desc}
                    </p>
                  </div>
                ))}
              </div>
            ))}

          {/* 4. 网络与代理 */}
          {activeTab === 'proxy' && (
            <section className="rounded-2xl border border-slate-200 bg-white p-5 shadow-xs dark:border-slate-800 dark:bg-slate-900/70">
              <div className="mb-4 flex items-center justify-between">
                <div className="flex items-center gap-2">
                  <Globe className="h-4 w-4 text-indigo-500 dark:text-indigo-400" />
                  <h3 className="text-sm font-semibold text-slate-900 dark:text-white">
                    网络代理配置
                  </h3>
                </div>
                <button
                  type="button"
                  onClick={handleTestProxy}
                  disabled={testingProxy}
                  className="flex items-center gap-1.5 rounded-lg border border-slate-200 bg-slate-50 px-3 py-1 text-xs text-slate-700 hover:bg-slate-100 disabled:opacity-50 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200 dark:hover:bg-slate-700"
                >
                  {testingProxy && <Loader2 className="h-3 w-3 animate-spin" />}
                  <span>测试连通性</span>
                </button>
              </div>

              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <div>
                  <label className="mb-1 block text-xs text-slate-700 dark:text-slate-300">
                    HTTP_PROXY
                  </label>
                  <input
                    type="text"
                    value={form.http_proxy}
                    onChange={(e) => setForm({ ...form, http_proxy: e.target.value })}
                    placeholder="例如 http://192.168.1.10:7890"
                    className="w-full rounded-xl border border-slate-300 bg-white px-3 py-2 font-mono text-xs text-slate-900 placeholder-slate-400 focus:border-indigo-500 focus:outline-none dark:border-slate-700 dark:bg-slate-950 dark:text-white dark:placeholder-slate-500"
                  />
                </div>
                <div>
                  <label className="mb-1 block text-xs text-slate-700 dark:text-slate-300">
                    HTTPS_PROXY（留空默认同 HTTP）
                  </label>
                  <input
                    type="text"
                    value={form.https_proxy}
                    onChange={(e) => setForm({ ...form, https_proxy: e.target.value })}
                    placeholder="例如 http://192.168.1.10:7890"
                    className="w-full rounded-xl border border-slate-300 bg-white px-3 py-2 font-mono text-xs text-slate-900 placeholder-slate-400 focus:border-indigo-500 focus:outline-none dark:border-slate-700 dark:bg-slate-950 dark:text-white dark:placeholder-slate-500"
                  />
                </div>
                <div className="sm:col-span-2">
                  <label className="mb-1 block text-xs text-slate-700 dark:text-slate-300">
                    NO_PROXY
                  </label>
                  <input
                    type="text"
                    value={form.no_proxy}
                    onChange={(e) => setForm({ ...form, no_proxy: e.target.value })}
                    placeholder="localhost,127.0.0.1,::1,192.168.0.0/16"
                    className="w-full rounded-xl border border-slate-300 bg-white px-3 py-2 font-mono text-xs text-slate-900 placeholder-slate-400 focus:border-indigo-500 focus:outline-none dark:border-slate-700 dark:bg-slate-950 dark:text-white dark:placeholder-slate-500"
                  />
                </div>
              </div>

              {proxyResult && (
                <div
                  className={`mt-3 rounded-xl border px-3 py-2 text-xs ${
                    proxyResult.ok
                      ? 'border-emerald-200 bg-emerald-50 text-emerald-700 dark:border-emerald-500/30 dark:bg-emerald-500/10 dark:text-emerald-300'
                      : 'border-rose-200 bg-rose-50 text-rose-700 dark:border-rose-500/30 dark:bg-rose-500/10 dark:text-rose-300'
                  }`}
                >
                  {proxyResult.ok
                    ? `连接 ${proxyResult.target_url} 成功（HTTP ${proxyResult.status_code}，延迟 ${proxyResult.latency_ms}ms）`
                    : `连接失败（${proxyResult.latency_ms}ms）：${proxyResult.error}`}
                </div>
              )}
            </section>
          )}

          {/* 5. 对话与权限 */}
          {activeTab === 'chat' && (
            <section className="rounded-2xl border border-slate-200 bg-white p-5 shadow-xs dark:border-slate-800 dark:bg-slate-900/70">
              <div className="mb-4 flex items-center gap-2">
                <ShieldAlert className="h-4 w-4 text-indigo-500 dark:text-indigo-400" />
                <h3 className="text-sm font-semibold text-slate-900 dark:text-white">
                  默认对话与权限策略
                </h3>
              </div>

              <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
                <div className="sm:col-span-2">
                  <label className="mb-1 block text-xs text-slate-700 dark:text-slate-300">
                    默认工作区目录
                  </label>
                  <div className="flex gap-2">
                    <input
                      type="text"
                      value={form.default_workspace}
                      onChange={(e) => setForm({ ...form, default_workspace: e.target.value })}
                      className="flex-1 rounded-xl border border-slate-300 bg-white px-3 py-2 font-mono text-xs text-slate-900 focus:border-indigo-500 focus:outline-none dark:border-slate-700 dark:bg-slate-950 dark:text-white"
                    />
                    <button
                      type="button"
                      onClick={() => setPickerTarget({ kind: 'global' })}
                      className="flex shrink-0 items-center gap-1.5 rounded-xl border border-slate-200 bg-slate-50 px-3 py-2 text-xs text-slate-700 hover:bg-slate-100 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200 dark:hover:bg-slate-700"
                    >
                      <FolderOpen className="h-3.5 w-3.5 text-amber-500 dark:text-amber-400" />
                      <span>浏览</span>
                    </button>
                  </div>
                </div>

                <div className="sm:col-span-2">
                  <label className="mb-1 block text-xs text-slate-700 dark:text-slate-300">
                    默认模型与思考强度（留空由 CLI 自动选择）
                  </label>
                  <ModelPickerButton
                    model={form.default_model}
                    effort={form.default_effort}
                    models={models}
                    usage={usage}
                    usageLoading={usageLoading}
                    onSelect={(nextModel, nextEffort) =>
                      setForm((prev) => ({
                        ...prev,
                        default_model: nextModel,
                        default_effort: nextEffort,
                      }))
                    }
                    onRefreshModels={onRefreshModels}
                    onRefreshUsage={onRefreshUsage}
                  />
                </div>

                <div>
                  <label className="mb-1 block text-xs text-slate-700 dark:text-slate-300">
                    默认执行模式
                  </label>
                  <select
                    value={form.default_permission_mode}
                    onChange={(e) =>
                      setForm({
                        ...form,
                        default_permission_mode: e.target.value as PermissionMode,
                      })
                    }
                    className="w-full rounded-xl border border-slate-300 bg-white px-3 py-2 text-xs text-slate-900 focus:border-indigo-500 focus:outline-none dark:border-slate-700 dark:bg-slate-950 dark:text-white"
                  >
                    <option value="default">标准模式 (default)</option>
                    <option value="accept-edits">自动接受编辑 (accept-edits)</option>
                    <option value="auto-safe">安全自动批准 (auto-safe · 无人值守推荐)</option>
                    <option value="plan">仅规划 (plan)</option>
                    {form.allow_dangerous_skip && (
                      <option value="bypass">跳过权限确认 (危险)</option>
                    )}
                  </select>
                </div>

                <div>
                  <label className="mb-1 block text-xs text-slate-700 dark:text-slate-300">
                    对话长连接空闲自动关闭时间
                  </label>
                  <select
                    value={form.persistent_idle_minutes}
                    onChange={(e) =>
                      setForm({ ...form, persistent_idle_minutes: Number(e.target.value) })
                    }
                    className="w-full rounded-xl border border-slate-300 bg-white px-3 py-2 text-xs text-slate-900 focus:border-indigo-500 focus:outline-none dark:border-slate-700 dark:bg-slate-950 dark:text-white"
                  >
                    <option value={0}>关闭长连接（每轮按需启动）</option>
                    <option value={5}>空闲 5 分钟后关闭</option>
                    <option value={10}>空闲 10 分钟后关闭（推荐）</option>
                    <option value={20}>空闲 20 分钟后关闭</option>
                    <option value={30}>空闲 30 分钟后关闭</option>
                    <option value={60}>空闲 60 分钟后关闭</option>
                  </select>
                  <p className="mt-1 text-[11px] text-slate-400">
                    保持进程常驻可显著降低多轮对话延迟；超时后自动关闭释放 NAS 内存，下次发消息自动重连。
                  </p>
                </div>
              </div>

              <label className="mt-4 flex cursor-pointer items-start gap-2.5 rounded-xl border border-amber-200 bg-amber-50/70 p-3 text-xs dark:border-amber-500/20 dark:bg-amber-500/5">
                <input
                  type="checkbox"
                  checked={form.allow_dangerous_skip}
                  onChange={(e) => {
                    const checked = e.target.checked;
                    setForm((prev) => ({
                      ...prev,
                      allow_dangerous_skip: checked,
                      default_permission_mode:
                        !checked && prev.default_permission_mode === 'bypass'
                          ? 'default'
                          : prev.default_permission_mode,
                    }));
                  }}
                  className="mt-0.5 rounded border-slate-300 text-amber-600 dark:border-slate-600 dark:bg-slate-900"
                />
                <div>
                  <div className="font-medium text-amber-800 dark:text-amber-300">
                    允许在 Web Chat 中启用跳过权限确认（`--dangerously-skip-permissions`）
                  </div>
                  <div className="mt-0.5 text-slate-600 dark:text-slate-400">
                    高风险选项：开启后 Agent 在授权目录内执行命令和修改文件将不再逐项确认，请确保已在飞牛应用设置中严格限定授权目录。
                  </div>
                </div>
              </label>
            </section>
          )}

          {activeTab === 'chat' && (
            <section className="rounded-2xl border border-slate-200 bg-white p-5 shadow-xs dark:border-slate-800 dark:bg-slate-900/70">
              <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
                <div className="flex flex-wrap items-center gap-2">
                  <Users className="h-4 w-4 text-indigo-500 dark:text-indigo-400" />
                  <h3 className="text-sm font-semibold text-slate-900 dark:text-white">
                    多用户管理（使用模式与专属工作区）
                  </h3>
                  {(() => {
                    const noviceCount = Object.values(form.user_modes || {}).filter(
                      (v) => v === 'novice'
                    ).length;
                    const configuredUserCount = Object.values(form.user_workspaces || {}).filter(
                      (v) => Boolean(v && v.trim())
                    ).length;
                    const autoApproveCount = Object.values(form.user_auto_approve || {}).filter(
                      Boolean
                    ).length;
                    return (
                      <>
                        {noviceCount > 0 && (
                          <span className="rounded-full bg-emerald-50 px-2 py-0.5 text-[10px] font-medium text-emerald-700 tabular-nums dark:bg-emerald-500/15 dark:text-emerald-300">
                            新手模式 {noviceCount} 位
                          </span>
                        )}
                        {autoApproveCount > 0 && (
                          <span className="rounded-full bg-emerald-50 px-2 py-0.5 text-[10px] font-medium text-emerald-700 tabular-nums dark:bg-emerald-500/15 dark:text-emerald-300">
                            自动批准 {autoApproveCount} 位
                          </span>
                        )}
                        {configuredUserCount > 0 && (
                          <span className="rounded-full bg-indigo-50 px-2 py-0.5 text-[10px] font-medium text-indigo-700 tabular-nums dark:bg-indigo-500/15 dark:text-indigo-300">
                            专属工作区 {configuredUserCount} 位
                          </span>
                        )}
                      </>
                    );
                  })()}
                </div>
                <button
                  type="button"
                  disabled={usersLoading}
                  onClick={fetchNASUsers}
                  className="flex items-center gap-1 rounded-lg border border-slate-200 bg-slate-50 px-2.5 py-1 text-xs text-slate-700 hover:bg-slate-100 disabled:opacity-50 dark:border-slate-700 dark:bg-transparent dark:text-slate-300 dark:hover:bg-slate-800"
                >
                  <RefreshCw className={`h-3 w-3 ${usersLoading ? 'animate-spin' : ''}`} />
                  <span>刷新用户</span>
                </button>
              </div>

              <p className="mt-0 mb-4 text-xs leading-relaxed text-slate-500 dark:text-slate-400">
                可为每个飞牛用户分别设置<strong>使用模式</strong>（<strong>高手</strong>保留完整模型与权限菜单；<strong>新手</strong>仅显示「Chat 对话 / Work 工作」一键切换，默认 Chat 并隐藏 `/` 命令等技术项）、<strong>自动批准</strong>（开启后自动放行常规工作区文件操作与安全命令，涉及系统安全或越出工作区的操作仍会拦截确认，适合家人后台执行任务）与<strong>专属文件夹 A</strong>（新建会话只需在 A 中选或建子文件夹，不展示完整 NAS 路径）。
                <span className="mt-1 block text-[11px] text-slate-400">
                  提示：Work 模式使用 CLI 当前的 Orchestrator 配置（默认 Neon High 规划 + Helium High 执行）；Chat 模式使用 Gemini Helium (Medium)。请确保已在飞牛「应用设置 → 文件夹权限」中授权对应目录。
                </span>
              </p>

              <div className="space-y-2.5">
                {mergedUsers.length === 0 ? (
                  <div className="rounded-xl border border-dashed border-slate-200 px-4 py-5 text-center text-xs text-slate-400 dark:border-slate-800">
                    {usersLoading ? '正在读取飞牛用户列表...' : '暂未自动检测到其他用户，可在下方手动添加 UID 或用户名'}
                  </div>
                ) : (
                  mergedUsers.map((u) => {
                    const assignedPath = form.user_workspaces[u.id] || '';
                    const userMode: UserMode =
                      form.user_modes[u.id] === 'novice' ? 'novice' : 'expert';
                    const autoApproveOn = Boolean(form.user_auto_approve[u.id]);
                    const displayLabel = u.username || (u.uid ? `UID ${u.uid}` : u.id);
                    return (
                      <div
                        key={u.id}
                        className="flex flex-col gap-2.5 rounded-xl border border-slate-200 bg-slate-50/70 p-3 lg:flex-row lg:items-center dark:border-slate-800 dark:bg-slate-950/50"
                      >
                        <div className="flex flex-wrap items-center justify-between gap-2 lg:w-auto lg:shrink-0 lg:flex-nowrap">
                          <div className="flex min-w-0 items-center gap-2">
                            <span
                              aria-hidden="true"
                              className={`flex h-6 w-6 shrink-0 items-center justify-center rounded-full text-[11px] font-semibold ${
                                userMode === 'novice'
                                  ? 'bg-emerald-100 text-emerald-700 dark:bg-emerald-500/20 dark:text-emerald-300'
                                  : 'bg-indigo-100 text-indigo-700 dark:bg-indigo-500/20 dark:text-indigo-300'
                              }`}
                            >
                              {displayLabel.slice(0, 1).toUpperCase()}
                            </span>
                            <span className="truncate text-xs font-semibold text-slate-800 dark:text-slate-100">
                              {displayLabel}
                            </span>
                            {u.uid && (
                              <span className="shrink-0 rounded bg-slate-200/80 px-1.5 py-0.5 font-mono text-[10px] text-slate-600 dark:bg-slate-800 dark:text-slate-400">
                                UID {u.uid}
                              </span>
                            )}
                            {u.is_current && (
                              <span className="shrink-0 rounded bg-indigo-100 px-1.5 py-0.5 text-[10px] font-medium text-indigo-700 dark:bg-indigo-500/20 dark:text-indigo-300">
                                当前
                              </span>
                            )}
                          </div>

                          <div className="flex shrink-0 items-center gap-1.5">
                            <div
                              role="radiogroup"
                              aria-label={`${displayLabel} 的使用模式`}
                              className="inline-flex shrink-0 items-center rounded-lg border border-slate-200 bg-white p-0.5 text-[11px] font-medium dark:border-slate-700 dark:bg-slate-900"
                            >
                              <button
                                type="button"
                                role="radio"
                                aria-checked={userMode === 'expert'}
                                onClick={() => setUserModeValue(u.id, 'expert')}
                                className={`rounded-md px-2 py-0.5 transition ${
                                  userMode === 'expert'
                                    ? 'bg-indigo-600 text-white shadow-2xs'
                                    : 'text-slate-500 hover:text-slate-800 dark:text-slate-400 dark:hover:text-slate-200'
                                }`}
                              >
                                高手
                              </button>
                              <button
                                type="button"
                                role="radio"
                                aria-checked={userMode === 'novice'}
                                onClick={() => setUserModeValue(u.id, 'novice')}
                                className={`rounded-md px-2 py-0.5 transition ${
                                  userMode === 'novice'
                                    ? 'bg-emerald-600 text-white shadow-2xs'
                                    : 'text-slate-500 hover:text-slate-800 dark:text-slate-400 dark:hover:text-slate-200'
                                }`}
                              >
                                新手
                              </button>
                            </div>

                            <button
                              type="button"
                              aria-pressed={autoApproveOn}
                              onClick={() => setUserAutoApproveValue(u.id, !autoApproveOn)}
                              title={
                                autoApproveOn
                                  ? '已开启安全自动批准：常规读写与安全命令自动放行，系统级危险操作仍会拦截确认'
                                  : '开启后自动批准该用户的常规安全操作（不影响系统运行）'
                              }
                              className={`inline-flex shrink-0 items-center gap-1 rounded-lg border px-2 py-1 text-[11px] font-medium transition ${
                                autoApproveOn
                                  ? 'border-emerald-300 bg-emerald-50 text-emerald-700 hover:bg-emerald-100 dark:border-emerald-500/40 dark:bg-emerald-500/15 dark:text-emerald-300'
                                  : 'border-slate-200 bg-white text-slate-500 hover:border-slate-300 hover:text-slate-800 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-400 dark:hover:text-slate-200'
                              }`}
                            >
                              <ShieldCheck className="h-3 w-3 shrink-0" />
                              <span>自动批准</span>
                            </button>
                          </div>
                        </div>

                        <div className="flex min-w-0 flex-1 items-center gap-2">
                          <input
                            type="text"
                            value={assignedPath}
                            onChange={(e) => setUserWorkspaceValue(u.id, e.target.value)}
                            placeholder="留空则使用全局默认工作区"
                            className="min-w-0 flex-1 rounded-xl border border-slate-300 bg-white px-3 py-1.5 font-mono text-xs text-slate-900 placeholder-slate-400 focus:border-indigo-500 focus:outline-none dark:border-slate-700 dark:bg-slate-900 dark:text-white dark:placeholder-slate-500"
                          />
                          <button
                            type="button"
                            onClick={() =>
                              setPickerTarget({
                                kind: 'user',
                                userId: u.id,
                                title: `为「${displayLabel}」选择专属文件夹 A`,
                              })
                            }
                            className="flex shrink-0 items-center gap-1 rounded-xl border border-slate-200 bg-white px-2.5 py-1.5 text-xs text-slate-700 hover:bg-slate-100 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200 dark:hover:bg-slate-700"
                          >
                            <FolderOpen className="h-3.5 w-3.5 text-amber-500 dark:text-amber-400" />
                            <span>浏览</span>
                          </button>
                          {assignedPath && (
                            <button
                              type="button"
                              onClick={() => setUserWorkspaceValue(u.id, '')}
                              title="清除专属设置，恢复默认"
                              className="shrink-0 rounded-lg p-1.5 text-slate-400 hover:bg-slate-200/70 hover:text-rose-500 dark:hover:bg-slate-800"
                            >
                              <X className="h-3.5 w-3.5" />
                            </button>
                          )}
                        </div>
                      </div>
                    );
                  })
                )}
              </div>

              <div className="mt-3 flex flex-col gap-2 border-t border-slate-100 pt-3 sm:flex-row sm:items-center dark:border-slate-800">
                <input
                  type="text"
                  value={newUserKey}
                  onChange={(e) => setNewUserKey(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter') {
                      e.preventDefault();
                      handleAddManualUser();
                    }
                  }}
                  placeholder="手动添加用户 UID（如 1003）或 name:用户名"
                  className="min-w-0 flex-1 rounded-xl border border-slate-300 bg-white px-3 py-1.5 font-mono text-xs text-slate-900 placeholder-slate-400 focus:border-indigo-500 focus:outline-none dark:border-slate-700 dark:bg-slate-950 dark:text-white dark:placeholder-slate-500"
                />
                <button
                  type="button"
                  disabled={!newUserKey.trim()}
                  onClick={handleAddManualUser}
                  className="flex shrink-0 items-center justify-center gap-1 rounded-xl border border-slate-200 bg-slate-50 px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-100 disabled:opacity-40 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200 dark:hover:bg-slate-700"
                >
                  <Plus className="h-3.5 w-3.5" />
                  <span>添加用户</span>
                </button>
              </div>
              <p className="mt-2 text-[11px] text-slate-400">
                修改后别忘了点击「保存本页设置」或「保存全部设置」使其生效。
              </p>
            </section>
          )}

          {activeTab === 'chat' && (
            <section className="rounded-2xl border border-slate-200 bg-white p-5 shadow-xs dark:border-slate-800 dark:bg-slate-900/70">
              <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
                <div className="flex items-center gap-2">
                  <ShieldCheck className="h-4 w-4 text-emerald-500 dark:text-emerald-400" />
                  <h3 className="text-sm font-semibold text-slate-900 dark:text-white">
                    安全自动批准额外拦截与审计日志
                  </h3>
                </div>
                <button
                  type="button"
                  onClick={() => {
                    const next = !auditOpen;
                    setAuditOpen(next);
                    if (next) void fetchAuditEntries();
                  }}
                  className="rounded-lg border border-slate-200 bg-slate-50 px-2.5 py-1 text-xs font-medium text-slate-700 transition hover:bg-slate-100 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200 dark:hover:bg-slate-700"
                >
                  {auditOpen ? '收起审计日志' : '查看审计日志'}
                </button>
              </div>

              <div className="space-y-1.5">
                <label className="block text-xs text-slate-700 dark:text-slate-300">
                  自定义额外拦截命令（逗号或空格分隔）
                </label>
                <input
                  type="text"
                  value={extraBlockedDraft}
                  onChange={(e) => {
                    const raw = e.target.value;
                    setExtraBlockedDraft(raw);
                    const list = raw
                      .split(/[,，\s]+/)
                      .map((s) => s.trim().toLowerCase())
                      .filter(Boolean);
                    setForm((prev) => ({
                      ...prev,
                      auto_approve_extra_blocked: Array.from(new Set(list)),
                    }));
                  }}
                  placeholder="例如：ffmpeg, rsync, git"
                  className="w-full rounded-xl border border-slate-300 bg-white px-3 py-2 font-mono text-xs text-slate-900 placeholder-slate-400 focus:border-indigo-500 focus:outline-none dark:border-slate-700 dark:bg-slate-950 dark:text-white dark:placeholder-slate-500"
                />
                <p className="text-[11px] text-slate-400">
                  在默认系统安全规则之上追加需要强制人工确认的命令名，留空则仅使用内置规则。
                </p>
              </div>

              {auditOpen && (
                <div className="mt-4 space-y-3 border-t border-slate-200 pt-4 dark:border-slate-800">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-slate-50 p-0.5 text-[11px] dark:border-slate-700 dark:bg-slate-950">
                      {(
                        [
                          { id: 'all', label: '全部' },
                          { id: 'approved', label: '已放行' },
                          { id: 'blocked', label: '已拦截' },
                        ] as const
                      ).map((tab) => (
                        <button
                          key={tab.id}
                          type="button"
                          onClick={() => setAuditFilter(tab.id)}
                          className={`rounded-md px-2.5 py-1 font-medium transition ${
                            auditFilter === tab.id
                              ? 'bg-white text-slate-900 shadow-2xs dark:bg-slate-800 dark:text-white'
                              : 'text-slate-500 hover:text-slate-800 dark:text-slate-400 dark:hover:text-slate-200'
                          }`}
                        >
                          {tab.label}
                        </button>
                      ))}
                    </div>

                    <div className="flex items-center gap-1.5">
                      <button
                        type="button"
                        disabled={auditLoading}
                        onClick={() => void fetchAuditEntries()}
                        className="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-slate-50 px-2.5 py-1 text-xs text-slate-700 hover:bg-slate-100 disabled:opacity-50 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200"
                      >
                        <RefreshCw className={`h-3 w-3 ${auditLoading ? 'animate-spin' : ''}`} />
                        <span>刷新</span>
                      </button>
                      {auditEntries.length > 0 && (
                        <button
                          type="button"
                          disabled={auditClearing}
                          onClick={() => void handleClearAudit()}
                          className="rounded-lg border border-rose-200 bg-rose-50 px-2.5 py-1 text-xs font-medium text-rose-600 hover:bg-rose-100 disabled:opacity-50 dark:border-rose-500/30 dark:bg-rose-500/10 dark:text-rose-300"
                        >
                          清空日志
                        </button>
                      )}
                    </div>
                  </div>

                  {auditLoading && auditEntries.length === 0 ? (
                    <div className="py-6 text-center text-xs text-slate-400">正在读取审计日志...</div>
                  ) : (() => {
                    const filtered = auditEntries.filter((e) =>
                      auditFilter === 'all' ? true : e.decision === auditFilter
                    );
                    if (filtered.length === 0) {
                      return (
                        <div className="rounded-xl border border-dashed border-slate-200 px-4 py-6 text-center text-xs text-slate-400 dark:border-slate-800">
                          暂无符合条件的自动批准记录
                        </div>
                      );
                    }
                    return (
                      <div className="max-h-80 space-y-2 overflow-y-auto pr-0.5">
                        {filtered.map((entry) => (
                          <div
                            key={entry.id}
                            className="rounded-xl border border-slate-200 bg-slate-50/70 p-3 text-xs dark:border-slate-800 dark:bg-slate-950/60"
                          >
                            <div className="flex flex-wrap items-center justify-between gap-2">
                              <div className="flex min-w-0 items-center gap-1.5">
                                <span
                                  className={`shrink-0 rounded-full px-2 py-0.5 text-[10px] font-medium ${
                                    entry.decision === 'approved'
                                      ? 'bg-emerald-100 text-emerald-700 dark:bg-emerald-500/20 dark:text-emerald-300'
                                      : 'bg-amber-100 text-amber-800 dark:bg-amber-500/20 dark:text-amber-300'
                                  }`}
                                >
                                  {entry.decision === 'approved' ? '已放行' : '已拦截'}
                                </span>
                                <span className="truncate font-medium text-slate-800 dark:text-slate-100">
                                  {entry.title}
                                </span>
                              </div>
                              <span className="shrink-0 font-mono text-[10px] text-slate-400 tabular-nums">
                                {new Date(entry.timestamp).toLocaleString()}
                              </span>
                            </div>
                            {entry.reason && (
                              <div className="mt-1 text-[11px] font-medium text-amber-700 dark:text-amber-300">
                                拦截原因：{entry.reason}
                              </div>
                            )}
                            {entry.summary && (
                              <pre className="mt-1.5 max-h-20 overflow-auto rounded-lg bg-white px-2 py-1 font-mono text-[10px] text-slate-600 ring-1 ring-slate-200 dark:bg-slate-900 dark:text-slate-300 dark:ring-slate-800">
                                {entry.summary}
                              </pre>
                            )}
                          </div>
                        ))}
                      </div>
                    );
                  })()}
                </div>
              )}
            </section>
          )}

          {/* 6. 访问安全 */}
          {activeTab === 'security' && (
            <section className="rounded-2xl border border-slate-200 bg-white p-5 shadow-xs dark:border-slate-800 dark:bg-slate-900/70">
              <div className="mb-4 flex flex-wrap items-center justify-between gap-2">
                <div className="flex items-center gap-2">
                  <KeyRound className="h-4 w-4 text-indigo-500 dark:text-indigo-400" />
                  <h3 className="text-sm font-semibold text-slate-900 dark:text-white">
                    启动密码与访问安全
                  </h3>
                </div>
                <span
                  className={`rounded-full px-2.5 py-0.5 text-[11px] font-medium ${
                    settings?.auth_disabled
                      ? 'bg-slate-100 text-slate-600 dark:bg-slate-800 dark:text-slate-300'
                      : 'bg-emerald-50 text-emerald-700 dark:bg-emerald-500/15 dark:text-emerald-300'
                  }`}
                >
                  {settings?.auth_disabled ? '无密码直接进入' : '已开启启动密码'}
                </span>
              </div>

              <div className="mb-4 flex flex-col gap-3 rounded-xl border border-slate-200 bg-slate-50/80 p-3.5 sm:flex-row sm:items-center sm:justify-between dark:border-slate-800 dark:bg-slate-950/60">
                <div className="text-xs">
                  <div className="font-medium text-slate-800 dark:text-slate-200">
                    应用启动密码保护
                  </div>
                  <div className="mt-0.5 text-slate-500 dark:text-slate-400">
                    关闭后打开应用将直接进入工作台（依赖飞牛 NAS 系统本身登录鉴权）；如需二次密码保护可随时重新开启。
                  </div>
                </div>
                <div className="shrink-0">
                  {settings?.auth_disabled ? (
                    <button
                      type="button"
                      disabled={authToggling || !settings?.password_set}
                      onClick={() => handleToggleAuthDisabled(false)}
                      title={!settings?.password_set ? '请先在下方设置启动密码' : '开启启动密码保护'}
                      className="rounded-xl bg-indigo-600 px-3.5 py-2 text-xs font-medium text-white transition hover:bg-indigo-500 disabled:cursor-not-allowed disabled:opacity-40"
                    >
                      {authToggling ? '处理中...' : '开启启动密码'}
                    </button>
                  ) : (
                    <button
                      type="button"
                      disabled={authToggling}
                      onClick={() => handleToggleAuthDisabled(true)}
                      className="rounded-xl border border-slate-300 bg-white px-3.5 py-2 text-xs font-medium text-slate-700 transition hover:border-amber-400 hover:bg-amber-50 hover:text-amber-800 disabled:opacity-40 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-200 dark:hover:bg-slate-800"
                    >
                      {authToggling ? '处理中...' : '关闭密码（无密码直进）'}
                    </button>
                  )}
                </div>
              </div>

              <form onSubmit={handleChangePassword} className="grid grid-cols-1 gap-3 sm:grid-cols-3">
                {settings?.password_set && (
                  <div className="relative">
                    <input
                      type={showCurPwd ? 'text' : 'password'}
                      autoComplete="current-password"
                      value={curPwd}
                      onChange={(e) => setCurPwd(e.target.value)}
                      placeholder="当前密码"
                      className="w-full rounded-xl border border-slate-300 bg-white py-2 pr-9 pl-3 text-xs text-slate-900 placeholder-slate-400 focus:border-indigo-500 focus:outline-none dark:border-slate-700 dark:bg-slate-950 dark:text-white dark:placeholder-slate-500"
                    />
                    <button
                      type="button"
                      onClick={() => setShowCurPwd((v) => !v)}
                      aria-label={showCurPwd ? '隐藏当前密码' : '显示当前密码'}
                      className="absolute top-1/2 right-2 -translate-y-1/2 rounded p-1 text-slate-400 hover:text-slate-700 dark:hover:text-slate-200"
                    >
                      {showCurPwd ? <EyeOff className="h-3.5 w-3.5" /> : <Eye className="h-3.5 w-3.5" />}
                    </button>
                  </div>
                )}
                <div className="relative">
                  <input
                    type={showNewPwd ? 'text' : 'password'}
                    autoComplete="new-password"
                    value={newPwd}
                    onChange={(e) => setNewPwd(e.target.value)}
                    placeholder={
                      settings?.password_set ? '新密码（至少 6 位）' : '设置启动密码（至少 6 位）'
                    }
                    className="w-full rounded-xl border border-slate-300 bg-white py-2 pr-9 pl-3 text-xs text-slate-900 placeholder-slate-400 focus:border-indigo-500 focus:outline-none dark:border-slate-700 dark:bg-slate-950 dark:text-white dark:placeholder-slate-500"
                  />
                  <button
                    type="button"
                    onClick={() => setShowNewPwd((v) => !v)}
                    aria-label={showNewPwd ? '隐藏新密码' : '显示新密码'}
                    className="absolute top-1/2 right-2 -translate-y-1/2 rounded p-1 text-slate-400 hover:text-slate-700 dark:hover:text-slate-200"
                  >
                    {showNewPwd ? <EyeOff className="h-3.5 w-3.5" /> : <Eye className="h-3.5 w-3.5" />}
                  </button>
                </div>
                {!settings?.password_set && (
                  <div className="relative">
                    <input
                      type={showConfirmNewPwd ? 'text' : 'password'}
                      autoComplete="new-password"
                      value={confirmNewPwd}
                      onChange={(e) => setConfirmNewPwd(e.target.value)}
                      placeholder="确认启动密码"
                      className="w-full rounded-xl border border-slate-300 bg-white py-2 pr-9 pl-3 text-xs text-slate-900 placeholder-slate-400 focus:border-indigo-500 focus:outline-none dark:border-slate-700 dark:bg-slate-950 dark:text-white dark:placeholder-slate-500"
                    />
                    <button
                      type="button"
                      onClick={() => setShowConfirmNewPwd((v) => !v)}
                      aria-label={showConfirmNewPwd ? '隐藏确认密码' : '显示确认密码'}
                      className="absolute top-1/2 right-2 -translate-y-1/2 rounded p-1 text-slate-400 hover:text-slate-700 dark:hover:text-slate-200"
                    >
                      {showConfirmNewPwd ? (
                        <EyeOff className="h-3.5 w-3.5" />
                      ) : (
                        <Eye className="h-3.5 w-3.5" />
                      )}
                    </button>
                  </div>
                )}
                <button
                  type="submit"
                  disabled={
                    pwdBusy ||
                    (settings?.password_set ? !curPwd : !confirmNewPwd) ||
                    !newPwd
                  }
                  className="rounded-xl border border-slate-200 bg-slate-100 px-4 py-2 text-xs font-medium text-slate-800 transition hover:bg-indigo-600 hover:text-white disabled:opacity-40 dark:border-slate-700 dark:bg-slate-800 dark:text-white"
                >
                  {pwdBusy
                    ? '处理中...'
                    : settings?.password_set
                      ? '更新密码'
                      : '设置密码并开启保护'}
                </button>
              </form>

              {pwdMsg && (
                <div
                  className={`mt-2 text-xs ${
                    pwdMsg.ok
                      ? 'text-emerald-600 dark:text-emerald-400'
                      : 'text-rose-600 dark:text-rose-400'
                  }`}
                >
                  {pwdMsg.text}
                </div>
              )}
            </section>
          )}
        </div>

        {isDirty && currentCat.hasSave && (
          <div className="ui-fade-up sticky bottom-3 z-20 mx-auto mt-2 flex max-w-3xl items-center justify-between gap-3 rounded-2xl border border-amber-300/90 bg-amber-50/95 px-4 py-2.5 shadow-lg backdrop-blur dark:border-amber-500/40 dark:bg-slate-900/95">
            <div className="flex min-w-0 items-center gap-2 text-xs font-medium text-amber-900 dark:text-amber-200">
              <span className="h-2 w-2 shrink-0 animate-pulse rounded-full bg-amber-500" />
              <span className="truncate">有未保存的设置更改</span>
            </div>
            <div className="flex shrink-0 items-center gap-2">
              <button
                type="button"
                onClick={handleDiscard}
                disabled={saving}
                className="flex items-center gap-1 rounded-xl border border-amber-300 bg-white px-2.5 py-1.5 text-xs font-medium text-amber-900 transition hover:bg-amber-100/70 disabled:opacity-50 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200 dark:hover:bg-slate-700"
              >
                <RotateCcw className="h-3 w-3" />
                <span>还原</span>
              </button>
              <button
                type="button"
                onClick={handleSave}
                disabled={saving}
                className="flex items-center gap-1.5 rounded-xl bg-indigo-600 px-3.5 py-1.5 text-xs font-medium text-white shadow-xs transition hover:bg-indigo-500 disabled:opacity-50"
              >
                {saving ? (
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                ) : (
                  <Save className="h-3.5 w-3.5" />
                )}
                <span>立即保存</span>
              </button>
            </div>
          </div>
        )}
      </main>

      <DirPickerModal
        open={pickerTarget !== null}
        title={
          pickerTarget?.kind === 'user' ? pickerTarget.title : '选择默认 NAS 工作区目录'
        }
        initialPath={
          pickerTarget?.kind === 'user'
            ? form.user_workspaces[pickerTarget.userId] || form.default_workspace
            : form.default_workspace
        }
        onClose={() => setPickerTarget(null)}
        onSelect={(chosen) => {
          if (pickerTarget?.kind === 'user') {
            setUserWorkspaceValue(pickerTarget.userId, chosen);
          } else {
            setForm((prev) => ({ ...prev, default_workspace: chosen }));
          }
          setPickerTarget(null);
        }}
      />
    </div>
  );
};
