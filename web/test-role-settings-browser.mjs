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
    window.roleCalls = []; window.roleInvalid = ''; window.roleLost = false; window.roleReadonly = false; window.roleAccountIssue = '';  window.roleReceipt = null;
    window.roleConfig = { Project: 'project', Revision: 1, SchemaVersion: 1, Digest: Array(32).fill(1), Registry: { Roles: ['implementer', 'reviewer', 'fixer', 'maestro-conductor'].map(ID => ({ ID })), Agents: [], Profiles: [] }, Contracts: [], Materials: [], Routes: [{ Role: 'reviewer', RequiredCapabilities: ['text'] }] };
    window.fetch = async (route, options) => {
      const b = JSON.parse(options.body); roleCalls.push([route, b]); let value;
      if (route === '/api/flow/tasks/query') value = { Project: 'project', Goals: [] };
      else if (route === '/api/settings/query') value = { Project: 'project', Mutations: !roleReadonly };
      else if (route.startsWith('/api/studio/accounts/')) return { ok: false, status: 403, json: async () => ({ Error: 'authority_denied' }) };
      else if (route === '/api/studio/role/accounts') value = { Project: 'project', Policy: { ID: 'openai', Revision: '1' }, Accounts: [{ ID: 'account-a', Name: 'person@example.test', Provider: 'openai', Protocol: 'codex-oauth', Issue: roleAccountIssue, CatalogRevision: 'catalog-refreshed', Models: [{ ID: 'observed-model', DisplayName: 'Observed Model', Efforts: ['medium', 'high'], Tiers: ['', 'priority'], TierOptions: [{ ID: 'priority', Name: 'Fast' }] }, { ID: 'other', DisplayName: '<img src=x>', Efforts: ['low'], Tiers: [''] }] }] };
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
  await waitFor('!document.querySelector("[data-edit-role=implementer]").disabled');
  assert.equal(await evaluate('document.querySelector("[data-view=agents]").hidden'), false, 'old settings entry redirects to Agents');
  assert.equal(await evaluate('document.querySelector("#role-choice")'), null);
  assert.equal(await evaluate('document.querySelector("#role-Provider")'), null);
  await evaluate('document.querySelector("[data-edit-role=implementer]").click()');
  await waitFor('document.querySelector("#role-accounts").options.length === 2');
  const choose = async (id, value) => evaluate(`var c=document.querySelector('#role-${id}'); c.value=${JSON.stringify(value)}; c.dispatchEvent(new Event('change', {bubbles:true}))`);
  await choose('accounts', 'account-a');
  await choose('Model', 'observed-model');
  await choose('Effort', 'high');
  await choose('Tier', 'priority');
  assert.equal(await evaluate('document.querySelector("#role-Model option:checked").textContent'), 'OpenAI · Observed Model');
  await evaluate('document.querySelector("[data-page=work]").click(); document.querySelector("[data-page=agents]").click()');
  await waitFor('!document.querySelector("[data-role-fields]").disabled');
  assert.equal(await evaluate('document.querySelector("#role-Tier").value'), 'priority');
  await evaluate('document.querySelector("[data-edit-role=fixer]").click(); document.querySelector("[data-edit-role=implementer]").click()');
  assert.equal(await evaluate('document.querySelector("#role-Tier").value'), 'priority', 'role switching retains draft');
  await choose('Model', 'other');
  assert.equal(await evaluate('document.querySelector("[data-role-save]").disabled'), true);
  assert.match(await evaluate('document.querySelector("[data-role-options]").textContent'), /추론.*Fast/);
  assert.equal(await evaluate('document.querySelectorAll("[data-view=agents] img").length'), 0);
  await choose('Model', 'observed-model');
  await evaluate(`roleInvalid='account_not_allowed'; document.querySelector('[data-role-form]').requestSubmit()`);
  await waitFor('document.querySelector("[data-role-validation]").textContent.includes("account_not_allowed")');
  assert.equal(await evaluate('roleCalls.some(([r])=>r==="/api/crew/publish")'), false);
  await evaluate(`roleInvalid=''; roleLost=true; document.querySelector('[data-copy-role=reviewer]').click(); document.querySelector('[data-role-form]').requestSubmit()`);
  await waitFor('!document.querySelector("[data-role-retry]").hidden');
  assert.equal(await evaluate('document.querySelector("[data-role-fields]").disabled'), true);
  await evaluate(`document.querySelector('[data-page=work]').click(); document.querySelector('#task-bearer').value='renewed'; document.querySelector('[data-connect]').requestSubmit(); document.querySelector('[data-page=agents]').click()`);
  await waitFor('!document.querySelector("[data-role-retry]").disabled');
  await evaluate(`roleLost=false; document.querySelector('[data-role-retry]').click()`);
  await waitFor('document.querySelector("[data-role-command]").textContent.includes("저장 완료") && !document.querySelector("[data-role-fields]").disabled');
  assert.equal(await evaluate('JSON.stringify(roleCalls.filter(([r])=>r==="/api/crew/publish")[0][1])===JSON.stringify(roleCalls.filter(([r])=>r==="/api/crew/publish")[1][1])'), true);
  assert.deepEqual(await evaluate('roleConfig.Routes.map(r=>[r.Role,r.Model,r.Effort,r.Tier])'), [['implementer','observed-model','high','priority'],['reviewer','observed-model','high','priority']]);
  assert.deepEqual(await evaluate('roleConfig.Routes.find(r=>r.Role==="reviewer").RequiredCapabilities'), ['text']);
  assert.equal(await evaluate('roleCalls.filter(([r])=>r==="/api/studio/role/validate").some(([,b])=>b.Route.Role==="reviewer")'), true);
  await choose('Effort','medium');
  await evaluate('roleConfig={...roleConfig,Revision:3}; document.querySelector("[data-role-refresh]").click()');
  await waitFor('document.querySelector("[data-role-draft]").textContent.includes("충돌")');
  assert.equal(await evaluate('document.querySelector("#role-Effort").value'), 'medium');
  assert.equal(await evaluate('document.querySelector("[data-role-save]").disabled'), true);
  await evaluate('document.querySelector("[data-role-reset]").click(); roleAccountIssue="catalog_refresh_required"; document.querySelector("[data-role-refresh]").click()');
  await waitFor('document.querySelector("[data-role-options]").textContent.includes("만료")');
  assert.equal(await evaluate('document.querySelector("[data-role-save]").disabled'), true);
  await evaluate('roleAccountIssue="account_access_denied"; document.querySelector("[data-role-refresh]").click()');
  await waitFor('document.querySelector("[data-role-options]").textContent.includes("다시 로그인")');
  await evaluate('roleAccountIssue=""; roleReadonly=true; document.querySelector("[data-role-refresh]").click()');
  await waitFor('document.querySelector("[data-role-current]").textContent.includes("읽기 전용")');
  assert.equal(await evaluate('document.querySelector("[data-role-fields]").disabled'), true);
  await evaluate('roleReadonly=false; roleConfig.Registry.Roles=roleConfig.Registry.Roles.filter(r=>r.ID!=="fixer"); document.querySelector("[data-role-refresh]").click()');
  await waitFor('!document.querySelector("[data-edit-role=fixer]").disabled');
  await evaluate('document.querySelector("[data-edit-role=fixer]").click()');
  assert.equal(await evaluate('document.querySelector("[data-role-fields]").disabled'), true);
  assert.match(await evaluate('document.querySelector("[data-role-requirements]").textContent'), /등록되지/);
  await evaluate('document.querySelector("[data-page=work]").click(); document.querySelector("#task-project").value="foreign"; document.querySelector("#task-bearer").value="fixture"; document.querySelector("[data-connect]").requestSubmit(); document.querySelector("[data-page=agents]").click()');
  assert.match(await evaluate('document.querySelector("[data-role-project]").textContent'), /project/);
  assert.equal(await evaluate('roleCalls.some(([,b])=>b.Project==="foreign")'), false);
  await command('Emulation.setDeviceMetricsOverride', {width:320,height:740,deviceScaleFactor:1,mobile:false});
  assert.equal(await evaluate('document.documentElement.scrollWidth <= innerWidth'), true);
  assert.equal(await evaluate('roleCalls.some(([r])=> /claim|dispatch|approve|settle|observe/.test(r))'), false);
  await evaluate('window.fetch = originalFetch');
  console.log('PASS: agent editor, Fast exact save/copy/retry, unsupported selection, stale draft/catalog, readonly, project isolation and 320px layout');
}
