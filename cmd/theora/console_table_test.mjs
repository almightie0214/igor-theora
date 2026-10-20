// Behavior of the shipped sizing controller; no browser/layout sweep.
import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
const source=await readFile(new URL('./console/table.js',import.meta.url),'utf8');
const T=await import('data:text/javascript;base64,'+Buffer.from(source).toString('base64'));
const values=new Map(),listeners=new Map(),tables=new Map();
globalThis.localStorage={getItem:key=>values.get(key)??null,setItem:(key,value)=>values.set(key,value)};
// One fake table per screen: every column of its colgroup plus the handles it really draws.
const handleScreens={board:['id','goal','stage','status'],accounts:['account','detail']};
function screenTables(screen,area) {
 const cols=new Map(),handles=new Map();
 for(const key of T.screens[screen])cols.set(key,{width:T.columns[key].width||0,setAttribute(_,value){this.width=Number(value);}});
 const table={dataset:{table:screen},closest:()=>area,setAttribute(){},removeAttribute(){},querySelector(selector){
  const key=/="([^"]+)"/.exec(selector)?.[1];return selector.startsWith('col')?cols.get(key):handles.get(key)??null;
 }};
 for(const key of handleScreens[screen])handles.set(key,{dataset:{size:key},attrs:{},closest(selector){
  if(selector==='.column-size')return this;
  if(selector==='th')return {getBoundingClientRect:()=>({width:cols.get(key).width})};return table;
 },setAttribute(name,value){this.attrs[name]=value;},focus(){},setPointerCapture(){},hasPointerCapture(){return false;}});
 tables.set(screen,{table,cols,handles});return tables.get(screen);
}
const boardArea={clientWidth:1400},accountsArea={clientWidth:1400};
const board=screenTables('board',boardArea),accounts=screenTables('accounts',accountsArea);
const root={defaultView:{ResizeObserver:class {observe(){}}},querySelector:()=>({}),querySelectorAll:()=>[board.table,accounts.table],
 addEventListener(type,fn){if(!listeners.has(type))listeners.set(type,[]);listeners.get(type).push(fn);}};
