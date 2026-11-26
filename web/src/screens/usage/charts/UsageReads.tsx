import { Fragment, useContext, useState } from 'react';
import type { CSSProperties, ReactNode } from 'react';
import { Tooltip, TooltipTrigger } from 'react-aria-components';
import { t } from '../../../app/language';
import { Button, TimeTag } from '../../../parts/controls';
import { UsagePlaceContext } from '../place';
import { usageRateData } from './format';
import { dateAt, quotaWindowView } from './time';
import type { UsageAggregate, UsageQuotaWindow, UsageRateMetric } from './types';

export { TimeTag };

export function formatNodes(template: string, ...nodes: ReactNode[]) {
  return template.split(/(\{\d+\})/).map((part, index) => {
    const match = part.match(/^\{(\d+)\}$/);
    return match ? <Fragment key={index}>{nodes[Number(match[1])]}</Fragment> : part;
  });
}
export function ExactTime({ at }: { readonly at?: string | null }) {
  return dateAt(at) ? <time dateTime={at!}>{at}</time> : '—';
}
export function UsageRead({ value, text, placeKey }: { readonly value: ReactNode; readonly text: ReactNode; readonly placeKey?: string }) {
  return <details className="usage-read" data-usage-details={placeKey}><summary title={t('정확한 읽기')}>{value}</summary><div>{text}</div></details>;
}
export function UsageRateRead({ aggregate, rateKey, placeKey }: { readonly aggregate: UsageAggregate; readonly rateKey: UsageRateMetric; readonly placeKey?: string }) {
  const rate = usageRateData(aggregate, rateKey);
  return <UsageRead placeKey={placeKey} value={<>{rate.summaryPercent} <small>{rate.scope}</small></>} text={rate.detail} />;
}
export function ReadExpandButton({ label, className = '', placeKey }: { readonly label: string; readonly className?: string; readonly placeKey?: string }) {
  const place = useContext(UsagePlaceContext);
  const [localExpanded, setLocalExpanded] = useState(false);
  const expanded = place && placeKey ? place.expanded.has(placeKey) : localExpanded;
  const toggle = () => {
    if (place && placeKey) place.toggleExpanded(placeKey);
    else setLocalExpanded(value => !value);
  };
  return <Button className={`usage-read-expand ${className}`} aria-expanded={expanded} onPress={toggle}>{label}</Button>;
}
export function QuotaBar({ window, now, placeKey }: { readonly window: UsageQuotaWindow; readonly now: number; readonly placeKey?: string }) {
  const view = quotaWindowView(window, now);
  return <div className="usage-quota-bar" data-tone={view.tone}
    style={{ '--used': String(view.fill) } as CSSProperties}>
    <TooltipTrigger delay={300} closeDelay={0}>
      <ReadExpandButton label={view.label} className="usage-quota-label" placeKey={placeKey} />
      <Tooltip className="control-tooltip" placement="top" offset={6}>{view.label}</Tooltip>
    </TooltipTrigger>
    <small>{view.resetPending ? t('갱신 대기') : <TimeTag at={window.resets_at} now={now} />}</small>
    <strong>{view.roundedPercent}</strong>
  </div>;
}
