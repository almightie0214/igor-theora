import { Fragment, useState } from 'react';
import type { CSSProperties, ReactNode } from 'react';
import { Tooltip, TooltipTrigger } from 'react-aria-components';
import { t } from '../../../app/language';
import { Button } from '../../../parts/controls';
import { usageRateData } from './format';
import { dateAt, quotaWindowView, relativeTime, stamp } from './time';
import type { UsageAggregate, UsageQuotaWindow, UsageRateMetric } from './types';

export function formatNodes(template: string, ...nodes: ReactNode[]) {
  return template.split(/(\{\d+\})/).map((part, index) => {
    const match = part.match(/^\{(\d+)\}$/);
    return match ? <Fragment key={index}>{nodes[Number(match[1])]}</Fragment> : part;
  });
}
export function ExactTime({ at }: { readonly at?: string | null }) {
  return dateAt(at) ? <time dateTime={at!}>{at}</time> : '—';
}
export function TimeTag({ at, now }: { readonly at: string; readonly now: number }) {
  const [expanded, setExpanded] = useState(false);
  const date = dateAt(at);
  if (!date) return '—';
  return <TooltipTrigger delay={300} closeDelay={0}>
    <Button className="usage-time" aria-expanded={expanded} onPress={() => setExpanded(value => !value)}>
      <time dateTime={date.toISOString()}>{expanded ? stamp(at) : relativeTime(at, now)}</time>
    </Button>
    <Tooltip className="control-tooltip" placement="top" offset={6}>{stamp(at)}</Tooltip>
  </TooltipTrigger>;
}
export function UsageRead({ value, text }: { readonly value: ReactNode; readonly text: ReactNode }) {
  return <details className="usage-read"><summary title={t('정확한 읽기')}>{value}</summary><div>{text}</div></details>;
}
export function UsageRateRead({ aggregate, rateKey }: { readonly aggregate: UsageAggregate; readonly rateKey: UsageRateMetric }) {
  const rate = usageRateData(aggregate, rateKey);
  return <UsageRead value={<>{rate.summaryPercent} <small>{rate.scope}</small></>} text={rate.detail} />;
}
export function ReadExpandButton({ label, className = '' }: { readonly label: string; readonly className?: string }) {
  const [expanded, setExpanded] = useState(false);
  return <Button className={`usage-read-expand ${className}`} aria-expanded={expanded}
    onPress={() => setExpanded(value => !value)}>{label}</Button>;
}
export function QuotaBar({ window, now }: { readonly window: UsageQuotaWindow; readonly now: number }) {
  const view = quotaWindowView(window, now);
  return <div className="usage-quota-bar" data-tone={view.tone}
    style={{ '--used': String(view.fill) } as CSSProperties}>
    <TooltipTrigger delay={300} closeDelay={0}>
      <ReadExpandButton label={view.label} className="usage-quota-label" />
      <Tooltip className="control-tooltip" placement="top" offset={6}>{view.label}</Tooltip>
    </TooltipTrigger>
    <small>{view.resetPending ? t('갱신 대기') : <TimeTag at={window.resets_at} now={now} />}</small>
    <strong>{view.roundedPercent}</strong>
  </div>;
}
