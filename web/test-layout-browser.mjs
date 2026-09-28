import assert from 'node:assert/strict';
import { writeFile } from 'node:fs/promises';
import path from 'node:path';

// Visual acceptance is deliberately separate from API fixtures. When supplied,
// the user's reference HTML is opened only by this local browser test server.
export async function testLayoutBrowser(evaluate, command, scratch, origin, hasReference) {
  const wait = async expression => {
    for (let i = 0; i < 100; i++) {
      if (await evaluate(expression)) return;
      await new Promise(resolve => setTimeout(resolve, 30));
    }
    assert.fail(expression);
  };
  const shot = async name => {
    await evaluate('document.activeElement.blur(); new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)))');
    const result = await command('Page.captureScreenshot', { captureBeyondViewport: false });
    await writeFile(path.join(scratch, name + '.png'), Buffer.from(result.data, 'base64'));
  };
  await command('Emulation.setDeviceMetricsOverride', { width: 1920, height: 946, deviceScaleFactor: 1, mobile: false });
  let reference;
  if (hasReference) {
    await command('Page.navigate', { url: origin + '/reference.html' });
    await wait('!!document.querySelector("[data-action=page][data-page=settings]")');
    await evaluate('document.querySelector("[data-action=page][data-page=settings]").click()');
    await shot('reference-settings-1920');
    reference = await evaluate('(() => { const r=document.querySelector(".settingscard").getBoundingClientRect(); return {left:r.left,top:r.top,width:r.width,height:r.height}; })()');
  }
  await evaluate('window.layoutPreviousDocument = true');
  await command('Page.navigate', { url: origin });
  await wait('!window.layoutPreviousDocument && !!document.querySelector("[data-settings-tab]")');
  await evaluate('document.querySelector("[data-page=settings]").click()');
  assert.equal(await evaluate('document.querySelector("[data-view=settings] [data-session-refresh], [data-view=settings] [data-session-gates], [data-view=settings] [data-session-triages]")'), null);
  assert.equal(await evaluate('document.querySelectorAll("[data-slot=execution-actions] [data-session-refresh]").length'), 0);
  assert.equal(await evaluate('document.querySelector("[data-settings-panel=execution]")'), null);
  const actual = await evaluate('(() => { const r=document.querySelector(".settingscard").getBoundingClientRect(); return {left:r.left,top:r.top,width:r.width,height:r.height}; })()');
  if (reference) {
    for (const key of ['left', 'top', 'width', 'height']) assert.ok(Math.abs(reference[key] - actual[key]) <= 8, `${key}: reference ${reference[key]}, actual ${actual[key]}`);
    await writeFile(path.join(scratch, 'settings-layout-comparison.json'), JSON.stringify({ reference, actual }, null, 2));
  }
  await shot('rebuilt-settings-1920');
  assert.equal(await evaluate('document.querySelector(".head-metrics").getClientRects().length'), 0, 'Settings has no workspace counters');
  for (const section of ['roles', 'accounts', 'rotation', 'theme', 'general']) {
    await evaluate(`document.querySelector('[data-settings-tab=${section}]').click()`);
    assert.equal(await evaluate('document.querySelectorAll("[data-settings-panel]:not([hidden])").length'), 1);
    assert.equal(await evaluate('document.querySelector("[data-settings-panel]:not([hidden])").dataset.settingsPanel'), section);
    await shot('rebuilt-settings-' + section);
  }
  await evaluate(`document.querySelector('[data-settings-tab=theme]').click(); document.querySelector('#theme-choice').value='paper'; document.querySelector('#theme-choice').dispatchEvent(new Event('change')); document.querySelector('[data-settings-tab=roles]').click(); document.querySelector('[data-settings-tab=theme]').click()`);
  assert.equal(await evaluate('document.querySelector("#theme-choice").value'), 'paper');
  await evaluate('document.querySelector("[data-page=work]").click()');
  await shot('rebuilt-workspace-empty-1920');
  await command('Emulation.setDeviceMetricsOverride', { width: 320, height: 740, deviceScaleFactor: 1, mobile: false });
  await evaluate('document.querySelector("[data-page=settings]").click()');
  for (const section of ['general', 'roles', 'accounts', 'rotation', 'theme']) {
    await evaluate(`document.querySelector('[data-settings-tab=${section}]').click()`);
    assert.equal(await evaluate('document.documentElement.scrollWidth <= innerWidth'), true, '320px settings ' + section);
  }
  await evaluate('document.querySelector("[data-settings-tab=general]").click(); window.scrollTo(0,0)');
  await shot('rebuilt-settings-320');
  console.log('PASS: reference settings geometry, five separate settings panels, preserved display choice, workspace-only metrics, all settings at 320px; visual screenshots');
}
