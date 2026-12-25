import type { ModelOption } from '../types';

export interface EffortOption {
  value: string;
  label: string;
  shortLabel: string;
  desc: string;
}

export const EFFORT_OPTIONS: EffortOption[] = [
  { value: '', label: '默认', shortLabel: '默认', desc: '跟随 CLI 默认思考深度' },
  { value: 'low', label: '低 (low)', shortLabel: '低', desc: '更快响应，适合简单任务' },
  { value: 'medium', label: '中 (medium)', shortLabel: '中', desc: '速度与推理质量均衡' },
  { value: 'high', label: '高 (high)', shortLabel: '高', desc: '更深入分析与复杂推理' },
  { value: 'xhigh', label: '极高 (xhigh)', shortLabel: '极高', desc: '高复杂度任务深度推演' },
  { value: 'max', label: '最大 (max)', shortLabel: '最大', desc: '极致思考深度，耗时较长' },
];

export interface ModelEffortVariant {
  key: string;
  modelId: string;
  effort: string;
  label: string;
  shortLabel: string;
  desc: string;
}

export interface ModelFamily {
  id: string;
  displayName: string;
  subtitle?: string;
  hasNativeVariants: boolean;
  variants: ModelEffortVariant[];
}

const NATIVE_EFFORT_ORDER = ['minimal', 'low', 'medium', 'high', 'xhigh', 'max'] as const;
type NativeEffortKey = (typeof NATIVE_EFFORT_ORDER)[number];

const NATIVE_EFFORT_META: Record<
  NativeEffortKey,
  { label: string; shortLabel: string; desc: string }
> = {
  minimal: { label: '极简 (minimal)', shortLabel: '极简', desc: '极快响应，最少思考' },
  low: { label: '低 (low)', shortLabel: '低', desc: '更快响应，适合简单任务' },
  medium: { label: '中 (medium)', shortLabel: '中', desc: '速度与推理质量均衡' },
  high: { label: '高 (high)', shortLabel: '高', desc: '更深入分析与复杂推理' },
  xhigh: { label: '极高 (xhigh)', shortLabel: '极高', desc: '高复杂度任务深度推演' },
  max: { label: '最大 (max)', shortLabel: '最大', desc: '极致思考深度，耗时较长' },
};

const LABEL_SUFFIX_RE =
  /^(.*?)(?:\s*[\(\[（]\s*(minimal|low|medium|high|xhigh|max)\s*[\)\]）]|\s*[-_–—]\s*(minimal|low|medium|high|xhigh|max)|\s+(minimal|low|medium|high|xhigh|max))\s*$/i;
const ID_SUFFIX_RE = /^(.*?)[-_](minimal|low|medium|high|xhigh|max)$/i;

function buildStandardVariants(modelId: string): ModelEffortVariant[] {
  return EFFORT_OPTIONS.map((opt) => ({
    key: `${modelId || 'default'}::${opt.value || 'default'}`,
    modelId,
    effort: opt.value,
    label: opt.label,
    shortLabel: opt.shortLabel,
    desc: opt.desc,
  }));
}

function findEffortOption(value: string): EffortOption | undefined {
  return EFFORT_OPTIONS.find((opt) => opt.value === value);
}

interface ParsedModelCandidate {
  option: ModelOption;
  baseName: string;
  baseKey: string;
  effortKey: NativeEffortKey | null;
}

function parseModelCandidate(option: ModelOption): ParsedModelCandidate {
  const rawLabel = (option.label || option.id).trim();
  const rawId = option.id.trim();

  const labelMatch = rawLabel.match(LABEL_SUFFIX_RE);
  if (labelMatch) {
    const baseName = labelMatch[1].trim();
    const effortRaw = (labelMatch[2] || labelMatch[3] || labelMatch[4] || '').toLowerCase();
    if (baseName && effortRaw in NATIVE_EFFORT_META) {
      return {
        option,
        baseName,
        baseKey: baseName.toLowerCase(),
        effortKey: effortRaw as NativeEffortKey,
      };
    }
  }

  const idMatch = rawId.match(ID_SUFFIX_RE);
  if (idMatch) {
    const baseId = idMatch[1].trim();
    const effortRaw = idMatch[2].toLowerCase();
    if (baseId && effortRaw in NATIVE_EFFORT_META) {
      const displayName = rawLabel.toLowerCase() !== rawId.toLowerCase() ? rawLabel : baseId;
      return {
        option,
        baseName: displayName,
        baseKey: baseId.toLowerCase(),
        effortKey: effortRaw as NativeEffortKey,
      };
    }
  }

  return {
    option,
    baseName: rawLabel,
    baseKey: rawId.toLowerCase(),
    effortKey: null,
  };
}

/**
 * Groups `agy models` entries into model families for a 2-level selector:
 * - Always starts with the default family (CLI auto selection).
 * - Merges >= 2 entries that share a base name with distinct trailing effort
 *   suffixes (minimal/low/medium/high/xhigh/max) into one native-variant family.
 * - Keeps standalone models with standard `--effort` options.
 * - Appends a custom family when `currentModel` is not matched by any option.
 */
