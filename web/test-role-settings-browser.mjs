import assert from 'node:assert/strict';
import { writeFile } from 'node:fs/promises';
import path from 'node:path';

export async function testRoleSettingsBrowser(evaluate, command, scratch) {
  const waitFor = async expression => {
    for (let i = 0; i < 100; i++) {
      if (await evaluate(expression)) return;
      await new Promise(resolve => setTimeout(resolve, 20));
    }
    assert.fail(`Timed out: ${expression}: ${await evaluate('document.querySelector("[data-role-error]")?.textContent')}`);
  };
  await evaluate(`(async () => {
    sessionStorage.clear();
    const { mountShell } = await import('/shell.js');
    const { mountTasks } = await import('/tasks.js');
    const { roles } = await import('/role-settings-model.js');
    mountTasks(mountShell(document.querySelector('#app')));
    window.roleCalls = []; window.roleInvalid = ''; window.roleLost = false; window.roleReadonly = false; window.roleAccountIssue = ''; window.roleCatalogStale = false; window.roleReceipts = {};
    window.roleConfig = { Project: 'project', Revision: 1, Digest: Array(32).fill(1), Registry: { Roles: roles.map(([ID]) => ({ ID })), Agents: [] }, Contracts: [], Routes: [{ Role: 'reviewer', Provider: 'openai', Protocol: 'codex-oauth', Model: 'observed-model', Effort: 'high', Tier: 'priority', RequiredCapabilities: ['text'] }, { Role: 'maestro-conductor', Provider: 'openai', Protocol: 'codex-oauth', Model: 'observed-model', Effort: 'high', Tier: 'priority' }] };
    window.fetch = async (route, options) => {
      const b = JSON.parse(options.body); roleCalls.push([route, b]); let value;
      if (route === '/api/flow/tasks/query') value = { Project: 'project', Goals: [] };
      else if (route === '/api/settings/query') value = { Project: 'project', Mutations: !roleReadonly };
      else if (route.startsWith('/api/studio/accounts/')) return { ok: false, status: 403, json: async () => ({ Error: 'authority_denied' }) };
      else if (route === '/api/studio/role/accounts') value = { Project: 'project', Accounts: [{ ID: 'account-a', Name: 'person@example.test', Provider: 'openai', Protocol: 'codex-oauth', Issue: roleAccountIssue, CatalogStale: roleCatalogStale, CatalogRevision: 'catalog-refreshed', Models: [{ ID: 'observed-model', DisplayName: 'Observed Model', Efforts: ['medium', 'high'], Tiers: ['', 'priority'], TierOptions: [{ ID: 'priority', Name: 'Fast' }] }, { ID: 'other', DisplayName: '<img src=x>', Efforts: ['low'], Tiers: [''] }] }] };
      else if (route === '/api/crew/current') value = roleConfig;
      else if (route === '/api/studio/role/validate') value = { ...b, Valid: !roleInvalid, Issues: roleInvalid ? [{ Code: roleInvalid }] : [], Catalogs: [] };
      else if (route === '/api/crew/publish') {
        value = roleReceipts[b.Command] ??= { Project: b.Project, Revision: b.ExpectedRevision + 1, Digest: Array(32).fill(2), Registry: b.Registry, Contracts: b.Contracts, Routes: b.Routes };
        roleConfig = value;
        if (roleLost) throw new Error('reply lost');
      } else throw new Error('unavailable fixture route');
      if (route === '/api/studio/role/accounts') value.Accounts.push({ ...structuredClone(value.Accounts[0]), ID: 'account-b' }, { ID: 'foreign', Provider: 'another-provider', Protocol: 'another-protocol', CatalogRevision: 'other-catalog', Models: [{ ID: 'foreign-model', Efforts: ['low'], Tiers: [''] }] });
      if (route === '/api/studio/role/validate' && value.Route.Tier === '') {
        value = structuredClone(value); delete value.Route.Tier;
      }
      return { ok: true, json: async () => structuredClone(value) };
    };
    document.querySelector('#task-project').value = 'project'; document.querySelector('#task-bearer').value = 'memory-only';
    document.querySelector('[data-connect]').requestSubmit(); document.querySelector('[data-page=settings]').click(); document.querySelector('[data-settings-tab=roles]').click();
  })()`);
  const field = (role, key) => `document.querySelector('#role-${role}-${key}')`;
  const card = role => `document.querySelector('[data-role-card="${role}"]')`;
  const choose = async (role, key, value) => {
    await waitFor(`!${field(role, key)}.disabled`);
    await evaluate(`var c=${field(role, key)}; c.value=${JSON.stringify(value)}; c.dispatchEvent(new Event('change', {bubbles:true}))`);
  };
  const ready = () => waitFor(`!${field('implementer', 'Provider')}.disabled`);
  const publications = () => evaluate('roleCalls.filter(([r])=>r==="/api/crew/publish").length');
  await ready();
  assert.equal(await evaluate('document.querySelector("[data-settings-panel=roles]").hidden'), false);
  assert.equal(await evaluate('document.querySelector("[data-page=agents], [data-view=agents]")'), null);
  assert.equal(await evaluate('document.querySelector(".primarynav [aria-current=page]").dataset.page'), 'settings');
  assert.equal(await evaluate('document.querySelector("h1").textContent'), '설정');
  assert.equal(await evaluate('document.querySelector(".settingsnav [aria-current=page]").dataset.settingsTab'), 'roles');
  assert.equal(await evaluate('document.activeElement.dataset.settingsPanel'), 'roles');
  assert.equal(await evaluate('document.querySelectorAll("[data-edit-role], #role-mode, #role-accounts, #role-pool, [data-role-form]").length'), 0);
  assert.equal(await evaluate('document.querySelectorAll(".role-fields select").length'), 20);
  assert.equal(await evaluate('document.querySelector("[data-role-card=budget-conductor] header p").textContent'), '작업 예산 산정');
  assert.equal(await evaluate(`${field('maestro-conductor', 'Model')}.selectedOptions[0].textContent`), 'Observed Model');
  assert.equal(await publications(), 0, 'rendering never publishes');
  assert.equal(await evaluate('document.querySelector("[data-role-card=maestro-conductor] [data-role-options]").textContent'), '', 'supported global account makes the model available');
  await evaluate('roleCatalogStale=true; document.querySelector("[data-role-refresh]").click()');
  await waitFor(`${card('maestro-conductor')}.querySelector('[data-role-options]').textContent.includes('오래된')`);
  assert.equal(await evaluate(`${field('maestro-conductor', 'Model')}.disabled`), false, 'age alone does not disable a supported model');
  await evaluate('roleCatalogStale=false; document.querySelector("[data-role-refresh]").click()');
  await ready();
  await choose('implementer', 'Provider', 'openai');
  assert.equal(await evaluate(`${field('implementer', 'Model')}.querySelector('option[value="foreign-model"]')`), null, 'provider choices isolate models');
  await choose('implementer', 'Model', 'observed-model');
  await choose('implementer', 'Tier', 'priority');
  assert.equal(await publications(), 0, 'incomplete combinations are not saved');
  await choose('implementer', 'Effort', 'high');
  await ready();
  assert.equal(await publications(), 1, 'valid dropdown change auto-saves');
  assert.deepEqual(await evaluate('roleConfig.Routes.find(r=>r.Role==="implementer")'), { Role: 'implementer', Provider: 'openai', Model: 'observed-model', Protocol: 'codex-oauth', Effort: 'high', Tier: 'priority', RequiredCapabilities: [] });
  await choose('budget-conductor', 'Provider', 'openai');
  await choose('budget-conductor', 'Model', 'observed-model');
  await choose('budget-conductor', 'Effort', 'medium');
  await ready();
  assert.equal(await publications(), 2, 'budget conductor dropdown change auto-saves');
  assert.equal(await evaluate('roleConfig.Routes.find(r=>r.Role==="budget-conductor").Model'), 'observed-model');
  await choose('maestro-conductor', 'Effort', 'medium');
  await ready();
  assert.equal(await evaluate(`${card('maestro-conductor')}.querySelector('[data-role-options]').textContent`), '', 'explicit edit saves the supported global route');
  await choose('implementer', 'Model', 'other');
  assert.equal(await publications(), 3, 'unsupported effort and Fast cannot silently change');
  assert.equal(await evaluate(`${field('implementer', 'Effort')}.value`), 'high');
  assert.equal(await evaluate(`${field('implementer', 'Tier')}.value`), 'priority');
  await evaluate(`window.roleDraftControl = ${field('implementer', 'Model')}; document.querySelector('[data-settings-tab=general]').click(); document.querySelector('[data-settings-tab=roles]').click()`);
  await ready();
  assert.equal(await evaluate(`${field('implementer', 'Model')} === roleDraftControl && roleDraftControl.value === 'other'`), true, 'settings tabs preserve the editor and draft');
  assert.equal(await evaluate('document.querySelectorAll("[data-settings-panel=roles] img").length'), 0);
  await evaluate('document.querySelector("[data-page=work]").click(); document.querySelector("[data-page=settings]").click(); document.querySelector("[data-settings-tab=roles]").click()');
  await ready();
  assert.equal(await evaluate(`${field('implementer', 'Model')}.value`), 'other', 'navigation preserves draft');
  // Server-side rejection preserves the draft without publishing.
  await evaluate('roleInvalid="unsupported_capability"');
  await choose('implementer', 'Model', 'observed-model');
  await ready();
  assert.equal(await publications(), 3);
  assert.match(await evaluate('document.querySelector("[data-role-validation]").textContent'), /사용할 수 없습니다/);
  await evaluate(`roleInvalid=''; roleLost=true; ${card('implementer')}.querySelector('[data-role-save]').click()`);
  await waitFor('!document.querySelector("[data-role-retry]").hidden');
  assert.equal(await evaluate(`${field('reviewer', 'Provider')}.disabled`), true, 'ambiguous command locks all cards');
  await evaluate(`document.querySelector('[data-page=work]').click(); document.querySelector('#task-bearer').value='renewed'; document.querySelector('[data-connect]').requestSubmit(); document.querySelector('[data-page=settings]').click(); document.querySelector('[data-settings-tab=roles]').click()`);
  await waitFor('!document.querySelector("[data-role-retry]").disabled');
  await evaluate(`roleLost=false; document.querySelector('[data-role-retry]').click()`);
  await ready();
  assert.equal(await evaluate('JSON.stringify(roleCalls.filter(([r])=>r==="/api/crew/publish").at(-2)[1])===JSON.stringify(roleCalls.filter(([r])=>r==="/api/crew/publish").at(-1)[1])'), true);
  await choose('implementer', 'Model', 'other');
  await evaluate('roleConfig={...roleConfig,Revision:roleConfig.Revision+1}; document.querySelector("[data-role-refresh]").click()');
  await waitFor(`${card('implementer')}.querySelector('[data-role-state]').textContent === '충돌'`);
  assert.equal(await evaluate(`${card('implementer')}.querySelector('[data-role-save]').disabled`), true);
  const beforeReapply = await publications();
  await evaluate(`${card('implementer')}.querySelector('[data-role-reapply]').click()`);
  assert.equal(await publications(), beforeReapply, 'reapply does not grant save');
  await evaluate(`${card('implementer')}.querySelector('[data-role-reset]').click()`);
  await evaluate('roleAccountIssue="catalog_refresh_required"; document.querySelector("[data-role-refresh]").click()');
  await waitFor(`${card('implementer')}.querySelector('[data-role-options]').textContent.includes('지원')`);
  assert.equal(await evaluate(`${field('implementer', 'Model')}.selectedOptions[0].disabled`), true);
  await evaluate('roleAccountIssue=""; roleReadonly=true; document.querySelector("[data-role-refresh]").click()');
  await waitFor('document.querySelector("[data-role-current]").textContent.includes("읽기 전용")');
  assert.equal(await evaluate(`${field('implementer', 'Provider')}.disabled`), true);
  await evaluate('roleReadonly=false; roleConfig.Registry.Roles=roleConfig.Registry.Roles.filter(r=>r.ID!=="fixer"); document.querySelector("[data-role-refresh]").click()');
  await ready();
  assert.equal(await evaluate(`${field('fixer', 'Provider')}.disabled`), true);
  assert.deepEqual(await evaluate('roleConfig.Routes.find(r=>r.Role==="reviewer").RequiredCapabilities'), ['text']);
  const beforeStandard = await publications();
  await evaluate('roleLost = true');
  await choose('maestro-conductor', 'Tier', '');
  await waitFor('!document.querySelector("[data-role-retry]").hidden');
  const standardCommand = await evaluate('roleCalls.filter(([r])=>r==="/api/crew/publish").at(-1)[1]');
  await evaluate('roleLost = false; document.querySelector("[data-role-retry]").click()');
  await ready();
  assert.equal(await publications(), beforeStandard + 2, 'Fast to Standard saves and retries with owner JSON serialization');
  assert.deepEqual(await evaluate('roleCalls.filter(([r])=>r==="/api/crew/publish").at(-1)[1]'), standardCommand);
  assert.equal(await evaluate('Object.hasOwn(roleConfig.Routes.find(r=>r.Role==="maestro-conductor"), "Tier")'), false);
  await command('Emulation.setDeviceMetricsOverride', { width:1440, height:1000, deviceScaleFactor:1, mobile:false });
  assert.equal(await evaluate(`new Set([...${card('implementer')}.querySelectorAll('select')].map(s=>s.getBoundingClientRect().top)).size`), 1, 'four controls share one desktop row');
  if (scratch) {
    const shot = await command('Page.captureScreenshot', { captureBeyondViewport:true });
    await writeFile(path.join(scratch, 'settings-roles-desktop.png'), Buffer.from(shot.data, 'base64'));
  }
  await command('Emulation.setDeviceMetricsOverride', { width:320, height:740, deviceScaleFactor:1, mobile:false });
  assert.equal(await evaluate('document.documentElement.scrollWidth <= innerWidth'), true);
  if (scratch) {
    const shot = await command('Page.captureScreenshot', { captureBeyondViewport:true });
    await writeFile(path.join(scratch, 'settings-roles-mobile.png'), Buffer.from(shot.data, 'base64'));
  }
  assert.equal(await evaluate('roleCalls.some(([r])=> /claim|dispatch|approve|settle|observe/.test(r))'), false);
  await evaluate(`(async () => { const { mountShell } = await import('/shell.js'); const { mountTasks } = await import('/tasks.js'); mountTasks(mountShell(document.querySelector('#app'))); })()`);
  assert.equal(await evaluate('document.querySelector(".primarynav [aria-current=page]").dataset.page'), 'settings');
  assert.equal(await evaluate('document.querySelector("[data-settings-panel]:not([hidden])").dataset.settingsPanel'), 'roles', 'remount restores the nested settings location');
  await evaluate('window.fetch = originalFetch');
  console.log('PASS: inline dropdown auto-save, global accounts, provider filtering, rejection/replay, stale drafts, readonly and desktop/mobile layout');
}
