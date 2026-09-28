import assert from 'node:assert/strict';
import { preparePolicyFixture, queryPolicyFixture, pauseAdmissionFixture } from './backend-policy-fixture.mjs';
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
    await click('[data-page=settings]');
    assert.equal(await evaluate('document.querySelector("[data-settings-tab=execution], [data-policy-form]")'), null);
    return { policy: await preparePolicyFixture(evaluate, input) };
  }
  if (input.phase === 'execution-defaults-reconnect') return { policy: await queryPolicyFixture(evaluate, input) };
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
    const policy = await preparePolicyFixture(evaluate, input);
    assert.equal(policy.receipt.Revision, 1);
    assert.equal('Concurrency' in policy.receipt.Limits, false);
    await captureOwner('/api/execution/control/start');
    await click('[data-page=work]');
    await wait('!!document.querySelector("[data-scope-control=project] [data-scope-start]") && !document.querySelector("[data-scope-control=project] [data-scope-start]").disabled');
    await click('[data-scope-control=project] [data-scope-start]');
    await wait('window.ownerRecords.length === 1');
    const scope = await ownerRecord();
    return { policy, scope };
  }
  if (input.phase === 'message') return { pause: await pauseAdmissionFixture(evaluate, input) };
  await wait('!!document.querySelector("[data-scope-control=project] [data-scope-resume]")');
  assert.equal(await evaluate('document.querySelector("[data-scope-pause], [data-policy-form]")'), null);
  await click('[data-page=settings]');
  await command('Emulation.setDeviceMetricsOverride', { width: 320, height: 740, deviceScaleFactor: 1, mobile: false });
  assert.equal(await evaluate('document.documentElement.scrollWidth <= innerWidth'), true);
  return { reconnected: true };
});
process.stdout.write(JSON.stringify(result));
