import assert from 'node:assert/strict';
import { writeFile } from 'node:fs/promises';
import path from 'node:path';
import { withBackendBrowser } from './backend-browser-driver.mjs';

let raw = '';
for await (const chunk of process.stdin) raw += chunk;
const input = JSON.parse(raw);
const result = await withBackendBrowser(input, async ({ evaluate, wait, command }) => {
  const click = selector => evaluate(`document.querySelector(${JSON.stringify(selector)}).click()`);
  if (input.phase === 'configure') {
    await evaluate(`document.querySelector('.task-intake').open = true; document.querySelector('#task-draft').value = ${JSON.stringify(JSON.stringify(input.publish))}; document.querySelector('[data-publish]').requestSubmit()`);
    await wait('document.querySelector("[data-command]").textContent.includes("accepted") && document.querySelectorAll("[data-task]").length === 5');
    await click('[data-page=settings]'); await click('[data-settings-refresh]');
    await wait('!document.querySelector("[data-policy-fields]").disabled');
    await evaluate(`document.querySelector('#policy-concurrency').value = '2'; document.querySelector('#policy-reason').value = 'local native session acceptance'; document.querySelector('[data-policy-form]').requestSubmit()`);
    await wait('document.querySelector("[data-policy-current]").textContent.includes("revision 1")');
    await click('[data-page=work]');
    await click('[data-task=B]');
    await evaluate(`for (const id of ['C','D']) document.querySelector('[data-task='+id+']').dispatchEvent(new MouseEvent('click',{bubbles:true,shiftKey:true}))`);
    await click('[data-scope-preview]');
    await wait('!document.querySelector("[data-scope-approve]").disabled');
    await click('[data-scope-approve]');
    await wait('document.querySelector("[data-scope-command]").textContent.includes("accepted")');
    return { configured: true };
  }
  if (input.phase === 'gate' || input.phase === 'gate-proposal') {
    await click('[data-page=settings]'); await click('[data-session-refresh]');
    const selector = `[data-gate-run="${input.run}"]`;
    await wait(`!!document.querySelector(${JSON.stringify(selector)})`);
    await evaluate(`document.querySelector(${JSON.stringify(selector)}).scrollIntoView()`);
    const proposed = await command('Page.captureScreenshot', { format:'png', captureBeyondViewport: false });
    await writeFile(path.join(process.env.TASK_TMP, 'session-gate-proposal.png'), Buffer.from(proposed.data,'base64'));
    if (input.phase === 'gate-proposal') return { proposalShown:true };
    await evaluate(`{ const form=document.querySelector(${JSON.stringify(selector)}); form.querySelector('input[type=datetime-local]').value = '2099-01-01T00:00'; form.querySelector('input[type=checkbox]').click(); form.requestSubmit(); }`);
    await wait('document.querySelector("[data-session-evidence]").textContent.includes("Payload")');
    const receipt = await evaluate('JSON.parse(document.querySelector("[data-session-evidence]").textContent)');
    assert.equal(receipt.Payload.Profile, 'trusted-local-windows');
    await evaluate('document.querySelector("[data-session-status]").scrollIntoView()');
    const screenshot = await command('Page.captureScreenshot', { format:'png', captureBeyondViewport: false });
    await writeFile(path.join(process.env.TASK_TMP, 'session-gate.png'), Buffer.from(screenshot.data,'base64'));
    return { approval: receipt };
  }
  await click('[data-scope-refresh]');
  await wait('document.querySelector("[data-scope-freshness]").textContent.includes("Owner 조회 snapshot")');
  if (input.phase === 'pause') {
    await evaluate(`document.querySelector('#scope-pause-reason').value='native pause and restart'; document.querySelector('#scope-pause-reason').dispatchEvent(new Event('input')); document.querySelector('[data-scope-pause]').click()`);
    await wait('document.querySelector("[data-scope-active]").textContent.includes("일시정지")');
    return { paused:true };
  }
  assert.match(await evaluate('document.querySelector("[data-scope-active]").textContent'), /일시정지/);
  await click('[data-page=settings]'); await click('[data-session-refresh]');
  await wait('!document.querySelector("[data-session-status]").textContent.includes("연결 전")');
  return { reconnected:true };
});
process.stdout.write(JSON.stringify(result));
