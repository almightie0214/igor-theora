import assert from 'node:assert/strict';
import { writeFile } from 'node:fs/promises';
import path from 'node:path';

// Operate the shipped UI and real owner APIs; no replacement transport or
// separately mounted execution controls.
export async function testProductPipelineBrowser(input, { evaluate, wait, command }) {
  const click = selector => evaluate(`document.querySelector(${JSON.stringify(selector)}).click()`);
  const shot = async name => {
    const capture = await command('Page.captureScreenshot', { captureBeyondViewport: false });
    await writeFile(path.join(process.env.TASK_TMP, `product-${name}.png`), Buffer.from(capture.data, 'base64'));
  };
  if (input.phase === 'product-register') {
    await click('[data-page=settings]'); await click('[data-settings-tab=execution]');
    await wait('!document.querySelector("[data-policy-fields]").disabled');
    await evaluate('document.querySelector("[data-policy-form]").requestSubmit()');
    await wait('document.querySelector("[data-settings-command]").textContent.includes("저장됨")');
    await click('[data-page=work]'); await click('[data-open-authoring]');
    await wait('document.querySelector("#goal-template").options.length > 0');
    await evaluate(`for (const [field,value] of Object.entries({Title:'Product pipeline', 'Tasks.0.Title':'A', 'Tasks.0.Content':'write a unique source record'})) {
      const el=document.querySelector('[data-field="'+field+'"]'); el.value=value; el.dispatchEvent(new Event('input'));
    } document.querySelector('[data-goal-authoring]').requestSubmit()`);
    await wait('!document.querySelector("[data-authoring-review]").hidden');
    await click('[data-publish-goal]');
    await wait('document.querySelectorAll("[data-task]").length === 1');
    await click('[data-close-authoring]');
    await wait('!!document.querySelector("[data-scope-control=project] [data-scope-start]") && !document.querySelector("[data-scope-control=project] [data-scope-start]").disabled');
    await click('[data-scope-control=project] [data-scope-start]');
    await wait('!!document.querySelector("[data-scope-control=project] [data-scope-stop]")');
    await shot('registered');
    return { registered: true };
  }
  if (input.phase === 'product-gate') {
    const selector = `[data-permission-run="${input.run}"]`;
    await wait(`!!document.querySelector(${JSON.stringify(selector)})`);
    assert.equal(await evaluate('document.querySelector("[data-settings-panel=execution] [data-session-refresh]") === null'), true);
    await evaluate(`document.querySelector(${JSON.stringify(selector)}).querySelector('button').click()`);
    await wait(`!!document.querySelector(${JSON.stringify(selector)}).querySelector('input[type=checkbox]')`);
    await evaluate(`document.querySelector(${JSON.stringify(selector)}).scrollIntoView({block:'center'})`);
    await shot('permission-preview');
    await evaluate(`const form=document.querySelector(${JSON.stringify(selector)}); form.querySelector('input[type=checkbox]').click(); form.requestSubmit()`);
    await wait(`document.querySelector(${JSON.stringify(selector)})?.innerText.includes('승인됨')`);
    return { approved: true };
  }
  await wait('document.querySelector("[data-goals]").innerText.includes("완료")');
  await click('[data-task-detail]');
  await wait('document.querySelector("[data-current-summary]")?.textContent.includes("완료")');
  await shot('completed');
  return { completed: true };
}
