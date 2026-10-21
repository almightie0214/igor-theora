// Behavior of the shipped table frame (boundaries, three-state order, DOM order, page memory).
// No browser/layout sweep: widths are the controller's numbers, not measured pixels.
import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
import {setFlagsFromString} from 'node:v8';
import {runInNewContext} from 'node:vm';
const source=await readFile(new URL('./console/table.js',import.meta.url),'utf8');
const T=await import('data:text/javascript;base64,'+Buffer.from(source).toString('base64'));
const dom=await import('./restart_dom.mjs');
// Browser primitives the DOM fixture does not carry yet; keep them in this fixture.
const proto=Object.getPrototypeOf(dom.document.createElement('div'));
// col is a void element in HTML; otherwise the fixture nests a second table inside the first.
const html=Object.getOwnPropertyDescriptor(proto,'innerHTML');
Object.defineProperty(proto,'innerHTML',{get:html.get,set(value){html.set.call(this,value.replace(/<col\b[^>]*>/g,tag=>tag.replace(/\/?>$/,'/>')));}});
Object.defineProperties(proto,{
 closest:{value:function closest(selector){for(let node=this;node;node=node.parent)if(node.matches?.(selector))return node;return null;}},
 setPointerCapture:{value(){this.capture=1;}},
 hasPointerCapture:{value(){return false;}},
 releasePointerCapture:{value(){}}
});
// Native ResizeObserver drops its reference to an element on unobserve.
globalThis.ResizeObserver.prototype.unobserve=function(node){this.nodes=this.nodes.filter(n=>n!==node);};
const values=new Map(),listeners=new Map(),tables=new Map();
globalThis.localStorage={getItem:key=>values.get(key)??null,setItem:(key,value)=>values.set(key,value)};
// One fake table per screen: every column of its colgroup plus a handle on each of its boundaries.
function screenTables(name,area) {
 const def=T.tables[name],cols=new Map(),handles=new Map();
 for(const key of def.cols)cols.set(key,{width:T.columns[key].width??0,setAttribute(_,value){this.width=Number(value);}});
 const table={dataset:{table:name},closest:selector=>selector==='[data-table]'?table:area,setAttribute(){},removeAttribute(){},querySelector(selector){
  const key=/="([^"]+)"/.exec(selector)?.[1];return selector.startsWith('col')?cols.get(key):handles.get(key)??null;
 }};
 for(const key of def.cols.slice(0,-1))handles.set(key,{dataset:{size:key},attrs:{},closest(selector){
  if(selector==='.column-size')return this;
  if(selector==='th')return {getBoundingClientRect:()=>({width:cols.get(key).width})};
  return table;
 },setAttribute(k,v){this.attrs[k]=v;},focus(){},setPointerCapture(){},hasPointerCapture(){return false;}});
 tables.set(name,{table,def,cols,handles,area});return tables.get(name);
}
const boardArea={clientWidth:1400},accountsArea={clientWidth:1400};
const board=screenTables('board',boardArea),accounts=screenTables('accounts',accountsArea);
const root={defaultView:{ResizeObserver:class{observe(){}},MutationObserver:null},querySelector:()=>null,querySelectorAll:()=>[board.table,accounts.table],
 addEventListener(type,fn){if(!listeners.has(type))listeners.set(type,[]);listeners.get(type).push(fn);}};
