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
    sessionStorage.setItem('theora.recovery:["role-drafts","project"]', JSON.stringify({drafts:[['fixer',{route:{Role:'fixer',Provider:'openai',Protocol:'codex-oauth',Model:'observed-model',Effort:'high',Tier:'priority',RequiredCapabilities:[]},revision:1,dirty:true}]]}));
    const { mountShell } = await import('/shell.js');
    const { mountTasks } = await import('/tasks.js');
    const { roles } = await import('/role-settings-model.js');
    mountTasks(mountShell(document.querySelector('#app')));
    window.roleCalls = []; window.roleInvalid = ''; window.roleLost = false; window.roleAccountIssue = ''; window.roleCatalogStale = false; window.roleReceipts = {};
    window.roleConfig = { Project: 'project', Revision: 1, Digest: Array(32).fill(1), Registry: { Roles: roles.map(([ID]) => ({ ID })), Agents: [] }, Contracts: [], Routes: [{ Role: 'reviewer', Provider: 'openai', Protocol: 'codex-oauth', Model: 'observed-model', Effort: 'high', Tier: 'priority', RequiredCapabilities: ['text'] }, { Role: 'maestro-conductor', Provider: 'openai', Protocol: 'codex-oauth', Model: 'observed-model', Effort: 'high', Tier: 'priority' }] };
    window.fetch = async (route, options) => {
      if (route === '/api/project/changes/stream') return new Response(new ReadableStream({ start(c) { c.enqueue(new TextEncoder().encode('event: ready\\ndata: {}\\n\\n')); options.signal.addEventListener('abort', () => c.close(), { once: true }); } }), { headers: { 'Content-Type': 'text/event-stream' } });
      const b = JSON.parse(options.body); roleCalls.push([route, b]); let value;
      if (route === '/api/flow/tasks/query') value = { Project: 'project', Goals: [] };
      else if (route === '/api/settings/query') value = { Project: 'project' };
      else if (route.startsWith('/api/studio/accounts/')) return { ok: false, status: 403, json: async () => ({ Error: 'authority_denied' }) };
      else if (route === '/api/studio/role/accounts') value = { Project: 'project', Accounts: [{ ID: 'account-a', Name: 'person@example.test', Provider: 'openai', Protocol: 'codex-oauth', Issue: roleAccountIssue, CatalogStale: roleCatalogStale, CatalogRevision: 'catalog-refreshed', Models: [{ ID: 'observed-model', DisplayName: 'Observed Model', DefaultEffort: 'high', Efforts: ['medium', 'high'], Tiers: ['', 'priority'], TierOptions: [{ ID: 'priority', Name: 'Fast' }] }, { ID: 'gpt-6.1-sol', DisplayName: 'GPT-6.1 Sol', DefaultEffort: 'low', Efforts: ['ultra', 'high', 'medium', 'low', 'max', 'xhigh'], Tiers: ['', 'priority'], TierOptions: [{ ID: 'priority', Name: 'Fast' }] }, { ID: 'other', DisplayName: '<img src=x>', Efforts: ['low'], Tiers: [''] }] }] };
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
  const ready = () => waitFor(`!${field('implementer', 'Model')}.disabled`);
  const publications = () => evaluate('roleCalls.filter(([r])=>r==="/api/crew/publish").length');
  const choose = async (role, key, value, provider = 'openai', protocol = 'codex-oauth') => {
    await ready();
    if (key === 'Tier') {
      await evaluate(`${card(role)}.querySelector('[data-role-tier="${value ? 'fast' : ''}"]').click()`);
    } else {
      const selected = key === 'Model' ? JSON.stringify([provider, protocol, value]) : null;
      await evaluate(`var c=${field(role, key)}; c.value=${key === 'Model' ? JSON.stringify(selected) : `JSON.parse(c.dataset.choices).indexOf(${JSON.stringify(value)})`}; c.dispatchEvent(new Event('change', {bubbles:true}))`);
    }
  };
  await ready();
  assert.equal(await evaluate('document.querySelector("[data-settings-panel=roles]").hidden'), false);
  assert.equal(await evaluate('document.querySelector("h1").textContent'), '설정');
  assert.equal(await evaluate('document.querySelectorAll("[data-role-field=Provider], [data-role-save], [data-role-reset]").length'), 0);
  assert.equal(await evaluate('document.querySelectorAll(".role-fields select").length'), 5);
  assert.equal(await evaluate('document.querySelectorAll(".role-fields input[type=range]").length'), 5);
  assert.equal(await evaluate(`${field('maestro-conductor', 'Model')}.selectedOptions[0].textContent`), 'Observed Model');
  assert.equal(await publications(), 0, 'rendering never publishes');
  assert.equal(await evaluate(`${card('implementer')}.querySelector('[data-role-options]').textContent`), '', 'unconfigured roles do not repeat a support warning');
  assert.equal(await evaluate(`${field('implementer', 'Model')}.options.length`), 5, 'global models include every provider plus the placeholder');
  await evaluate('roleCatalogStale=true; document.querySelector("[data-role-refresh]").click()');
  await waitFor(`${card('maestro-conductor')}.querySelector('[data-role-options]').textContent.includes('오래된')`);
  assert.equal(await evaluate(`${field('maestro-conductor', 'Model')}.disabled`), false);
  await evaluate('roleCatalogStale=false; document.querySelector("[data-role-refresh]").click()');
  await ready();
  await choose('implementer', 'Model', 'gpt-6.1-sol');
  await ready();
  assert.equal(await publications(), 1, 'model selection immediately saves with observed default effort and normal speed');
  assert.deepEqual(await evaluate('roleConfig.Routes.find(r=>r.Role==="implementer")'), { Role: 'implementer', Provider: 'openai', Model: 'gpt-6.1-sol', Protocol: 'codex-oauth', Effort: 'low', RequiredCapabilities: [] });
  assert.equal(await evaluate(`${field('implementer', 'Effort')}.max`), '5');
  assert.deepEqual(await evaluate(`JSON.parse(${field('implementer', 'Effort')}.dataset.choices)`), ['low','medium','high','xhigh','max','ultra']);
  const beforeSlide = await publications();
  await evaluate(`var slider=${field('implementer','Effort')}; slider.value=2; slider.dispatchEvent(new Event('input',{bubbles:true}))`);
  assert.equal(await evaluate(`${card('implementer')}.querySelector('output').textContent`), 'high');
  assert.equal(await publications(), beforeSlide, 'drag previews effort without publishing every input');
  await evaluate(`${field('implementer','Effort')}.dispatchEvent(new Event('change',{bubbles:true}))`);
  await ready();
  assert.equal(await publications(), beforeSlide + 1, 'release saves the selected effort');
  assert.equal(await evaluate(`${field('implementer','Effort')}.getAttribute('aria-valuetext')`), 'high');
  await command('Runtime.evaluate', {expression:`${field('implementer','Effort')}.focus()`});
  await command('Input.dispatchKeyEvent', {type:'keyDown', key:'ArrowRight', code:'ArrowRight', windowsVirtualKeyCode:39});
  await command('Input.dispatchKeyEvent', {type:'keyUp', key:'ArrowRight', code:'ArrowRight', windowsVirtualKeyCode:39});
  await ready();
  assert.equal(await evaluate('roleConfig.Routes.find(r=>r.Role==="implementer").Effort'), 'xhigh', 'keyboard slider selection saves');
  await choose('implementer', 'Tier', 'priority');
  await ready();
  assert.equal(await evaluate('roleConfig.Routes.find(r=>r.Role==="implementer").Tier'), 'priority', 'Fast uses observed wire ID');
  assert.equal(await evaluate(`${card('implementer')}.querySelector('[data-role-tier=fast]').getAttribute('aria-pressed')`), 'true');
  await choose('budget-conductor', 'Model', 'foreign-model', 'another-provider', 'another-protocol');
  await ready();
  assert.equal(await evaluate('roleConfig.Routes.find(r=>r.Role==="budget-conductor").Provider'), 'another-provider', 'model infers its provider');
  assert.equal(await evaluate(`${card('budget-conductor')}.querySelector('.role-speed').hidden`), true, 'speed controls only appear for Codex');
  await choose('implementer', 'Model', 'other');
  await ready();
  assert.equal(await evaluate('roleConfig.Routes.find(r=>r.Role==="implementer").Effort'), 'low', 'explicit model switch selects supported effort');
  assert.equal(await evaluate('Object.hasOwn(roleConfig.Routes.find(r=>r.Role==="implementer"),"Tier")'), false, 'unsupported Fast is reset to normal for the new model');
  assert.equal(await evaluate(`${card('implementer')}.querySelector('[data-role-tier=fast]').disabled`), true);
  assert.equal(await evaluate('document.querySelectorAll("[data-settings-panel=roles] img").length'), 0, 'catalog labels are text');
  // Server rejection preserves the draft across navigation.
  await evaluate('roleInvalid="unsupported_capability"');
  const beforeReject = await publications();
  await choose('implementer', 'Model', 'gpt-6.1-sol');
  await ready();
  assert.equal(await publications(), beforeReject);
  assert.match(await evaluate('document.querySelector("[data-role-validation]").textContent'), /사용할 수 없습니다/);
  await evaluate(`window.roleDraftControl=${field('implementer','Model')}; document.querySelector('[data-settings-tab=general]').click(); document.querySelector('[data-settings-tab=roles]').click()`);
  await ready();
  assert.equal(await evaluate(`${field('implementer','Model')} === roleDraftControl && JSON.parse(roleDraftControl.value)[2] === 'gpt-6.1-sol'`), true);
  await evaluate('document.querySelector("[data-page=work]").click(); document.querySelector("[data-page=settings]").click(); document.querySelector("[data-settings-tab=roles]").click()');
  await ready();
  assert.equal(await evaluate(`JSON.parse(${field('implementer','Model')}.value)[2]`), 'gpt-6.1-sol');
  await evaluate('roleInvalid=""; roleLost=true');
  await choose('implementer', 'Effort', 'high');
  await waitFor('!document.querySelector("[data-role-retry]").hidden');
  assert.equal(await evaluate(`${field('reviewer','Model')}.disabled`), true, 'ambiguous command locks all cards');
  await evaluate(`document.querySelector('[data-page=work]').click(); document.querySelector('#task-bearer').value='renewed'; document.querySelector('[data-connect]').requestSubmit(); document.querySelector('[data-page=settings]').click(); document.querySelector('[data-settings-tab=roles]').click()`);
  await waitFor('!document.querySelector("[data-role-retry]").disabled');
  await evaluate('roleLost=false; document.querySelector("[data-role-retry]").click()');
  await ready();
  assert.equal(await evaluate('JSON.stringify(roleCalls.filter(([r])=>r==="/api/crew/publish").at(-2)[1])===JSON.stringify(roleCalls.filter(([r])=>r==="/api/crew/publish").at(-1)[1])'), true);
  // A rejected draft must be explicitly reapplied after a concurrent revision.
  await evaluate('roleInvalid="unsupported_capability"');
  await choose('implementer', 'Effort', 'max');
  await ready();
  await evaluate('roleInvalid=""; roleConfig={...roleConfig,Revision:roleConfig.Revision+1}; document.querySelector("[data-role-refresh]").click()');
  await waitFor(`${card('implementer')}.querySelector('[data-role-state]').textContent === '충돌'`);
  const beforeReapply = await publications();
  await evaluate(`${card('implementer')}.querySelector('[data-role-reapply]').click()`);
  await ready();
  assert.equal(await publications(), beforeReapply + 1, 'explicit reapply validates and saves without a separate save button');
  assert.equal(await evaluate('roleConfig.Routes.find(r=>r.Role==="implementer").Effort'), 'max');
  await evaluate('roleAccountIssue="catalog_refresh_required"; document.querySelector("[data-role-refresh]").click()');
  await waitFor(`${field('implementer','Model')}.selectedOptions[0].disabled`);
  assert.equal(await evaluate(`${field('implementer','Effort')}.disabled`), true, 'missing catalog cannot grant a slider selection');
  assert.equal(await evaluate(`${card('implementer')}.querySelector('[data-role-options]').textContent`), '', 'missing support does not add the removed notice');
  await evaluate('roleAccountIssue=""; roleConfig.Registry.Roles=roleConfig.Registry.Roles.filter(r=>r.ID!=="fixer"); document.querySelector("[data-role-refresh]").click()');
  await ready();
  assert.equal(await evaluate(`${field('fixer','Model')}.disabled`), true);
  assert.deepEqual(await evaluate('roleConfig.Routes.find(r=>r.Role==="reviewer").RequiredCapabilities'), ['text']);
  const beforeStandard = await publications();
  await evaluate('roleLost=true');
  await choose('maestro-conductor', 'Tier', '');
  await waitFor('!document.querySelector("[data-role-retry]").hidden');
  const standardCommand = await evaluate('roleCalls.filter(([r])=>r==="/api/crew/publish").at(-1)[1]');
  await evaluate('roleLost=false; document.querySelector("[data-role-retry]").click()');
  await ready();
  assert.equal(await publications(), beforeStandard + 2);
  assert.deepEqual(await evaluate('roleCalls.filter(([r])=>r==="/api/crew/publish").at(-1)[1]'), standardCommand);
  assert.equal(await evaluate('Object.hasOwn(roleConfig.Routes.find(r=>r.Role==="maestro-conductor"),"Tier")'), false);
  await choose('budget-conductor', 'Model', 'gpt-6.1-sol');
  await ready();
  await command('Emulation.setDeviceMetricsOverride', {width:1440,height:1000,deviceScaleFactor:1,mobile:false});
  assert.equal(await evaluate(`new Set([...${card('implementer')}.querySelector('.role-fields').children].map(s=>s.getBoundingClientRect().top)).size`), 1, 'three controls share one desktop row');
  if (scratch) {
    const shot = await command('Page.captureScreenshot', {captureBeyondViewport:true});
    await writeFile(path.join(scratch,'settings-roles-desktop.png'), Buffer.from(shot.data,'base64'));
  }
  await command('Emulation.setDeviceMetricsOverride', {width:320,height:740,deviceScaleFactor:1,mobile:false});
  assert.equal(await evaluate('document.documentElement.scrollWidth <= innerWidth'), true);
  if (scratch) {
    const shot = await command('Page.captureScreenshot', {captureBeyondViewport:true});
    await writeFile(path.join(scratch,'settings-roles-mobile.png'), Buffer.from(shot.data,'base64'));
  }
  assert.equal(await evaluate('roleCalls.some(([r])=> /claim|dispatch|approve|settle|observe/.test(r))'), false);
  await evaluate(`(async () => { const {mountShell}=await import('/shell.js'); const {mountTasks}=await import('/tasks.js'); mountTasks(mountShell(document.querySelector('#app'))); })()`);
  assert.equal(await evaluate('document.querySelector("[data-settings-panel]:not([hidden])").dataset.settingsPanel'), 'roles');
  await evaluate('window.fetch=originalFetch');
  console.log('PASS: unified observed models, GPT-6.1 Sol, slider/keyboard and speed auto-save, rejection/replay, conflicts and desktop/mobile layout');
}
