import assert from 'node:assert/strict';

export async function testRoleSettingsBrowser(evaluate, command) {
  const waitFor = async expression => {
    for (let i = 0; i < 100; i++) {
      if (await evaluate(expression)) return;
      await new Promise(resolve => setTimeout(resolve, 20));
    }
    assert.fail(`Timed out: ${expression}: ${await evaluate('document.querySelector("[data-role-error]")?.textContent')} ${await evaluate('JSON.stringify(window.roleCalls)')}`);
  };
  await evaluate(`(async () => {
    const { mountShell } = await import('/shell.js');
    const { mountTasks } = await import('/tasks.js');
    mountTasks(mountShell(document.querySelector('#app')));
    window.roleCalls = []; window.roleInvalid = ''; window.roleLost = false; window.roleReceipt = null;
    window.roleConfig = { Project: 'project', Revision: 1, SchemaVersion: 1, Digest: Array(32).fill(1), Registry: { Roles: ['implementer', 'reviewer', 'fixer', 'maestro-conductor'].map(ID => ({ ID })), Agents: [], Profiles: [] }, Contracts: [], Materials: [], Routes: [] };
    window.fetch = async (route, options) => {
      const b = JSON.parse(options.body); roleCalls.push([route, b]); let value;
      if (route === '/api/flow/tasks/query') value = { Project: 'project', Goals: [] };
      else if (route === '/api/settings/query') value = { Project: 'project', Mutations: true };
      else if (route.startsWith('/api/studio/accounts/')) return { ok: false, status: 403, json: async () => ({ Error: 'authority_denied' }) };
      else if (route === '/api/studio/role/accounts') value = { Project: 'project', Policy: { ID: 'openai', Revision: '1' }, Accounts: [{ ID: 'account-a', Name: 'person@example.test', CatalogRevision: 'catalog-refreshed', Models: [{ ID: 'observed-model', Efforts: ['medium'], Tiers: [] }] }] };
      else if (route === '/api/crew/current') value = roleConfig;
      else if (route === '/api/crew/query') value = roleReceipt;
      else if (route === '/api/studio/role/validate') value = { ...b, Valid: !roleInvalid, Issues: roleInvalid ? [{ Account: 'account-a', Code: roleInvalid }] : [], Catalogs: [] };
      else if (route === '/api/crew/publish') {
        value = roleReceipt ??= { Project: b.Project, Revision: b.ExpectedRevision + 1, SchemaVersion: b.SchemaVersion, Digest: Array(32).fill(2), Registry: b.Registry, Contracts: b.Contracts, Materials: b.Materials, Routes: b.Routes };
        roleConfig = value;
        if (roleLost) throw new Error('reply lost');
      } else throw new Error('unavailable fixture route');
      return { ok: true, json: async () => structuredClone(value) };
    };
    document.querySelector('#task-project').value = 'project'; document.querySelector('#task-bearer').value = 'memory-only';
    document.querySelector('[data-connect]').requestSubmit(); document.querySelector('[data-page=settings]').click(); document.querySelector('[data-settings-tab=roles]').click();
  })()`);
  await waitFor('document.querySelector("#role-accounts").options.length === 2');
  assert.equal(await evaluate('document.querySelector("#role-reserve")'), null);
  await evaluate(`document.querySelector('#role-accounts').value = 'account-a'; document.querySelector('[data-role-catalog]').click()`);
  await waitFor('document.querySelector("#role-model-options").options.length === 1');
  assert.equal(await evaluate('document.querySelector("#role-model-options option").value'), 'observed-model');
  assert.equal(await evaluate('roleCalls.some(([route]) => route === "/api/crew/publish")'), false, 'Refreshing catalog updates the draft without saving a role');
  await evaluate(`for (const [id, value] of Object.entries({ Provider: 'openai', Model: '<script>model</script>', Protocol: 'codex', Effort: 'high', RequiredCapabilities: 'text' })) { const el = document.querySelector('#role-' + id); el.value = value; el.dispatchEvent(new Event('input', { bubbles: true })); }
    document.querySelector('#role-accounts').value = 'account-a'; roleInvalid = 'unsupported_model'; document.querySelector('[data-role-form]').requestSubmit()`);
  await waitFor('document.querySelector("[data-role-validation]").textContent.includes("unsupported_model")');
  assert.equal(await evaluate('roleCalls.some(([r]) => r === "/api/crew/publish")'), false);
  assert.equal(await evaluate('document.querySelector("[data-role-settings] script") !== null'), false);
  await evaluate(`roleInvalid = 'account_inactive'; document.querySelector('[data-role-check]').click()`);
  await waitFor('document.querySelector("[data-role-validation]").textContent.includes("account_inactive")');
  await evaluate(`roleInvalid = 'account_not_allowed'; document.querySelector('[data-role-check]').click()`);
  await waitFor('document.querySelector("[data-role-validation]").textContent.includes("account_not_allowed")');
  await evaluate(`roleInvalid = ''; roleLost = true; document.querySelector('#role-Model').value = 'observed-model'; document.querySelector('[data-role-form]').requestSubmit()`);
  await waitFor('!document.querySelector("[data-role-retry]").hidden');
  assert.match(await evaluate('document.querySelector("[data-role-command]").textContent'), /pending/);
  await evaluate(`document.querySelector('[data-page=work]').click(); document.querySelector('#task-bearer').value = 'renewed'; document.querySelector('[data-connect]').requestSubmit(); document.querySelector('[data-page=settings]').click()`);
  await waitFor('!document.querySelector("[data-role-retry]").disabled');
  await evaluate(`roleLost = false; document.querySelector('[data-role-retry]').click()`);
  await waitFor('document.querySelector("[data-role-command]").textContent.includes("accepted") && !document.querySelector("[data-role-fields]").disabled');
  assert.equal(await evaluate('JSON.stringify(roleCalls.filter(([r]) => r === "/api/crew/publish")[0][1]) === JSON.stringify(roleCalls.filter(([r]) => r === "/api/crew/publish")[1][1])'), true);
  assert.match(await evaluate('document.querySelector("[data-role-command]").textContent'), /revision 2/);
  assert.equal(await evaluate('roleCalls.filter(([r]) => r === "/api/crew/publish").some(([, b]) => b.Routes.some(r => "LocalReserveTokens" in r))'), false);
  await evaluate(`document.querySelector('#role-Model').value = 'edited'; document.querySelector('#role-Model').dispatchEvent(new Event('input', { bubbles: true })); roleConfig = { ...roleConfig, Revision: 3 }; document.querySelector('[data-role-refresh]').click()`);
  await waitFor('document.querySelector("[data-role-draft]").textContent.includes("충돌")');
  assert.equal(await evaluate('document.querySelector("#role-Model").value'), 'edited');
  assert.equal(await evaluate('document.querySelector("[data-role-save]").disabled'), true);
  await evaluate(`document.querySelector('[data-role-reset]').click(); document.querySelector('#role-history-revision').value = '2'; document.querySelector('[data-role-query]').requestSubmit()`);
  await waitFor('document.querySelector("[data-role-history]").textContent.includes("설정 기록")');
  await command('Emulation.setDeviceMetricsOverride', { width: 320, height: 740, deviceScaleFactor: 1, mobile: false });
  assert.equal(await evaluate('document.documentElement.scrollWidth <= innerWidth'), true);
  assert.equal(await evaluate('(Object.keys(localStorage).filter(key => key !== "theora.display").length + sessionStorage.length)'), 0);
  assert.equal(await evaluate('roleCalls.some(([r]) => /claim|dispatch|approve|settle/.test(r))'), false);
  assert.equal(await evaluate('roleCalls.some(([route]) => route === "/api/studio/accounts/observe")'), false, 'Project editor never requests remote global observation');
  await evaluate('window.fetch = originalFetch');
  console.log('PASS: role settings browser validation, fixed account, exact retry, stale draft, history and narrow layout');
}
