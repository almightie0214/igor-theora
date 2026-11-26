import type { KeyboardEvent, ReactNode } from 'react';
import { Pressable } from 'react-aria-components';
import type { PressEvent } from 'react-aria-components';
import { Button } from '../../../parts/controls';
import { t } from '../../../app/language';
import { usageChartKey } from './chartMath';
import type { UsageChartSelection } from './types';

export type ChartItem = { readonly key: UsageChartSelection; readonly label: string; readonly shape?: ReactNode };
export type PicksProps = {
  readonly items: readonly ChartItem[]; readonly selectedId: string;
  readonly onSelect?: (key: UsageChartSelection) => void;
};
const modified = (event: { altKey: boolean; ctrlKey: boolean; metaKey: boolean }) => event.altKey || event.ctrlKey || event.metaKey;
export const chartPress = (action?: () => void) => (event: PressEvent) => { if (!modified(event)) action?.(); };

// Guard before React Aria's press handlers so composition/modifiers never become
// selection intents. Tab and unmodified activation remain owned by React Aria.
export function guardChartInput(event: KeyboardEvent) {
  if (event.nativeEvent.isComposing || modified(event)) event.stopPropagation();
}
function navigate(event: KeyboardEvent, items: readonly ChartItem[], onSelect?: PicksProps['onSelect']) {
  const deltas: Record<string, number> = { ArrowLeft: -1, ArrowUp: -1, ArrowRight: 1, ArrowDown: 1, Home: 0, End: 0 };
  if (!Object.hasOwn(deltas, event.key)) return;
  event.preventDefault();
  const current = event.currentTarget;
  const siblings = Array.from(current.closest('svg, ul')!.querySelectorAll<HTMLElement>('[data-usage-pick]'));
  const index = siblings.indexOf(current as HTMLElement);
  const target = event.key === 'Home' ? 0 : event.key === 'End' ? items.length - 1
    : (index + deltas[event.key] + items.length) % items.length;
  siblings[target].focus();
  onSelect?.(items[target].key);
}
export function ChartMarks({ items, selectedId, onSelect }: PicksProps) {
  return items.map(item => {
    const id = usageChartKey(item.key);
    return <Pressable key={id} onPress={chartPress(() => onSelect?.(item.key))}>
      <g role="button" tabIndex={0} aria-label={item.label} aria-pressed={selectedId === id} data-usage-pick={id}
        onKeyDown={event => navigate(event, items, onSelect)}>{item.shape}</g>
    </Pressable>;
  });
}
export function ChartPicks({ items, selectedId, onSelect, className, scrollKey }: PicksProps & { readonly className?: string; readonly scrollKey?: string }) {
  return <ul className={className} data-usage-scroll={scrollKey}>{items.map(item => {
    const id = usageChartKey(item.key);
    return <li key={id}><Button className="usage-chart-pick" data-usage-pick={id} aria-pressed={selectedId === id}
      onPress={chartPress(() => onSelect?.(item.key))} onKeyDown={event => navigate(event, items, onSelect)}>
      {item.label}
    </Button></li>;
  })}</ul>;
}
export function ChartReads({ placeKey, ...props }: PicksProps & { readonly placeKey?: string }) {
  return <details className="usage-chart-reads" data-usage-details={placeKey}><summary>{t('정확한 읽기')}</summary>
    <ChartPicks {...props} scrollKey={placeKey ? `${placeKey}:list` : undefined} /></details>;
}
