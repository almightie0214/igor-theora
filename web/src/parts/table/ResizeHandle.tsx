import { useContext } from 'react';
import type { KeyboardEvent } from 'react';
import { ColumnResizer, TableColumnResizeStateContext } from 'react-aria-components';
import { t } from '../../app/language';
import { resizeRange } from './widths';
import type { WidthConfig, Widths } from './widths';
import type { Layout } from './useSizing';
import type { TableResize } from './resize';

// React Aria owns the range input, focus and move/press lifecycle. Only resize policy is replaced.
export function ResizeHandle({ config, column, values, layout, resize }: {
  config: WidthConfig; column: string; values: Widths; layout: Layout; resize: TableResize;
}) {
  const state = useContext(TableColumnResizeStateContext)!;
  const range = resizeRange(config, values, column, layout.area, layout.heads);
  const label = config.columns.find(item => item.id === column)!.label;
  const controlled = {
    ...state,
    updateResizedColumns: (key: string | number, width: number) => resize.update(String(key), width),
    getColumnMinWidth: () => range.low,
    getColumnMaxWidth: () => Infinity,
  };
  function keyDown(event: KeyboardEvent<HTMLDivElement>) {
    if (event.key === 'Escape') { resize.cancel(); return; } // React Aria ends edit mode afterwards.
    const special = event.key === 'Home' || event.key === 'End';
    const shifted = event.shiftKey && ['ArrowLeft', 'ArrowRight'].includes(event.key);
    if (!special && !shifted) return;
    event.preventDefault();
    event.stopPropagation();
    const next = special ? (event.key === 'Home' ? range.low : range.end)
      : values[column] + (event.key === 'ArrowLeft' ? -50 : 50);
    resize.change(resize.update(column, next));
  }
  return <div className="table-resize-boundary" onKeyDownCapture={keyDown}
    title={t('드래그 또는 왼쪽/오른쪽 키 (Shift: 50px), Home/End. Esc: 취소')}
    onPointerDownCapture={event => { if (event.button === 0) resize.beginPointer(event.pointerId); }}
    onFocusCapture={() => {
      if (state.resizingColumn !== column) {
        state.startResize(column);
        state.tableState.setKeyboardNavigationDisabled(true);
      }
    }} onKeyUpCapture={event => {
      if (['Home', 'End', 'ArrowLeft', 'ArrowRight'].includes(event.key)) resize.commit();
    }}>
    <TableColumnResizeStateContext value={controlled}>
      <ColumnResizer className="table-resizer" aria-label={t('{0} 열 너비', label)} />
    </TableColumnResizeStateContext>
  </div>;
}
