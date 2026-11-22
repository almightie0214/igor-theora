import { useState } from 'react';
import type { Key, Selection } from 'react-aria-components';
import { t } from '../../../app/language';
import { SmallLabelButton } from '../../../parts/controls';
import { useProjectSelectionRevision } from '../../../header/HeaderServices';
import type { TableItem } from '../../../parts/table';
import { GroupExecutionControls } from '../../detail/ExecutionControls';
import { taskEnded, taskKey } from '../model';
import type { BoardRow } from '../TaskCells';
import './selection.css';

export const selectable = (task: BoardRow) => !taskEnded(task) && !task.closed && !task.goal.startsWith('theora-');
export const selectionKey = (task: BoardRow) => encodeURIComponent(taskKey(task));

export function useBoardSelection<T = BoardRow>(
  items: readonly TableItem<T>[],
  collapsed?: ReadonlySet<Key>,
  resolve: (value: T) => BoardRow | undefined = value => value as unknown as BoardRow,
) {
  const [active, setActive] = useState(false), [keys, setKeys] = useState<Set<Key>>(() => new Set());
  const revision = useProjectSelectionRevision(), [consumed, setConsumed] = useState(revision);
  if (consumed !== revision) { setConsumed(revision); setKeys(new Set()); setActive(false); }
  const rows = items
    .flatMap(item => item.type === 'group' ? (collapsed?.has(item.id) ? [] : item.rows) : [item])
    .flatMap(row => { const resolved = resolve(row.value); return resolved ? [resolved] : []; })
    .filter(selectable);
  const chosen = rows.filter(task => keys.has(selectionKey(task)));
  const nextKeys = new Set(chosen.map(selectionKey));
  if (nextKeys.size !== keys.size) setKeys(nextKeys);
  const selectedKeys = nextKeys.size === keys.size ? keys : nextKeys;
  const onSelectionChange = (next: Selection) => {
    const valid = new Set(rows.map(selectionKey));
    setKeys(next === 'all' ? valid : new Set([...next].filter(key => valid.has(String(key)))));
  };
  return {
    active, selectedKeys, onSelectionChange,
    bar: <div className="board-selection" role="group" aria-label={t('Task 선택')}>
      <SmallLabelButton aria-pressed={active} onPress={() => { setActive(!active); setKeys(new Set()); }}>{t('Task 선택')}</SmallLabelButton>
      {active && <><span role="status">{t('선택 {0}개', chosen.length)}</span>
        <SmallLabelButton onPress={() => setKeys(new Set(rows.map(selectionKey)))}>{t('전체')}</SmallLabelButton>
        <SmallLabelButton onPress={() => setKeys(new Set())}>{t('지우기')}</SmallLabelButton>
        <SelectionActions tasks={chosen} /></>}
    </div>,
  };
}

export function SelectionActions({ tasks }: { tasks: readonly BoardRow[] }) {
  const members = tasks.filter(selectable);
  const stopping = (task: BoardRow) => !!task.execution?.stopping;
  const running = (task: BoardRow) => !stopping(task) && !!(task.execution?.selected || task.execution?.active);
  const starts = members.filter(task => !running(task) && !stopping(task));
  const stops = members.filter(running);
  const stopStatus = stops.some(task => !task.execution?.active) ? 'pending' : 'running';
  return <>
    <span className="board-bulk-action" data-empty={!starts.length}><GroupExecutionControls targets={starts} action="start" status="pending" /></span>
    <span className="board-bulk-action" data-empty={!stops.length}><GroupExecutionControls targets={stops} action="stop" status={stopStatus} /></span>
  </>;
}
