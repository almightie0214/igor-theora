import assert from 'node:assert/strict';
import { withBackendBrowser } from './backend-browser-driver.mjs';
let raw=''; for await (const chunk of process.stdin) raw+=chunk;
const input=JSON.parse(raw);
const result=await withBackendBrowser(input,async({evaluate,wait,command})=>{
  await evaluate(`document.querySelector('[data-page=settings]').click(); document.querySelector('[data-settings-tab=execution]').click()`);
  await wait('!document.querySelector("[data-policy-fields]").disabled');
  // Deliver the real mutation to the real owner, then lose only the browser's
  // reply. No fake owner receipt or result is used in this acceptance test.
  await evaluate(`window.originalFetch=window.fetch; window.fetch=async(route,options)=>{const response=await originalFetch(route,options);if(route==='/api/flow/policy'){await response.text();throw Error('simulated reply loss');}return response;}; document.querySelector('#task-bearer').value=${JSON.stringify(input.token)}; document.querySelector('[data-connect]').requestSubmit()`);
  await wait('!document.querySelector("[data-policy-fields]").disabled');
  await evaluate('document.querySelector("[data-policy-form]").requestSubmit()');
  await wait('!document.querySelector("[data-settings-retry]").hidden');
  const before=await evaluate('JSON.parse(document.querySelector("[data-settings-command-json]").textContent).payload');
  await command('Page.reload');
  await wait('!!document.querySelector("[data-connect]") && !window.originalFetch');
  assert.equal(await evaluate('document.querySelector("#task-project").value'),'project');
  // An expired authentication retry must preserve the exact unresolved command.
  await evaluate(`document.querySelector('#task-bearer').value='expired-test-session'; document.querySelector('[data-connect]').requestSubmit()`);
  await wait('!document.querySelector("[data-settings-retry]").hidden');
  await evaluate('document.querySelector("[data-settings-retry]").click()');
  await wait('document.querySelector("[data-settings-command]").textContent.includes("인증이 만료")');
  await evaluate(`document.querySelector('#task-bearer').value=${JSON.stringify(input.token)}; document.querySelector('[data-connect]').requestSubmit()`);
  await wait('!document.querySelector("[data-settings-retry]").disabled');
  await evaluate('document.querySelector("[data-settings-retry]").click()');
  await wait('document.querySelector("[data-settings-command]").textContent.includes("저장됨")');
  const recovered=await evaluate('JSON.parse(document.querySelector("[data-settings-command-json]").textContent)');
  assert.deepEqual(recovered.payload,before);
  assert.equal(recovered.receipt.Revision,1);
  return recovered;
});
process.stdout.write(JSON.stringify(result));
