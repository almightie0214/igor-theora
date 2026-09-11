import { lifecycleLabel } from './task-graph-model.js';
import { readDisplayPreferences, saveDisplayPreferences } from './display-preferences.js';
import { icon } from './lucide.js';
import { mountActivity } from './activity-view.js';
import { TaskController, createAPI, parseDraft } from './tasks-model.js';
import { taskGraphView } from './task-graph.js';
import { taskListView } from './task-list.js';
import { mountScope } from './scope.js';
import { mountProjectSettings } from './project-settings.js';
import { mountAccountSettings } from './account-settings.js';
import { mountRotationSettings } from './rotation-settings.js';
import { mountDevelopmentSession } from './development-session.js';

// Only the list subtree is replaced on refresh. Draft text, focus, filters and
// collapsed Goal identities survive owner snapshot replacement and navigation.
export function mountTasks(shell) {
  const root = shell.slot('tasks');
  root.className = 'task-browser';
  root.innerHTML = `

    <details class="connection-panel"><summary>프로젝트 연결</summary><form data-connect class="task-form" aria-label="로컬 API 연결">
      <p>로컬 서버에서 받은 프로젝트와 세션 정보를 입력하세요.</p>
      <label for="task-project">Project</label><input id="task-project" required autocomplete="off">
      <label for="task-bearer">Session bearer</label><input id="task-bearer" type="password" required autocomplete="off" spellcheck="false">
      <p class="muted">인증 정보는 현재 화면의 메모리에만 보관됩니다.</p><button type="submit" class="primary">연결 / 인증 갱신</button><p data-connect-status role="status"></p>
    </form></details>
    <details class="task-intake"><summary>새 Goal 등록</summary><form data-publish class="task-form">
      <p>승인할 Goal과 Task 구성을 PublishCommand JSON으로 입력하세요.</p>
      <details><summary>입력 형식 안내</summary><p>Project, CommandID, ExpectedCurrentRevision과 완전한 Bundle이 필요합니다. 재전송 시 원본 CommandID와 내용을 유지하세요. 등록은 실행 승인이 아닙니다.</p></details>
      <label for="task-draft">PublishCommand JSON</label><textarea id="task-draft" rows="12" required spellcheck="false" aria-describedby="draft-validation"></textarea>
      <button type="button" data-validate>Draft 검증</button><button type="submit" data-submit disabled class="primary">Flow에 등록</button><p id="draft-validation" role="status"></p>
    </form></details>
    <div class="command-status" role="status" aria-live="polite" hidden><p data-command>등록 command 없음</p><button type="button" data-retry hidden>동일 command 재확인</button></div>
    <div class="boardtools"><h2>${icon("workflow")}Task 흐름</h2><div class="task-search">${icon("search")}<label class="sr-only" for="task-search">Goal / Task 검색</label><input id="task-search" type="search" placeholder="Task 검색"></div>
      <div class="view-toggle" role="group" aria-label="Task 보기"><button type="button" data-mode="list" aria-pressed="false">${icon("list")}목록</button><button type="button" data-mode="graph" aria-pressed="true">${icon("workflow")}그래프</button></div>
      <button type="button" class="iconbutton" data-refresh disabled aria-label="목록 새로고침" title="새로고침">${icon("refresh-cw")}</button>
    </div>
    <div class="goal-filter-row"><label class="sr-only" for="task-goal-filter">표시할 Goal</label><select id="task-goal-filter"><option value="">모든 Goal</option></select><details class="workspace-help"><summary>선택 안내</summary><p>종료점 체크박스로 여러 작업을 추가·해제합니다. Task 본문은 상세를 엽니다. 체크박스는 Space 또는 터치로도 조작할 수 있습니다. 검색과 Goal 필터는 표시만 바꾸며 실행 범위에 영향을 주지 않습니다.</p></details><p data-list-status role="status">목록 조회 전</p></div>
    <div data-goals></div><div class="boardbottom">${icon("git-branch")}Task 간 의존성<span>선택한 종료점과 필요한 선행 작업을 확인하세요.</span></div>`;
  root.querySelector('.boardtools').append(shell.fullscreenControl);
  const find = selector => root.querySelector(selector);
  const collapsed = new Set();
  const listPositions = new Map();
  let model;
  let snapshot;
  let api;
  let mode = readDisplayPreferences().mode;
  for (const control of root.querySelectorAll('[data-mode]')) control.setAttribute('aria-pressed', String(control.dataset.mode === mode));
  let goalFilter = '';
  function filterGoal(id) {
    goalFilter = id;
    find('#task-goal-filter').value = id;
    shell.setOverview(model?.snapshot, id);
    renderList();
  }
  shell.onGoalSelect(filterGoal);
  find('#task-goal-filter').addEventListener('change', event => filterGoal(event.target.value));
  const scope = mountScope(shell, root);
  const settings = mountProjectSettings(shell);
  const accounts = mountAccountSettings(shell);
  const rotation = mountRotationSettings(shell);
  const development = mountDevelopmentSession(shell);
  const activity = mountActivity(shell);
  shell.onViewChange((page, section) => {
    if (!model) return;
    const queries = { roles: settings.refreshRoles, execution: settings.refresh, accounts: accounts.refresh, rotation: rotation.refresh };
    if (page === 'settings') void queries[section]?.();
    if (page === 'agents') void activity.refreshAgents();
  });
  // Page-session state survives graph.replace() and detail remounts. The API
  // closure follows same-Project authentication renewal without changing commands.
  const laneMessages = new Map();
  const graph = taskGraphView(shell, root, goal => api('/api/flow/runtime/query', { Project: model.project, Goal: goal }), next => scope.endpoints(next), (route, body) => api(route, body), laneMessages);
  const taskList = taskListView(graph);
  for (const button of root.querySelectorAll('[data-mode]')) button.addEventListener('click', () => {
    mode = button.dataset.mode;
    saveDisplayPreferences({ mode });
    for (const control of root.querySelectorAll('[data-mode]')) control.setAttribute('aria-pressed', String(control.dataset.mode === mode));
    renderList();
  });
  function renderList() {
    const container = find('[data-goals]');
    if (container.dataset.mode) listPositions.set(container.dataset.mode, container.scrollTop);
    container.dataset.mode = mode;
    const focused = document.activeElement;
    const focusedRow = focused?.closest('.task-row');
    const focusIdentity = focusedRow?.dataset.identity;
    const focusIndex = focusedRow ? [...focusedRow.querySelectorAll('button, input')].indexOf(focused) : -1;
    const scrollTop = listPositions.get(mode) || 0;
    // Native details.toggle is queued; capture current DOM state before a search
    // can replace it, and ignore late events from detached groups.
    for (const group of container.querySelectorAll('.goal-group')) {
      if (group.open) collapsed.delete(group.dataset.goal);
      else collapsed.add(group.dataset.goal);
    }
    graph.beforeRender();
    container.replaceChildren();
    if (!model?.snapshot) return;
    const query = find('#task-search').value.trim().toLocaleLowerCase();
    const matches = item => [item.ID, item.Key, item.Objective].some(value => value.toLocaleLowerCase().includes(query));
    let count = 0;
    for (const goal of model.snapshot.Goals) {
      const b = goal.Bundle;
      if (goalFilter && goalFilter !== b.ID) continue;
      const tasks = matches(b) ? b.Tasks : b.Tasks.filter(matches);
      if (!matches(b) && !tasks.length) continue;
      count++;
      const group = document.createElement('details');
      group.className = mode === 'list' ? 'goal-group goal-list-group' : 'goal-group';
      group.dataset.goal = b.ID;
      group.open = !collapsed.has(b.ID);
      group.addEventListener('toggle', () => {
        if (!group.isConnected) return;
        if (group.open) collapsed.delete(b.ID); else collapsed.add(b.ID);
      });
      const summary = document.createElement('summary');
      const title = document.createElement('span'); title.className = 'goal-title'; title.textContent = b.Objective;
      const meta = document.createElement('span'); meta.className = 'goal-meta'; meta.textContent = mode === 'list' ? `${tasks.length}` : `${b.Key} · ${lifecycleLabel(goal.State)} · ${tasks.length}/${b.Tasks.length} Task · revision ${b.Graph.Revision}`;
      if (mode === 'list') meta.setAttribute('aria-label', `${tasks.length}/${b.Tasks.length} Task`);
      summary.append(title, meta);
      group.append(summary);
      group.append(mode === 'graph' ? graph.graph(goal, tasks) : taskList.render(goal, tasks));
      container.append(group);
    }
    graph.updateSelection();
    graph.afterRender();
    scope.markGraph();
    if (focusIdentity) {
      const row = [...container.querySelectorAll('.task-row')].find(row => row.dataset.identity === focusIdentity);
      row?.querySelectorAll('button, input')[focusIndex]?.focus({ preventScroll: true });
    }
    container.scrollTop = scrollTop;
    if (!count) container.textContent = model.snapshot.Goals.length ? '검색 결과가 없습니다. 필터를 지우면 전체 목록을 볼 수 있습니다.' : '이 Project에 등록된 Goal / Task가 없습니다.';
  }
  function render() {
    if (!model) return;
    shell.setFreshness(model.freshness, model.freshness === 'current' ? '' : 'Flow 목록을 갱신하지 못했거나 조회 중입니다. 이전 목록은 실행 권한이 아닙니다.');
    find('[data-submit]').disabled = model.busy || model.refreshing || model.command.state === 'pending';
    find('#task-draft').readOnly = model.command.state === 'pending';
    find('[data-refresh]').disabled = model.refreshing;
    find('[data-retry]').hidden = !model.command.retryable;
    find('[data-retry]').disabled = model.busy;
    const c = model.command;
    find('.command-status').hidden = c.state === 'idle';
    const labels = { idle: '등록 command 없음', pending: '… pending · 결과 확인 중', accepted: '✓ accepted · Flow 등록 확인', rejected: '! rejected · 등록 거부' };
    find('[data-command]').textContent = `${labels[c.state]}${c.payload ? ` · ${c.payload.CommandID}` : ''}${c.reason ? ` · ${c.reason}` : ''}${c.receipt ? ` · Goal ${c.receipt.GoalID} · revision ${c.receipt.Graph.Revision}` : ''}`;
    find('[data-list-status]').textContent = { disconnected: '목록 조회 전', loading: '목록 조회 중', stale: '이전 목록 · 갱신 필요', error: '목록 조회 실패 · 인증을 확인하고 다시 조회하세요.', current: `Flow owner 목록 · ${model.snapshot?.Goals.length ?? 0} Goal` }[model.freshness];
    if (snapshot !== model.snapshot) {
      snapshot = model.snapshot;
      activity.snapshot(snapshot);
      const picker = find('#task-goal-filter');
      picker.replaceChildren(new Option('모든 Goal', ''));
      for (const goal of snapshot?.Goals || []) picker.append(new Option(goal.Bundle.Objective, goal.Bundle.ID));
      if (goalFilter && ![...picker.options].some(option => option.value === goalFilter)) picker.append(new Option('현재 목록에 없는 Goal', goalFilter));
      picker.value = goalFilter;
      shell.setOverview(snapshot, goalFilter); graph.replace(snapshot); scope.snapshot(snapshot); renderList();
    }
  }
  async function connect(project, bearer) {
    if (model && model.project !== project) {
      find('[data-connect-status]').textContent = '다른 Project는 새 화면에서 연결하세요. 미확인 command의 원본을 먼저 보존하세요.';
      return;
    }
    api = createAPI(bearer);
    if (!model) model = new TaskController(project, (route, body) => api(route, body), render);
    scope.connect(project, (route, body) => api(route, body));
    settings.connect(project, (route, body) => api(route, body));
    accounts.connect(project, (route, body) => api(route, body));
    rotation.connect(project, (route, body) => api(route, body));
    development.connect(project, (route, body) => api(route, body));
    activity.connect(project, (route, body) => api(route, body));
    shell.setProject(project);
    find('[data-connect-status]').textContent = '입력한 session으로 owner를 조회합니다. 권한 판정은 API가 수행합니다.';
    await model.refresh();
    shell.refreshView();
    if (model.freshness === 'current') find('.connection-panel').open = false;
  }
  find('[data-connect]').addEventListener('submit', async event => {
    event.preventDefault();
    const project = find('#task-project').value.trim(), bearer = find('#task-bearer').value;
    if (!project || !bearer) return;
    find('#task-bearer').value = '';
    await connect(project, bearer);
  });
  const validate = () => {
    if (!model) throw new Error('현재 Project를 먼저 연결하세요.');
    return parseDraft(find('#task-draft').value, model.project);
  };
  find('[data-validate]').addEventListener('click', () => {
    try { validate(); find('#draft-validation').textContent = '입력 형식 확인 · 최종 Graph validation과 등록 권한은 Flow에서 판정합니다.'; }
    catch (error) { find('#draft-validation').textContent = `입력 오류: ${error.message}`; }
  });
  find('[data-publish]').addEventListener('submit', async event => {
    event.preventDefault();
    try { validate(); find('#draft-validation').textContent = ''; await model.submit(find('#task-draft').value); }
    catch (error) { find('#draft-validation').textContent = `입력 오류: ${error.message}`; }
  });
  find('[data-retry]').addEventListener('click', () => model.retry());
  find('[data-refresh]').addEventListener('click', () => model.refresh());
  find('#task-search').addEventListener('input', renderList);
  return { connectLocal: project => connect(project, '') };
}
