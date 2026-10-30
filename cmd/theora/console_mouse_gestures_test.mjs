import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
import {File} from 'node:buffer';
import * as F from './console_dom_fixture.mjs';
const {boot,run,flush,move,$,document,Element,dispatch,windowHandlers,apiOverrides}=F;
run('t=consoleText');
let pointer=10;
const feedback=()=>document.querySelector('#mouse-feedback [role="status"]');
function event(type,target,extra={}) {
 const e={type,target,bubbles:true,cancelable:true,pointerType:'mouse',pointerId:pointer,button:2,buttons:type==='pointerup'?0:2,clientX:100,clientY:100,...extra,preventDefault(){this.defaultPrevented=true;},stopPropagation(){this.stopped=true;}};
 target.dispatchEvent(e);return e;
}
function start(target,extra={}) {++pointer;return event('pointerdown',target,extra);}
function finish(target,x=100,y=80) {return event('pointerup',target,{clientX:x,clientY:y});}
function menu(target,extra={}) {return event('contextmenu',target,extra);}
function box(parent=$('content'),overflowY='auto',height=1000) {
 const node=new Element();node.computedStyle={overflowY};node.scrollHeight=height;node.clientHeight=100;parent.append(node);return node;
}
async function gesture(target,sequence,menuBefore=false) {
 start(target);let x=100,y=100;
 if(menuBefore)assert.equal(menu(target).defaultPrevented,true);
 for(const direction of sequence) {x+=direction==='L'?-20:direction==='R'?20:0;y+=direction==='U'?-20:direction==='D'?20:0;event('pointermove',target,{clientX:x,clientY:y});}
 finish(target,x,y);
 if(!menuBefore)assert.equal(menu(target).defaultPrevented,true);
 assert.equal(feedback(),null,'release must remove feedback immediately');
 await flush();
}
await gesture($('content'),'L');assert.equal(F.location.pathname,'/tasks','empty history is a no-op');
await move('/done');const done=F.location.href;
await gesture($('content'),'L',true);assert.equal(F.location.pathname,'/tasks');
await gesture($('content'),'R');assert.equal(F.location.href,done);
// A history gesture must wait for the real settings queue, not just request navigation early.
run(`state.saveQueue.add('mouse-check');const mouseFlush=flushSettings;let mouseSaveDone;flushSettings=()=>new Promise(resolve=>{mouseSaveDone=()=>{state.saveQueue.clear();resolve();};});`);
start($('content'));finish($('content'),80,100);await flush();assert.equal(F.location.href,done);
run('mouseSaveDone()');await flush();assert.equal(F.location.pathname,'/tasks');run('flushSettings=mouseFlush');
start($('content'));finish($('content'),120,100);await flush();assert.equal(F.location.href,done);
assert.equal(menu($('content')).defaultPrevented,true,'a post-release menu still belongs to the press even after its history navigation');
console.log('PASS history: back/forward and empty history, one move after settings flush via popstate, late menu after navigation');

const outer=box(),inner=box(outer),target=new Element();inner.append(target);
outer.scrollTop=240;inner.scrollTop=300;await flush();
await gesture(target,'U',true);assert.equal(inner.scrollTop,0);assert.equal(outer.scrollTop,240);
await gesture(target,'D');assert.equal(inner.scrollTop,900);assert.equal(outer.scrollTop,240);
inner.computedStyle.overflowY='hidden';inner.scrollHeight=100;
await gesture(target,'U');assert.equal(outer.scrollTop,0,'horizontal-only inner box must not intercept vertical movement');
outer.scrollTop=240;inner.computedStyle.overflowY='auto';inner.scrollHeight=1000;
run(`gesturePreferences.apply({...gesturePreferences.read(),bindings:[...gesturePreferences.read().bindings,{sequence:'DR',action:'top'}]})`);
await gesture(target,'DR');assert.equal(inner.scrollTop,0,'the entire extra combination must run instead of its bottom prefix');
inner.scrollTop=250;await flush();start(target);
event('pointermove',target,{clientY:80});assert.equal(feedback().textContent,'↑ · 놓으면: 맨 위');
event('pointermove',target,{clientX:120,clientY:80});assert.equal(feedback().textContent,'↑→ · 연결된 기능 없음');
finish(target,120,80);assert.equal(feedback(),null);await flush();assert.equal(inner.scrollTop,250,'an unregistered combination cannot run its top prefix');
const side=box();side.scrollTop=400;inner.scrollTop=250;await flush();start(target);finish(side,100,80);assert.equal(menu(side).defaultPrevented,true);await flush();
assert.equal(inner.scrollTop,0,'release over another panel must still move the start box');assert.equal(side.scrollTop,400,'the panel under release must not move');
const unscrollable=new Element();$('content').append(unscrollable);start(unscrollable);event('pointermove',unscrollable,{clientY:120});
assert.equal(feedback().textContent,'↓ · 스크롤 대상 없음');finish(unscrollable,100,120);assert.equal(feedback(),null);await flush();assert.equal(outer.scrollTop,240,'no scroll box must not fall back to another panel or document');
// The release coordinates are also a sample, and same directions collapse across many accepted points.
inner.scrollTop=250;start(target);finish(target,100,80);await flush();assert.equal(inner.scrollTop,0);
inner.scrollTop=250;await gesture(target,'UU');assert.equal(inner.scrollTop,0);
console.log('PASS scroll: start box, nested and horizontal-only boxes, no fallback, release sample and exact whole combinations');

