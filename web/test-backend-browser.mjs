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
  const record = selector => evaluate(`JSON.parse(document.querySelector(${JSON.stringify(selector)}).textContent)`);
  if (input.phase === 'run-reader') {
    await wait('!!document.querySelector("[data-task=A] [data-task-detail]")');
    await click('[data-task=A] [data-task-detail]');
    await wait(`document.querySelector('[data-agent]')?.value === ${JSON.stringify(input.agent)} && !document.querySelector('[data-agent]').disabled`);
    assert.equal(await evaluate('document.querySelector("[data-run]").value'), input.run);
    assert.match(await text('[data-current-summary]'), /현재 작업/);
    await click('#run-tab-1');
    await evaluate('var body=document.querySelector("[data-message-control=body]"); body.value="reader acceptance note"; body.dispatchEvent(new Event("input")); document.querySelector("[data-message-control=submit]").click()');
    await wait('document.querySelector("[data-panel]").textContent.includes("전달 대기")');
    await evaluate('window.readerOldDocument=true');
    await command('Page.reload');
    await wait('!!document.querySelector("[data-connect]") && !window.readerOldDocument');
    await evaluate(`document.querySelector('#task-project').value='project'; document.querySelector('#task-bearer').value=${JSON.stringify(input.token)}; document.querySelector('[data-connect]').requestSubmit()`);
    await wait(`document.querySelector('[data-agent]')?.value === ${JSON.stringify(input.agent)} && !document.querySelector('[data-agent]').disabled`);
    await evaluate('[...document.querySelectorAll("[data-panel] button")].find(b=>b.textContent.startsWith("메시지 새로고침")).click()');
    await wait('document.querySelector("[data-panel]").textContent.includes("전달 대기")');
    assert.equal(await evaluate('document.querySelector("[data-run]").value'), input.run);
    assert.doesNotMatch(await text('[data-panel]'), /전달 완료/);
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
    assert.equal(await evaluate('document.querySelector("[data-task=A]").dataset.relation'), 'current');
    await click('[data-page=settings]'); await click('[data-settings-tab=execution]'); await click('[data-settings-refresh]');
    await wait('!document.querySelector("[data-policy-fields]").disabled');
    await evaluate(`document.querySelector('#policy-concurrency').value = '2'; document.querySelector('#policy-concurrency').dispatchEvent(new Event('input')); document.querySelector('[data-policy-form]').requestSubmit()`);
    await wait('document.querySelector("[data-settings-command]").textContent.includes("저장됨") && !document.querySelector("[data-policy-fields]").disabled');
    const receipt = await evaluate(`(async () => { const {createAPI} = await import('/tasks-model.js'); return createAPI(${JSON.stringify(input.token)})('/api/flow/policy/query', {Project:'project'}); })()`);
    assert.equal(receipt.Revision, 1);
    assert.equal(receipt.Limits.Concurrency, 2);
    const {Project, CommandID, Limits, Reason} = receipt;
    const policy = {payload: {Project, CommandID, ExpectedRevision: 0, Limits, Reason}, receipt};
    await click('[data-page=work]'); await click('[data-task=A] [data-endpoint-check]'); await click('[data-scope-preview]');
    await wait('!document.querySelector("[data-scope-approve]").disabled');
    assert.match(await text('[data-scope-preview-evidence]'), /branch만 실행/);
    await click('[data-scope-approve]');
    await wait('document.querySelector("[data-scope-command]").textContent.includes("저장됨") && document.querySelector("[data-scope-active]").textContent.includes("승인된 실행 범위")');
    const scope = await record('[data-scope-command-json]');
    return { policy, scope };
  }
  await wait('document.querySelectorAll("[data-task]").length === 2');
  await click('[data-task=A] [data-task-detail]');
  await wait('document.querySelector("[data-run]")?.options.length >= 2');
  await evaluate(`document.querySelector('[data-run]').value = ${JSON.stringify(input.run)}; document.querySelector('[data-run]').dispatchEvent(new Event('change'))`);
  await wait('!document.querySelector("[data-agent]").disabled');
  await evaluate(`document.querySelector('[data-agent]').value = ${JSON.stringify(input.agent)}; document.querySelector('[data-agent]').dispatchEvent(new Event('change'))`);
  await wait('!document.querySelector("[data-agent]").disabled');
  await click('#run-tab-3');
  await wait(`document.querySelector('[data-panel]').textContent.includes(${JSON.stringify(input.agent)})`);
  await click('#run-tab-1');
  if (input.phase === 'message') {
    await evaluate(`const body = document.querySelector('[data-message-control=body]'); body.value = 'acceptance note'; body.dispatchEvent(new Event('input')); document.querySelector('[data-message-control=submit]').click()`);
    await wait('document.querySelector("[data-panel]").textContent.includes("전달 대기")');
    await click('[data-scope-refresh]');
    await wait('document.querySelector("[data-scope-freshness]").hidden && !document.querySelector("[data-scope-refresh]").disabled');
    await evaluate(`document.querySelector('#scope-pause-reason').value = 'restart drain'; document.querySelector('#scope-pause-reason').dispatchEvent(new Event('input')); document.querySelector('[data-scope-pause]').click()`);
    await wait('document.querySelector("[data-scope-active]").textContent.includes("일시정지")');
    return { pause: await record('[data-scope-command-json]') };
  }
  await evaluate(`[...document.querySelectorAll('[data-panel] button')].find(button => button.textContent === '메시지 새로고침 / 재접속 대조').click()`);
  await wait('document.querySelector("[data-panel]").textContent.includes("전달 대기")');
  await click('[data-scope-refresh]');
  await wait('document.querySelector("[data-scope-active]").textContent.includes("일시정지")');
  assert.match(await text('[data-scope-active]'), /실행 결과 확인 필요/);
  await click('[data-page=settings]'); await click('[data-settings-tab=execution]'); await click('[data-settings-refresh]');
  await wait('document.querySelector("[data-policy-current]").textContent.includes("현재 설정") && !document.querySelector("[data-policy-fields]").disabled');
  await command('Emulation.setDeviceMetricsOverride', { width: 320, height: 740, deviceScaleFactor: 1, mobile: false });
  assert.equal(await evaluate('document.documentElement.scrollWidth <= innerWidth'), true);
  return { reconnected: true };
});
process.stdout.write(JSON.stringify(result));
