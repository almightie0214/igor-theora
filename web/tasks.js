import { recoveryStore, commandStatus } from './recovery-store.js';
import { readDisplayPreferences, saveDisplayPreferences } from './display-preferences.js';
import { icon } from './lucide.js';
import { mountActivity } from './activity-view.js';
import { TaskController, createAPI, parseDraft } from './tasks-model.js';
import { taskGraphView } from './task-graph.js';
import { taskListView } from './task-list.js';
import { taskExecutionShape } from './task-graph-model.js';
import { mountRoleSettings } from './role-settings.js';
import { mountAccountSettings } from './account-settings.js';
import { mountAccountSummary } from './account-summary.js';
import { mountRotationSettings } from './rotation-settings.js';
import { mountGoalAuthoring } from './goal-authoring.js';
import { mountDevelopmentSession } from './development-session.js';
import { mountScope } from './scope.js';
import { mountProjectConnections } from './project-connections.js';

// Only the list subtree is replaced on refresh. Draft text, focus, filters and
// collapsed Goal identities survive owner snapshot replacement and navigation.
export function mountTasks(shell) {
  const root = shell.slot('tasks');
  root.className = 'task-browser';
  root.innerHTML = `

    <details class="connection-panel" hidden><summary>고급 서버 연결</summary><form data-connect class="task-form" aria-label="로컬 API 연결">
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
    <div class="boardtools"><div class="task-search">${icon("search")}<label class="sr-only" for="task-search">목표·작업 검색</label><input id="task-search" type="search" placeholder="작업 검색"></div>
      <div class="view-toggle" role="group" aria-label="작업 보기"><button type="button" data-mode="list" aria-pressed="false">${icon("list")}목록</button><button type="button" data-mode="graph" aria-pressed="true">${icon("workflow")}그래프</button></div><span class="sr-only" data-list-status role="status">목록 조회 전</span>
    </div>
    <div class="task-list-columns" data-table-header aria-hidden="true"><span data-table-count>Goal 0 / Tasks 0</span><span>현재 상태</span><span>선행</span><span>실행</span><span></span></div>
    <div data-goals></div>`;
  const find = selector => root.querySelector(selector);
  find('[data-technical-import]').addEventListener('click', () => {
    find('.connection-panel').open = false;
    find('.task-intake').open = true;
    find('#task-draft').focus();
  });
  const collapsed = new Set();
  const listPositions = new Map();
  let model, recovery, graphGoal = '';
  const locationStore = recoveryStore('location', 'tab');
  try { find('#task-project').value = locationStore.read()?.project || ''; } catch {}
  let snapshot;
  let listRefreshInFlight = false;
  let api;
  let mode = readDisplayPreferences().mode;
  for (const control of root.querySelectorAll('[data-mode]')) control.setAttribute('aria-pressed', String(control.dataset.mode === mode));
  const allScopes = ['flow','crew','studio','accounts','rotation','session'];
  const pendingScopes = new Set();
  let refreshTimer, workspaceRefresh, refreshQueued = false, disposed = false, pageSuspended = false;
  let snapshotRetryTimer, snapshotRetryAttempt = 0, snapshotRetryReaders = [];
  let subscription, reconnectTimer, subscriptionReady = false, subscriptionGeneration = 0, authRequired = false, settingsRefreshPending = false;
  const scope = mountScope(shell, () => { graph.paintStatuses(); renderOverview(); });
  const execution = mountDevelopmentSession(shell.slot('execution-actions'));
  const roles = mountRoleSettings(shell.slot('role-settings'), settingsSettled);
  const accountSummary = mountAccountSummary(shell);
  const accounts = mountAccountSettings(shell, settingsSettled);
  const rotation = mountRotationSettings(shell, settingsSettled);
  const activity = mountActivity(shell, () => refreshWorkspace(false));
  const authoring = mountGoalAuthoring(root, requestRefresh);
  authoring.opener.className = 'primary';
  authoring.opener.innerHTML = `${icon('plus')}새 목표 등록`;
  find('.boardtools').prepend(authoring.opener);
  let currentPage = 'work', currentSection;
  shell.onViewChange((page, section) => {
    currentPage = page; currentSection = section;
    requestRefresh();
  });
  // Page-session state survives graph.replace() and detail remounts. The API
  // closure follows same-Project authentication renewal without changing commands.
  async function callOwner(route, body, { isCurrent = () => true } = {}) {
    const read = route.endsWith('/query') || ['/api/crew/current', '/api/studio/role/accounts'].includes(route);
    if (!read) return api(route, body); // Commands and receipt recovery are never replayed here.
    if (!canObserve() || !subscriptionReady) throw Error('project_subscription_not_ready');
    const generation = subscriptionGeneration;
    const current = () => generation === subscriptionGeneration && canObserve() && subscriptionReady && isCurrent();
    try {
      const result = await api(route, body);
      if (!current()) throw Error('project_subscription_changed');
      if (route !== '/api/run/logs/query' && Object.values(result || {}).some(part => part?.Status === 'query_failed' && part.Retryable === true)) retrySnapshot(current);
      return result;
    } catch (error) {
      if (route !== '/api/run/logs/query' && current() && (error.transientReadFailure || error.status >= 500 && error.status < 600)) retrySnapshot(current);
      throw error;
    }
  }
  function clearSnapshotRetry() {
    clearTimeout(snapshotRetryTimer); snapshotRetryTimer = undefined;
    snapshotRetryAttempt = 0; snapshotRetryReaders = [];
  }
  // Return failures to controllers immediately; retry through their existing queue.
  function retrySnapshot(current) {
    if (snapshotRetryAttempt >= 3 && !snapshotRetryTimer) return;
    snapshotRetryReaders.push(current);
    if (snapshotRetryTimer) return;
    snapshotRetryTimer = setTimeout(() => {
      snapshotRetryTimer = undefined;
      const needed = snapshotRetryReaders.some(reader => reader()); snapshotRetryReaders = [];
      if (needed) requestRefresh(true);
    }, 1000 * 2 ** snapshotRetryAttempt++);
  }
  const observe = callOwner;
  observe.metadataReady = () => subscriptionReady;
  observe.openRunLogStream = (payload, options) => api.openRunLogStream(payload, options);
  const graph = taskGraphView(shell, root, observe, (host, target) => scope.mount(host, target), target => scope.observation(target));
  function renderOverview() {
    const states = snapshot?.Goals.flatMap(goal => goal.Bundle.Tasks.map(task => {
      const { owner, freshness } = scope.observation({ kind: 'task', goal: goal.Bundle.ID, task: task.ID });
      return taskExecutionShape(owner, freshness).state;
    }));
    shell.setOverview(snapshot, states);
  }
  function canObserve() {
    return !disposed && !pageSuspended && root.isConnected && model && !document.hidden;
  }
  function stopSubscription() {
    subscriptionGeneration++; subscriptionReady = false; clearSnapshotRetry();
    clearTimeout(reconnectTimer); reconnectTimer = undefined;
    subscription?.abort(); subscription = undefined;
    clearTimeout(refreshTimer); refreshTimer = undefined; refreshQueued = false; pendingScopes.clear();
    graph.subscriptionChanged();
  }
  function startSubscription() {
    if (!canObserve() || subscription || authRequired) return;
    const generation = ++subscriptionGeneration, controller = new AbortController();
    subscription = controller;
    void api.openProjectChanges(model.project, { signal: controller.signal, onEvent(type, scopes) {
      if (generation !== subscriptionGeneration || !canObserve()) return;
      if (type === 'ready') { subscriptionReady = true; graph.subscriptionChanged(); requestRefresh(); }
      if (type === 'changed') requestRefresh(false, scopes);
      if (type === 'server_closing') { subscriptionReady = false; clearSnapshotRetry(); graph.subscriptionChanged(); }
    } }).then(state => {
      if (generation !== subscriptionGeneration) return;
      stopSubscription();
      if (state === 'auth_required') {
        authRequired = true; shell.setFreshness('error', '프로젝트 연결에서 인증을 갱신하세요.');
        return;
      }
      if (canObserve()) reconnectTimer = setTimeout(() => { reconnectTimer = undefined; startSubscription(); }, 1000);
    });
  }
  function settingsSettled() {
    if (!settingsRefreshPending) return;
    settingsRefreshPending = false; requestRefresh();
  }
  async function refreshWorkspace(refreshHistory = true, scopes = allScopes) {
    const dirty = scope => scopes.includes(scope);
    if (!canObserve() || !subscriptionReady) return model?.freshness || 'disconnected';
    if (workspaceRefresh) { scopes.forEach(scope => pendingScopes.add(scope)); refreshQueued = true; return workspaceRefresh; }
    workspaceRefresh = (async () => {
      let summaryRefresh;
      if (['work', 'history'].includes(currentPage)) {
        const previous = model.snapshot;
        await Promise.all([
          dirty('flow') && model.refresh(!model.refreshing),
          ['flow','studio'].some(dirty) && scope.refresh(true),
          dirty('session') && execution.refresh(),
        ]);
        // replace() already invalidates or remounts the selected detail.
        if (previous === model.snapshot && ['flow','studio','crew'].some(dirty)) graph.refreshDetail();
        if (currentPage === 'history' && refreshHistory && ['flow','studio','crew'].some(dirty)) await activity.refresh(model.freshness);
      } else if (currentPage === 'settings' && (dirty(currentSection) || currentSection === 'roles' && (dirty('crew') || dirty('accounts')) || currentSection === 'rotation' && dirty('studio'))) {
        const settings = { roles, accounts, rotation }[currentSection];
        if (settings?.busy()) settingsRefreshPending = true;
        else {
          settingsRefreshPending = false;
          if (currentSection === 'accounts' && dirty('accounts')) {
            // Both visible consumers use this refresh's read; nothing is cached.
            const snapshot = callOwner('/api/studio/accounts/query', { Project: model.project });
            summaryRefresh = accountSummary.refresh(false, snapshot);
            await accounts.refresh(snapshot);
          } else await settings?.refresh();
        }
      }
      if (dirty('accounts')) await (summaryRefresh || accountSummary.refresh());
      return model.freshness;
    })();
    try { return await workspaceRefresh; }
    finally {
      workspaceRefresh = undefined;
      if (refreshQueued) { refreshQueued = false; requestRefresh(true, []); }
    }
  }
  function requestRefresh(retry = false, scopes = allScopes) {
    if (!canObserve() || !subscriptionReady) return;
    scopes.forEach(scope => pendingScopes.add(scope));
    if (retry !== true) {
      if (scopes.length === allScopes.length) clearSnapshotRetry();
      else snapshotRetryAttempt = 0; // Replenish the budget without canceling another projection’s pending recovery.
    }
    if (workspaceRefresh) { refreshQueued = true; return; }
    if (refreshQueued) return;
    refreshQueued = true;
    refreshTimer = setTimeout(() => {
      refreshTimer = undefined; refreshQueued = false;
      const scopes = [...pendingScopes]; pendingScopes.clear();
      void refreshWorkspace(true, scopes);
    }, 0);
  }
  function visibilityChanged() {
    if (canObserve()) { startSubscription(); requestRefresh(); }
    else stopSubscription();
  }
  window.addEventListener('theora-owner-change', requestRefresh);
  window.addEventListener('focus', requestRefresh);
  document.addEventListener('visibilitychange', visibilityChanged);
  function pageHidden(event) {
    pageSuspended = true;
    visibilityChanged();
    if (event.persisted) return;
    disposed = true;
    window.removeEventListener('theora-owner-change', requestRefresh);
    window.removeEventListener('focus', requestRefresh);
    document.removeEventListener('visibilitychange', visibilityChanged);
    window.removeEventListener('pagehide', pageHidden);
    window.removeEventListener('pageshow', pageShown);
  }
  function pageShown(event) {
    if (!event.persisted) return;
    pageSuspended = false;
    visibilityChanged();
  }
  window.addEventListener('pagehide', pageHidden);
  window.addEventListener('pageshow', pageShown);
  const taskList = taskListView(graph, (host, target) => scope.mount(host, target));
  for (const button of root.querySelectorAll('[data-mode]')) button.addEventListener('click', () => {
    mode = button.dataset.mode;
    saveDisplayPreferences({ mode });
    for (const control of root.querySelectorAll('[data-mode]')) control.setAttribute('aria-pressed', String(control.dataset.mode === mode));
    renderList();
  });
  function savePosition() {
    if (!recovery) return;
    try { recovery.write({ search:find('#task-search').value, collapsed:[...collapsed], graphGoal, raw:find('#task-draft').value }); }
    catch { find('[data-connect-status]').textContent = '초안 복구 저장 실패 · 브라우저 저장 공간을 확인하세요.'; }
  }
  function renderList() {
    const container = find('[data-goals]');
    const renderedMode = container.dataset.mode;
    if (container.dataset.mode) listPositions.set(container.dataset.mode, container.scrollTop);
    container.dataset.mode = mode;
    const focused = document.activeElement;
    const focusedRow = focused?.closest('.task-row');
    const focusedTask = focused?.closest('[data-task]');
    const focusedScopeAction = focused?.getAttributeNames().find(name => name.startsWith('data-scope-'));
    const focusedGoal = focused?.closest('[data-goal]')?.dataset.goal;
    const focusIdentity = focusedRow?.dataset.identity;
    const focusIndex = focusedRow ? [...focusedRow.querySelectorAll('button, input')].indexOf(focused) : -1;
    const scrollTop = listPositions.get(mode) || 0;
    // Native details.toggle is queued; capture current DOM state before a search
    // can replace it, and ignore late events from detached groups.
    for (const group of renderedMode === 'list' ? container.querySelectorAll('.goal-table-group') : []) {
      if (group.open) collapsed.delete(group.dataset.goal);
      else collapsed.add(group.dataset.goal);
    }
    savePosition();
    graph.beforeRender();
    container.replaceChildren();
    if (!model?.snapshot) return;
    const query = find('#task-search').value.trim().toLocaleLowerCase();
    const matches = item => [item.ID, item.Key, item.Objective, item.DisplayKey || ''].some(value => value.toLocaleLowerCase().includes(query));
    const groups = [];
    for (const goal of model.snapshot.Goals) {
      const b = goal.Bundle;
      const tasks = (matches(b) || matches({ ...b, DisplayKey: goal.DisplayKey })) ? b.Tasks : b.Tasks.filter(matches);
      if (!matches(b) && !tasks.length) continue;
      groups.push({ goal, tasks });
    }
    if (mode === 'graph' && !groups.some(({ goal }) => goal.Bundle.ID === graphGoal)) graphGoal = groups[0]?.goal.Bundle.ID || '';
    if (groups.length) container.append(taskList.render(groups, {
      mode, collapsed, graphGoal,
      onGoal(goal, open) {
        if (mode === 'graph' && open && graphGoal !== goal) { graphGoal = goal; savePosition(); renderList(); }
        else savePosition();
      },
    }));
    scope.render();
    graph.updateSelection();
    graph.afterRender();
    if (focusIdentity) {
      const row = [...container.querySelectorAll('.task-row')].find(row => row.dataset.identity === focusIdentity);
      row?.querySelectorAll('button, input')[focusIndex]?.focus({ preventScroll: true });
    }
    else if (focusedTask && focusedScopeAction) {
      const selector = `[data-goal="${CSS.escape(focusedTask.dataset.goal)}"][data-task="${CSS.escape(focusedTask.dataset.task)}"] [${focusedScopeAction}]`;
      container.querySelector(selector)?.focus({ preventScroll: true });
    }
    else if (focusedGoal) container.querySelector(`[data-goal="${CSS.escape(focusedGoal)}"] > summary`)?.focus({ preventScroll: true });
    container.scrollTop = scrollTop;
    if (!groups.length) container.textContent = model.snapshot.Goals.length ? '검색 결과가 없습니다. 필터를 지우면 전체 목록을 볼 수 있습니다.' : '등록된 목표와 작업이 없습니다.';
  }
  function render() {
    if (!model) return;
    const refreshFinished = listRefreshInFlight && !model.refreshing;
    listRefreshInFlight = model.refreshing;
    if (refreshFinished && snapshot === model.snapshot && model.freshness !== 'current') void graph.refresh();
    shell.setFreshness(model.freshness, model.freshness === 'current' ? '' : '목록을 불러오는 중이거나 갱신하지 못했습니다. 연결 상태를 확인하고 새로고침하세요.');
    find('[data-submit]').disabled = model.busy || model.refreshing || model.command.state === 'pending';
    find('#task-draft').readOnly = model.command.state === 'pending';
    find('[data-retry]').hidden = !model.command.retryable;
    find('[data-retry]').disabled = model.busy;
    const c = model.command;
    find('.command-status').hidden = c.state === 'idle';
    const labels = { idle: '', pending: '등록 결과를 확인하지 못했습니다. 결과 다시 확인을 누르세요.', accepted: '등록했습니다.', rejected: '등록하지 못했습니다. 입력 내용과 권한을 확인하세요.' };
    find('[data-command]').textContent = commandStatus(model);
    find('[data-list-status]').textContent = { disconnected: '목록 조회 전', loading: '목록 조회 중', stale: '이전 목록 · 갱신 필요', error: '목록 조회 실패 · 인증을 확인하고 다시 조회하세요.', current: `목표 ${model.snapshot?.Goals.length ?? 0}개` }[model.freshness];
    find('[data-table-count]').textContent = `Goal ${model.snapshot?.Goals.length ?? 0} / Tasks ${model.snapshot?.Goals.reduce((sum, goal) => sum + goal.Bundle.Tasks.length, 0) ?? 0}`;
    scope.snapshot(model.snapshot, model.freshness);
    if (snapshot !== model.snapshot) {
      snapshot = model.snapshot;
      activity.snapshot(snapshot);
      renderOverview(); graph.replace(snapshot); renderList();
    }
  }
  let connectionBearer = '';
  async function connect(project, bearer) {
    if (model && model.project !== project) {
      savePosition();
      find('[data-connect-status]').textContent = '현재 프로젝트 초안은 보관됩니다. 이동 후 새 프로젝트의 인증 정보를 입력하세요.';
      const switcher = find('[data-switch-project]'); switcher.hidden = false;
      switcher.onclick = () => { try { locationStore.write({ project }); location.reload(); } catch { find('[data-connect-status]').textContent = '프로젝트 이동 정보를 저장하지 못했습니다. 브라우저 저장 공간을 확인하세요.'; } };
      return;
    }
    stopSubscription(); authRequired = false;
    api = createAPI(bearer);
    connectionBearer = bearer;
    projects.setAPI(api);
    if (!model) {
      recovery = recoveryStore('workspace', project);
      try { const saved = recovery.read(); if (saved) { find('#task-search').value = saved.search || ''; find('#task-draft').value = saved.raw || ''; graphGoal = saved.graphGoal || ''; for (const id of saved.collapsed ?? []) collapsed.add(id); } locationStore.write({ project }); } catch { find('[data-connect-status]').textContent = '저장한 초안을 읽지 못했습니다.'; }
      graph.restore(project);
    }
    if (!model) model = new TaskController(project, callOwner, render);
    scope.connect(project, callOwner);
    authoring.connect(project, callOwner);
    accountSummary.connect(project, callOwner);
    roles.connect(project, callOwner);
    accounts.connect(project, callOwner);
    rotation.connect(project, callOwner);
    activity.connect(project, callOwner);
    execution.connect(project, callOwner);
    shell.setProject(project);
    find('[data-connect-status]').textContent = '프로젝트를 연결하는 중입니다.';
    shell.refreshView();
    startSubscription();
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
    try { validate(); find('#draft-validation').textContent = ''; await model.submit(find('#task-draft').value); requestRefresh(); }
    catch (error) { find('#draft-validation').textContent = `입력 오류: ${error.message}`; }
  });
  find('#task-draft').addEventListener('input', savePosition);
  find('[data-retry]').addEventListener('click', async () => { await model.retry(); requestRefresh(); });
  find('#task-search').addEventListener('input', renderList);
  const projects = mountProjectConnections(shell.slot('project-connections'), shell, async record => {
    if (model && model.project !== record.Project) {
      savePosition(); locationStore.write({project:record.Project}); location.reload(); return;
    }
    await connect(record.Project, connectionBearer); shell.setProject(record.Name);
  });
  projects.setAPI(createAPI(''));
  return { connectLocal: project => projects.bootstrap(project, locationStore.read()?.project) };
}
