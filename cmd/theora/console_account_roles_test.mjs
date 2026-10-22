import assert from 'node:assert/strict';
import {$,table,clear,point,hostile,box,safe,sent,clearSent,save,advance,role,entries,first,picks,pick,openAccounts,installSettings} from './console_account_setup.mjs';
import {document,run,flush,dispatch,move,V} from './console_dom_fixture.mjs';

await openAccounts();
await installSettings();
await move('/settings/roles');assert.equal(run('modelsReads'),1);await advance();assert.deepEqual(sent(),[]);
assert.equal(entries('reviewer')[0].querySelector('.toggle-state'),null);
const fastState=node=>[node.disabled,node.getAttribute('aria-hidden'),node.getAttribute('tabindex')];
assert.deepEqual(fastState(entries('reviewer')[0].querySelector('.fast-toggle')),[true,'true','-1'],'a model without Fast keeps its cell and is not operable');
assert.equal(run('readRoles().reviewer[0].service_tier'),'priority','an unavailable Fast cell changed the stored tier');
// A pending model read must not overwrite the edit or its unsent draft.
const fast=first().querySelector('.fast-toggle');assert.equal(fast.getAttribute('aria-label'),'빠른 모드');fast.click();assert.equal(fast.getAttribute('aria-pressed'),'true');
run('modelsHold=false;modelsRelease()');await flush();assert.equal(first().querySelector('.fast-toggle').getAttribute('aria-pressed'),'true');
await advance(499);assert.deepEqual(sent(),[]);await advance(1);assert.equal(sent().at(-1).body.entries[0].service_tier,'priority');
first().querySelector('.fast-toggle').click();await save();assert.equal(sent().at(-1).body.entries[0].service_tier,'default');
await run('refreshOnce()');assert.equal(run('modelsReads'),1);
// Only the six settings roles are displayed and saved; design uses room snapshots.
assert.equal(role('designer'),null);assert.deepEqual(Object.keys(sent().at(-1).body).sort(),['before','entries','role']);assert.equal(sent().at(-1).body.role,'implementer');
// Untouched children follow the accepted parent without their own POST or save marks.
for(const name of ['maestro','briefer']){assert.equal(entries(name)[0].dataset.model,first().dataset.model);assert.equal(role(name).querySelector('[data-save]').textContent,'');}
const nameButton=first().querySelector('.model-name'), menu=first().querySelector('.model-menu');
assert.equal(document.querySelector('.toggle-state'),null);
for(const body of document.querySelectorAll('tbody[data-role]')){
 const head=body.querySelector('.role-group'),group=head.querySelector('.group-head');
 assert.equal(head.querySelector('[data-action=role-add]').parent,group);assert.ok(group.querySelector('strong'));assert.equal(group.querySelectorAll('small').length,3);assert.ok(group.querySelector('.role-inherited'));
 for(const entry of body.querySelectorAll('tr[data-role-row]'))assert.equal(entry.querySelector('.model-name').querySelector('[data-icon=down]'),null);
}
assert.equal(nameButton.getAttribute('aria-haspopup'),'listbox');assert.equal(menu.getAttribute('role'),'listbox');assert.equal(menu.getAttribute('aria-label'),'모델');
assert.deepEqual(menu.querySelectorAll('[role="group"]').map(n=>n.getAttribute('aria-label')),['Codex','Claude','xAI','순서']);
assert.equal(role('implementer').querySelector('[data-save="role:implementer"]').getAttribute('role'),'status');for(const item of picks(first()))assert.equal(item.getAttribute('role'),'option');
assert.deepEqual(menu.querySelectorAll('.menu-head').map(n=>n.textContent),['Codex','Claude','xAI']);
assert.equal(picks(first()).find(n=>n.dataset.pick==='codex:sol').getAttribute('aria-selected'),'true');assert.ok(picks(first()).find(n=>n.dataset.pick==='codex:sol').querySelector('svg'));
assert.ok(picks(first()).some(n=>n.dataset.pick==='codex:retired'&&n.textContent.includes('(목록에 없음)')));
assert.ok(!picks(first()).some(n=>n.dataset.pick==='codex:extra'));assert.ok(picks(first()).some(n=>n.dataset.pick==='claude:a'));assert.doesNotMatch(menu.textContent,/\[object Object\]/);
assert.equal(nameButton.textContent,'sol','the trigger carries only the model name');assert.equal(first().querySelector('[data-col=provider]').textContent,'codex','the provider is its own column in the row');
nameButton.click();assert.equal(menu.hidden,false);assert.equal(nameButton.getAttribute('aria-expanded'),'true');
entries('reviewer')[0].querySelector('.model-name').click();assert.equal(menu.hidden,true);assert.equal(nameButton.getAttribute('aria-expanded'),'false');
document.body.click();assert.equal(entries('reviewer')[0].querySelector('.model-menu').hidden,true);
nameButton.click();dispatch('keydown',{target:document.activeElement,key:'ArrowDown'});assert.notEqual(document.activeElement.dataset.pick,'codex:sol');dispatch('keydown',{target:document.activeElement,key:'ArrowUp'});assert.equal(document.activeElement.dataset.pick,'codex:sol');
dispatch('keydown',{target:document.activeElement,key:'Escape'});assert.equal(menu.hidden,true);assert.equal(document.activeElement,nameButton);
dispatch('keydown',{target:picks(first()).find(n=>n.dataset.pick==='claude:a'),key:'Enter'});await save();assert.equal(first().querySelector('[data-col=provider]').textContent,'claude');assert.equal(first().querySelector('[name="effort"]').max,4);assert.equal(first().querySelector('.fast-toggle').disabled,true);assert.equal(sent().at(-1).body.entries[0].provider,'claude');assert.equal(picks(first()).find(n=>n.dataset.pick==='claude:a').getAttribute('aria-selected'),'true');assert.equal(picks(first()).find(n=>n.dataset.pick==='codex:sol').getAttribute('aria-selected'),'false');
pick(first(),'xai:x');await save();assert.equal(first().querySelector('[name="effort"]').max,1);
assert.deepEqual(fastState(first().querySelector('.fast-toggle')),[true,'true','-1']);assert.equal(first().querySelector('.toggle-state'),null);
pick(first(),'claude:a');await save();assert.equal(first().querySelector('[name="effort"]').max,4);
assert.deepEqual(fastState(first().querySelector('.fast-toggle')),[true,'true','-1']);assert.equal(first().querySelector('.toggle-state'),null);
// The row is drawn from the saved array, so a value put only on the DOM never reaches a save.
const rangeNow=()=>first().querySelector('[name="effort"]');
rangeNow().dataset.current='ultra';run('roleEffort(document.querySelector(\'tbody[data-role="implementer"] tr[data-role-row]\'))');
assert.match(first().querySelector('output').textContent,/ultra · 지원 목록에 없음/);assert.equal(rangeNow().disabled,false);
await save();assert.equal(sent().at(-1).body.entries[0].effort,'high','a DOM-only value reached the saved array');
// A value outside the support list that the saved array holds stays and a tier edit saves it unchanged.
run(`state.roleArrays.set('implementer',[{provider:'codex',model:'sol',effort:'ultra',service_tier:''}])`);
run('paintRole("implementer")');assert.match(first().querySelector('output').textContent,/ultra · 지원 목록에 없음/);
first().querySelector('.fast-toggle').click();await save();assert.equal(sent().at(-1).body.entries[0].effort,'ultra');assert.equal(sent().at(-1).body.entries[0].service_tier,'priority');
pick(first(),'claude:a');await save();
rangeNow().value='4';rangeNow().oninput();rangeNow().onchange();await save();assert.equal(sent().at(-1).body.entries[0].effort,'max');
// Drive the real role row with changing capability counts and selected indices.
const roleLevels=['low','medium','high','xhigh','max'];
for(const [levels,current,gaps,at] of [[roleLevels,'medium',4,1],[roleLevels.slice(0,4),'xhigh',3,3],[[],'max',1,0],[['high'],'high',1,0]]) {
 run(`state.settings.savedModels.claude.find(m=>m.id==='a').reasoning_efforts=${JSON.stringify(levels)}`);
 const range=rangeNow();range.dataset.current=current;run('roleEffort(document.querySelector(\'tbody[data-role="implementer"] tr[data-role-row]\'))');
 assert.equal(range.max,Math.max(0,levels.length-1));assert.equal(range.disabled,!levels.length);
 assert.equal(range.style.getPropertyValue('--gaps'),String(gaps));assert.equal(range.style.getPropertyValue('--at'),String(at));
 if(levels.length){range.value='0';range.oninput();assert.equal(range.style.getPropertyValue('--at'),'0');}
}
run(`state.settings.savedModels.claude.find(m=>m.id==='a').reasoning_efforts=${JSON.stringify(roleLevels)}`);
rangeNow().dataset.current='max';run('roleEffort(document.querySelector(\'tbody[data-role="implementer"] tr[data-role-row]\'))');
console.log('PASS role slider variables: five/index 1, four/index 3, zero and one level; input repaints index without changing disabled rules');
// A nil strength list shows the value and its note with no steps at all (§18.9, §5.9).
pick(first(),'codex:retired');await save();assert.equal(first().querySelector('[name="effort"]'),null,'a model with no strength list kept its slider');assert.match(first().querySelector('.effort-text').textContent,/max · 지원 미확인/);assert.deepEqual(fastState(first().querySelector('.fast-toggle')),[true,'true','-1']);
pick(first(),'xai:x');await save();
// Adding is not a save until a valid model has been selected; deletion never removes the last item.
clearSent();role('implementer').querySelector('[data-action="role-add"]').click();assert.equal(entries('implementer').at(-1).querySelector('.model-menu').hidden,false);await save();assert.deepEqual(sent(),[]);
pick(entries('implementer').at(-1),'codex:sol');await save();assert.equal(sent().at(-1).body.entries.length,2);
entries('implementer')[1].querySelector('[data-move="up"]').click();await save();assert.deepEqual(sent().at(-1).body.entries.map(r=>r.model),['sol','x']);
entries('implementer')[0].querySelector('[data-move="down"]').click();await save();assert.deepEqual(sent().at(-1).body.entries.map(r=>r.model),['x','sol']);
entries('implementer')[0].querySelector('[data-move="delete"]').click();await save();assert.deepEqual(sent().at(-1).body.entries.map(r=>r.model),['sol']);assert.equal(first().querySelector('[data-move="delete"]'),null);
// A field edit marks only its row; combined edits union rows; list edits mark this role only.
role('implementer').querySelector('[data-action="role-add"]').click();pick(entries('implementer').at(-1),'xai:x');await save();
role('reviewer').querySelector('[data-action="role-add"]').click();clearSent();
const pendingMarks=()=>document.querySelectorAll('[data-save]').filter(n=>n.querySelector('[data-icon=spinner]')).map(n=>n.dataset.save);
const savingMark=node=>{assert.equal(node.textContent,'');assert.equal(node.children.length,1);assert.equal(node.children[0].getAttribute('data-icon'),'spinner');assert.equal(node.getAttribute('aria-label'),'저장 중');assert.equal(node.title,'저장 중');};
let effort=first().querySelector('[name="effort"]');effort.value=0;effort.oninput();effort.onchange();
assert.deepEqual(pendingMarks(),['role:implementer']);savingMark(role('implementer').querySelector('[data-save]'));assert.equal(run('state.saveMarks.get("role:implementer").phase'),'pending');
const second=entries('implementer')[1].querySelector('[name="effort"]');second.value=0;second.oninput();second.onchange();
assert.deepEqual(pendingMarks(),['role:implementer']);run('settingsHold=true');await advance();
assert.equal(run('state.saveMarks.get("role:implementer").phase'),'saving');savingMark(role('implementer').querySelector('[data-save]'));
run('settingsHold=false;settingsRelease()');await flush();
const savedMark=role('implementer').querySelector('[data-save]');assert.equal(savedMark.textContent,'','a saved setting writes no label');assert.equal(savedMark.querySelector('[data-icon]'),null,'a saved setting shows no mark');assert.equal(savedMark.getAttribute('aria-label'),'');assert.equal(savedMark.title,'');
for(const entry of entries('implementer'))assert.equal(entry.querySelector('.model-name').querySelector('[data-icon=down]'),null);
assert.equal(sent().length,1);assert.equal(sent()[0].body.role,'implementer');assert.equal(sent()[0].body.entries.length,2);
entries('implementer')[1].querySelector('[data-move="up"]').click();assert.deepEqual(pendingMarks(),['role:implementer']);await save();
entries('implementer')[0].querySelector('[data-move="delete"]').click();await save();
assert.equal(entries('reviewer').length,2);pick(entries('reviewer')[1],'codex:sol');await save();assert.equal(sent().at(-1).body.role,'reviewer');assert.deepEqual(sent().at(-1).body.entries.map(r=>r.model),['retired','sol']);
// Shown selection is now the models table: its picked cell, provider group heads and refresh lock.
const modelsTable=()=>document.querySelector('[data-table="models"]');
assert.ok(modelsTable(),'the roles tab draws the models table');
const modelsCard=()=>$('models-card');
const mRow=key=>modelsCard().querySelector(`tr[data-key="${key}"]`);
const mBox=key=>mRow(key)?.querySelector(`[data-shown="${key}"]`);
assert.ok(modelsCard().parent.children.indexOf(modelsCard())<[...modelsCard().parent.children].findIndex(n=>n.querySelector('[data-table="roles"]')));
assert.equal(mBox('codex:sol').disabled,true);assert.match(modelsCard().textContent,/목록을 받지 못함 · 설정값만/);
assert.deepEqual(modelsTable().querySelectorAll('th').map(n=>n.dataset.col),['shown','model','window','efforts','fast','roles']);
assert.deepEqual(modelsTable().querySelectorAll('tbody').map(n=>n.dataset.provider),['codex','claude','xai','coral']);
let extra=mBox('codex:extra');extra.checked=true;extra.focus();dispatch('change',{target:extra});await save();assert.ok(sent().at(-1).body.shown.includes('codex:extra'));assert.deepEqual(sent().at(-1).body.capabilities['codex:extra'],{context_tokens:100,reasoning_efforts:['high','max'],service_tiers:[{id:'priority',name:'Fast',description:'extra'}]});assert.deepEqual(sent().at(-1).body.capabilities['xai:x'].reasoning_efforts,['low','high']);assert.equal(document.activeElement.dataset.shown,'codex:extra');assert.ok(picks(first()).some(n=>n.dataset.pick==='codex:extra'));
const savedCaps={context_tokens:234567,reasoning_efforts:['high','max'],service_tiers:[]};
assert.deepEqual(sent().at(-1).body.capabilities['claude:retained'],savedCaps,'a failed lookup erased saved capabilities during an unrelated model save');
run("state.settings.models.claude.find(m=>m.id==='retained').capability_lookup_failed=false");
assert.deepEqual(JSON.parse(run('JSON.stringify(settingsPayload("models").capabilities["claude:retained"])')),savedCaps,'provider failure alone must retain saved metadata');
run("state.settings.models.status.claude.ok=true;state.settings.models.claude.find(m=>m.id==='retained').capability_lookup_failed=true");
assert.deepEqual(JSON.parse(run('JSON.stringify(settingsPayload("models").capabilities["claude:retained"])')),savedCaps,'item failure alone must retain saved metadata');
run("state.settings.models.claude.find(m=>m.id==='retained').capability_lookup_failed=false");
assert.deepEqual(JSON.parse(run('JSON.stringify(settingsPayload("models").capabilities["claude:retained"])')),{context_tokens:234567,reasoning_efforts:['high','max'],service_tiers:null},'a successful response without a window keeps the saved window and its strengths, and drops old tier metadata');
run('state.settings.models.status.claude.ok=false;state.settings.models.status.codex.ok=false');
assert.deepEqual(JSON.parse(run('JSON.stringify(settingsPayload("models").capabilities["codex:extra"])')),sent().at(-1).body.capabilities['codex:extra'],'a later failure must retain the most recently saved metadata');
run('state.settings.models.status.codex.ok=true');
run(`modelCatalog.codex.push({id:'new-id',listed:true,context_tokens:100});modelCatalog.xai=[];modelCatalog.status.xai={ok:true};modelsHold=true;`);
const refreshButton=modelsCard().querySelector('[data-action="models-refresh"]');refreshButton.focus();refreshButton.click();await flush();
assert.equal(modelsCard().querySelector('[data-action="models-refresh"]').disabled,true);assert.match(modelsCard().querySelector('[data-action="models-refresh"]').getAttribute('aria-label'),/갱신 중/);
run('modelsHold=false;modelsRelease()');await flush();assert.equal(run('modelsReads'),2);assert.equal(document.activeElement.dataset.action,'models-refresh');assert.match(modelsCard().textContent,/새 모델|이 provider의 모델 없음/);
assert.match(mRow('codex:new-id').textContent,/새 모델/);assert.ok(!picks(first()).some(n=>n.dataset.pick==='codex:new-id'));
run('state.settings.models_shown=[];fillModelChoices()');assert.ok(picks(first()).some(n=>n.dataset.pick==='codex:new-id'));assert.ok(picks(first()).some(n=>n.dataset.pick==='codex:unknown'));
box.innerHTML=V.shownModelsCard({},[],{});assert.match(box.textContent,/목록 받는 중/);
// The models table is one searched list: the field narrows rows, a provider group it empties hides,
// the group head counts the picks, and a list with no match says so. 쓰는 모델만, on by default,
// keeps picked or role-used rows (§5.10, §18.9).
{
 const card=()=>$('models-card'), search=()=>card().querySelector('[data-models-search]');
 const hiddenAbove=node=>{for(let n=node;n;n=n.parentElement)if(n.hidden)return true;return false;};
 const shownKeys=()=>[...card().querySelectorAll('tr[data-key]')].filter(node=>!hiddenAbove(node)).map(node=>node.dataset.key);
 const groupLabels=()=>[...card().querySelectorAll('tbody[data-provider]')].filter(body=>!body.hidden).map(body=>body.querySelector('strong').textContent);
 const groupNote=provider=>card().querySelector(`tbody[data-provider="${provider}"] .menu-note`).textContent;
 const emptyNote=()=>{const node=card().querySelector('[data-models-empty]');return node&&!node.hidden?node:null;};
 const typeIn=async text=>{const field=search();field.focus();field.value=text;dispatch('input',{target:field});await flush();};
 const usedOnly=async on=>{const button=card().querySelector('[data-models-used]');if((button.getAttribute('aria-pressed')==='true')!==on)button.click();await flush();};
 run(`state.settings.models_shown=['codex:sol','claude:a'];state.modelsSearch='';state.modelsUsedOnly=true;fillModelChoices()`);
 assert.equal(search().getAttribute('aria-label'),'모델 찾기','the field names what it finds');
 assert.equal(card().querySelector('[data-models-used]').getAttribute('aria-pressed'),'true','쓰는 모델만 starts on');
 assert.equal(card().querySelector('[data-models-used]').textContent,'쓰는 모델만');
 assert.ok(shownKeys().includes('codex:sol')&&shownKeys().includes('claude:a'),'picked rows stay under 쓰는 모델만');
 assert.ok(!shownKeys().includes('codex:tabled'),'쓰는 모델만 hides an unpicked row');
 assert.equal(mRow('codex:sol').dataset.model,'sol','a row carries its model id');
 assert.match(mRow('codex:sol').querySelector('[data-col=model]').textContent,/사용 중/,'a model a role uses says so');
 assert.equal(mBox('codex:sol').disabled,true,'a role model stays chosen');
 assert.equal(mRow('codex:sol').querySelector('[data-col=roles]').textContent,'구현자 1 · 검토자 1 · 조율자 1 · 보고자 1','the roles cell names its users in role order');
 assert.equal(mRow('codex:sol').querySelector('strong').getAttribute('title'),'sol','a clipped model id keeps its whole name in the title');
 await usedOnly(false);
 assert.deepEqual(groupLabels(),['Codex','Claude','xAI','Coral'],'an empty search hides no group, so a provider still loading shows its note');
 assert.match(groupNote('claude'),/목록을 받지 못함 · 설정값만/,'a failed lookup says so beside the provider name');
 assert.match(card().querySelector('tbody[data-provider="codex"] .count').textContent,/\d+ \/ \d+/,'the group head counts its picks');
 // The head keeps one spanning cell and lays its name, note and count out inside it (§5.2).
 {
  const head=card().querySelector('tbody[data-provider="claude"] tr.provider-group td'), parts=[...head.querySelector('.group-head').children].map(node=>node.tagName.toLowerCase());
  assert.equal(head.getAttribute('colspan'),'6','the group head lost its spanning cell');
  assert.deepEqual(parts,['i','strong','small','span'],'the group head laid its parts out on the cell');
 }
 assert.ok(shownKeys().includes('codex:tabled'),'turning 쓰는 모델만 off shows the whole provider list');
 await typeIn('NEW');
 assert.deepEqual(shownKeys(),['codex:new-id'],'the search ignores letter case and keeps partial matches only');
 assert.deepEqual(groupLabels(),['Codex'],'a provider group the search empties hides with its head');
 await typeIn('nope');
 assert.deepEqual(shownKeys(),[]);
 assert.ok(emptyNote(),'a list with no match says so');
 assert.deepEqual(groupLabels(),[],'every provider group hides when no row matches');
 await typeIn('');
 assert.equal(emptyNote(),null,'clearing the search restores the whole list');
 assert.deepEqual(groupLabels(),['Codex','Claude','xAI','Coral']);
 await usedOnly(true);
}
// A repaint keeps the typed search, what it hid and the caret; the two memory states stay (§5.7).
{
 const card=()=>$('models-card'), search=()=>card().querySelector('[data-models-search]');
 const hiddenAbove=node=>{for(let n=node;n;n=n.parentElement)if(n.hidden)return true;return false;};
 const shownKeys=()=>[...card().querySelectorAll('tr[data-key]')].filter(node=>!hiddenAbove(node)).map(node=>node.dataset.key);
 card().querySelector('[data-models-used]').click();
 assert.equal(card().querySelector('[data-models-used]').getAttribute('aria-pressed'),'false');
 const field=search();field.focus();field.value='ne';dispatch('input',{target:field});
 // A real typist works mid-word; the caret and any selection must survive the repaint that follows.
 field.setSelectionRange(1,2,'backward');
 assert.deepEqual(shownKeys(),['codex:new-id','claude:retained'],'the search leaves one row per matching provider');
 run('fillModelChoices()');
 assert.equal(search().value,'ne','a repaint dropped the typed search');
 assert.deepEqual(shownKeys(),['codex:new-id','claude:retained'],'a repaint showed rows the search hides');
 assert.equal(document.activeElement,search(),'a repaint dropped the caret');
 assert.equal(search().selectionStart,1,'a repaint moved the caret');
 assert.equal(search().selectionEnd,2,'a repaint dropped the selected range');
 assert.equal(search().selectionDirection,'backward','a repaint dropped the selection direction');
 assert.equal(card().querySelector('[data-models-used]').getAttribute('aria-pressed'),'false','a repaint dropped 쓰는 모델만');
 run('state.modelsSearch="";state.modelsUsedOnly=true;state.settings.models_shown=["codex:new-id"];fillModelChoices()');
 assert.equal(search().value,'','the stored search cleared');
 assert.deepEqual(shownKeys(),['codex:sol','codex:retired','codex:new-id'],'the two memory states clear as stored');
}
// A window or strength list is edited in the model's own panel: only the parts this lookup did
// not give become edit buttons (§18.9).
run(`state.settings.models_shown=['codex:sol','codex:extra','claude:a','xai:x','claude:retained','codex:unknown','codex:tabled'];state.modelsSearch='';state.modelsUsedOnly=true;fillModelChoices()`);
const panel=()=>document.querySelector('.model-panel');
const closePanel=()=>{if(panel())document.body.click();};
const openPanel=async(key,part='window')=>{closePanel();const button=mRow(key)?.querySelector(`[data-model-edit="${key}"][data-edit-part="${part}"]`);assert.ok(button,key+' has no '+part+' edit button');button.click();await flush();assert.ok(panel(),'the edit panel did not open for '+key);return panel();};
const windowField=key=>panel()?.querySelector(`[data-window="${key}"]`);
const checkShown=async key=>{const node=mBox(key);node.checked=true;dispatch('change',{target:node});await save();};
const typeWindow=async (key,value)=>{const input=windowField(key);assert.ok(input,'missing window field for '+key);input.value=value;dispatch('input',{target:input});await save();};
// (a) A checked model whose lookup succeeded without a provider window gets the panel's window field.
clearSent();await checkShown('codex:unknown');
await openPanel('codex:unknown');
const unknownWindow=windowField('codex:unknown');assert.ok(unknownWindow);assert.equal(unknownWindow.value,'');assert.equal(unknownWindow.getAttribute('min'),'0');assert.equal(unknownWindow.getAttribute('aria-label'),'unknown 컨텍스트 창 (토큰)');
assert.ok(panel().querySelector('.model-efforts'),'a model with no strength list gets the level boxes');
await typeWindow('codex:unknown','300');
assert.equal(sent().at(-1).body.capabilities['codex:unknown'].context_tokens,300);
closePanel();run('document.activeElement=document.body;fillModelChoices()');
await openPanel('codex:unknown');
assert.equal(windowField('codex:unknown').value,'300','a saved edit is not shown as the stored window');
windowField('codex:unknown').focus();run('fillModelChoices()');
assert.equal(document.activeElement?.dataset?.window,'codex:unknown','a repaint dropped focus from the window field');
run('state.windowEdits.set("codex:unknown",321);paintModelPanel()');
assert.equal(windowField('codex:unknown').value,'321','an unsaved edit left the field');
run('state.windowEdits.delete("codex:unknown")');closePanel();
// Choosing strength boxes in the panel saves exactly the checked levels, like the window.
await openPanel('codex:unknown','efforts');
const levelBox=level=>panel().querySelector(`[data-effort][data-level="${level}"]`);
assert.equal(levelBox('high').checked,false);
for(const level of ['high','low'])levelBox(level).checked=true;dispatch('change',{target:levelBox('low')});await save();
assert.deepEqual(sent().at(-1).body.capabilities['codex:unknown'].reasoning_efforts,['low','high'],'the chosen strengths were not saved in their fixed order');
// A saved strength list outlives later unrelated models saves even though this lookup never gives one.
const otherBox=mBox('codex:extra');otherBox.checked=true;dispatch('change',{target:otherBox});await save();
assert.deepEqual(sent().at(-1).body.capabilities['codex:unknown'].reasoning_efforts,['low','high'],'an unrelated models save erased the saved strengths');
closePanel();await openPanel('codex:unknown','efforts');
assert.deepEqual(['low','medium','high','xhigh','max'].filter(level=>levelBox(level).checked),['low','high'],'the saved strengths left the boxes');
// 지우기 empties the stored strengths and the window this panel edits.
panel().querySelector('[data-action="models-clear"]').click();await save();
assert.deepEqual(sent().at(-1).body.capabilities['codex:unknown'].reasoning_efforts,[],'지우기 kept the stored strengths');
assert.equal(levelBox('low').checked,false,'지우기 left a level checked');
closePanel();
// An autosave repaint replaces the cell that opened the panel; Esc still returns to the same cell (§5.10).
await openPanel('codex:unknown');
windowField('codex:unknown').focus();
await typeWindow('codex:unknown','800');
assert.notEqual(mRow('codex:unknown'),null,'the repaint dropped the row');
dispatch('keydown',{target:windowField('codex:unknown')||panel(),key:'Escape'});await flush();
assert.equal(panel(),null,'Escape kept the panel open');
assert.equal(document.activeElement,mRow('codex:unknown').querySelector('[data-model-edit="codex:unknown"][data-edit-part="window"]'),'closing the panel after a repaint lost its cell');
run('state.windowEdits.delete("codex:unknown")');closePanel();
// (b) A table window is only a placeholder: leaving the field blank saves zero.
await openPanel('codex:tabled');
const tabled=windowField('codex:tabled');assert.ok(tabled);assert.equal(tabled.value,'');assert.equal(tabled.getAttribute('placeholder'),'1000000');
await typeWindow('codex:tabled','');
await checkShown('codex:new-id');
assert.equal(sent().at(-1).body.capabilities['codex:tabled'].context_tokens,0,'a table window became a stored window');
closePanel();
// (c) A window typed for a role model outside the saved list joins it.
await openPanel('codex:retired');
await typeWindow('codex:retired','555');
assert.ok(sent().at(-1).body.shown.includes('codex:retired'));
assert.equal(sent().at(-1).body.capabilities['codex:retired'].context_tokens,555);closePanel();
// (e) A provider window needs no field and is saved as given.
assert.equal(mRow('codex:extra').querySelector('[data-model-edit="codex:extra"][data-edit-part="window"]'),null);
assert.equal(sent().at(-1).body.capabilities['codex:extra'].context_tokens,100);
// (f) A failed lookup leaves both parts to a person but saves what was stored until they type.
run('document.activeElement=document.body;fillModelChoices()');
assert.ok(mRow('claude:retained').querySelector('[data-model-edit="claude:retained"][data-edit-part="window"]'),'a failed lookup leaves the window to a person');
assert.deepEqual(JSON.parse(run('JSON.stringify(settingsPayload("models").capabilities["claude:retained"])')),{context_tokens:234567,reasoning_efforts:['high','max'],service_tiers:[]},'a failed provider keeps its stored window and metadata');
// A window typed before the lookup fails is still the value sent, and stays stored afterwards.
run('settingsHold=true');await openPanel('codex:unknown');windowField('codex:unknown').value='640';dispatch('input',{target:windowField('codex:unknown')});await advance();
run('closeModelPanel();state.settings.models.status.codex.ok=false;settingsHold=false;settingsRelease()');await flush();
assert.equal(sent().at(-1).body.capabilities['codex:unknown'].context_tokens,640,'a lookup failure lost the typed window');
assert.equal(JSON.parse(run('JSON.stringify(settingsPayload("models").capabilities["codex:unknown"].context_tokens)')),640,'the saved edit left the stored window empty');
assert.deepEqual(JSON.parse(run('JSON.stringify(settingsPayload("models").capabilities["codex:tabled"])')),{context_tokens:0,reasoning_efforts:null,service_tiers:null},'a failed provider keeps its stored window without reviving metadata');
run('state.settings.models.status.codex.ok=true;fillModelChoices()');
// (g) A stored role entry carries only the target and its display settings.
clearSent();first().querySelector('.fast-toggle').click();await save();
assert.deepEqual(Object.keys(sent().at(-1).body.entries[0]).sort(),['effort','model','provider','service_tier']);
// (h) An explicit 0 or blank clears the stored window instead of restoring it.
clearSent();await openPanel('codex:retired');
await typeWindow('codex:retired','');
assert.equal(sent().at(-1).body.capabilities['codex:retired'].context_tokens,0,'a blank window kept the stored value');
assert.equal(windowField('codex:retired').value,'','the cleared window was drawn again');
assert.equal(JSON.parse(run('JSON.stringify(settingsPayload("models").capabilities["codex:retired"].context_tokens)')),0,'a cleared window came back from the stored value');
await typeWindow('codex:retired','777');assert.equal(sent().at(-1).body.capabilities['codex:retired'].context_tokens,777);
await typeWindow('codex:retired','0');
assert.equal(sent().at(-1).body.capabilities['codex:retired'].context_tokens,0,'a typed zero kept the stored value');
assert.equal(windowField('codex:retired').value,'','a typed zero was drawn as a stored window');closePanel();
// (i) A save already in flight keeps a newer selection and a newer window draft.
run(`for(const id of ['later','typed'])if(!state.settings.models.codex.some(m=>m.id===id))state.settings.models.codex.push({id,provider_tokens:0,context_tokens:0,listed:true});fillModelChoices();`);
clearSent();run('settingsHold=true');
const laterBox=mBox('codex:later');laterBox.checked=true;dispatch('change',{target:laterBox});await advance();
assert.equal(sent().length,1);assert.ok(!sent()[0].body.shown.includes('codex:typed'));
const typedDraft=mBox('codex:typed');typedDraft.checked=true;dispatch('change',{target:typedDraft});
await openPanel('codex:typed');
const typedField=windowField('codex:typed');assert.ok(typedField,'a newly checked model has no window field');
typedField.value='555';dispatch('input',{target:typedField});
run('settingsHold=false;settingsRelease()');await flush();
assert.ok(run('state.settings.models_shown').includes('codex:typed'),'an older reply dropped the newer selection');
assert.equal(mBox('codex:typed').checked,true,'an older reply drew the newer selection off');
assert.equal(windowField('codex:typed').value,'555','an older reply erased the newer window draft');
await advance();assert.equal(sent().length,2);
assert.ok(sent()[1].body.shown.includes('codex:typed'),'the newer draft lost its model');
assert.ok(sent()[1].body.shown.includes('codex:later'));
assert.equal(sent()[1].body.capabilities['codex:typed'].context_tokens,555,'the newer window draft was lost');
// (j) Typing a window confirms it without waiting for a later change event.
clearSent();run('settingsHold=true');
const laterOff=mBox('codex:later');laterOff.checked=false;dispatch('change',{target:laterOff});await advance();
assert.equal(sent().length,1);
const typedInput=windowField('codex:typed');assert.ok(typedInput,'a checked model has no window field');
typedInput.focus();typedInput.value='888';dispatch('input',{target:typedInput});
assert.equal(run('state.windowEdits.get("codex:typed")'),888,'typed text was not recorded as an edit');
run('settingsHold=false;settingsRelease()');await flush();
assert.equal(windowField('codex:typed').value,'888','a repaint erased the typed window');
assert.equal(document.activeElement?.dataset?.window,'codex:typed','a repaint dropped focus from the typed window');
await advance();assert.equal(sent().at(-1).body.capabilities['codex:typed'].context_tokens,888,'a typed window moved on to the next field unsaved');
assert.equal(run('state.windowEdits.size'),0,'the saved edit stayed pending');
closePanel();run('document.activeElement=document.body;fillModelChoices()');
await openPanel('codex:typed');
assert.equal(windowField('codex:typed').value,'888','the saved typed window was not the stored one');
// An unfinished number ("-", "1e") is not a blank: the stored window stays, not zero.
const halfInput=windowField('codex:typed');halfInput.focus();halfInput.value='';halfInput.badInput=true;dispatch('input',{target:halfInput});
assert.equal(run('state.windowEdits.size'),0,'an unfinished number became an edit');
assert.equal(JSON.parse(run('JSON.stringify(settingsPayload("models").capabilities["codex:typed"].context_tokens)')),888,'an unfinished number cleared the stored window');
// A negative keystroke is not an edit either.
const badInput=windowField('codex:typed');badInput.focus();badInput.value='-5';badInput.badInput=true;dispatch('input',{target:badInput});
assert.equal(run('state.windowEdits.size'),0,'a negative keystroke became an edit');
assert.equal(JSON.parse(run('JSON.stringify(settingsPayload("models").capabilities["codex:typed"].context_tokens)')),888,'a negative keystroke changed the stored window');
// Clearing it on purpose still clears the stored window.
halfInput.badInput=false;halfInput.value='';dispatch('input',{target:halfInput});await advance();
assert.equal(sent().at(-1).body.capabilities['codex:typed'].context_tokens,0,'a deliberate blank no longer cleared the stored window');
closePanel();
// 측정 fills the panel's missing parts like a person's own typing and then saves like one (§18.9).
{
 // Keep the fixture's saved selection and abilities: this block saves a selection of its own.
 const kept=run('JSON.stringify({shown:state.settings.models_shown,saved:state.settings.savedModels})');
 run(`measure.hold(true);measure.reply({context_tokens:4096,reasoning_efforts:['low','high']});state.modelsSearch='';state.modelsUsedOnly=false;fillModelChoices()`);
 await openPanel('codex:unknown');
 clearSent();
 const measureButton=part=>panel().querySelector(`[data-action="models-measure"][data-part="${part}"]`);
 assert.equal(measureButton('window').textContent,'창 측정');
 assert.equal(measureButton('efforts').textContent,'강도 측정');
 measureButton('window').click();
 await flush();
 const request=sent().find(entry=>entry.path==='/settings/models/measure');
 assert.ok(request,'창 측정 did not call the measure endpoint');
 assert.deepEqual(request.body,{provider:'codex',model:'unknown',window:true,efforts:false},'창 측정 asked for more than the window');
 assert.equal(measureButton('window').textContent,'측정 중…');
 assert.equal(measureButton('efforts').textContent,'강도 측정');
 assert.equal(windowField('codex:unknown').hasAttribute('disabled'),true,'the panel stayed editable while measuring');
 assert.equal(panel().querySelector('[data-effort][data-level="low"]').hasAttribute('disabled'),true);
 run('measureHold=false;measureRelease()');await flush();
 assert.equal(windowField('codex:unknown').value,'4096','the measured window did not fill the field');
 assert.equal(windowField('codex:unknown').hasAttribute('disabled'),false,'the panel stayed disabled after measuring');
 assert.equal(panel().querySelector('[data-effort][data-level="low"]').checked,false,'창 측정 filled the strengths');
 assert.equal(measureButton('window').textContent,'창 측정');
 measureButton('efforts').focus();run('paintModelPanel()');
 assert.equal(document.activeElement?.dataset?.part,'efforts','a repaint moved focus to the other 측정');
 clearSent();run('measure.hold(false)');
 measureButton('efforts').click();await flush();
 assert.deepEqual(sent().find(entry=>entry.path==='/settings/models/measure').body,{provider:'codex',model:'unknown',window:false,efforts:true},'강도 측정 measured the window again');
 assert.equal(panel().querySelector('[data-effort][data-level="low"]').checked,true);
 assert.equal(panel().querySelector('[data-effort][data-level="medium"]').checked,false,'a level outside the measured list was checked');
 await advance();
 const saved=sent().filter(entry=>entry.path==='/settings/models').at(-1);
 assert.equal(saved.body.capabilities['codex:unknown'].context_tokens,4096,'the measured window was not saved like a typed one');
 assert.deepEqual(saved.body.capabilities['codex:unknown'].reasoning_efforts,['low','high'],'the measured strengths were not saved like a typed one');
 assert.equal(run('state.windowEdits.size+state.effortEdits.size'),0,'a saved measurement stayed pending');
 // A failed part is shown in the panel and the input becomes editable again. The server answers a failed
 // part with a zero window beside its own error, so the stored window stays.
 run(`measure.reply({context_tokens:0,window_error:'창 실패'})`);
 measureButton('window').click();await flush();
 assert.deepEqual([...panel().querySelectorAll('.model-error')].map(node=>node.textContent),['측정 실패 (창 실패)'],'measured errors did not show in the panel');
 assert.equal(windowField('codex:unknown').hasAttribute('disabled'),false,'a failed measurement left the panel disabled');
 assert.equal(run('state.windowEdits.has("codex:unknown")'),false,'a failed window measurement became an edit');
 assert.equal(JSON.parse(run('JSON.stringify(settingsPayload("models").capabilities["codex:unknown"].context_tokens)')),4096,'a failed window measurement erased the stored window');
 run(`measure.reply({efforts_error:'강도 실패'})`);
 measureButton('efforts').click();await flush();
 assert.deepEqual([...panel().querySelectorAll('.model-error')].map(node=>node.textContent),['측정 실패 (강도 실패)'],'measured errors did not show in the panel');
 assert.deepEqual(JSON.parse(run('JSON.stringify(settingsPayload("models").capabilities["codex:unknown"].reasoning_efforts)')),['low','high'],'a failed strength measurement erased the stored strengths');
 // Closing the panel cancels a measurement that is still running.
 run('measure.hold(true)');
 measureButton('window').click();await flush();
 const running=run('state.editPanel.request');
 closePanel();await flush();
 assert.equal(panel(),null,'the panel stayed open');
 assert.equal(run('state.editPanel'),null,'closing the panel kept a running measurement');
 assert.equal(running.signal.aborted,true,'closing the panel did not cancel the measurement');
 run('measureHold=false;measureRelease()');await flush();
 run(`Object.assign(state.settings,${kept});fillModelChoices()`);
}
// §0 roles: a role row shows the same stored window and strengths the models table writes, so a
// measurement or typed value reaches the role row without leaving the tab (§18.9).
{
 const kept=run('JSON.stringify({shown:state.settings.models_shown,saved:state.settings.savedModels})');
 run(`settingsServer.roles.implementer=[target('codex','tabled')];state.roleArrays.clear();state.roleEdited.clear();
  state.settings.models_shown=['codex:tabled'];state.windowEdits.clear();state.effortEdits.clear();`);
 await run('refresh(true)');clearSent();
 assert.equal(first().querySelector('[name="effort"]'),null,'a model with no stored strengths kept a slider');
 assert.match(first().querySelector('.effort-text').textContent,/high · 지원 미확인/,'the role row did not say the strengths are unknown');
 assert.equal(first().querySelector('[data-col=window]').textContent,V.roleWindowText({window:0}),'the role row drew a window nobody stored');
 run(`measure.hold(true);measure.reply({context_tokens:2048,reasoning_efforts:['low','high']})`);
 await openPanel('codex:tabled');
 panel().querySelector('[data-action="models-measure"][data-part="window"]').click();await flush();
 run('measureHold=false;measureRelease()');await flush();
 panel().querySelector('[data-action="models-measure"][data-part="efforts"]').click();await flush();
 run('measureHold=false;measureRelease()');await flush();
 await advance();
 const measured=sent().filter(entry=>entry.path==='/settings/models').at(-1);
 assert.equal(measured.body.capabilities['codex:tabled'].context_tokens,2048,'the measured window was not saved');
 assert.deepEqual(measured.body.capabilities['codex:tabled'].reasoning_efforts,['low','high'],'the measured strengths were not saved');
 closePanel();
 const measuredRange=first().querySelector('[name="effort"]');
 assert.ok(measuredRange,'the role row kept its text after the measured strengths were stored');
 assert.equal(measuredRange.max,1,'the role row did not follow the measured strength list');
 assert.equal(first().querySelector('[data-col=window]').textContent,V.roleWindowText({window:2048}),'the role row did not follow the measured window');
 assert.equal(sent().filter(entry=>entry.path==='/settings/roles').length,0,'drawing the accepted abilities saved a role');
 // 지우기 empties the stored strengths and window, so the row goes back to text and a dash.
 await openPanel('codex:tabled');
 panel().querySelector('[data-action="models-clear"]').click();await advance();
 closePanel();
 assert.equal(first().querySelector('[name="effort"]'),null,'a cleared strength list kept its slider');
 assert.match(first().querySelector('.effort-text').textContent,/강도 미지원/,'the role row kept strengths 지우기 removed');
 assert.equal(first().querySelector('[data-col=window]').textContent,V.roleWindowText({window:0}),'the role row kept a window 지우기 removed');
 // Put the file and this page's stored abilities back for the checks that follow.
 run(`settingsServer.roles.implementer=[target('codex','sol')];Object.assign(state.settings,${kept});fillModelChoices()`);
 await run('refresh(true)');clearSent();
}
// Slider input is display-only, change queues a keepalive request; 400 stays at the matching entry.
clearSent();const range=()=>first().querySelector('[name="effort"]');range().value=0;range().oninput();await advance();assert.deepEqual(sent(),[]);assert.equal(range().getAttribute('aria-valuetext'),'low');
run('settingsStatus=400');range().onchange();await save();assert.equal(sent().at(-1).keepalive,true);assert.match(first().querySelector('.model-error').textContent,/roles.implementer\[0\]/);assert.equal(role('implementer').querySelector('[data-save]').innerHTML,'');assert.equal(role('implementer').querySelector('[data-save]').getAttribute('aria-label'),'');assert.equal(first().classList.contains('save-failed'),true);
run('settingsStatus=200');
// One POST in flight; a newer draft follows with the accepted list as its before.
clearSent();run('settingsHold=true');first().querySelector('.fast-toggle').click();await advance();assert.equal(sent().length,1);
first().querySelector('.fast-toggle').click();range().onchange();await advance();assert.equal(sent().length,1);
run('settingsHold=false;settingsRelease()');await flush();assert.equal(sent().length,2);assert.deepEqual(sent()[1].body.before,sent()[0].body.entries);assert.equal(run('state.saveDrafts.size'),0);assert.doesNotMatch($('toasts').textContent,/다른 곳에서 바뀌어/);
// Conflict discards queued changes and paints the server's file-shaped configuration.
clearSent();run('settingsReads.length=0;settingsHold=true;settingsStatus=409');first().querySelector('.fast-toggle').click();await advance();first().querySelector('.fast-toggle').click();
run('settingsHold=false;settingsRelease()');await flush();assert.equal(sent().length,1);assert.equal(first().dataset.model,'codex:sol');assert.equal(run('state.saveQueue.size'),0);assert.equal(run('state.saveDrafts.size'),0);assert.match($('toasts').textContent,/설정 파일이 다른 곳에서 바뀌어/);assert.deepEqual(Array.from(run('settingsReads')),['/api/settings?profiles=1']);run('settingsStatus=200');
// A conflict re-read must keep the file's stored capabilities out of the rows that carry provider lookups (§18.9).
// A window or strength list opens its edit panel only when the provider did not give it.
const windowEdit=key=>mRow(key)?.querySelector(`[data-model-edit="${key}"][data-edit-part="window"]`)||null;
run("state.settings.models=state.models=modelCatalog;settingsServer.models.codex.find(m=>m.id==='sol').context_tokens=50;document.activeElement=document.body;fillModelChoices()");
assert.ok(!windowEdit('codex:sol'),'the file window offered an edit cell while the provider gave one');
clearSent();run('settingsReads.length=0;settingsStatus=409');
const conflictBox=mBox('codex:new-id');conflictBox.checked=true;dispatch('change',{target:conflictBox});await save();
assert.equal(sent().at(-1).path,'/settings/models');assert.ok(Array.from(run('settingsReads')).includes('/api/settings?profiles=1'),'the conflict did not re-read the file');run('settingsStatus=200');
assert.ok(!windowEdit('codex:sol'),'a conflict re-read turned the file window into a provider lookup');
assert.equal(JSON.parse(run('JSON.stringify(settingsPayload("models").capabilities["codex:sol"].context_tokens)')),100,'a conflict re-read let the file window override the provider one');
console.log('PASS model conflict re-read: stored window 50 in the file, provider window 100 still hides the manual field and wins the next payload');
run("settingsServer.models.codex.find(m=>m.id==='sol').context_tokens=100");
// XSS payloads originate in the model API, including attribute and error-tooltip paths.
run(`modelCatalog.codex.push({id:${JSON.stringify(hostile)},listed:true,context_tokens:100});modelCatalog.status.claude.error=${JSON.stringify(hostile)};state.settings.models_shown=[];`);
$('models-card').querySelector('[data-action="models-refresh"]').click();await flush();
const evil=picks(first()).find(n=>n.dataset.pick==='codex:'+hostile);assert.ok(evil);safe(evil,hostile);safe($('models-card'),hostile);assert.ok($('models-card').querySelectorAll('small').some(n=>n.getAttribute('title')===hostile));
assert.ok($('models-card').querySelectorAll('[data-shown]').some(n=>n.dataset.shown==='codex:'+hostile));
evil.click();safe(first().querySelector('.model-name'),hostile);await save();assert.equal(sent().at(-1).body.entries[0].model,hostile);
box.innerHTML=V.settings(run('state.settings'),'roles');safe(box,hostile);assert.equal(box.querySelector('tbody[data-role="implementer"] tr[data-role-row]').dataset.model,'codex:'+hostile);
// Role pointer drag shares the real engine with accounts, including queued autosave.
pick(first(),'codex:sol');await save();role('implementer').querySelector('[data-action="role-add"]').click();pick(entries('implementer').at(-1),'codex:extra');await save();
clearSent();const dragCard=role('maestro');let dragEntry=entries('maestro')[0], line=dragEntry;
assert.equal(line.getAttribute('aria-roledescription'),'드래그로 순서 변경 · Alt+위/아래');
for(const target of [dragEntry.querySelector('[name="effort"]'),dragEntry.querySelector('[data-pick]')]){point('pointerdown',target,20,110);assert.equal(run('dragPointer'),null);}
point('pointerdown',line,20,110);point('pointermove',line,23,113);assert.equal(run('state.dragging'),null);point('pointerup',line,23,113);assert.deepEqual(sent(),[]);
// Start an ordinary debounce before dragging and let it expire mid-drag.
pick(entries('reviewer')[0],'codex:sol');await save();clearSent();
const reviewerEffort=entries('reviewer')[0].querySelector('[name="effort"]');reviewerEffort.dataset.current='low';reviewerEffort.onchange();dragEntry=entries('maestro')[0];line=dragEntry;point('pointerdown',line,20,110);point('pointermove',line,20,185);
assert.ok(run('state.dragging'));assert.equal(dragEntry.classList.contains('drag-placeholder'),true);
const ghost=document.querySelector('.drag-ghost'),position=ghost.style.transform;point('pointermove',line,30,190);assert.notEqual(ghost.style.transform,position);
await advance();assert.deepEqual(sent(),[]);point('pointerup',line,30,190);assert.equal(document.querySelector('.drag-ghost'),null);assert.equal(dragCard.dataset.edited,'true');
// The drop writes the role's array, so the rows are drawn again in the new order.
assert.deepEqual(Array.from(entries('maestro'),r=>r.dataset.model),['codex:extra','codex:sol']);
entries('maestro')[0].querySelector('.model-name').click();assert.equal(entries('maestro')[0].querySelector('.model-menu').hidden,true,'the click that ends a drag does not open the menu');await save();assert.equal(sent().length,2);assert.equal(sent()[0].body.role,'reviewer');assert.equal(sent()[1].body.role,'maestro');assert.deepEqual(sent()[1].body.entries.map(r=>r.model),['extra','sol']);
// Accepted explicit Maestro survives a cached tab round trip and later parent edits.
await move('/settings/accounts');await move('/settings/roles');first().querySelector('.fast-toggle').click();await save();
assert.equal(sent().at(-1).body.role,'implementer');assert.deepEqual(Array.from(entries('maestro'),r=>r.dataset.model),['codex:extra','codex:sol']);
assert.deepEqual(Array.from(entries('briefer'),r=>r.dataset.model),['codex:extra','codex:sol']);
// Explicit off replaces even a multi-entry optional list and serializes [] for file-key deletion.
for(const name of ['curator','retro']){
 pick(entries(name)[0],'codex:sol');await save();role(name).querySelector('[data-action="role-add"]').click();pick(entries(name).at(-1),'codex:extra');await save();
 pick(entries(name)[0],'');await save();assert.equal(role(name).dataset.off,'true');assert.deepEqual(sent().at(-1).body.entries,[]);assert.equal(entries(name).length,1);
}
// Unrelated controls without a change event must survive an in-flight role save.
for(const mode of ['tier','menu','slider']){
 run(`settingsServer.roles_inherited={maestro:'implementer',briefer:'maestro'};for(const name of Object.keys(settingsObjects))delete settingsObjects[name];
  for(const name of ['implementer','reviewer','maestro','briefer'])settingsServer.roles[name]=[target('codex','sol')];settingsServer.roles.curator=[];settingsServer.roles.retro=[];`);
 await run('refresh(true)');clearSent();run('settingsHold=true');
 const parentRange=first().querySelector('[name="effort"]');parentRange.value=0;parentRange.oninput();parentRange.onchange();await advance();
 const untouched=entries('reviewer')[0],tier=untouched.querySelector('.fast-toggle'),slider=untouched.querySelector('[name="effort"]'),modelMenu=untouched.querySelector('.model-menu');
 if(mode==='tier')tier.focus();
 if(mode==='menu')untouched.querySelector('.model-name').click();
 if(mode==='slider'){slider.focus();slider.value=0;slider.oninput();}
 const focused=document.activeElement;assert.equal(run('state.saveDrafts.has("role:reviewer")'),false);
 run('settingsHold=false;settingsRelease()');await flush();
 assert.ok(entries('reviewer')[0]===untouched,'unrelated role row replaced during '+mode);
 // The repaint may redraw the control inside the kept row; focus stays on that row's same control.
 const same=()=>document.activeElement===focused||(untouched.contains(document.activeElement)&&document.activeElement.className===focused.className&&document.activeElement.tagName===focused.tagName);
 assert.ok(mode==='menu'?untouched.contains(document.activeElement)&&document.activeElement.dataset.pick===focused.dataset.pick:same(),'focus lost during '+mode);
 if(mode==='tier'){assert.equal(tier.getAttribute('aria-pressed'),'false');untouched.querySelector('.fast-toggle').click();}
 if(mode==='menu'){assert.equal(modelMenu.hidden,false);pick(untouched,'claude:a');}
 if(mode==='slider'){assert.equal(slider.dataset.current,'low');untouched.querySelector('[name="effort"]').onchange();}
 await save();assert.equal(sent().length,2);assert.equal(sent()[1].body.role,'reviewer');assert.deepEqual(Array.from(run('settingsReplies')),[200,200]);
 if(mode==='tier')assert.equal(sent()[1].body.entries[0].service_tier,'priority');
 if(mode==='slider')assert.equal(sent()[1].body.entries[0].effort,'low');
}
// A parent accepted in this queue updates an inherited child's queued comparison baseline.
for(const [parent,child,partial] of [['implementer','maestro',false],['implementer','briefer',false],['maestro','briefer',false],['implementer','maestro',true],['maestro','curator',true],['maestro','retro',true]])for(const inFlight of [false,true]){
 run(`settingsServer.roles_inherited={maestro:'implementer',briefer:'maestro'};for(const name of Object.keys(settingsObjects))delete settingsObjects[name];
  for(const name of ['implementer','reviewer','maestro','briefer','curator','retro'])settingsServer.roles[name]=[target('codex','sol')];settingsReads.length=0;`);
 if(partial)run(`delete settingsServer.roles_inherited.${child};settingsObjects.${child}={};`);
 await run('refresh(true)');clearSent();run('settingsReads.length=0;settingsHold='+inFlight);
 const parentRange=entries(parent)[0].querySelector('[name="effort"]');parentRange.value=0;parentRange.oninput();parentRange.onchange();
 if(inFlight)await advance();
 const childRange=entries(child)[0].querySelector('[name="effort"]');childRange.value=4;childRange.oninput();childRange.onchange();
 if(inFlight){await advance();run('settingsHold=false;settingsRelease()');await flush();}
 await save();assert.equal(sent().length,2,parent+' -> '+child);assert.deepEqual(Array.from(run('settingsReplies')),[200,200]);assert.equal(sent()[1].body.role,child);assert.deepEqual(sent()[1].body.before,sent()[0].body.entries);
 assert.equal(run(`settingsServer.roles.${child}[0].effort`),'max');assert.equal(entries(child)[0].querySelector('[name="effort"]').dataset.current,'max');assert.equal(run('state.saveDrafts.size'),0);assert.equal(run('settingsReads.length'),0);
}
console.log('PASS role save overlap: untouched field focus/text, open model menu and active slider survive; full/partial inherited child drafts follow accepted parent baselines before dispatch and in flight');
// Server-resolved partial object inheritance updates every baseline, without replacing a pending role's controls.
run(`settingsServer.roles_inherited={briefer:'maestro'};settingsObjects.maestro={};settingsObjects.curator={effort:'high'};settingsObjects.retro={};
 settingsServer.roles.implementer=[target('codex','sol')];for(const name of ['maestro','briefer','curator','retro'])settingsServer.roles[name]=[target('codex','sol')];`);
