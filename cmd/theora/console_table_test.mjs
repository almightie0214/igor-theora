// Behavior of the shipped sizing controller; no browser/layout sweep.
import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
const source=await readFile(new URL('./console/table.js',import.meta.url),'utf8');
const T=await import('data:text/javascript;base64,'+Buffer.from(source).toString('base64'));
const values=new Map(),listeners=new Map(),tables=new Map();
globalThis.localStorage={getItem:key=>values.get(key)??null,setItem:(key,value)=>values.set(key,value)};
// One fake table per screen: every column of its colgroup plus the handles it really draws.
const handleScreens={board:['id','goal','stage','status'],accounts:['account','usage','detail']};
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
// Accounts is a separate screen: own key, own remaining-area column and three boundary handles.
const accountCols=accounts.cols,boardSaved=values.get(T.storageKey('board'));
const accountWidth=key=>accountCols.get(key).width,screenTotal=keys=>keys.reduce((n,key)=>n+accountWidth(key),0);
const storedAccounts=()=>JSON.parse(values.get(T.storageKey('accounts'))??'{}');
function accountEvent(type,size,extra={}) {const e={target:accounts.handles.get(size),button:0,pointerId:2,clientX:0,preventDefault(){},stopImmediatePropagation(){},...extra};for(const fn of listeners.get(type)??[])fn(e);}
accountEvent('keydown','account',{key:'ArrowRight'});
// The usage column absorbs the key gesture so the accounts table keeps one total width.
assert.equal(accountWidth('account'),T.columns.account.width+10);
assert.equal(accountWidth('usage'),T.fitWidths('accounts',1400,{}).usage-10);
accountEvent('keyup','account',{key:'ArrowRight'});
assert.equal(T.readWidths('accounts').account,T.columns.account.width+10);
assert.equal(values.get(T.storageKey('board')),boardSaved);
assert.equal(T.storageKey('accounts'),'theora.table.accounts');assert.notEqual(T.storageKey('accounts'),T.storageKey('board'));
// 사용량|상세: only the two columns beside that boundary trade width; the total stays.
const beforeUsage=accountWidth('usage'),beforeDetail=accountWidth('detail'),beforeAccount=accountWidth('account'),beforeActions=accountWidth('accountActions');
accountEvent('keydown','usage',{key:'ArrowRight'});
assert.equal(accountWidth('usage'),beforeUsage+10);assert.equal(accountWidth('detail'),beforeDetail-10);
assert.equal(accountWidth('account'),beforeAccount);assert.equal(accountWidth('accountActions'),beforeActions);
assert.equal(screenTotal(T.screens.accounts),1400);
accountEvent('keyup','usage',{key:'ArrowRight'});
assert.equal(T.readWidths('accounts').detail,beforeDetail-10);
assert.equal('usage' in storedAccounts(),false,'the remaining-area column must not be stored');
// 상세|동작: the detail handle moves its own boundary and leaves usage alone.
const detailBefore=accountWidth('detail'),usageBefore=accountWidth('usage'),accountBefore=accountWidth('account');
accountEvent('keydown','detail',{key:'ArrowLeft'});
assert.equal(accountWidth('detail'),detailBefore-10);assert.equal(accountWidth('accountActions'),beforeActions+10);
assert.equal(accountWidth('usage'),usageBefore);assert.equal(accountWidth('account'),accountBefore);
assert.equal(screenTotal(T.screens.accounts),1400);
accountEvent('keyup','detail',{key:'ArrowLeft'});
assert.equal(T.readWidths('accounts').detail,detailBefore-10);
assert.equal(T.readWidths('accounts').accountActions,beforeActions+10);
// A boundary stops when its pair reaches the minimum width.
accountEvent('keydown','detail',{key:'ArrowRight'});accountEvent('keyup','detail',{key:'ArrowRight'});
assert.equal(accountWidth('accountActions'),T.columns.accountActions.min);
const floorDetail=accountWidth('detail'),floorUsage=accountWidth('usage');
accountEvent('keydown','detail',{key:'ArrowRight'});
assert.equal(accountWidth('detail'),floorDetail,'the detail boundary moved past the actions minimum');
assert.equal(accountWidth('accountActions'),T.columns.accountActions.min);
accountEvent('keyup','detail',{key:'ArrowRight'});
accountEvent('keydown','usage',{key:'End'});
assert.equal(accountWidth('detail'),T.columns.detail.min);
assert.equal(accountWidth('usage'),floorUsage+floorDetail-T.columns.detail.min);
accountEvent('keyup','usage',{key:'End'});
values.set(T.storageKey('accounts'),JSON.stringify({account:300,usage:900,accountActions:200,detail:1}));
assert.deepEqual(T.readWidths('accounts'),{account:300,accountActions:200});
values.set(T.storageKey('accounts'),JSON.stringify({account:300,accountActions:100}));
assert.deepEqual(T.readWidths('accounts'),{account:300});
values.set(T.storageKey('accounts'),'{bad');assert.deepEqual(T.readWidths('accounts'),{});
// A wide area leaves usage above the stored maximum; the same boundary handles still work.
values.delete(T.storageKey('accounts'));accountsArea.clientWidth=2600;sizing.layout();
assert.equal(screenTotal(T.screens.accounts),2600);assert.ok(accountWidth('usage')>1600);
const wideUsage=accountWidth('usage'),wideDetail=accountWidth('detail');
accountEvent('keydown','usage',{key:'ArrowRight'});
assert.equal(accountWidth('usage'),wideUsage+10);assert.equal(accountWidth('detail'),wideDetail-10);
assert.equal(screenTotal(T.screens.accounts),2600);
accountEvent('keyup','usage',{key:'ArrowRight'});
const homeUsage=accountWidth('usage'),homeDetail=accountWidth('detail');
accountEvent('keydown','usage',{key:'Home'});
assert.equal(accountWidth('detail'),1600,'Home did not stop at the stored maximum of the pair column');
assert.equal(accountWidth('usage'),homeUsage+homeDetail-1600);
accountEvent('keyup','usage',{key:'Home'});
assert.equal(T.readWidths('accounts').detail,1600);
const endUsage=accountWidth('usage'),endDetail=accountWidth('detail');
accountEvent('keydown','usage',{key:'End'});
assert.equal(accountWidth('detail'),T.columns.detail.min);
assert.equal(accountWidth('usage'),endUsage+endDetail-T.columns.detail.min);
assert.ok(accountWidth('usage')>1600,'End was clamped to the stored maximum instead of the computed one');
const usageHandle=accounts.handles.get('usage');
assert.equal(usageHandle.attrs['aria-valuenow'],usageHandle.attrs['aria-valuemax']);
accountEvent('keyup','usage',{key:'End'});
assert.equal(T.readWidths('accounts').detail,T.columns.detail.min);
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
