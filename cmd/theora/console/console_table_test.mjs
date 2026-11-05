// Widths are the controller's numbers, not measured pixels.
import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
import {setFlagsFromString} from 'node:v8';
import {runInNewContext} from 'node:vm';
const source=await readFile(new URL('./console/table.js',import.meta.url),'utf8');
const T=await import('data:text/javascript;base64,'+Buffer.from(source).toString('base64'));
const dom=await import('./restart_dom.mjs');
// Browser primitives the DOM fixture does not carry; keep them in this fixture.
const proto=Object.getPrototypeOf(dom.document.createElement('div'));
Object.defineProperty(proto,'checkVisibility',{value(){for(let node=this;node;node=node.parent)if(node.hidden||node.style?.display==='none')return false;return this.isConnected;}});
// col is a void element; otherwise the fixture nests a second table inside the first.
const html=Object.getOwnPropertyDescriptor(proto,'innerHTML');
Object.defineProperty(proto,'innerHTML',{get:html.get,set(value){html.set.call(this,value.replace(/<col\b[^>]*>/g,tag=>tag.replace(/\/?>$/,'/>')));}});
Object.defineProperties(proto,{
 closest:{value:function closest(selector){for(let node=this;node;node=node.parent)if(node.matches?.(selector))return node;return null;}},
 setPointerCapture:{value(){this.capture=1;}},
 hasPointerCapture:{value(){return false;}},
 releasePointerCapture:{value(){}}
});
// Without a CSS box a detached element cannot expose or change its scroll offset.
Object.defineProperty(proto,'scrollLeft',{get(){return this.isConnected?(this._scrollLeft??0):0;},set(value){if(this.isConnected)this._scrollLeft=Number(value);}});
// Native ResizeObserver drops its reference to an element on unobserve.
globalThis.ResizeObserver.prototype.unobserve=function(node){this.nodes=this.nodes.filter(n=>n!==node);};
const values=new Map(),listeners=new Map(),tables=new Map();
const sizingBoard={...T.tables.board,cols:['id','task','goal','stage','actions']};
globalThis.localStorage={getItem:key=>values.get(key)??null,setItem:(key,value)=>values.set(key,value)};
values.set(T.storageKey('board'),JSON.stringify({id:100,goal:280,stage:250,actions:128}));
for(const name of ['board','goals'])assert.deepEqual(T.readWidths(name),{id:100,goal:280,stage:250},name+' ignores the stored action width');
function screenTables(name,area) {
 const def=name==='board'?sizingBoard:T.tables[name],cols=new Map(),handles=new Map(),attrs={};
 for(const key of def.cols)cols.set(key,{width:(def.columns?.[key]??T.columns[key]).width??0,setAttribute(_,value){this.width=Number(value);}});
 T.tableFrame(def,'');
 const table={dataset:{table:name,tableKey:T.tableKey(def)},querySelectorAll:()=>[],getAttribute:key=>attrs[key],closest:selector=>selector==='[data-table]'?table:area,setAttribute(key,value){attrs[key]=value;},removeAttribute(key){delete attrs[key];},querySelector(selector){
  const key=/="([^"]+)"/.exec(selector)?.[1];return selector.startsWith('col')?cols.get(key):handles.get(key)??null;
 }};
 for(const key of def.cols.slice(0,-1))handles.set(key,{dataset:{size:key},attrs:{},closest(selector){
  if(selector==='.column-size')return this;
  if(selector==='th')return {getBoundingClientRect:()=>({width:cols.get(key).width})};
  return table;
 },setAttribute(k,v){this.attrs[k]=v;},focus(){},setPointerCapture(){},hasPointerCapture(){return false;}});
 tables.set(name,{table,def,cols,handles,area});return tables.get(name);
}
const boardArea={clientWidth:1400,checkVisibility:()=>true},accountsArea={clientWidth:1400,checkVisibility:()=>true};
const board=screenTables('board',boardArea),accounts=screenTables('accounts',accountsArea);
const capture={setPointerCapture(id){this.pointer=id;},hasPointerCapture(id){return this.pointer===id;},releasePointerCapture(){this.pointer=null;}};
const root={documentElement:capture,defaultView:{ResizeObserver:class{observe(){} unobserve(){}},MutationObserver:null},querySelector:()=>null,querySelectorAll:()=>[...tables.values()].map(entry=>entry.table),
 addEventListener(type,fn){if(!listeners.has(type))listeners.set(type,[]);listeners.get(type).push(fn);}};
