// Shipped modules, real HTTP APIs, Chromium DOM/layout; no DOM imitation.
// A fixed-size iframe gives the app an exact viewport on every window system.
// The test script is added by an HTTP proxy; production modules/CSS stay intact.
import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
import {spawn} from 'node:child_process';
import {createServer,request} from 'node:http';
import {join} from 'node:path';
const read=name=>readFile(new URL('console/'+name,import.meta.url),'utf8');
const moduleURL=text=>'data:text/javascript;base64,'+Buffer.from(text).toString('base64');
const tableURL=moduleURL(await read('table.js'));
const T=await import(tableURL);
const V=await import(moduleURL((await read('views.js')).replace("'./table.js'",JSON.stringify(tableURL)).replace("'./graph.js'",JSON.stringify(moduleURL(await read('graph.js'))))));
const expected={board:['id','task','goal','stage','actions'],goals:['id','task','status','actions'],done:['goal','id','task','attempt','commit','completed']};
const task={project:'A',goal:'g',id:'t',seq:4,goal_seq:3,title:'Full <title> & text',goal_title:'Full Goal title',status:'done',attempt:0,touches:[],merged_commit:'0123456789abcdef',updated_at:'2026-10-15T12:00:00Z'};
const ids=markup=>[...markup.matchAll(/<td data-col="([^"]+)"/g)].map(m=>m[1]);
for(const [screen,keys] of Object.entries(expected)) {
 assert.deepEqual(T.screens[screen],keys);assert.equal(T.columnCount(screen),keys.length);
 const frame=screen==='board'?V.boardTable():screen==='goals'?V.goalBoardTable():V.doneTable({view:'tasks',groups:[],rows:[task],page:1,total:1});
 assert.equal((frame.match(/<table[ >]/g)||[]).length,1);
 assert.deepEqual([...frame.matchAll(/<th scope="col" data-col="([^"]+)"/g)].map(m=>m[1]),keys);
 for(const key of keys)assert.ok(frame.includes(`<col data-col="${key}"${key==='task'?'':` width="${T.columns[key].width}"`}>`));
 assert.ok(frame.includes(`data-table="${screen}"`));assert.ok(!frame.includes('style='),'CSP blocks inline style attributes');
 assert.ok(frame.includes('class="table-scroll" tabindex="0"'));
}
assert.equal(T.columns.goal.width,240);
assert.deepEqual(ids(V.taskRow(task,[task])),expected.board);
assert.deepEqual(ids(V.goalTaskRow(task,[task])),expected.goals);
assert.deepEqual(ids(V.doneTable({view:'tasks',groups:[],rows:[task],page:1,total:1})),expected.done);
assert.match(V.taskRow(task,[task]),/Full &lt;title&gt; &amp; text/);
for(const folded of [true,false]) {
 assert.match(V.groupRow('pending',2,folded,T.columnCount('board')),/colspan="5"/);
 assert.ok(V.groupRow('pending',2,folded,7).includes(`aria-expanded="${!folded}"`));
 const g={project:'A',id:'g',seq:3,title:'Goal',done:0,total:2,status:'open'};
 for(const row of [V.goalGroup(g,folded),V.finishedGoals(1,folded)]) {
  assert.match(row,/colspan="4"/);assert.ok(row.includes(`aria-expanded="${!folded}"`));
 }
}
assert.doesNotMatch(V.doneTable({view:'tasks',groups:[],rows:[],page:1,total:0}),/<table/);
assert.match(V.doneTable({view:'tasks',groups:[],rows:[],page:1,total:0}),/0–0 \/ 0/);
console.log('Column contracts: board 5 / Goal 4 / done 6; Goal 240px; row IDs, widths, colspan, folds, escaping, empty page OK');
for(const screen of ['board','goals','done']) {
 const keys=screen==='done'?['id','goal','attempt','commit','completed']:['id','goal','stage','status'];
 for(const id of keys) {
  const load=value=>T.readWidths(screen,{getItem:()=>JSON.stringify({[id]:value,unknown:400})});
  for(const value of [T.columns[id].min,T.maxWidth])assert.equal(load(value)[id],value);
  for(const value of [T.columns[id].min-1,T.maxWidth+1,'320',null,true,{},[],NaN,Infinity,-Infinity])assert.deepEqual(load(value),{});
 }
 for(const text of ['{','[]','null','42','"bad"','{"unknown":320}','{"goal":1e999}'])assert.deepEqual(T.readWidths(screen,{getItem:()=>text}),{});
 assert.deepEqual(T.readWidths(screen,{getItem(){throw new Error('disabled');}}),{});
}
Object.defineProperty(globalThis,'localStorage',{configurable:true,get(){throw new Error('denied getter');}});
assert.deepEqual(T.readWidths('board'),{});assert.match(T.tableFrame('board','board'),/width="240"/);
delete globalThis.localStorage;
assert.equal(T.storageKey('board'),T.storageKey('goals'));assert.notEqual(T.storageKey('board'),T.storageKey('done'));
console.log('Sizing validation PASS: every column min/max, invalid numbers/types, unknown IDs, damaged JSON, storage getter/read exceptions, independent keys');

const sum=values=>Object.values(values).reduce((n,v)=>n+v,0);
for(const screen of ['board','goals','done']) {
 const saved={goal:300,stage:320,status:240,attempt:90,commit:150,completed:120}, original=JSON.stringify(saved);
 for(const area of [1168,620,577,390]) {
  const values=T.fitWidths(screen,area,saved),minimum=T.screens[screen].reduce((n,id)=>n+T.columns[id].min,0);
  assert.ok(Math.abs(sum(values)-Math.max(area,minimum))<0.001);
  for(const id of T.screens[screen])assert.ok(values[id]>=T.columns[id].min);
  assert.equal(JSON.stringify(saved),original,'layout changed preferences');
 }
 assert.equal(sum(T.fitWidths(screen,1168)),1168);
 const values=T.fitWidths(screen,1168), id=screen==='goals'?'status':'goal';
 const limit=T.resizeLimit(screen,1168,values,id);
 assert.equal(limit,Math.min(1600,1168-200-Object.entries(values).filter(([key])=>key!==id&&key!=='task').reduce((n,[,v])=>n+v,0)));
 assert.equal(T.resizeLimit(screen,300,T.fitWidths(screen,300),id),T.columns[id].min);
}
const scaled=T.fitWidths('board',800);assert.ok(Math.abs(scaled.goal/scaled.stage-1)<0.001);
assert.deepEqual(T.readWidths('board',{getItem:()=>JSON.stringify({id:70,title:500,touches:100,updated:100,stage:300,status:240})}),{id:70,stage:300,status:240});
console.log('PASS fitWidths: 1168/620/577/minimum-only overflow; proportional shrink; minimums, area limits, immutable preferences, obsolete keys ignored');
let receiveDOM;
async function browserDOM(profile,width,url) {
 const args=['--headless','--disable-gpu','--no-sandbox','--no-first-run','--no-default-browser-check','--disable-background-networking','--disable-sync','--force-device-scale-factor=1','--window-size=1600,1100','--user-data-dir='+join(profile,String(width)),url];
 for(const name of ['chromium','chromium-browser','google-chrome','chrome','C:/Program Files/Google/Chrome/Application/chrome.exe','msedge','C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe']) {
  const child=spawn(name,args,{stdio:['ignore','pipe','pipe']});
  const result=await new Promise((resolve,reject)=>{
   let err='',reported;const timer=setTimeout(()=>{child.kill();reject(new Error('Browser timeout: '+err));},120000);
   child.stderr.on('data',data=>err+=data);
   receiveDOM=value=>{reported=value;child.kill();};
   child.once('error',error=>{clearTimeout(timer);error.code==='ENOENT'?resolve(null):reject(error);});
   child.once('close',code=>{clearTimeout(timer);reported?resolve(reported):reject(new Error('Browser exited before DOM result '+code+': '+err));});
  });
  if(!result)continue;
  assert.equal(result.status,'pass',result.error);
  assert.equal(result.viewport,width,'wrong tested viewport');
  console.log('Actual DOM PASS',name,JSON.stringify(result));return;
 }
 throw new Error('Actual DOM check requires a Chromium browser; none found');
}
// This function runs inside the browser against the actual console controller.
async function checkDOM(width) {
 const $=s=>document.querySelector(s);
 const check=(value,message)=>{if(!value)throw new Error(message);};
 const wait=async predicate=>{for(let n=0;n<900;n++){if(predicate())return;await new Promise(r=>setTimeout(r,20));}throw new Error('DOM wait timed out: '+predicate);};
 const visible=el=>el&&getComputedStyle(el).display!=='none'&&el.getBoundingClientRect().width>0;
 const metrics=[];
 let requests=0,pending=0;const original=window.fetch;
 window.fetch=async(...args)=>{requests++;pending++;try{return await original(...args);}finally{pending--;}};
 async function unchanged(node,selector) {
  const before=requests;await fetch('/table-change');
  await wait(()=>requests>before+1&&pending===0);
  await new Promise(r=>setTimeout(r,100));
  check($(selector)===node,'unchanged refresh replaced '+selector);
 }
 function columns(table,ids) {
  const head=[...table.querySelectorAll('th')];
  check(head.map(x=>x.dataset.col).join(',')===ids.join(','),'screen columns differ');
  for(const key of ids){check(visible(table.querySelector('th[data-col="'+key+'"]')),'hidden header '+key);check(visible(table.querySelector('tr[data-task] td[data-col="'+key+'"]')),'hidden cell '+key);}
  for(const cell of table.querySelectorAll('tr.group td'))check(cell.colSpan===ids.length,'group colspan differs');
  const goal=table.querySelector('th[data-col="goal"]');
  if(goal)check(goal.getBoundingClientRect().width>=119,'Goal below minimum');
  check(table.querySelector('th[data-col="task"]').getBoundingClientRect().width>=199,'Task below minimum');
 }
 function scroll(table,label) {
  const wrap=table.closest('.table-scroll');
  check(wrap.scrollWidth>wrap.clientWidth,label+' must overflow at '+width);
  wrap.scrollLeft=wrap.scrollWidth;check(wrap.scrollLeft>0,label+' cannot scroll');
  const last=table.querySelector('tr[data-task] td:last-child').getBoundingClientRect(),box=wrap.getBoundingClientRect();
  check(last.right<=box.right+1&&last.right>box.left,label+' last column unreachable');
  metrics.push({screen:label,viewport:width,client:wrap.clientWidth,scrollWidth:wrap.scrollWidth,left:wrap.scrollLeft});
 }
 await wait(()=>$('#board tr[data-task]'));
 let table=$('#board'),row=table.querySelector('tr[data-task]');
 columns(table,['id','task','goal','stage','actions']);
 check(table.querySelector('th[data-col="goal"]').getBoundingClientRect().width>=120,'Goal below minimum');
 const title=[...table.querySelectorAll('.full-title')].find(el=>el.dataset.tip.length>=40);title.focus();
 check(document.activeElement===title&&getComputedStyle(title).whiteSpace==='nowrap'&&title.scrollHeight===title.clientHeight,'keyboard cannot read full Goal title');
 title.blur();title.dispatchEvent(new MouseEvent('mouseover',{bubbles:true}));
 check(title.dataset.tip.length>=40,'full title tooltip absent');
 await unchanged(row,'#board tr[data-task]');
 const group=row.previousElementSibling;
 const button=group.querySelector('[data-group]');button.focus();button.click();
 check(row.hidden&&group.querySelector('[data-group]').getAttribute('aria-expanded')==='false','status fold failed');
 check(document.activeElement===group.querySelector('[data-group]'),'fold lost status group focus');
 await unchanged(row,'#board tr[data-task]');check(row.hidden,'refresh lost folded group');
 group.querySelector('[data-group]').click();check(!row.hidden,'status unfold failed');
 row.focus();await unchanged(row,'#board tr[data-task]');check(document.activeElement===row,'status refresh lost focus');
 if(width<508)scroll(table,'status');
 row.dispatchEvent(new KeyboardEvent('keydown',{key:'Enter',bubbles:true}));
 await wait(()=>!$('#detail').hidden&&$('#detail-facts h2'));
 columns(table,['id','task','goal','stage','actions']);
 check(row.classList.contains('selected'),'status selection absent');
 if($('#stage').clientWidth>=900)scroll(table,'status split detail');else check($('#detail').clientWidth===$('#stage').clientWidth,'status overlay width');
 $('#expand').click();check($('#detail').classList.contains('expanded'),'status detail did not expand');
 $('#expand').click();$('#close-detail').click();
 check($('#detail').hidden&&$('#board')===table,'status close lost table');
 $('[data-board-view="goals"]').click();await wait(()=>$('#goal-board tr[data-task]'));
 table=$('#goal-board');columns(table,['id','task','status','actions']);
 const goalButton=table.querySelector('[data-goal-group]');goalButton.focus();
 await unchanged(table.querySelector('tbody'),'#goal-board tbody');check(document.activeElement===goalButton,'Goal refresh lost focus');
 goalButton.click();check(!$('#goal-board tr[data-task]'),'Goal fold failed');
 $('#goal-board [data-goal-group]').click();await wait(()=>$('#goal-board tr[data-task]'));
 const finished=$('[data-goal-group="@finished"]');check(finished?.getAttribute('aria-expanded')==='false','finished Goals not folded');
 finished.click();await wait(()=>$('[data-goal-group$="/closed"]'));
 check($('[data-goal-group$="/closed"]').getAttribute('aria-expanded')==='false','closed Goal not folded');
 $('[data-goal-group$="/closed"]').click();await wait(()=>[...document.querySelectorAll('#goal-board tr[data-task]')].some(el=>el.dataset.task.endsWith('/closed/c')));
 if(width===390)scroll(table,'goals');
 $('#sidebar a[href="/done"]').click();await wait(()=>$('[data-done-goal]'));$('[data-done-view="tasks"]').click();await wait(()=>$('.done-table tr[data-task]'));
 table=$('.done-table');row=table.querySelector('tr[data-task]');
 const keys=['goal','id','task','attempt','commit','completed'];columns(table,keys);
 row.focus();await unchanged(row,'.done-table tr[data-task]');check(document.activeElement===row,'done refresh lost focus');
 const wrap=table.closest('.table-scroll');if(width<570)scroll(table,'done closed');
 const left=wrap.scrollLeft;row.click();await wait(()=>!$('#detail').hidden&&$('#detail-facts h2'));
 check(row.classList.contains('selected'),'selection lost');columns(table,keys);
 if($('#content-wrap').clientWidth<634)scroll(table,'done split detail');else check(table.closest('.table-scroll').scrollWidth===table.closest('.table-scroll').clientWidth,'done table overflow');
 $('#expand').click();check($('#detail').classList.contains('expanded'),'detail did not expand');
 // Expanded/phone detail intentionally occupies the viewport; columns remain
 // in the same DOM and become reachable again on restore/close.
 for(const key of keys)check(getComputedStyle(table.querySelector('td[data-col="'+key+'"]').parentElement).display!=='none','column removed while expanded');
 $('#expand').click();check(!$('#detail').classList.contains('expanded'),'detail did not restore');
 $('#close-detail').click();check($('#detail').hidden,'detail did not close');
 check($('.done-table')===table&&table.querySelector('tr[data-task]')===row,'detail replaced table');
 columns(table,keys);if(width<570)scroll(table,'done after close');
 check(wrap.scrollLeft>=left,'detail lost horizontal scroll');
 return metrics;
}
// Run real modules/DOM with dispatched events per the operator-approved contract.
// OS input and OS capture remain post-landing observations, not synthetic claims.
// The parent survives iframe reloads so restoration consumes newly created modules.
async function checkSizing(restore=false) {
 const frame=document.querySelector('iframe'), metrics=[];
 const check=(value,message)=>{if(!value)throw new Error(message);};
 const wait=async predicate=>{for(let n=0;n<900;n++){if(predicate())return;await new Promise(r=>setTimeout(r,20));}throw new Error('Sizing wait timed out: '+predicate);};
 const $=s=>frame.contentDocument.querySelector(s), w=()=>frame.contentWindow;
 const h=(table,id)=>$(table+' [data-size="'+id+'"]');
 const col=(table,id)=>Math.round(h(table,id).closest('th').getBoundingClientRect().width);
 const boardKey='theora.table.board',doneKey='theora.table.done';
 const stored=key=>JSON.parse(localStorage.getItem(key));
 const warnings=[];let pointerTarget;
 function listenWarnings() {
  const original=w().console.warn;
  w().console.warn=(...args)=>{warnings.push(args.join(' '));original(...args);};
 }
 async function mouse(type,x,y) {
  const target=type==='mouseReleased'?pointerTarget.closest('table').querySelector('tr[data-task]'):pointerTarget;
  target.dispatchEvent(new (w().PointerEvent)({mousePressed:'pointerdown',mouseMoved:'pointermove',mouseReleased:'pointerup'}[type],{bubbles:true,cancelable:true,pointerId:1001,clientX:x,clientY:y,button:0,buttons:type==='mouseReleased'?0:1}));
  if(type==='mouseReleased')target.dispatchEvent(new (w().MouseEvent)('click',{bubbles:true,cancelable:true,button:0}));
 }
 async function key(type,key,modifiers=0){frame.contentDocument.activeElement.dispatchEvent(new (w().KeyboardEvent)(type==='keyDown'?'keydown':'keyup',{key,bubbles:true,cancelable:true,shiftKey:modifiers===8}));}
 async function press(el,value,modifiers=0){el.focus();await key('keyDown',value,modifiers);await key('keyUp',value,modifiers);}
 async function start(el) {
  pointerTarget=el;el.scrollIntoView({block:'nearest',inline:'nearest'});const r=el.getBoundingClientRect(),x=r.x+r.width/2,y=r.y+r.height/2;
  await mouse('mousePressed',x,y);
  check(el.closest('table').hasAttribute('data-sizing'),'drag did not start');check(el===frame.contentDocument.activeElement,'handle not focused');
  return {x,y};
 }
 async function reload(path='/tasks?view=status') {
  const before=frame.contentDocument;frame.src=path;
  await wait(()=>frame.contentDocument!==before && $('#board tr[data-task]'));listenWarnings();
 }
 async function refresh(finish=false) {
  let reads=0,pending=0;const win=w(),original=win.fetch;
  win.fetch=async(...args)=>{reads++;pending++;try{return await original(...args);}finally{pending--;}};
  await fetch('/table-change'+(finish?'?finish=1':''));await wait(()=>reads>=3 && pending===0);
  await new Promise(r=>setTimeout(r,100));win.fetch=original;
 }
 await wait(()=>$('#board tr[data-task]'));listenWarnings();
 if(restore) {
  const present=localStorage.getItem(boardKey)!==null;
  if(present)check(col('#board','goal')===330 && stored(boardKey).status===190 && stored(doneKey).goal===300,'reopened profile restored wrong widths');
  return [{browserRestart:present?'restored board Goal 330 / status 190; done Goal 300':'UNVERIFIED: headless profile did not retain storage; same-page reload/rerender verified in preceding run',osPointerInput:'UNVERIFIED: post-landing operator',osPointerCapture:'UNVERIFIED: post-landing operator'}];
 }
 localStorage.removeItem(boardKey);localStorage.removeItem(doneKey);await reload();
 check(!h('#board','task')&&!h('#board','actions'),'flexible/action column has a handle');
 const drawn=id=>$('#board th[data-col="'+id+'"]').getBoundingClientRect().width;
 const initial={goal:drawn('goal'),task:drawn('task'),stage:drawn('stage'),total:$('#board').getBoundingClientRect().width};
 let el=h('#board','goal'),p=await start(el);
 await mouse('mouseMoved',p.x+90,p.y);check(col('#board','goal')===330,'drag preview');
 check(Math.abs(drawn('task')-(initial.task-90))<1 && drawn('stage')===initial.stage && $('#board').getBoundingClientRect().width===initial.total,'resize changed other fixed columns or table');
 check(localStorage.getItem(boardKey)===null,'drag saved before end');
 await refresh();check(h('#board','goal')===el && el.closest('table').hasAttribute('data-sizing'),'refresh removed active board handle');
 await mouse('mouseReleased',p.x+90,p.y+70);
 check(stored(boardKey).goal===330 && $('#detail').hidden,'drag not saved or opened Task');
 await reload();check(col('#board','goal')===330,'drag reload lost width');
 el=h('#board','stage');await press(el,'ArrowRight');const stage=stored(boardKey).stage;
 check(stage===250 && Number(el.getAttribute('aria-valuenow'))===stage && el.getAttribute('role')==='separator','keyboard save/aria');
 await reload();check(col('#board','stage')===stage,'keyboard reload lost width');
 $('[data-board-view="goals"]').click();await wait(()=>$('#goal-board tr[data-task]'));
 await press(h('#goal-board','status'),'Home');check(stored(boardKey).status===140,'minimum key boundary');
 await press(h('#goal-board','status'),'ArrowLeft');check(stored(boardKey).status===140,'minimum clamp');
 await press(h('#goal-board','status'),'End');const limit=Number(h('#goal-board','status').getAttribute('aria-valuemax'));
 check(Math.abs(stored(boardKey).status-limit)<1 && limit<1600,'area maximum key boundary');
 await press(h('#goal-board','status'),'ArrowRight');check(Math.abs(stored(boardKey).status-limit)<1,'maximum clamp');
 await press(h('#goal-board','status'),'Home');await press(h('#goal-board','status'),'ArrowRight',8);
 check(stored(boardKey).status===190 && stored(boardKey).stage===250,'Shift step or hidden stage lost');
 await reload();check(stored(boardKey).status===190,'board erased hidden status');
 el=h('#board','goal');const before=localStorage.getItem(boardKey);p=await start(el);
 await mouse('mouseMoved',p.x+40,p.y);await key('keyDown','Escape');await key('keyUp','Escape');await mouse('mouseReleased',p.x+40,p.y+70);
 check(col('#board','goal')===330 && localStorage.getItem(boardKey)===before && $('#detail').hidden,'Escape committed or clicked Task');
 for(const event of ['pointercancel','lostpointercapture']) {
  p=await start(el);await mouse('mouseMoved',p.x+60,p.y);
  el.dispatchEvent(new (w().PointerEvent)(event,{bubbles:true,pointerId:1001}));await mouse('mouseReleased',p.x+60,p.y);
  check(!el.closest('table').hasAttribute('data-sizing') && col('#board','goal')===330 && localStorage.getItem(boardKey)===before,event+' committed');
 }
 // ResizeObserver defers size changes until either cancellation or confirmation.
 for(const save of [false,true]) {
  el=h('#board','goal');p=await start(el);await mouse('mouseMoved',p.x+20,p.y);
  const preview=el.closest('table').querySelector('col[data-col="goal"]').getAttribute('width');
  frame.width=900;await wait(()=>w().innerWidth===900);await new Promise(r=>setTimeout(r,100));
  check(el.closest('table').querySelector('col[data-col="goal"]').getAttribute('width')===preview,'observer changed active gesture');
  if(save)await mouse('mouseReleased',p.x+20,p.y);else await key('keyDown','Escape');
  await wait(()=>drawn('goal')<330);check(!save?localStorage.getItem(boardKey)===before:stored(boardKey).goal===350,'resize save/cancel preference');
  frame.width=1440;await wait(()=>w().innerWidth===1440);await reload();
 }
 localStorage.setItem(boardKey,before);await reload();
 frame.width=900;await wait(()=>w().innerWidth===900);await new Promise(r=>setTimeout(r,100));
 const scaledGoal=drawn('goal'),scaledStage=drawn('stage'),scaledTask=drawn('task');
 check(scaledGoal<330,'regression needs scaled preference');
 el=h('#board','goal');p=await start(el);await mouse('mouseMoved',p.x-30,p.y);await mouse('mouseReleased',p.x-30,p.y);
 check(Math.abs(drawn('stage')-scaledStage)<1 && Math.abs(drawn('task')-(scaledTask+30))<1,'scaled confirmation moved another fixed column');
 await refresh();check(Math.abs(drawn('stage')-scaledStage)<1,'refresh moved confirmed fixed column');
 const confirmed=Object.fromEntries(['goal','stage','task','actions'].map(id=>[id,drawn(id)])),confirmedSaved=localStorage.getItem(boardKey);
 const confirmedAria=el.getAttribute('aria-valuenow');
 for(const ending of ['Escape','pointercancel','lostpointercapture','unmoved']) {
  p=await start(el);
  if(ending!=='unmoved')await mouse('mouseMoved',p.x-10,p.y);
  if(ending==='Escape'){await key('keyDown','Escape');await key('keyUp','Escape');}
  else if(ending!=='unmoved')el.dispatchEvent(new (w().PointerEvent)(ending,{bubbles:true,pointerId:1001}));
  await mouse('mouseReleased',p.x,p.y);
  for(const [id,value] of Object.entries(confirmed))check(Math.abs(drawn(id)-value)<0.1,'scaled '+ending+' changed '+id+': '+value+' -> '+drawn(id));
  check(localStorage.getItem(boardKey)===confirmedSaved && el.getAttribute('aria-valuenow')===confirmedAria,'scaled '+ending+' changed storage/aria');
  check(!el.closest('table').hasAttribute('data-sizing') && $('#detail').hidden,'scaled '+ending+' kept gesture/opened Task');
  await refresh();
  for(const [id,value] of Object.entries(confirmed))check(Math.abs(drawn(id)-value)<0.1,'refresh after scaled '+ending+' changed '+id);
 }
 metrics.push({scaledCancel:'Escape / pointercancel / lostpointercapture / unmoved pointerup',confirmed,storageUnchanged:true});
 frame.width=1440;await wait(()=>w().innerWidth===1440);localStorage.setItem(boardKey,before);await reload();
 $('#sidebar a[href="/done"]').click();await wait(()=>$('[data-done-goal]'));$('[data-done-view="tasks"]').click();await wait(()=>$('.done-table tr[data-task]'));
 check(col('.done-table','goal')===240,'done shared board Goal');
 el=h('.done-table','goal');p=await start(el);await mouse('mouseMoved',p.x+50,p.y);
 await refresh(true);check(h('.done-table','goal')===el && el.closest('table').hasAttribute('data-sizing'),'changed done refresh removed active handle');
 check($('.done-table').querySelectorAll('tr[data-task]').length===1,'done redraw not deferred');
 await mouse('mouseReleased',p.x+50,p.y);await wait(()=>$('.done-table').querySelectorAll('tr[data-task]').length===2);
 check(col('.done-table','goal')===290 && stored(doneKey).goal===290 && stored(boardKey).goal===330,'done independent save');
 check($('#detail').hidden,'resize generated task click');
 await press(h('.done-table','goal'),'ArrowRight');check(stored(doneKey).goal===300,'done keyboard');
 $('[data-done-view="goals"]').click();await wait(()=>$('[data-done-goal]'));
 const groupKey=$('[data-done-goal]').dataset.doneGoal;
 const group=()=>frame.contentDocument.querySelector('[data-done-goal="'+groupKey+'"]');
 const sort=()=>$('[data-done-sort="goal"]');
 for(const target of [sort,group]) {
  const address=w().location.href,expanded=group().getAttribute('aria-expanded');
  p=await start(h('.done-table','goal'));await mouse('mouseMoved',p.x+1,p.y);
  const end=target();end.dispatchEvent(new (w().PointerEvent)('pointerup',{bubbles:true,cancelable:true,pointerId:1001,button:0}));
  end.dispatchEvent(new (w().MouseEvent)('click',{bubbles:true,cancelable:true,button:0}));
  check(w().location.href===address&&group().getAttribute('aria-expanded')===expanded,'resize release sorted or folded');
  end.dispatchEvent(new (w().PointerEvent)('pointerdown',{bubbles:true,button:0,pointerId:1002}));end.click();
  if(target===sort)await wait(()=>new URL(w().location.href).searchParams.get('sort')==='goal');
  else check(group().getAttribute('aria-expanded')!==expanded,'fresh Goal click suppressed');
 }
 check(sort().closest('th').getAttribute('aria-sort')==='ascending','sort missing after resizing');
 // Restore the width for the existing independent-storage checks below.
 localStorage.setItem(doneKey,JSON.stringify({...stored(doneKey),goal:300}));
 await reload();check(col('#board','goal')===330 && stored(boardKey).status===190,'board widths changed from done');
 const boardSaved=localStorage.getItem(boardKey),doneSaved=localStorage.getItem(doneKey);
 frame.width=390;await wait(()=>w().innerWidth===390);await refresh();check(col('#board','goal')===120,'narrow did not shrink to minimum');
 frame.width=1440;await wait(()=>w().innerWidth===1440);await reload();
 check(col('#board','goal')===330 && localStorage.getItem(boardKey)===boardSaved && localStorage.getItem(doneKey)===doneSaved,'narrow layout overwrote storage');
 localStorage.removeItem(boardKey);await reload();
 const proto=w().Storage.prototype,set=proto.setItem;proto.setItem=function(){throw new Error('fixture storage denied');};
 await press(h('#board','goal'),'ArrowRight');check(col('#board','goal')===240 && localStorage.getItem(boardKey)===null,'storage write exception did not use default');proto.setItem=set;
 localStorage.setItem(boardKey,boardSaved);await reload();check(col('#board','goal')===330 && stored(boardKey).status===190,'final reload restore');
 const row=$('#board tr[data-task]');row.dispatchEvent(new (w().PointerEvent)('pointerdown',{bubbles:true,button:0,pointerId:1001}));row.click();
 await wait(()=>!$('#detail').hidden && $('#detail-facts h2'));$('#close-detail').click();check($('#detail').hidden,'normal Task click broken after resize');
 metrics.push({drag:330,doneDrag:290,doneKeyboard:300,hiddenStatus:190,narrow:390,desktop:1440,checks:'PointerEvent/KeyboardEvent; area clamp; only Task absorbs; shared board union; observer deferred through cancel/confirm; Escape/pointercancel/lostpointercapture; changed SSE deferral; resize release over sort/Goal suppressed, next clicks work; Goal aria-sort retained; resize/normal Task clicks; reload; independent storage; write exception',captureWarnings:warnings,osPointerInput:'UNVERIFIED: post-landing operator',osPointerCapture:'UNVERIFIED: post-landing operator'});
 return metrics;
}
// Observe the real listener's completion, including refreshRounds' trailing read.
// Installed before the shipped controller registers its SSE listeners.
function observeDoneSignals() {
 const signals=window.tableDoneSignals=[];
 const add=EventSource.prototype.addEventListener;
 EventSource.prototype.addEventListener=function(type,listener,options) {
  if(type!=='changed')return add.call(this,type,listener,options);
  return add.call(this,type,function(event) {
   signals.push(Promise.resolve(listener.call(this,event)));
  },options);
 };
}
async function checkDoneDisplay(width) {
 const frame=document.querySelector('iframe'),w=()=>frame.contentWindow,$=s=>frame.contentDocument.querySelector(s);
 const check=(value,message)=>{if(!value)throw new Error(message);};
 const wait=async predicate=>{for(let n=0;n<900;n++){if(predicate())return;await new Promise(r=>setTimeout(r,20));}throw new Error('Done DOM wait timed out: '+predicate);};
 await wait(()=>$('#board tr[data-task]'));
 $('#sidebar a[href="/done"]').click();await wait(()=>$('[data-done-goal]'));$('[data-done-view="tasks"]').click();await wait(()=>$('.done-table tr[data-task]'));
 $('[data-done-view="goals"]').click();await wait(()=>$('[data-done-goal]'));
 check(!$('.done-table tr[data-task]')&&$('[data-done-goal]').getAttribute('aria-expanded')==='false','initial Goals not collapsed');
 const label=$('[data-done-goal] .full-title'),number=$('[data-done-goal] .goal-number');
 check(w().getComputedStyle(label).position!=='absolute'&&label.getBoundingClientRect().top===number.getBoundingClientRect().top&&label.getBoundingClientRect().left>=number.querySelector('.mono').getBoundingClientRect().right,'Goal title must share one line without overlapping number');
 check(frame.contentDocument.querySelectorAll('[data-done-sort]').length===4&&!$('.done-table th[data-col="commit"] button'),'sortable headers');
 for(const button of frame.contentDocument.querySelectorAll('[data-done-sort]'))check(!button.querySelector('[data-size]'),'size handle inside sort button');
 const group=()=>$('[data-done-goal]'),title=()=>group().querySelector('.full-title');
 const focused=()=>frame.contentDocument.activeElement===group();
 function keypress(key,target) {
  const event=new (w().KeyboardEvent)('keydown',{key,bubbles:true,cancelable:true});
  target.dispatchEvent(event);check(event.defaultPrevented,'Goal title key not consumed: '+key);
 }
 check(title().tabIndex===0&&title().title===title().textContent,'Goal full title unavailable');
 title().focus();keypress('Enter',title());check(group().getAttribute('aria-expanded')==='true'&&focused(),'title Enter lost Goal focus/fold');
 title().focus();keypress(' ',title());check(group().getAttribute('aria-expanded')==='false'&&focused(),'title Space lost Goal focus/fold');
 title().focus();title().click();check(group().getAttribute('aria-expanded')==='true'&&focused(),'title click lost Goal focus/fold');
 keypress('Enter',frame.contentDocument.activeElement);check(group().getAttribute('aria-expanded')==='false'&&focused(),'title click then Enter failed');
 keypress(' ',frame.contentDocument.activeElement);check(group().getAttribute('aria-expanded')==='true'&&focused(),'consecutive Space failed');
 const original=w().fetch,signals=w().tableDoneSignals,signalStart=signals.length;
 let listReads=0,previousHeld=false,releasePrevious;
 const previousGate=new Promise(resolve=>releasePrevious=resolve);
 w().fetch=async(...args)=>{
  const response=await original(...args);
  if(!String(args[0]).includes('/api/project-done?'))return response;
  const read=++listReads,data=await response.json();
  data.groups[0].goal_title+=read===1?' changed on signal':' changed on signal trailing';
  if(read===1) {
   // A second real SSE during this read queues a trailing refresh round.
   await fetch('/table-change');await wait(()=>signals.length===signalStart+2);
  }
  if(read===2){previousHeld=true;await previousGate;}
  return new (w().Response)(JSON.stringify(data),{headers:{'Content-Type':'application/json'}});
 };
 title().focus();await fetch('/table-change');
 await wait(()=>title().textContent.endsWith(' changed on signal')&&previousHeld);
 check(focused()&&group().getAttribute('aria-expanded')==='true','changed signal lost title Goal focus/fold');
 await wait(()=>$('.done-table tr[data-task]'));
 function clickDoneTarget(key) {
  const row=[...frame.contentDocument.querySelectorAll('.done-table tr[data-task]')].find(row=>row.dataset.task===key);
  check(row?.isConnected&&row.dataset.task===key,'Done click target unavailable: '+key);
  row.click();return row;
 }
 function checkDoneClickRejectsWrongTarget() {
  const row=$('.done-table tr[data-task]'),key=row.dataset.task,address=w().location.href;
  let clicks=0;const count=()=>clicks++;
  frame.contentDocument.addEventListener('click',count,true);
  try {
   for(const target of [null,key+'/wrong']) {
    if(target===null)row.removeAttribute('data-task');else row.dataset.task=target;
    let rejected=false;
    try {clickDoneTarget(key);}catch(error){check(error.message==='Done click target unavailable: '+key,'unexpected click error: '+error);rejected=true;}
    check(rejected,'checkDoneClickRejectsWrongTarget accepted '+target);
    check(clicks===0&&w().location.href===address&&$('#detail').hidden,'rejected target had click/navigation effects');
   }
  } finally {row.dataset.task=key;frame.contentDocument.removeEventListener('click',count,true);}
  return {missing:'rejected',wrongKey:'rejected',clicks};
 }
 const rejected=checkDoneClickRejectsWrongTarget();
 let captured=false;
 const afterRefresh=checkDoneClickAfterRefresh();
 try {
  check(previousHeld&&!captured,'row captured before previous SSE/list update completed');
 } finally {releasePrevious();}
 return await afterRefresh;
 async function checkDoneClickAfterRefresh() {
 // A rendered title is not completion: the real listener may have a trailing round.
 await Promise.all(signals.slice(signalStart));
 check(listReads===2&&title().textContent.endsWith(' changed on signal trailing'),'previous trailing list did not render');
 const row=$('.done-table tr[data-task]'),key=row.dataset.task,source=key.split('/')[0];captured=true;
 const path='/api/task/'+key.split('/').slice(1).join('/')+'?project='+source;
 let refreshed=false,changeRequested=false;const signalled=w().fetch;
 // Keep the signalled fixture for any preceding trailing reads until this
 // test requests the unmodified list, rather than racing its own fixture.
 // Hold the real task API response until the real SSE-driven list read has
 // removed the signalled title above. No direct renderer or detail calls.
 w().fetch=async(...args)=>{
  const response=await (changeRequested?original:signalled)(...args);
  if(String(args[0])===path) {
   check(row.isConnected,'row detached before task API response');
   changeRequested=true;await fetch('/table-change');
   await wait(()=>!row.isConnected&&title().textContent===label.textContent);
   const current=[...frame.contentDocument.querySelectorAll('.done-table tr[data-task]')].find(row=>row.dataset.task===key);
   check(current?.isConnected&&current!==row,'SSE did not replace the same task row');refreshed=true;
  }
  return response;
 };
 let api;
 try {api=await (await w().fetch(path)).json();}finally {w().fetch=original;}
 check(refreshed&&!row.isConnected,'checkDoneClickAfterRefresh did not cross a list replacement');
 check(api.goal===key.split('/')[1]&&api.id===key.split('/')[2],'task API returned another target');
 const date=new Date(api.updated_at);
 const expected=$('.done-table tr[data-task] td[data-col="completed"]').textContent;
 check(/^(방금|\d+분 전|\d+시간(?: \d+분)? 전|\d+일 전)$/.test(expected),'not Korean relative completion');
 const absolute=new Intl.DateTimeFormat('sv-SE',{timeZone:'Asia/Seoul',year:'numeric',month:'2-digit',day:'2-digit',hour:'2-digit',minute:'2-digit',hourCycle:'h23'}).format(date)+' KST';
 function cells() {
  for(const id of ['attempt','commit','completed'])check($('.done-table tr[data-task] td[data-col="'+id+'"]'),'missing column '+id);
  check($('.done-table tr[data-task] td[data-col="attempt"]').textContent===String(api.attempt),'attempt changed');
  check($('.done-table tr[data-task] td[data-col="commit"]').textContent===api.merged_commit.slice(0,12),'commit changed');
  const cell=$('.done-table tr[data-task] td[data-col="completed"]'),time=cell.querySelector('time');
  check(cell.textContent===expected,'relative completion changed');check(time&&Date.parse(time.dateTime)===date.getTime()&&time.tabIndex===0&&time.dataset.tip===absolute,'completion time semantics/KST');
  // Full-width/expanded detail makes the underlying list inert. Check the
   // same completion tooltip in the usable foreground, not behind the panel.
   const target=$('#content-wrap').inert?[...frame.contentDocument.querySelectorAll('#detail-facts time')].find(el=>el.dateTime===time.dateTime):time;
   check(target,'foreground completion time absent');target.focus({preventScroll:true});check($('#control-tip').textContent===absolute&&!$('#control-tip').hidden,'completion focus absolute tooltip');target.blur();
 }
 function facts() {
  const text=$('#detail-facts').textContent;
  for(const value of ['완료','시도 '+api.attempt,'Commit '+api.merged_commit.slice(0,12),'완료 '+expected])check(text.includes(value),'detail missing '+value);
 }
 cells();const clicked=clickDoneTarget(key);await wait(()=>$('#detail-facts h2'));facts();cells();
 check(clicked.isConnected&&clicked.dataset.task===key&&clicked.classList.contains('selected'),'refreshed click selected another task');
 check(new URL(w().location.href).pathname==='/task/'+key.split('/').slice(1).join('/'),'refreshed click opened another detail');
 check($('#detail-facts h2').textContent===api.title && $('#detail-facts .detail-title-line .mono').textContent==='T-'+api.seq,'refreshed click showed another title');
 const address=w().location.href,context=new URL(address).searchParams;
 check(context.get('from')==='done'&&context.get('view')==='goals'&&context.get('source')===source,'detail URL lost context');
 $('#expand').click();check($('#detail').classList.contains('expanded'),'not expanded');facts();cells();
 frame.src=address;await wait(()=>w().location.href===address&&$('#detail-facts h2')&&!$('#detail').classList.contains('expanded'));facts();cells();
 $('#close-detail').click();check($('#detail').hidden,'not closed');
 const closed=new URL(w().location.href);
 for(const key of ['project','q','view','sort','dir','page'])check(closed.searchParams.get(key)===context.get(key),'close lost '+key);
 check(closed.pathname==='/done','not done list');cells();
 const wrap=$('.table-scroll');wrap.scrollLeft=wrap.scrollWidth;
 if(width===390)check(wrap.scrollLeft>0,'narrow done table inaccessible');
 return [{source,completion:expected,attempt:api.attempt,commit:api.merged_commit,viewport:width,checks:'real DOM Goal title Enter/Space/click then consecutive keys, changed SSE retains Goal focus; selected/expanded/direct detail reload/closed; relative completion, focusable KST tooltip and columns retained; URL source/list context retained',scrollLeft:wrap.scrollLeft,checkDoneClickAfterRefresh:{previousListReads:listReads,previousDelayed:previousHeld,detached:!row.isConnected,sameKey:clicked.dataset.task===key,detail:api.id},checkDoneClickRejectsWrongTarget:rejected}];
 }
}
async function checkProjectBoard(width) {
 const frame=document.querySelector('iframe'), w=()=>frame.contentWindow, doc=()=>frame.contentDocument, $=s=>doc().querySelector(s);
 const check=(value,message)=>{if(!value)throw new Error(message);};
 const wait=async predicate=>{for(let n=0;n<900;n++){if(predicate())return;await new Promise(r=>setTimeout(r,20));}throw new Error('Project DOM wait timed out: '+predicate);};
 await wait(()=>$('#board tr[data-task]'));
 if(doc().body.classList.contains('collapsed'))$('#collapse').click();
 const {projects}=await (await w().fetch('/api/projects')).json();
 check(projects.length===2,'requires two registered project fixtures');
 const metrics=[];
 for(const theme of ['light','dark']) {
  doc().documentElement.dataset.theme=theme;
  for(const selected of [projects[0].id,projects[1].id,'']) {
   const filter=$('#project-filter');filter.value=selected;filter.dispatchEvent(new (w().Event)('change',{bubbles:true}));
   await wait(()=>new URL(w().location.href).searchParams.get('project')===selected && $('#project-filter').value===selected && [...doc().querySelectorAll('#board tr[data-task]')].length===(selected?4:8));
   await new Promise(r=>setTimeout(r,140));
   const links=[...doc().querySelectorAll('#project-list a')];
   check(links.length===2,'missing sidebar projects');
   for(const link of links) {
    const active=new URL(link.href).searchParams.get('project')===selected, style=w().getComputedStyle(link);
    check(link.classList.contains('active')===active,'sidebar selection disagrees with filter');
    check(style.color===w().getComputedStyle($('#title')).getPropertyValue('color') || active,'inactive project has accent color');
    if(active) {
     const peer=links.find(x=>x!==link), plain=w().getComputedStyle(peer);
     check(style.backgroundColor!==plain.backgroundColor && style.color!==plain.color,'selected project has no visible style: '+theme);
     const probe=doc().createElement('span');
     probe.style.cssText='background:var(--accent-soft);color:var(--accent-text);box-shadow:inset 0 0 0 1px var(--accent-ring)';
     doc().body.append(probe);const expected=w().getComputedStyle(probe);
     check(style.backgroundColor===expected.backgroundColor && style.color===expected.color && style.boxShadow===expected.boxShadow,'selected project does not use standard tint/text/inset ring');
     probe.remove();
    } else check(style.backgroundColor==='rgba(0, 0, 0, 0)','cleared project retains selection background');
   }
   check(doc().querySelectorAll('#project-list a.active').length===(selected?1:0),'whole scope did not clear project selection');
   check($('#sidebar nav a[href="/tasks"]').classList.contains('active')===!selected,'whole scope navigation selection');
   metrics.push({theme,selected: selected||'all',styles:links.map(link=>({active:link.classList.contains('active'),background:w().getComputedStyle(link).backgroundColor,color:w().getComputedStyle(link).color}))});
  }
 }
 // Consume the real searched API in the shipped controller and graph renderer.
 const source=projects[1].id, link=[...doc().querySelectorAll('#project-list a')].find(a=>new URL(a.href).searchParams.get('project')===source);
 link.click();await wait(()=>$('#project-filter').value===source && new URL(w().location.href).searchParams.get('project')===source);
 const search=$('#search');search.value='needle-target';search.dispatchEvent(new (w().Event)('input',{bubbles:true}));
 await wait(()=>doc().querySelectorAll('#board tr[data-task]').length===1);
 check($('#board tr[data-task]').dataset.task===source+'/g/b','state board includes graph context');
 check($('#counts [data-count="pending"] strong').textContent==='1' && $('#counts [data-count="ready"] strong').textContent==='0','counts include graph context');
 const data=await (await w().fetch('/api/project-board?'+new URLSearchParams({project:source,q:'needle-target'}))).json();
 check(data.tasks.length===1 && data.tasks[0].id==='b' && data.goal_tasks.length===1,'API search results widened');
 const graph=data.graph_sources[0];
 check(graph.project===source && graph.graph_tasks.length===1 && graph.graph_tasks[0].id==='a','API lost same-Goal direct predecessor');
 check(graph.tasks[0].depth===1 && graph.graph_tasks[0].depth===0,'API depth ignores predecessor');
 $('[data-board-view="graph"]').click();await wait(()=>$('.graph-node[data-task="'+source+'/g/b"]'));
 const a=$('.graph-node[data-task="'+source+'/g/a"]'),b=$('.graph-node[data-task="'+source+'/g/b"]');
 check(a && b && doc().querySelectorAll('.graph-node').length===2,'searched graph lost predecessor or widened scope');
 check(!a.classList.contains('match') && b.classList.contains('match'),'search/context styling differs');
 check(Number(a.parentElement.getAttribute('x'))<Number(b.parentElement.getAttribute('x')),'graph depth columns collapsed');
 check(doc().querySelectorAll('.graph-edge:not(.tip)').length===1 && $('.graph-edge.tip[marker-end]'),'same-Goal dependency edge absent');
 metrics.push({source,search:'needle-target',tasks:data.tasks.map(t=>t.id),context:graph.graph_tasks.map(t=>t.id),depths:[graph.graph_tasks[0].depth,graph.tasks[0].depth],nodes:2,edges:1});
 return metrics;
}
if(process.argv[2]) {
 const origin=new URL(process.argv[2]), projects=process.argv[4]==='projects', done=process.argv[4]==='done', sizing=process.argv[4]==='sizing'||done||projects;let width=1440,restore=false;
 const proxy=createServer((req,res)=>{
  if(req.url==='/table-host') {
   res.setHeader('Content-Type','text/html');
   res.end(`<iframe title="Console test viewport" width="${width}" height="900" frameborder="0" src="/tasks?view=status"></iframe>${sizing?'<script type="module" src="/table-check.js"></script>':''}`);return;
  }
  if(req.url==='/table-result') {
   let body='';req.on('data',data=>body+=data);req.on('end',()=>{res.end('OK');receiveDOM(JSON.parse(body));});return;
  }
  if(done&&req.url==='/table-signals.js') {
   res.setHeader('Content-Type','text/javascript');
   res.end(`(${observeDoneSignals})();`);return;
  }
  if(req.url==='/table-check.js') {
   res.setHeader('Content-Type','text/javascript');
   res.end(`let result;try{const metrics=await (${projects?checkProjectBoard:done?checkDoneDisplay:sizing?checkSizing:checkDOM})(${sizing&&!done&&!projects?restore:width});result={status:'pass',browser:navigator.userAgent,viewport:${sizing?'document.querySelector("iframe").contentWindow.innerWidth':'innerWidth'},metrics};}catch(error){result={status:'fail',error:error.stack};}await fetch('/table-result',{method:'POST',body:JSON.stringify(result)});`);return;
  }
  const upstream=request(new URL(req.url,origin),{method:req.method,headers:{...req.headers,host:origin.host}},response=>{
   res.writeHead(response.statusCode,response.headers);
   if((done||!sizing) && response.headers['content-type']?.startsWith('text/html')) {
    let html='';response.on('data',data=>html+=data);response.on('end',()=>res.end(done
     ?html.replace('<head>','<head><script src="/table-signals.js"></script>')
     :html.replace('</body>','<script type="module" src="/table-check.js"></script></body>')));
   } else response.pipe(res);
  });
  upstream.on('error',error=>{res.destroy(error);});res.on('close',()=>upstream.destroy());req.pipe(upstream);
 });
 await new Promise(resolve=>proxy.listen(0,'127.0.0.1',resolve));
 console.log('DOM environment:',process.platform,process.version,'temporary store; ephemeral HTTP/SSE proxy; isolated browser profile');
 try {
  for(width of sizing&&!done?[1440]:[1440,1024,390])await browserDOM(process.argv[3],width,`http://127.0.0.1:${proxy.address().port}/table-host`);
  if(sizing&&!done&&!projects){restore=true;await browserDOM(process.argv[3],width,`http://127.0.0.1:${proxy.address().port}/table-host`);}
 } finally {proxy.closeAllConnections();await new Promise(resolve=>proxy.close(resolve));}
}
