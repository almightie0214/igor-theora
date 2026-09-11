import assert from 'node:assert/strict';
import { writeFile } from 'node:fs/promises';
import path from 'node:path';

export async function testSettingsBrowser(evaluate, command, scratch = process.env.TASK_TMP) {
  const wait = async expression => {
    for (let i = 0; i < 100; i++) {
      if (await evaluate(expression)) return;
      await new Promise(resolve => setTimeout(resolve, 20));
    }
    assert.fail(`Timed out: ${expression}`);
  };
  const shot = async name => {
    const image = await command('Page.captureScreenshot', { captureBeyondViewport: true });
    await writeFile(path.join(scratch, `execution-${name}.png`), Buffer.from(image.data, 'base64'));
  };
  await command('Emulation.setDeviceMetricsOverride', { width: 1440, height: 1000, deviceScaleFactor: 1, mobile: false });
  await evaluate(`(async () => {
    const { mountShell } = await import('/shell.js');
    const { mountProjectSettings } = await import('/project-settings.js');
    const shell = mountShell(document.querySelector('#app'));
    shell.navigate('settings'); shell.settings('execution');
    window.settingsCalls = []; window.settingsFailure = ''; window.settingsMutable = true;
    window.settingsDefaults = { Concurrency: 1, Budget: { MaxSteps:null, InputTokens:null, OutputTokens:null, ReasoningTokens:null, CostMicros:null, WallMilliseconds:3600000 } };
    window.settingsPolicy = { Project:'project', Revision:0 };
    window.settingsCrew = {Concurrency:3,Budget:{}}; window.settingsProject = {Concurrency:2,Budget:{WallMilliseconds:7200000}};
    const api = async (route, body) => {
      settingsCalls.push([route, structuredClone(body)]);
      if (route === '/api/settings/query') {
        if (settingsFailure === 'query') throw Error('offline');
        return { Project:'project', Principal:'private-operator', AuthorityRevision:'authority-secret-id', Mutations:settingsMutable, Defaults:structuredClone(settingsDefaults), CrewCeiling:structuredClone(settingsCrew), ProjectCeiling:structuredClone(settingsProject) };
      }
      if (route === '/api/flow/policy/query') return structuredClone(settingsPolicy);
      if (route === '/api/studio/profiles/query') return [];
      if (route !== '/api/flow/policy') throw Error('unexpected route');
      if (settingsFailure === 'denied') throw Object.assign(Error('authority_denied'), {definitive:true});
      const receipt = { ...structuredClone(body), Revision:body.ExpectedRevision+1, Digest:Array(32).fill(7) };
      settingsPolicy = receipt;
      if (settingsFailure === 'lost') throw Error('reply lost');
      return structuredClone(receipt);
    };
    window.settingsView = mountProjectSettings(shell); settingsView.connect('project', api); await settingsView.refresh();
  })()`);
  await wait('!document.querySelector("[data-policy-fields]").disabled');
  assert.equal(await evaluate('document.querySelector("#policy-concurrency").value'), '1');
  assert.equal(await evaluate('document.querySelector("[data-policy-time]").hidden'), true);
  const normal = await evaluate('document.querySelector("[data-view=settings]").innerText');
  assert.match(normal, /1시간/);
  assert.doesNotMatch(normal, /private-operator|authority-secret-id|micros|milliseconds|revision|command|JSON/);
  await shot('normal');
  await evaluate('document.querySelector("[data-policy-form]").requestSubmit()');
  await wait('settingsPolicy.Revision === 1 && !document.querySelector("[data-policy-fields]").disabled');
  assert.equal(await evaluate('settingsPolicy.Limits.Budget.MaxSteps'), null);
  assert.equal(await evaluate('settingsPolicy.Limits.Budget.WallMilliseconds'), 3600000);
  await evaluate(`document.querySelector('#policy-time-mode').value='custom'; document.querySelector('#policy-time-mode').dispatchEvent(new Event('input',{bubbles:true})); document.querySelector('#policy-time-value').value='1.25'; document.querySelector('#policy-time-unit').value='hours'; document.querySelector('[data-policy-form]').requestSubmit()`);
  await wait('settingsPolicy.Revision === 2 && !document.querySelector("[data-policy-fields]").disabled');
  assert.equal(await evaluate('settingsPolicy.Limits.Budget.WallMilliseconds'), 4500000);
  assert.match(await evaluate('document.querySelector("#policy-time-mode").options[0].textContent'), /1시간/);
  assert.match(await evaluate('document.querySelector("[data-policy-ceiling]").textContent'), /시간 상한: 2시간/);
  await evaluate(`document.querySelector('#policy-concurrency').value='2'; document.querySelector('#policy-concurrency').dispatchEvent(new Event('input',{bubbles:true})); settingsPolicy={...settingsPolicy,Revision:3}; settingsView.refresh()`);
  await wait('document.querySelector("[data-policy-draft-status]").textContent.includes("충돌")');
  assert.equal(await evaluate('document.querySelector("#policy-concurrency").value'), '2');
  assert.equal(await evaluate('document.querySelector("[data-policy-save]").disabled'), true);
  await evaluate('document.querySelector("[data-policy-reset]").click()');
  assert.equal(await evaluate('document.querySelector("#policy-concurrency").value'), '1');
  await evaluate(`settingsFailure='lost'; document.querySelector('[data-policy-form]').requestSubmit()`);
  await wait('!document.querySelector("[data-settings-retry]").hidden');
  await shot('uncertain');
  const original = await evaluate('settingsCalls.filter(([r])=>r==="/api/flow/policy").at(-1)[1]');
  await evaluate(`settingsFailure=''; document.querySelector('[data-settings-retry]').click()`);
  await wait('document.querySelector("[data-settings-retry]").hidden');
  assert.deepEqual(await evaluate('settingsCalls.filter(([r])=>r==="/api/flow/policy").at(-1)[1]'), original);
  await evaluate(`settingsFailure='denied'; document.querySelector('[data-policy-form]').requestSubmit()`);
  await wait('document.querySelector("[data-settings-command]").textContent.includes("저장하지 못")');
  await shot('rejected');
  await evaluate(`settingsFailure=''; settingsMutable=false; settingsView.refresh()`);
  await wait('document.querySelector("[data-settings-authority]").textContent.includes("읽기 전용")');
  assert.equal(await evaluate('document.querySelector("[data-policy-fields]").disabled'), true);
  await shot('readonly');
  await evaluate(`settingsFailure='query'; settingsView.refresh()`);
  await wait('document.querySelector("[data-settings-freshness]").textContent.includes("불러오지 못")');
  await shot('error');
  await evaluate(`settingsFailure=''; settingsMutable=true; settingsPolicy.Limits.Budget.InputTokens=0; settingsView.refresh()`);
  await wait('document.querySelector("[data-policy-support]").textContent.includes("차단")');
  await shot('unsupported');
  for (const value of [0, 7]) {
    await evaluate(`settingsPolicy.Limits.Budget = {...settingsDefaults.Budget, MaxSteps:${value}, InputTokens:${value}, OutputTokens:${value}, ReasoningTokens:${value}, CostMicros:${value}}; settingsView.refresh()`);
    await wait('!document.querySelector("[data-policy-fields]").disabled');
    await evaluate('document.querySelector("[data-policy-default]").click()');
    assert.equal(await evaluate('document.querySelector("[data-policy-defaults]").hidden'), false);
    if (value === 7) {
      await evaluate('document.querySelector("#policy-concurrency").value="2"; document.querySelector("#policy-concurrency").dispatchEvent(new Event("input", {bubbles:true}))');
      await evaluate('document.querySelector("#policy-time-mode").value="custom"; document.querySelector("#policy-time-mode").dispatchEvent(new Event("input", {bubbles:true})); document.querySelector("#policy-time-value").value="2"; document.querySelector("#policy-time-unit").value="hours"; document.querySelector("#policy-time-value").dispatchEvent(new Event("input", {bubbles:true}))');
      assert.equal(await evaluate('document.querySelector("[data-policy-defaults]").hidden'), true, 'manual edits must not retain a stale proposed-default summary');
    }
    const revision = await evaluate('settingsPolicy.Revision');
    await evaluate('document.querySelector("[data-policy-form]").requestSubmit()');
    await wait(`settingsPolicy.Revision === ${revision + 1} && !document.querySelector("[data-policy-fields]").disabled`);
    assert.equal(await evaluate('settingsPolicy.Limits.Concurrency'), value === 7 ? 2 : 1);
    assert.equal(await evaluate('settingsPolicy.Limits.Budget.WallMilliseconds'), value === 7 ? 7200000 : 3600000);
    for (const key of ['MaxSteps','InputTokens','OutputTokens','ReasoningTokens','CostMicros']) assert.equal(await evaluate(`settingsPolicy.Limits.Budget.${key}`), value);
  }
  for (const source of ['settingsCrew', 'settingsProject']) for (const key of ['InputTokens','OutputTokens','ReasoningTokens','CostMicros']) for (const value of [0,7]) {
    await evaluate(`settingsPolicy.Limits.Budget = structuredClone(settingsDefaults.Budget); settingsCrew.Budget={}; settingsProject.Budget={WallMilliseconds:7200000}; ${source}.Budget.${key}=${value}; settingsView.refresh()`);
    await wait('!document.querySelector("[data-policy-fields]").disabled');
    const warning = await evaluate('document.querySelector("[data-policy-support]").innerText');
    assert.match(warning, /차단/); assert.match(warning, source === 'settingsCrew' ? /에이전트 권한 상한/ : /프로젝트 권한 상한/);
  }
  await shot('authority-cap');
  await command('Emulation.setDeviceMetricsOverride', { width:320,height:900,deviceScaleFactor:1,mobile:false });
  assert.equal(await evaluate('document.documentElement.scrollWidth <= innerWidth'), true);
  await shot('narrow');
  assert.equal(await evaluate('settingsCalls.some(([r])=>/claim|dispatch|settle|cancel/.test(r))'), false);
  console.log('PASS: browser default save, units, conflicts, exact uncertain retry, errors, readonly, unsupported limits and screenshots');
}
