import { recoveryStore } from './recovery-store.js';
import { taskIdentity, graphLayout, predecessorTasks, taskStatus, taskExecutionShape, taskProgress } from './task-graph-model.js';
import { graphViewport } from './graph-viewport.js';
import { mountRunDetail } from './run-detail.js';
import { icon } from './lucide.js';

const element = (tag, text, className) => {
  const node = document.createElement(tag);
  if (text !== undefined) node.textContent = text;
  if (className) node.className = className;
  return node;
};
const svgElement = (tag, attributes) => {
  const node = document.createElementNS('http://www.w3.org/2000/svg', tag);
  for (const [key, value] of Object.entries(attributes)) node.setAttribute(key, value);
  return node;
};
const stateGlyphs = { completed: 'circle-check', running: 'activity', succeeded: 'circle-check', active: 'activity', pending: 'clock', failed: 'info', parked: 'pause', skipped: 'circle-minus' };
let canvasIdentity = 0;

// Shares Task identities between list and Graph. Navigation reads owner state;
// opening a Task never publishes, previews or approves execution.
export function taskGraphView(shell, root, queryEvidence, mountScope = () => {}, queryControl = () => ({})) {
  let disposeDetail = () => {};
  shell.onDetailChange?.(visible => disposeDetail.setVisible?.(visible));
  let detailIdentity;
  let expandedGoal;
  let recovery;
  function persist() { try { recovery?.write({ active }); } catch {} }
  const viewportStates = new Map();
  let viewports = [];
  function viewNodes(selector) {
    const nodes = new Set(root.querySelectorAll(selector));
    for (const viewport of viewports) for (const node of viewport.root.querySelectorAll(selector)) nodes.add(node);
    return [...nodes];
  }
  let snapshot, active, statusGeneration = 0;
  const observations = new Map();
	const status = (goal, task) => {
		const observation = observations.get(goal.Bundle.ID);
		return taskStatus(goal, task, observation);
  };
  const requests = new Map();
  const executionShape = (goal, task) => {
    const { owner, freshness } = queryControl({ kind: 'task', goal: goal.Bundle.ID, task });
    return taskExecutionShape(owner, freshness);
  };
  async function observe(route, body, options) {
    if (route !== '/api/execution/query') return queryEvidence(route, body, options);
    const request = (requests.get(body.Goal) || 0) + 1;
    requests.set(body.Goal, request);
    const version = statusGeneration;
    try {
      const projection = await queryEvidence(route, body, options);
      if (version === statusGeneration && requests.get(body.Goal) === request) {
        observations.set(body.Goal, projection);
        paintStatuses();
      }
      return projection;
    } catch (error) {
      if (version === statusGeneration && requests.get(body.Goal) === request) {
        observations.set(body.Goal, { Flow: { Status: 'query_failed', Retryable: true, Stale: true } }); paintStatuses();
      }
      throw error;
    }
  }
  observe.scopeController = target => queryControl(target).controller;
  observe.metadataReady = () => queryEvidence.metadataReady?.() ?? true;
  observe.openRunLogStream = (payload, options) => queryEvidence.openRunLogStream(payload, options);
  function paintStatuses() {
    for (const label of [...viewNodes('[data-task-status]'), ...shell.slot('detail').querySelectorAll('[data-task-status]')]) {
      const goal = snapshot?.Goals.find(g => g.Bundle.ID === label.dataset.goal);
      if (goal) {
        const node = label.closest('[data-task]');
        if (node) { paintTask(node, goal, label.dataset.taskStatus); continue; }
        const value = status(goal, label.dataset.taskStatus);
        label.textContent = label.dataset.compactStatus !== undefined ? value.summary : value.text;
        label.title = value.text;
        label.setAttribute('aria-label', value.text);
      }
    }
    for (const row of viewNodes('.task-row')) paintProgress(row);
    paintGoalSummaries();
    paintEdges();
    if (active) paintRecovery();
  }
  function paintGoalSummaries() {
    for (const meta of viewNodes('[data-goal-summary]')) {
      const goal = snapshot?.Goals.find(item => item.Bundle.ID === meta.dataset.goalSummary);
      if (!goal) continue;
      const values = goal.Bundle.Tasks.map(task => executionShape(goal, task.ID));
		const complete = goal.Bundle.Tasks.filter(task => goal.Tasks?.[task.ID] === 'completed').length;
      meta.textContent = `전체 ${values.length} / 완료 ${complete}`;
      const running = meta.parentElement.querySelector('[data-goal-running]');
		running.hidden = !values.some(value => value.state === 'running');
    }
  }
  function paintTask(node, goal, task) {
    const value = executionShape(goal, task);
    node.dataset.state = value.state;
    node.dataset.executionSelected = String(value.selected);
		node.querySelector('[data-state-icon]').innerHTML = value.state === 'registered' ? '' : icon(stateGlyphs[value.state] || 'info');
		const label = node.querySelector('[data-task-status]');
    label.textContent = value.summary;
    label.title = value.text;
		label.setAttribute('aria-label', value.text);
		const badge = node.querySelector('.task-row-state, .node-state');
		if (badge) badge.hidden = value.state === 'registered';
    const selected = node.querySelector('[data-execution-range]');
    selected.hidden = !value.selected;
		selected.textContent = value.selected ? '현재 실행 범위에 포함' : '';
    if (node.classList.contains('task-row')) node.querySelector('.task-row-state').title = value.text;
  }
  function paintProgress(row) {
    const goal = snapshot?.Goals.find(g => g.Bundle.ID === row.dataset.goal);
    const observation = observations.get(row.dataset.goal);
    let runtime = observation?.Flow?.Status === 'ok' ? observation.Flow.Data?.Runtime : undefined;
    const progress = row.querySelector('[data-task-progress]');
    if (!progress || !goal) return;
    if (!runtime) {
      const { owner, freshness } = queryControl({ kind: 'task', goal: goal.Bundle.ID, task: row.dataset.task });
      if (freshness === 'current' && owner?.Current?.WorkUnit) {
        runtime = { Snapshot: { Bundle: goal.Bundle }, Frontier: { Units: {
          [owner.Current.WorkUnit]: { Task: row.dataset.task, State: owner.Current.State },
        } } };
      }
    }
    progress.replaceChildren();
    for (const value of taskProgress(goal, row.dataset.task, runtime)) {
      const step = element('span', undefined, 'task-progress-value');
      step.innerHTML = icon(stateGlyphs[value.state] || 'info');
      step.append(document.createTextNode(value.stage));
      step.dataset.state = value.state;
      step.title = value.text;
      step.setAttribute('aria-label', value.text);
      step.setAttribute('role', 'listitem');
      if (value.state === 'running') step.setAttribute('aria-current', 'step');
      progress.append(step);
    }
    if (!progress.childElementCount) progress.textContent = '등록된 단계 없음';
  }
  async function refreshStatuses() {
    ++statusGeneration;
    observations.clear();
    paintStatuses();
    // Current controls already contain the small owner snapshot. Full execution
    // history is loaded only when the user opens an explicit detail view.
  }
  function paintRecovery() {
    const container = shell.slot('detail').querySelector('[data-recovery]');
    const goal = snapshot?.Goals.find(g => g.Bundle.ID === active?.goal);
    if (!container || !goal) return;
    container.replaceChildren();
    const value = status(goal, active.task);
		const labels = { accounts: '계정 인증·사용량 확인', roles: '모델·컨텍스트 설정 확인', run: '실행 상세에서 복구 확인' };
		const destinations = new Map(value.surfaces.filter(section => labels[section]).map(section => [section, labels[section]]));
    for (const [section, label] of destinations) {
      const button = element('button', label); button.type = 'button';
      button.addEventListener('click', () => {
        if (section === 'run') { shell.slot('detail').querySelector('[data-refresh-runs]')?.focus(); return; }
        shell.navigate('settings'); shell.settings(section);
      });
      container.append(button);
    }
		if (value.surfaces.includes('scope')) container.append(element('p', '실행 조건을 다시 확인하세요.'));
  }

  function updateSelection() {
    const activeGoal = snapshot?.Goals.find(item => item.Bundle.ID === active?.goal);
    const predecessors = activeGoal ? predecessorTasks(activeGoal.Bundle, active?.task) : new Set();
    for (const button of viewNodes('[data-task]')) {
      const current = button.dataset.goal === active?.goal && button.dataset.task === active?.task;
      const predecessor = button.dataset.goal === active?.goal && predecessors.has(button.dataset.task);
      button.dataset.selectedTask = String(current);
      button.dataset.taskPredecessor = String(predecessor);
      const control = button.querySelector('[data-task-detail]');
      if (current) control.setAttribute('aria-current', 'true'); else control.removeAttribute('aria-current');
    }
    paintEdges();
  }

  function paintEdges() {
    for (const canvas of viewNodes('[data-task-canvas]')) {
      const goal = snapshot?.Goals.find(g => g.Bundle.ID === canvas.dataset.goal);
      if (!goal) continue;
      for (const line of canvas.querySelectorAll('.task-edge')) {
		line.dataset.completed = String(executionShape(goal, line.dataset.from).state === 'completed' && executionShape(goal, line.dataset.to).state === 'completed');
        line.dataset.selectedPath = String(executionShape(goal, line.dataset.from).selected && executionShape(goal, line.dataset.to).selected);
      }
    }
  }

  function detail(goal, task) {
    disposeDetail();
    const identity = taskIdentity(goal.Bundle.ID, task.ID);
    detailIdentity = identity;
    const container = shell.slot('detail');
    const heading = element('h3', undefined, 'task-detail-title');
    heading.id = 'selected-task-heading'; heading.tabIndex = -1;
    heading.append(element('span', task.Key, 'task-detail-key'), element('span', task.Objective));
    container.replaceChildren(heading);
		const { owner } = queryControl({ kind: 'task', goal: goal.Bundle.ID, task: task.ID });
		if (owner?.Current?.LastCompletedWork) {
			container.append(element('p', `최근 완료한 작업: ${owner.Current.LastCompletedWork}`));
		}
    if (queryEvidence) disposeDetail = mountRunDetail(container, goal, task, observe, section => { shell.navigate('settings'); shell.settings(section); }, shell.detailVisible?.() ?? true);
    else container.append(element('p', task.Description || '등록된 설계서가 없습니다.'));
    paintRecovery();
  }
  function button(goal, task) {
    const node = element('div', undefined, 'task-node');
    const body = element('button', undefined, 'task-body');
    body.type = 'button'; body.dataset.taskDetail = '';
    body.setAttribute('aria-label', `${task.Objective} 상세 열기`);
    const stateBadge = element('span', undefined, 'node-state');
    const stateIcon = element('span'); stateIcon.dataset.stateIcon = '';
    const stateText = element('span'); stateText.dataset.taskStatus = '';
    stateBadge.append(stateIcon, stateText);
    body.append(element('strong', task.Objective), stateBadge);
    node.append(body);
    bindTask(node, goal, task);
    return node;
  }

  // Both presentations bind to one draft/detail owner, without sharing DOM.
  function bindTask(node, goal, task) {
    node.dataset.task = task.ID;
    node.dataset.goal = goal.Bundle.ID;
    node.dataset.identity = taskIdentity(goal.Bundle.ID, task.ID);
    const actions = element('div', undefined, 'task-start-control');
    mountScope(actions, { kind: 'task', goal: goal.Bundle.ID, task: task.ID });
    const row = node.querySelector('.task-row-main');
    if (row) row.append(actions); else node.append(actions);
    (row || node).addEventListener('click', event => {
      if (!event.target.closest('button, a, input, select, textarea')) node.querySelector('[data-task-detail]').click();
    });
    const range = element('span', undefined, 'sr-only');
    range.dataset.executionRange = '';
		range.textContent = '현재 실행 범위에 포함';
    (node.querySelector('.task-row-hint') || node.querySelector('.task-body')).append(range);
    const stateText = node.querySelector('[data-task-status]');
    stateText.dataset.taskStatus = task.ID;
    stateText.dataset.goal = goal.Bundle.ID;
    stateText.dataset.compactStatus = '';
    paintTask(node, goal, task.ID);
    paintProgress(node);
    for (const body of node.querySelectorAll('[data-task-detail]')) {
      body.addEventListener('keydown', event => {
        if (!['Enter', ' '].includes(event.key)) return;
        event.preventDefault();
        if (!event.repeat) body.click();
      });
      body.addEventListener('click', () => {
        active = { goal: goal.Bundle.ID, task: task.ID }; persist();
        updateSelection();
        void detail(goal, task);
        shell.openDetail(body);
      });
    }
  }

  function graph(goal, tasks) {
    const container = element('div');
    const cards = new Map(tasks.map(task => {
      const card = button(goal, task); card.classList.add('graph-card');
      const incoming = (goal.Bundle.Edges || []).filter(e => e.To === task.ID);
      const names = incoming.map(e => goal.Bundle.Tasks.find(t => t.ID === e.From)?.Objective || e.From);
      card.append(element('span', names.length ? `선행 작업: ${names.join(', ')}. 완료 후 진행합니다.` : '선행 작업 없음.', 'sr-only'));
      return [task.ID, card];
    }));
    const measure = element('div', undefined, 'graph-measure');
    measure.setAttribute('aria-hidden', 'true');
    measure.append(...cards.values()); root.append(measure);
    const heights = new Map([...cards].map(([id, card]) => [id, Math.ceil(card.getBoundingClientRect().height)]));
    measure.remove();
    const { positions, routes, width, height } = graphLayout(goal.Bundle, heights);
    const svg = svgElement('svg', { width, height, 'aria-label': '작업 의존성 그래프' });
    svg.dataset.taskCanvas = ''; svg.dataset.goal = goal.Bundle.ID;
    const complete = tasks.length === goal.Bundle.Tasks.length;
    if (complete) { svg.dataset.layoutWidth = width; svg.dataset.layoutHeight = height; }
    const markerID = `task-arrow-${++canvasIdentity}`;
    const defs = svgElement('defs', {});
    const marker = svgElement('marker', { id: markerID, markerWidth: 6, markerHeight: 6, refX: 5, refY: 3, orient: 'auto' });
    marker.append(svgElement('path', { d: 'M 0 0 L 6 3 L 0 6 Z', fill: 'context-stroke' }));
    defs.append(marker); svg.append(defs);
    const visible = new Set(tasks.map(t => t.ID));
    for (const { edge, path } of routes) {
      if (!visible.has(edge.From) || !visible.has(edge.To)) continue;
      const line = svgElement('path', { d: path, class: 'task-edge', 'marker-end': `url(#${markerID})`, 'aria-hidden': 'true' });
      line.dataset.from = edge.From; line.dataset.to = edge.To;
      svg.append(line);
    }
    for (const task of tasks) {
      const p = positions.get(task.ID);
      const box = svgElement('foreignObject', { x: p.x, y: p.y, width: p.width, height: p.height });
      box.append(cards.get(task.ID)); svg.append(box);
    }
    const identity = taskIdentity(goal.Bundle.Project, goal.Bundle.ID);
    if (!viewportStates.has(identity)) viewportStates.set(identity, { zoom: 1, left: 0, top: 0 });
    const viewport = graphViewport(svg, viewportStates.get(identity), (viewportRoot, button) => shell.expandGraph(viewportRoot, button));
    viewport.root.dataset.goal = goal.Bundle.ID;
    // Text wraps with the actual browser font. Re-route when owner status or
    // scope labels change card height, preserving the user's viewport state.
    const resize = new ResizeObserver(() => {
      if (![...cards.values()].some(card => card.getBoundingClientRect().width)) return;
      const measured = new Map([...cards].map(([id, card]) => [id, card.offsetHeight]));
      const layout = graphLayout(goal.Bundle, measured);
      if (complete) { svg.dataset.layoutWidth = layout.width; svg.dataset.layoutHeight = layout.height; }
      for (const box of svg.querySelectorAll('foreignObject')) {
        const p = layout.positions.get(box.firstElementChild.dataset.task);
        for (const key of ['x', 'y', 'width', 'height']) box.setAttribute(key, p[key]);
      }
      const paths = [...svg.querySelectorAll('.task-edge')];
      for (const route of layout.routes) {
        const line = paths.find(p => p.dataset.from === route.edge.From && p.dataset.to === route.edge.To);
        if (line) line.setAttribute('d', route.path);
      }
      viewport.remeasure();
    });
    for (const card of cards.values()) resize.observe(card, { box: 'border-box' });
    viewports.push({ ...viewport, dispose() { resize.disconnect(); viewport.dispose(); } });
    container.append(viewport.root);
    return container;
  }

  return {
    button, graph, bindTask, updateSelection, status, paintStatuses,
    subscriptionChanged() { disposeDetail.subscriptionChanged?.(); },
    refreshDetail() { disposeDetail.refresh?.(); },
    refresh() { return refreshStatuses(snapshot); },
    restore(project) {
      recovery = recoveryStore('graph-selection',project);
      try { active = recovery.read()?.active; } catch {}
      updateSelection();
    },
    beforeRender() {
      expandedGoal = shell.expandedGraph();
      for (const viewport of viewports) viewport.dispose();
      viewports = [];
    },
    afterRender() {
      for (const viewport of viewports) viewport.restore();
      if (!expandedGoal) return;
      const viewport = viewports.find(item => item.root.dataset.goal === expandedGoal);
      if (viewport) shell.replaceGraph(viewport.root, viewport.root.querySelector('[data-graph-expand]'));
      else shell.closeGraph(false);
      expandedGoal = undefined;
    },
    replace(next) {
      const previousGoal = snapshot?.Goals.find(g => g.Bundle.ID === active?.goal);
      const previousTask = previousGoal?.Bundle.Tasks.find(t => t.ID === active?.task);
      snapshot = next;
      void refreshStatuses(next);
      if (active && next) {
        const goal = next.Goals.find(g => g.Bundle.ID === active.goal);
        const task = goal?.Bundle.Tasks.find(t => t.ID === active.task);
        const sameDetail = task && previousTask && JSON.stringify([previousGoal.Bundle.Graph, previousTask]) === JSON.stringify([goal.Bundle.Graph, task]);
        if (task) {
          if (!sameDetail || detailIdentity !== taskIdentity(goal.Bundle.ID, task.ID)) void detail(goal, task);
          else disposeDetail.invalidate?.();
          shell.restoreDetail?.();
        }
        else { disposeDetail(); shell.slot('detail').replaceChildren(element('p', '선택 Task가 현재 projection에 없습니다.')); }
      }
      updateSelection();
    },
  };
}
