import { useState } from 'react';
import { FilterPopover } from '../../parts/surfaces';
import type { FilterOption } from '../../parts/surfaces';
import { goalKey, goalLabel } from './model';
import type { BoardTask, Project } from './model';

export type GoalFilterProps = {
  /** Rows after project, search and other column filters, but before this Goal filter. */
  tasks: readonly BoardTask[];
  selected: ReadonlySet<string>;
  onChange: (selected: Set<string>) => void;
  projects?: readonly Project[];
};
const noProjects: readonly Project[] = [];

function goalOptions(tasks: readonly BoardTask[], projects: readonly Project[]) {
  const options = new Map<string, { id: string; label: string; count: number }>();
  for (const task of tasks) {
    const goal = { project: task.project, id: task.goal, seq: task.goal_seq };
    const id = goalKey(goal), existing = options.get(id);
    if (existing) existing.count++;
    else options.set(id, { id, label: goalLabel(goal, projects) + (task.goal_title ? ' | ' + task.goal_title : ''), count: 1 });
  }
  return [...options.values()] as FilterOption[];
}

export function GoalFilter({ tasks, selected, onChange, projects = noProjects }: GoalFilterProps) {
  // Keep labels of selected values even when the source rows disappear, without retaining stale counts.
  const [snapshot, setSnapshot] = useState(() => ({ tasks, projects, options: goalOptions(tasks, projects) }));
  let options = snapshot.options;
  if (snapshot.tasks !== tasks || snapshot.projects !== projects) {
    options = goalOptions(tasks, projects);
    const present = new Set(options.map(option => option.id));
    options = [...options, ...snapshot.options.filter(option => selected.has(option.id) && !present.has(option.id))
      .map(option => ({ ...option, count: 0 }))];
    setSnapshot({ tasks, projects, options });
  }
  const visible = options.filter(option => option.count > 0 || selected.has(option.id));
  return <FilterPopover label="Goal" options={visible} selected={selected} onChange={onChange} />;
}
