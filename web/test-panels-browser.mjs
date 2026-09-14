import assert from 'node:assert/strict';
import { writeFile } from 'node:fs/promises';
import path from 'node:path';

export async function testPanelsBrowser(evaluate, command, scratch) {
  const frame = () => evaluate('new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)))');
  const click = selector => evaluate(`document.querySelector('${selector}').click()`);
  const resetWidths = () => evaluate(`document.querySelectorAll('.panel-separator').forEach(handle => handle.dispatchEvent(new MouseEvent('dblclick')))`);
  const reopenDetail = () => evaluate(`testShell.openDetail(document.querySelector('[data-mode=graph]'))`);
  const width = side => evaluate(`Number(document.querySelector('.panel-separator-${side}').getAttribute('aria-valuenow'))`);
  const key = async (side, value) => {
    await evaluate(`document.querySelector('.panel-separator-${side}').focus()`);
    await command('Input.dispatchKeyEvent', { type: 'keyDown', key: value });
    await command('Input.dispatchKeyEvent', { type: 'keyUp', key: value });
    await frame();
  };
  await evaluate(`(async () => {
    localStorage.clear();
    localStorage.setItem('theora.display', JSON.stringify({ leftCollapsed: true, rightCollapsed: true }));
    const { mountShell } = await import('/shell.js');
    const { mountTasks } = await import('/tasks.js');
    window.testShell = mountShell(document.querySelector('#app'));
    mountTasks(testShell);
    testShell.slot('detail').innerHTML = '<textarea id="panel-draft">keep draft</textarea><div style="height:1800px">detail</div>';
    testShell.openDetail(document.querySelector('[data-mode=graph]'));
    window.panelDraft = document.querySelector('#panel-draft');
  })()`);
  assert.equal(await evaluate(`document.querySelector('.panel-controls, [data-toggle-left], [data-toggle-right], [data-reset-panels]') === null`), true);
  assert.equal(await evaluate(`document.querySelector('main').firstElementChild.classList.contains('topbar')`), true, 'topbar starts the workspace without a controls row');
  assert.equal(await evaluate('document.querySelector(".sidebar").hidden'), false);
  for (const viewport of [1920, 1440, 1024, 1000, 960, 900, 800, 701, 700, 699, 690, 680, 660, 650, 320, 512]) {
    await command('Emulation.setDeviceMetricsOverride', { width: viewport, height: 900, deviceScaleFactor: 1, mobile: false });
    await frame();
    assert.equal(await evaluate('document.documentElement.scrollWidth <= innerWidth'), true, `overflow ${viewport}`);
    assert.ok(await evaluate('document.querySelector(".task-area").clientWidth') >= Math.min(300, viewport), `center ${viewport}`);
    const arrangement = await evaluate(`({ stacked: document.querySelector('.app-shell').classList.contains('panels-stacked'), direction: getComputedStyle(document.querySelector('.work-layout')).flexDirection, disabled: document.querySelector('.panel-separator-right').getAttribute('aria-disabled') })`);
    assert.equal(arrangement.direction, arrangement.stacked ? 'column-reverse' : 'row', `layout matches available space at ${viewport}`);
    assert.equal(arrangement.disabled, String(arrangement.stacked));
    assert.equal(await evaluate('document.querySelector(".panel-separator-left").getAttribute("aria-disabled")'), String(viewport <= 700));
    if (viewport <= 700) {
      const saved = await evaluate('localStorage.getItem("theora.display")');
      await key('right', 'ArrowLeft');
      await evaluate(`(() => { const h=document.querySelector('.panel-separator-right');
        for (const type of ['pointerdown', 'pointermove', 'pointerup']) h.dispatchEvent(new PointerEvent(type, { bubbles:true, isPrimary:true, pointerId:7, button:0, clientX:type==='pointerdown'?200:230 }));
      })()`);
      assert.equal(await evaluate('localStorage.getItem("theora.display")'), saved, 'disabled mobile inputs preserve desktop preference');
    }
    for (const side of ['left', 'right']) {
      assert.equal(await evaluate(`document.querySelector('.panel-separator-${side}').getClientRects().length > 0`), true);
    }
    const screenshot = await command('Page.captureScreenshot', { captureBeyondViewport: true });
    await writeFile(path.join(scratch, `panels-${viewport}.png`), Buffer.from(screenshot.data, 'base64'));
  }
  await command('Emulation.setDeviceMetricsOverride', { width: 960, height: 900, deviceScaleFactor: 1, mobile: false });
  await evaluate('document.querySelector(".app-shell").requestFullscreen = () => Promise.reject(Error("fixture"))');
  for (const state of ['normal', 'fullscreen']) {
    if (state === 'fullscreen') await click('[data-fullscreen]');
    await frame();
    const before = await evaluate(`(() => { const d=document.querySelector('.detail-area'), s=document.querySelector('.panel-separator-right'); d.scrollTop=100; return {height:d.clientHeight, width:d.clientWidth, scroll:d.scrollTop, direction:getComputedStyle(d.parentElement).flexDirection, disabled:s.getAttribute('aria-disabled'), handleWidth:s.clientWidth}; })()`);
    assert.equal(before.direction, 'row', `${state} at 960px`);
    assert.equal(before.disabled, 'false'); assert.equal(before.handleWidth, 12);
    await key('right', 'ArrowLeft');
    const after = await evaluate('(() => {const d=document.querySelector(".detail-area");return {height:d.clientHeight,width:d.clientWidth,scroll:d.scrollTop};})()');
    assert.equal(after.width, before.width + 10);
    assert.equal(after.height, before.height);
    assert.equal(after.scroll, before.scroll);
  }
  await click('[data-fullscreen]'); await resetWidths();
  await command('Emulation.setDeviceMetricsOverride', { width: 1440, height: 1000, deviceScaleFactor: 1, mobile: false });
  await frame();
  await key('left', 'End'); assert.equal(await width('left'), 360);
  await key('left', 'Home'); assert.equal(await width('left'), 180);
  await key('right', 'End'); assert.equal(await width('right'), await evaluate('Number(document.querySelector(".panel-separator-right").getAttribute("aria-valuemax"))')); assert.ok(await width('right') > 560);
  await key('right', 'Home'); assert.equal(await width('right'), 280);
  await key('right', 'ArrowLeft'); assert.equal(await width('right'), 290);
  await resetWidths(); await frame();
  assert.equal(await width('left'), 210); assert.equal(await width('right'), 328);
  for (const side of ['left', 'right']) {
    const point = await evaluate(`(() => { const r = document.querySelector('.panel-separator-${side}').getBoundingClientRect(); return {x:r.x+6,y:r.y+50}; })()`);
    const initial = await width(side);
    await command('Input.dispatchMouseEvent', { type: 'mousePressed', ...point, button: 'left', clickCount: 1 });
    await command('Input.dispatchMouseEvent', { type: 'mouseMoved', x: point.x + 45, y: point.y, button: 'left', buttons: 1 });
    assert.notEqual(await width(side), initial);
    await command('Input.dispatchKeyEvent', { type: 'keyDown', key: 'Escape' });
    await command('Input.dispatchMouseEvent', { type: 'mouseReleased', x: point.x + 45, y: point.y, button: 'left', clickCount: 1 });
    assert.equal(await width(side), initial);
    assert.equal(await evaluate('document.querySelector(".app-shell").classList.contains("resizing-panels")'), false);
    await command('Input.dispatchMouseEvent', { type: 'mousePressed', ...point, button: 'left', clickCount: 1 });
    await command('Input.dispatchMouseEvent', { type: 'mouseMoved', x: point.x + 25, y: point.y, button: 'left', buttons: 1 });
    await command('Input.dispatchMouseEvent', { type: 'mouseReleased', x: point.x + 25, y: point.y, button: 'left', clickCount: 1 });
    assert.equal(await width(side), initial + (side === 'left' ? 25 : -25));
  }
  await click('[data-close-detail]'); assert.equal(await evaluate('document.querySelector(".detail-area").hidden'), true);
  await reopenDetail();
  assert.equal(await evaluate('document.querySelector("#panel-draft") === panelDraft && panelDraft.value === "keep draft"'), true);
  // Touch uses the same capture path; cancellation restores the preference.
  const touch = await evaluate('(() => {const r=document.querySelector(".panel-separator-right").getBoundingClientRect();return {x:r.x+6,y:r.y+50};})()');
  await command('Input.dispatchTouchEvent', { type: 'touchStart', touchPoints: [{ ...touch, id: 1 }] });
  await command('Input.dispatchTouchEvent', { type: 'touchMove', touchPoints: [{ x: touch.x - 30, y: touch.y, id: 1 }] });
  await command('Input.dispatchTouchEvent', { type: 'touchCancel', touchPoints: [] });
  assert.equal(await width('right'), 303);
  assert.equal(await evaluate('document.querySelector(".app-shell").classList.contains("resizing-panels")'), false);
  await evaluate('document.querySelector(".app-shell").requestFullscreen = () => Promise.reject(Error("fixture"))');
  await click('[data-fullscreen]'); await frame();
  await click('[data-close-detail]'); await reopenDetail();
  assert.equal(await evaluate('document.querySelector("#panel-draft") === panelDraft'), true);
  await click('[data-fullscreen]');
  await click('[data-page=settings]'); await click('[data-page=work]');
  assert.equal(await evaluate('document.querySelector("#panel-draft") === panelDraft'), true);
  await click('[data-mode=list]');
  await evaluate('testShell.navigate("settings");testShell.settings("theme");document.querySelector("[data-theme-choice=ocean]").click()');
  assert.equal(await evaluate('JSON.parse(localStorage.getItem("theora.display")).theme'), 'ocean');
  await evaluate(`(async () => { const {mountShell}=await import('/shell.js'); const {mountTasks}=await import('/tasks.js'); mountTasks(mountShell(document.querySelector('#app'))); })()`);
  assert.equal(await evaluate('document.querySelector(".sidebar").hidden'), false);
  assert.equal(await evaluate('document.documentElement.dataset.theme'), 'ocean');
  assert.equal(await evaluate('document.querySelector("[data-mode=list]").getAttribute("aria-pressed")'), 'true');
  const saved = await evaluate('JSON.parse(localStorage.getItem("theora.display"))');
  assert.deepEqual(Object.keys(saved).sort(), ['leftWidth', 'mode', 'rightWidth', 'theme']);
  assert.equal(saved.leftWidth, 235); assert.equal(saved.rightWidth, 303);
  await evaluate(`(async () => {
    const {readDisplayPreferences,saveDisplayPreferences}=await import('/display-preferences.js');
    localStorage.setItem('theora.display','{broken');
    if (readDisplayPreferences().leftWidth !== 210) throw Error('corruption');
    saveDisplayPreferences({ leftWidth: -100, rightWidth: 9999, theme: 'invalid', bearer: 'never-store' });
    const stored = JSON.parse(localStorage.getItem('theora.display'));
    if (stored.leftWidth !== 180 || stored.rightWidth !== 1000 || stored.bearer) throw Error('allowlist');
    const original = Storage.prototype.setItem;
    Storage.prototype.setItem = () => { throw Error('denied'); };
    try { saveDisplayPreferences({ mode: 'list' }); } finally { Storage.prototype.setItem = original; }
    localStorage.clear();
  })()`);
  console.log('PASS: panel responsive layout, keyboard, pointer commit/cancel, DOM state, preference restoration and storage allowlist');
}
