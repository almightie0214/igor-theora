import { useLayoutEffect, useRef } from 'react';
import { UsageAnalysis } from './charts';
import type { UsageAnalysisProps } from './charts';

/** Changing the grouping creates a new table configuration. Carry reading
 * positions by their accessible surface name, not by a row or column index. */
export function UsageResults({ loading, ...props }: UsageAnalysisProps & { loading: boolean }) {
  const root = useRef<HTMLDivElement>(null);
  const positions = useRef(new Map<string, { left: number; top: number }>());
  useLayoutEffect(() => {
    const nodes = [...(root.current?.querySelectorAll<HTMLElement>('.table-scroll') ?? [])], savedPositions = positions.current;
    for (const node of nodes) {
      const saved = savedPositions.get(node.getAttribute('aria-label') || '');
      if (saved) { node.scrollLeft = saved.left; node.scrollTop = saved.top; }
    }
    return () => {
      for (const node of nodes) savedPositions.set(node.getAttribute('aria-label') || '', { left: node.scrollLeft, top: node.scrollTop });
    };
  }, [props.data.by]);
  return <div ref={root} className="usage-results" data-loading={loading} aria-hidden={loading} inert={loading}>
    <UsageAnalysis {...props} />
  </div>;
}
