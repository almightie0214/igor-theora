import { TaskController, createAPI, parseDraft } from './tasks-model.js';
import { taskGraphView } from './task-graph.js';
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
    <form data-connect class="task-form" aria-label="로컬 API 연결">
      <h3>현재 Project 연결</h3>
      <p class="muted">신뢰하는 local host에서 받은 Project와 session bearer를 입력하세요. 이 화면의 메모리에만 보관하며 URL이나 storage에 저장하지 않습니다.</p>
      <label for="task-project">Project identity</label><input id="task-project" required autocomplete="off">
      <label for="task-bearer">Session bearer</label><input id="task-bearer" type="password" required autocomplete="off" spellcheck="false">
      <button type="submit">연결 / 인증 갱신</button>
      <p data-connect-status role="status"></p>
    </form>
    <details class="task-intake"><summary>Goal / Task draft 등록</summary>
      <form data-publish class="task-form">
        <p>정리된 Flow PublishCommand JSON을 붙여넣으세요. Project, CommandID, ExpectedCurrentRevision과 완전한 Bundle(Goal·Task·execution Graph·completion nodes·dependencies)이 필요합니다.</p>
        <p class="muted">최초 등록은 ExpectedCurrentRevision 0, Graph revision 1입니다. 교체는 현재 revision과 다음 revision을 명시합니다. 재접속·재전송에는 원본 CommandID와 내용을 유지하세요. 등록은 실행 승인이 아닙니다.</p>
        <label for="task-draft">PublishCommand JSON</label><textarea id="task-draft" rows="12" required spellcheck="false" aria-describedby="draft-validation"></textarea>
        <button type="button" data-validate>Draft 검증</button><button type="submit" data-submit disabled>Flow에 등록</button>
        <p id="draft-validation" role="status"></p>
      </form>
    </details>
    <div class="command-status" role="status" aria-live="polite"><p data-command>등록 command 없음</p><button type="button" data-retry hidden>동일 command 재확인</button></div>
    <div class="task-toolbar"><div><label for="task-search">Goal / Task 검색</label><input id="task-search" type="search" placeholder="이름, stable key 또는 ID"></div><button type="button" data-refresh disabled>목록 새로고침</button></div>
    <p class="muted">검색·접기는 표시만 바꾸며 승인된 실행 범위에 영향을 주지 않습니다.</p>
    <div class="task-toolbar" role="group" aria-label="Task 보기"><button type="button" data-mode="list" aria-pressed="true">목록</button><button type="button" data-mode="graph" aria-pressed="false">Task Graph</button></div>
    <p class="muted">클릭 또는 Enter/Space: 종료점 선택 + 상세. Shift/Ctrl/Command 조합: 추가·해제. 선행/후속은 상세 기준 Task의 관계이며 열은 실행 배리어가 아닙니다.</p>
    <p data-list-status role="status">목록 조회 전</p><div data-goals></div>`;
  const find = selector => root.querySelector(selector);
  const collapsed = new Set();
  let model;
  let snapshot;
  let api;
  let mode = 'list';
  const scope = mountScope(shell, root);
  const settings = mountProjectSettings(shell);
  const accounts = mountAccountSettings(shell);
  const rotation = mountRotationSettings(shell);
  const development = mountDevelopmentSession(shell);
  // Page-session state survives graph.replace() and detail remounts. The API
  // closure follows same-Project authentication renewal without changing commands.
  const laneMessages = new Map();
  const graph = taskGraphView(shell, root, goal => api('/api/flow/runtime/query', { Project: model.project, Goal: goal }), next => scope.endpoints(next), (route, body) => api(route, body), laneMessages);
  for (const button of root.querySelectorAll('[data-mode]')) button.addEventListener('click', () => {
    mode = button.dataset.mode;
    for (const control of root.querySelectorAll('[data-mode]')) control.setAttribute('aria-pressed', String(control.dataset.mode === mode));
    renderList();
  });
  function renderList() {
    const container = find('[data-goals]');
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
      const tasks = matches(b) ? b.Tasks : b.Tasks.filter(matches);
      if (!matches(b) && !tasks.length) continue;
      count++;
      const group = document.createElement('details');
      group.className = 'goal-group';
      group.dataset.goal = b.ID;
      group.open = !collapsed.has(b.ID);
      group.addEventListener('toggle', () => {
        if (!group.isConnected) return;
        if (group.open) collapsed.delete(b.ID); else collapsed.add(b.ID);
      });
      const summary = document.createElement('summary');
      summary.textContent = `${b.Objective} · ${b.Key} · ${goal.State} · ${tasks.length}/${b.Tasks.length} Task · revision ${b.Graph.Revision}`;
      group.append(summary);
      const list = document.createElement('ul');
      for (const task of mode === 'list' ? tasks : []) {
        const row = document.createElement('li');
        const meta = document.createElement('p');
        meta.className = 'muted';
        meta.textContent = `${task.Key} · ${task.ID} · 상태: ${goal.Tasks[task.ID] ?? '조회 불가'} · priority ${task.Priority ?? 0}`;
        row.append(graph.button(goal, task), meta);
        list.append(row);
      }
      group.append(mode === 'graph' ? graph.graph(goal, tasks) : list);
      container.append(group);
    }
    graph.updateSelection();
    graph.afterRender();
    scope.markGraph();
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
    const labels = { idle: '등록 command 없음', pending: '… pending · 결과 확인 중', accepted: '✓ accepted · Flow 등록 확인', rejected: '! rejected · 등록 거부' };
    find('[data-command]').textContent = `${labels[c.state]}${c.payload ? ` · ${c.payload.CommandID}` : ''}${c.reason ? ` · ${c.reason}` : ''}${c.receipt ? ` · Goal ${c.receipt.GoalID} · revision ${c.receipt.Graph.Revision}` : ''}`;
    find('[data-list-status]').textContent = { disconnected: '목록 조회 전', loading: '목록 조회 중', stale: '이전 목록 · 갱신 필요', error: '목록 조회 실패 · 인증을 확인하고 다시 조회하세요.', current: `Flow owner 목록 · ${model.snapshot?.Goals.length ?? 0} Goal` }[model.freshness];
    if (snapshot !== model.snapshot) { snapshot = model.snapshot; graph.replace(snapshot); scope.snapshot(snapshot); renderList(); }
  }
  find('[data-connect]').addEventListener('submit', async event => {
    event.preventDefault();
    const project = find('#task-project').value.trim();
    if (!project || !find('#task-bearer').value) return;
    if (model && model.project !== project) {
      find('[data-connect-status]').textContent = '다른 Project는 새 화면에서 연결하세요. 미확인 command의 원본을 먼저 보존하세요.';
      return;
    }
    api = createAPI(find('#task-bearer').value);
    find('#task-bearer').value = '';
    if (!model) model = new TaskController(project, (route, body) => api(route, body), render);
    scope.connect(project, (route, body) => api(route, body));
    settings.connect(project, (route, body) => api(route, body));
    accounts.connect(project, (route, body) => api(route, body));
    rotation.connect(project, (route, body) => api(route, body));
    development.connect(project, (route, body) => api(route, body));
    shell.setProject(project);
    find('[data-connect-status]').textContent = '입력한 session으로 owner를 조회합니다. 권한 판정은 API가 수행합니다.';
    await model.refresh();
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
}
