export function renderDevelopmentTriages(root, triages, project, api, report, refresh, taskName) {
  root.replaceChildren();
  for (const triage of triages) {
    const form = document.createElement('form'); form.className = 'task-form';
    const title = document.createElement('h4'); title.textContent = `${taskName(triage.Goal, triage.Task)} · ${triage.Round}번째 검토 확인`;
    const evidence = document.createElement('pre'); evidence.textContent = JSON.stringify(triage, null, 2);
    const diagnostic = document.createElement('details'), summary = document.createElement('summary'); summary.textContent = '기술 진단'; diagnostic.append(summary, evidence);
    form.append(title, diagnostic);
    const status = document.createElement('p'); status.setAttribute('role', 'status'); form.append(status);
    const fields = [];
    for (const finding of triage.Review.Findings) {
      const label = document.createElement('label'); label.textContent = finding.Summary;
      const select = document.createElement('select'); select.required = true;
      for (const [value, text] of [['', '검증 후 분류 선택'], ['local', '구현 담당이 수정'], ['structural', '수정 담당이 처리']]) {
        const option = document.createElement('option'); option.value = value; option.textContent = text; select.append(option);
      }
      label.append(select); form.append(label); fields.push({ id: finding.ID, select });
    }
    const button = document.createElement('button'); button.type = 'submit'; button.textContent = '검토 결과 확인'; form.append(button);
    let pending;
    form.addEventListener('submit', async event => {
      event.preventDefault();
      if (!pending) pending = { Project: project, Run: triage.Run, ReviewDigest: triage.ReviewDigest, Confirmed: fields.map(({ id, select }) => ({ ID:id, Kind:select.value })) };
      button.disabled = true;
      try { report(await api('/api/development/triage/confirm', pending)); pending = null; await refresh(); }
      catch (error) { report({ Error:error.message, Command:pending }); status.textContent = '저장 결과를 확인하지 못했습니다. 결과 다시 확인을 누르세요.'; button.textContent = '결과 다시 확인'; button.disabled = false; }
    });
    root.append(form);
  }
}
