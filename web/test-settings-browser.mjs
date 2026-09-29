import assert from 'node:assert/strict';
import { writeFile } from 'node:fs/promises';
import path from 'node:path';

// Execution control stays on the work page; settings contain no execution form.
// Receipt/CAS recovery is covered by the owner controller and Scope browser tests.
export async function testSettingsBrowser(evaluate, command, scratch = process.env.TASK_TMP) {
  await command('Emulation.setDeviceMetricsOverride', { width: 1440, height: 1000, deviceScaleFactor: 1, mobile: false });
  await evaluate(`(async () => {
    const { mountShell } = await import('/shell.js');
    window.settingsShell = mountShell(document.querySelector('#app'));
    settingsShell.setProject('settings-fixture'); settingsShell.navigate('settings');
    const input = document.createElement('input'); input.id = 'settings-draft-fixture'; input.value = 'unsaved role selection';
    settingsShell.slot('role-settings').append(input);
  })()`);
  assert.equal(await evaluate('document.querySelector("[data-settings-tab=execution], [data-settings-panel=execution], [data-policy-form], [data-slot=project-settings]")'), null);
  assert.deepEqual(await evaluate('[...document.querySelectorAll("[data-settings-tab]")].map(e=>e.dataset.settingsTab)'), ['general','roles','accounts','rotation','theme']);
  for (const section of ['general','roles','accounts','rotation','theme']) {
    await evaluate(`settingsShell.settings('${section}')`);
    assert.equal(await evaluate('document.querySelectorAll("[data-settings-panel]:not([hidden])").length'), 1);
    assert.equal(await evaluate('document.querySelector("[data-settings-panel]:not([hidden])").dataset.settingsPanel'), section);
  }
  await evaluate('settingsShell.settings("roles")');
  assert.equal(await evaluate('document.querySelector("#settings-draft-fixture").value'), 'unsaved role selection', 'navigation never recreates owner forms');
  await evaluate('settingsShell.settings("execution")');
  assert.equal(await evaluate('document.querySelector("[data-settings-panel]:not([hidden])").dataset.settingsPanel'), 'general', 'removed saved route resolves to an existing panel');
  await evaluate('document.querySelector("[data-open-theme]").click(); document.querySelector("#theme-popover [data-theme-choice=slate]").click()');
  assert.equal(await evaluate('document.querySelector(".app-shell").dataset.pageCurrent'), 'settings');
  assert.equal(await evaluate('document.documentElement.dataset.theme'), 'slate');
  assert.equal(await evaluate('document.querySelector("#theme-choice").value'), 'slate');
  assert.equal(await evaluate('document.activeElement.hasAttribute("data-open-theme")'), true);
  const shot = await command('Page.captureScreenshot', { captureBeyondViewport: false });
  await writeFile(path.join(scratch, 'settings-cleanup.png'), Buffer.from(shot.data, 'base64'));
  await command('Emulation.setDeviceMetricsOverride', { width:320, height:800, deviceScaleFactor:1, mobile:false });
  for (const section of ['general','roles','accounts','rotation','theme']) {
    await evaluate(`settingsShell.settings('${section}')`);
    assert.equal(await evaluate('document.documentElement.scrollWidth <= innerWidth'), true, '320px ' + section);
  }
  await evaluate('settingsShell.slot("role-settings").replaceChildren()');
  console.log('PASS: five settings panels, removed budget page, preserved owner DOM, inline theme/focus and 320px');
}