// Both modes receive the same raw samples, including jitter, the threshold, a diagonal and a release-only turn.
const samples=[[102,103,''],[106,100,'→'],[112,100,'→'],[132,120,'→'],[112,120,'→↓']];
run(`gesturePreferences.apply({...gesturePreferences.read(),bindings:[...gesturePreferences.read().bindings,{sequence:'RDL',action:'top'}]})`);
inner.scrollTop=250;start(target);
for(const [clientX,clientY,arrows] of samples){
 event('pointermove',target,{clientX,clientY});
 assert.equal(feedback()?.textContent,arrows?arrows+' · '+(arrows==='→'?'놓으면: 앞으로':'연결된 기능 없음'):undefined);
 if(arrows)assert.ok(document.querySelector('#mouse-feedback svg polyline'),'recognized motion shows the real stroke');
}
await flush();assert.equal(inner.scrollTop,250,'preview must not execute');
const runtimePath=document.querySelector('#mouse-feedback polyline').getAttribute('points').split(' ').map(pair=>{const [x,y]=pair.split(',').map(Number);return {x,y};});
finish(target,92,120);finish(target,100,120);await flush();assert.equal(inner.scrollTop,0,'release-only last direction executes once');
const savedBefore=JSON.parse(run('JSON.stringify(gesturePreferences.read())'));
run(`let recorded=[],progress=[],cancelled=0;
const recordCallbacks={progress:value=>progress.push(value),complete:value=>recorded.push(value),cancel:()=>++cancelled};
let closeRecording=openMouseRecording(document.getElementById('content'),recordCallbacks);
gesturePreferences.apply({...gesturePreferences.read(),enabled:false});`);
inner.scrollTop=250;start(target);
for(const [clientX,clientY,arrows] of samples){event('pointermove',target,{clientX,clientY});assert.equal(feedback(),null,'recording uses callbacks, not the runtime overlay');assert.equal(run('progress.at(-1).sequence'),arrows.replaceAll('→','R').replaceAll('↓','D'));}
run(`progress.at(-1).sequence='U';progress.at(-1).points[0].x=-999`);
finish(target,92,120);finish(target,100,120);await flush();
assert.equal(run('recorded.length'),1);assert.equal(run('recorded[0].sequence'),'RDL');assert.equal(inner.scrollTop,250,'OFF recording never executes the matched action');
const recordingPath=JSON.parse(run('JSON.stringify(recorded[0].points)'));
assert.deepEqual(recordingPath,[{x:100,y:100},...samples.map(([x,y])=>({x,y})),{x:92,y:120}],'recording carries the actual path, including unrecognized samples');
assert.deepEqual(runtimePath,recordingPath.slice(0,-1),'runtime SVG carries the same actual sampled path, not a canonical direction shape');
run('closeRecording();closeRecording();gesturePreferences.apply({...gesturePreferences.read(),enabled:true})');
assert.deepEqual(JSON.parse(run('JSON.stringify(gesturePreferences.read())')),{...savedBefore,enabled:true},'recording never changes bindings');
console.log('PASS identical runtime/recording samples: jitter/threshold/diagonal/merged directions/release, detached raw path, OFF recording without execution or preference changes');

