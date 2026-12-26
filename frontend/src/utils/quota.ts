import type { AgyUsage, ModelOption, QuotaBucket, QuotaGroup } from '../types';
import { groupModelsIntoFamilies, isFamilyActive, type ModelFamily } from './modelCatalog';

function normalizeText(raw: string): string {
  return raw.toLowerCase().trim();
}

export function matchQuotaGroupForFamily(
  family: ModelFamily,
  usage?: AgyUsage | null
): QuotaGroup | null {
  if (!usage?.available || !usage.groups || usage.groups.length === 0) return null;
  if (!family.id) return null; // Default ("CLI 自动选择") doesn't map to one specific group

  const displayLower = normalizeText(family.displayName);
  const variantIds = family.variants.map((v) => normalizeText(v.modelId)).filter(Boolean);

  // 1. Exact/substring match against `group.models`
  for (const group of usage.groups) {
    const models = group.models || [];
    for (const gm of models) {
      const gmLower = normalizeText(gm);
      if (!gmLower) continue;
      if (
        displayLower === gmLower ||
        displayLower.includes(gmLower) ||
        gmLower.includes(displayLower)
      ) {
        return group;
      }
      if (variantIds.some((id) => id === gmLower || id.includes(gmLower))) {
        return group;
      }
    }
  }

  // 2. Fallback match by model family prefix
  const probe = `${displayLower} ${variantIds.join(' ')}`;
  if (probe.includes('gemini') || probe.includes('orchestrator')) {
    return (
      usage.groups.find((g) => normalizeText(g.name).includes('gemini')) || null
    );
  }
  if (
    probe.includes('claude') ||
    probe.includes('gpt') ||
    /\bo[134]\b/.test(probe)
  ) {
    return (
      usage.groups.find((g) => {
        const name = normalizeText(g.name);
        return name.includes('claude') || name.includes('gpt') || name.includes('3p');
      }) || null
    );
  }

  return null;
}

export function matchQuotaGroupForModel(
  modelId: string,
  models: ModelOption[],
  usage?: AgyUsage | null
): QuotaGroup | null {
  if (!modelId || !usage?.available || !usage.groups?.length) return null;
  const families = groupModelsIntoFamilies(models, modelId);
  const matched = families.find((fam) => isFamilyActive(fam, modelId));
  if (!matched) return null;
  return matchQuotaGroupForFamily(matched, usage);
}

export function pickTightestBucket(group: QuotaGroup): QuotaBucket | null {
  if (!group.buckets || group.buckets.length === 0) return null;
  let best = group.buckets[0];
  for (let i = 1; i < group.buckets.length; i++) {
    const cur = group.buckets[i];
    if (cur.remaining_percent < best.remaining_percent) {
      best = cur;
    } else if (
      cur.remaining_percent === best.remaining_percent &&
      cur.window === '5h' &&
      best.window !== '5h'
    ) {
      best = cur;
    }
  }
  return best;
}

export function getBucketShortLabel(bucket: QuotaBucket): string {
  if (bucket.window === '5h') return '5小时';
  if (bucket.window === 'weekly') return '本周';
  const lower = normalizeText(bucket.name || bucket.id);
  if (lower.includes('5h') || lower.includes('five hour')) return '5小时';
  if (lower.includes('week')) return '本周';
  return bucket.name || '额度';
}

export function getGroupShortName(group: QuotaGroup): string {
  const lower = normalizeText(group.name);
  if (lower.includes('gemini')) return 'Gemini';
  if (lower.includes('claude') && lower.includes('gpt')) return 'Claude/GPT';
  if (lower.includes('claude')) return 'Claude';
  if (lower.includes('gpt')) return 'GPT';
  return group.name.length > 12 ? `${group.name.slice(0, 12)}…` : group.name;
}

export function formatResetCountdown(iso?: string, remainingPercent?: number): string {
  if (!iso) {
    return remainingPercent === undefined || remainingPercent >= 100 ? '满额可用' : '';
  }
  const ts = Date.parse(iso);
  if (Number.isNaN(ts)) return '';
  const diffMs = ts - Date.now();
  if (diffMs <= 0) return '即将重置';
  const totalMinutes = Math.ceil(diffMs / 60000);
  if (totalMinutes < 60) {
    return `${totalMinutes}分钟后重置`;
  }
  const totalHours = Math.floor(totalMinutes / 60);
  const remMinutes = totalMinutes % 60;
  if (totalHours < 24) {
    return remMinutes > 0 ? `${totalHours}小时${remMinutes}分后重置` : `${totalHours}小时后重置`;
  }
  const days = Math.floor(totalHours / 24);
  const remHours = totalHours % 24;
  return remHours > 0 ? `${days}天${remHours}小时后重置` : `${days}天后重置`;
}

export function getQuotaTone(percent: number): {
  text: string;
  badge: string;
  bar: string;
} {
  if (percent < 20) {
    return {
      text: 'text-rose-600 dark:text-rose-400',
      badge: 'bg-rose-50 text-rose-600 dark:bg-rose-500/15 dark:text-rose-300',
      bar: 'bg-rose-500 dark:bg-rose-400',
    };
  }
  if (percent < 50) {
    return {
      text: 'text-amber-600 dark:text-amber-400',
      badge: 'bg-amber-50 text-amber-700 dark:bg-amber-500/15 dark:text-amber-300',
      bar: 'bg-amber-500 dark:bg-amber-400',
    };
  }
  return {
    text: 'text-emerald-600 dark:text-emerald-400',
    badge: 'bg-emerald-50 text-emerald-700 dark:bg-emerald-500/15 dark:text-emerald-300',
    bar: 'bg-emerald-500 dark:bg-emerald-400',
  };
}

export function formatGroupSummary(group: QuotaGroup): string {
  const ordered = [...group.buckets].sort((a, b) => {
    if (a.window === b.window) return 0;
    if (a.window === '5h') return -1;
    if (b.window === '5h') return 1;
    return 0;
  });
  return ordered
    .map((b) => `${getBucketShortLabel(b)} ${b.remaining_percent}%`)
    .join(' · ');
}

export function formatGroupTooltip(group: QuotaGroup): string {
  const ordered = [...group.buckets].sort((a, b) => {
    if (a.window === b.window) return 0;
    if (a.window === '5h') return -1;
    if (b.window === '5h') return 1;
    return 0;
  });
  const lines = [group.name];
  for (const b of ordered) {
    const reset = formatResetCountdown(b.reset_time, b.remaining_percent);
    lines.push(
      `${getBucketShortLabel(b)}: 剩余 ${b.remaining_percent}%${reset ? ` (${reset})` : ''}`
    );
  }
  return lines.join('\n');
}
