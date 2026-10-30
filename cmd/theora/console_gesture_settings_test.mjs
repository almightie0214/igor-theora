import assert from 'node:assert/strict';
import {boot,run,flush,move,dispatch,$,document,storage,requests,writes,apiOverrides,eventStream,mediaChange,viewport,viewportEvent,html} from './console_dom_fixture.mjs';
const q=s=>document.querySelector(s),button=(action,sequence)=>q(`[data-action="${action}"]${sequence?`[data-sequence="${sequence}"]`:''}`);
const snapshot=()=>JSON.parse(run('JSON.stringify(gesturePreferences.read())'));
const saved=()=>JSON.parse(storage.get('theora.gestures.browser'));
const input=value=>{const field=$('gesture-sequence');field.value=value;dispatch('input',{target:field});};
const choose=value=>{const field=$('gesture-action');field.value=value;dispatch('change',{target:field});};
const confirm=async()=>{button('gesture-confirm').click();await flush();};
function clock() {
 run(`const gestureTimers=new Map(),gestureTimeout=setTimeout,gestureClear=clearTimeout;let gestureTimerID=100000;
 setTimeout=(fn,ms)=>ms===500?(gestureTimers.set(++gestureTimerID,fn),gestureTimerID):gestureTimeout(fn,ms);
 clearTimeout=id=>{if(!gestureTimers.delete(id))gestureClear(id);};`);
}
async function timer() {
 const jobs=run('[...gestureTimers.values()]');run('gestureTimers.clear()');for(const job of jobs)job();await flush();
}
async function start(webview=null) {
 boot('http://fixture.invalid/settings/gestures',html,false,null,webview);await flush();clock();
 assert.ok($('gesture-settings'),'direct SPA boot did not open gesture settings');
}
storage.clear();requests.length=0;writes.length=0;
await start();
assert.equal(requests.some(path=>path.startsWith('/api/settings')),false,'client preferences required server settings');
assert.equal(button('gesture-toggle').getAttribute('aria-pressed'),'true');
assert.equal($('gesture-bindings').children.length,4);
const toggle=button('gesture-toggle');toggle.focus();toggle.click();await flush();
assert.equal(snapshot().enabled,false,'toggle did not change the shared execution snapshot');
assert.equal(document.activeElement,toggle);
assert.equal(storage.has('theora.gestures.browser'),false,'autosave did not wait for the valid edit timer');
await timer();assert.equal(saved().enabled,false);
assert.equal(q('[data-save="gestures"]').textContent,'');
await start();assert.equal(button('gesture-toggle').getAttribute('aria-pressed'),'false','a new console lost the saved OFF choice');

const add=button('gesture-add');add.click();await flush();
assert.equal(document.activeElement,$('gesture-sequence'));assert.equal($('gesture-dialog').getAttribute('aria-label'),'매핑 추가');
assert.deepEqual($('gesture-action').options.map(n=>n.getAttribute('value')),['back','forward','top','bottom','reload','new-chat','tasks','done','usage','settings']);
const before=snapshot();input('DR');choose('bottom');
await timer();assert.deepEqual(snapshot(),before,'unconfirmed pair entered the execution snapshot');
button('gesture-cancel').click();await flush();assert.deepEqual(snapshot(),before);assert.equal(document.activeElement,add);
add.click();input('↓ → →');choose('top');await confirm();
assert.equal($('gesture-dialog'),null);assert.deepEqual(snapshot().bindings.at(-1),{sequence:'DR',action:'top'});
assert.equal(saved().bindings.length,4,'mapping skipped the autosave queue');
await timer();assert.deepEqual(saved(),snapshot());assert.equal($('gesture-bindings').children.at(-1).querySelector('code').textContent,'↓→');assert.match($('gesture-bindings').children.at(-1).textContent,/맨 위/);

