import assert from 'node:assert/strict';
import { withBackendBrowser } from './backend-browser-driver.mjs';

// Read-only checks against an explicitly started local-no-auth server. Each
// driver call creates a different empty browser profile; no token is supplied.
const origin = process.env.THEORA_TEST_ORIGIN;
const project = process.env.THEORA_TEST_PROJECT;
assert.ok(origin && project, 'Set THEORA_TEST_ORIGIN and THEORA_TEST_PROJECT');
for (let profile = 0; profile < 2; profile++) {
  await withBackendBrowser({ origin, project, localBypass: true }, async ({ evaluate, command, wait }) => {
    assert.equal(await evaluate('document.querySelector("#task-bearer").value'), '');
    assert.equal(await evaluate('document.cookie'), '');
    await evaluate('document.querySelector("[data-page=settings]").click(); document.querySelector("[data-settings-tab=roles]").click()');
    await wait('!document.querySelector("#role-implementer-Provider").disabled');
    const before = await evaluate('performance.timeOrigin');
    await command('Page.reload');
    await wait(`performance.timeOrigin !== ${before} && document.querySelector('[data-project]')?.textContent === ${JSON.stringify(project)} && document.querySelector('[data-list-status]').textContent.includes('목표')`);
    await evaluate('document.querySelector("[data-open-connect]").click()');
    assert.equal(await evaluate('document.querySelector("[data-settings-panel=general]").hidden'), false);
    assert.equal(await evaluate('document.querySelector(".connection-panel").open'), false);
    assert.equal(await evaluate('(Object.keys(localStorage).filter(key => key !== "theora.display").length + Object.keys(sessionStorage).filter(key => !key.startsWith("theora.recovery:")).length)'), 0);
  });
}
console.log('PASS: two fresh browser profiles and reload auto-connect without credentials; role settings load; no cookie/storage; no owner mutations.');