let finished=0;
const sizing=T.bindSizing(root,()=>finished++);sizing.layout();
const pairOf=(screen,key)=>{const cols=T.tables[screen].cols;return cols[cols.indexOf(key)+1];};
const width=(screen,key)=>tables.get(screen).cols.get(key).width;
const widths=(screen)=>Object.fromEntries(T.tables[screen].cols.map(key=>[key,width(screen,key)]));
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
// Default action widths are their minima. First give each action column 10px to trade back.
press('board','stage','ArrowLeft');press('accounts','detail','ArrowLeft');
// Every boundary hands its growth to the column on its right and keeps the table total.
for(const [screen,boundaries] of [['board',['id','task','goal','stage']],['accounts',['account','usage','detail']]]) {
 const {def}=tables.get(screen);
 for(const key of boundaries) {
  const pair=pairOf(screen,key),before=widths(screen),storedBefore=T.readWidths(screen),sum=total(screen),ends=finished;
  for(const move of ['key','pointer']) {
   if(move==='key')press(screen,key,'ArrowRight');else drag(screen,key,10);
   assert.equal(width(screen,key),before[key]+10,`${screen} ${key} did not grow towards the pointer`);
   assert.equal(width(screen,pair),before[pair]-10,`${screen} ${pair} did not give up the growth`);
   for(const name of def.cols)if(![key,pair].includes(name))assert.equal(width(screen,name),before[name],`${screen} ${name} moved`);
   assert.equal(total(screen),sum,`${screen} table total changed`);
   const stored=T.readWidths(screen);
   for(const name of def.saved)assert.equal(stored[name]??storedBefore[name],name===key?before[key]+10:name===pair?before[pair]-10:storedBefore[name],`${screen} ${name} was not stored`);
   if(move==='key')press(screen,key,'ArrowLeft');else drag(screen,key,-10);
   assert.equal(width(screen,key),before[key],`${screen} ${key} did not move back`);
   assert.equal(width(screen,pair),before[pair]);
   assert.deepEqual(widths(screen),before,'moving back changed another column or the total');
  }
  assert.equal(finished,ends+4,'each confirmed key or pointer gesture must notify the controller once');
 }
 assert.equal(def.room in T.readWidths(screen),false,`${screen} stored its remaining-area column`);
}
// The remaining-area column is never stored; board and goals share one key.
assert.equal('task' in JSON.parse(values.get(T.storageKey('board'))??'{}'),false,'the remaining-area column must not be stored');
assert.equal(T.storageKey('board'),'theora.table.board');assert.equal(T.storageKey('board'),T.storageKey('goals'));
assert.notEqual(T.storageKey('board'),T.storageKey('done'));assert.equal(T.storageKey('accounts'),'theora.table.accounts');
// A boundary stops when its pair column reaches the minimum width, and the next press stays there.
const accountPair=pairOf('accounts','detail');
for(let n=0;n<200;n++)press('accounts','detail','ArrowRight');
assert.equal(width('accounts',accountPair),T.columns[accountPair].min);
const floorDetail=width('accounts','detail');
press('accounts','detail','ArrowRight');
assert.equal(width('accounts','detail'),floorDetail,'the boundary moved past the pair minimum');
assert.equal(width('accounts',accountPair),T.columns[accountPair].min);
press('accounts','detail','ArrowLeft');
assert.equal(width('accounts','detail'),floorDetail-10,'the boundary did not come back');
assert.equal(width('accounts',accountPair),T.columns[accountPair].min+10);
// A narrow area keeps every minimum and never overwrites the stored widths.
const storedBeforeNarrow=T.readWidths('accounts');
accountsArea.clientWidth=300;sizing.layout();
for(const key of T.tables.accounts.cols)assert.ok(width('accounts',key)>=T.columns[key].min,key);
assert.deepEqual(T.readWidths('accounts'),storedBeforeNarrow,'a narrow area overwrote the stored widths');
accountsArea.clientWidth=1400;sizing.layout();
assert.deepEqual(T.readWidths('accounts'),storedBeforeNarrow);
// Cancellation restores the entire gesture-start layout, including a scaled layout.
for(const narrow of [false,true]) {
 boardArea.clientWidth=narrow?700:1400;sizing.layout();
 const before=widths('board'),saved=values.get(T.storageKey('board'));
 fire('pointerdown','board','goal');fire('pointermove','board','goal',{clientX:50});
 assert.notEqual(width('board','goal'),before.goal);
 assert.equal(total('board'),Object.values(before).reduce((n,v)=>n+v,0));
 fire('pointercancel','board','goal');
 assert.deepEqual(widths('board'),before);assert.equal(values.get(T.storageKey('board')),saved);
 fire('keydown','board','goal',{key:'ArrowLeft',shiftKey:true});
 assert.equal(width('board','goal'),Math.max(T.columns.goal.min,before.goal-50));
 fire('keydown','board','goal',{key:'Escape'});
 assert.deepEqual(widths('board'),before);assert.equal(values.get(T.storageKey('board')),saved);assert.equal(sizing.active,false);
}
boardArea.clientWidth=1400;sizing.layout();
// Accounts writes leave board preferences alone; Home/End obey both stored caps and pair minima.
const boardSaved=values.get(T.storageKey('board'));
values.delete(T.storageKey('accounts'));accountsArea.clientWidth=2600;sizing.layout();
assert.equal(total('accounts'),2600);assert.ok(width('accounts','usage')>1600);
const wideBefore=widths('accounts');
fire('keydown','accounts','usage',{key:'ArrowRight'});
assert.equal(width('accounts','usage'),wideBefore.usage+10);assert.equal(width('accounts','detail'),wideBefore.detail-10);
assert.equal(total('accounts'),2600);fire('keyup','accounts','usage',{key:'ArrowRight'});
const homeSpan=width('accounts','usage')+width('accounts','detail');
fire('keydown','accounts','usage',{key:'Home'});
assert.equal(width('accounts','detail'),1600);assert.equal(width('accounts','usage'),homeSpan-1600);
fire('keyup','accounts','usage',{key:'Home'});assert.equal(T.readWidths('accounts').detail,1600);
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
// Fit fixed columns proportionally, without modifying the stored preferences.
const sum=values=>Object.values(values).reduce((n,v)=>n+v,0);
const wide=T.fitWidths('accounts',1168,{}),roomy=T.fitWidths('accounts',1168,{account:1000}),narrow=T.fitWidths('accounts',600,{account:1000});
values.set(T.storageKey('accounts'),JSON.stringify({account:1000,detail:300}));
assert.equal(sum(wide),1168);assert.equal(wide.usage,1168-wide.account-wide.detail-wide.accountActions);assert.ok(wide.usage>T.columns.usage.min);
assert.equal(sum(roomy),1168);assert.equal(roomy.usage,1168-roomy.account-roomy.detail-roomy.accountActions);
assert.ok(roomy.usage>=T.columns.usage.min);assert.ok(roomy.account<1000);assert.ok(roomy.detail>=T.columns.detail.min);
for(const key of T.tables.accounts.cols)assert.ok(narrow[key]>=T.columns[key].min,key);
assert.deepEqual(T.readWidths('accounts'),{account:1000,detail:300});assert.deepEqual(T.fitWidths('accounts',1168,{account:1000}),roomy);
// Invalid stored values, unknown columns and unusable storage fall back to the defaults.
values.set(T.storageKey('board'),'{bad');assert.deepEqual(T.readWidths('board'),{});
values.set(T.storageKey('board'),JSON.stringify({goal:1,id:Infinity,task:1000,status:300}));
assert.deepEqual(T.readWidths('board'),{status:300});
assert.deepEqual(T.readWidths('board',{getItem(){throw new Error('blocked');}}),{});
values.delete(T.storageKey('board'));
// Three-state head order: the default state, the column's first direction, the opposite, then back.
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
// A press on another column starts that column's first direction.
assert.deepEqual(T.nextOrder({sort:'goal',dir:'desc'},'task','board'),{sort:'task',dir:'asc'});
assert.deepEqual(T.nextOrder({sort:'completed',dir:'asc'},'goal','done'),{sort:'goal',dir:'asc'});
// The default state marks the default column; a chosen column owns the mark alone.
const headRoot=dom.document.createElement('div');
headRoot.innerHTML=T.tableHead('done',empty);
assert.equal(headRoot.querySelector('th[data-col="completed"]').getAttribute('aria-sort'),'descending');
assert.equal(headRoot.querySelector('th[data-col="goal"]').getAttribute('aria-sort'),'none');
headRoot.innerHTML=T.tableHead('done',{sort:'goal',dir:'asc'});
assert.equal(headRoot.querySelector('th[data-col="completed"]').getAttribute('aria-sort'),'none');
assert.equal(headRoot.querySelector('th[data-col="goal"]').getAttribute('aria-sort'),'ascending');
headRoot.innerHTML=T.tableHead('board',empty);
assert.equal(headRoot.querySelector('th[data-col="id"]').getAttribute('aria-sort'),'ascending');
assert.ok(headRoot.querySelector('th[data-col="id"] [data-sort]').querySelector('.chevron'),'the default column shows its direction chevron');
assert.equal(headRoot.querySelector('th[data-col="task"] [data-sort]').querySelector('.chevron'),null,'an unsorted column shows no chevron');
// The head text sits in one label span that clips inside the column, the chevron sits outside it,
// and the button names the whole text for a column too narrow to show it.
for(const column of ['id','task','goal']) {
 const button=headRoot.querySelector(`th[data-col="${column}"] [data-sort]`);
 assert.equal(button.querySelector('.column-label').textContent,T.columns[column].label,column+' head text is one label span');
 assert.equal(button.getAttribute('title'),T.columns[column].label,column+' head names its whole text');
}
assert.equal(headRoot.querySelector('th[data-col="id"] [data-sort]').children.map(node=>node.className).join(','),'column-label,chevron up','the chevron stays outside the label span');
assert.equal(headRoot.querySelector('th[data-col="stage"] .column-label').textContent,'진행','an unsorted head text also sits in the label span');
assert.equal(headRoot.querySelector('th[data-col="stage"]').getAttribute('aria-sort')??null,null);
// A handle sits on each boundary between neighbouring columns; the last column has none.
assert.doesNotMatch(T.tableCols('board'),/"}/,'rendered col width has a stray attribute after its value');
headRoot.innerHTML=T.tableCols('board')+T.tableHead('board',empty);
assert.deepEqual(headRoot.querySelectorAll('.column-size').map(n=>n.dataset.size),['id','task','goal','stage']);
assert.deepEqual(headRoot.querySelectorAll('col').map(n=>[n.dataset.col,n.getAttribute('width')??null]),
 [['id','80'],['task',null],['goal','240'],['stage','240'],['actions','128']]);
// DOM order: a table whose definition a screen builds for itself, with a group row inside it.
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
const pageSizing=T.bindSizing(dom.root,()=>{});
const watcher=()=>globalThis.MutationObserver.all.at(-1).check();
// The fixture has no layout, so the scroll area's width is set before the controller adopts a table.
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
// Without an explicit sort value, cell text is the value instead (IDs have the opposite order).
for(const cell of sample().querySelectorAll('td[data-col="task"]'))cell.removeAttribute('data-sort-value');
click(sample(),'completed');click(sample(),'task');
assert.deepEqual(order(),['r1','r2','fixed','r3','r4'],'textContent is the value when data-sort-value is absent');
// A remembered order comes back on a redrawn table of the same name.
click(sample(),'attempt');
// Equal values keep the drawn order, in both directions.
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
// drawHead rewrites the head text through the same label span, with the chevron outside it.
assert.equal(sample().querySelector('[data-sort="attempt"] .column-label').textContent,T.columns.attempt.label,'a rewritten head keeps its label span');
assert.deepEqual(sample().querySelector('[data-sort="attempt"]').children.map(node=>node.className),['column-label','chevron up'],'a rewritten head keeps the chevron outside its label span');
// A cell-only change does nothing by itself; the updating side asks for the order again.
sample().querySelector('[data-row="r4"] td[data-col="attempt"]').setAttribute('data-sort-value','5');
watcher();
assert.deepEqual(order(),['r3','r4','fixed','r2','r1'],'a cell-only change reordered the rows on its own');
T.applyOrder(sample());
assert.deepEqual(order(),['r4','r3','fixed','r2','r1'],'applyOrder did not use the changed values');
// Invalid inputs, unregistered tables, and detached copies must not be ordered or marked.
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
// A reset shows the drawn order again and the default head mark.
T.resetOrders();
assert.deepEqual(order(),['r3','r4','fixed','r1','r2'],'a reset must show the order the table was drawn in');
assert.equal(mark('attempt'),'none');assert.equal(mark('task'),'ascending');
// A page-memory table keeps its widths across a redraw and never writes localStorage.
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
// A click right after a handle pointerup is consumed instead of sorting the table.
const pointerHandle=sample().querySelector('[data-size="attempt"]');
pointerHandle.closest('th').getBoundingClientRect=()=>({width:kept});
let consumed=false;
dom.root.fire('pointerdown',{target:pointerHandle,button:0,pointerId:1,clientX:0,preventDefault(){}});
dom.root.fire('pointerup',{target:pointerHandle,pointerId:1,clientX:0,preventDefault(){}});
dom.root.fire('click',{target:sample().querySelector('[data-sort="attempt"]'),preventDefault(){consumed=true;},stopPropagation(){},stopImmediatePropagation(){}});
assert.equal(consumed,true,'the click after a handle pointerup was not consumed');
assert.deepEqual(order(),['r1','r2','fixed','r3','r4'],'a handle drag changed the row order');
assert.equal(mark('attempt'),'none');
// Simultaneous dynamic configurations keep their own labels, boundary pair, order and page widths.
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
// Markdown column indices repeat: headings (including delimiter characters) distinguish configurations.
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
// Content fit: a fixed column without a stored width starts at its measured content, kept
// between its minimum and 320, while the remaining-area column takes the rest. An area change
// reuses those numbers instead of measuring again, a redraw measures its new DOM, a stored
// width wins over the content, and an unmeasurable head falls back to the definition's width.
const fitDef={name:'fit',key:'fit',label:'fit',class:'task-table',dom:true,cols:['a','b','room'],room:'room',saved:['a','b'],sorts:{a:'asc',b:'asc'},defaultSort:'a',
 columns:{a:{label:'a',min:64,width:120},b:{label:'b',min:64,width:120},room:{label:'방',min:100,width:100}}};
const fitRow='<tr><td data-col="a">1</td><td data-col="b">2</td><td data-col="room">3</td></tr>';
let measures=0;
function drawFit(area,content={a:20,b:1000,room:50}) {
 dom.root.innerHTML=T.tableFrame(fitDef,'',fitRow);
 dom.root.querySelector('.table-scroll').clientWidth=area;
 for(const head of dom.root.querySelector('thead').querySelectorAll('th[data-col]'))head.getBoundingClientRect=()=>{measures++;return {width:content[head.dataset.col]};};
 watcher();
 return dom.root.querySelector('[data-table="fit"]');
}
const fitWidth=(table,key)=>Number(table.querySelector(`col[data-col="${key}"]`).getAttribute('width'));
const fitTotal=table=>fitDef.cols.reduce((n,key)=>n+fitWidth(table,key),0);
let fit=drawFit(1400);
assert.equal(fitWidth(fit,'a'),64,'a content width below the minimum rises to the minimum');
assert.equal(fitWidth(fit,'b'),320,'a content width above the cap is cut to the cap');
assert.equal(fitWidth(fit,'room'),1400-64-320,'the remaining-area column takes the rest');
assert.equal(fitTotal(fit),1400,'the content-fit total is the area');
assert.equal(measures,3,'the first fit measures each head once');
dom.root.querySelector('.table-scroll').clientWidth=1000;pageSizing.layout();
assert.equal(measures,3,'an area change must not measure the content again');
assert.equal(fitWidth(fit,'a'),64);assert.equal(fitWidth(fit,'b'),320);
assert.equal(fitWidth(fit,'room'),1000-64-320,'a roomier area goes to the remaining-area column');
dom.root.querySelector('.table-scroll').clientWidth=300;pageSizing.layout();
assert.equal(measures,3,'a narrow area must not measure the content again');
assert.equal(fitTotal(fit),300,'a narrow area keeps the content-fit columns and scales them to the area');
for(const key of ['a','b'])assert.ok(fitWidth(fit,key)>=fitDef.columns[key].min,key);
values.set(T.storageKey(fitDef),JSON.stringify({b:200}));
fit=drawFit(1400);
assert.equal(fitWidth(fit,'b'),200,'a stored width wins over the measured content');
assert.equal(measures,6,'a redrawn table measures its new DOM again');
values.delete(T.storageKey(fitDef));
fit=drawFit(1400,{});
assert.equal(fitWidth(fit,'a'),120,'an unmeasurable column falls back to its definition width');
assert.equal(fitWidth(fit,'b'),120);
// Replacing an accounts view must release its table subtree, not just hide it from reset.
function drawAccounts() {
 draw(T.tableFrame('accounts','', '<tr><td data-col="account">Account</td><td data-col="usage">0%</td><td data-col="detail">Ready</td><td data-col="accountActions">Edit</td></tr>'));
 return new WeakRef(dom.root.querySelector('table'));
}
const discarded=Array.from({length:5},()=>drawAccounts()),currentAccount=drawAccounts();
const resizeObserver=globalThis.ResizeObserver.all.at(-1);
assert.deepEqual(resizeObserver.nodes,[dom.root.querySelector('.table-scroll')],'discarded scroll areas are still observed');
// Collect in later event-loop jobs so WeakRef's same-job protection has expired.
setFlagsFromString('--expose_gc');
const collect=runInNewContext('gc');
for(let n=0;n<3;n++){await new Promise(resolve=>setImmediate(resolve));collect();}
assert.ok(discarded.every(ref=>ref.deref()===undefined),'discarded account tables are still strongly retained');
assert.ok(currentAccount.deref(),'the connected account table disappeared');
dom.root.innerHTML='';watcher();
assert.deepEqual(resizeObserver.nodes,[],'the last removed scroll area is still observed');
console.log('PASS dynamic configurations: simultaneous a/b and a/c keep their definitions, pairs, sort and page widths; Markdown headings distinguish repeated indices');
console.log('PASS table lifetime: replaced account subtrees are collectible and only connected scroll areas remain observed');
console.log('PASS table frame boundaries: each board and account boundary trades width with the column on its right by key and pointer in both directions, other columns and the total stay, the remaining-area column is not stored, a pair at its minimum stops the boundary, and a narrow area keeps minimums without overwriting stored widths; pointer/Esc cancellation restores scaled widths, Home/End obey pair minima and saved caps');
console.log('PASS nextOrder: default → first direction → opposite → default for every column, done attempt/completed start descending, another column restarts at its first direction, and the default state marks the default column');
console.log('PASS DOM order: numeric and text data-sort-value, drawn order for equal values, a colspan row keeps its place, the remembered order returns on a redraw, a cell-only change waits for applyOrder, resetOrders shows the drawn order, redraw restores aria-sort/chevron, and invalid or detached inputs do nothing');
console.log('PASS page memory and handle click: page widths survive a redraw without localStorage, and a click after a handle pointerup does not sort');