let finished=0;
const sizing=T.bindSizing(root,()=>finished++);sizing.layout();
const pairOf=(screen,key)=>{const {cols,room}=tables.get(screen).def;return cols.indexOf(room)>cols.indexOf(key)?room:cols[cols.indexOf(key)+1];};
const width=(screen,key)=>tables.get(screen).cols.get(key).width;
const widths=(screen)=>Object.fromEntries(tables.get(screen).def.cols.map(key=>[key,width(screen,key)]));
const total=screen=>Object.values(widths(screen)).reduce((n,value)=>n+value,0);
function fire(type,screen,key,extra={}) {
 const event={target:tables.get(screen).handles.get(key),button:0,pointerId:1,clientX:0,preventDefault(){},stopImmediatePropagation(){},...extra};
 for(const fn of listeners.get(type)??[])fn(event);
}
function press(screen,key,arrow) {fire('keydown',screen,key,{key:arrow});fire('keyup',screen,key,{key:arrow});}
function drag(screen,key,dx) {
 fire('pointerdown',screen,key);
 if(dx)fire('pointermove',screen,key,{clientX:dx});
 fire('pointerup',screen,key,{clientX:dx});
}
press('board','stage','ArrowLeft');press('accounts','detail','ArrowLeft');
for(const [screen,boundaries] of [['board',['id','task','goal','stage']],['accounts',['account','usage','detail']]]) {
 const {def}=tables.get(screen);
 for(const key of boundaries) {
  const pair=pairOf(screen,key),before=widths(screen),sum=total(screen),ends=finished;
  for(const move of ['key','pointer']) {
   if(move==='key')press(screen,key,'ArrowRight');else drag(screen,key,10);
   assert.equal(width(screen,key),before[key]+10,`${screen} ${key} did not grow towards the pointer`);
   assert.equal(width(screen,pair),before[pair]-10,`${screen} ${pair} did not give up the growth`);
   for(const name of def.cols)if(![key,pair].includes(name))assert.equal(width(screen,name),before[name],`${screen} ${name} moved`);
   assert.equal(total(screen),sum,`${screen} table total changed`);
   const stored=T.readWidths(screen);
   for(const name of def.saved)if(def.cols.includes(name))assert.equal(stored[name],name===key?before[key]+10:name===pair?before[pair]-10:before[name],`${screen} ${name} was not stored`);
   if(move==='key')press(screen,key,'ArrowLeft');else drag(screen,key,-10);
   assert.equal(width(screen,key),before[key],`${screen} ${key} did not move back`);
   assert.equal(width(screen,pair),before[pair]);
   assert.deepEqual(widths(screen),before,'moving back changed another column or the total');
  }
  assert.equal(finished,ends+4,'each confirmed key or pointer gesture must notify the controller once');
 }
 assert.equal(def.room in T.readWidths(screen),false,`${screen} stored its remaining-area column`);
}
assert.equal('task' in JSON.parse(values.get(T.storageKey('board'))??'{}'),false,'the remaining-area column must not be stored');
assert.equal('actions' in JSON.parse(values.get(T.storageKey('board'))??'{}'),false,'a board commit must not persist the action width');
assert.equal('actions' in T.readWidths('board'),false,'the next board opening must have no stored action width');
assert.equal(T.storageKey('board'),'theora.table.board');assert.equal(T.storageKey('board'),T.storageKey('goals'));
assert.notEqual(T.storageKey('board'),T.storageKey('done'));assert.equal(T.storageKey('accounts'),'theora.table.accounts');
assert.equal(T.columns.account.min,210);
values.set(T.storageKey('accounts'),JSON.stringify({account:160}));
assert.deepEqual(T.readWidths('accounts'),{},'a saved width below the new minimum is ignored');
assert.equal(T.fitWidths('accounts',300,T.readWidths('accounts')).account,210,'a narrow table keeps the new account minimum');
values.delete(T.storageKey('accounts'));
const accountPair=pairOf('accounts','detail');
for(let n=0;n<200;n++)press('accounts','detail','ArrowRight');
assert.equal(width('accounts',accountPair),T.columns[accountPair].min);
const floorDetail=width('accounts','detail');
press('accounts','detail','ArrowRight');
assert.equal(width('accounts','detail'),floorDetail+10,'the boundary must overflow past the pair minimum');
assert.equal(width('accounts',accountPair),T.columns[accountPair].min);
press('accounts','detail','ArrowLeft');
assert.equal(width('accounts','detail'),floorDetail,'the boundary did not come back');
assert.equal(width('accounts',accountPair),T.columns[accountPair].min);
press('accounts','detail','ArrowLeft');
assert.equal(width('accounts',accountPair),T.columns[accountPair].min,'overflow is consumed before growing X');
const storedBeforeNarrow=T.readWidths('accounts');
accountsArea.clientWidth=300;sizing.layout();
for(const key of T.tables.accounts.cols)assert.ok(width('accounts',key)>=T.columns[key].min,key);
assert.deepEqual(T.readWidths('accounts'),storedBeforeNarrow,'a narrow area overwrote the stored widths');
accountsArea.clientWidth=1400;sizing.layout();
assert.deepEqual(T.readWidths('accounts'),storedBeforeNarrow);
for(const narrow of [false,true]) {
 boardArea.clientWidth=narrow?700:1400;sizing.layout();
 const before=widths('board'),saved=values.get(T.storageKey('board'));
 fire('pointerdown','board','goal');fire('pointermove','board','goal',{clientX:50});
 assert.notEqual(width('board','goal'),before.goal);
 assert.ok(total('board')>=Object.values(before).reduce((n,v)=>n+v,0));
 fire('pointercancel','board','goal');
 assert.deepEqual(widths('board'),before);assert.equal(values.get(T.storageKey('board')),saved);
 fire('keydown','board','goal',{key:'ArrowLeft',shiftKey:true});
 assert.equal(width('board','goal'),Math.max(T.columns.goal.min,before.goal-50));
 fire('keydown','board','goal',{key:'Escape'});
 assert.deepEqual(widths('board'),before);assert.equal(values.get(T.storageKey('board')),saved);assert.equal(sizing.active,false);
}
boardArea.clientWidth=1400;sizing.layout();
const boardSaved=values.get(T.storageKey('board'));
values.delete(T.storageKey('accounts'));accountsArea.clientWidth=2600;sizing.layout();
assert.equal(total('accounts'),2600);assert.ok(width('accounts','usage')>1600);
const wideBefore=widths('accounts');
fire('keydown','accounts','usage',{key:'ArrowRight'});
assert.equal(width('accounts','usage'),wideBefore.usage+10);assert.equal(width('accounts','detail'),wideBefore.detail-10);
assert.equal(total('accounts'),2600);fire('keyup','accounts','usage',{key:'ArrowRight'});
const homeSpan=width('accounts','usage')+width('accounts','detail');
fire('keydown','accounts','usage',{key:'Home'});
assert.equal(width('accounts','usage'),T.columns.usage.min);assert.equal(width('accounts','detail'),homeSpan-T.columns.usage.min);
fire('keyup','accounts','usage',{key:'Home'});assert.equal(T.readWidths('accounts').detail,homeSpan-T.columns.usage.min);
fire('keydown','accounts','usage',{key:'End'});
assert.equal(width('accounts','detail'),T.columns.detail.min);assert.equal(width('accounts','usage'),homeSpan-T.columns.detail.min);
assert.ok(width('accounts','usage')>1600,'the remaining-area column must not be capped at the stored maximum');
const usageHandle=accounts.handles.get('usage');
assert.equal(usageHandle.attrs['aria-valuenow'],usageHandle.attrs['aria-valuemax']);
fire('keyup','accounts','usage',{key:'End'});assert.equal(T.readWidths('accounts').detail,T.columns.detail.min);
assert.equal(values.get(T.storageKey('board')),boardSaved);
values.set(T.storageKey('accounts'),JSON.stringify({account:300,usage:900,accountActions:200,detail:1}));
assert.deepEqual(T.readWidths('accounts'),{account:300,accountActions:200});
values.set(T.storageKey('accounts'),JSON.stringify({account:300,accountActions:100}));
assert.deepEqual(T.readWidths('accounts'),{account:300});
values.set(T.storageKey('accounts'),'{bad');assert.deepEqual(T.readWidths('accounts'),{});
const sum=values=>Object.values(values).reduce((n,v)=>n+v,0);
const wide=T.fitWidths('accounts',1168,{}),roomy=T.fitWidths('accounts',1168,{account:1000}),narrow=T.fitWidths('accounts',600,{account:1000});
values.set(T.storageKey('accounts'),JSON.stringify({account:1000,detail:300}));
assert.equal(sum(wide),1168);assert.equal(wide.usage,1168-wide.account-wide.detail-wide.accountActions);assert.ok(wide.usage>T.columns.usage.min);
assert.ok(sum(roomy)>1168);assert.equal(roomy.usage,T.columns.usage.min);
assert.ok(roomy.usage>=T.columns.usage.min);assert.equal(roomy.account,1000);assert.ok(roomy.detail>=T.columns.detail.min);
for(const key of T.tables.accounts.cols)assert.ok(narrow[key]>=T.columns[key].min,key);
assert.deepEqual(T.readWidths('accounts'),{account:1000,detail:300});assert.deepEqual(T.fitWidths('accounts',1168,{account:1000}),roomy);
values.set(T.storageKey('board'),'{bad');assert.deepEqual(T.readWidths('board'),{});
values.set(T.storageKey('board'),JSON.stringify({goal:1,id:Infinity,task:1000,status:300}));
assert.deepEqual(T.readWidths('board'),{status:300});
assert.deepEqual(T.readWidths('board',{getItem(){throw new Error('blocked');}}),{});
values.delete(T.storageKey('board'));
const empty={sort:'',dir:''};
assert.notDeepEqual(T.nextOrder(empty,'id','board'),empty,'the first press must differ from the default state');
assert.deepEqual(T.nextOrder(empty,'id','board'),{sort:'id',dir:'asc'});
assert.deepEqual(T.nextOrder({sort:'id',dir:'asc'},'id','board'),{sort:'id',dir:'desc'});
assert.deepEqual(T.nextOrder({sort:'id',dir:'desc'},'id','board'),empty);
for(const column of ['id','task','goal']) {
 const seen=[];
 let order=empty;
 for(let n=0;n<3;n++){order=T.nextOrder(order,column,'board');seen.push([order.sort,order.dir]);}
 assert.deepEqual(seen,[[column,'asc'],[column,'desc'],['','']],column);
}
let done=empty;
for(const [step,want] of [[1,{sort:'completed',dir:'desc'}],[2,{sort:'completed',dir:'asc'}],[3,empty]]) {
 done=T.nextOrder(done,'completed','done');assert.deepEqual(done,want,'done 완료 '+step);
}
assert.deepEqual(T.nextOrder(empty,'attempt','done'),{sort:'attempt',dir:'desc'},'done의 시도는 내림차순에서 시작한다');
assert.deepEqual(T.nextOrder({sort:'attempt',dir:'desc'},'attempt','done'),{sort:'attempt',dir:'asc'});
assert.deepEqual(T.nextOrder({sort:'attempt',dir:'asc'},'attempt','done'),empty);
assert.deepEqual(T.nextOrder({sort:'goal',dir:'desc'},'task','board'),{sort:'task',dir:'asc'});
assert.deepEqual(T.nextOrder({sort:'completed',dir:'asc'},'goal','done'),{sort:'goal',dir:'asc'});
const headRoot=dom.document.createElement('div');
headRoot.innerHTML=T.tableHead('done',empty);
assert.equal(headRoot.querySelector('th[data-col="completed"]').getAttribute('aria-sort'),'descending');
assert.equal(headRoot.querySelector('th[data-col="goal"]').getAttribute('aria-sort'),'none');
headRoot.innerHTML=T.tableHead('done',{sort:'goal',dir:'asc'});
assert.equal(headRoot.querySelector('th[data-col="completed"]').getAttribute('aria-sort'),'none');
assert.equal(headRoot.querySelector('th[data-col="goal"]').getAttribute('aria-sort'),'ascending');
headRoot.innerHTML=T.tableHead('board',empty);
assert.equal(headRoot.querySelector('th[data-col="goal"]').getAttribute('aria-sort'),'ascending');
assert.ok(headRoot.querySelector('th[data-col="goal"] [data-sort]').querySelector('.chevron'),'the default column shows its direction chevron');
assert.equal(headRoot.querySelector('th[data-col="task"] [data-sort]').querySelector('.chevron'),null,'an unsorted column shows no chevron');
for(const column of ['goal','task']) {
 const button=headRoot.querySelector(`th[data-col="${column}"] [data-sort]`);
 assert.equal(button.querySelector('.column-label').textContent,(T.tables.board.columns?.[column]??T.columns[column]).label,column+' head text is one label span');
 assert.equal(button.getAttribute('title'),(T.tables.board.columns?.[column]??T.columns[column]).label,column+' head names its whole text');
}
assert.equal(headRoot.querySelector('th[data-col="goal"] [data-sort]').children.map(node=>node.className).join(','),'column-label,chevron up','the chevron stays outside the label span');
assert.equal(headRoot.querySelector('th[data-col="stage"] .column-label').textContent,'진행','an unsorted head text also sits in the label span');
assert.equal(headRoot.querySelector('th[data-col="stage"]').getAttribute('aria-sort')??null,null);
assert.doesNotMatch(T.tableCols('board'),/"}/,'rendered col width has a stray attribute after its value');
headRoot.innerHTML=T.tableCols('board')+T.tableHead('board',empty);
assert.deepEqual(headRoot.querySelectorAll('.column-size').map(n=>n.dataset.size),['goal','task','stage']);
assert.deepEqual(headRoot.querySelectorAll('col').map(n=>[n.dataset.col,n.getAttribute('width')??null]),
 [['goal',null],['task',null],['stage',null],['actions',null]]);
const pageDef={name:'sample',key:'sample',label:'샘플',class:'task-table sample-table',memory:'page',dom:true,
 cols:['task','attempt','completed'],room:'task',saved:['attempt','completed'],sorts:{task:'asc',attempt:'asc',completed:'asc'},filters:[],defaultSort:'task'};
const row=(id,task,attempt,completed)=>`<tr data-row="${id}"><td data-col="task" data-sort-value="${task}">${id}</td><td data-col="attempt" data-sort-value="${attempt}">${attempt}</td><td data-col="completed" data-sort-value="${completed[0]}">${completed[1]}</td></tr>`;
const fixed='<tr class="group" data-row="fixed"><td colspan="3">묶음</td></tr>';
const drawn=[['r1','b',30,[1200,'1.2k']],['r2','a',10,[900,'900']]];
const rest=[['r3','d',10,[1500,'1.5k']],['r4','c',20,[100,'100']]];
const markup=rows=>T.tableFrame(pageDef,'',[rows[0],rows[1]].map(r=>row(...r)).join('')+fixed+rows.slice(2).map(r=>row(...r)).join(''));
const sample=()=>dom.root.querySelector('[data-table="sample"]');
const rowsOf=table=>table.querySelectorAll('tbody tr').map(n=>n.dataset.row);
const order=()=>rowsOf(sample());
const mark=column=>sample().querySelector(`th[data-col="${column}"]`).getAttribute('aria-sort');
const click=(table,column)=>dom.root.fire('click',{target:table.querySelector(`[data-sort="${column}"]`),preventDefault(){},stopPropagation(){},stopImmediatePropagation(){}});
dom.document.documentElement=capture;
const pageSizing=T.bindSizing(dom.root,()=>{});
const watcher=()=>globalThis.MutationObserver.all.at(-1).check();
// The fixture has no layout, so the scroll width is set before the controller adopts a table.
const draw=html=>{dom.root.innerHTML=html;dom.root.querySelector('.table-scroll').clientWidth=1400;watcher();};
draw(markup([...drawn,...rest]));
assert.deepEqual(order(),['r1','r2','fixed','r3','r4'],'a new table keeps the order it was drawn in');
assert.equal(mark('task'),'ascending','the default column shows its default direction');
assert.equal(mark('attempt'),'none');
click(sample(),'attempt');
assert.deepEqual(order(),['r2','r1','fixed','r3','r4'],'data-sort-value ascending inside each run');
assert.equal(mark('attempt'),'ascending');assert.equal(mark('task'),'none');
click(sample(),'attempt');
assert.deepEqual(order(),['r1','r2','fixed','r4','r3'],'the opposite direction');
assert.equal(mark('attempt'),'descending');
click(sample(),'attempt');
assert.deepEqual(order(),['r1','r2','fixed','r3','r4'],'the third press returns to the drawn order');
assert.equal(mark('attempt'),'none');assert.equal(mark('task'),'ascending');
click(sample(),'completed');
assert.deepEqual(order(),['r2','r1','fixed','r4','r3'],'formatted numbers sort by their value, not their text');
click(sample(),'task');
assert.deepEqual(order(),['r2','r1','fixed','r4','r3'],'text ascending');
click(sample(),'task');
assert.deepEqual(order(),['r1','r2','fixed','r3','r4'],'text descending');
for(const cell of sample().querySelectorAll('td[data-col="task"]'))cell.removeAttribute('data-sort-value');
click(sample(),'completed');click(sample(),'task');
assert.deepEqual(order(),['r1','r2','fixed','r3','r4'],'textContent is the value when data-sort-value is absent');
click(sample(),'attempt');
draw(T.tableFrame({...pageDef,name:'tie',class:'task-table tie-table'},'',
 [['x','z',10,[1,'a']],['y','a',10,[1,'b']]].map(r=>row(...r)).join('')));
const tie=()=>dom.root.querySelector('[data-table="tie"]');
for(const n of [1,2,3]) {
 click(tie(),'attempt');
 assert.deepEqual(rowsOf(tie()),['x','y'],'equal values must keep the drawn order on press '+n);
}
draw(markup([...rest,...drawn]));
assert.deepEqual(order(),['r3','r4','fixed','r2','r1'],'the remembered order was not applied to the redrawn table');
assert.equal(mark('attempt'),'ascending','the redrawn header lost the remembered direction');assert.equal(mark('task'),'none');
assert.ok(sample().querySelector('[data-sort="attempt"] .chevron'),'the redrawn header lost the direction indicator');
assert.equal(sample().querySelector('[data-sort="attempt"] .column-label').textContent,T.columns.attempt.label,'a rewritten head keeps its label span');
assert.deepEqual(sample().querySelector('[data-sort="attempt"]').children.map(node=>node.className),['column-label','chevron up'],'a rewritten head keeps the chevron outside its label span');
sample().querySelector('[data-row="r4"] td[data-col="attempt"]').setAttribute('data-sort-value','5');
watcher();
assert.deepEqual(order(),['r3','r4','fixed','r2','r1'],'a cell-only change reordered the rows on its own');
T.applyOrder(sample());
assert.deepEqual(order(),['r4','r3','fixed','r2','r1'],'applyOrder did not use the changed values');
const detached=dom.document.createElement('div');detached.innerHTML=markup([...drawn,...rest]);
const detachedTable=detached.querySelector('table'),detachedRows=rowsOf(detachedTable);
T.applyOrder(detachedTable);assert.deepEqual(rowsOf(detachedTable),detachedRows);
assert.equal(detachedTable.querySelector('th[data-col="attempt"]').getAttribute('aria-sort'),'none');
assert.equal(detachedTable.querySelector('tr[data-row]').getAttribute('data-drawn'),undefined);
const foreign=dom.document.createElement('table');foreign.innerHTML='<tbody><tr><td>unchanged</td></tr></tbody>';dom.root.append(foreign);
const foreignRow=foreign.querySelector('tr');T.applyOrder(foreign);assert.equal(foreign.querySelector('tr'),foreignRow);assert.equal(foreignRow.getAttribute('data-drawn'),undefined);
const nonTable=dom.document.createElement('div');nonTable.setAttribute('data-table','sample');nonTable.innerHTML=row('invalid','b',30,[1,'a']);dom.root.append(nonTable);
for(const value of [null,undefined,0,'table',{},nonTable])assert.doesNotThrow(()=>T.applyOrder(value));
assert.equal(nonTable.querySelector('tr').getAttribute('data-drawn'),undefined,'a non-table element was marked for sorting');
T.resetOrders();
assert.deepEqual(order(),['r3','r4','fixed','r1','r2'],'a reset must show the order the table was drawn in');
assert.equal(mark('attempt'),'none');assert.equal(mark('task'),'ascending');
const pageHandle=sample().querySelector('[data-size="attempt"]');
pageHandle.closest('th').getBoundingClientRect=()=>({width:80});
const attemptWidth=()=>Number(sample().querySelector('col[data-col="attempt"]').getAttribute('width')??T.columns.attempt.width);
const beforeAttempt=attemptWidth();
dom.root.fire('keydown',{target:pageHandle,key:'ArrowRight',preventDefault(){}});
dom.root.fire('keyup',{target:pageHandle,key:'ArrowRight',preventDefault(){}});
assert.equal(attemptWidth(),beforeAttempt+10,'the page table boundary did not move');
const kept=T.readWidths(pageDef).attempt;
assert.equal(kept,beforeAttempt+10,'a page-memory width was not remembered');
assert.equal(values.get(T.storageKey(pageDef)),undefined,'a page-memory width was written to localStorage');
assert.match(T.storageKey(pageDef),/^sample\|task,attempt,completed$/);
draw(markup([...drawn,...rest]));
assert.equal(attemptWidth(),kept,'the same column set lost its width');
const pointerHandle=sample().querySelector('[data-size="attempt"]');
pointerHandle.closest('th').getBoundingClientRect=()=>({width:kept});
let consumed=false;
dom.root.fire('pointerdown',{target:pointerHandle,button:0,pointerId:1,clientX:0,preventDefault(){}});
dom.root.fire('pointerup',{target:pointerHandle,pointerId:1,clientX:0,preventDefault(){}});
dom.root.fire('click',{target:sample().querySelector('[data-sort="attempt"]'),preventDefault(){consumed=true;},stopPropagation(){},stopImmediatePropagation(){}});
assert.equal(consumed,true,'the click after a handle pointerup was not consumed');
assert.deepEqual(order(),['r1','r2','fixed','r3','r4'],'a handle drag changed the row order');
assert.equal(mark('attempt'),'none');
function dynamicDef(name,keys,labels) {
 return {name,key:name,label:name,class:'task-table',memory:'page',dom:true,cols:keys,room:keys[0],saved:keys.slice(1),
  columns:Object.fromEntries(keys.map((key,n)=>[key,{label:labels[n],min:64,width:120}])),sorts:Object.fromEntries(keys.map(key=>[key,'asc']))};
}
function dynamicFrame(def,id) {
 const rows=[['high',2],['low',1]].map(([label,value])=>`<tr data-row="${id}-${label}">${def.cols.map(key=>`<td data-col="${key}" data-sort-value="${value}">${value}</td>`).join('')}</tr>`).join('');
 return T.tableFrame(def,id,rows);
}
function drawConfigs(configs) {
 dom.root.innerHTML=configs.map(([def,id])=>dynamicFrame(def,id)).join('');
 for(const box of dom.root.querySelectorAll('.table-scroll'))box.clientWidth=400;
 watcher();
}
const colWidth=(table,key)=>Number(table.querySelector(`col[data-col="${key}"]`).getAttribute('width'));
function resizeRight(table,key) {
 const handle=table.querySelector(`[data-size="${key}"]`);
 handle.closest('th').getBoundingClientRect=()=>({width:colWidth(table,key)});
 dom.root.fire('keydown',{target:handle,key:'ArrowRight',preventDefault(){}});
 dom.root.fire('keyup',{target:handle,key:'ArrowRight',preventDefault(){}});
}
const ab=dynamicDef('changing',['a','b'],['A','B']),ac=dynamicDef('changing',['a','c'],['A','C']);
drawConfigs([[ab,'ab'],[ac,'ac']]);
const config=id=>dom.document.getElementById(id),direction=(id,key)=>config(id).querySelector(`th[data-col="${key}"]`).getAttribute('aria-sort');
assert.equal(config('ab').querySelector('[data-sort="b"]').textContent,'B');
assert.equal(config('ac').querySelector('[data-sort="c"]').textContent,'C');
click(config('ab'),'b');click(config('ac'),'c');click(config('ac'),'c');
assert.deepEqual(rowsOf(config('ab')),['ab-low','ab-high']);assert.deepEqual(rowsOf(config('ac')),['ac-high','ac-low']);
assert.equal(direction('ab','b'),'ascending');assert.equal(direction('ac','c'),'descending');
for(const [id,key,def] of [['ab','b',ab],['ac','c',ac]]) {
 const before=colWidth(config(id),'a'),pair=colWidth(config(id),key);
 resizeRight(config(id),'a');
 assert.equal(colWidth(config(id),'a'),before+10);assert.equal(colWidth(config(id),key),pair-10);
 assert.deepEqual(T.readWidths(def),{[key]:pair-10});
}
drawConfigs([[ac,'ac'],[ab,'ab']]);
assert.equal(colWidth(config('ab'),'b'),110);assert.equal(colWidth(config('ac'),'c'),110);
assert.deepEqual(rowsOf(config('ab')),['ab-low','ab-high']);assert.equal(direction('ab','b'),'ascending');
assert.deepEqual(rowsOf(config('ac')),['ac-high','ac-low']);assert.equal(direction('ac','c'),'descending');
const mdFirst=dynamicDef('markdown',['0','1'],['a,b','c']),mdSecond=dynamicDef('markdown',['0','1'],['a','b,c']);
assert.notEqual(T.tableKey(mdFirst),T.tableKey(mdSecond));
drawConfigs([[mdFirst,'md-first'],[mdSecond,'md-second']]);
click(config('md-first'),'1');resizeRight(config('md-first'),'0');
assert.equal(direction('md-second','1'),'none');assert.equal(colWidth(config('md-second'),'1'),120);
assert.deepEqual(T.readWidths(mdSecond),{});
drawConfigs([[mdSecond,'md-second'],[mdFirst,'md-first']]);
assert.equal(config('md-first').querySelector('[data-sort="1"]').textContent,'c');
assert.equal(config('md-second').querySelector('[data-sort="1"]').textContent,'b,c');
assert.equal(colWidth(config('md-first'),'1'),110);assert.equal(colWidth(config('md-second'),'1'),120);
assert.equal(direction('md-first','1'),'ascending');assert.equal(direction('md-second','1'),'none');
assert.deepEqual(rowsOf(config('md-first')),['md-first-low','md-first-high']);
assert.deepEqual(rowsOf(config('md-second')),['md-second-high','md-second-low']);
const fitDef={name:'fit',key:'fit',label:'fit',class:'task-table',dom:true,cols:['a','b','room'],room:'room',saved:['a','b'],sorts:{a:'asc',b:'asc'},defaultSort:'a',
 columns:{a:{label:'a',min:64,width:120},b:{label:'b',min:64,width:120},room:{label:'방',min:100,width:100}}};
const fitRow='<tr><td data-col="a">1</td><td data-col="b">2</td><td data-col="room">3</td></tr>';
let measures=0;
function drawFit(area,content={a:20,b:1000,room:50},heads={},def=fitDef) {
 dom.root.innerHTML=T.tableFrame(def,'',fitRow);
 dom.root.querySelector('.table-scroll').clientWidth=area;
 for(const head of dom.root.querySelector('thead').querySelectorAll('th[data-col]'))head.getBoundingClientRect=()=>{measures++;return {width:dom.root.querySelector('tbody').style.display==='none'?(heads[head.dataset.col]??50):content[head.dataset.col]};};
 watcher();
 return dom.root.querySelector('[data-table]');
}
const fitWidth=(table,key)=>Number(table.querySelector(`col[data-col="${key}"]`).getAttribute('width'));
const fitTotal=table=>fitDef.cols.reduce((n,key)=>n+fitWidth(table,key),0);
let fit=drawFit(1400);
assert.equal(fitWidth(fit,'a'),64,'a content width below the minimum rises to the minimum');
assert.equal(fitWidth(fit,'b'),320,'a content width above the cap is cut to the cap');
assert.equal(fitWidth(fit,'room'),1400-64-320,'the remaining-area column takes the rest');
assert.equal(fitTotal(fit),1400,'the content-fit total is the area');
assert.equal(measures,6,'the first fit measures content and heads');
dom.root.querySelector('.table-scroll').clientWidth=1000;pageSizing.layout();
assert.equal(measures,6,'an area change must not measure the content again');
assert.equal(fitWidth(fit,'a'),64);assert.equal(fitWidth(fit,'b'),320);
assert.equal(fitWidth(fit,'room'),1000-64-320,'a roomier area goes to the remaining-area column');
dom.root.querySelector('.table-scroll').clientWidth=300;pageSizing.layout();
assert.equal(measures,6,'a narrow area must not measure the content again');
assert.equal(fitTotal(fit),300,'a narrow area keeps the content-fit columns and scales them to the area');
for(const key of ['a','b'])assert.ok(fitWidth(fit,key)>=fitDef.columns[key].min,key);
values.set(T.storageKey(fitDef),JSON.stringify({b:200}));
fit=drawFit(1400);
assert.equal(fitWidth(fit,'b'),200,'a stored width wins over the measured content');
assert.equal(measures,6,'a redrawn configuration reuses its measurements');
values.delete(T.storageKey(fitDef));
fit=drawFit(1400,{});
assert.equal(fitWidth(fit,'a'),64,'a redrawn configuration retains its first measurement');
assert.equal(fitWidth(fit,'b'),320);
// Each row supplies a different sizing boundary, rather than another rendering snapshot.
const floors={...fitDef,columns:{a:{label:'a',min:60,width:300},b:{label:'b',min:60,width:70},room:{label:'r',min:60}},name:'floors'};
const shrunk=T.fitWidths(floors,210,{}, {a:300,b:70},{a:60,b:60,room:60});
assert.ok(shrunk.a<300&&shrunk.b>=60&&shrunk.b<70);assert.equal(sum(shrunk),210);
assert.deepEqual(T.fitWidths(floors,100,{}, {a:300,b:70},{a:60,b:60,room:60}),{a:60,b:60,room:60});
for(const head of [400,2000])assert.equal(T.fitWidths(floors,100,{}, {a:500},{a:head}).a,head);
assert.equal(T.fitWidths(floors,1400,{}, {a:500}).a,320);
assert.equal(T.fitWidths(floors,1400,{}, {a:80.2}).a,81);
assert.equal(T.fitWidths(floors,100,{a:70,b:75,room:90},{},{a:400}).a,70);
for(const [area,want] of [[100,90],[1400,1255]])assert.equal(T.fitWidths(floors,area,{a:70,b:75,room:90}).room,want);
assert.ok(T.fitWidths('accounts',100).usage>=430);
values.set(T.storageKey('board'),JSON.stringify({id:2000,goal:NaN,stage:'300',actions:1}));
assert.deepEqual(T.readWidths('board'),{id:2000});
const staticHTML=T.tableFrame('board','');
values.set(T.storageKey('board'),JSON.stringify({id:2200}));
assert.equal(T.tableFrame('board',''),staticHTML);
assert.doesNotMatch(staticHTML,/\s(?:width|aria-valuenow|aria-valuemax)=/);
function drawSizing(def,area,id='') {
 dom.root.innerHTML=T.tableFrame(def,id);
 dom.root.querySelector('.table-scroll').clientWidth=area;watcher();return dom.root.querySelector('table');
}
const actual=table=>Object.fromEntries([...table.querySelectorAll('col')].map(col=>[col.dataset.col,Number(col.getAttribute('width'))]));
const pointer=(type,table,key,clientX=0)=>dom.root.fire(type,{target:table.querySelector(`[data-size="${key}"]`),button:0,pointerId:7,clientX,preventDefault(){}});
const overflowDef={name:'overflow-board',key:'overflow-board',label:'Task',class:'task-table',cols:['id','task','goal','stage','actions'],room:'task',saved:['id','goal','stage','actions'],columns:{actions:{label:'동작',width:128,min:128}}};
values.set(T.storageKey(overflowDef),JSON.stringify({id:100,goal:300,stage:272,actions:128}));
let changing=drawSizing(overflowDef,1000);
assert.deepEqual(actual(changing),{id:100,task:200,goal:300,stage:272,actions:128});
const oldScroll=changing.closest('.table-scroll');oldScroll.scrollLeft=120;
dom.root.fire('scroll',{target:oldScroll});
pointer('pointerdown',changing,'stage');assert.equal(capture.pointer,7);
pointer('pointermove',changing,'stage',10);
const working=actual(changing);
changing=drawSizing(overflowDef,1000);
assert.equal(oldScroll.scrollLeft,0,'the removed CSS box no longer exposes its offset');
assert.deepEqual(actual(changing),working,'observer alone adopts the working widths');
assert.equal(changing.getAttribute('data-sizing'),'true');assert.equal(changing.closest('.table-scroll').scrollLeft,120);
assert.equal(pageSizing.active,true,'removing the old handle does not end capture');
pointer('pointermove',changing,'stage',20);assert.equal(actual(changing).stage,292);
pointer('pointerup',changing,'stage',20);assert.equal(capture.pointer,null);
assert.equal(changing.getAttribute('data-sizing'),undefined);
changing=drawSizing(overflowDef,1000);assert.deepEqual(actual(changing),{...working,stage:292});
assert.deepEqual(T.readWidths(overflowDef),{id:100,goal:300,stage:292,actions:128});
changing=drawSizing(overflowDef,1400);assert.deepEqual(actual(changing),{id:100,task:580,goal:300,stage:292,actions:128});
changing=drawSizing(overflowDef,700);assert.deepEqual(actual(changing),{id:100,task:200,goal:300,stage:292,actions:128});
// A second area never borrows a gesture's layout; both areas re-evaluate new user widths at commit.
const twoAreaDef={...T.tables.accounts,name:'two-areas',key:'two-areas'};
const drawAreas=()=>{
 dom.root.innerHTML=T.tableFrame(twoAreaDef,'small')+T.tableFrame(twoAreaDef,'large');
 for(const [i,box] of dom.root.querySelectorAll('.table-scroll').entries())box.clientWidth=i?1400:700;
 watcher();return [dom.root.querySelector('#small'),dom.root.querySelector('#large')];
};
let [small,large]=drawAreas();const smallFit=actual(small);
pointer('pointerdown',large,'account');pointer('pointermove',large,'account',100);
const largeWork=actual(large);[small,large]=drawAreas();assert.deepEqual(actual(small),smallFit);assert.deepEqual(actual(large),largeWork);
assert.equal(small.getAttribute('data-sizing'),undefined);pointer('pointerup',large,'account',100);
assert.equal(actual(small).account,largeWork.account);assert.ok(sum(actual(small))>700);
const overflowing=actual(small);
pointer('pointerdown',small,'account');pointer('pointermove',small,'account',10);
const afterGrowth=actual(small);assert.equal(afterGrowth.usage,overflowing.usage-10);
pointer('pointermove',small,'account',0);
assert.equal(actual(small).usage,afterGrowth.usage,'reversing an overflowing gesture consumes overflow before growing X');
assert.equal(sum(actual(small)),sum(overflowing)-10);
pointer('pointercancel',small,'account');assert.deepEqual(actual(small),overflowing);
[small,large]=drawAreas();assert.deepEqual(actual(large),largeWork);
const sequenceDef={...T.tables.accounts,name:'sequence',key:'sequence'};
let sequence=drawSizing(sequenceDef,1400);pointer('pointerdown',sequence,'usage');pointer('pointermove',sequence,'usage',100);pointer('pointerup',sequence,'usage',100);
sequence=drawSizing(sequenceDef,1400);pointer('pointerdown',sequence,'account');pointer('pointermove',sequence,'account',100);pointer('pointerup',sequence,'account',100);
assert.deepEqual(actual(sequence),{account:340,usage:746,detail:164,accountActions:150});
sequence=drawSizing(sequenceDef,1400);assert.deepEqual(actual(sequence),{account:340,usage:746,detail:164,accountActions:150});
const roleDef={...T.tables.roles,name:'role-widths',key:'role-widths'};
let role=drawSizing(roleDef,1800),provider=actual(role).provider;
pointer('pointerdown',role,'provider');pointer('pointermove',role,'provider',50);pointer('pointerup',role,'provider',50);
role=drawSizing(roleDef,1800);assert.equal(actual(role).provider,provider+50);assert.equal('provider' in JSON.parse(values.get(T.storageKey(roleDef))),false);
const doneDef={...T.tables.done,name:'done-boundary',key:'done-boundary'};
let historyTable=drawSizing(doneDef,1600),historyBefore=actual(historyTable);
resizeRight(historyTable,'goal');assert.equal(actual(historyTable).id,historyBefore.id);assert.equal(actual(historyTable).task,historyBefore.task-10);
const hugeDef={...sizingBoard,name:'huge',key:'huge'};
let huge=drawSizing(hugeDef,1400);
pointer('pointerdown',huge,'id');pointer('pointermove',huge,'id',2200);pointer('pointerup',huge,'id',2200);
assert.ok(T.readWidths(hugeDef).id>2000);huge=drawSizing(hugeDef,1400);assert.equal(actual(huge).id,T.readWidths(hugeDef).id);
const hugeStart=actual(huge),hugeSaved=values.get(T.storageKey(hugeDef));
pointer('pointerdown',huge,'id');pointer('pointermove',huge,'id',-10);assert.equal(actual(huge).task,hugeStart.task);assert.equal(sum(actual(huge)),sum(hugeStart)-10);
pointer('pointercancel',huge,'id');assert.deepEqual(actual(huge),hugeStart);assert.equal(values.get(T.storageKey(hugeDef)),hugeSaved);
const endDef={...T.tables.accounts,name:'end-range',key:'end-range'};
let endTable=drawSizing(endDef,1400);const endHandle=endTable.querySelector('[data-size="account"]');
const endKey=key=>{dom.root.fire('keydown',{target:endHandle,key,preventDefault(){}});dom.root.fire('keyup',{target:endHandle,key,preventDefault(){}});};
assert.equal(Number(endHandle.getAttribute('aria-valuemax')),556);
endKey('End');assert.deepEqual(actual(endTable),{account:556,usage:430,detail:264,accountActions:150});
endKey('ArrowRight');assert.equal(sum(actual(endTable)),1410);assert.equal(actual(endTable).usage,430);assert.equal(endHandle.getAttribute('aria-valuemax'),'566');
endKey('ArrowLeft');assert.equal(sum(actual(endTable)),1400);assert.equal(actual(endTable).usage,430);
endKey('ArrowLeft');assert.equal(sum(actual(endTable)),1400);assert.equal(actual(endTable).usage,440);
huge=drawSizing(hugeDef,1400);
const idHandle=huge.querySelector('[data-size="id"]');dom.root.fire('keydown',{target:idHandle,key:'Home',preventDefault(){}});assert.equal(actual(huge).id,64);
dom.root.fire('keydown',{target:idHandle,key:'ArrowLeft',preventDefault(){}});assert.equal(actual(huge).id,64);
dom.root.fire('keydown',{target:idHandle,key:'Escape',preventDefault(){}});assert.deepEqual(actual(huge),hugeStart);
// Identity, not document position or headings, determines the next scroll owner.
function drawScroll(ids) {
 dom.root.innerHTML=ids.map(id=>T.tableFrame(mdFirst,id)).join('');for(const box of dom.root.querySelectorAll('.table-scroll'))box.clientWidth=100;
 watcher();return dom.root.querySelectorAll('.table-scroll');
}
let scrollBoxes=drawScroll(['a-table','b-table']);scrollBoxes[0].scrollLeft=120;scrollBoxes[1].scrollLeft=0;
for(const box of scrollBoxes)dom.root.fire('scroll',{target:box});
const oldMarkdown=scrollBoxes;
scrollBoxes=drawScroll(['c-table-0','a-table','b-table']);assert.deepEqual(oldMarkdown.map(box=>box.scrollLeft),[0,0]);assert.deepEqual(scrollBoxes.map(box=>box.scrollLeft),[0,120,0]);
scrollBoxes=drawScroll(['','']);scrollBoxes[0].scrollLeft=120;dom.root.fire('scroll',{target:scrollBoxes[0]});
scrollBoxes=drawScroll(['','']);assert.deepEqual(scrollBoxes.map(box=>box.scrollLeft),[0,0]);
// The board views share the authoritative storage read, not a cached fitted layout.
values.set(T.storageKey('board'),JSON.stringify({id:100,goal:240,stage:240,actions:128}));
let shared=drawSizing(sizingBoard,1400);resizeRight(shared,'id');
shared=drawSizing('goals',1400);resizeRight(shared,'id');const sharedID=actual(shared).id;
shared=drawSizing(sizingBoard,1400);assert.equal(actual(shared).id,sharedID);
console.log('PASS sizing inputs: head floors, proportional spare, user widths, redraw during capture, all-column commits, area isolation, shared storage and identity scroll transfer');
const measuredHead=drawFit(100,{a:500,b:70},{a:2000,b:60,room:60},{...fitDef,name:'measured-head'});
assert.equal(fitWidth(measuredHead,'a'),2000,'DOM header measurement has no ceiling');
assert.ok(fitWidth(measuredHead,'b')>=64);assert.equal(fitWidth(measuredHead,'room'),100);
function drawAccounts() {
 draw(T.tableFrame('accounts','', '<tr><td data-col="account">Account</td><td data-col="usage">0%</td><td data-col="detail">Ready</td><td data-col="accountActions">Edit</td></tr>'));
 return new WeakRef(dom.root.querySelector('table'));
}
const discarded=Array.from({length:5},()=>drawAccounts()),currentAccount=drawAccounts();
const resizeObserver=globalThis.ResizeObserver.all.at(-1);
assert.deepEqual(resizeObserver.nodes,[dom.root.querySelector('.table-scroll')],'discarded scroll areas are still observed');
// Collect in a later job so WeakRef's same-job protection has expired.
setFlagsFromString('--expose_gc');
const collect=runInNewContext('gc');
for(let n=0;n<3;n++){await new Promise(resolve=>setImmediate(resolve));collect();}
assert.ok(discarded.every(ref=>ref.deref()===undefined),'discarded account tables are still strongly retained');
assert.ok(currentAccount.deref(),'the connected account table disappeared');
dom.root.innerHTML='';watcher();
assert.deepEqual(resizeObserver.nodes,[],'the last removed scroll area is still observed');
console.log('PASS dynamic configurations: simultaneous a/b and a/c keep their definitions, pairs, sort and page widths; Markdown headings distinguish repeated indices');
console.log('PASS table lifetime: replaced account subtrees are collectible and only connected scroll areas remain observed');
console.log('PASS table frame boundaries: rightward room absorption, overflow past X floor, minimum A, uncapped stored widths, pointer/Esc cancellation, Home/End and ARIA');
console.log('PASS nextOrder: default → first direction → opposite → default for every column, done attempt/completed start descending, another column restarts at its first direction, and the default state marks the default column');
console.log('PASS DOM order: numeric and text data-sort-value, drawn order for equal values, a colspan row keeps its place, the remembered order returns on a redraw, a cell-only change waits for applyOrder, resetOrders shows the drawn order, redraw restores aria-sort/chevron, and invalid or detached inputs do nothing');
console.log('PASS page memory and handle click: page widths survive a redraw without localStorage, and a click after a handle pointerup does not sort');
