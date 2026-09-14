import { recoveryStore } from './recovery-store.js';
import { stageLabel, nodeStage } from './task-graph-model.js';
import { taskIdentity, selectEndpoint, relations, graphLayout, runtimeReasons, taskStatus, reasonText, lifecycleLabel, runStatus } from './task-graph-model.js';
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
const stateGlyphs = { succeeded: 'circle-check', active: 'activity', pending: 'clock', failed: 'info', parked: 'pause', skipped: 'circle-minus' };
let canvasIdentity = 0;

// Shares draft identities between list and Graph. All execution evidence is read
// through the owner API; selection never publishes, previews or approves a scope.
export function taskGraphView(shell, root, queryRuntime, selectionChanged = () => {}, queryEvidence, laneMessages) {
  let disposeDetail = () => {};
  let detailIdentity, detailState;
  const selected = new Set();
  let recovery;
  function persist() { try { recovery?.write({ selected:[...selected], active }); } catch {} }
  const viewportStates = new Map();
  let viewports = [];
  let snapshot, active, generation = 0, statusGeneration = 0;
  const observations = new Map();
  const status = (goal, task) => {
    const observation = observations.get(goal.Bundle.ID);
    return taskStatus(goal, task, observation?.Flow?.Status === 'ok' ? observation.Flow.Data : undefined, observation?.Studio);
  };
  const requests = new Map();
  async function observe(route, body) {
    if (route !== '/api/execution/query') return queryEvidence(route, body);
    const request = (requests.get(body.Goal) || 0) + 1;
    requests.set(body.Goal, request);
    const version = statusGeneration;
    try {
      const projection = await queryEvidence(route, body);
      if (version === statusGeneration && requests.get(body.Goal) === request) {
        observations.set(body.Goal, projection);
        paintStatuses();
      }
      return projection;
    } catch (error) {
      if (version === statusGeneration && requests.get(body.Goal) === request) {
        observations.delete(body.Goal); paintStatuses();
      }
      throw error;
    }
  }
  function paintStatuses() {
    for (const label of [...root.querySelectorAll('[data-task-status]'), ...shell.slot('detail').querySelectorAll('[data-task-status]')]) {
      const goal = snapshot?.Goals.find(g => g.Bundle.ID === label.dataset.goal);
      if (goal) {
        const value = status(goal, label.dataset.taskStatus);
        label.textContent = label.dataset.compactStatus !== undefined ? value.summary : value.text;
        label.title = value.text;
        label.setAttribute('aria-label', value.text);
        const node = label.closest('[data-task]');
        if (node) {
          node.dataset.state = value.state || 'unknown';
          node.querySelector('[data-state-icon]').innerHTML = icon(stateGlyphs[value.state] || 'info');
        }
      }
    }
    for (const row of root.querySelectorAll('.task-row')) paintSteps(row);
    paintEdges();
    if (active) paintRecovery();
  }
  function paintSteps(row) {
    const goal = snapshot?.Goals.find(g => g.Bundle.ID === row.dataset.goal);
    const observation = observations.get(row.dataset.goal);
    const runtime = observation?.Flow?.Status === 'ok' ? observation.Flow.Data?.Runtime : undefined;
    const bundle = runtime?.Snapshot?.Bundle;
    const current = goal && bundle?.Project === goal.Bundle.Project && bundle?.ID === goal.Bundle.ID && bundle?.Graph?.ID === goal.Bundle.Graph.ID && bundle?.Graph?.Revision === goal.Bundle.Graph.Revision;
    for (const step of row.querySelectorAll('[data-task-step]')) {
      const state = current ? runtime.Frontier?.Nodes?.[step.dataset.taskStep]?.State : undefined;
      step.dataset.state = state || 'unknown';
      step.setAttribute('aria-label', `${step.textContent}: ${lifecycleLabel(state)}. ${step.title}`);
    }
  }
  async function refreshStatuses(next) {
    ++statusGeneration;
    observations.clear();
    if (!queryEvidence || !next) return;
    await Promise.all(next.Goals.map(async goal => {
      try {
        await observe('/api/execution/query', { Project: next.Project, Goal: goal.Bundle.ID, Limit: 100 });
      } catch { /* Keep reason availability unknown, never imply no wait. */ }
    }));
  }
  function paintRecovery() {
    const container = shell.slot('detail').querySelector('[data-recovery]');
    const goal = snapshot?.Goals.find(g => g.Bundle.ID === active?.goal);
    if (!container || !goal) return;
    container.replaceChildren();
    const value = status(goal, active.task);
    const destinations = new Map();
    for (const code of value.codes) {
      if (code === 'authentication_failed' || code === 'rate_limited' || code.startsWith('account_') || code === 'credential_refresh_unknown') destinations.set('accounts', '계정 인증·사용량 확인');
      else if (code.startsWith('context_') || code === 'invalid_request') destinations.set('roles', '모델·컨텍스트 설정 확인');
      else if (['budget_exhausted', 'execution_budget_exhausted', 'execution_policy_required', 'admission_failed', 'preparation_unavailable'].includes(code)) destinations.set('execution', '실행·예산 설정 확인');
      else if (['effect_unknown', 'slot_quarantined', 'quarantine_wait', 'replay_unsafe', 'integration_wait', 'gate_repair_required', 'gate_approval', 'publication_confirmation_required', 'development_input', 'review_triage', 'integration_conflict', 'integration_readiness_required', 'retry_exhausted', 'round_exhausted', 'fatal_failure'].includes(code)) destinations.set('run', '실행 상세에서 복구 확인');
    }
    for (const [section, label] of destinations) {
      const button = element('button', label); button.type = 'button';
      button.addEventListener('click', () => {
        if (section === 'run') { shell.slot('detail').querySelector('[data-refresh-runs]')?.focus(); return; }
        shell.navigate('settings'); shell.settings(section);
      });
      container.append(button);
    }
    if (value.codes.some(code => ['execution_paused', 'execution_scope_required', 'execution_scope_excluded'].includes(code))) {
      const button = element('button', '승인 범위·일시정지 제어 확인'); button.type = 'button';
      button.addEventListener('click', () => {
        const scope = shell.slot('scope');
        for (const details of scope.querySelectorAll('details')) details.open = true;
        scope.scrollIntoView({ block: 'nearest' }); scope.querySelector('button:not(:disabled)')?.focus();
      });
      container.append(button);
    }
  }
  const draft = element('div', '실행할 마지막 작업을 선택하세요.');
  draft.dataset.endpoints = '';
  draft.tabIndex = -1; draft.setAttribute('role', 'group'); draft.setAttribute('aria-label', '초안 종료점 선택');
  shell.slot('scope').querySelector('[data-endpoint-slot]').append(draft);

  function selectionEdited() {
    persist();
    updateSelection();
    selectionChanged([...selected].map(id => { const [Goal, Task] = JSON.parse(id); return { Goal, Task }; }));
  }

  function updateSelection() {
    const paths = draftPaths();
    for (const viewport of viewports) viewport.updateSelection();
    const visible = new Set([...root.querySelectorAll('[data-task]')].map(node => node.dataset.identity));
    const hidden = [...selected].filter(id => !visible.has(id)).length;
    draft.replaceChildren(element('p', `선택한 종료점 ${selected.size}개${hidden ? ` · 필터에 가려진 선택 ${hidden}개` : ''}`));
    const clear = element('button', '전체 선택 해제'); clear.type = 'button'; clear.dataset.clearEndpoints = '';
    clear.disabled = !selected.size;
    clear.addEventListener('click', () => { selected.clear(); selectionEdited(); (selected.size ? draft.querySelector('[data-clear-endpoints]') : draft).focus(); });
    draft.append(clear);
    for (const id of selected) {
      const [goalID, taskID] = JSON.parse(id);
      const goal = snapshot?.Goals.find(g => g.Bundle.ID === goalID);
      const task = goal?.Bundle.Tasks.find(t => t.ID === taskID);
      const remove = element('button', `${task?.Objective || '목록에 없는 작업'}${visible.has(id) ? '' : ' · 필터에 가려짐'} · 해제`);
      remove.type = 'button'; remove.dataset.removeEndpoint = id;
      remove.addEventListener('click', () => { selected.delete(id); selectionEdited(); (selected.size ? draft.querySelector('[data-clear-endpoints]') : draft).focus(); });
      draft.append(remove);
    }
    for (const button of root.querySelectorAll('[data-task]')) {
      const chosen = selected.has(button.dataset.identity);
      const predecessor = !chosen && paths.get(button.dataset.goal)?.has(button.dataset.task);
      button.dataset.draftPredecessor = String(Boolean(predecessor));
      button.dataset.endpointSelected = String(chosen);
      button.querySelector('[data-endpoint-check]').checked = chosen;
      button.querySelector('[data-selected]').textContent = button.classList.contains('task-row') ? (chosen ? '선택한 종료점' : '') : chosen ? '✓ 종료점' : '종료점 미선택';
      if (predecessor) button.querySelector('[data-selected]').textContent = '종료점의 선행';
      if (button.classList.contains('graph-card')) button.querySelector('[data-selected]').classList.toggle('sr-only', !predecessor);
      const goal = snapshot?.Goals.find(g => g.Bundle.ID === button.dataset.goal);
      const r = active && goal && active.goal === goal.Bundle.ID ? relations(goal.Bundle, active.task) : null;
      button.querySelector('[data-relation]').textContent = !r ? '' : button.dataset.task === active.task ? '상세 기준 Task' : r.before.includes(button.dataset.task) ? '← 선행' : r.after.includes(button.dataset.task) ? '→ 후속' : '∥ 의존성상 병렬 가능';
      button.dataset.relation = !r ? '' : button.dataset.task === active.task ? 'current' : r.before.includes(button.dataset.task) ? 'before' : r.after.includes(button.dataset.task) ? 'after' : 'parallel';
    }
    paintEdges();
  }

  // Dependency hints for the draft, never Flow scope/admission evidence.
  function draftPaths() {
    const paths = new Map();
    for (const goal of snapshot?.Goals || []) {
      const included = new Set();
      for (const task of goal.Bundle.Tasks) {
        if (!selected.has(taskIdentity(goal.Bundle.ID, task.ID))) continue;
        included.add(task.ID);
        for (const id of relations(goal.Bundle, task.ID).before) included.add(id);
      }
      paths.set(goal.Bundle.ID, included);
    }
    return paths;
  }

  function paintEdges() {
    const paths = draftPaths();
    for (const canvas of root.querySelectorAll('[data-task-canvas]')) {
      const goal = snapshot?.Goals.find(g => g.Bundle.ID === canvas.dataset.goal);
      if (!goal) continue;
      for (const line of canvas.querySelectorAll('.task-edge')) {
        line.dataset.completed = String(status(goal, line.dataset.from).state === 'succeeded' && status(goal, line.dataset.to).state === 'succeeded');
        line.dataset.related = String(paths.get(goal.Bundle.ID).has(line.dataset.from) && paths.get(goal.Bundle.ID).has(line.dataset.to));
      }
    }
  }

  async function detail(goal, task) {
    const version = ++generation;
    const previous = disposeDetail();
    const identity = taskIdentity(goal.Bundle.ID, task.ID);
    detailState = identity === detailIdentity ? previous : undefined;
    detailIdentity = identity;
    const container = shell.slot('detail');
    const r = relations(goal.Bundle, task.ID);
    const names = ids => ids.map(id => goal.Bundle.Tasks.find(t => t.ID === id)?.Objective || id).join(', ') || '없음';
    container.replaceChildren(element('h3', task.Objective), element('p', `상태: ${status(goal, task.ID).text}`),
      element('p', `선행: ${names(r.before)}`), element('p', `후속: ${names(r.after)}`), element('p', `의존성상 병렬 가능: ${names(r.parallel)}`),
      element('h3', '작업 단계'));
    container.children[1].dataset.taskStatus = task.ID;
    container.children[1].dataset.goal = goal.Bundle.ID;
    const overview = element('div', undefined, 'task-overview');
    const existing = [...container.children];
    overview.append(...existing.slice(1, 5));
    const execution = element('details', undefined, 'runtime-details');
    execution.append(element('summary', '작업 단계와 대기 이유'), ...existing.slice(5));
    container.append(overview, execution);
    const evidence = element('div', 'Flow 내부 단계·대기 이유 조회 중');
    evidence.setAttribute('role', 'status');
    execution.append(evidence);
    const recovery = element('div'); recovery.dataset.recovery = '';
    container.append(recovery); paintRecovery();
    if (queryEvidence) disposeDetail = mountRunDetail(container, goal, task, observe, detailState, laneMessages);
    try {
      const runtime = await queryRuntime(goal.Bundle.ID);
      if (version !== generation) return;
      const b = runtime?.Snapshot?.Bundle;
      if (b?.Project !== snapshot.Project || b?.ID !== goal.Bundle.ID || b?.Graph.ID !== goal.Bundle.Graph.ID || b?.Graph.Revision !== goal.Bundle.Graph.Revision) throw new Error('stale');
      evidence.replaceChildren();
      const reasons = runtimeReasons(runtime, task.ID);
      if (reasons.length) evidence.append(element('p', reasons.map(reasonText).join(' ')));
      for (const node of task.Graph.Nodes) {
        const state = runtime.Frontier?.Nodes?.[node.ID];
        const run = runtime.Nodes?.[node.ID];
        evidence.append(element('p', `${stageLabel(nodeStage(task.Graph, node))} · ${lifecycleLabel(state?.State)} · ${runStatus({ State: run?.RunState, SlotState: run?.SlotState })}`));
      }
    } catch {
      if (version === generation) evidence.textContent = '작업 단계와 대기 이유를 불러오지 못했습니다. 목록을 새로고침하고 작업을 다시 선택하세요.';
    }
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
    for (const name of ['selected', 'relation']) { const label = element('span'); label.dataset[name] = ''; node.append(label); }
    const label = element('label', undefined, 'endpoint-check');
    const check = element('input'); check.type = 'checkbox'; check.dataset.endpointCheck = '';
    check.setAttribute('aria-label', `${goal.Bundle.Objective} / ${task.Objective} 종료점`);
    label.append(check, document.createTextNode('종료점')); node.append(label);
    bindTask(node, goal, task);
    return node;
  }

  // Both presentations bind to one draft/detail owner, without sharing DOM.
  function bindTask(node, goal, task) {
    node.dataset.task = task.ID;
    node.dataset.goal = goal.Bundle.ID;
    node.dataset.identity = taskIdentity(goal.Bundle.ID, task.ID);
    const value = status(goal, task.ID);
    node.dataset.state = value.state || 'unknown';
    node.querySelector('[data-state-icon]').innerHTML = icon(stateGlyphs[value.state] || 'info');
    const stateText = node.querySelector('[data-task-status]');
    stateText.dataset.taskStatus = task.ID;
    stateText.dataset.goal = goal.Bundle.ID;
    stateText.dataset.compactStatus = '';
    stateText.textContent = value.summary;
    stateText.title = value.text;
    stateText.setAttribute('aria-label', value.text);
    paintSteps(node);
    node.querySelector('[data-endpoint-check]').addEventListener('change', () => {
      selectEndpoint(selected, node.dataset.identity); selectionEdited();
    });
    for (const body of node.querySelectorAll('[data-task-detail]')) {
      body.addEventListener('keydown', event => {
        if (!['Enter', ' '].includes(event.key)) return;
        event.preventDefault();
        if (!event.repeat) body.click();
      });
      body.addEventListener('click', () => {
        for (const viewport of viewports) viewport.capturePosition();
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
      card.querySelector('[data-selected]').classList.add('sr-only');
      card.querySelector('[data-relation]').classList.add('sr-only');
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
    const viewport = graphViewport(svg, viewportStates.get(identity), canvas => {
      const nodes = [...canvas.querySelectorAll('[data-task]')];
      return nodes.find(node => selected.has(node.dataset.identity) && node.dataset.goal === active?.goal && node.dataset.task === active?.task)
        || nodes.find(node => selected.has(node.dataset.identity));
    });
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
    const legend = element('p', '✓ 선택 종료점 · 옅은 강조와 연결선: 함께 실행할 선행 경로 · 점선 외곽: 의존성상 병렬 가능', 'graph-legend');
    container.append(viewport.root, legend);
    return container;
  }

  return {
    button, graph, bindTask, updateSelection, status,
    restore(project) {
      recovery = recoveryStore('graph-selection',project);
      try { const saved = recovery.read(); if (saved) { for (const id of saved.selected ?? []) selected.add(id); active = saved.active; } } catch {}
      selectionEdited();
    },
    beforeRender() {
      for (const viewport of viewports) viewport.dispose();
      viewports = [];
    },
    afterRender() { for (const viewport of viewports) viewport.restore(); },
    replace(next) {
      snapshot = next;
      void refreshStatuses(next);
      // Keep draft endpoints even when hidden or removed; never silently approve
      // a different scope. A later preview validates their exact owner identities.
      if (active && next) {
        const goal = next.Goals.find(g => g.Bundle.ID === active.goal);
        const task = goal?.Bundle.Tasks.find(t => t.ID === active.task);
        if (task) { void detail(goal, task); shell.restoreDetail?.(); }
        else { generation++; disposeDetail(); shell.slot('detail').replaceChildren(element('p', '선택 Task가 현재 projection에 없습니다. 초안 종료점은 유지되며 새 preview에서 검증해야 합니다.')); }
      }
      updateSelection();
    },
  };
}
