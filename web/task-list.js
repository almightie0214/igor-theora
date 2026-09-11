import { taskIdentity } from './task-graph-model.js';
import { icon } from './lucide.js';

const element = (tag, text, className) => {
  const node = document.createElement(tag);
  if (text !== undefined) node.textContent = text;
  if (className) node.className = className;
  return node;
};
let expansionID = 0;

// Page-session disclosure state is independent of filtering and graph selection.
export function taskListView(graph) {
  const expanded = new Set();

  function row(goal, task) {
    const identity = taskIdentity(goal.Bundle.ID, task.ID);
    const item = element('li', undefined, 'task-row');
    const main = element('div', undefined, 'task-row-main');
    const endpoint = element('label', undefined, 'task-row-check');
    const check = element('input'); check.type = 'checkbox'; check.dataset.endpointCheck = '';
    check.setAttribute('aria-label', `${goal.Bundle.Objective} / ${task.Objective} 종료점`);
    endpoint.append(check);
    const body = element('button', undefined, 'task-row-body');
    body.type = 'button'; body.dataset.taskDetail = '';
    body.setAttribute('aria-label', `${task.Objective} 상세 열기`);
    const title = element('span', undefined, 'task-row-title');
    title.append(element('span', task.Key, 'task-row-key'), element('span', task.Objective, 'task-row-name'));
    const hint = element('span', undefined, 'task-row-hint');
    for (const name of ['selected', 'scopeMark', 'relation']) {
      const label = element('span'); label.dataset[name] = '';
      if (name === 'relation') label.className = 'sr-only';
      hint.append(label);
    }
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
    main.append(endpoint, body, state, deps, toggle);
    item.append(main, panel);
    graph.bindTask(item, goal, task);
    return item;
  }

  function expansion(task) {
    const panel = element('div', undefined, 'task-row-expansion');
    const flow = element('div', undefined, 'task-mini-flow');
    flow.setAttribute('aria-label', 'Task 내부 단계');
    const nodes = task.Graph?.Nodes || [];
    // Show declared nodes and explicit edges; adjacency never invents a dependency.
    nodes.forEach((node, index) => {
      if (index && task.Graph.Edges?.some(edge => edge.From === nodes[index - 1].ID && edge.To === node.ID)) {
        const arrow = element('span', undefined, 'task-mini-arrow'); arrow.innerHTML = icon('chevron-right');
        arrow.setAttribute('aria-hidden', 'true'); flow.append(arrow);
      }
      const step = element('span', node.Key || node.ID, 'task-mini-step');
      step.dataset.taskStep = node.ID;
      const incoming = (task.Graph.Edges || []).filter(edge => edge.To === node.ID);
      step.title = `선행 단계: ${incoming.map(edge => nodes.find(n => n.ID === edge.From)?.Key || edge.From).join(', ') || '없음'}`;
      flow.append(step);
    });
    if (!nodes.length) flow.append(element('span', '등록된 내부 단계 없음'));
    flow.append(element('p', '단계별 실행 상태와 이력은 상세에서 확인할 수 있습니다.', 'task-row-description'));
    const detail = element('button', '상세 보기'); detail.type = 'button'; detail.dataset.taskDetail = '';
    detail.setAttribute('aria-label', `${task.Objective} 상세 보기`);
    panel.append(flow, detail);
    return panel;
  }

  return {
    render(goal, tasks) {
      const table = element('div', undefined, 'task-list-table');
      const columns = element('div', undefined, 'task-list-columns');
      columns.setAttribute('aria-hidden', 'true');
      for (const text of ['', 'Task', '현재 상태', '선행', '']) columns.append(element('span', text));
      const list = element('ul'); list.setAttribute('aria-label', `${goal.Bundle.Objective} Task 목록`);
      list.append(...tasks.map(task => row(goal, task)));
      table.append(columns, list);
      return table;
    },
  };
}
