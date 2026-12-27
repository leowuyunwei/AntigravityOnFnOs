import React, { useEffect } from 'react';
import { Keyboard, X } from 'lucide-react';
import type { UserMode } from '../types';

export interface ShortcutsModalProps {
  open: boolean;
  workspaceScoped?: boolean;
  userMode?: UserMode;
  onClose: () => void;
}

export const ShortcutsModal: React.FC<ShortcutsModalProps> = ({
  open,
  workspaceScoped = false,
  userMode = 'expert',
  onClose,
}) => {
  useEffect(() => {
    if (!open) return;
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        onClose();
      }
    };
    document.addEventListener('keydown', handleKeyDown);
    return () => document.removeEventListener('keydown', handleKeyDown);
  }, [open, onClose]);

  if (!open) return null;

  const shortcuts: { keys: string[]; label: string }[] = [
    { keys: ['Ctrl / ⌘', 'Shift', 'N'], label: '新建对话' },
    { keys: ['Ctrl / ⌘', 'K'], label: '搜索历史会话' },
    { keys: ['Ctrl / ⌘', 'Shift', 'F'], label: '在当前对话中搜索消息' },
    { keys: ['Ctrl / ⌘', '/'], label: '打开或关闭快捷键说明' },
    { keys: ['Enter'], label: '发送消息' },
    { keys: ['Shift', 'Enter'], label: '输入框内换行' },
    { keys: ['Esc'], label: '关闭当前弹窗或菜单' },
  ];

  const isNovice = userMode === 'novice';
  const tips = isNovice
    ? [
        '日常聊天选「Chat 对话」（响应更快、更省额度）；整理文件或复杂任务切到「Work 工作」。',
        '若管理员开启了「安全自动批准」，常规操作会自动放行，涉及系统安全的操作仍会拦截等待确认。',
        '支持直接拖拽或粘贴图片、文档到输入框（单文件上限 20MB）。',
        ...(workspaceScoped
          ? ['新建对话时，只需在自己的工作文件夹里选一个或新建一个子文件夹即可。']
          : []),
        '重要对话可以点击「置顶」，不常用的可以「归档」保持列表整洁。',
      ]
    : workspaceScoped
      ? [
          '新建对话时，只需在自己的工作文件夹里选一个或新建一个子文件夹即可。',
          '可将不常用的对话「归档」保持列表整洁，在归档里发新消息会自动恢复。',
          '重要对话可以点击「置顶」，始终显示在列表最上方。',
        ]
      : [
          '输入 / 可呼出快捷 CLI 命令面板（如 /plan、/compact、/usage）。',
          '支持直接粘贴或拖拽图片、文档、日志文件到输入框（单文件上限 20MB）。',
          '重要对话可「置顶」，已完成对话可「归档」并支持一键撤销或批量清空。',
        ];

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/50 p-4 backdrop-blur-sm dark:bg-black/70"
      onClick={onClose}
      role="dialog"
      aria-modal="true"
      aria-label="快捷键与使用技巧"
    >
      <div
        className="ui-pop-in w-full max-w-md overflow-hidden rounded-2xl border border-slate-200 bg-white shadow-2xl dark:border-slate-700 dark:bg-slate-900"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="flex items-center justify-between border-b border-slate-200 px-5 py-3.5 dark:border-slate-800">
          <div className="flex items-center gap-2">
            <Keyboard className="h-4 w-4 text-indigo-500 dark:text-indigo-400" />
            <h3 className="text-sm font-semibold text-slate-900 dark:text-white">
              快捷键与使用技巧
            </h3>
          </div>
          <button
            type="button"
            onClick={onClose}
            aria-label="关闭"
            className="rounded-lg p-1 text-slate-400 hover:bg-slate-100 hover:text-slate-700 dark:hover:bg-slate-800 dark:hover:text-white"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        <div className="space-y-4 p-5">
          <div className="space-y-2">
            {shortcuts.map((item) => (
              <div
                key={item.label}
                className="flex items-center justify-between gap-3 text-xs"
              >
                <span className="text-slate-700 dark:text-slate-300">{item.label}</span>
                <div className="flex shrink-0 items-center gap-1">
                  {item.keys.map((k, idx) => (
                    <React.Fragment key={k}>
                      {idx > 0 && <span className="text-[10px] text-slate-400">+</span>}
                      <kbd className="rounded-md border border-slate-200 bg-slate-100 px-1.5 py-0.5 font-mono text-[10px] font-medium text-slate-700 shadow-2xs dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200">
                        {k}
                      </kbd>
                    </React.Fragment>
                  ))}
                </div>
              </div>
            ))}
          </div>

          <div className="space-y-1.5 rounded-xl border border-slate-200/80 bg-slate-50/80 p-3 text-[11px] leading-relaxed text-slate-600 dark:border-slate-800 dark:bg-slate-950/60 dark:text-slate-400">
            <div className="font-semibold text-slate-700 dark:text-slate-200">实用小贴士</div>
            <ul className="list-inside list-disc space-y-1">
              {tips.map((tip) => (
                <li key={tip}>{tip}</li>
              ))}
            </ul>
          </div>
        </div>
      </div>
    </div>
  );
};
