import assert from 'node:assert/strict';
import { preparePolicyFixture, pauseAdmissionFixture } from './backend-policy-fixture.mjs';
import { writeFile } from 'node:fs/promises';
import path from 'node:path';
import { withBackendBrowser, mountDevelopmentFixture } from './backend-browser-driver.mjs';

let raw = '';
for await (const chunk of process.stdin) raw += chunk;
const input = JSON.parse(raw);
const result = await withBackendBrowser(input, async ({ evaluate, wait, command }) => {
  const click = selector => evaluate(`document.querySelector(${JSON.stringify(selector)}).click()`);
  if (input.phase === 'configure') {
    await evaluate(`document.querySelector('.task-intake').open = true; document.querySelector('#task-draft').value = ${JSON.stringify(JSON.stringify(input.publish))}; document.querySelector('[data-publish]').requestSubmit()`);
    await wait('document.querySelector("[data-command]").textContent.includes("저장됨") && document.querySelectorAll("[data-task]").length === 5');
    await preparePolicyFixture(evaluate, input);
    await click('[data-page=work]');
    await wait('!!document.querySelector("[data-scope-control=project] [data-scope-start]") && !document.querySelector("[data-scope-control=project] [data-scope-start]").disabled');
    await click('[data-scope-control=project] [data-scope-start]');
    await wait('!!document.querySelector("[data-scope-control=project] [data-scope-stop]")');
    return { configured: true };
  }
  if (input.phase === 'gate' || input.phase === 'gate-proposal') {
    await mountDevelopmentFixture(evaluate, input);
    const selector = `[data-permission-run="${input.run}"]`;
    await wait(`!!document.querySelector(${JSON.stringify(selector)})`);
    await evaluate(`document.querySelector(${JSON.stringify(selector)}).scrollIntoView()`);
    const proposed = await command('Page.captureScreenshot', { format:'png', captureBeyondViewport: false });
    await writeFile(path.join(process.env.TASK_TMP, 'session-gate-proposal.png'), Buffer.from(proposed.data,'base64'));
    if (input.phase === 'gate-proposal') return { proposalShown:true };
    await evaluate(`document.querySelector(${JSON.stringify(selector)}).querySelector('button').click()`);
    await wait(`!!document.querySelector(${JSON.stringify(selector)}).querySelector('input[type=checkbox]')`);
    await evaluate(`{ const form=document.querySelector(${JSON.stringify(selector)}); form.querySelector('input[type=checkbox]').click(); form.requestSubmit(); }`);
    await wait(`document.querySelector(${JSON.stringify(selector)}).innerText.includes('승인됨')`);
    await evaluate('document.querySelector("[data-session-status]").scrollIntoView()');
    const screenshot = await command('Page.captureScreenshot', { format:'png', captureBeyondViewport: false });
    await writeFile(path.join(process.env.TASK_TMP, 'session-gate.png'), Buffer.from(screenshot.data,'base64'));
    return { approved: true };
  }
  if (input.phase === 'pause') {
    await pauseAdmissionFixture(evaluate, input);
    await wait('!!document.querySelector("[data-scope-control=project] [data-scope-resume]")');
    return { paused:true };
  }
  await wait('!!document.querySelector("[data-scope-control=project] [data-scope-resume]")');
  await mountDevelopmentFixture(evaluate, input);
  await wait('!document.querySelector("[data-session-status]").textContent.includes("연결 전")');
  return { reconnected:true };
});
process.stdout.write(JSON.stringify(result));
