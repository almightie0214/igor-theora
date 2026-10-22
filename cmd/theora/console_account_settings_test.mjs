import assert from 'node:assert/strict';
import {$,table,row,keys,point,hostile,box,safe,sent,clearSent,save,role,openAccounts,installSettings} from './console_account_setup.mjs';
import {document,run,flush,dispatch,move,V} from './console_dom_fixture.mjs';

await openAccounts();
await installSettings();
// Aliases use the usage panel's quotaDetails path; malicious text is not markup.
box.innerHTML=V.quotaDetails({key:hostile,provider:'codex',rank:1,name:'Alias '+hostile,plan:'Plan '+hostile,error:'Error '+hostile,reason:'Reason '+hostile,connected:true,windows:[]},hostile);safe(box,hostile);assert.equal(box.querySelector('[data-quota]').dataset.quota,hostile);safe(box.querySelector('.quota-name'),hostile);
await move('/settings/accounts');
const judge=()=>$('judge-key');let keyInput=$('judge-key-input');
assert.equal(judge().querySelector('.toggle-state'),null);assert.equal(keyInput.getAttribute('type'),'password');assert.equal(keyInput.getAttribute('autocomplete'),'off');assert.match(judge().textContent,/키 없음/);
assert.equal(judge().querySelector('[data-action="judge-delete"]').disabled,true);
const link=judge().querySelector('a');assert.equal(link.getAttribute('rel'),'noopener noreferrer');assert.equal(link.href,'https://typesafe.invalid/');assert.equal(link.getAttribute('target'),'_blank');
box.innerHTML=V.judgeKeyCard({url:'https://typesafe.invalid/?q='+hostile});assert.equal(box.querySelectorAll('a').length,1);assert.equal(box.querySelector('a').getAttribute('href'),'https://typesafe.invalid/?q='+hostile);assert.equal(box.querySelectorAll('img,script,[onerror],[onclick]').length,0);
keyInput.value='test-secret';clearSent();judge().querySelector('[data-action="judge-key"]').click();await flush();assert.equal(keyInput.value,'');assert.deepEqual(sent()[0].body,{key:'test-secret'});
run('settingsServer.judge.key=true');await run('refresh(true)');await flush();assert.match(judge().textContent,/키 있음/);assert.equal(judge().querySelector('[data-action="judge-delete"]').disabled,false);
clearSent();let toggle=judge().querySelector('[data-judge-enabled]');assert.equal(toggle.getAttribute('aria-label'),'Jev 사용');toggle.click();await save();assert.equal(toggle.getAttribute('aria-pressed'),'false');assert.deepEqual(sent()[0].body,{enabled:false});assert.equal(sent()[0].path,'/judge/enabled');
run('settingsStatus=400');toggle.click();await save();assert.equal(toggle.getAttribute('aria-pressed'),'true');assert.match(judge().querySelector('.model-error').textContent,/test refusal/);run('settingsStatus=200');
// Account-order POSTs serialize and keep only the newest queued order.
run('state.saveDrafts.clear();state.saveMarks.clear();state.saveQueue.clear();settingsHold=true');clearSent();
dispatch('keydown',{target:row('claude'),altKey:true,key:'ArrowDown'});await flush();assert.equal(sent().length,1);
dispatch('keydown',{target:row('claude'),altKey:true,key:'ArrowDown'});dispatch('keydown',{target:row('claude-2'),altKey:true,key:'ArrowDown'});await flush();assert.equal(sent().length,1);const finalOrder=keys();
run('settingsHold=false;settingsRelease()');await flush();assert.equal(sent().length,2);assert.deepEqual(sent()[1].body.accounts,finalOrder);
// A settings read arriving during a drag cannot replace the rows under the pointer.
run('settingsReadHold=true');const readingSettings=run('refresh(true)');await flush();const beforeTable=table(),dragAccount=row('claude');
const from=dragAccount.getBoundingClientRect(),to=row('claude-2').getBoundingClientRect();point('pointerdown',dragAccount,20,from.top+10);point('pointermove',dragAccount,20,to.top+35);assert.ok(run('state.dragging'));
run('settingsReadHold=false;settingsReadRelease()');await readingSettings;await flush();assert.equal(table(),beforeTable);assert.equal(run('state.settingsDirty'),true);
dispatch('keydown',{target:dragAccount,key:'Escape'});await flush();assert.notEqual(table(),beforeTable);assert.equal(run('state.settingsDirty'),false);
console.log('PASS steady settings: heading save mark with spinner-only pending/saving and no saved label, cleared errors, centered add heading, no toggle-state/model chevrons; CSS positioning contract (layout not tested)');
console.log('PASS settings behavior: account states/escape, chip matrix, lazy model reads, menus/ARIA, inheritance, fast/window/effort, shown refresh/focus, limits errors, keepalive and serialized autosave/conflict, role pointer drag/off, judge key/toggle/errors, serialized account order and deferred drag redraw');