const edit=button('gesture-edit','DR');edit.click();input('u l');choose('forward');
$('gesture-form').dispatchEvent({type:'submit',bubbles:true,preventDefault(){this.defaultPrevented=true;}});await flush();
assert.equal(snapshot().bindings.some(b=>b.sequence==='DR'),false);
assert.deepEqual(snapshot().bindings.at(-1),{sequence:'UL',action:'forward'});
assert.equal(document.activeElement,button('gesture-add'),'renamed opener did not fall back to add');
const valid=snapshot();button('gesture-add').click();
for(const [value,action,message] of [['← l','back',/이미/],['RX','back',/확인/],['UD','execute',/확인/]]) {
 input(value);choose(action);await confirm();
 assert.ok($('gesture-dialog')?.open);assert.match($('gesture-error').textContent,message);
 assert.deepEqual(snapshot(),valid,'invalid pair changed execution preferences');
}
input('DU');choose('back');
dispatch('keydown',{key:'Escape',target:$('gesture-action'),preventDefault(){this.defaultPrevented=true;}});await flush();
assert.equal($('gesture-dialog'),null);assert.deepEqual(snapshot(),valid);
button('gesture-delete','L').click();assert.match($('gesture-dialog').textContent,/←/);
button('gesture-cancel').click();await flush();assert.deepEqual(snapshot(),valid);
button('gesture-delete','L').click();await confirm();
assert.equal(snapshot().bindings.some(b=>b.sequence==='L'),false);await timer();
assert.equal(saved().bindings.some(b=>b.sequence==='L'),false);
console.log('PASS gesture settings: direct boot without settings GET, shared toggle, queued normalized add/edit/delete, duplicate/invalid rejection, unconfirmed/cancel isolation and focus return');

// A failed durable write must not restore ON or discard a newer mapping before retry.
button('gesture-toggle').click();await timer();assert.equal(saved().enabled,true);
run('const gestureSetItem=localStorage.setItem;localStorage.setItem=(key,value)=>{if(key.startsWith("theora.gestures."))throw new Error("storage denied");return gestureSetItem(key,value);}');
const durable=saved();button('gesture-toggle').click();await timer();
assert.equal(snapshot().enabled,false);assert.deepEqual(saved(),durable);
assert.match($('gesture-settings').querySelector('.model-error').textContent,/현재 화면에만 적용됨/);
button('gesture-add').click();input('RD');choose('bottom');await confirm();await timer();
run('localStorage.setItem=gestureSetItem');button('settings-retry').click();await flush();
assert.deepEqual(saved(),snapshot(),'retry stored an older snapshot');assert.equal(saved().enabled,false);
assert.equal(saved().bindings.at(-1).sequence,'RD');assert.equal($('gesture-settings').querySelector('.model-error').textContent,'');
button('gesture-toggle').click();const on=snapshot();
button('gesture-add').click();input('DL');choose('back');
await move('/tasks');assert.equal($('gesture-dialog'),null);assert.deepEqual(saved(),on,'navigation did not flush only confirmed preferences');
await move('/settings/gestures');assert.equal(snapshot().bindings.some(b=>b.sequence==='DL'),false);
assert.ok(q('.settings-links a[href="/settings/gestures"]'));
await start();assert.deepEqual(snapshot(),on);assert.equal(button('gesture-toggle').getAttribute('aria-pressed'),'true');
assert.equal(button('gesture-edit','L'),null,'deleted default mapping returned');
await start({postMessage(){},addEventListener(){}});assert.equal(snapshot().bindings.length,4);assert.equal(snapshot().enabled,true);
button('gesture-toggle').click();await timer();assert.equal(JSON.parse(storage.get('theora.gestures.app')).enabled,false);
assert.deepEqual(saved(),on,'app settings overwrote the browser');
await start();assert.deepEqual(snapshot(),on);
console.log('PASS gesture persistence: failed OFF remains applied, retry writes latest mapping, navigation flush excludes unfinished pair, new console keeps edits/deletion and app/browser storage stays separate');

