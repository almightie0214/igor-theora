import assert from 'node:assert/strict';
import { writeFile } from 'node:fs/promises';
import path from 'node:path';
import { withBackendBrowser } from './backend-browser-driver.mjs';

// Use an explicitly running, isolated production Maestro -> Bridge server.
// No UI fixture server, transport interception, or alternative execution runner.
const origin = process.env.THEORA_TEST_ORIGIN, folder = process.env.THEORA_TEST_FOLDER;
assert.ok(origin && folder);
const post = async (route, body) => {
  const response = await fetch(origin + route, {method:'POST',headers:{Origin:origin,'Content-Type':'application/json'},body:JSON.stringify(body)});
  assert.equal(response.status,200); return response.json();
};
let opened;
const expectedPath = (await post('/api/projects/directories',{Path:folder})).Path;
const name = path.basename(expectedPath);
await withBackendBrowser({origin,project:process.env.THEORA_TEST_PROJECT,displayName:process.env.THEORA_TEST_NAME,localBypass:true}, async ({evaluate,wait,command}) => {
  await evaluate('document.querySelector("[data-open-connect]").click()');
  await wait('document.querySelector(".project-picker").open && document.querySelector("[data-project-recent] button") !== null');
  assert.equal(await evaluate('document.querySelector(".connection-panel").hidden'),true,'ID/key connection is hidden from the main flow');
  assert.equal(await evaluate('document.querySelector("[data-project-pick]").textContent'),'폴더 선택');
  const screenshot = async name => {
    const result = await command('Page.captureScreenshot',{captureBeyondViewport:false});
    await writeFile(path.join(process.env.TASK_TMP,name),Buffer.from(result.data,'base64'));
  };
  await evaluate('document.querySelector("[data-project-pick]").click()');
  await wait('!document.querySelector("[data-folder-browser]").hidden');
  await evaluate(`document.querySelector('[data-folder-path]').value=${JSON.stringify(folder)};document.querySelector('[data-folder-path-form]').requestSubmit()`);
  await wait(`document.querySelector('[data-folder-path]').value === ${JSON.stringify(expectedPath)} && !document.querySelector('[data-folder-select]').disabled`);
  await screenshot('projects-desktop.png');
  await command('Emulation.setDeviceMetricsOverride',{width:320,height:740,deviceScaleFactor:1,mobile:false});
  assert.equal(await evaluate('document.documentElement.scrollWidth <= innerWidth'),true);
  await screenshot('projects-mobile.png');
  await command('Emulation.setDeviceMetricsOverride',{width:1440,height:1000,deviceScaleFactor:1,mobile:false});
  const beforeCancel = await evaluate('document.querySelector("[data-project]").textContent');
  await evaluate('document.querySelector("[data-folder-select]").click(); document.querySelector("[data-project-close]").click()');
  await wait('!document.querySelector("[data-folder-select]").disabled');
  assert.equal(await evaluate('document.querySelector("[data-project]").textContent'),beforeCancel,'closing a pending open must not switch project');
  await evaluate('document.querySelector("[data-open-connect]").click()');
  await wait('document.querySelector(".project-picker").open');
  await evaluate('document.querySelector("[data-folder-select]").click()');
  await wait(`document.querySelector('[data-project]')?.textContent === ${JSON.stringify(name)} && document.querySelector('[data-list-status]')?.textContent.includes('목표')`);
  opened = (await post('/api/projects/query',{})).Projects.find(p=>p.Name===name);
  assert.ok(opened,'final UI folder selection registered the project');
  await evaluate('document.querySelector("[data-open-authoring]").click()');
  await wait('document.querySelector("#goal-template").options.length > 0');
  await evaluate(`for(const [field,value] of Object.entries({Title:'Folder connection check','Tasks.0.Title':'Minimal task','Tasks.0.Content':'Verify registration belongs to the selected folder; do not execute.'})) {
    const el=document.querySelector('[data-field="'+field+'"]');el.value=value;el.dispatchEvent(new Event('input'));
  } document.querySelector('[data-goal-authoring]').requestSubmit()`);
  await wait('!document.querySelector("[data-authoring-review]").hidden');
  await evaluate('document.querySelector("[data-publish-goal]").click()');
  await wait('document.querySelectorAll("[data-task]").length === 1');
  await evaluate('document.querySelector("[data-close-authoring]").click()');
  await screenshot('projects-connected.png');
  await command('Page.reload');
  await wait(`document.querySelector('[data-project]')?.textContent === ${JSON.stringify(opened.Name)} && document.querySelectorAll('[data-task]').length === 1`);
  const selected = await post('/api/flow/tasks/query',{Project:opened.Project});
  const seed = await post('/api/flow/tasks/query',{Project:process.env.THEORA_TEST_PROJECT});
  assert.equal(selected.Goals.length,1); assert.equal(seed.Goals.length,0);
  assert.equal((await post('/api/flow/control/query',{Project:opened.Project})).ExistingRuns,null,'opening/registering never starts work');
});
console.log('PASS: production folder registration, recent project switch/reload, owner-backed Goal registration, project isolation and desktop/mobile UI');