await run('refresh(true)');clearSent();run('settingsHold=true');
const parentEffort=first().querySelector('[name="effort"]');parentEffort.dataset.current='low';parentEffort.onchange();await advance();
const draftSlider=entries('reviewer')[0].querySelector('[name="effort"]');draftSlider.dataset.current='max';draftSlider.onchange();
run('settingsHold=false;settingsRelease()');await flush();assert.equal(sent().length,1);assert.equal(entries('reviewer')[0].querySelector('[name="effort"]').dataset.current,'max');
for(const name of ['maestro','briefer','retro'])assert.equal(run(`state.settings.roles.${name}[0].effort`),'low');
assert.equal(run('state.settings.roles.curator[0].effort'),'high','its own partial object keeps its own field');
await advance();assert.equal(sent().length,2);assert.equal(sent()[1].body.role,'reviewer');assert.equal(run('state.saveDrafts.size'),0);
const curatorBefore=run('JSON.stringify(settingsServer.roles.curator)');
const curatorSlider=entries('curator')[0].querySelector('[name="effort"]');curatorSlider.dataset.current='medium';curatorSlider.onchange();await save();
assert.deepEqual(JSON.parse(curatorBefore)[0].provider,'codex');assert.equal(sent().at(-1).body.before[0].effort,'high');assert.equal(run('state.saveDrafts.size'),0);
// §0 확인 3 roles: the array is the authority, a sorted table refuses every reorder path, and a
// server index names the array that was sent (§18.9).
run(`settingsServer.roles_inherited={maestro:'implementer',briefer:'maestro'};for(const name of Object.keys(settingsObjects))delete settingsObjects[name];
 for(const name of ['reviewer','maestro','briefer','curator','retro'])settingsServer.roles[name]=[target('codex','sol')];
 settingsServer.roles.implementer=[target('codex','sol'),target('codex','extra'),target('codex','retired')];settingsRoleError='';`);
