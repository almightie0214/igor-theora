import { t } from '../../../app/language';
import { dateAt, relativeTime, stamp } from '../../../parts/controls';
import { usageNumber } from './format';
import type { UsageQuotaWindow } from './types';

export { dateAt, relativeTime, stamp };

export function quotaName(name?: string | null, key?: string): string {
  if (!name || (key && name === key)) return '';
  return name.replace(/([^\s@<>]+)@([^\s@<>]+)/g, (_, local: string, domain: string) => {
    const chars = Array.from(local);
    return `${chars.slice(0, Math.min(2, chars.length - 1)).join('')}***@${domain}`;
  });
}

export function quotaCredits(value?: string | number | null): string {
  const text = value == null ? '' : String(value);
  if (!text.trim()) return '—';
  const num = Number(text);
  return Number.isFinite(num) ? new Intl.NumberFormat('en-US', { maximumFractionDigits: 2 }).format(num) : text;
}

export function keyCredits(value?: string | number | null): string {
  return value != null && String(value).trim() !== '' ? t('잔액 {0}', quotaCredits(value)) : t('API 크레딧');
}

export function quotaTone(percent: number, severity?: string): string {
  const rounded = Math.round(percent);
  return rounded >= 90 ? 'critical' : rounded >= 75 || Boolean(severity && severity !== 'normal') ? 'warning' : '';
}

export function quotaWindowLabel(window: Pick<UsageQuotaWindow, 'label' | 'label_text'>): string {
  if (window.label_text !== undefined) return window.label_text;
  const split = window.label.indexOf(' · ');
  if (split < 0) return t(window.label);
  const head = window.label.slice(0, split), tail = window.label.slice(split + 3);
  return `${t(head)} · ${tail === '모델' ? t('모델') : tail}`;
}

export function quotaWindowView(window: UsageQuotaWindow, now: number) {
  const resetDate = dateAt(window.resets_at);
  const resetPending = !resetDate || resetDate.getTime() <= now;
  return {
    label: quotaWindowLabel(window),
    fill: Math.max(0, Math.min(100, Math.round(window.used_percent))),
    roundedPercent: `${Math.round(window.used_percent)}%`,
    exactPercent: `${usageNumber(window.used_percent)}%`,
    tone: quotaTone(window.used_percent, window.severity),
    resetPending,
    resetRelative: resetPending ? t('갱신 대기') : relativeTime(window.resets_at, now),
  };
}