for(const [name,make] of [
 ['input',()=>new Element('input')],['textarea',()=>new Element('textarea')],['select',()=>new Element('select')],
 ['editable',()=>{const n=new Element();n.setAttribute('contenteditable','true');return n;}],
 ['link',()=>{const n=new Element('a');n.setAttribute('href','/tasks');return n;}],['image',()=>new Element('img')],
 ['selected text',()=>{document.selection='selected words';return new Element();}],
 ['selected whitespace',()=>{document.selection='  ';return new Element();}],
 ['titlebar',()=>{const n=new Element();n.computedStyle={'app-region':'drag'};return n;}]
]) {
 const owner=make(),child=new Element('span');owner.append(child);inner.append(owner);inner.scrollTop=250;await flush();
 start(child);event('pointermove',target,{clientY:80});finish(target,100,80);
 assert.notEqual(menu(target).defaultPrevented,true,name+' must keep the native menu even when released elsewhere');
 await flush();assert.equal(inner.scrollTop,250,name+' must not execute');document.selection='';owner.remove();
}
console.log('PASS native exceptions: inputs/editable/link/image descendants, any selected text and host drag regions stay native for the whole press');

for(const [name,extra] of [['touch',{pointerType:'touch'}],['pen',{pointerType:'pen'}],['left drag',{button:0,buttons:1}],['button chord',{buttons:3}],['OFF',{}]]) {
 if(name==='OFF')run('gesturePreferences.apply({...gesturePreferences.read(),enabled:false})');
 inner.scrollTop=250;await flush();const down=start(target,extra),motion=event('pointermove',target,{...extra,clientY:80});
 finish(target,100,80);assert.notEqual(menu(target,extra).defaultPrevented,true,name);await flush();
 assert.notEqual(down.defaultPrevented,true,name);assert.notEqual(motion.defaultPrevented,true,name);assert.equal(inner.scrollTop,250,name);
 if(name==='OFF')run('gesturePreferences.apply({...gesturePreferences.read(),enabled:true})');
}
for(const [key,shiftKey] of [['ContextMenu',false],['F10',true]]) {
 start(target);finish(target);dispatch('keydown',{target,key,shiftKey});
 assert.notEqual(menu(target).defaultPrevented,true,'keyboard menu after a previous right press must stay native');
}
// A native keyboard menu with no preceding pointer input must also remain native.
assert.notEqual(menu(target,{pointerId:undefined,pointerType:undefined,button:0}).defaultPrevented,true);
console.log('PASS OFF, keyboard menus, touch, pen, left drag and button chords do not consume input');

for(const [name,points] of [['simple click',[]],['small motion',[[102,103]]],['equal diagonal',[[120,80]]]]) {
 inner.scrollTop=250;await flush();start(target);
 for(const [clientX,clientY] of points)event('pointermove',target,{clientX,clientY});
 assert.equal(feedback(),null,name+' must not show an unrecognized stroke');
 const [x,y]=points.at(-1)||[100,100];finish(target,x,y);
 assert.equal(menu(target).defaultPrevented,true,name+' still suppresses the general mouse menu');await flush();assert.equal(inner.scrollTop,250,name+' must not navigate');
}
for(const before of [true,false]) {
 inner.scrollTop=250;start(target);
 if(before)assert.equal(menu(target,{pointerType:undefined,pointerId:undefined}).defaultPrevented,true);
 finish(target,100,80);
 if(!before)assert.equal(menu(target,{pointerType:undefined,pointerId:undefined}).defaultPrevented,true);
 assert.notEqual(menu(target).defaultPrevented,true,'the menu token is consumed only once');
 const aux=event('auxclick',target);assert.equal(aux.defaultPrevented,true);assert.equal(aux.stopped,true);
 finish(target,100,120);await flush();assert.equal(inner.scrollTop,0,'a second release must not execute bottom');
 let clicks=0;target.onclick=()=>++clicks;
 start(target,{button:0,buttons:1});finish(target);target.click();assert.equal(clicks,1,'the next independent click remains alive');target.onclick=null;
 start(target,{pointerType:'touch'});assert.notEqual(menu(target,{pointerType:'touch'}).defaultPrevented,true,'a new press must not inherit an old menu token');
}
console.log('PASS simple/jitter/diagonal no-op, menu before/after release including MouseEvent, single execution/auxclick and next independent input');