await run('refresh(true)');clearSent();
const rolesTable=()=>document.querySelector('[data-table="roles"]'),models=name=>Array.from(entries(name),r=>r.dataset.model);
const sortedRow=index=>entries('implementer').find(r=>r.dataset.roleRow===String(index));
assert.deepEqual(models('implementer'),['codex:sol','codex:extra','codex:retired']);
// (a) A sorted table shows another order, so no path moves a row.
rolesTable().querySelector('[data-sort="provider"]').click();
assert.equal(rolesTable().querySelector('th[data-col="provider"]').getAttribute('aria-sort'),'ascending');
assert.match(entries('implementer')[0].getAttribute('aria-roledescription'),/기본 순서에서만/,'a sorted row still offered dragging');
for(const key of ['ArrowUp','ArrowDown'])dispatch('keydown',{target:entries('implementer')[0],altKey:true,key});
await flush();assert.deepEqual(sent(),[],'a sorted table accepted Alt+arrow');
const sortedDrag=entries('implementer')[0];point('pointerdown',sortedDrag,20,110);assert.equal(run('dragPointer'),null,'a sorted table started a drag');
entries('implementer')[0].querySelector('.model-name').click();
const sortedMenu=entries('implementer')[0].querySelector('.model-menu');
assert.deepEqual(sortedMenu.querySelectorAll('[data-move="up"],[data-move="down"]').map(n=>n.disabled),[true,true],'a sorted menu offered a move');
sortedMenu.querySelector('[data-move="down"]').click();await flush();assert.deepEqual(sent(),[],'a sorted menu moved a row');
// Even when the sort happened while the menu was open, the action itself refuses the move.
run(`for(const n of document.querySelectorAll('[data-move="up"],[data-move="down"]'))n.disabled=false`);
sortedMenu.querySelector('[data-move="down"]').click();await flush();assert.deepEqual(sent(),[],'a sorted move reached the array');
entries('implementer')[0].querySelector('.model-name').click();await flush();assert.deepEqual(sent(),[]);
// (c) The server's index names an entry of the sent array; the mark stays on that row under a sort.
run(`settingsStatus=400;settingsRoleError='roles.implementer[1]: 창을 모른다. 사용 모델에서 창을 적어라'`);
sortedRow(0).querySelector('.fast-toggle').click();await save();
const named=()=>entries('implementer').find(r=>r.dataset.roleRow==='1');
assert.match(named().querySelector('.model-error').textContent,/roles\.implementer\[1\]/, 'the named row showed no error');
assert.equal(named().dataset.model,'codex:extra','the error named the wrong entry');
for(const other of entries('implementer'))if(other!==named())assert.equal(other.querySelector('.model-error').textContent,'','unrelated rows showed the error');
rolesTable().querySelector('[data-sort="order"]').click();
assert.deepEqual(models('implementer'),['codex:sol','codex:extra','codex:retired']);
assert.match(named().querySelector('.model-error').textContent,/roles\.implementer\[1\]/,'the mark left its row when the order changed');
run('settingsStatus=200;state.saveDrafts.clear();state.saveQueue.clear();state.saveMarks.clear()');clearSent();
// (b) Changing a strength and deleting two rows under a sort keeps the array order in the body.
rolesTable().querySelector('[data-sort="model"]').click();
assert.deepEqual(models('implementer'),['codex:extra','codex:retired','codex:sol'],'the model sort did not show another order');
const extraRow=sortedRow(1),extraSlider=extraRow.querySelector('[name="effort"]');
assert.equal(extraRow.dataset.model,'codex:extra');
extraSlider.value='1';extraSlider.oninput();extraSlider.onchange();await save();
assert.deepEqual(sent().at(-1).body.entries.map(r=>r.model),['sol','extra','retired'],'a sorted row saved its screen position');
assert.equal(sent().at(-1).body.entries[1].effort,'max','the strength edit missed its array entry');
assert.deepEqual(models('implementer'),['codex:extra','codex:retired','codex:sol'],'the strength edit dropped the shown order');
clearSent();
for(const model of ['codex:sol','codex:extra']){
 const target=Array.from(entries('implementer')).find(r=>r.dataset.model===model);
 target.querySelector('[data-move="delete"]').click();
}
await save();
assert.deepEqual(sent().at(-1).body.entries.map(r=>r.model),['retired'],'deletes under a sort lost the array order');
// (d) A late 400 for an array that has since changed stays on the role's save mark only.
run(`state.saveMarks.clear();state.saveDrafts.clear();state.saveQueue.clear();
 settingsServer.roles.implementer=[target('codex','sol'),target('codex','extra'),target('codex','retired')];
 settingsRoleError='roles.implementer[1]: 창을 모른다. 사용 모델에서 창을 적어라';settingsStatus=400;`);
