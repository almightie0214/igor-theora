import { memo } from 'react';
import { t } from '../../app/language';
import { pathText } from './layout';
import type { Point, Route } from './layout';

export const GraphEdge = memo(function GraphEdge({ route, marker, cross, done, highlight = false }: {
  route: Route; marker: string; cross: boolean; done: boolean; highlight?: boolean;
}) {
  const points: Point[] = route.points.map(p => [p[0], p[1]]);
  const end = points.at(-1)!, prev = points.at(-2)!;
  points[points.length - 1] = [end[0] - 3, end[1]];
  const tip = points.at(-1)!;
  const tone = highlight ? 'highlight' : done ? 'done' : cross ? 'cross' : 'normal';
  const cls = `${highlight ? 'graph-highlight' : 'graph-edge'}${route.wait ? ' wait' : ''}${cross ? ' cross' : ''}${done ? ' done' : ''}`;
  return <>
    <path className={cls} d={pathText(points)} data-edge-source={highlight ? undefined : route.source}
      data-edge-target={highlight ? undefined : route.target}>{route.wait && <title>{t('파일 겹침')}</title>}</path>
    {!route.wait && <path className={`${cls} tip`} d={pathText([[Math.max(prev[0], tip[0] - 14), tip[1]], tip])}
      markerEnd={`url(#${marker}-${tone})`} />}
  </>;
});
