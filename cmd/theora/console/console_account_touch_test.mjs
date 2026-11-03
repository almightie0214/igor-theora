import assert from 'node:assert/strict';
import {table,row,keys,posts,clear,sent,clearSent,advance,entries,point,openAccounts,installSettings} from './console_account_setup.mjs';
import {document,run,flush,move} from './console_dom_fixture.mjs';

await openAccounts();

const captureLosses=[];
document.addEventListener('lostpointercapture',event=>captureLosses.push(event.target));
function at(type,target,x,y,pointerType='touch'){point(type,target,x,y,pointerType);}
async function pull(target,y0,y1,end='pointerup',pointerType='touch'){
 at('pointerdown',target,24,y0,pointerType);
 at('pointermove',target,24,y0+10,pointerType);
 at('pointermove',target,24,y1,pointerType);
 if(end)at(end,target,24,y1,pointerType);
 await flush();
}
const handle=key=>row(key).querySelector('.order-handle');
const order=()=>keys();
const accountMove=()=>{const from=row('claude').getBoundingClientRect(),to=row('claude-2').getBoundingClientRect();return [from.top+10,to.top+35];};

{
 const before=order(), cell=row('claude').querySelector('[data-col=detail]'), [y0,y1]=accountMove();
 clear();await pull(cell,y0,y1);
 assert.deepEqual(order(),before,'a touch row swipe reordered accounts');
 assert.deepEqual(posts(),[],'a touch row swipe saved account order');
 assert.equal(run('dragPointer'),null);
}
{
 clear();
 const boundary=table().querySelector('[data-size=account]');
 boundary.closest('th').getBoundingClientRect=()=>({width:200,left:0,right:200,top:0,bottom:32});
 const before=order();
 at('pointerdown',boundary,100,16);at('pointermove',boundary,160,16);at('pointerup',boundary,160,16);await flush();
 assert.deepEqual(order(),before,'a column boundary reordered accounts');
 assert.deepEqual(posts(),[],'a column boundary saved account order');
 assert.notEqual(run(`localStorage.getItem('theora.table.accounts')`),null,'the boundary gesture did not reach column sizing');
}
for(const pointerType of ['touch','mouse','pen'])for(const origin of ['button','icon']){
 await restoredAccounts();
 const owner=handle('claude'),source=origin==='icon'?owner.querySelector('circle'):owner;
 assert.equal(owner.getAttribute('aria-label'),'순서 이동');
 assert.equal(owner.disabled,false);
 const [y0,y1]=accountMove();captureLosses.length=0;
 await pull(source,y0,y1,'pointerup',pointerType);
 if(pointerType==='touch' && origin==='icon')assert.ok(captureLosses.includes(source),'the implicit icon capture never transferred');
 assert.deepEqual(posts(),[{path:'/provider/order',body:{provider:'claude',accounts:['claude-2','claude','claude-3']}}],origin+' drop');
}
async function restoredAccounts(){await run('refresh(true)');await flush();clear();assert.deepEqual(order(),['claude','claude-2','claude-3']);}
async function cancelledAccount(end){
 await restoredAccounts();
 const owner=handle('claude'),source=owner.querySelector('circle'), [y0,y1]=accountMove(), before=order();
 captureLosses.length=0;
 at('pointerdown',source,24,y0);at('pointermove',source,24,y0+10);at('pointermove',source,24,y1);
 assert.ok(captureLosses.includes(source),'the icon capture did not transfer before cancellation');
 assert.equal(owner.closest('tbody').hasPointerCapture(1),true);
 assert.ok(run('state.dragging'),end+' never started the handle drag');
 assert.notDeepEqual(order(),before,end+' did not move the row before cancelling');
 if(end==='lostpointercapture')owner.closest('tbody').releasePointerCapture(1);else at(end,source,24,y1);
 at('pointerup',source,24,y1);await flush();
 assert.deepEqual(order(),before,end+' left the dragged account order');
 assert.deepEqual(posts(),[],end+' saved account order');
 assert.equal(run('state.dragging'),null);
}
await cancelledAccount('pointercancel');
await cancelledAccount('lostpointercapture');
await cancelledAccount('pointerout');
{
 await restoredAccounts();
 table().querySelector('th[data-col=usage] button').click();
 const before=order(), source=handle('claude'), [y0,y1]=accountMove();
 assert.equal(source.disabled,true,'a sorted account handle stayed operable');
 for(const pointerType of ['touch','mouse','pen']){
  clear();await pull(source,y0,y1,'pointerup',pointerType);
  assert.deepEqual(order(),before,'a sorted '+pointerType+' handle reordered accounts');
  assert.deepEqual(posts(),[],'a sorted '+pointerType+' handle saved account order');
  assert.equal(run('dragPointer'),null);
 }
}