await run('refresh(true)');clearSent();run('settingsHold=true');
entries('implementer')[0].querySelector('.fast-toggle').click();await advance();
assert.equal(sent().length,1,'the first role save was not sent');
assert.deepEqual(sent()[0].body.entries.map(r=>r.model),['sol','extra','retired']);
entries('implementer')[0].querySelector('[data-move="delete"]').click();await advance();
run('state.saveQueue.clear();state.saveDrafts.delete("role:implementer");clearTimeout(state.saveTimer);state.saveTimer=null;settingsHold=false;settingsRelease()');await flush();
assert.deepEqual(Array.from(run('settingsReplies')),[400]);
for(const row of entries('implementer'))assert.equal(row.querySelector('.model-error').textContent,'','the late error landed on a changed array row');
assert.match(role('implementer').querySelector('[data-save]').textContent,/roles\.implementer\[1\]/,'the role save mark did not carry the late error');
run('settingsStatus=200;state.saveMarks.clear();state.saveDrafts.clear()');
// (e) A stored value outside a one-item support list can still take that value.
run(`settingsServer.roles.implementer=[target('codex','sol')];
 settingsServer.models.claude.find(m=>m.id==='a').reasoning_efforts=['low'];
 settingsServer.roles.implementer[0]={provider:'claude',model:'a',effort:'high',service_tier:'default'};
 state.roleArrays.clear();state.roleEdited.clear();`);
