import assert from 'node:assert/strict';
import { withBackendBrowser } from './backend-browser-driver.mjs';

let raw = '';
for await (const chunk of process.stdin) raw += chunk;
const input = JSON.parse(raw);
const result = await withBackendBrowser(input, async ({ evaluate, wait, command }) => {
  const click = selector => evaluate(`document.querySelector(${JSON.stringify(selector)}).click()`);
  const text = selector => evaluate(`document.querySelector(${JSON.stringify(selector)}).textContent`);
  const record = selector => evaluate(`JSON.parse(document.querySelector(${JSON.stringify(selector)}).textContent)`);
  if (input.phase === 'execution-defaults') {
    await click('[data-page=settings]'); await click('[data-settings-tab=execution]');
    await wait('!document.querySelector("[data-settings-refresh]").disabled');
    if (input.readOnly) {
      await wait('document.querySelector("[data-settings-authority]").textContent.includes("읽기 전용")');
      assert.equal(await evaluate('document.querySelector("[data-policy-fields]").disabled'), true);
      return { policy: await record('[data-policy-evidence]') };
    }
    await wait('!document.querySelector("[data-policy-fields]").disabled');
    assert.equal(await evaluate('document.querySelector("#policy-concurrency").value'), '1');
    await evaluate('document.querySelector("[data-policy-form]").requestSubmit()');
    await wait('document.querySelector("[data-settings-command]").textContent.includes("저장했습니다") && !document.querySelector("[data-policy-fields]").disabled');
    return { policy: await record('[data-settings-command-json]') };
  }
  if (input.phase === 'configure') {
    await evaluate(`document.querySelector('.task-intake').open = true; document.querySelector('#task-draft').value = ${JSON.stringify(JSON.stringify(input.publish))}; document.querySelector('[data-publish]').requestSubmit(); document.querySelector('[data-publish]').requestSubmit()`);
    await wait('document.querySelector("[data-command]").textContent.includes("accepted") && document.querySelectorAll("[data-task]").length === 2');
    const identities = await evaluate('[...document.querySelectorAll("[data-task]")].map(button => button.dataset.task).sort()');
    await click('[data-mode=graph]');
    assert.deepEqual(await evaluate('[...document.querySelectorAll("[data-task]")].map(button => button.dataset.task).sort()'), identities);
    await click('[data-task=A]');
    assert.equal(await evaluate('document.querySelector(".detail-area").hidden'), false);
    await click('[data-mode=list]');
    assert.equal(await evaluate('document.querySelector("[data-task=A]").getAttribute("aria-pressed")'), 'true');
    await click('[data-page=settings]'); await click('[data-settings-refresh]');
    await wait('!document.querySelector("[data-policy-fields]").disabled');
    await evaluate(`document.querySelector('#policy-concurrency').value = '2'; document.querySelector('#policy-reason').value = 'acceptance policy'; document.querySelector('[data-policy-form]').requestSubmit()`);
    await wait('document.querySelector("[data-policy-current]").textContent.includes("revision 1")');
    const policy = await record('[data-settings-command-json]');
    await evaluate(`const select = document.querySelector('#settings-profile'); select.selectedIndex = 1; select.dispatchEvent(new Event('input')); document.querySelector('#settings-scope-digest').value = '01'.repeat(32); document.querySelector('#settings-expires').value = '2099-01-01T00:00'; document.querySelector('#settings-risk-ack').click(); document.querySelector('[data-profile-form]').requestSubmit()`);
    await wait('document.querySelector("[data-approval-status]").textContent.includes("조회 시점 유효")');
    const approval = await record('[data-settings-command-json]');
    await click('[data-rotation-refresh]');
    await wait('!document.querySelector("[data-rotation-fields]").disabled');
    await evaluate(`document.querySelector('#rotation-mode').value = 'sequential'; document.querySelector('#rotation-mode').dispatchEvent(new Event('change')); document.querySelector('[data-rotation-form]').requestSubmit(); document.querySelector('[data-rotation-form]').requestSubmit()`);
    await wait('document.querySelector("[data-rotation-command]").textContent.includes("accepted")');
    const rotation = await record('[data-rotation-receipt]');
    await click('[data-page=work]'); await click('[data-scope-preview]');
    await wait('!document.querySelector("[data-scope-approve]").disabled');
    assert.match(await text('[data-scope-preview-evidence]'), /A만 실행/);
    await click('[data-scope-approve]');
    await wait('document.querySelector("[data-scope-command]").textContent.includes("accepted") && document.querySelector("[data-scope-active]").textContent.includes("revision 1")');
    const scope = await record('[data-scope-command-json]');
    return { policy, approval, rotation, scope };
  }
  await wait('document.querySelectorAll("[data-task]").length === 2');
  await click('[data-task=A]');
  await wait('document.querySelector("[data-run]")?.options.length >= 2');
  await evaluate(`document.querySelector('[data-run]').value = ${JSON.stringify(input.run)}; document.querySelector('[data-run]').dispatchEvent(new Event('change'))`);
  await wait('!document.querySelector("[data-agent]").disabled');
  await evaluate(`document.querySelector('[data-agent]').value = ${JSON.stringify(input.agent)}; document.querySelector('[data-agent]').dispatchEvent(new Event('change'))`);
  await wait('!document.querySelector("[data-agent]").disabled');
  await click('#run-tab-4');
  await wait(`document.querySelector('[data-panel]').textContent.includes(${JSON.stringify(input.agent)})`);
  await click('#run-tab-2');
  if (input.phase === 'message') {
    await evaluate(`const body = document.querySelector('[data-message-control=body]'); body.value = 'acceptance note'; body.dispatchEvent(new Event('input')); document.querySelector('[data-message-control=submit]').click()`);
    await wait('document.querySelector("[data-panel]").textContent.includes("전달 대기")');
    await click('[data-scope-refresh]');
    await wait('document.querySelector("[data-scope-freshness]").textContent.includes("Owner 조회 snapshot")');
    await evaluate(`document.querySelector('#scope-pause-reason').value = 'restart drain'; document.querySelector('#scope-pause-reason').dispatchEvent(new Event('input')); document.querySelector('[data-scope-pause]').click()`);
    await wait('document.querySelector("[data-scope-active]").textContent.includes("일시정지")');
    return { pause: await record('[data-scope-command-json]') };
  }
  await evaluate(`[...document.querySelectorAll('[data-panel] button')].find(button => button.textContent === '메시지 새로고침 / 재접속 대조').click()`);
  await wait('document.querySelector("[data-panel]").textContent.includes("전달 대기")');
  await click('[data-scope-refresh]');
  await wait('document.querySelector("[data-scope-active]").textContent.includes("일시정지")');
  assert.match(await text('[data-scope-active]'), /quarantined/);
  await click('[data-page=settings]'); await click('[data-settings-refresh]');
  await wait('document.querySelector("[data-policy-current]").textContent.includes("revision 1")');
  await evaluate(`document.querySelector('#settings-approval-command').value = ${JSON.stringify(input.approval)}; document.querySelector('[data-approval-query]').requestSubmit()`);
  await wait('document.querySelector("[data-approval-status]").textContent.includes("조회 시점 유효")');
  await click('[data-rotation-refresh]');
  await wait('!document.querySelector("[data-rotation-fields]").disabled');
  assert.equal(await evaluate('document.querySelector("#rotation-mode").value'), 'sequential');
  await command('Emulation.setDeviceMetricsOverride', { width: 320, height: 740, deviceScaleFactor: 1, mobile: false });
  assert.equal(await evaluate('document.documentElement.scrollWidth <= innerWidth'), true);
  return { reconnected: true };
});
process.stdout.write(JSON.stringify(result));