await installSettings();
await move('/settings/roles');
run(`settingsServer.roles.implementer=[target('codex','sol'),target('codex','extra')];state.roleArrays.clear();state.roleEdited.clear();`);
await run('refresh(true)');await flush();clearSent();
const roles=()=>document.querySelector('[data-table=roles]');
const models=()=>Array.from(entries('implementer'),r=>r.dataset.model);
const roleHandle=()=>entries('implementer')[0].querySelector('.order-handle');
const roleMove=()=>{const from=entries('implementer')[0].getBoundingClientRect();return [from.top+10,from.top+85];};
assert.deepEqual(models(),['codex:sol','codex:extra']);
{
 const before=models(), cell=entries('implementer')[0].querySelector('[data-col=provider]'), [y0,y1]=roleMove();
 await pull(cell,y0,y1);await advance(500);
 assert.deepEqual(models(),before,'a touch row swipe reordered a role');
 assert.deepEqual(sent(),[],'a touch row swipe saved role order');
}
{
 const slider=entries('implementer')[0].querySelector('[name=effort]');
 assert.ok(slider,'the strength slider was not drawn');
 const before=models(), [y0,y1]=roleMove();
 clearSent();
 at('pointerdown',slider,24,y0);at('pointermove',slider,24,y1);
 slider.value=0;slider.oninput();slider.onchange();
 at('pointerup',slider,24,y1);await advance(500);
 assert.deepEqual(models(),before,'a slider gesture reordered a role');
 assert.equal(sent().length,1,'the slider edit did not reach autosave');
 assert.equal(sent()[0].path,'/settings/roles');
 assert.equal(sent()[0].body.role,'implementer');
 assert.deepEqual(sent()[0].body.entries.map(r=>r.model),['sol','extra'],'the slider edit saved a different order');
 assert.equal(sent()[0].body.entries[0].effort,'low');
}
{
 const boundary=roles().querySelector('[data-size=order]');
 boundary.closest('th').getBoundingClientRect=()=>({width:48,left:0,right:48,top:0,bottom:32});
 const before=models();
 clearSent();at('pointerdown',boundary,20,16);at('pointermove',boundary,80,16);at('pointerup',boundary,80,16);await flush();await advance(500);
 assert.deepEqual(models(),before,'a column boundary reordered a role');
 assert.deepEqual(sent(),[],'a column boundary saved role order');
 assert.notEqual(run(`localStorage.getItem('theora.table.roles')`),null,'the boundary gesture did not reach column sizing');
}
for(const pointerType of ['touch','mouse','pen'])for(const origin of ['button','icon']){
 await rolePair();
 const owner=roleHandle(),source=origin==='icon'?owner.querySelector('circle'):owner;
 assert.equal(owner.getAttribute('aria-label'),'순서 이동');
 assert.equal(owner.disabled,false);
 const [y0,y1]=roleMove();captureLosses.length=0;
 await pull(source,y0,y1,'pointerup',pointerType);await advance(500);
 if(pointerType==='touch' && origin==='icon')assert.ok(captureLosses.includes(source),'the implicit role icon capture never transferred');
 assert.equal(sent().length,1,origin+' role drop must save once');
 assert.equal(sent()[0].path,'/settings/roles');
 assert.equal(sent()[0].body.role,'implementer');
 assert.deepEqual(sent()[0].body.entries.map(r=>r.model),['extra','sol']);
 assert.deepEqual(models(),['codex:extra','codex:sol']);
}
async function rolePair(){
 run(`settingsServer.roles.implementer=[target('codex','sol'),target('codex','extra')];state.roleArrays.clear();state.roleEdited.clear();state.saveQueue.clear();state.saveDrafts.clear();`);
 await run('refresh(true)');await flush();clearSent();
 assert.deepEqual(models(),['codex:sol','codex:extra']);
}
async function cancelledRole(end){
 await rolePair();
 const owner=roleHandle(),source=owner.querySelector('circle'), [y0,y1]=roleMove(), before=models();
 captureLosses.length=0;
 at('pointerdown',source,24,y0);at('pointermove',source,24,y0+10);at('pointermove',source,24,y1);
 assert.ok(captureLosses.includes(source),'the role icon capture did not transfer before cancellation');
 assert.equal(owner.closest('tbody').hasPointerCapture(1),true);
 assert.ok(run('state.dragging'),end+' never started the role handle drag');
 assert.notDeepEqual(models(),before,end+' did not move the role row before cancelling');
 if(end==='lostpointercapture')owner.closest('tbody').releasePointerCapture(1);else at(end,source,24,y1);
 at('pointerup',source,24,y1);await flush();await advance(500);
 assert.deepEqual(models(),before,end+' left the dragged role order');
 assert.deepEqual(sent(),[],end+' saved role order');
 assert.equal(run('state.dragging'),null);
}
await cancelledRole('pointercancel');
await cancelledRole('lostpointercapture');
await cancelledRole('pointerout');
{
 await rolePair();
 roles().querySelector('[data-sort=model]').click();
 const before=models(), source=roleHandle(), [y0,y1]=roleMove();
 assert.notDeepEqual(before,['codex:sol','codex:extra'],'the model sort did not change the shown order');
 assert.equal(source.disabled,true,'a sorted role handle stayed operable');
 for(const pointerType of ['touch','mouse','pen']){
  clearSent();await pull(source,y0,y1,'pointerup',pointerType);await advance(500);
  assert.deepEqual(models(),before,'a sorted '+pointerType+' handle reordered a role');
  assert.deepEqual(sent(),[],'a sorted '+pointerType+' handle saved role order');
  assert.equal(run('dragPointer'),null);
 }
}
console.log('PASS pointer order: touch row swipe and column boundary do not save order; slider saves effort without reordering; touch/mouse/pen handle and icon drop save account and role order once; sort, pointercancel, capture loss and departure keep the previous order');