await run('refresh(true)');clearSent();
assert.match(first().querySelector('output').textContent,/high · 지원 목록에 없음/);
const oneLevel=first().querySelector('[name="effort"]');assert.equal(oneLevel.max,0);assert.equal(oneLevel.disabled,false);
oneLevel.value='0';oneLevel.oninput();oneLevel.onchange();await save();
assert.equal(sent().at(-1).body.entries[0].effort,'low','a one-item list could not replace the stored value');
// (f) A role's rows never move into another role, and moving one role leaves the rest alone.
run(`settingsServer.roles_inherited={};settingsServer.roles.implementer=[target('codex','sol'),target('codex','extra')];settingsServer.roles.maestro=[target('codex','sol')];
 state.roleArrays.clear();state.roleEdited.clear();`);
await run('refresh(true)');clearSent();
const crossRow=entries('maestro')[0];point('pointerdown',crossRow,20,110);point('pointermove',crossRow,20,185);point('pointerup',crossRow,20,185);await flush();
assert.deepEqual(sent(),[],'a role row moved into another role');
assert.deepEqual(models('maestro'),['codex:sol']);assert.deepEqual(models('implementer'),['codex:sol','codex:extra']);
dispatch('keydown',{target:entries('implementer')[0],altKey:true,key:'ArrowDown'});await save();
assert.deepEqual(sent().at(-1).body.entries.map(r=>r.model),['extra','sol'],'Alt+arrow did not swap the role array');
assert.deepEqual(models('implementer'),['codex:extra','codex:sol']);
// (g) A role that gains its own array no longer claims it follows a parent.
run(`settingsServer.roles_inherited={maestro:'implementer'};for(const name of ['implementer','maestro'])settingsServer.roles[name]=[target('codex','sol')];
 state.roleArrays.clear();state.roleEdited.clear();`);
await run('refresh(true)');clearSent();
const inheritance=()=>role('maestro').querySelector('.role-inherited').textContent;
assert.equal(inheritance(),'구현자 설정을 따름');
const maestroSlider=entries('maestro')[0].querySelector('[name="effort"]');maestroSlider.dataset.current='low';maestroSlider.onchange();
assert.equal(inheritance(),'','an edited role still claimed to follow a parent');
await save();
assert.equal(run('settingsServer.roles_inherited.maestro'),undefined,'the server kept the inherited mark');
assert.equal(inheritance(),'','a saved role kept the parent note until the tab was reopened');
assert.deepEqual(models('maestro'),['codex:sol']);
console.log('PASS role inheritance note: a role with its own saved array stops claiming a parent, before and after the save reply');
console.log('PASS role table: sorted reorder refused on keyboard/drag/menu, sorted edit and deletes keep the substitute order, a server index names its sent array under a sort, a late error stays on the save mark, one-item list replaces a stored value, rows stay in their role');
