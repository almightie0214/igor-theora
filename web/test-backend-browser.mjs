import assert from 'node:assert/strict';
import { withBackendBrowser } from './backend-browser-driver.mjs';
import { testJourneyBrowser } from './test-journey-browser.mjs';
import { testProductPipelineBrowser } from './test-product-pipeline-browser.mjs';

let raw = '';
for await (const chunk of process.stdin) raw += chunk;
const input = JSON.parse(raw);
const result = await withBackendBrowser(input, async ({ evaluate, wait, command }) => {
  if (input.phase.startsWith('product-')) return testProductPipelineBrowser(input, { evaluate, wait, command });
  if (input.phase === 'journey') return testJourneyBrowser({ evaluate, wait, command });
  const click = selector => evaluate(`document.querySelector(${JSON.stringify(selector)}).click()`);
  const text = selector => evaluate(`document.querySelector(${JSON.stringify(selector)}).textContent`);
  const captureOwner = async route => {
    await evaluate(`(() => {
    const expected = ${JSON.stringify(route)}, original = window.fetch.bind(window);
    window.ownerRecords = [];
    window.fetch = async (...args) => {
      const response = await original(...args);
      if (String(args[0]).endsWith(expected)) window.ownerRecords.push({Command:JSON.parse(args[1].body),Receipt:await response.clone().json()});
      return response;
    };
  })()`);
    await evaluate(`document.querySelector('#task-project').value='project';document.querySelector('#task-bearer').value=${JSON.stringify(input.token)};document.querySelector('[data-connect]').requestSubmit()`);
    await wait('document.querySelector("#task-bearer").value === ""');
  };
  const ownerRecord = () => evaluate('structuredClone(window.ownerRecords.at(-1))');
  if (input.phase === 'run-reader') {
    await wait('!!document.querySelector("[data-task=A] [data-task-detail]")');
    await click('[data-task=A] [data-task-detail]');
    assert.equal(await evaluate('document.querySelector(".detail-area").hidden'), false);
    await click('#run-tab-1');
    await wait('!document.querySelector("[data-run-status]").textContent.includes("불러오는 중")');
    assert.equal(await evaluate('document.querySelector("[data-run], [data-agent], [data-message-control]")'), null);
    await evaluate('window.readerOldDocument=true');
    await command('Page.reload');
    await wait('!!document.querySelector("[data-connect]") && !window.readerOldDocument');
    await evaluate(`document.querySelector('#task-project').value='project'; document.querySelector('#task-bearer').value=${JSON.stringify(input.token)}; document.querySelector('[data-connect]').requestSubmit()`);
    await wait('!!document.querySelector("[data-task=A] [data-task-detail]")');
    await click('[data-task=A] [data-task-detail]'); await click('#run-tab-1');
    await wait('!document.querySelector("[data-run-status]").textContent.includes("불러오는 중")');
    return {};
  }
  if (input.phase === 'execution-defaults') {
    const policy = () => evaluate(`(async () => { const {createAPI} = await import('/tasks-model.js'); return createAPI(${JSON.stringify(input.token)})('/api/flow/policy/query', {Project:'project'}); })()`);
    await click('[data-page=settings]'); await click('[data-settings-tab=execution]');
    await wait('!document.querySelector("[data-settings-refresh]").disabled');
    if (input.readOnly) {
      await wait('document.querySelector("[data-settings-authority]").textContent.includes("읽기 전용")');
      assert.equal(await evaluate('document.querySelector("[data-policy-fields]").disabled'), true);
      return { policy: await policy() };
    }
    await wait('!document.querySelector("[data-policy-fields]").disabled');
    assert.equal(await evaluate('document.querySelector("#policy-concurrency").value'), '1');
    await evaluate('document.querySelector("[data-policy-form]").requestSubmit()');
    await wait('document.querySelector("[data-settings-command]").textContent.includes("저장됨") && !document.querySelector("[data-policy-fields]").disabled');
    const receipt = await policy();
    const {Project, CommandID, Limits, Reason} = receipt;
    return { policy: {payload:{Project, CommandID, ExpectedRevision:receipt.Revision-1, Limits, Reason}, receipt} };
  }
  if (input.phase === 'configure') {
    await evaluate(`document.querySelector('.task-intake').open = true; document.querySelector('#task-draft').value = ${JSON.stringify(JSON.stringify(input.publish))}; document.querySelector('[data-publish]').requestSubmit(); document.querySelector('[data-publish]').requestSubmit()`);
    await wait('document.querySelector("[data-command]").textContent.includes("저장됨") && document.querySelectorAll("[data-task]").length === 2');
    const identities = await evaluate('[...document.querySelectorAll("[data-task]")].map(button => button.dataset.task).sort()');
    await click('[data-mode=graph]');
    assert.deepEqual(await evaluate('[...document.querySelectorAll("[data-task]")].map(button => button.dataset.task).sort()'), identities);
    await click('[data-task=A] [data-task-detail]');
    assert.equal(await evaluate('document.querySelector(".detail-area").hidden'), false);
    await click('[data-mode=list]');
    assert.equal(await evaluate('document.querySelector(".detail-area").hidden'), false);
    await click('[data-page=settings]'); await click('[data-settings-tab=execution]'); await click('[data-settings-refresh]');
    await wait('!document.querySelector("[data-policy-fields]").disabled');
    await evaluate(`document.querySelector('#policy-concurrency').value = '2'; document.querySelector('#policy-concurrency').dispatchEvent(new Event('input')); document.querySelector('[data-policy-form]').requestSubmit()`);
    await wait('document.querySelector("[data-settings-command]").textContent.includes("저장됨") && !document.querySelector("[data-policy-fields]").disabled');
    const receipt = await evaluate(`(async () => { const {createAPI} = await import('/tasks-model.js'); return createAPI(${JSON.stringify(input.token)})('/api/flow/policy/query', {Project:'project'}); })()`);
    assert.equal(receipt.Revision, 1);
    assert.equal(receipt.Limits.Concurrency, 2);
    const {Project, CommandID, Limits, Reason} = receipt;
    const policy = {payload: {Project, CommandID, ExpectedRevision: 0, Limits, Reason}, receipt};
    await captureOwner('/api/execution/control/start');
    await click('[data-page=work]');
    await wait('!!document.querySelector("[data-scope-control=project] [data-scope-start]") && !document.querySelector("[data-scope-control=project] [data-scope-start]").disabled');
    await click('[data-scope-control=project] [data-scope-start]');
    await wait('window.ownerRecords.length === 1');
    const scope = await ownerRecord();
    return { policy, scope };
  }
  if (input.phase === 'message') {
    await captureOwner('/api/flow/control');
    await wait('!!document.querySelector("[data-scope-control=project] [data-scope-pause]") && !document.querySelector("[data-scope-control=project] [data-scope-pause]").disabled');
    await click('[data-scope-control=project] [data-scope-pause]');
    await wait('window.ownerRecords.length === 1');
    return { pause: await ownerRecord() };
  }
  await wait('document.querySelector("[data-scope-control=project] [data-scope-pause]")?.textContent.includes("재개")');
  assert.match(await text('[data-scope-control=project]'), /이전 효과\/usage 미확정/);
  await click('[data-page=settings]'); await click('[data-settings-tab=execution]'); await click('[data-settings-refresh]');
  await wait('document.querySelector("[data-policy-current]").textContent.includes("현재 설정") && !document.querySelector("[data-policy-fields]").disabled');
  await command('Emulation.setDeviceMetricsOverride', { width: 320, height: 740, deviceScaleFactor: 1, mobile: false });
  assert.equal(await evaluate('document.documentElement.scrollWidth <= innerWidth'), true);
  return { reconnected: true };
});
process.stdout.write(JSON.stringify(result));
