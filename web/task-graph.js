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

// Shares draft identities between list and Graph. All execution evidence is read
// through the owner API; selection never publishes, previews or approves a scope.
export function taskGraphView(shell, root, queryRuntime, selectionChanged = () => {}, queryEvidence, laneMessages) {
  let disposeDetail = () => {};
  let detailIdentity, detailState;
  const selected = new Set();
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
    if (active) paintRecovery();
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
      else if (['budget_exhausted', 'execution_budget_exhausted', 'execution_policy_required', 'admission_failed', 'preparation_unavailable'].includes(code)) destinations.set('execution', '실행 설정·개발 세션 확인');
      else if (['effect_unknown', 'slot_quarantined', 'quarantine_wait', 'replay_unsafe', 'integration_wait', 'gate_repair_required', 'gate_approval', 'publication_confirmation_required', 'development_input', 'review_triage', 'integration_conflict', 'integration_readiness_required', 'retry_exhausted', 'round_exhausted', 'fatal_failure'].includes(code)) destinations.set('execution', '개발 세션에서 복구 근거 확인');
    }
    for (const [section, label] of destinations) {
      const button = element('button', label); button.type = 'button';
      button.addEventListener('click', () => { shell.navigate('settings'); shell.settings(section); });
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
  const draft = element('p', '초안 종료점: 없음 · 선택은 실행 승인이 아닙니다.');
  draft.dataset.endpoints = '';
  shell.slot('scope').querySelector('[data-endpoint-slot]').append(draft);

  function updateSelection() {
    for (const viewport of viewports) viewport.updateSelection();
    draft.textContent = `초안 종료점 ${selected.size}개: ${[...selected].map(id => JSON.parse(id).join(' / ')).join(', ') || '없음'} · 승인 범위와 별개`;
    for (const button of root.querySelectorAll('[data-task]')) {
      const chosen = selected.has(button.dataset.identity);
      button.setAttribute('aria-pressed', String(chosen));
      button.querySelector('[data-selected]').textContent = chosen ? '✓ 종료점' : '종료점 미선택';
      const goal = snapshot?.Goals.find(g => g.Bundle.ID === button.dataset.goal);
      const r = active && goal && active.goal === goal.Bundle.ID ? relations(goal.Bundle, active.task) : null;
      button.querySelector('[data-relation]').textContent = !r ? '' : button.dataset.task === active.task ? '상세 기준 Task' : r.before.includes(button.dataset.task) ? '← 선행' : r.after.includes(button.dataset.task) ? '→ 후속' : '∥ 의존성상 병렬 가능';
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
    const names = ids => ids.map(id => goal.Bundle.Tasks.find(t => t.ID === id)?.Key || id).join(', ') || '없음';
    container.replaceChildren(element('h3', task.Objective), element('p', `${task.Key} · ${task.ID} · 상태: ${status(goal, task.ID).text}`),
      element('p', `선행: ${names(r.before)}`), element('p', `후속: ${names(r.after)}`), element('p', `의존성상 병렬 가능: ${names(r.parallel)}`),
      element('p', '병렬 관계는 현재 시작 후보가 아닙니다. active scope·capacity·workspace/effect는 Flow admission에서 다시 판정합니다.', 'muted'),
      element('p', 'Source overlap 위험: 미보고 · 같은 source path의 수정 예정은 통합 충돌 위험이며 물리 workspace/계정 대기나 영구 dependency가 아닙니다.'),
      element('h3', 'Task 내부 Execution Graph / NodeRun'),
      element('p', '아래 내부 Node는 Task Graph의 종료점이 아닙니다. 현재 시작 후보·과거 Run 상세는 별도 owner evidence로 확인합니다.', 'muted'));
    container.children[1].dataset.taskStatus = task.ID;
    container.children[1].dataset.goal = goal.Bundle.ID;
    const overview = element('div', undefined, 'task-overview');
    const existing = [...container.children];
    overview.append(...existing.slice(1, 5));
    const explanation = element('details', undefined, 'inspector-explanation');
    explanation.append(element('summary', '의존성과 자원 안내'), ...existing.slice(5, 7));
    const execution = element('details', undefined, 'runtime-details');
    execution.append(element('summary', 'Task 내부 단계와 대기 이유'), ...existing.slice(7));
    container.append(overview, explanation, execution);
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
      const physical = reasons.filter(code => ['capacity_wait', 'resource_wait', 'slot_quarantined'].includes(code));
      evidence.append(element('p', `대기 이유: ${reasons.map(reasonText).join(' ') || '보고된 이유 없음'}`),
        element('p', `물리 resource 대기: ${physical.join(', ') || '이 query에서 미보고'} · capacity / workspace / effect 대기는 source overlap과 다릅니다.`),
        element('p', `통합 대기: ${reasons.includes('integration_wait') ? 'integration_wait' : '이 query에서 미보고'}`),
        element('p', '계정별 호출 대기와 trusted workspace resource의 완전한 가용성은 이 runtime query만으로 확정할 수 없습니다.', 'muted'));
      for (const node of task.Graph.Nodes) {
        const state = runtime.Frontier?.Nodes?.[node.ID];
        const run = runtime.Nodes?.[node.ID];
        evidence.append(element('p', `${node.Key || node.ID} · ${lifecycleLabel(state?.State)} · NodeRun ${run?.LatestRun || '없음'} · ${runStatus({ State: run?.RunState, SlotState: run?.SlotState })} · slot ${run?.SlotState || '미보고'}`));
      }
    } catch {
      if (version === generation) evidence.textContent = '내부 단계·대기 이유 조회 실패 또는 Graph revision 불일치 · 목록을 새로고침하거나 Task를 다시 선택하세요. 대기 없음으로 해석하지 않습니다.';
    }
  }

  function button(goal, task) {
    const node = element('button', undefined, 'task-node');
    node.type = 'button';
    node.dataset.task = task.ID;
    node.dataset.goal = goal.Bundle.ID;
    node.dataset.identity = taskIdentity(goal.Bundle.ID, task.ID);
    node.dataset.state = status(goal, task.ID).state ?? 'unknown';
    const code = element('span', task.Key, 'node-code');
    const stateBadge = element('span', undefined, 'node-state');
    const stateIcon = element('span'); stateIcon.dataset.stateIcon = '';
    stateIcon.innerHTML = icon(stateGlyphs[status(goal, task.ID).state] || 'info');
    const stateText = element('span', status(goal, task.ID).summary);
    stateText.dataset.compactStatus = ''; stateText.title = status(goal, task.ID).text;
    stateText.setAttribute('aria-label', status(goal, task.ID).text);
    stateText.dataset.taskStatus = task.ID; stateText.dataset.goal = goal.Bundle.ID;
    stateBadge.append(stateIcon, stateText);
    node.append(code, element('strong', task.Objective), stateBadge);
    for (const name of ['selected', 'relation']) { const label = element('span'); label.dataset[name] = ''; node.append(label); }
    const choose = event => {
      selectEndpoint(selected, node.dataset.identity, event.shiftKey || event.ctrlKey || event.metaKey);
      active = { goal: goal.Bundle.ID, task: task.ID };
      updateSelection();
      selectionChanged([...selected].map(id => { const [Goal, Task] = JSON.parse(id); return { Goal, Task }; }));
      void detail(goal, task);
      shell.openDetail(node);
    };
    node.addEventListener('click', choose);
    node.addEventListener('keydown', event => {
      if (!['Enter', ' '].includes(event.key)) return;
      event.preventDefault();
      if (!event.repeat) choose(event);
    });
    return node;
  }

  function graph(goal, tasks) {
    const container = element('div');
    const { positions, routes, width, height } = graphLayout(goal.Bundle);
    const svg = svgElement('svg', { width, height, 'aria-label': 'Task dependency Graph' });
    const visible = new Set(tasks.map(t => t.ID));
    for (const { edge, path } of routes) {
      if (!visible.has(edge.From) || !visible.has(edge.To)) continue;
      const line = svgElement('path', { d: path, class: 'task-edge' });
      const title = svgElement('title', {});
      title.textContent = `${edge.From} → ${edge.To} (${edge.Kind})`;
      line.append(title);
      svg.append(line);
    }
    for (const task of tasks) {
      const p = positions.get(task.ID);
      const box = svgElement('foreignObject', { x: p.x, y: p.y, width: 220, height: 160 });
      box.append(button(goal, task)); svg.append(box);
    }
    const edges = element('p', `Task Edge (선행 → 후속): ${(goal.Bundle.Edges || []).map(e => `${e.From} → ${e.To} (${e.Kind})`).join('; ') || '없음'}`, 'muted');
    const identity = taskIdentity(goal.Bundle.Project, goal.Bundle.ID);
    if (!viewportStates.has(identity)) viewportStates.set(identity, { zoom: 1, left: 0, top: 0 });
    const viewport = graphViewport(svg, viewportStates.get(identity), canvas => {
      const nodes = [...canvas.querySelectorAll('[data-task]')];
      return nodes.find(node => selected.has(node.dataset.identity) && node.dataset.goal === active?.goal && node.dataset.task === active?.task)
        || nodes.find(node => selected.has(node.dataset.identity));
    });
    viewports.push(viewport);
    container.append(viewport.root, edges);
    return container;
  }

  return {
    button, graph, updateSelection, status,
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
      if (active) {
        const goal = next.Goals.find(g => g.Bundle.ID === active.goal);
        const task = goal?.Bundle.Tasks.find(t => t.ID === active.task);
        if (task) void detail(goal, task);
        else { generation++; disposeDetail(); shell.slot('detail').replaceChildren(element('p', '선택 Task가 현재 projection에 없습니다. 초안 종료점은 유지되며 새 preview에서 검증해야 합니다.')); }
      }
      updateSelection();
    },
  };
}