export function groupModelsIntoFamilies(
  models: ModelOption[],
  currentModel: string
): ModelFamily[] {
  const defaultFamily: ModelFamily = {
    id: '',
    displayName: '默认模型',
    subtitle: 'CLI 自动选择',
    hasNativeVariants: false,
    variants: buildStandardVariants(''),
  };

  const candidates = models
    .filter((m) => Boolean(m && m.id && m.id.trim()))
    .map(parseModelCandidate);

  const buckets = new Map<string, ParsedModelCandidate[]>();
  for (const c of candidates) {
    if (!c.effortKey) continue;
    const list = buckets.get(c.baseKey);
    if (list) {
      list.push(c);
    } else {
      buckets.set(c.baseKey, [c]);
    }
  }

  const groupableKeys = new Set<string>();
  for (const [key, list] of buckets.entries()) {
    if (list.length < 2) continue;
    const uniqueEfforts = new Set(list.map((item) => item.effortKey));
    if (uniqueEfforts.size === list.length) {
      groupableKeys.add(key);
    }
  }

  const families: ModelFamily[] = [defaultFamily];
  const emittedGroups = new Set<string>();

  for (const c of candidates) {
    if (c.effortKey && groupableKeys.has(c.baseKey)) {
      if (emittedGroups.has(c.baseKey)) continue;
      emittedGroups.add(c.baseKey);

      const groupItems = [...(buckets.get(c.baseKey) || [])].sort(
        (a, b) =>
          NATIVE_EFFORT_ORDER.indexOf(a.effortKey!) -
          NATIVE_EFFORT_ORDER.indexOf(b.effortKey!)
      );

      families.push({
        id: `native:${c.baseKey}`,
        displayName: c.baseName,
        subtitle: `${groupItems.length} 档思考强度`,
        hasNativeVariants: true,
        variants: groupItems.map((item) => {
          const meta = NATIVE_EFFORT_META[item.effortKey!];
          return {
            key: `native::${item.option.id}`,
            modelId: item.option.id,
            effort: '',
            label: meta.label,
            shortLabel: meta.shortLabel,
            desc: meta.desc,
          };
        }),
      });
    } else {
      families.push({
        id: c.option.id,
        displayName: c.option.label || c.option.id,
        subtitle: c.option.label && c.option.label !== c.option.id ? c.option.id : undefined,
        hasNativeVariants: false,
        variants: buildStandardVariants(c.option.id),
      });
    }
  }

  const trimmedCurrent = currentModel.trim();
  if (
    trimmedCurrent &&
    !families.some((fam) => fam.variants.some((v) => v.modelId === trimmedCurrent))
  ) {
    families.push({
      id: trimmedCurrent,
      displayName: trimmedCurrent,
      subtitle: '自定义模型',
      hasNativeVariants: false,
      variants: buildStandardVariants(trimmedCurrent),
    });
  }

  return families;
}

export function isVariantActive(
  family: ModelFamily,
  variant: ModelEffortVariant,
  model: string,
  effort: string
): boolean {
  if (family.hasNativeVariants) {
    return variant.modelId === model;
  }
  return variant.modelId === model && variant.effort === effort;
}

export function isFamilyActive(
  family: ModelFamily,
  model: string,
  _effort?: string
): boolean {
  if (family.hasNativeVariants) {
    return family.variants.some((v) => v.modelId === model);
  }
  return family.id === model;
}

export function resolveSelectionDisplay(
  model: string,
  effort: string,
  models: ModelOption[]
): { modelName: string; effortBadge: string; fullTitle: string } {
  const families = groupModelsIntoFamilies(models, model);
  const matchedFamily = families.find((fam) => isFamilyActive(fam, model, effort));

  if (matchedFamily) {
    if (matchedFamily.hasNativeVariants) {
      const matchedVariant = matchedFamily.variants.find((v) => v.modelId === model);
      const badge = matchedVariant?.shortLabel || '';
      return {
        modelName: matchedFamily.displayName,
        effortBadge: badge,
        fullTitle: badge ? `${matchedFamily.displayName} · ${badge}` : matchedFamily.displayName,
      };
    }

    const effortMeta = effort ? findEffortOption(effort) : undefined;
    const badge = effort ? effortMeta?.shortLabel || effort : '';
    return {
      modelName: matchedFamily.displayName,
      effortBadge: badge,
      fullTitle: badge ? `${matchedFamily.displayName} · ${badge}` : matchedFamily.displayName,
    };
  }

  const fallbackName = model || '默认模型';
  const effortMeta = effort ? findEffortOption(effort) : undefined;
  const badge = effort ? effortMeta?.shortLabel || effort : '';
  return {
    modelName: fallbackName,
    effortBadge: badge,
    fullTitle: badge ? `${fallbackName} · ${badge}` : fallbackName,
  };
}