for(const [name,cancel] of [
 ['Esc',()=>dispatch('keydown',{target,key:'Escape'})],
 ['pointercancel',()=>event('pointercancel',target)],
 ['capture loss',()=>target.releasePointerCapture(pointer)],
 ['blur',()=>windowHandlers.blur()],
 ['hidden',()=>{document.hidden=true;dispatch('visibilitychange',{target:document});document.hidden=false;}],
 ['changed buttons',()=>event('pointermove',target,{buttons:3,clientY:80})],
 ['settings',()=>run('gesturePreferences.apply(gesturePreferences.read())')],
 ['OFF then ON',()=>run('gesturePreferences.apply({...gesturePreferences.read(),enabled:false});gesturePreferences.apply({...gesturePreferences.read(),enabled:true})')],
 ['address',async()=>{await move('/projects');await move('/tasks');}],
 ['removed start target',()=>target.remove()],
 ['removed scroll box',()=>inner.remove()],
 ['removed then reattached',()=>{inner.remove();outer.append(inner);}]
]) {
 inner.scrollTop=250;await flush();start(target);event('pointermove',target,{clientY:80});assert.ok(feedback(),name+' starts with visible feedback');await cancel();await flush();
 assert.equal(feedback(),null,name+' must clear feedback');
 finish(target,100,80);await flush();assert.equal(inner.scrollTop,250,name+' must cancel execution');assert.equal(target.hasPointerCapture(pointer),false,name+' must release capture');
 if(!outer.isConnected)$('content').append(outer);if(!inner.isConnected)outer.append(inner);if(!target.isConnected)inner.append(target);
 await gesture(target,'U');assert.equal(inner.scrollTop,0,name+' must not poison the next gesture');
}
console.log('PASS cancellation: Esc/cancel/capture/blur/hidden/chord/preferences/OFF/address/removal, capture cleanup and next valid gesture');

const recordingArea=new Element();recordingArea.id='recording-area';inner.append(recordingArea);
const recordingChild=new Element();recordingArea.append(recordingChild);
run(`closeRecording=openMouseRecording(document.getElementById('recording-area'),recordCallbacks)`);
inner.scrollTop=250;start(target);event('pointermove',target,{clientY:80});finish(target,100,80);await flush();
assert.equal(inner.scrollTop,250,'recording mode also blocks ON runtime execution outside its target');assert.equal(feedback(),null);
assert.notEqual(menu(target).defaultPrevented,true,'outside recording target retains native menu');
const recordAddress=F.location.href;
run('recorded=[]');start(recordingChild);event('pointermove',recordingChild,{clientX:80});finish(recordingChild,80,100);await flush();
assert.equal(run('recorded[0].sequence'),'L');assert.equal(F.location.href,recordAddress,'ON recording must not invoke its matching history action');
run('recorded=[];cancelled=0');start(recordingChild);finish(recordingChild,100,100);
assert.equal(run('recorded.length'),0,'a click is not a completed sequence');assert.equal(run('cancelled'),1);
const idleEscape={target:recordingChild,key:'Escape'};dispatch('keydown',idleEscape);assert.notEqual(idleEscape.defaultPrevented,true,'idle recording must leave dialog Escape alone');
for(const [name,cancel] of [
 ['Esc',()=>{const key={target:recordingChild,key:'Escape'};dispatch('keydown',key);assert.equal(key.defaultPrevented,true);assert.equal(key.stopped,true,'recording Escape belongs to the stroke, not its dialog');}],
 ['blur',()=>windowHandlers.blur()],
 ['capture loss',()=>recordingChild.releasePointerCapture(pointer)],
 ['address',async()=>{await move('/projects');await move('/tasks');}],
 ['target removal',()=>recordingArea.remove()],
 ['dispose',()=>run('closeRecording();closeRecording()')]
]){
 if(!inner.isConnected)$('content').append(inner);if(!recordingArea.isConnected)inner.append(recordingArea);
 run(`closeRecording();closeRecording=openMouseRecording(document.getElementById('recording-area'),recordCallbacks);recorded=[];progress=[];cancelled=0`);
 inner.scrollTop=250;start(recordingChild);event('pointermove',recordingChild,{clientY:80});await cancel();await flush();
 const count=run('progress.length+recorded.length+cancelled');finish(recordingChild,100,80);await flush();
 assert.equal(run('recorded.length'),0,name+' must not complete recording');assert.equal(run('cancelled'),1,name+' reports cancellation once');
 assert.equal(run('progress.length+recorded.length+cancelled'),count,name+' late release cannot notify');
 assert.equal(recordingChild.hasPointerCapture(pointer),false);assert.equal(inner.scrollTop,250,name+' must not execute');
 run('closeRecording()');if(!inner.isConnected)$('content').append(inner);
 await gesture(target,'U');assert.equal(inner.scrollTop,0,name+' disposal leaves normal input usable');
}
recordingArea.remove();
console.log('PASS recording exclusivity and cancellation: ON outside target is native; Esc/blur/capture/address/removal/dispose notify once, release capture and permit the next runtime input');

