import { AuthoringCase } from './authoring-case-model.js';
import { mountAuthoringEvidence } from './authoring-evidence.js';

export function mountGoalAuthoring(root, refreshed) {
  const panel = document.createElement('section');
  panel.className = 'goal-authoring';
  panel.innerHTML = `<button type="button" data-open-authoring class="primary">새 목표 등록</button>
    <dialog data-authoring-body hidden aria-labelledby="authoring-heading"><h2 id="authoring-heading" tabindex="-1">목표와 작업 만들기</h2>
    <p>목표를 적고 필요한 작업을 추가하세요. 등록 후 실행할 범위를 따로 승인합니다.</p>
    <form data-goal-authoring novalidate><fieldset data-draft-fields><legend class="sr-only">목표와 작업 입력</legend>
      <label for="goal-title">목표 제목</label><input id="goal-title" data-field="Title" maxlength="200" required>
      <p data-error="Title" class="field-error" id="error-Title"></p>
      <label for="goal-description">목표 설명 (선택)</label><textarea id="goal-description" data-field="Description" rows="3" maxlength="20000"></textarea>
      <p data-error="Description" class="field-error" id="error-Description"></p>
      <label for="goal-template">작업 방식</label><select id="goal-template" data-field="Template"></select>
      <p data-template-description class="muted"></p><p data-error="Template" class="field-error" id="error-Template"></p>
      <div data-authoring-tasks data-field="Tasks" tabindex="-1" aria-describedby="error-Tasks"></div><p data-error="Tasks" class="field-error" id="error-Tasks"></p>
      <button type="button" data-add-task>작업 추가</button>
    </fieldset><div class="authoring-actions"><button type="submit" data-preview-goal>등록 전 구성 확인</button>
    <button type="button" data-reload-templates>작업 방식 다시 불러오기</button></div></form>
    <section data-authoring-review hidden aria-label="등록 전 구성 확인"><h3 tabindex="-1">등록할 구성</h3><div data-review-content></div>
      <p>등록해도 작업이 시작되지 않습니다.</p><button type="button" data-edit-goal>입력 수정</button>
      <button type="button" data-publish-goal class="primary">목표와 작업 등록</button></section>
    <p data-authoring-status role="status" aria-live="polite"></p>
    <button type="button" data-reconcile-goal hidden>같은 등록 결과 확인</button>
    <button type="button" data-new-goal hidden>다른 목표 만들기</button>
    <button type="button" data-close-authoring>취소 · 초안 보관</button></dialog>`;
  root.prepend(panel);
  const find = s => panel.querySelector(s);
  const opener = find('[data-open-authoring]');
  let model;
  const renderEvidence = mountAuthoringEvidence(panel, () => model);
  let displayedDraft;
  const status = find('[data-authoring-status]');
  function textElement(tag, value) { const el = document.createElement(tag); el.textContent = value; return el; }
  function clearErrors() {
    for (const el of panel.querySelectorAll('[data-error]')) el.textContent = '';
    for (const el of panel.querySelectorAll('[aria-invalid]')) el.removeAttribute('aria-invalid');
  }
  function renderDependencies() {
    model.draft.Tasks.forEach((task, index) => {
      const container = find(`[data-dependencies="${index}"]`); container.replaceChildren();
      model.draft.Tasks.forEach((other, previous) => {
        if (previous === index) return;
        const label = document.createElement('label'); const input = document.createElement('input');
        input.type = 'checkbox'; input.checked = task.Predecessors.includes(other.Key);
        input.addEventListener('change', () => {
          task.Predecessors = input.checked ? [...task.Predecessors, other.Key] : task.Predecessors.filter(p => p !== other.Key);
          model.edit(); clearErrors(); renderState();
        });
        label.append(input, document.createTextNode(`${previous + 1}. ${other.Title || '제목 없는 작업'}`)); container.append(label);
      });
      if (model.draft.Tasks.length === 1) container.textContent = '다른 작업을 추가하면 선행 작업을 선택할 수 있습니다.';
    });
  }
  function renderTasks() {
    const container = find('[data-authoring-tasks]'); container.replaceChildren();
    model.draft.Tasks.forEach((task, index) => {
      const card = document.createElement('fieldset'); card.className = 'authoring-task';
      const prefix = `Tasks.${index}`;
      card.append(textElement('legend', `작업 ${index + 1}`));
      for (const [key, caption, tag] of [['Title', '작업 제목', 'input'], ['Content', '작업 내용', 'textarea']]) {
        const field = `${prefix}.${key}`, id = `author-${field}`;
        const label = textElement('label', caption); label.htmlFor = id;
        const input = document.createElement(tag); input.id = id; input.dataset.field = field; input.value = task[key]; input.required = true;
        input.maxLength = key === 'Title' ? 200 : 20000;
        if (tag === 'textarea') input.rows = 10;
        input.addEventListener('input', () => {
          task[key] = input.value; model.edit(); clearErrors(); renderState();
          if (key === 'Title') renderDependencies();
        });
        const error = textElement('p', ''); error.dataset.error = field; error.id = `error-${field}`; error.className = 'field-error';
        input.setAttribute('aria-describedby', error.id); card.append(label, input, error);
      }
      const predecessors = document.createElement('fieldset'); predecessors.dataset.field = `${prefix}.Predecessors`;
      predecessors.tabIndex = -1;
      predecessors.append(textElement('legend', '먼저 완료해야 하는 작업 (선택)'));
      const checks = document.createElement('div'); checks.dataset.dependencies = index; checks.className = 'authoring-dependencies'; predecessors.append(checks);
      const error = textElement('p', ''); error.dataset.error = `${prefix}.Predecessors`; error.id = `error-${prefix}.Predecessors`; error.className = 'field-error';
      predecessors.setAttribute('aria-describedby', error.id);
      const remove = textElement('button', '이 작업과 연결된 의존관계 삭제'); remove.type = 'button'; remove.disabled = model.draft.Tasks.length === 1;
      remove.addEventListener('click', () => {
        model.draft.Tasks.splice(index, 1);
        for (const item of model.draft.Tasks) item.Predecessors = item.Predecessors.filter(p => p !== task.Key);
        model.edit(); renderTasks(); renderState(); find('[data-add-task]').focus();
      });
      const up = textElement('button', '위로 이동'); up.type = 'button'; up.disabled = index === 0;
      up.addEventListener('click', () => { [model.draft.Tasks[index - 1], model.draft.Tasks[index]] = [task, model.draft.Tasks[index - 1]]; model.edit(); renderTasks(); renderState(); });
      if (task.SourceGoalRevision) card.append(textElement('p', `작성 당시 Goal revision: ${task.SourceGoalRevision} · 출처 안내이며 등록 제한이 아닙니다.`));
      card.append(predecessors, error, up, remove); container.append(card);
    });
    renderDependencies();
  }
  function renderReview() {
    const area = find('[data-review-content]'); area.replaceChildren();
    const draft = model.workflow.reviewDraft || model.draft;
    area.append(textElement('h4', draft.Title), textElement('p', draft.Description));
    area.append(textElement('p', model.templates.find(t => t.ID === model.draft.Template)?.Label || '개발 작업'));
    const list = document.createElement('ol');
    for (const task of draft.Tasks) {
      const row = document.createElement('li');
      row.append(textElement('strong', task.Title), textElement('p', task.Content));
      row.append(textElement('p', task.Predecessors.length ? `먼저 완료: ${task.Predecessors.map(key => draft.Tasks.find(item => item.Key === key)?.Title || `없는 Task: ${key}`).join(', ')}` : '선행 작업 없음'));
      list.append(row);
    }
    area.append(list);
  }
  function renderState() {
    if (!model) return;
    renderEvidence();
	find('[data-goal-authoring]').hidden = model.state !== 'editing';
    find('[data-draft-fields]').disabled = model.locked || model.state === 'review';
    find('[data-preview-goal]').hidden = model.state !== 'editing';
    find('[data-preview-goal]').disabled = model.busy || !model.templates.length;
    find('[data-reload-templates]').hidden = model.templates.length > 0 || model.state !== 'editing';
    find('[data-reload-templates]').disabled = model.busy;
    find('[data-authoring-review]').hidden = model.state === 'editing';
    find('[data-publish-goal]').hidden = model.state !== 'review';
    find('[data-edit-goal]').hidden = model.state !== 'review';
    find('[data-publish-goal]').disabled = model.busy;
    find('[data-edit-goal]').disabled = model.busy;
    find('[data-reconcile-goal]').hidden = model.state !== 'pending';
    find('[data-reconcile-goal]').disabled = model.busy;
    find('[data-new-goal]').hidden = model.state !== 'accepted';
    find('[data-new-goal]').disabled = model.busy;
    find('[data-add-task]').disabled = model.draft.Tasks.length >= 100;
    status.textContent = model.message || (model.state === 'accepted' ? '등록했습니다. 실행 승인은 별도로 진행하세요.' : '');
  }
  function render() {
    if (displayedDraft !== model.draft) {
      displayedDraft = model.draft;
      for (const key of ['Title', 'Description']) find(`[data-field="${key}"]`).value = model.draft[key];
      renderTasks();
    }
    const select = find('#goal-template'); select.replaceChildren(...model.templates.map(t => new Option(t.Label, t.ID)));
    select.value = model.draft.Template;
    find('[data-template-description]').textContent = model.templates.find(t => t.ID === model.draft.Template)?.Description || '';
    clearErrors();
    for (const error of model.errors) {
      const field = [...panel.querySelectorAll('[data-field]')].find(el => el.dataset.field === error.Field);
      const label = [...panel.querySelectorAll('[data-error]')].find(el => el.dataset.error === error.Field);
      if (label) label.textContent = error.Message;
      if (field) field.setAttribute('aria-invalid', 'true');
    }
    if (model.errors.some(e => e.Field === 'RegistrationKey')) model.message = '등록 준비 정보를 다시 불러오세요.';
    if (model.state !== 'editing') renderReview();
    renderState();
  }
  for (const key of ['Title', 'Description', 'Template']) {
    const input = find(`[data-field="${key}"]`); input.setAttribute('aria-describedby', `error-${key}`);
    input.addEventListener('input', () => { model.draft[key] = input.value; model.edit(); clearErrors(); renderState(); });
  }
  opener.addEventListener('click', async () => {
    find('[data-authoring-body]').hidden = false; find('[data-authoring-body]').showModal(); find('h2').focus();
    if (!model) { status.textContent = '프로젝트를 먼저 연결하세요.'; find('[data-draft-fields]').disabled = true; return; }
    render(); if (!model.templates.length) await model.load();
  });
  find('[data-authoring-body]').addEventListener('cancel', () => { find('[data-authoring-body]').hidden = true; });
  find('[data-close-authoring]').addEventListener('click', () => { find('[data-authoring-body]').close(); find('[data-authoring-body]').hidden = true; opener.focus(); });
  find('[data-add-task]').addEventListener('click', () => {
    if (!model || model.locked) return;
    model.draft.Tasks.push(model.newTask()); model.edit(); renderTasks(); renderState();
    find(`[data-field="Tasks.${model.draft.Tasks.length - 1}.Title"]`).focus();
  });
  find('[data-goal-authoring]').addEventListener('submit', async e => {
    e.preventDefault(); if (!model) return;
    await model.preview();
    if (model.errors.length) panel.querySelector('[aria-invalid="true"]')?.focus();
    else if (model.state === 'review') find('[data-authoring-review] h3').focus();
  });
  find('[data-edit-goal]').addEventListener('click', () => { model.edit(); render(); find('#goal-title').focus(); });
  find('[data-publish-goal]').addEventListener('click', () => model.publish());
  find('[data-reconcile-goal]').addEventListener('click', () => model.publish());
  find('[data-reload-templates]').addEventListener('click', () => model?.load());
  find('[data-new-goal]').addEventListener('click', () => model.newDraft());
  return { opener, connect(project, api) {
    if (!model) model = new AuthoringCase(project, api, render, refreshed);
    else model.api = api;
    if (!find('[data-authoring-body]').hidden) { render(); if (!model.templates.length) void model.load(); }
  } };
}
