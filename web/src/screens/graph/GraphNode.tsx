import { memo, useRef } from 'react';
import { Button, Link } from 'react-aria-components';
import { StatusIndicator, taskStatus } from '../../parts/controls';
import { statusName, taskLabel } from '../detail/labels';
import { taskKey } from '../board/model';
import { goalHref } from './model';
import type { GraphNode as Node } from './model';
import { card } from './layout';

export type Pick = { goal: string; task: string };
export const GraphNode = memo(function GraphNode({ node, x, y, selected, group, onPick, onOpen }: {
  node: Node; x: number; y: number; selected: boolean; group: string;
  onPick: (pick: Pick) => void; onOpen: (task: Node['task'], pick: Pick) => void;
}) {
  const { task, outside, match, originLabel } = node;
  const space = useRef(false), status = taskStatus(task), key = taskKey(task);
  const taskTitle = task.title ?? '';
  const label = taskLabel({ ...task, title: taskTitle });
  const title = outside ? [task.goal_title, taskTitle].filter(Boolean).join(' · ') : taskTitle;
  const pick = { goal: group, task: key };
  return <foreignObject x={x} y={y} width={card.width} height={card.height}>
    <div className="graph-node-host" title={title} data-status={status} data-selected={selected || undefined} data-match={match || undefined}>
      <Button className="graph-node" data-task={key} data-outside={outside || undefined} aria-pressed={selected}
        aria-label={[label, statusName(status)].filter(Boolean).join(' · ')}
        onKeyDown={event => {
          space.current = event.key === ' ';
          if (space.current) { event.preventDefault(); onPick(pick); }
          else event.continuePropagation();
        }}
        onKeyUp={event => { if (event.key === ' ') event.preventDefault(); else event.continuePropagation(); }}
        onPress={event => { if (!(event.pointerType === 'keyboard' && space.current)) onOpen(task, pick); }}>
        <StatusIndicator status={status} />
        <span className="graph-node-code">{taskLabel({ ...task, title: taskTitle }, false)}</span>
        <span className="graph-node-title" data-user>{title}</span>
        {status === 'done' && <span className="graph-stamp" aria-hidden="true">DONE</span>}
      </Button>
      {outside && <Link className="graph-origin" href={goalHref({ id: task.goal, project: task.project })}>{originLabel}</Link>}
    </div>
  </foreignObject>;
});