// A delayed flush cannot apply an old gesture after OFF or another navigation.
await move('/done');const pendingAddress=F.location.href;
run(`state.saveQueue.add('mouse-check');let mouseDelayedDone;flushSettings=()=>new Promise(resolve=>{mouseDelayedDone=()=>{state.saveQueue.clear();resolve();};});`);
start($('content'));finish($('content'),80,100);await flush();run('gesturePreferences.apply({...gesturePreferences.read(),enabled:false});mouseDelayedDone()');await flush();assert.equal(F.location.href,pendingAddress);
run('flushSettings=mouseFlush;gesturePreferences.apply({...gesturePreferences.read(),enabled:true})');
console.log('PASS delayed history flush is invalidated by preference changes');

await move('/settings/theme');
const sample=document.querySelector('.theme-sample'),sampleBody=sample.querySelector('[data-part="body"]'),sampleScroll=sample.closest('.theme-sample-scroll');
assert.ok(sampleBody,'the real theme editor must render its sample body');sampleScroll.computedStyle={overflowY:'auto'};sampleScroll.scrollHeight=1000;sampleScroll.scrollTop=250;await flush();
start(sampleBody);finish(sampleBody,100,100);assert.equal(menu(sampleBody).defaultPrevented,true,'a real sample body must suppress the simple right menu despite its pointerdown stopPropagation');
await gesture(sampleBody,'U');assert.equal(sampleScroll.scrollTop,0,'the real sample must start right gestures through its component event boundary');
for(const node of [sample.querySelector('input'),sample.querySelector('a[href]')]) {
 assert.ok(node);sampleScroll.scrollTop=250;await flush();const address=F.location.href;
 start(node);event('pointermove',node,{clientY:80});finish(node,100,80);assert.notEqual(menu(node).defaultPrevented,true,'native sample exceptions must retain their menu');await flush();
 assert.equal(sampleScroll.scrollTop,250);assert.equal(F.location.href,address);
}
run('gesturePreferences.apply({...gesturePreferences.read(),enabled:false})');
start(sampleBody);finish(sampleBody,100,80);assert.notEqual(menu(sampleBody).defaultPrevented,true);await flush();assert.equal(sampleScroll.scrollTop,250,'OFF must not run a gesture in the sample');
run('gesturePreferences.apply({...gesturePreferences.read(),enabled:true})');
start(sampleBody,{button:0,buttons:1});finish(sampleBody,100,80);await flush();assert.equal(sampleScroll.scrollTop,250,'the existing sample left input must not become a navigation gesture');
console.log('PASS real theme sample: general right menu/scroll cross stopped propagation; input/link exceptions, OFF and left input retain their behavior');

await move('/task/g/t?source=A');const log=$('detail-log');assert.ok(log);log.computedStyle={overflowY:'auto'};log.scrollHeight=1000;log.clientHeight=100;log.scrollTop=900;await flush();
await gesture(log,'U');assert.equal(log.scrollTop,0);
await F.eventStream.handlers.log({data:JSON.stringify({project:'A',goal:'g',task:'t',runs:[{run:91,header:'implementer',events:[{seq:1,kind:'note',at:'2026-01-01T00:00:00Z',text:'new log line',label:'note'}]}]})});await flush();
assert.match(log.textContent,/new log line/);assert.equal(log.scrollTop,0,'new streamed log lines must not undo the gesture reading position');
console.log('PASS real log stream keeps the top reading position after new events');