// Begin a real settings read before moving; its delayed result and live invalidations cannot replace the local editor.
const settings={revision:'r0',accounts:[],roles:{},models:{},models_shown:[],limits:{max_parallel_tasks:2},cache:{chat_minutes:10},assistant:{name:'',mode:'sandbox',folders:[],detect_threshold:0.65,rules:[]}};
apiOverrides.set('/api/settings',settings);await move('/settings/accounts');
let release;apiOverrides.set('/api/settings',new Promise(resolve=>{release=()=>resolve(settings);}));
const pending=run('refresh(true)');await flush();assert.ok(requests.at(-1).startsWith('/api/settings'));
await move('/settings/gestures');button('gesture-edit','RD').click();
input('ru d');choose('forward');const field=$('gesture-sequence'),dialog=$('gesture-dialog'),body=$('gesture-settings');
field.selectionStart=1;field.selectionEnd=3;field.focus();body.scrollTop=42;
release();await pending;await flush();
await eventStream.handlers.tables({data:JSON.stringify({project:'A',tables:['login']})});await flush();
mediaChange('(width < 689px)',true);viewport.width=390;viewport.height=470;viewportEvent('resize');await flush();
assert.equal($('gesture-settings'),body);assert.equal($('gesture-dialog'),dialog);assert.equal($('gesture-sequence'),field);
assert.equal(field.value,'ru d');assert.equal(document.activeElement,field);assert.equal(field.selectionStart,1);assert.equal(field.selectionEnd,3);
assert.equal($('gesture-action').value,'forward');assert.equal(body.scrollTop,42);
assert.deepEqual(snapshot(),on,'live update applied an unfinished dialog');
await confirm();assert.deepEqual(snapshot().bindings.at(-1),{sequence:'RUD',action:'forward'});
await move('/tasks');await move('/settings/gestures');
const menu=q('[data-settings-nav]');menu.click();q('.settings-links a[href="/settings/theme"]').click();await flush();
assert.equal(run('location.pathname'),'/settings/theme');
await move('/settings/gestures');assert.equal(snapshot().bindings.at(-1).sequence,'RUD');
assert.equal(writes.length,0,'gesture settings sent a server POST');
console.log('PASS gesture editor lifetime: delayed settings response, SSE and width changes keep dialog identity, input/select, selection, focus and scroll; settings menu uses SPA and flushes local preferences only');

run('const gestureWrite=localStorage.setItem;localStorage.setItem=(key,value)=>{if(key.startsWith("theora.gestures."))throw new Error("storage denied");return gestureWrite(key,value);}');
button('gesture-toggle').click();await timer();assert.equal(snapshot().enabled,false);
apiOverrides.set('/api/settings',settings);apiOverrides.set('/api/settings/cache',{rows:[],since:null});
await move('/settings/execution');
run(`const gestureFetch=fetch;let gestureConflict=false;fetch=async(path,options)=>{
 if(path==='/settings/cache'&&options?.method==='POST'){gestureConflict=true;return {ok:false,status:409,text:async()=>'{}'};}
 return gestureFetch(path,options);
};`);
$('chat-minutes').value='12';$('chat-minutes').validity={valid:true};dispatch('input',{target:$('chat-minutes')});await timer();
assert.equal(run('gestureConflict'),true,'the server conflict never occurred');
await move('/settings/gestures');assert.equal(snapshot().enabled,false);
assert.match($('gesture-settings').querySelector('.model-error').textContent,/현재 화면에만 적용됨/,'server conflict erased the independent local failure');
run('localStorage.setItem=gestureWrite');button('settings-retry').click();await flush();assert.deepEqual(saved(),snapshot());
console.log('PASS server setting conflicts leave failed local preferences and their retry intact');

storage.set('theora.gestures.browser','broken');await start();
assert.match($('gesture-read-error').textContent,/基本|기본값/);assert.equal(storage.get('theora.gestures.browser'),'broken');
assert.equal(snapshot().enabled,true);
console.log('PASS invalid preference read is visible without overwriting storage');
