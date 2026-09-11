import assert from 'node:assert/strict';

export async function testAccountSettingsBrowser(evaluate, command) {
  const waitFor = async expression => {
    for (let i = 0; i < 100; i++) { if (await evaluate(expression)) return; await new Promise(resolve => setTimeout(resolve, 20)); }
    assert.fail(`Timed out: ${expression}`);
  };
  await evaluate(`(async () => {
    const { mountShell } = await import('/shell.js'); const { mountTasks } = await import('/tasks.js');
    mountTasks(mountShell(document.querySelector('#app')));
    window.accountCalls = []; window.accountRows = []; window.accountReceipts = {}; window.accountLost = true;
    window.accountPopupURL = ''; window.accountUntracked = false; window.originalOpen = window.open;
    window.open = () => ({ opener: window, location: { replace: url => { accountPopupURL = url; } }, close() {} });
    window.fetch = async (route, options) => {
      const b = JSON.parse(options.body); accountCalls.push([route, b]); let value;
      if (route === '/api/flow/tasks/query') value = { Project: 'project', Goals: [] };
      else if (route === '/api/studio/accounts/query') value = { Project: 'project', Mutations: true, Accounts: accountRows };
      else if (route === '/api/studio/accounts/command') {
        value = accountReceipts[b.Command] ??= { Project: b.Project, Command: b.Command, Action: b.Action, Account: { ID: b.Account || 'a', Revision: (b.Revision || 0) + 1, Provider: 'openai', Name: b.Name || accountRows[0]?.Name, Active: false, Auth: 'required', Workspace: '', CredentialRevision: '', Concurrency: 0, Priority: 0 } };
        accountRows = [value.Account];
        if (accountLost) throw new Error('private-server-diagnostic');
      } else if (route.endsWith('/login/begin')) value = { ID: 'attempt', URL: 'https://auth.openai.com/oauth/authorize?state=one-time-handoff' };
      else if (route.endsWith('/login/status')) value = { ID: 'attempt', State: accountUntracked ? 'untracked' : 'activated' };
      else if (route.endsWith('/login/cancel')) value = { ID: 'attempt', State: 'cancelled' };
      else throw new Error('fixture unavailable');
      return { ok: true, json: async () => structuredClone(value) };
    };
    document.querySelector('#task-project').value = 'project'; document.querySelector('#task-bearer').value = 'session-memory';
    document.querySelector('[data-connect]').requestSubmit(); document.querySelector('[data-page=settings]').click(); document.querySelector('[data-settings-tab=accounts]').click();
  })()`);
  await waitFor('!document.querySelector("[data-account-create-fields]").disabled');
  await evaluate(`document.querySelector('#account-new-name').value = '<script>account</script>'; document.querySelector('[data-account-create]').requestSubmit()`);
  await waitFor('!document.querySelector("[data-account-retry]").hidden');
  assert.match(await evaluate('document.querySelector("[data-account-command]").textContent'), /pending/);
  assert.equal(await evaluate('document.body.textContent.includes("private-server-diagnostic")'), false);
  await evaluate(`document.querySelector('[data-page=work]').click(); document.querySelector('#task-bearer').value = 'renewed'; document.querySelector('[data-connect]').requestSubmit(); document.querySelector('[data-page=settings]').click()`);
  await waitFor('!document.querySelector("[data-account-retry]").disabled');
  await evaluate(`accountLost = false; document.querySelector('[data-account-retry]').click()`);
  await waitFor('document.querySelector("[data-account-command]").textContent.includes("accepted") && !document.querySelector("[data-account-create-fields]").disabled');
  assert.equal(await evaluate('JSON.stringify(accountCalls.filter(([r]) => r.endsWith("/command"))[0][1]) === JSON.stringify(accountCalls.filter(([r]) => r.endsWith("/command"))[1][1])'), true);
  await evaluate(`document.querySelector('#account-choice').value = 'a'; document.querySelector('#account-choice').dispatchEvent(new Event('change')); document.querySelector('[data-account-login]').click()`);
  await waitFor('accountPopupURL.includes("one-time-handoff")');
  assert.equal(await evaluate('document.body.innerHTML.includes("one-time-handoff") || document.body.innerHTML.includes("auth.openai.com")'), false);
  await evaluate(`accountUntracked = true; document.querySelector('[data-page=work]').click(); document.querySelector('#task-bearer').value = 'new-operator-session'; document.querySelector('[data-connect]').requestSubmit(); document.querySelector('[data-page=settings]').click()`);
  await waitFor('!document.querySelector("[data-account-status]").disabled');
  await evaluate(`document.querySelector('[data-account-status]').click()`);
  await waitFor('document.querySelector("[data-account-login-status]").textContent.includes("untracked")');
  assert.equal(await evaluate('accountCalls.filter(([r]) => r.endsWith("/login/begin")).length'), 1);
  assert.equal(await evaluate('document.querySelector("[data-account-login]").disabled'), false);
  await evaluate(`accountUntracked = false; accountPopupURL = ''; document.querySelector('[data-account-login]').click()`);
  await waitFor('accountPopupURL.includes("one-time-handoff")');
  assert.equal(await evaluate('accountCalls.filter(([r]) => r.endsWith("/login/begin")).length'), 2);
  await evaluate(`document.querySelector('[data-account-status]').click()`);
  await waitFor('document.querySelector("[data-account-login-status]").textContent.includes("activated") && !document.querySelector("[data-account-edit-fields]").disabled');
  assert.equal(await evaluate('document.querySelector("[data-account-disable]").disabled'), true);
  await evaluate(`document.querySelector('#account-confirm').click(); document.querySelector('[data-account-disable]').click()`);
  await waitFor('document.querySelector("[data-account-command]").textContent.includes("revision 2") && !document.querySelector("[data-account-edit-fields]").disabled');
  await evaluate(`document.querySelector('#account-name').value = 'draft'; document.querySelector('#account-name').dispatchEvent(new Event('input', { bubbles: true })); accountRows[0].Revision = 3; document.querySelector('[data-account-refresh]').click()`);
  await waitFor('document.querySelector("[data-account-draft]").textContent.includes("충돌")');
  assert.equal(await evaluate('document.querySelector("#account-name").value'), 'draft');
  assert.equal(await evaluate('document.querySelector("[data-account-edit-fields]").disabled'), true);
  assert.equal(await evaluate('document.querySelector("[data-slot=global-settings] script") !== null'), false);
  await command('Emulation.setDeviceMetricsOverride', { width: 320, height: 740, deviceScaleFactor: 1, mobile: false });
  assert.equal(await evaluate('document.documentElement.scrollWidth <= innerWidth'), true);
  assert.equal(await evaluate('(Object.keys(localStorage).filter(key => key !== "theora.display").length + sessionStorage.length)'), 0);
  assert.equal(await evaluate('accountCalls.some(([r]) => /claim|dispatch|settle/.test(r))'), false);
  await evaluate('window.fetch = originalFetch; window.open = originalOpen');
  console.log('PASS: account browser registration, retry/reconnect, OAuth one-shot, disable confirmation, stale draft and narrow layout');
}