let finished=0;
const sizing=T.bindSizing(root,()=>finished++);sizing.layout();
const cols=board.cols,handle=board.handles.get('goal');
function event(type,extra={}) {const e={target:handle,button:0,pointerId:1,clientX:0,preventDefault(){},stopImmediatePropagation(){},...extra};for(const fn of listeners.get(type)??[])fn(e);}
const initial=cols.get('goal').width;
const roomWidth=()=>cols.get('task').width,totalWidth=()=>T.screens.board.reduce((n,key)=>n+cols.get(key).width,0);
const beforeRoom=roomWidth(),beforeTotal=totalWidth();
event('keydown',{key:'ArrowRight'});
// Mid-gesture the title column gives up the growth so the table still fits the area.
assert.equal(cols.get('goal').width,initial+10);assert.equal(roomWidth(),beforeRoom-10);assert.equal(totalWidth(),beforeTotal);
event('keyup',{key:'ArrowRight'});
assert.equal(T.readWidths('board').goal,initial+10);assert.equal(sizing.active,false);
const keyboard=cols.get('goal').width;
const afterShrink=roomWidth();
event('pointerdown');event('pointermove',{clientX:10});
assert.equal(cols.get('goal').width,keyboard+10);assert.equal(roomWidth(),afterShrink-10);assert.equal(totalWidth(),beforeTotal);
event('pointerup');
assert.equal(T.readWidths('board').goal,keyboard+10);assert.equal(finished,2);
const saved=values.get(T.storageKey('board'));
event('pointerdown');event('pointermove',{clientX:100});event('pointercancel');
assert.equal(values.get(T.storageKey('board')),saved);assert.equal(cols.get('goal').width,keyboard+10);
event('keydown',{key:'ArrowLeft',shiftKey:true});event('keydown',{key:'Escape'});
assert.equal(values.get(T.storageKey('board')),saved);assert.equal(sizing.active,false);
boardArea.clientWidth=300;sizing.layout();assert.equal(values.get(T.storageKey('board')),saved);
for(const [key,col] of cols)assert.ok(col.width>=T.columns[key].min);
boardArea.clientWidth=1400;sizing.layout();assert.equal(cols.get('goal').width,keyboard+10);
values.set(T.storageKey('board'),'{bad');assert.deepEqual(T.readWidths('board'),{});
values.set(T.storageKey('board'),JSON.stringify({goal:1,id:Infinity,task:1000,status:300}));
assert.deepEqual(T.readWidths('board'),{status:300});
assert.equal(T.storageKey('board'),T.storageKey('goals'));assert.notEqual(T.storageKey('board'),T.storageKey('done'));
// Accounts is a separate screen: own key, own remaining-area column and only two handles.
const accountCols=accounts.cols,accountHandle=accounts.handles.get('account'),boardSaved=values.get(T.storageKey('board'));
function accountEvent(type,extra={}) {const e={target:accountHandle,button:0,pointerId:2,clientX:0,preventDefault(){},stopImmediatePropagation(){},...extra};for(const fn of listeners.get(type)??[])fn(e);}
accountEvent('keydown',{key:'ArrowRight'});
// The usage column absorbs the key gesture so the accounts table keeps one total width.
assert.equal(accountCols.get('account').width,T.columns.account.width+10);
assert.equal(accountCols.get('usage').width,T.fitWidths('accounts',1400,{}).usage-10);
accountEvent('keyup',{key:'ArrowRight'});
assert.equal(T.readWidths('accounts').account,T.columns.account.width+10);
assert.equal(values.get(T.storageKey('board')),boardSaved);
assert.equal(T.storageKey('accounts'),'theora.table.accounts');assert.notEqual(T.storageKey('accounts'),T.storageKey('board'));
values.set(T.storageKey('accounts'),JSON.stringify({account:300,usage:900,accountActions:200,detail:1}));
assert.deepEqual(T.readWidths('accounts'),{account:300});
values.set(T.storageKey('accounts'),'{bad');assert.deepEqual(T.readWidths('accounts'),{});
// The area decides the usage width; a narrow area keeps minimums without overwriting the stored value.
const total=(widths,keys)=>keys.reduce((n,key)=>n+widths[key],0);
const wide=T.fitWidths('accounts',1168,{}),roomy=T.fitWidths('accounts',1168,{account:1000}),narrow=T.fitWidths('accounts',600,{account:1000});
values.set(T.storageKey('accounts'),JSON.stringify({account:1000,detail:300}));
assert.equal(total(wide,T.screens.accounts),1168);
assert.equal(wide.usage,1168-wide.account-wide.detail-wide.accountActions);
assert.ok(wide.usage>T.columns.usage.min);
assert.equal(total(roomy,T.screens.accounts),1168);
assert.equal(roomy.usage,1168-roomy.account-roomy.detail-roomy.accountActions);
assert.ok(roomy.usage>=T.columns.usage.min);assert.ok(roomy.account<1000);assert.ok(roomy.detail>=T.columns.detail.min);
for(const key of T.screens.accounts)assert.ok(narrow[key]>=T.columns[key].min,key);
assert.deepEqual(T.readWidths('accounts'),{account:1000,detail:300},'a narrow area overwrote the stored widths');
assert.deepEqual(T.fitWidths('accounts',1168,{account:1000}),roomy);
console.log('PASS table pointer/keyboard resize, cancel, minimum widths, saved preference retention and invalid storage; shipped table.js, no viewport sweep');
console.log('PASS accounts screen: own storage key, account-only keyboard save without touching board values, invalid storage defaults, usage takes the remaining area and a narrow area keeps minimums without overwriting the stored width');