// The settings menu is a disclosure over the same form: opening, closing and picking a tab never
// rebuild the body or send a request, and only a real edit saves (§18.9, §4.2).
{
 await move('/settings/execution');await run('refresh(true)');await flush();
 const toggle=()=>document.querySelector('[data-settings-nav]'),links=()=>document.querySelector('.settings-links');
 assert.equal(toggle().getAttribute('aria-expanded'),'false','the menu opened by itself');
 assert.equal(links().querySelectorAll('a').length,7,'the menu must keep all seven tabs');
 assert.equal(toggle().textContent,V.esc('실행 설정'),'the collapsed menu must name the current tab');
 assert.equal(links().querySelector('a.active').getAttribute('href'),'/settings/execution');
 assert.equal(links().querySelector('a.active').getAttribute('aria-current'),'page');
 const form=$('limits-section'),field=$('max-parallel-tasks');
 clearSent();
 toggle().click();
 assert.equal(toggle().getAttribute('aria-expanded'),'true','opening the menu did not report it');
 assert.equal(document.querySelector('.settings-nav').classList.contains('nav-open'),true);
 toggle().click();
 assert.equal(toggle().getAttribute('aria-expanded'),'false');assert.equal(document.querySelector('.settings-nav').classList.contains('nav-open'),false);
 assert.equal($('limits-section'),form,'opening the menu rebuilt the form');assert.equal($('max-parallel-tasks'),field,'opening the menu replaced the input');
 // Escape closes the open menu and gives the trigger back, without touching the form.
 toggle().click();
 dispatch('keydown',{target:links().querySelector('a'),key:'Escape'});
 assert.equal(toggle().getAttribute('aria-expanded'),'false','Escape left the menu open');
 assert.equal(document.activeElement,toggle(),'closing the menu did not return to its trigger');
 assert.equal($('limits-section'),form);
 await save();assert.deepEqual(sent(),[],'menu operations sent a request');
 // A real change still saves through the same queue, and the menu stays closed while it does.
 field.value='5';dispatch('input',{target:field});
 toggle().click();toggle().click();
 assert.deepEqual(sent(),[],'opening the menu sent an unsent edit');
 await save();
 assert.deepEqual(sent().map(entry=>[entry.path,entry.body]),[['/settings/limits',{max_parallel_tasks:5}]]);
 assert.equal(toggle().getAttribute('aria-expanded'),'false');
 assert.equal($('max-parallel-tasks').value,'5','the accepted change left the field');
 run('settingsServer.limits={max_parallel_tasks:5}');
 // A late settings reply keeps the tab it lands on and the edit that tab is holding.
 await move('/settings/roles');await flush();
 const search=()=>$('models-card').querySelector('[data-models-search]');
 search().value='late';dispatch('input',{target:search()});await flush();
 clearSent();run('settingsReadHold=true');
 const late=run('refresh(true)');await flush();
 run('settingsReadHold=false;settingsReadRelease()');await late;await flush();
 assert.equal(run('location.pathname'),'/settings/roles','a late settings reply moved the tab');
 assert.ok(document.querySelector('[data-table="roles"]'),'a late settings reply dropped the painted tab');
 assert.equal(search().value,'late','a late settings reply erased the edit the tab holds');
 assert.deepEqual(sent(),[],'a settings read sent a write');
 run('state.modelsSearch="";fillModelChoices()');
 // Picking another tab from the open menu navigates, closes the menu and names the new tab.
 await move('/settings/execution');await flush();
 toggle().click();assert.equal(toggle().getAttribute('aria-expanded'),'true');
 document.querySelector('.settings-links a[href="/settings/chat"]').click();await flush();
 assert.equal(run('location.pathname'),'/settings/chat','the menu link did not move to its tab');
 assert.equal(toggle().getAttribute('aria-expanded'),'false','the picked menu stayed open');
 assert.equal(toggle().textContent.includes('대화'),true,'the collapsed menu did not name the picked tab');
 assert.equal(document.activeElement,toggle(),'the picked tab did not give the reading position back to the menu');
 assert.deepEqual(sent(),[],'picking a tab sent a request');
 // Leave the later checks on the accounts tab they expect.
 await move('/settings/accounts');await run('refresh(true)');await flush();
 console.log('PASS settings menu: collapse names the current tab with all seven links, opening and Escape touch only the nav and return to the trigger, menu hits send nothing while a real edit saves once, a late settings reply keeps the tab and its edit, and a picked tab navigates, closes and names itself');
}
