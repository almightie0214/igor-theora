import assert from 'node:assert/strict';

export async function testRotationSettingsBrowser(evaluate, command) {
  const waitFor = async expression => {
    for (let i = 0; i < 150; i++) { if (await evaluate(expression)) return; await new Promise(resolve => setTimeout(resolve, 20)); }
    assert.fail(`Timed out: ${expression}`);
  };
  await evaluate(`(async () => {
    const { mountShell } = await import('/shell.js'); const { mountRotationSettings } = await import('/rotation-settings.js'); const { createAPI } = await import('/tasks-model.js');
    const shell = mountShell(document.querySelector('#app'));
    window.rotationView = mountRotationSettings(shell);
    window.rotationCalls = []; window.rotationReceipts = {}; window.rotationLost = true; window.rotationStale = false;
    window.rotationPolicy = { Provider: 'openai', Revision: 0, Mode: 'continuity' };
    window.rotationOriginalFetch = window.fetch;
    window.fetch = async (route, options) => {
      if (route === '/api/project/changes/stream') return new Response(new ReadableStream({ start(c) { c.enqueue(new TextEncoder().encode('event: ready\\ndata: {}\\n\\n')); options.signal.addEventListener('abort', () => c.close(), { once: true }); } }), { headers: { 'Content-Type': 'text/event-stream' } });
      const b = JSON.parse(options.body); rotationCalls.push([route, b]); let value;
      if (route === '/api/flow/tasks/query') value = { Project: 'project', Goals: [] };
      else if (route === '/api/settings/query') value = { Project: 'project' };
      else if (route === '/api/studio/rotation/query') value = rotationPolicy;
      else if (route === '/api/studio/rotation') {
        if (rotationStale) return { ok: false, status: 409, json: async () => ({ Error: 'conflict' }) };
        value = rotationReceipts[b.Command] ??= { Provider: b.Provider, Revision: b.ExpectedRevision + 1, Mode: b.Mode };
        rotationPolicy = value;
        if (rotationLost) throw new Error('private-diagnostic');
      } else if (route === '/api/resources/query') value = { Project: 'project', ObservedAt: '2026-09-09T00:00:00Z', Studio: { Status: 'ok', Data: { Entries: [{ Sequence: b.After + 1, Project: 'other', Invocation: 'invocation-' + (b.After + 1), Route: { Account: '<script>account</script>' }, Reason: 'run_continuity', Effect: 'unknown', Policy: { Revision: 1 }, Usage: null }], Next: b.After + 1, More: b.After === 0 } } };
      else throw new Error('unavailable fixture');
      return { ok: true, json: async () => structuredClone(value) };
    };
    rotationView.connect('project', createAPI('fixture')); shell.navigate('settings'); shell.settings('rotation'); await rotationView.refresh();
  })()`);
  await waitFor('!document.querySelector("[data-rotation-fields]").disabled && !document.querySelector("[data-selection-more]").disabled');
  const guidance = await evaluate('document.querySelector("[data-rotation-application]").textContent');
  assert.match(guidance, /다음 새 호출 선택부터 적용/);
  assert.doesNotMatch(guidance, /변경 후 시작하는 작업 단계부터 적용됩니다/);
  await evaluate('document.querySelector("[data-rotation-roles]").click()');
  assert.equal(await evaluate('document.querySelector("[data-settings-panel=roles]").hidden'), false);
  await evaluate('document.querySelector("[data-page=settings]").click(); document.querySelector("[data-settings-tab=rotation]").click()');
  assert.match(await evaluate('document.querySelector("[data-selection-list] summary").textContent'), /이전 계정 유지/);
  assert.equal(await evaluate('document.querySelector("[data-rotation-mode=headroom], [data-resource-list]")'), null);
  assert.doesNotMatch(await evaluate('document.querySelector("[data-settings-panel=rotation]").textContent'), /여유 우선|동시 한도|사용 중|작업 사용 현황/);
  await evaluate(`document.querySelector('[data-rotation-mode=sequential]').click()`);
  assert.equal(await evaluate('document.querySelector("[data-rotation-mode=sequential]").getAttribute("aria-pressed")'), 'true');
  await evaluate(`document.querySelector('[data-rotation-form]').requestSubmit(); document.querySelector('[data-rotation-form]').requestSubmit()`);
  await waitFor('!document.querySelector("[data-rotation-retry]").hidden');
  assert.equal(await evaluate('rotationCalls.filter(([r]) => r === "/api/studio/rotation").length'), 1);
  await evaluate(`document.querySelector('[data-page=work]').click(); rotationView.refresh(); document.querySelector('[data-page=settings]').click()`);
  await waitFor('!document.querySelector("[data-rotation-retry]").disabled');
  assert.match(await evaluate('document.querySelector("[data-rotation-command]").textContent'), /결과 확인 필요/);
  await evaluate(`rotationLost = false; document.querySelector('[data-rotation-retry]').click()`);
  await waitFor('document.querySelector("[data-rotation-command]").textContent.includes("저장됨") && !document.querySelector("[data-rotation-fields]").disabled');
  assert.equal(await evaluate('JSON.stringify(rotationCalls.filter(([r]) => r === "/api/studio/rotation")[0][1]) === JSON.stringify(rotationCalls.filter(([r]) => r === "/api/studio/rotation")[1][1])'), true);
  await evaluate(`document.querySelector('#rotation-mode').value = 'continuity'; document.querySelector('#rotation-mode').dispatchEvent(new Event('change')); rotationPolicy = { ...rotationPolicy, Revision: 2 }; document.querySelector('[data-rotation-refresh]').click()`);
  await waitFor('document.querySelector("[data-rotation-draft]").textContent.includes("충돌")');
  assert.equal(await evaluate('document.querySelector("#rotation-mode").value'), 'continuity');
  assert.equal(await evaluate('document.querySelector("[data-rotation-fields]").disabled'), true);
  await evaluate(`document.querySelector('[data-rotation-reset]').click(); rotationStale = true; document.querySelector('[data-rotation-form]').requestSubmit()`);
  await waitFor('document.querySelector("[data-rotation-command]").textContent.includes("저장하지 못")');
  await evaluate(`rotationStale = false; document.querySelector('[data-rotation-refresh]').click()`);
  await waitFor('!document.querySelector("[data-selection-more]").disabled');
  await evaluate(`document.querySelector('[data-selection-more]').click()`);
  await waitFor('document.querySelectorAll("[data-selection-list] > details").length === 2');
  assert.equal(await evaluate('document.querySelector("[data-selection-list] script") !== null'), false);
  assert.equal(await evaluate('document.body.textContent.includes("private-diagnostic")'), false);
  assert.doesNotMatch(await evaluate('document.querySelector("[data-selection-list]").parentElement.textContent'), /기술 진단|기술 정보/);
  assert.equal(await evaluate('document.querySelector("[data-rotation-receipt]")'), null);
  await command('Emulation.setDeviceMetricsOverride', { width: 320, height: 740, deviceScaleFactor: 1, mobile: false });
  assert.equal(await evaluate('document.documentElement.scrollWidth <= innerWidth'), true);
  assert.equal(await evaluate('(Object.keys(localStorage).filter(key => key !== "theora.display").length + Object.keys(sessionStorage).filter(key => !key.startsWith("theora.recovery:")).length)'), 0);
  assert.equal(await evaluate('rotationCalls.some(([r]) => /claim|dispatch|settle|release/.test(r))'), false);
  assert.equal(await evaluate('rotationCalls.some(([r])=>r==="/api/crew/publish")'), false, 'saving rotation never silently rewrites pinned roles');
  await evaluate('window.fetch = rotationOriginalFetch');
  console.log('PASS: rotation browser CAS, duplicate, retry/navigation, stale draft, selection paging, XSS and 320px');
}
