import assert from 'node:assert/strict';

// Browser transport fixture; owner durability is covered by Bridge/Flow/Studio tests.
export async function testSettingsBrowser(evaluate, command) {
  const waitFor = async expression => {
    for (let i = 0; i < 100; i++) {
      if (await evaluate(expression)) return;
      await new Promise(resolve => setTimeout(resolve, 20));
    }
    assert.fail(`Timed out: ${expression}`);
  };
  await evaluate(`(async () => {
    const { mountShell } = await import('/shell.js');
    const { mountTasks } = await import('/tasks.js');
    mountTasks(mountShell(document.querySelector('#app')));
    window.settingsCalls = []; window.settingsFailure = ''; window.settingsApproval = null; window.settingsAuthority = 'policy-v1';
    window.settingsLimits = { Concurrency: 2, Budget: { MaxSteps: null, InputTokens: null, OutputTokens: null, ReasoningTokens: null, CostMicros: null, WallMilliseconds: null } };
    window.settingsPolicy = { Project: 'project', Revision: 0 };
    window.fetch = async (route, options) => {
      const b = JSON.parse(options.body); settingsCalls.push([route, b]);
      let value;
      if (route === '/api/flow/tasks/query') value = { Project: 'project', Goals: [] };
      else if (route === '/api/settings/query') value = { Project: 'project', Principal: 'operator', AuthorityRevision: settingsAuthority, Mutations: true, CrewCeiling: settingsLimits, ProjectCeiling: settingsLimits };
      else if (route === '/api/flow/policy/query') value = settingsPolicy;
      else if (route === '/api/studio/profiles/query') value = [{ ID: 'trusted-local-windows', Platform: 'windows/amd64', Revision: 1, RiskRevision: 'risk-v1', RiskDigest: Array(32).fill(3), RiskNotice: 'NOT a sandbox · host user credentials accessible', Limits: 'Job Object is not file isolation', Activation: 'No fallback or automatic activation' }];
      else if (route === '/api/studio/profile/query') value = { Approval: settingsApproval, Expired: false, PolicyStale: settingsApproval.Payload.PolicyRevision !== settingsAuthority, ProfileStale: false, Revocations: [] };
      else if (settingsFailure === 'denied') return { ok: false, status: 409, json: async () => ({ Error: 'execution_policy_stale' }) };
      else if (route === '/api/flow/policy') {
        value = settingsPolicy = { ...b, Revision: b.ExpectedRevision + 1, Digest: Array(32).fill(4) };
        if (settingsFailure === 'lost') throw new Error('reply lost');
      } else if (route === '/api/studio/profile/approve') {
        value = settingsApproval = { ID: 'approval-1', Digest: Array(32).fill(5), Payload: b };
        if (settingsFailure === 'lost') throw new Error('approval reply lost');
      }
      else throw new Error('unexpected route');
      return { ok: true, json: async () => structuredClone(value) };
    };
    document.querySelector('#task-project').value = 'project';
    document.querySelector('#task-bearer').value = 'memory-only';
    document.querySelector('[data-connect]').requestSubmit();
    document.querySelector('[data-page=settings]').click();
    document.querySelector('[data-settings-tab=execution]').click();
  })()`);
  await waitFor('!document.querySelector("[data-policy-fields]").disabled');
  assert.match(await evaluate('document.querySelector("[data-settings-authority]").textContent'), /operator.*policy-v1/);
  assert.equal(await evaluate('document.querySelector("#settings-profile").value'), '');
  assert.equal(await evaluate('document.querySelector("[data-profile-approve]").disabled'), true);
  await evaluate(`document.querySelector('#policy-concurrency').value = '2'; document.querySelector('#policy-InputTokens').value = '0'; document.querySelector('#policy-reason').value = 'operator budget'; document.querySelector('[data-policy-form]').requestSubmit()`);
  await waitFor('document.querySelector("[data-policy-current]").textContent.includes("revision 1")');
  assert.equal(await evaluate('settingsPolicy.Limits.Budget.InputTokens'), 0);
  assert.equal(await evaluate('settingsPolicy.Limits.Budget.MaxSteps'), null);
  await evaluate(`settingsFailure = 'denied'; document.querySelector('[data-policy-form]').requestSubmit()`);
  await waitFor('document.querySelector("[data-settings-command]").textContent.includes("rejected")');
  assert.equal(await evaluate('document.querySelector("[data-policy-fields]").disabled'), true);
  await evaluate(`settingsFailure = ''; document.querySelector('[data-settings-refresh]').click()`);
  await waitFor('!document.querySelector("[data-policy-fields]").disabled');
  await evaluate(`settingsFailure = 'lost'; document.querySelector('[data-policy-form]').requestSubmit()`);
  await waitFor('!document.querySelector("[data-settings-retry]").hidden');
  await evaluate(`document.querySelector('[data-page=work]').click(); document.querySelector('#task-bearer').value = 'renewed'; document.querySelector('[data-connect]').requestSubmit(); document.querySelector('[data-page=settings]').click()`);
  await waitFor('!document.querySelector("[data-settings-retry]").disabled');
  assert.match(await evaluate('document.querySelector("[data-settings-command]").textContent'), /pending/);
  await evaluate(`settingsFailure = ''; document.querySelector('[data-settings-retry]').click()`);
  await waitFor('document.querySelector("[data-settings-command]").textContent.includes("accepted") && !document.querySelector("[data-profile-fields]").disabled');
  assert.equal(await evaluate('JSON.stringify(settingsCalls.filter(([r]) => r === "/api/flow/policy").at(-1)[1]) === JSON.stringify(settingsCalls.filter(([r]) => r === "/api/flow/policy").at(-2)[1])'), true);
  await evaluate(`document.querySelector('#settings-profile').value = 'trusted-local-windows'; document.querySelector('#settings-profile').dispatchEvent(new Event('input'))`);
  assert.match(await evaluate('document.querySelector("[data-profile-notice]").textContent'), /NOT a sandbox.*file isolation.*No fallback/);
  await evaluate(`document.querySelector('#settings-scope-digest').value = 'ab'.repeat(32); document.querySelector('#settings-expires').value = '2099-01-01T00:00'; document.querySelector('#settings-risk-ack').click(); document.querySelector('[data-profile-form]').requestSubmit()`);
  await waitFor('document.querySelector("[data-approval-status]").textContent.includes("조회 시점 유효")');
  assert.equal(await evaluate('settingsApproval.Payload.Approver'), 'operator');
  assert.equal(await evaluate('settingsApproval.Payload.ScopeDigest[0]'), 171);
  assert.equal(await evaluate('document.querySelector("#settings-risk-ack").checked'), false);
  await evaluate(`document.querySelector('#settings-approval-command').value = settingsApproval.Payload.Command; document.querySelector('[data-approval-query]').requestSubmit()`);
  await waitFor('!document.querySelector("[data-approval-query-button]").disabled');
  await evaluate(`settingsFailure = 'lost'; document.querySelector('#settings-risk-ack').click(); document.querySelector('[data-profile-form]').requestSubmit()`);
  await waitFor('!document.querySelector("[data-settings-retry]").hidden');
  await evaluate(`window.lostApprovalPayload = JSON.parse(document.querySelector('[data-settings-command-json]').textContent).payload; settingsAuthority = 'policy-v2'; settingsFailure = 'denied'; document.querySelector('[data-page=work]').click(); document.querySelector('#task-bearer').value = 'new-authority'; document.querySelector('[data-connect]').requestSubmit(); document.querySelector('[data-page=settings]').click()`);
  await waitFor('!document.querySelector("[data-settings-retry]").disabled');
  await evaluate(`document.querySelector('[data-settings-retry]').click()`);
  await waitFor('!document.querySelector("[data-settings-retry]").disabled');
  assert.match(await evaluate('document.querySelector("[data-settings-command]").textContent'), /pending/);
  await evaluate(`document.querySelector('#settings-approval-command').value = lostApprovalPayload.Command; document.querySelector('[data-approval-query]').requestSubmit()`);
  await waitFor('document.querySelector("[data-settings-command]").textContent.includes("accepted")');
  assert.match(await evaluate('document.querySelector("[data-approval-status]").textContent'), /使用不可|사용 불가/);
  assert.equal(await evaluate('JSON.stringify(JSON.parse(document.querySelector("[data-settings-command-json]").textContent).payload) === JSON.stringify(lostApprovalPayload)'), true);
  await evaluate(`settingsFailure = ''; document.querySelector('[data-settings-refresh]').click()`);
  await waitFor('!document.querySelector("[data-policy-fields]").disabled');
  // Untouched forms follow the latest owner values; edited forms keep their
  // original CAS base and cannot overwrite another operator's budget changes.
  await evaluate(`settingsPolicy = { ...settingsPolicy, Revision: 10, Limits: { Concurrency: 2, Budget: { ...settingsLimits.Budget, InputTokens: 500 } } }; document.querySelector('[data-settings-refresh]').click()`);
  await waitFor('document.querySelector("[data-policy-current]").textContent.includes("revision 10")');
  assert.equal(await evaluate('document.querySelector("#policy-InputTokens").value'), '500');
  await evaluate(`document.querySelector('#policy-concurrency').value = '1'; document.querySelector('#policy-concurrency').dispatchEvent(new Event('input', { bubbles: true })); settingsPolicy = { ...settingsPolicy, Revision: 11, Limits: { Concurrency: 2, Budget: { ...settingsLimits.Budget, InputTokens: 700 } } }; document.querySelector('[data-settings-refresh]').click()`);
  await waitFor('document.querySelector("[data-policy-current]").textContent.includes("revision 11")');
  assert.equal(await evaluate('document.querySelector("#policy-concurrency").value'), '1');
  assert.equal(await evaluate('document.querySelector("#policy-InputTokens").value'), '500');
  assert.match(await evaluate('document.querySelector("[data-policy-draft-status]").textContent'), /충돌.*10.*11/);
  assert.equal(await evaluate('document.querySelector("[data-policy-save]").disabled'), true);
  const mutations = await evaluate('settingsCalls.filter(([r]) => r === "/api/flow/policy").length');
  await evaluate(`document.querySelector('[data-policy-form]').requestSubmit()`);
  assert.equal(await evaluate('settingsCalls.filter(([r]) => r === "/api/flow/policy").length'), mutations);
  await evaluate(`document.querySelector('[data-policy-reset]').click()`);
  assert.equal(await evaluate('document.querySelector("#policy-InputTokens").value'), '700');
  assert.equal(await evaluate('document.querySelector("#policy-concurrency").value'), '2');
  await evaluate(`document.querySelector('#policy-concurrency').value = '1'; document.querySelector('#policy-concurrency').dispatchEvent(new Event('input', { bubbles: true })); document.querySelector('#policy-reason').value = 'reviewed revision 11'; document.querySelector('[data-policy-form]').requestSubmit()`);
  await waitFor('document.querySelector("[data-policy-current]").textContent.includes("revision 12")');
  assert.equal(await evaluate('settingsPolicy.ExpectedRevision'), 11);
  assert.equal(await evaluate('settingsPolicy.Limits.Budget.InputTokens'), 700);
  await command('Emulation.setDeviceMetricsOverride', { width: 320, height: 740, deviceScaleFactor: 1, mobile: false });
  assert.equal(await evaluate('document.documentElement.scrollWidth <= innerWidth'), true, 'settings fit narrow viewport');
  assert.equal(await evaluate('(Object.keys(localStorage).filter(key => key !== "theora.display").length + sessionStorage.length)'), 0);
  assert.equal(await evaluate('settingsCalls.some(([r]) => /claim|dispatch|settle|cancel/.test(r))'), false);
  await evaluate('window.fetch = originalFetch');
  console.log('PASS: settings browser input, explicit risk consent, pending/rejected/accepted, reconnect/exact retry, 320px layout');
}
