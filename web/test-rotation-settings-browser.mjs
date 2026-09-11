import assert from 'node:assert/strict';

export async function testRotationSettingsBrowser(evaluate, command) {
  const waitFor = async expression => {
    for (let i = 0; i < 150; i++) { if (await evaluate(expression)) return; await new Promise(resolve => setTimeout(resolve, 20)); }
    assert.fail(`Timed out: ${expression}`);
  };
  await evaluate(`(async () => {
    const { mountShell } = await import('/shell.js'); const { mountTasks } = await import('/tasks.js');
    mountTasks(mountShell(document.querySelector('#app')));
    window.rotationCalls = []; window.rotationReceipts = {}; window.rotationLost = true; window.rotationStale = false;
    window.rotationPolicy = { Provider: 'openai', Revision: 0, Mode: 'continuity' };
    window.fetch = async (route, options) => {
      const b = JSON.parse(options.body); rotationCalls.push([route, b]); let value;
      if (route === '/api/flow/tasks/query') value = { Project: 'project', Goals: [] };
      else if (route === '/api/settings/query') value = { Project: 'project', Mutations: true };
      else if (route === '/api/studio/rotation/query') value = rotationPolicy;
      else if (route === '/api/studio/rotation') {
        if (rotationStale) return { ok: false, status: 409, json: async () => ({ Error: 'conflict' }) };
        value = rotationReceipts[b.Command] ??= { Provider: b.Provider, Revision: b.ExpectedRevision + 1, Mode: b.Mode };
        rotationPolicy = value;
        if (rotationLost) throw new Error('private-diagnostic');
      } else if (route === '/api/resources/query') value = { Project: 'project', ObservedAt: '2026-09-09T00:00:00Z', Flow: { Status: 'ok', Data: [{ Kind: 'group', Key: 'shared', Capacity: 3, Held: 2, ProjectHeld: 1, Quarantined: 1 }] }, Studio: { Status: 'ok', Data: { Entries: [{ Sequence: b.After + 1, Project: 'other', Invocation: 'invocation-' + (b.After + 1), Route: { Account: '<script>account</script>' }, Reason: 'run_continuity', Effect: 'unknown', Policy: { Revision: 1 }, FixedAccount: '', ApprovedPool: ['a', 'b'], Usage: null }], Next: b.After + 1, More: b.After === 0 } } };
      else throw new Error('unavailable fixture');
      return { ok: true, json: async () => structuredClone(value) };
    };
    document.querySelector('#task-project').value = 'project'; document.querySelector('#task-bearer').value = 'token';
    document.querySelector('[data-connect]').requestSubmit(); document.querySelector('[data-page=settings]').click(); document.querySelector('[data-settings-tab=rotation]').click();
  })()`);
  await waitFor('!document.querySelector("[data-rotation-fields]").disabled && !document.querySelector("[data-resource-more]").disabled');
  const guidance = await evaluate('document.querySelector("[data-rotation-form]").textContent');
  assert.match(guidance, /순차 분산: Run 사이의 최초 account 선택을 순차 분산/);
  assert.match(guidance, /pool을 승인한 Run도 후속 invocation에서는 첫 account를 유지/);
  assert.match(guidance, /run_continuity.*회전 횟수에서 제외/);
  assert.doesNotMatch(guidance, /새 invocation별 순차 선택/);
  assert.match(await evaluate('document.querySelector("[data-selection-list] summary").textContent'), /run_continuity/);
  assert.match(await evaluate('document.querySelector("[data-resource-list]").textContent'), /다른 Project 1.*quarantine 1/);
  await evaluate(`document.querySelector('[data-rotation-mode=sequential]').click()`);
  assert.equal(await evaluate('document.querySelector("[data-rotation-mode=sequential]").getAttribute("aria-pressed")'), 'true');
  await evaluate(`document.querySelector('[data-rotation-form]').requestSubmit(); document.querySelector('[data-rotation-form]').requestSubmit()`);
  await waitFor('!document.querySelector("[data-rotation-retry]").hidden');
  assert.equal(await evaluate('rotationCalls.filter(([r]) => r === "/api/studio/rotation").length'), 1);
  await evaluate(`document.querySelector('[data-page=work]').click(); document.querySelector('#task-bearer').value = 'renewed'; document.querySelector('[data-connect]').requestSubmit(); document.querySelector('[data-page=settings]').click()`);
  await waitFor('!document.querySelector("[data-rotation-retry]").disabled');
  assert.match(await evaluate('document.querySelector("[data-rotation-command]").textContent'), /pending/);
  await evaluate(`rotationLost = false; document.querySelector('[data-rotation-retry]').click()`);
  await waitFor('document.querySelector("[data-rotation-command]").textContent.includes("accepted") && !document.querySelector("[data-rotation-fields]").disabled');
  assert.equal(await evaluate('JSON.stringify(rotationCalls.filter(([r]) => r === "/api/studio/rotation")[0][1]) === JSON.stringify(rotationCalls.filter(([r]) => r === "/api/studio/rotation")[1][1])'), true);
  await evaluate(`document.querySelector('#rotation-mode').value = 'headroom'; document.querySelector('#rotation-mode').dispatchEvent(new Event('change')); rotationPolicy = { ...rotationPolicy, Revision: 2 }; document.querySelector('[data-rotation-refresh]').click()`);
  await waitFor('document.querySelector("[data-rotation-draft]").textContent.includes("충돌")');
  assert.equal(await evaluate('document.querySelector("#rotation-mode").value'), 'headroom');
  assert.equal(await evaluate('document.querySelector("[data-rotation-fields]").disabled'), true);
  await evaluate(`document.querySelector('[data-rotation-reset]').click(); rotationStale = true; document.querySelector('[data-rotation-form]').requestSubmit()`);
  await waitFor('document.querySelector("[data-rotation-command]").textContent.includes("rejected")');
  await evaluate(`rotationStale = false; document.querySelector('[data-rotation-refresh]').click()`);
  await waitFor('!document.querySelector("[data-resource-more]").disabled');
  await evaluate(`document.querySelector('[data-resource-more]').click()`);
  await waitFor('document.querySelectorAll("[data-selection-list] details").length === 2');
  assert.equal(await evaluate('document.querySelector("[data-selection-list] script") !== null'), false);
  assert.equal(await evaluate('document.body.textContent.includes("private-diagnostic")'), false);
  await command('Emulation.setDeviceMetricsOverride', { width: 320, height: 740, deviceScaleFactor: 1, mobile: false });
  assert.equal(await evaluate('document.documentElement.scrollWidth <= innerWidth'), true);
  assert.equal(await evaluate('(Object.keys(localStorage).filter(key => key !== "theora.display").length + sessionStorage.length)'), 0);
  assert.equal(await evaluate('rotationCalls.some(([r]) => /claim|dispatch|settle|release/.test(r))'), false);
  await evaluate('window.fetch = originalFetch');
  console.log('PASS: rotation browser CAS, duplicate, retry/auth renewal, stale draft, resources/paging, XSS and 320px');
}
