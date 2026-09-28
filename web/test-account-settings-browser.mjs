import assert from 'node:assert/strict';
import { writeFile } from 'node:fs/promises';
import path from 'node:path';

export async function testAccountSettingsBrowser(evaluate, command) {
  const waitFor = async expression => {
    for (let i = 0; i < 150; i++) { if (await evaluate(expression)) return; await new Promise(resolve => setTimeout(resolve, 20)); }
    assert.fail(`Timed out: ${expression}`);
  };
  await evaluate(`(async () => {
    const { mountShell } = await import('/shell.js'); const { mountAccountSettings } = await import('/account-settings.js');
    const shell = mountShell(document.querySelector('#app')); window.accountView = mountAccountSettings(shell);
    window.accountCalls = []; window.accountRows = []; window.accountLost = true;
    window.accountPopupURL = ''; window.originalOpen = window.open; window.loginState = 'waiting';
    window.open = () => ({ closed: false, opener: window, location: { replace: url => { accountPopupURL = url; } }, close() {} });
    const api = async (route, b) => {
      accountCalls.push([route, structuredClone(b)]);
      if (route.endsWith('/query')) return { Project: 'project', Mutations: true, Accounts: structuredClone(accountRows) };
      if (route.endsWith('/observe')) return { Project: b.Project, Account: b.Account, Catalog: { Revision: 'catalog-secret-id', Models: [{ ID: 'supported-model' }] }, Quota: { Revision: 'quota-id', ObservedAt: '2026-09-11T00:00:00Z', Windows: [{ Duration: 18000000000000, UsedPercent: null }] } };
      if (route.endsWith('/command')) {
        accountRows[0] = { ...accountRows[0], Revision: 2, Active: false, Auth: 'revoked' };
        if (accountLost) throw new Error('private-server-diagnostic');
        return { ...b, Account: { ...accountRows[0] } };
      }
      if (route.endsWith('/login/begin')) return { ID: 'attempt-private-id', URL: 'https://auth.openai.com/oauth/authorize?state=one-time-handoff' };
      if (route.endsWith('/login/status')) {
        if (loginState === 'activated' && !accountRows.length) accountRows = [{ ID: 'account-private-id', Name: 'person@example.test', Revision: 1, Active: true, Auth: 'ready', Workspace: 'principal-private', CredentialRevision: 'credential-private' }];
        return { ID: 'attempt-private-id', State: loginState, Account: loginState === 'activated' ? 'account-private-id' : undefined };
      }
      if (route.endsWith('/login/cancel')) { loginState = 'cancelled'; return { ID: 'attempt-private-id', State: 'cancelled' }; }
      throw new Error('fixture route');
    };
    accountView.connect('project', api); await accountView.refresh(); shell.navigate('settings'); shell.settings('accounts');
  })()`);
  await evaluate(`document.querySelector('[data-account-login]').click()`);
  await waitFor('accountPopupURL.includes("one-time-handoff")');
  assert.equal(await evaluate('accountCalls.find(([r]) => r.endsWith("/login/begin"))[1].Account === undefined'), true);
  assert.equal(await evaluate('accountCalls.some(([r,b]) => b.Action === "create")'), false);
  await evaluate(`document.querySelector('[data-account-cancel]').click()`);
  await waitFor('document.querySelector("[data-account-login-status]").textContent.includes("취소")');
  assert.equal(await evaluate('document.querySelector("#account-choice").options.length'), 1);
  await evaluate(`loginState = 'activated'; document.querySelector('[data-account-login]').click()`);
  await waitFor('!document.querySelector("[data-account-status]").disabled');
  await evaluate(`document.querySelector('[data-account-status]').click()`);
  await waitFor('document.querySelector("[data-account-models]").textContent.includes("supported-model")');
  assert.match(await evaluate('document.querySelector("[data-account-current]").textContent'), /person@example.test.*사용 가능/);
  assert.match(await evaluate('document.querySelector("[data-account-windows]").textContent'), /사용·잔여 확인 불가/);
  assert.equal(await evaluate('document.querySelector("[data-account-windows]").textContent.includes("100%")'), false);
  assert.equal(await evaluate('["account-private-id", "attempt-private-id", "principal-private", "credential-private", "catalog-secret-id", "one-time-handoff"].some(value => document.body.textContent.includes(value))'), false);
  assert.equal(await evaluate('document.querySelector("[data-account-create]") !== null'), false);
  assert.doesNotMatch(await evaluate('document.querySelector("[data-settings-panel=accounts]").textContent'), /capacity|concurrency|동시 작업|호출 한도/i);
  assert.equal(await evaluate('accountCalls.some(([route]) => route.endsWith("/connect") || route.endsWith("/connections"))'), false);
  const shot = await command('Page.captureScreenshot', { format: 'png' });
  await writeFile(path.join(process.env.TASK_TMP, 'account-login.png'), Buffer.from(shot.data, 'base64'));
  await evaluate(`document.querySelector('#account-confirm').click(); document.querySelector('[data-account-disconnect]').click()`);
  await waitFor('!document.querySelector("[data-account-retry]").hidden');
  assert.equal(await evaluate('document.body.textContent.includes("private-server-diagnostic")'), false);
  await evaluate(`accountLost = false; document.querySelector('[data-account-retry]').click()`);
  await waitFor('document.querySelector("[data-account-command]").textContent.includes("로그아웃했습니다")');
  assert.equal(await evaluate('JSON.stringify(accountCalls.filter(([r]) => r.endsWith("/command"))[0][1]) === JSON.stringify(accountCalls.filter(([r]) => r.endsWith("/command"))[1][1])'), true);
  assert.equal(await evaluate('document.querySelector("[data-account-observe]").disabled'), true);
  await command('Emulation.setDeviceMetricsOverride', { width: 320, height: 740, deviceScaleFactor: 1, mobile: false });
  assert.equal(await evaluate('document.documentElement.scrollWidth <= innerWidth'), true);
  assert.equal(await evaluate('(Object.keys(localStorage).filter(key => key !== "theora.display").length + Object.keys(sessionStorage).filter(key => !key.startsWith("theora.recovery:")).length)'), 0);
  await evaluate('window.open = originalOpen');
  console.log('PASS: ID-free login, cancellation, global availability, models, unknown quota, exact logout retry and narrow layout');
}
