import { useState } from 'react';
import { Tooltip, TooltipTrigger } from 'react-aria-components';
import { t } from '../../app/language';
import { Button } from './Button';
import './controls.css';

const pad = (value: number) => String(value).padStart(2, '0');

export function dateAt(at?: string | null): Date | null {
  if (!at || at.startsWith('0001')) return null;
  const date = new Date(at);
  return Number.isFinite(date.getTime()) ? date : null;
}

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

export type TimeTagProps = {
  readonly at?: string | null;
  readonly now: number;
  readonly text?: string;
  readonly className?: string;
};

/** Relative time with hover/focus tooltip and click/keyboard in-place expansion (uiux-principles §6). */
export function TimeTag({ at, now, text, className }: TimeTagProps) {
  const [expanded, setExpanded] = useState(false);
  const date = dateAt(at);
  if (!date || !at) return <>—</>;
  const absolute = stamp(at);
  return <TooltipTrigger delay={300} closeDelay={0}>
    <Button className={className ? `control-time ${className}` : 'control-time'} aria-expanded={expanded} onPress={() => setExpanded(open => !open)}>
      <time dateTime={date.toISOString()}>{expanded ? absolute : text ?? relativeTime(at, now)}</time>
    </Button>
    <Tooltip className="control-tooltip" placement="top" offset={6}>{absolute}</Tooltip>
  </TooltipTrigger>;
}
