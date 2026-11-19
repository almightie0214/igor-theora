import { useCallback, useRef, useState } from 'react';
import type { WidthConfig, Widths } from './widths';

export type Layout = { area: number; content: Widths; heads: Widths };
const emptyLayout: Layout = { area: 0, content: {}, heads: {} };

function measure(node: HTMLDivElement, config: WidthConfig, rowCount: number): Layout | undefined {
  const content: Widths = {}, heads: Widths = {};
  const table = node.querySelector('table');
  if (!table) return;
  const columns = [...table.querySelectorAll<HTMLElement>('thead th')];
  const bodies = [...table.querySelectorAll<HTMLElement>('tbody')];
  const rows = [...table.querySelectorAll<HTMLTableRowElement>('tbody tr')];
  const completeColumns = columns.length === config.columns.length && config.columns.every(
    (column, index) => columns[index].dataset.column === column.id,
  );
  const completeRows = bodies.length > 0 && rows.length >= rowCount && rows.every(row =>
    [...row.cells].reduce((count, cell) => count + cell.colSpan, 0) === config.columns.length,
  );
  if (!completeColumns || !completeRows) return;
  const changed: { node: HTMLElement; css: string }[] = [table, ...columns, ...bodies]
    .map(node => ({ node, css: node.style.cssText }));
  // Measure intrinsic content once per configuration, not on every rows event or viewport resize.
  try {
    table.style.tableLayout = 'auto';
    table.style.width = 'max-content';
    for (const column of columns) column.style.width = 'auto';
    const read = (into: Widths) => {
      for (const column of config.columns) {
        const head = columns.find(head => head.dataset.column === column.id);
        into[column.id] = Math.ceil(head?.getBoundingClientRect().width ?? 0);
      }
    };
    read(content);
    for (const body of bodies) body.style.display = 'none';
    read(heads);
    if (config.columns.some(column => heads[column.id] <= 0)) return;
  } finally {
    for (const entry of changed) entry.node.style.cssText = entry.css;
  }
  return { area: node.clientWidth, content, heads };
}

export function useSizing(config: WidthConfig, rowCount: number) {
  const [layout, setLayout] = useState(emptyLayout);
  const measured = useRef<Layout | undefined>(undefined);
  const ref = useCallback((node: HTMLDivElement | null) => {
    if (!node) return;
    const built = new MutationObserver(() => update());
    const update = () => {
      if (node.clientWidth <= 0) return;
      measured.current ??= measure(node, config, rowCount);
      if (!measured.current) return;
      built.disconnect();
      const next = { ...measured.current, area: node.clientWidth };
      setLayout(previous => previous.area === next.area && previous.heads === next.heads ? previous : next);
    };
    const observer = new ResizeObserver(update);
    observer.observe(node);
    // A collection can finish without resizing its container. Observe construction only until the first complete measurement.
    if (!measured.current) built.observe(node, { childList: true, subtree: true });
    update();
    return () => { observer.disconnect(); built.disconnect(); };
  }, [config, rowCount]);
  return { ref, layout };
}
