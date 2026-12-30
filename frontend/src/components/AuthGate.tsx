import React, { useState } from 'react';
import { Lock, ShieldCheck, ArrowRight, Sun, Moon, Monitor, Eye, EyeOff } from 'lucide-react';
import { api } from '../api/client';
import type { ThemeMode } from '../types';

interface AuthGateProps {
  initialized: boolean;
  theme: ThemeMode;
  onToggleTheme: () => void;
  onAuthenticated: () => void;
}

export const AuthGate: React.FC<AuthGateProps> = ({
  initialized,
  theme,
  onToggleTheme,
  onAuthenticated,
}) => {
  const [password, setPassword] = useState('');
  const [confirm, setConfirm] = useState('');
  const [showPwd, setShowPwd] = useState(false);
  const [showConfirm, setShowConfirm] = useState(false);
  const [error, setError] = useState('');
  const [loading, setLoading] = useState(false);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (loading || !password) return;
    setError('');

    if (!initialized) {
      if (password.length < 6) {
        setError('访问密码至少需要 6 位字符');
        return;
      }
      if (password !== confirm) {
        setError('两次输入的密码不一致');
        return;
      }
    }

    setLoading(true);
    try {
      if (initialized) {
        await api.login(password);
      } else {
        await api.setupPassword(password);
      }
      onAuthenticated();
    } catch (err) {
      setError(err instanceof Error ? err.message : '认证失败');
    } finally {
      setLoading(false);
    }
  };

  return (
    <div className="relative flex h-full w-full items-start justify-center overflow-y-auto bg-gradient-to-br from-slate-50 via-white to-indigo-50/40 p-4 sm:items-center dark:from-slate-950 dark:via-slate-950 dark:to-indigo-950/30">
      <div className="pointer-events-none absolute -top-24 -left-24 h-72 w-72 rounded-full bg-indigo-400/15 blur-3xl dark:bg-indigo-500/12" />
      <div className="pointer-events-none absolute -right-20 -bottom-24 h-80 w-80 rounded-full bg-sky-400/12 blur-3xl dark:bg-sky-500/10" />
      <button
        onClick={onToggleTheme}
        title={
          theme === 'light'
            ? '当前浅色 · 点击切换深色'
            : theme === 'dark'
              ? '当前深色 · 点击跟随系统'
              : '当前跟随系统 · 点击切换浅色'
        }
        className="absolute right-4 top-4 z-10 flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white/90 px-3 py-1.5 text-xs font-medium text-slate-700 shadow-sm backdrop-blur transition hover:bg-slate-100 dark:border-slate-800 dark:bg-slate-900/90 dark:text-slate-300 dark:hover:bg-slate-800"
      >
        {theme === 'light' ? (
          <Sun className="h-3.5 w-3.5 text-amber-500" />
        ) : theme === 'dark' ? (
          <Moon className="h-3.5 w-3.5 text-indigo-400" />
        ) : (
          <Monitor className="h-3.5 w-3.5 text-sky-500 dark:text-sky-400" />
        )}
        <span>
          {theme === 'light' ? '浅色模式' : theme === 'dark' ? '深色模式' : '跟随系统'}
        </span>
      </button>

      <div className="ui-pop-in relative z-10 my-auto w-full max-w-md rounded-2xl border border-slate-200/90 bg-white/95 p-8 shadow-xl ring-1 ring-slate-900/5 backdrop-blur-xs dark:border-slate-800 dark:bg-slate-900/90 dark:ring-white/5 dark:shadow-2xl">
        <div className="mb-6 flex items-center gap-3">
          <div className="flex h-12 w-12 items-center justify-center rounded-xl border border-slate-200 bg-white p-2 shadow-sm dark:border-slate-700 dark:bg-slate-800">
            <img src="./icon.png" alt="Antigravity" className="h-full w-full object-contain" />
          </div>
          <div>
            <h1 className="text-xl font-semibold text-slate-900 dark:text-white">Antigravity for fnOS</h1>
            <p className="text-xs text-slate-500 dark:text-slate-400">飞牛 NAS 原生 AI 助手与终端工作台</p>
          </div>
        </div>

        <div className="mb-6 rounded-xl border border-slate-200 bg-slate-50 p-3.5 text-xs text-slate-600 dark:border-slate-800 dark:bg-slate-950/60 dark:text-slate-300">
          {initialized ? (
            <div className="flex items-start gap-2.5">
              <Lock className="mt-0.5 h-4 w-4 shrink-0 text-indigo-500 dark:text-indigo-400" />
              <span>请输入应用访问密码以进入 Web Chat 与内置终端。</span>
            </div>
          ) : (
            <div className="flex items-start gap-2.5">
              <ShieldCheck className="mt-0.5 h-4 w-4 shrink-0 text-emerald-500 dark:text-emerald-400" />
              <span>
                首次启动请先设置<strong>应用访问密码</strong>。该密码用于保护 NAS 上的 AI 对话与 Web 终端接口。
              </span>
            </div>
          )}
        </div>

        <form onSubmit={handleSubmit} className="space-y-4">
          <div>
            <label className="mb-1.5 block text-xs font-medium text-slate-700 dark:text-slate-300">
              {initialized ? '访问密码' : '设置访问密码（至少 6 位）'}
            </label>
            <div className="relative">
              <input
                type={showPwd ? 'text' : 'password'}
                autoFocus
                autoComplete={initialized ? 'current-password' : 'new-password'}
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                placeholder="请输入密码"
                className="w-full rounded-xl border border-slate-300 bg-white py-2.5 pr-10 pl-3.5 text-sm text-slate-900 placeholder-slate-400 focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-500/25 dark:border-slate-700 dark:bg-slate-950 dark:text-white dark:placeholder-slate-500"
              />
              <button
                type="button"
                onClick={() => setShowPwd((v) => !v)}
                aria-label={showPwd ? '隐藏密码' : '显示密码'}
                className="absolute top-1/2 right-2.5 -translate-y-1/2 rounded-md p-1 text-slate-400 hover:text-slate-700 dark:hover:text-slate-200"
              >
                {showPwd ? <EyeOff className="h-4 w-4" /> : <Eye className="h-4 w-4" />}
              </button>
            </div>
          </div>

          {!initialized && (
            <div>
              <label className="mb-1.5 block text-xs font-medium text-slate-700 dark:text-slate-300">
                确认密码
              </label>
              <div className="relative">
                <input
                  type={showConfirm ? 'text' : 'password'}
                  autoComplete="new-password"
                  value={confirm}
                  onChange={(e) => setConfirm(e.target.value)}
                  placeholder="请再次输入密码"
                  className="w-full rounded-xl border border-slate-300 bg-white py-2.5 pr-10 pl-3.5 text-sm text-slate-900 placeholder-slate-400 focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-500/25 dark:border-slate-700 dark:bg-slate-950 dark:text-white dark:placeholder-slate-500"
                />
                <button
                  type="button"
                  onClick={() => setShowConfirm((v) => !v)}
                  aria-label={showConfirm ? '隐藏确认密码' : '显示确认密码'}
                  className="absolute top-1/2 right-2.5 -translate-y-1/2 rounded-md p-1 text-slate-400 hover:text-slate-700 dark:hover:text-slate-200"
                >
                  {showConfirm ? <EyeOff className="h-4 w-4" /> : <Eye className="h-4 w-4" />}
                </button>
              </div>
            </div>
          )}

          {error && (
            <div className="rounded-lg border border-rose-200 bg-rose-50 px-3 py-2 text-xs text-rose-600 dark:border-rose-500/30 dark:bg-rose-500/10 dark:text-rose-300">
              {error}
            </div>
          )}

          <button
            type="submit"
            disabled={loading || !password}
            className="flex w-full items-center justify-center gap-2 rounded-xl bg-indigo-600 px-4 py-2.5 text-sm font-medium text-white transition hover:bg-indigo-500 disabled:cursor-not-allowed disabled:opacity-50"
          >
            <span>{loading ? '请稍候...' : initialized ? '解锁进入' : '设置密码并进入'}</span>
            <ArrowRight className="h-4 w-4" />
          </button>

          {!initialized && (
            <button
              type="button"
              disabled={loading}
              onClick={async () => {
                setError('');
                setLoading(true);
                try {
                  await api.skipAuthSetup();
                  onAuthenticated();
                } catch (err) {
                  setError(err instanceof Error ? err.message : '操作失败');
                } finally {
                  setLoading(false);
                }
              }}
              className="w-full rounded-xl border border-slate-200 bg-slate-50 px-4 py-2 text-xs font-medium text-slate-600 transition hover:bg-slate-100 hover:text-slate-900 disabled:opacity-50 dark:border-slate-700 dark:bg-slate-950 dark:text-slate-300 dark:hover:bg-slate-800"
            >
              暂不设置启动密码，无密码直接进入（可在设置中随时开启）
            </button>
          )}
        </form>
        <div className="mt-5 text-center text-[11px] text-slate-400 dark:text-slate-500">
          Antigravity for fnOS · v0.1.46
        </div>
      </div>
    </div>
  );
};
