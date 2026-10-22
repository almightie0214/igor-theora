import assert from 'node:assert/strict';
import {$,table,row,sent,clearSent,save,role,first,openAccounts,installSettings} from './console_account_setup.mjs';
import {document,run,flush,dispatch,move} from './console_dom_fixture.mjs';

await openAccounts();
await installSettings();
await run('refresh(true)');await move('/settings/execution');assert.equal(run('modelsReads'),0);
assert.deepEqual(Array.from(run('settingsReads')),['/api/settings?profiles=1']);
const limit=$('max-parallel-tasks');assert.equal(limit.value,'2');assert.equal(limit.getAttribute('required'),'');assert.equal($('limits-section').querySelector('[data-save="limits"]').getAttribute('role'),'status');
limit.value='20';dispatch('input',{target:limit});await save();assert.deepEqual(sent(),[]);assert.match($('limits-section').querySelector('.model-error').textContent,/1~16/);
run('settingsStatus=400');limit.value='3';dispatch('input',{target:limit});await save();assert.equal(sent().at(-1).body.max_parallel_tasks,3);assert.match($('limits-section').querySelector('.model-error').textContent,/test refusal/);
run('state.saveDrafts.clear();state.saveQueue.clear();state.saveMarks.clear();settingsStatus=200');clearSent();
// The cache card shows the file's time and the period table read on this visit only (§18.9).
// A browser radio group unchecks its siblings; select one the same way here.
const chooseTtl=value=>{for(const input of document.querySelectorAll('#cache-section [data-cache]'))input.checked=input.value===value;dispatch('change',{target:document.querySelector(`#cache-section [data-cache][value="${value}"]`)});};
assert.equal(document.querySelector('#cache-section [data-cache]:checked').value,'1h');
assert.deepEqual(Array.from(run('cacheReads')),['?days=7']);
assert.deepEqual(Array.from(document.querySelectorAll('#cache-section [data-cache-report] tbody tr')).map(r=>r.dataset.cacheRow),['claude/1h','claude/5m']);
assert.match(document.querySelector('[data-cache-row="claude/1h"]').textContent,/Claude 1시간/);
const cells=row=>Array.from(document.querySelectorAll(`[data-cache-row="${row}"] td`)).map(n=>n.textContent);
assert.equal(cells('claude/1h').length,9);
assert.equal(cells('claude/1h')[0],'Claude 1시간');assert.equal(cells('claude/1h')[1],'4');assert.equal(cells('claude/1h')[2],'1 (25%)');
assert.equal(cells('claude/5m')[2],'1 (50%)');
const reasonCells=row=>cells(row).slice(3,8);
assert.deepEqual(reasonCells('claude/1h'),['1','0','0','0','0']);
assert.deepEqual(reasonCells('claude/5m'),['0','0','1','0','0']);
assert.match(document.querySelector('#cache-section [data-cache-report] small').textContent,/집계 시작/);
// A chosen time autosaves through the shared queue and clears the draft on success.
chooseTtl('5m');await save();
assert.equal(sent().at(-1).path,'/settings/cache');assert.equal(sent().at(-1).body.claude_ttl,'5m');
assert.equal(run('state.saveDrafts.has("cache")'),false);assert.equal(document.querySelector('#cache-section [data-cache]:checked').value,'5m');
// A refused save keeps the choice, shows the error on the card and offers a retry.
run('settingsStatus=400');chooseTtl('1h');await save();
assert.equal(document.querySelector('#cache-section [data-cache]:checked').value,'1h');assert.match(document.querySelector('#cache-section .model-error').textContent,/test refusal/);
run('settingsStatus=200');clearSent();
// Changing the period reads once for the new period and keeps rows for it.
const daysSelect=document.querySelector('[data-cache-days]');daysSelect.value='30';dispatch('change',{target:daysSelect});await flush();
assert.deepEqual(Array.from(run('cacheReads')),['?days=7','?days=30']);assert.equal(run('state.cacheDays'),'30');
assert.deepEqual(Array.from(document.querySelectorAll('[data-cache-days] option')).map(n=>[n.getAttribute('value'),n.hasAttribute('selected')]),[['1',false],['7',false],['30',true]]);
assert.equal(cells('claude/1h')[1],'9','the month reply did not paint');
// Leaving the tab forgets the visit so returning reads again instead of showing a stale table.
await move('/settings/accounts');await move('/settings/execution');await flush();
assert.deepEqual(Array.from(run('cacheReads')),['?days=7','?days=30','?days=30']);
// A failed read is an error on the card, never an empty zero table.
run(`cacheHold=true;cachePending.length=0`);daysSelect.value='1';dispatch('change',{target:daysSelect});await flush();
run('cacheFail=true');await run('cachePending[0].release()');await flush();
assert.match(document.querySelector('#cache-section [data-cache-report]').textContent,/cache rows unavailable/);assert.equal(document.querySelector('#cache-section [data-cache-report] table'),null);
run('cacheFail=false');
// A late failure from an abandoned period never replaces the newest table (§18.3).
run('cacheHold=true;cachePending.length=0;cacheFailFor.add("?days=1")');
daysSelect.value='1';dispatch('change',{target:daysSelect});await flush();
daysSelect.value='30';dispatch('change',{target:daysSelect});await flush();
run('cachePending.find(r=>r.search==="?days=30").release()');await flush();
assert.equal(cells('claude/1h')[1],'9','the newest period did not paint');
run('cachePending.find(r=>r.search==="?days=1").release()');await flush();
assert.equal(cells('claude/1h')[1],'9','a late failure replaced the newest table');
assert.doesNotMatch(document.querySelector('#cache-section [data-cache-report]').textContent,/cache rows unavailable/);
// The same in the other order: 7→30→7 keeps the second week read, not the first.
run('cachePending.length=0;cacheFailFor.clear();cacheTag=1');
daysSelect.value='7';dispatch('change',{target:daysSelect});await flush();
run('cacheTag=2');daysSelect.value='30';dispatch('change',{target:daysSelect});await flush();
run('cacheTag=3');daysSelect.value='7';dispatch('change',{target:daysSelect});await flush();
run('cachePending.filter(r=>r.search==="?days=7").at(-1).release()');await flush();
assert.equal(cells('claude/1h')[1],'7','the current week read did not paint');
run('cachePending.filter(r=>r.search==="?days=7").at(0).release()');await flush();
assert.equal(cells('claude/1h')[1],'7','an abandoned week read overwrote the current one');
run('cacheTag=0;cacheHold=false;for(const r of cachePending.splice(0))r.release()');await flush();
// A read still in flight when the tab is left never paints into the next visit (§18.3).
run('cacheHold=true;cachePending.length=0;cacheTag=5');
daysSelect.value='7';dispatch('change',{target:daysSelect});await flush();
assert.equal(run('cachePending.length'),1,'the first visit did not hold its read');
await move('/settings/accounts');
run('cacheTag=6');
await move('/settings/execution');await flush();
assert.equal(run('cachePending.length'),2,'re-entry did not read again');
run('cachePending.at(-1).release()');await flush();
assert.equal(cells('claude/1h')[1],'10','the re-entered visit did not paint its own reply');
// The first visit's read is still pending: its late success stays out of the table.
run('cachePending.at(0).release()');await flush();
assert.equal(cells('claude/1h')[1],'10','a previous visit reply overwrote the re-entered table');
// The same for a late failure: abandon a held read, paint the next visit, then fail it.
run('cachePending.length=0;cacheTag=7');
daysSelect.value='30';dispatch('change',{target:daysSelect});await flush();
assert.equal(run('cachePending.length'),1,'the abandoned month read did not start');
await move('/settings/accounts');
run('cacheTag=8');
await move('/settings/execution');await flush();
assert.equal(run('cachePending.length'),2,'the second re-entry did not hold both reads');
run('cachePending.at(-1).release()');await flush();
assert.equal(cells('claude/1h')[1],'17','the second re-entered visit did not paint its own reply');
run('cacheFailFor.add("?days=30");cachePending.at(0).release()');await flush();
assert.equal(cells('claude/1h')[1],'17','an abandoned visit failure replaced the re-entered table');
assert.doesNotMatch(document.querySelector('#cache-section [data-cache-report]').textContent,/cache rows unavailable/);
run('cacheFailFor.clear();cacheFail=false;cacheTag=0;cacheHold=false;for(const r of cachePending.splice(0))r.release()');await flush();
// A period with no rows still shows the collection start (§18.9).
run('cacheHold=true;cachePending.length=0;cacheTag=4');
run('cacheEmptyFor=new Set(["?days=1"])');daysSelect.value='1';dispatch('change',{target:daysSelect});await flush();
run('cachePending.at(-1).release()');await flush();
assert.equal(document.querySelector('#cache-section [data-cache-report] table'),null);
assert.match(document.querySelector('#cache-section [data-cache-report]').textContent,/이 기간에 기록이 없습니다/);
assert.match(document.querySelector('#cache-section [data-cache-report] small').textContent,/집계 시작/,'an empty period hid the collection start');
run('cacheEmptyFor.clear();cacheTag=0;cacheHold=false;for(const r of cachePending.splice(0))r.release()');await flush();
console.log('PASS execution cache card: file time selected, period read on tab open and change, reason counts with integer percent, autosave queue, refused save, failed read, empty period start and abandoned-period replies kept visible');
// Clear this block's kept draft and mark so later queue assertions count only their own kind.
run('state.saveDrafts.delete("cache");state.saveMarks.delete("cache");state.saveQueue.delete("cache")');
