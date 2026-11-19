import { memo, useId, useMemo, useState } from 'react';
import { Link } from 'react-aria-components';
import { t } from '../../app/language';
import { Button, Icon, IconButton } from '../../parts/controls';
import { Callout } from '../../parts/surfaces';
import { BulkExecutionControls } from '../detail/ExecutionControls';
import type { ExecutionControl } from '../detail/types';
import { taskKey } from '../board/model';
import type { Group } from './model';
import { goalHref } from './model';
import { GraphNode } from './GraphNode';
import type { Pick } from './GraphNode';
import { GraphEdge } from './GraphEdges';
import { useLayout } from './useLayout';
import { LastChecked } from './LastChecked';
import type { Calculator, Geometry } from './layout';

function GoalHeading({ group }: { group: Group }) {
  const [reading, setReading] = useState(false);
  const { goal, label } = group;
  return <div className="graph-label">
    <Link href={goalHref(goal)}>{label}</Link>
    <Button className="graph-read" aria-expanded={reading} onPress={() => {
      if (window.matchMedia('(width < 689px)').matches) setReading(!reading);
    }}><span data-user>{goal.title || goal.id}</span></Button>
    {goal.stopped && <span>{t('종료됨')}</span>}
    {group.waits.map(wait => <span className="graph-wait" key={wait.id}>
      {wait.kind === 'dep' ? t('선행') : t('파일 대기')}{' '}
      <Link href={goalHref({ project: goal.project, id: wait.id })}>{wait.label}</Link>
    </span>)}
    <BulkExecutionControls name={`${goal.project_name || goal.project} · ${label} | ${goal.title || goal.id}`}
      target={{ project: goal.project, goal: goal.id, execution_scope: 'goal', execution_control: goal.execution as ExecutionControl | undefined }}
      next={group.allOn ? 'stop' : 'start'} compact />
  </div>;
}
function GraphCanvas({ group, geometry, picked, marker, zoom, onPick, onOpen }: {
  group: Group; geometry: Geometry; picked?: string; marker: string; zoom: number;
  onPick: (pick: Pick) => void; onOpen: (task: Group['nodes'][string]['task'], pick: Pick) => void;
}) {
  const nodes = group.nodes;
  const edge = (route: Geometry['routes'][number], highlight = false) => {
    const source = nodes[route.source]?.task, target = nodes[route.target]?.task;
    return <GraphEdge key={route.id} route={route} marker={marker} highlight={highlight}
      cross={source?.goal !== target?.goal} done={!route.wait && source?.status === 'done' && target?.status === 'done'} />;
  };
  return <svg width={geometry.width * zoom} height={geometry.height * zoom}
    viewBox={`0 0 ${geometry.width} ${geometry.height}`} aria-label={t('{0} Task 의존 그래프', group.label)}>
    <defs>{['normal', 'cross', 'done', 'highlight'].map(tone => <marker key={tone} id={`${marker}-${tone}`}
      markerUnits="userSpaceOnUse" markerWidth={8} markerHeight={8} refX={8} refY={4} orient="auto">
      <path className={`graph-arrow ${tone}`} d="M 0 0 L 8 4 L 0 8 Z" /></marker>)}</defs>
    {geometry.routes.map(route => edge(route))}
    <g className="graph-overlay" aria-hidden="true">
      {geometry.routes.filter(route => route.source === picked || route.target === picked).map(route => edge(route, true))}
    </g>
    {Object.values(group.nodes).map(node => {
      const key = taskKey(node.task), position = geometry.positions[key];
      return position && <GraphNode key={key} node={node} x={position.x} y={position.y} group={group.key}
        selected={picked === key} onPick={onPick} onOpen={onOpen} />;
    })}
  </svg>;
}
export const GraphGoal = memo(function GraphGoal({ group, picked, onPick, onClear, onOpen, calculator }: {
  group: Group; picked?: string; onPick: (pick: Pick) => void; onClear: () => void;
  onOpen: (task: Group['nodes'][string]['task'], pick: Pick) => void; calculator?: Calculator;
}) {
  const layout = useLayout(group.topology, calculator), marker = useId().replaceAll(':', '');
  const [zoom, setZoom] = useState(1);
  // A failed refresh keeps the last graph, without reinterpreting geometry as fresh data.
  const geometry = layout.geometry;
  const shown = useMemo(() => geometry ? { ...group, nodes: Object.fromEntries(Object.entries(group.nodes).filter(([key]) => geometry.positions[key])) } : group, [group, geometry]);
  return <section className="graph-goal" data-graph-goal={group.key}>
    <GoalHeading group={group} />
    {layout.pending && <div role="status" aria-label={t('불러오는 중')}>{geometry ? <Icon name="spinner" /> : t('불러오는 중')}</div>}
    {layout.error && <Callout kind="error"><span>{layout.at && <LastChecked at={layout.at} />} {layout.error}</span>
      <Button size="small" onPress={layout.retry}>{t('다시 시도')}</Button></Callout>}
    {geometry && <>
      <div className="graph-zoom">
        <IconButton icon="collapse" label={t('축소')} isDisabled={zoom <= 1} onPress={() => setZoom(value => Math.max(1, value / 1.25))} />
        <IconButton icon="expand" label={t('확대')} isDisabled={zoom >= 2} onPress={() => setZoom(value => Math.min(2, value * 1.25))} />
      </div>
      <div className="graph-scroll" tabIndex={0} aria-label={t('{0} Task 의존 그래프', group.label)} onClick={event => {
        if (!(event.target as Element).closest('button,a')) onClear();
      }}>
        <GraphCanvas group={shown} geometry={geometry} picked={picked} marker={marker} zoom={zoom} onPick={onPick} onOpen={onOpen} />
      </div>
    </>}
  </section>;
});
