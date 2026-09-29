import { sortTasks, taskIdentity } from './task-graph-model.js';
import { icon } from './lucide.js';

const element = (tag, text, className) => {
  const node = document.createElement(tag);
  if (text !== undefined) node.textContent = text;
  if (className) node.className = className;
  return node;
};
let expansionID = 0;

// Page-session disclosure state is independent of filtering and graph selection.
export function taskListView(graph, mountScope = () => {}) {
  const expanded = new Set();

  function row(goal, task) {
    const identity = taskIdentity(goal.Bundle.ID, task.ID);
    const item = element('li', undefined, 'task-row');
    const main = element('div', undefined, 'task-row-main');
    const body = element('button', undefined, 'task-row-body');
    body.type = 'button'; body.dataset.taskDetail = '';
    body.setAttribute('aria-label', `${task.Objective} 상세 열기`);
    const title = element('span', undefined, 'task-row-title');
    title.append(element('span', task.Key, 'task-row-key'), element('span', task.Objective, 'task-row-name'));
    const hint = element('span', undefined, 'task-row-hint');
    body.append(title, hint);
    const state = element('span', undefined, 'task-row-state');
    const glyph = element('span'); glyph.dataset.stateIcon = '';
    const status = element('span'); status.dataset.taskStatus = '';
    state.append(glyph, status);
    const incoming = (goal.Bundle.Edges || []).filter(edge => edge.To === task.ID);
    const predecessors = incoming.map(edge => goal.Bundle.Tasks.find(t => t.ID === edge.From));
    const deps = element('span', predecessors.map((t, i) => t?.Key || incoming[i].From).join(' · ') || '—', 'task-row-deps');
    deps.setAttribute('aria-label', `선행: ${predecessors.map((t, i) => t?.Objective || incoming[i].From).join(', ') || '없음'}`);
    deps.title = deps.getAttribute('aria-label');
    const toggle = element('button', undefined, 'task-row-toggle'); toggle.type = 'button'; toggle.dataset.taskExpand = '';
    const panel = expansion(task);
    panel.id = `task-expansion-${++expansionID}`;
    hint.id = `${panel.id}-hint`;
    for (const control of [body, panel.querySelector('[data-task-detail]')]) {
      control.setAttribute('aria-describedby', hint.id);
    }
    toggle.setAttribute('aria-controls', panel.id);
    const paintExpansion = () => {
      const open = expanded.has(identity);
      panel.hidden = !open;
      toggle.setAttribute('aria-expanded', String(open));
      toggle.setAttribute('aria-label', `${task.Objective} ${open ? '접기' : '펼치기'}`);
      toggle.innerHTML = icon('chevron-right');
    };
    toggle.addEventListener('click', () => {
      if (expanded.has(identity)) expanded.delete(identity); else expanded.add(identity);
      paintExpansion();
    });
    paintExpansion();
    main.append(body, state, deps, toggle);
    item.append(main, panel);
    graph.bindTask(item, goal, task);
    return item;
  }

  function group(goal, tasks, state) {
    const graphMode = state.mode === 'graph';
    const section = element('details', undefined, 'goal-table-group');
    section.dataset.goal = goal.Bundle.ID;
    section.open = graphMode ? state.graphGoal === goal.Bundle.ID : !state.collapsed.has(goal.Bundle.ID);
    const heading = element('summary', undefined, 'goal-table-row');
    const glyph = element('span', undefined, 'goal-row-glyph'); glyph.innerHTML = icon('chevron-right');
    const key = element('span', goal.DisplayKey || goal.Bundle.Key, 'goal-key');
    key.title = `Goal · ${goal.Bundle.ID}`;
    const title = element('strong', goal.Bundle.Objective, 'goal-title');
    const complete = goal.Bundle.Tasks.filter(task => goal.Tasks?.[task.ID] === 'completed').length;
    const meta = element('span', `전체 ${goal.Bundle.Tasks.length} / 완료 ${complete}`, 'goal-meta');
    meta.dataset.goalSummary = goal.Bundle.ID;
    const running = element('span', '실행 중', 'goal-running'); running.dataset.goalRunning = ''; running.hidden = true;
    const actions = element('span', undefined, 'goal-start-control');
    if (goal.Bundle.Tasks.length) mountScope(actions, { kind: 'goal', goal: goal.Bundle.ID });
    heading.append(glyph, key, title, meta, running, actions);
    section.append(heading);
    if (graphMode) {
      heading.addEventListener('click', event => {
        if (event.target.closest('button, a, input, select, textarea')) return;
        event.preventDefault();
        if (!section.open) state.onGoal(goal.Bundle.ID, true);
      });
      if (section.open) {
        const graphRow = element('div', undefined, 'goal-graph-row');
        graphRow.append(graph.graph(goal, tasks));
        section.append(graphRow);
      }
    } else {
      const list = element('ul', undefined, 'goal-task-rows');
      list.setAttribute('aria-label', `${goal.Bundle.Objective} Task 목록`);
      list.append(...sortTasks(tasks).map(task => row(goal, task)));
      section.addEventListener('toggle', () => {
        if (!section.isConnected) return;
        if (section.open) state.collapsed.delete(goal.Bundle.ID); else state.collapsed.add(goal.Bundle.ID);
        state.onGoal(goal.Bundle.ID, section.open);
      });
      section.append(list);
    }
    return section;
  }

  function expansion(task) {
    const panel = element('div', undefined, 'task-row-expansion');
    const flow = element('div', undefined, 'task-mini-flow');
    const progress = element('div', undefined, 'task-progress-steps');
    progress.dataset.taskProgress = '';
    progress.setAttribute('role', 'list');
    progress.setAttribute('aria-label', '작업 단계별 진행 상태');
    flow.append(progress);
    const detail = element('button', '상세 보기'); detail.type = 'button'; detail.dataset.taskDetail = '';
    detail.setAttribute('aria-label', `${task.Objective} 상세 보기`);
    panel.append(flow, detail);
    return panel;
  }

  return {
    render(groups, state) {
      const table = element('div', undefined, 'task-list-table');
      table.append(...groups.map(({ goal, tasks }) => group(goal, tasks, state)));
      return table;
    },
  };
}
