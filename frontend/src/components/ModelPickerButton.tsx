import React, { useEffect, useMemo, useRef, useState } from 'react';
import { ChevronDown, Sparkles } from 'lucide-react';
import type { AgyUsage, ModelOption } from '../types';
import { ModelEffortMenu } from './ModelEffortMenu';
import { resolveSelectionDisplay } from '../utils/modelCatalog';

export interface ModelPickerButtonProps {
  model: string;
  effort: string;
  models: ModelOption[];
  usage?: AgyUsage | null;
  usageLoading?: boolean;
  emptyLabel?: string;
  placement?: 'top' | 'bottom';
  onSelect: (model: string, effort: string) => void;
  onRefreshModels?: () => void;
  onRefreshUsage?: () => void;
}

export const ModelPickerButton: React.FC<ModelPickerButtonProps> = ({
  model,
  effort,
  models,
  usage,
  usageLoading = false,
  emptyLabel,
  placement = 'bottom',
  onSelect,
  onRefreshModels,
  onRefreshUsage,
}) => {
  const [open, setOpen] = useState(false);
  const anchorRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    if (!open) return;
    const handlePointerDown = (e: MouseEvent | TouchEvent) => {
      if (anchorRef.current && !anchorRef.current.contains(e.target as Node)) {
        setOpen(false);
      }
    };
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setOpen(false);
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
  }, [open]);

  const display = useMemo(
    () => resolveSelectionDisplay(model, effort, models),
    [model, effort, models]
  );

  const label = !model && !effort && emptyLabel ? emptyLabel : display.modelName;

  return (
    <div ref={anchorRef} className="relative">
      <button
        type="button"
        onClick={() => setOpen((v) => !v)}
        title={display.fullTitle}
        className={`flex w-full items-center justify-between gap-2 rounded-xl border px-3 py-2 text-left text-xs transition ${
          open
            ? 'border-indigo-500 bg-indigo-50/40 text-slate-900 ring-2 ring-indigo-500/15 dark:border-indigo-500/70 dark:bg-indigo-500/10 dark:text-white'
            : 'border-slate-300 bg-white text-slate-900 hover:border-indigo-400 dark:border-slate-700 dark:bg-slate-950 dark:text-white dark:hover:border-slate-600'
        }`}
      >
        <div className="flex min-w-0 items-center gap-2">
          <Sparkles className="h-3.5 w-3.5 shrink-0 text-indigo-500 dark:text-indigo-400" />
          <span className="truncate font-medium">{label}</span>
          {display.effortBadge && (
            <span className="shrink-0 rounded-md bg-indigo-100/80 px-1.5 py-0.5 text-[10px] font-medium text-indigo-700 dark:bg-indigo-500/20 dark:text-indigo-300">
              {display.effortBadge}
            </span>
          )}
        </div>
        <ChevronDown
          className={`h-4 w-4 shrink-0 text-slate-400 transition-transform ${
            open ? 'rotate-180' : ''
          }`}
        />
      </button>

      <ModelEffortMenu
        open={open}
        placement={placement}
        model={model}
        effort={effort}
        models={models}
        usage={usage}
        usageLoading={usageLoading}
        onSelect={onSelect}
        onClose={() => setOpen(false)}
        onRefreshModels={onRefreshModels}
        onRefreshUsage={onRefreshUsage}
      />
    </div>
  );
};
