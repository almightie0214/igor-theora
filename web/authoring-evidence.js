const text = (tag, value) => { const node = document.createElement(tag); node.textContent = value; return node; };

export function mountAuthoringEvidence(panel, model) {
  const section = document.createElement('section');
  section.innerHTML = `<label for="authoring-input">원문 요청 · 이슈 초안</label><textarea id="authoring-input" rows="4" maxlength="20000" placeholder="만들고 싶은 결과, 제약과 아직 모르는 점을 적으세요."></textarea>
    <p class="muted">원문은 출처로 보존합니다. Goal과 Task는 직접 수정할 수 있습니다.</p>
    <label for="authoring-agent">제안에 사용할 기존 역할</label><select id="authoring-agent"></select>
    <button type="button" data-generate-authoring>원문으로 Goal·Task 제안</button><button type="button" data-query-authoring-call hidden>기존 호출 결과 조회</button>
    <button type="button" data-resume-authoring-call hidden>같은 작성 요청 복구</button>
    <p>요청당 한 번 호출하며 자동 재시도하지 않습니다. 실행 도구를 허용하지 않습니다. 원격 금액·출력 상한은 지원하지 않습니다.</p>
    <div data-authoring-call-status role="status"></div><div data-authoring-proposal></div>
    <button type="button" data-adopt-authoring hidden>제안을 편집 초안에 채택</button><div data-authoring-evidence></div><div data-authoring-projection></div>`;
  panel.querySelector('[data-goal-authoring]').before(section);
  const find = selector => section.querySelector(selector);
  find('#authoring-input').addEventListener('input', event => { const m = model(); m.workflow.Input = event.target.value; m.save(); });
  find('#authoring-agent').addEventListener('change', event => { const m = model(); m.workflow.Agent = event.target.value; m.save(); });
  find('[data-generate-authoring]').onclick = () => model().generate();
  find('[data-query-authoring-call]').onclick = () => model().queryCall();
  find('[data-resume-authoring-call]').onclick = () => model().resumeCall();
  find('[data-adopt-authoring]').onclick = () => model().adoptProposal();
  return () => {
    const m = model(); if (!m) return;
    const w = m.workflow;
    find('#authoring-input').value = w.Input;
    find('#authoring-input').disabled = m.locked || !!w.revision;
    const select = find('#authoring-agent'); select.replaceChildren(...m.agents.map(agent => new Option(`${agent.ID} · ${agent.Role}`, agent.ID)));
    select.value = w.Agent || ''; select.disabled = m.locked || !!w.callRequest;
    find('[data-generate-authoring]').disabled = m.locked || !!w.callRequest || !w.Agent;
    find('[data-query-authoring-call]').hidden = !w.callRequest;
    find('[data-query-authoring-call]').disabled = m.busy;
    find('[data-resume-authoring-call]').hidden = !w.callRequest || (w.call && w.call.State !== 'selected');
    find('[data-resume-authoring-call]').disabled = m.busy;
    find('[data-adopt-authoring]').hidden = !w.call?.Proposal || m.state !== 'editing';
    find('[data-adopt-authoring]').disabled = m.locked;
    const status = find('[data-authoring-call-status]'); status.replaceChildren();
    if (w.callRequest) status.append(text('p', m.callMessage()));
    if (w.call?.Usage) status.append(text('p', `기록된 사용량: ${JSON.stringify(w.call.Usage)} · null은 미확정이며 0이 아닙니다.`));
    renderProposal(find('[data-authoring-proposal]'), w.call?.Proposal);
    renderEvidence(find('[data-authoring-evidence]'), w);
    renderProjection(find('[data-authoring-projection]'), w);
  };
}

function renderProposal(root, proposal) {
  root.replaceChildren(); if (!proposal) return;
  const details = document.createElement('details'); details.append(text('summary', '모델 제안 원문 검토 · 아직 등록하지 않은 구성'));
  details.append(text('h4', proposal.Goal.Title), text('p', proposal.Goal.Description));
  for (const task of proposal.Tasks || []) details.append(text('h5', task.Title), text('p', task.Content), text('p', `선행 Task key: ${(task.Predecessors || []).join(', ') || '없음'}`));
  appendEvidence(details, proposal.Dependencies, proposal.Questions);
  root.append(details);
}

function appendEvidence(root, dependencies = [], questions = []) {
  for (const edge of dependencies || []) root.append(text('p', `의존 제안 ${edge.From} → ${edge.To} · 근거: ${edge.Evidence} · 불확실성: ${edge.Uncertainty || '모델이 별도 기재하지 않음 — 직접 확인 필요'}`));
  for (const question of questions || []) root.append(text('p', `미결 질문: ${question}`));
}

function renderEvidence(root, w) {
  root.replaceChildren();
  if (w.revision) root.append(text('p', `출처: ${w.revision.Source.Kind} / ${w.revision.Source.ID} · 작성 revision ${w.revision.Revision} · Goal revision ${w.revision.Draft.GoalRevision}`));
  appendEvidence(root, w.Dependencies, w.Questions);
  if (w.preparation) {
    const details = document.createElement('details'); details.append(text('summary', '서버에 고정된 등록 후보 · 대상과 전체 구성'));
    details.append(text('p', `대상: ${w.preparation.Request.Target} · Decision: ${w.preparation.Decision}`));
    details.append(text('pre', JSON.stringify(w.preparation.Command, null, 2))); root.append(details);
  }
}

function renderProjection(root, w) {
  root.replaceChildren(); const p = w.projection; if (!p) return;
  root.append(text('h4', '등록 직후 DAG와 실행 조건'), text('p', '병렬 가능은 의존관계 기준입니다. 현재 후보도 실행 승인을 대신하지 않습니다.'));
  const names = new Map((w.preparation?.Command.Bundle.Tasks || []).map(task => [task.ID, task.Objective]));
  for (const pair of p.Parallel || []) root.append(text('p', `DAG상 병렬 가능: ${names.get(pair.Left.Task) || pair.Left.Task} ↔ ${names.get(pair.Right.Task) || pair.Right.Task}`));
  for (const node of p.Units || []) {
    const candidate = p.ClaimCandidates?.some(item => item.Ref.Task === node.Ref.Task && item.WorkUnit === node.WorkUnit);
    const reasons = (node.Reasons || []).map(reason => ({ resource_wait: '자원 대기', integration_wait: '통합 대기' })[reason.Code] || reason.Code);
    root.append(text('p', `${names.get(node.Ref.Task) || node.Ref.Task} / ${node.WorkUnit}: ${node.DependencyReady ? '의존 조건 충족' : '선행 작업 대기'} · ${candidate ? '현재 claim 후보' : '현재 claim 후보 아님'}${reasons.length ? ` · ${reasons.join(', ')}` : ''}`));
  }
}
