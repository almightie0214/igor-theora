import { recoveryStore, commandStatus } from './recovery-store.js';
import { lifecycleLabel } from './task-graph-model.js';
import { readDisplayPreferences, saveDisplayPreferences } from './display-preferences.js';
import { icon } from './lucide.js';
import { mountActivity } from './activity-view.js';
import { TaskController, createAPI, parseDraft } from './tasks-model.js';
import { taskGraphView } from './task-graph.js';
import { taskListView } from './task-list.js';
import { mountProjectSettings } from './project-settings.js';
import { mountRoleSettings } from './role-settings.js';
import { mountAccountSettings } from './account-settings.js';
import { mountRotationSettings } from './rotation-settings.js';
import { mountGoalAuthoring } from './goal-authoring.js';
import { mountDevelopmentSession } from './development-session.js';
import { mountScope } from './scope.js';

// Only the list subtree is replaced on refresh. Draft text, focus, filters and
// collapsed Goal identities survive owner snapshot replacement and navigation.
export function mountTasks(shell) {
  const root = shell.slot('tasks');
  root.className = 'task-browser';
  root.innerHTML = `

    <details class="connection-panel"><summary>프로젝트 연결</summary><form data-connect class="task-form" aria-label="로컬 API 연결">
      <p>로컬 서버에서 받은 프로젝트와 세션 정보를 입력하세요.</p>
      <label for="task-project">프로젝트</label><input id="task-project" required autocomplete="off">
      <label for="task-bearer">연결 인증키</label><input id="task-bearer" type="password" required autocomplete="off" spellcheck="false">
      <p class="muted">인증 정보는 현재 화면의 메모리에만 보관됩니다.</p><button type="submit" class="primary">연결 / 인증 갱신</button><p data-connect-status role="status"></p>
      <button type="button" data-switch-project hidden>초안을 보관하고 다른 프로젝트로 이동</button><button type="button" data-technical-import>개발 도구: JSON 가져오기</button>
    </form></details>
    <details class="task-intake"><summary>기술 도구: 작업 가져오기</summary><form data-publish class="task-form">
      <p>승인할 Goal과 Task 구성을 PublishCommand JSON으로 입력하세요.</p>
      <details><summary>입력 형식 안내</summary><p>Project, CommandID, ExpectedCurrentRevision과 완전한 Bundle이 필요합니다. 재전송 시 원본 CommandID와 내용을 유지하세요. 등록은 실행 승인이 아닙니다.</p></details>
      <label for="task-draft">PublishCommand JSON</label><textarea id="task-draft" rows="12" required spellcheck="false" aria-describedby="draft-validation"></textarea>
      <button type="button" data-validate>Draft 검증</button><button type="submit" data-submit disabled class="primary">Flow에 등록</button><p id="draft-validation" role="status"></p>
    </form></details>
    <div class="command-status" role="status" aria-live="polite" hidden><p data-command>등록 command 없음</p><button type="button" data-retry hidden>등록 결과 다시 확인</button></div>
    <div class="boardtools"><h2>${icon("workflow")}작업 흐름</h2><div class="task-search">${icon("search")}<label class="sr-only" for="task-search">목표·작업 검색</label><input id="task-search" type="search" placeholder="작업 검색"></div>
      <div class="view-toggle" role="group" aria-label="작업 보기"><button type="button" data-mode="list" aria-pressed="false">${icon("list")}목록</button><button type="button" data-mode="graph" aria-pressed="true">${icon("workflow")}그래프</button></div>
      <button type="button" class="iconbutton" data-refresh disabled aria-label="목록 새로고침" title="새로고침">${icon("refresh-cw")}</button>
    </div>
    <div class="goal-filter-row"><label class="sr-only" for="task-goal-filter">표시할 목표</label><select id="task-goal-filter"></select><p data-list-status role="status">목록 조회 전</p><div data-slot="scope-goal"></div></div>
    <div data-goals></div>`;
  root.querySelector('.boardtools').append(shell.fullscreenControl);
  const find = selector => root.querySelector(selector);
  find('[data-technical-import]').addEventListener('click', () => {
    find('.connection-panel').open = false;
    find('.task-intake').open = true;
    find('#task-draft').focus();
  });
  const collapsed = new Set();
  const listPositions = new Map();
  let model, recovery;
  const locationStore = recoveryStore('location', 'tab');
  try { find('#task-project').value = locationStore.read()?.project || ''; } catch {}
  let snapshot;
  let listRefreshInFlight = false;
  let api;
  let mode = readDisplayPreferences().mode;
  for (const control of root.querySelectorAll('[data-mode]')) control.setAttribute('aria-pressed', String(control.dataset.mode === mode));
  let goalFilter = '';
  const scope = mountScope(shell);
  function filterGoal(id) {
    const sidebarFocused = document.activeElement?.closest('.goal-nav');
    goalFilter = id;
    find('#task-goal-filter').value = id;
    graph.selectGoal(id);
    scope.selectGoal(id);
    shell.setOverview(model?.snapshot, id);
    renderList();
    if (sidebarFocused) document.querySelector('.goal-nav[aria-pressed="true"]')?.focus({ preventScroll: true });
  }
  shell.onGoalSelect(filterGoal);
  find('#task-goal-filter').addEventListener('change', event => filterGoal(event.target.value));
  const execution = mountDevelopmentSession(shell.slot('execution-actions'), () => model?.refresh());
  const settings = mountProjectSettings(shell);
  const roles = mountRoleSettings(shell.slot('role-settings'));
  const accounts = mountAccountSettings(shell);
  const rotation = mountRotationSettings(shell);
  const activity = mountActivity(shell, refreshWorkspace);
  const authoring = mountGoalAuthoring(root, () => model.refresh());
  let currentPage = 'work';
  shell.onViewChange((page, section) => {
    currentPage = page;
    if (!model) return;
    const queries = { roles: roles.refresh, execution: settings.refresh, accounts: accounts.refresh, rotation: rotation.refresh };
    if (page === 'settings') void queries[section]?.();
    if (page === 'history') void refreshWorkspace();
  });
  // Page-session state survives graph.replace() and detail remounts. The API
  // closure follows same-Project authentication renewal without changing commands.
  const graph = taskGraphView(shell, root, (route, body) => api(route, body), (goal, task) => scope.selectTask(goal, task));
  async function refreshWorkspace() {
    if (!model) return 'disconnected';
    const previous = model.snapshot;
    await Promise.all([model.refresh(), scope.refresh()]);
    if (previous === model.snapshot) await graph.refresh();
    return model.freshness;
  }
  window.addEventListener('theora-owner-change', refreshWorkspace);
  const taskList = taskListView(graph);
  for (const button of root.querySelectorAll('[data-mode]')) button.addEventListener('click', () => {
    mode = button.dataset.mode;
    saveDisplayPreferences({ mode });
    for (const control of root.querySelectorAll('[data-mode]')) control.setAttribute('aria-pressed', String(control.dataset.mode === mode));
    renderList();
  });
  function savePosition() {
    if (!recovery) return;
    try { recovery.write({ goalFilter, search:find('#task-search').value, collapsed:[...collapsed], raw:find('#task-draft').value }); }
    catch { find('[data-connect-status]').textContent = '초안 복구 저장 실패 · 브라우저 저장 공간을 확인하세요.'; }
  }
  function renderList() {
    savePosition();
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
        if (group.open) collapsed.delete(b.ID); else collapsed.add(b.ID); savePosition();
      });
      const summary = document.createElement('summary');
      const title = document.createElement('span'); title.className = 'goal-title'; title.textContent = b.Objective;
      const meta = document.createElement('span'); meta.className = 'goal-meta'; meta.textContent = mode === 'list' ? `${tasks.length}` : `${lifecycleLabel(goal.State)} · 작업 ${tasks.length}/${b.Tasks.length}개`;
      if (mode === 'list') meta.setAttribute('aria-label', `${tasks.length}/${b.Tasks.length} Task`);
      summary.append(title, meta);
      group.append(summary);
      group.append(mode === 'graph' ? graph.graph(goal, tasks) : taskList.render(goal, tasks));
      container.append(group);
    }
    graph.updateSelection();
    graph.afterRender();
    if (focusIdentity) {
      const row = [...container.querySelectorAll('.task-row')].find(row => row.dataset.identity === focusIdentity);
      row?.querySelectorAll('button, input')[focusIndex]?.focus({ preventScroll: true });
    }
    container.scrollTop = scrollTop;
    if (!count) container.textContent = model.snapshot.Goals.length ? '검색 결과가 없습니다. 필터를 지우면 전체 목록을 볼 수 있습니다.' : '등록된 목표와 작업이 없습니다.';
  }
  function render() {
    if (!model) return;
    const refreshFinished = listRefreshInFlight && !model.refreshing;
    listRefreshInFlight = model.refreshing;
    if (refreshFinished && snapshot === model.snapshot && model.freshness !== 'current') void graph.refresh();
    shell.setFreshness(model.freshness, model.freshness === 'current' ? '' : '목록을 불러오는 중이거나 갱신하지 못했습니다. 연결 상태를 확인하고 새로고침하세요.');
    find('[data-submit]').disabled = model.busy || model.refreshing || model.command.state === 'pending';
    find('#task-draft').readOnly = model.command.state === 'pending';
    find('[data-refresh]').disabled = model.refreshing;
    find('[data-retry]').hidden = !model.command.retryable;
    find('[data-retry]').disabled = model.busy;
    const c = model.command;
    find('.command-status').hidden = c.state === 'idle';
    const labels = { idle: '', pending: '등록 결과를 확인하지 못했습니다. 결과 다시 확인을 누르세요.', accepted: '등록했습니다.', rejected: '등록하지 못했습니다. 입력 내용과 권한을 확인하세요.' };
    find('[data-command]').textContent = commandStatus(model);
    find('[data-list-status]').textContent = { disconnected: '목록 조회 전', loading: '목록 조회 중', stale: '이전 목록 · 갱신 필요', error: '목록 조회 실패 · 인증을 확인하고 다시 조회하세요.', current: `목표 ${model.snapshot?.Goals.length ?? 0}개` }[model.freshness];
    scope.snapshot(model.snapshot, model.freshness);
    if (snapshot !== model.snapshot) {
      snapshot = model.snapshot;
      activity.snapshot(snapshot);
      execution.snapshot(snapshot);
      const picker = find('#task-goal-filter');
      picker.replaceChildren();
      for (const goal of snapshot?.Goals || []) picker.append(new Option(goal.Bundle.Objective, goal.Bundle.ID));
      if (![...picker.options].some(option => option.value === goalFilter)) goalFilter = snapshot?.Goals[0]?.Bundle.ID || '';
      picker.value = goalFilter;
      graph.selectGoal(goalFilter);
      scope.selectGoal(goalFilter);
      shell.setOverview(snapshot, goalFilter); graph.replace(snapshot); renderList();
    }
  }
  async function connect(project, bearer) {
    if (model && model.project !== project) {
      savePosition();
      find('[data-connect-status]').textContent = '현재 프로젝트 초안은 보관됩니다. 이동 후 새 프로젝트의 인증 정보를 입력하세요.';
      const switcher = find('[data-switch-project]'); switcher.hidden = false;
      switcher.onclick = () => { try { locationStore.write({ project }); location.reload(); } catch { find('[data-connect-status]').textContent = '프로젝트 이동 정보를 저장하지 못했습니다. 브라우저 저장 공간을 확인하세요.'; } };
      return;
    }
    api = createAPI(bearer);
    if (!model) {
      recovery = recoveryStore('workspace', project);
      try { const saved = recovery.read(); if (saved) { goalFilter = saved.goalFilter || ''; find('#task-search').value = saved.search || ''; find('#task-draft').value = saved.raw || ''; for (const id of saved.collapsed ?? []) collapsed.add(id); } locationStore.write({ project }); } catch { find('[data-connect-status]').textContent = '저장한 초안을 읽지 못했습니다.'; }
      graph.restore(project);
    }
    if (!model) model = new TaskController(project, (route, body) => api(route, body), render);
    scope.connect(project, (route, body) => api(route, body));
    authoring.connect(project, (route, body) => api(route, body));
    settings.connect(project, (route, body) => api(route, body));
    roles.connect(project, (route, body) => api(route, body));
    accounts.connect(project, (route, body) => api(route, body));
    rotation.connect(project, (route, body) => api(route, body));
    activity.connect(project, (route, body) => api(route, body));
    execution.connect(project, (route, body) => api(route, body));
    shell.setProject(project);
    find('[data-connect-status]').textContent = '프로젝트를 연결하는 중입니다.';
    await Promise.all([model.refresh(), scope.refresh()]);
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
  find('#task-draft').addEventListener('input', savePosition);
  find('[data-retry]').addEventListener('click', () => model.retry());
  find('[data-refresh]').addEventListener('click', refreshWorkspace);
  find('#task-search').addEventListener('input', renderList);
  const polling = setInterval(() => {
    if (!root.isConnected) { clearInterval(polling); return; }
    if (model && ['work', 'history'].includes(currentPage) && !document.hidden) void model.refresh(true);
  }, 3000);
  return { connectLocal: project => connect(project, '') };
}