const designSource=(await readFile(new URL('./console/design.js',import.meta.url),'utf8')).replace(/^import .*;\r?\n/gm,'').replace('export function create','function create');
const realDesign={create(...args){return run('(function(){'+designSource+';return {create};})()').create(...args);}};
const model={provider:'codex',model:'fixture',effort:'high',context_tokens:200000};
apiOverrides.set('/api/settings',{design_model:model,roles:{reviewer:[model]},models:{},models_shown:[]});
apiOverrides.set('/api/design',{chats:[{id:1,project:'A',title:'reading conversation'}]});
const detail={chat:{id:1,project:'A',title:'reading conversation',model},turns:[{id:1,text:'old question',answer:'old answer',delivery:'done'}],drafts:[]};
apiOverrides.set('/api/design/1?project=A',detail);
boot('http://fixture.invalid/design/1?source=A',undefined,false,realDesign);await flush();
const thread=$('design-thread');assert.ok(thread,'the actual design module must render');thread.computedStyle={overflowY:'auto'};thread.scrollHeight=1000;thread.clientHeight=100;thread.resize();await flush();
assert.ok(thread.scrollTop>0,'start while following the bottom so missing scroll ownership would jump back');
await gesture(thread,'U');assert.equal(thread.scrollTop,0);
detail.turns.push({id:2,text:'new question',answer:'new answer',delivery:'done'});
await F.eventStream.handlers.tables({data:JSON.stringify({project:'A',tables:['design_turns']})});await flush();
assert.match($('design-thread').textContent,/new question/);assert.equal($('design-thread').scrollTop,0,'actual conversation update must retain top instead of the old bottom-follow state');
console.log('PASS real conversation scroll ownership retains top through a design_turns refresh');
const photoBytes=Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+aF9sAAAAASUVORK5CYII=','base64');
const canvasContext=Element.prototype.getContext;
Element.prototype.getContext=function(){return {drawImage:image=>{this.drawn=Array.from(image.bytes);}};};
Object.assign(F.context,{Blob,File,TextEncoder,TextDecoder,btoa,createImageBitmap:async blob=>({width:20,height:10,bytes:new Uint8Array(await blob.arrayBuffer()),close(){}})});
// Keep reachable entries on both sides so either history direction would expose an erroneous gesture.
await move('/tasks');await F.back(-1);await flush();
const fileInput=$('design-file-input');fileInput.files=[new File([photoBytes],'attached.png',{type:'image/png'})];fileInput.dispatchEvent({type:'change',bubbles:true});await flush();
const currentPreview=$('design-files').querySelector('canvas');assert.ok(currentPreview,'the actual file input must produce its image preview');assert.deepEqual(currentPreview.drawn,Array.from(photoBytes));
async function nativePhoto(node) {
 const scroll=node.closest('.photo-image,.design-input');scroll.computedStyle={overflowY:'auto'};scroll.scrollHeight=1000;scroll.scrollTop=250;await flush();
 const address=F.location.href;
 for(const [x,y] of [[80,100],[120,100],[100,80],[100,120]]) {
  start(node);
  assert.notEqual(menu(node).defaultPrevented,true,'photo menu before release must remain native');
  event('pointermove',node,{clientX:x,clientY:y});finish(node,x,y);assert.notEqual(menu(node).defaultPrevented,true,'photo menu after release must remain native');await flush();
  assert.equal(F.location.href,address,'photo right drag must not move history');assert.equal(scroll.scrollTop,250,'photo right drag must not scroll its surrounding area');
 }
}
await nativePhoto(currentPreview);
currentPreview.closest('[data-draft-photo]').click();await flush();
const viewer=document.querySelector('.design-photo-viewer'),viewerCanvas=viewer?.querySelector('canvas');assert.ok(viewer?.open);assert.equal(viewerCanvas.hidden,false);assert.deepEqual(viewerCanvas.drawn,Array.from(photoBytes));
await nativePhoto(viewerCanvas);
viewer.querySelector('.photo-close').click();await flush();assert.equal(document.querySelector('.design-photo-viewer'),null);
if(canvasContext)Element.prototype.getContext=canvasContext;else delete Element.prototype.getContext;
console.log('PASS actual attachment preview and photo viewer: decoded photo canvases keep native menus and never run history/scroll gestures');
boot('http://fixture.invalid/tasks',undefined,false,null,{addEventListener(){},postMessage(){}});await flush();
const appBox=box();appBox.scrollTop=250;await flush();await gesture(appBox,'U');assert.equal(appBox.scrollTop,0,'the app shell also owns right mouse gestures');
console.log('PASS app shell uses the same event controller with its own preference instance');
console.log(`Environment: ${process.version} ${process.platform}/${process.arch}; shipped console/design modules, isolated DOM/API/history/storage; no real mouse/browser/WebView2 used`);
