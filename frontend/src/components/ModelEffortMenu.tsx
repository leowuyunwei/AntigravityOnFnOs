import React, { useEffect, useMemo, useRef, useState } from 'react';
import { Check, ChevronLeft, ChevronRight, RefreshCw } from 'lucide-react';
import type { ModelOption } from '../types';
import {
  EFFORT_OPTIONS,
  groupModelsIntoFamilies,
  isFamilyActive,
  isVariantActive,
  type ModelFamily,
} from '../utils/modelCatalog';

export interface ModelEffortMenuProps {
  open: boolean;
  placement?: 'top' | 'bottom';
  model: string;
  effort: string;
  models: ModelOption[];
  onSelect: (model: string, effort: string) => void;
  onClose: () => void;
  onRefreshModels?: () => void;
}

export const ModelEffortMenu: React.FC<ModelEffortMenuProps> = ({
  open,
  placement = 'top',
  model,
  effort,
  models,
  onSelect,
  onClose,
  onRefreshModels,
}) => {
  const families = useMemo(() => groupModelsIntoFamilies(models, model), [models, model]);

  const [activeFamilyId, setActiveFamilyId] = useState<string>('');
  const [mobileStep, setMobileStep] = useState<'models' | 'efforts'>('models');
  const [focusPane, setFocusPane] = useState<'models' | 'efforts'>('models');
  const [focusedVariantIdx, setFocusedVariantIdx] = useState(0);
  const [customModelInput, setCustomModelInput] = useState('');
  const [customFamily, setCustomFamily] = useState<ModelFamily | null>(null);

  const containerRef = useRef<HTMLDivElement | null>(null);
  const wasOpenRef = useRef(false);

  const allFamilies = useMemo(() => {
    if (
      customFamily &&
      !families.some((fam) => fam.id === customFamily.id)
    ) {
      return [...families, customFamily];
    }
    return families;
  }, [families, customFamily]);

  const activeFamily = useMemo(
    () => allFamilies.find((fam) => fam.id === activeFamilyId) || allFamilies[0],
    [allFamilies, activeFamilyId]
  );

  // Reset drill-down step and sync highlighted family whenever the menu opens
  useEffect(() => {
    if (open && !wasOpenRef.current) {
      const matched = families.find((fam) => isFamilyActive(fam, model, effort)) || families[0];
      setActiveFamilyId(matched?.id ?? '');
      setMobileStep('models');
      setFocusPane('models');
      setCustomModelInput('');
      setCustomFamily(null);
      if (matched) {
        const vIdx = matched.variants.findIndex((v) =>
          isVariantActive(matched, v, model, effort)
        );
        setFocusedVariantIdx(vIdx >= 0 ? vIdx : 0);
      } else {
        setFocusedVariantIdx(0);
      }
      requestAnimationFrame(() => {
        containerRef.current?.focus();
      });
    }
    wasOpenRef.current = open;
  }, [open, families, model, effort]);

  if (!open || !activeFamily) return null;

  const activateFamily = (fam: ModelFamily, enterEfforts = false) => {
    setActiveFamilyId(fam.id);
    const vIdx = fam.variants.findIndex((v) => isVariantActive(fam, v, model, effort));
    setFocusedVariantIdx(vIdx >= 0 ? vIdx : 0);
    if (enterEfforts) {
      setFocusPane('efforts');
      setMobileStep('efforts');
    }
  };

  const handleSelectVariant = (variantModelId: string, variantEffort: string) => {
    onSelect(variantModelId, variantEffort);
    onClose();
  };

  const handleCustomModelSubmit = (enterEfforts: boolean) => {
    const trimmed = customModelInput.trim();
    if (!trimmed) return;
    const existing = families.find((fam) => fam.id === trimmed);
    if (existing) {
      activateFamily(existing, enterEfforts);
      return;
    }
    const created: ModelFamily = {
      id: trimmed,
      displayName: trimmed,
      subtitle: '自定义模型',
      hasNativeVariants: false,
      variants: EFFORT_OPTIONS.map((opt) => ({
        key: `${trimmed}::${opt.value || 'default'}`,
        modelId: trimmed,
        effort: opt.value,
        label: opt.label,
        shortLabel: opt.shortLabel,
        desc: opt.desc,
      })),
    };
    setCustomFamily(created);
    setActiveFamilyId(created.id);
    setFocusedVariantIdx(0);
    if (enterEfforts) {
      setFocusPane('efforts');
      setMobileStep('efforts');
    }
  };

  const getFamilyBadge = (fam: ModelFamily): string => {
    if (!isFamilyActive(fam, model, effort)) return '';
    if (fam.hasNativeVariants) {
      return fam.variants.find((v) => v.modelId === model)?.shortLabel || '';
    }
    if (!effort) return '';
    return EFFORT_OPTIONS.find((opt) => opt.value === effort)?.shortLabel || effort;
  };

  const handleKeyDown = (e: React.KeyboardEvent<HTMLDivElement>) => {
    const targetTag = (e.target as HTMLElement | null)?.tagName;
    if (targetTag === 'INPUT' || targetTag === 'TEXTAREA') {
      if (e.key === 'Escape') {
        e.preventDefault();
        e.stopPropagation();
        onClose();
      }
      return;
    }

    if (e.key === 'Escape') {
      e.preventDefault();
      e.stopPropagation();
      onClose();
      return;
    }

    if (focusPane === 'models') {
      const idx = Math.max(
        0,
        allFamilies.findIndex((fam) => fam.id === activeFamily.id)
      );
      if (e.key === 'ArrowDown') {
        e.preventDefault();
        const next = allFamilies[(idx + 1) % allFamilies.length];
        if (next) activateFamily(next, false);
      } else if (e.key === 'ArrowUp') {
        e.preventDefault();
        const prev = allFamilies[(idx - 1 + allFamilies.length) % allFamilies.length];
        if (prev) activateFamily(prev, false);
      } else if (e.key === 'ArrowRight' || e.key === 'Enter') {
        e.preventDefault();
        activateFamily(activeFamily, true);
      }
    } else {
      const variants = activeFamily.variants;
      if (variants.length === 0) return;
      if (e.key === 'ArrowDown') {
        e.preventDefault();
        setFocusedVariantIdx((i) => (i + 1) % variants.length);
      } else if (e.key === 'ArrowUp') {
        e.preventDefault();
        setFocusedVariantIdx((i) => (i - 1 + variants.length) % variants.length);
      } else if (e.key === 'ArrowLeft') {
        e.preventDefault();
        setFocusPane('models');
        setMobileStep('models');
      } else if (e.key === 'Enter') {
        e.preventDefault();
        const chosen = variants[Math.min(focusedVariantIdx, variants.length - 1)];
        if (chosen) handleSelectVariant(chosen.modelId, chosen.effort);
      }
    }
  };

  const posClass =
    placement === 'bottom'
      ? 'right-0 top-full left-0 mt-2 sm:right-auto'
      : 'right-0 bottom-full left-0 mb-2 sm:right-auto';

  const flyoutAlignClass = placement === 'bottom' ? 'top-0' : 'bottom-0';

  const customInputBlock =
    models.length === 0 ? (
      <div className="mt-1.5 border-t border-slate-100 px-1.5 pt-2 pb-1 dark:border-slate-800">
        <div className="mb-1 text-[10px] font-medium text-slate-400">
          未检测到模型列表，可输入自定义模型 ID
        </div>
        <div className="flex items-center gap-1.5">
          <input
            type="text"
            value={customModelInput}
            onChange={(e) => setCustomModelInput(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter') {
                e.preventDefault();
                e.stopPropagation();
                handleCustomModelSubmit(true);
              }
            }}
            placeholder="例如 gemini-2.5-pro"
            className="min-w-0 flex-1 rounded-lg border border-slate-200 bg-slate-50 px-2 py-1 text-xs text-slate-800 placeholder-slate-400 focus:border-indigo-400 focus:outline-none dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100 dark:placeholder-slate-500"
          />
          <button
            type="button"
            disabled={!customModelInput.trim()}
            onClick={() => handleCustomModelSubmit(true)}
            className="flex shrink-0 items-center gap-0.5 rounded-lg bg-indigo-600 px-2 py-1 text-[11px] font-medium text-white transition hover:bg-indigo-500 disabled:opacity-40"
          >
            <span>选择</span>
            <ChevronRight className="h-3 w-3" />
          </button>
        </div>
      </div>
    ) : null;

  return (
    <div
      ref={containerRef}
      tabIndex={-1}
      onKeyDown={handleKeyDown}
      role="menu"
      aria-label="选择模型与思考强度"
      className={`absolute z-30 outline-none ${posClass}`}
    >
      {/* Desktop: Level 1 panel + Level 2 cascading flyout */}
      <div className="relative hidden sm:block">
        <div className="w-64 rounded-2xl border border-slate-200 bg-white p-1.5 shadow-xl dark:border-slate-700 dark:bg-slate-900">
          <div className="mb-1 flex items-center justify-between px-2.5 py-1">
            <span className="text-[11px] font-medium text-slate-400">选择模型</span>
            {onRefreshModels && (
              <button
                type="button"
                onClick={onRefreshModels}
                title="刷新可用模型列表 (agy models)"
                className="flex items-center gap-1 rounded-md px-1.5 py-0.5 text-[11px] text-indigo-600 transition hover:bg-indigo-50 dark:text-indigo-400 dark:hover:bg-indigo-500/15"
              >
                <RefreshCw className="h-3 w-3" />
                <span>刷新</span>
              </button>
            )}
          </div>

          <div className="max-h-72 space-y-0.5 overflow-y-auto pr-0.5">
            {allFamilies.map((fam) => {
              const isSelectedFamily = isFamilyActive(fam, model, effort);
              const isHoveredOrActive = fam.id === activeFamily.id;
              const badge = getFamilyBadge(fam);
              return (
                <button
                  key={fam.id || 'default-family'}
                  type="button"
                  onMouseEnter={() => {
                    activateFamily(fam, false);
                    setFocusPane('models');
                  }}
                  onFocus={() => activateFamily(fam, false)}
                  onClick={() => activateFamily(fam, true)}
                  className={`flex w-full items-center justify-between gap-2 rounded-xl px-2.5 py-2 text-left text-xs transition ${
                    isHoveredOrActive
                      ? 'bg-slate-100 text-slate-900 dark:bg-slate-800 dark:text-white'
                      : isSelectedFamily
                        ? 'bg-indigo-50/70 text-indigo-700 dark:bg-indigo-500/10 dark:text-indigo-300'
                        : 'text-slate-700 hover:bg-slate-100 dark:text-slate-200 dark:hover:bg-slate-800/70'
                  }`}
                >
                  <div className="min-w-0 flex-1">
                    <div className="flex items-center gap-1.5">
                      {isSelectedFamily && (
                        <span className="h-1.5 w-1.5 shrink-0 rounded-full bg-indigo-500 dark:bg-indigo-400" />
                      )}
                      <span
                        className={`truncate ${isSelectedFamily ? 'font-semibold' : 'font-medium'}`}
                      >
                        {fam.displayName}
                      </span>
                    </div>
                    {fam.subtitle && (
                      <div className="mt-0.5 truncate text-[10px] text-slate-400">
                        {fam.subtitle}
                      </div>
                    )}
                  </div>

                  <div className="flex shrink-0 items-center gap-1">
                    {badge && (
                      <span className="rounded-md bg-indigo-50 px-1.5 py-0.5 text-[10px] font-medium text-indigo-600 dark:bg-indigo-500/20 dark:text-indigo-300">
                        {badge}
                      </span>
                    )}
                    <ChevronRight
                      className={`h-3.5 w-3.5 ${
                        isHoveredOrActive
                          ? 'text-indigo-500 dark:text-indigo-400'
                          : 'text-slate-400'
                      }`}
                    />
                  </div>
                </button>
              );
            })}
          </div>

          {customInputBlock}
        </div>

        {/* Level 2 flyout with invisible pl-1.5 hover bridge */}
        <div className={`absolute left-full pl-1.5 ${flyoutAlignClass}`}>
          <div className="w-60 rounded-2xl border border-slate-200 bg-white p-1.5 shadow-xl dark:border-slate-700 dark:bg-slate-900">
            <div className="mb-1 border-b border-slate-100 px-2.5 pt-1 pb-1.5 dark:border-slate-800">
              <div className="truncate text-xs font-semibold text-slate-800 dark:text-slate-100">
                {activeFamily.displayName}
              </div>
              <div className="text-[10px] text-slate-400">选择思考强度</div>
            </div>

            <div className="max-h-72 space-y-0.5 overflow-y-auto pr-0.5">
              {activeFamily.variants.map((variant, idx) => {
                const active = isVariantActive(activeFamily, variant, model, effort);
                const focused = focusPane === 'efforts' && focusedVariantIdx === idx;
                return (
                  <button
                    key={variant.key}
                    type="button"
                    onMouseEnter={() => {
                      setFocusPane('efforts');
                      setFocusedVariantIdx(idx);
                    }}
                    onClick={() => handleSelectVariant(variant.modelId, variant.effort)}
                    className={`flex w-full items-start justify-between gap-2 rounded-xl px-2.5 py-2 text-left text-xs transition ${
                      active
                        ? 'bg-indigo-50 text-indigo-700 dark:bg-indigo-500/15 dark:text-indigo-300'
                        : focused
                          ? 'bg-slate-100 text-slate-900 dark:bg-slate-800 dark:text-white'
                          : 'text-slate-700 hover:bg-slate-100 dark:text-slate-200 dark:hover:bg-slate-800/70'
                    }`}
                  >
                    <div className="min-w-0">
                      <div className={active ? 'font-semibold' : 'font-medium'}>
                        {variant.label}
                      </div>
                      <div className="mt-0.5 text-[10px] text-slate-400">{variant.desc}</div>
                    </div>
                    {active && <Check className="mt-0.5 h-3.5 w-3.5 shrink-0" />}
                  </button>
                );
              })}
            </div>
          </div>
        </div>
      </div>

      {/* Mobile: full-width drill-down panel */}
      <div className="w-full rounded-2xl border border-slate-200 bg-white p-1.5 shadow-xl sm:hidden dark:border-slate-700 dark:bg-slate-900">
        {mobileStep === 'models' ? (
          <>
            <div className="mb-1 flex items-center justify-between px-2.5 py-1">
              <span className="text-[11px] font-medium text-slate-400">选择模型</span>
              {onRefreshModels && (
                <button
                  type="button"
                  onClick={onRefreshModels}
                  title="刷新可用模型列表 (agy models)"
                  className="flex items-center gap-1 rounded-md px-1.5 py-0.5 text-[11px] text-indigo-600 transition hover:bg-indigo-50 dark:text-indigo-400 dark:hover:bg-indigo-500/15"
                >
                  <RefreshCw className="h-3 w-3" />
                  <span>刷新</span>
                </button>
              )}
            </div>

            <div className="max-h-64 space-y-0.5 overflow-y-auto pr-0.5">
              {allFamilies.map((fam) => {
                const isSelectedFamily = isFamilyActive(fam, model, effort);
                const badge = getFamilyBadge(fam);
                return (
                  <button
                    key={fam.id || 'default-family'}
                    type="button"
                    onClick={() => activateFamily(fam, true)}
                    className={`flex w-full items-center justify-between gap-2 rounded-xl px-2.5 py-2.5 text-left text-xs transition ${
                      isSelectedFamily
                        ? 'bg-indigo-50/80 text-indigo-700 dark:bg-indigo-500/15 dark:text-indigo-300'
                        : 'text-slate-700 hover:bg-slate-100 dark:text-slate-200 dark:hover:bg-slate-800/70'
                    }`}
                  >
                    <div className="min-w-0 flex-1">
                      <div className="flex items-center gap-1.5">
                        {isSelectedFamily && (
                          <span className="h-1.5 w-1.5 shrink-0 rounded-full bg-indigo-500 dark:bg-indigo-400" />
                        )}
                        <span
                          className={`truncate ${isSelectedFamily ? 'font-semibold' : 'font-medium'}`}
                        >
                          {fam.displayName}
                        </span>
                      </div>
                      {fam.subtitle && (
                        <div className="mt-0.5 truncate text-[10px] text-slate-400">
                          {fam.subtitle}
                        </div>
                      )}
                    </div>
                    <div className="flex shrink-0 items-center gap-1">
                      {badge && (
                        <span className="rounded-md bg-indigo-100/80 px-1.5 py-0.5 text-[10px] font-medium text-indigo-700 dark:bg-indigo-500/25 dark:text-indigo-200">
                          {badge}
                        </span>
                      )}
                      <ChevronRight className="h-4 w-4 text-slate-400" />
                    </div>
                  </button>
                );
              })}
            </div>

            {customInputBlock}
          </>
        ) : (
          <>
            <div className="mb-1 border-b border-slate-100 px-1 pb-1.5 dark:border-slate-800">
              <button
                type="button"
                onClick={() => {
                  setMobileStep('models');
                  setFocusPane('models');
                }}
                className="flex items-center gap-1 rounded-lg px-1.5 py-1 text-xs font-medium text-indigo-600 transition hover:bg-indigo-50 dark:text-indigo-400 dark:hover:bg-indigo-500/15"
              >
                <ChevronLeft className="h-3.5 w-3.5" />
                <span>返回模型列表</span>
              </button>
              <div className="mt-1 px-1.5">
                <div className="truncate text-xs font-semibold text-slate-800 dark:text-slate-100">
                  {activeFamily.displayName}
                </div>
                <div className="text-[10px] text-slate-400">选择思考强度</div>
              </div>
            </div>

            <div className="max-h-60 space-y-0.5 overflow-y-auto pr-0.5">
              {activeFamily.variants.map((variant) => {
                const active = isVariantActive(activeFamily, variant, model, effort);
                return (
                  <button
                    key={variant.key}
                    type="button"
                    onClick={() => handleSelectVariant(variant.modelId, variant.effort)}
                    className={`flex w-full items-start justify-between gap-2 rounded-xl px-2.5 py-2.5 text-left text-xs transition ${
                      active
                        ? 'bg-indigo-50 text-indigo-700 dark:bg-indigo-500/15 dark:text-indigo-300'
                        : 'text-slate-700 hover:bg-slate-100 dark:text-slate-200 dark:hover:bg-slate-800/70'
                    }`}
                  >
                    <div className="min-w-0">
                      <div className={active ? 'font-semibold' : 'font-medium'}>
                        {variant.label}
                      </div>
                      <div className="mt-0.5 text-[10px] text-slate-400">{variant.desc}</div>
                    </div>
                    {active && <Check className="mt-0.5 h-4 w-4 shrink-0" />}
                  </button>
                );
              })}
            </div>
          </>
        )}
      </div>
    </div>
  );
};
