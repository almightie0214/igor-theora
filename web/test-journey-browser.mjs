import assert from 'node:assert/strict';
import { writeFile } from 'node:fs/promises';
import path from 'node:path';

// Actual production origin and owner commands; no fetch interception or DOM remount.
export async function testJourneyBrowser({ evaluate, wait, command }) {
  const click = selector => evaluate(`document.querySelector(${JSON.stringify(selector)}).click()`);
  const shot = async name => {
    await evaluate('new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r)))');
    const result = await command('Page.captureScreenshot', { captureBeyondViewport: false });
    await writeFile(path.join(process.env.TASK_TMP, `journey-${name}.png`), Buffer.from(result.data, 'base64'));
  };
  await click('[data-page=settings]'); await click('[data-settings-tab=execution]');
  await wait('!document.querySelector("[data-policy-fields]").disabled');
  assert.equal(await evaluate('document.querySelector("#policy-concurrency").value'), '1');
  await evaluate('document.querySelector("[data-policy-form]").requestSubmit()');
  await wait('document.querySelector("[data-settings-command]").textContent.includes("저장됨") && !document.querySelector("[data-policy-fields]").disabled');
  await shot('defaults');
  await click('[data-page=work]');
  await wait('document.querySelectorAll("[data-task]").length === 4');
  await click('[data-mode=list]');
  const integration = await evaluate(`[...document.querySelectorAll('[data-task]')].find(row => row.querySelector('.task-row-name').textContent === 'D 통합').dataset.task`);
  await wait(`!document.querySelector('[data-task="${integration}"] [data-scope-through]').disabled`);
  await click(`[data-task="${integration}"] [data-scope-through]`);
  await wait(`!!document.querySelector('[data-task="${integration}"] [data-scope-stop]')`);
  await shot('scope-preview');
  await click('[data-task-detail]');
  await wait('document.querySelector(".detail-area").hidden === false');
  await shot('detail');
  await click('[data-close-detail]');
  const accessibility = [];
  for (const [width, scale] of [[1440,1],[720,2],[320,1]]) {
    // 720 CSS pixels models reflow at 200% of a 1440px browser; not a claim
    // that the browser's native zoom menu or an assistive reader was exercised.
    await command('Emulation.setDeviceMetricsOverride', {width,height:1000,deviceScaleFactor:scale,mobile:false});
    for (const page of ['work','settings']) {
      await click(`[data-page=${page}]`);
      if (page === 'settings') await click('[data-settings-tab=roles]');
      assert.equal(await evaluate('document.documentElement.scrollWidth <= innerWidth'), true, `${page} ${width}px overflow`);
      const tree = await command('Accessibility.getFullAXTree');
      const unnamed = tree.nodes.filter(n => !n.ignored && ['button','checkbox','combobox','textbox'].includes(n.role?.value) && !n.name?.value?.trim());
      assert.deepEqual(unnamed.map(n => n.role.value), [], `${page} ${width}px unnamed controls`);
      accessibility.push({page,width,scale,controls:tree.nodes.filter(n=>!n.ignored).length});
      await shot(`${page}-${width}`);
    }
  }
  await writeFile(path.join(process.env.TASK_TMP,'journey-accessibility.json'), JSON.stringify(accessibility,null,2));
  await click('[data-page=work]');
  assert.equal(await evaluate('document.documentElement.scrollWidth <= innerWidth'), true);
  await shot('controls-320');
  return {};
}
