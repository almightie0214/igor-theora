import { useCallback, useState } from 'react';
import type { WidthConfig, Widths } from './widths';

export type Layout = { area: number; content: Widths; heads: Widths };
const emptyLayout: Layout = { area: 0, content: {}, heads: {} };

function measure(node: HTMLDivElement, config: WidthConfig): Layout {
  const content: Widths = {}, heads: Widths = {};
  const table = node.querySelector('table');
  if (!table) return emptyLayout;
  const columns = [...table.querySelectorAll<HTMLElement>('thead th')];
  const bodies = [...table.querySelectorAll<HTMLElement>('tbody')];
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
  } finally {
    for (const entry of changed) entry.node.style.cssText = entry.css;
  }
  return { area: node.clientWidth, content, heads };
}

export function useSizing(config: WidthConfig) {
  const [layout, setLayout] = useState(emptyLayout);
  const ref = useCallback((node: HTMLDivElement | null) => {
    if (!node) return;
    let measured: Layout | undefined;
    const update = () => {
      if (node.clientWidth <= 0 || !node.querySelector('table')) return;
      measured ??= measure(node, config);
      const next = { ...measured, area: node.clientWidth };
      setLayout(previous => previous.area === next.area && previous.heads === next.heads ? previous : next);
    };
    const observer = new ResizeObserver(update);
    observer.observe(node);
    // Collection children may be committed after the outer ref callback. ResizeObserver runs after layout.
    update();
    return () => observer.disconnect();
  }, [config]);
  return { ref, layout };
}
