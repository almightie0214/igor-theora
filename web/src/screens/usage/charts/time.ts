import { t } from '../../../app/language';
import { usageNumber } from './format';
import type { UsageQuotaWindow } from './types';

export function dateAt(at?: string | null): Date | null {
  if (!at || at.startsWith('0001')) return null;
  const date = new Date(at);
  return Number.isFinite(date.getTime()) ? date : null;
}

const pad = (value: number) => String(value).padStart(2, '0');

export function stamp(at?: string | null): string {
  const date = dateAt(at);
  if (!date) return '—';
  const kst = new Date(date.getTime() + 9 * 3600000);
  return `${String(kst.getUTCFullYear()).padStart(4, '0')}-${pad(kst.getUTCMonth() + 1)}-${pad(kst.getUTCDate())} ${pad(kst.getUTCHours())}:${pad(kst.getUTCMinutes())} KST`;
}

function relativeHours(abs: number, ahead: boolean): string {
  const hours = Math.floor(abs / 3600), minutes = Math.floor((abs % 3600) / 60);
  if (minutes) return ahead ? t('{0}시간 {1}분 후', hours, minutes) : t('{0}시간 {1}분 전', hours, minutes);
  return ahead ? t('{0}시간 후', hours) : t('{0}시간 전', hours);
}

function relativeDays(abs: number, ahead: boolean): string {
  const days = Math.floor(abs / 86400), hours = Math.floor((abs % 86400) / 3600);
  if (hours) return ahead ? t('{0}일 {1}시간 후', days, hours) : t('{0}일 {1}시간 전', days, hours);
  return ahead ? t('{0}일 후', days) : t('{0}일 전', days);
}

export function relativeTime(at: string | null | undefined, now: number): string {
  const date = dateAt(at);
  if (!date || !Number.isFinite(now)) return t('관측 없음');
  const seconds = Math.floor((now - date.getTime()) / 1000);
  const ahead = seconds < 0, abs = Math.abs(seconds);
  if (abs < 60) return ahead ? t('1분 이내 후') : t('방금');
  if (abs < 3600) return ahead ? t('{0}분 후', Math.floor(abs / 60)) : t('{0}분 전', Math.floor(abs / 60));
  return abs < 86400 ? relativeHours(abs, ahead) : relativeDays(abs, ahead);
}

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
