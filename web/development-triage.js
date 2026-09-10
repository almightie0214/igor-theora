export function renderDevelopmentTriages(root, triages, project, api, report, refresh) {
  root.replaceChildren();
  for (const triage of triages) {
    const form = document.createElement('form'); form.className = 'task-form';
    const title = document.createElement('h4'); title.textContent = `${triage.Goal} / ${triage.Task} · round ${triage.Round} 검토 확인`;
    const evidence = document.createElement('pre'); evidence.textContent = JSON.stringify(triage, null, 2);
    form.append(title, evidence);
    const fields = [];
    for (const finding of triage.Review.Findings) {
      const label = document.createElement('label'); label.textContent = `${finding.ID}: ${finding.Summary}`;
      const select = document.createElement('select'); select.required = true;
      for (const [value, text] of [['', '검증 후 분류 선택'], ['local', '원 Implementer에서 수정'], ['structural', '독립 Fixer에서 수정']]) {
        const option = document.createElement('option'); option.value = value; option.textContent = text; select.append(option);
      }
      label.append(select); form.append(label); fields.push({ id: finding.ID, select });
    }
    const button = document.createElement('button'); button.type = 'submit'; button.textContent = '이 round의 검증된 findings 확인'; form.append(button);
    let pending;
    form.addEventListener('submit', async event => {
      event.preventDefault();
      if (!pending) pending = { Project: project, Run: triage.Run, ReviewDigest: triage.ReviewDigest, Confirmed: fields.map(({ id, select }) => ({ ID:id, Kind:select.value })) };
      button.disabled = true;
      try { report(await api('/api/development/triage/confirm', pending)); pending = null; await refresh(); }
      catch (error) { report({ Error:error.message, Command:pending }); button.textContent = '동일 확인 재전송'; button.disabled = false; }
    });
    root.append(form);
  }
}
