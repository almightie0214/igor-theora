// Behavior of the shipped sizing controller; no browser/layout sweep.
import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
const source=await readFile(new URL('./console/table.js',import.meta.url),'utf8');
const T=await import('data:text/javascript;base64,'+Buffer.from(source).toString('base64'));
const values=new Map(),listeners=new Map(),cols=new Map(),handles=new Map();
globalThis.localStorage={getItem:key=>values.get(key)??null,setItem:(key,value)=>values.set(key,value)};
const area={clientWidth:1400};
const table={dataset:{table:'board'},closest:()=>area,setAttribute(){},removeAttribute(){},querySelector(selector){
 const key=/="([^"]+)"/.exec(selector)?.[1];return selector.startsWith('col')?cols.get(key):handles.get(key);
}};
for(const key of T.screens.board.filter(key=>key!=='task')) {
 const col={width:T.columns[key].width,setAttribute(_,value){this.width=Number(value);}};cols.set(key,col);
 if(key==='actions')continue;
 handles.set(key,{dataset:{size:key},attrs:{},closest(selector){
  if(selector==='.column-size')return this;
  if(selector==='th')return {getBoundingClientRect:()=>({width:col.width})};return table;
 },setAttribute(key,value){this.attrs[key]=value;},focus(){},setPointerCapture(){},hasPointerCapture(){return false;}});
}
const root={defaultView:{ResizeObserver:class {observe(){}}},querySelector:()=>({}),querySelectorAll:()=>[table],
 addEventListener(type,fn){if(!listeners.has(type))listeners.set(type,[]);listeners.get(type).push(fn);}};
let finished=0;
const sizing=T.bindSizing(root,()=>finished++);sizing.layout();
const handle=handles.get('goal');
function event(type,extra={}) {const e={target:handle,button:0,pointerId:1,clientX:0,preventDefault(){},stopImmediatePropagation(){},...extra};for(const fn of listeners.get(type)??[])fn(e);}
const initial=cols.get('goal').width;
event('keydown',{key:'ArrowRight'});event('keyup',{key:'ArrowRight'});
assert.equal(T.readWidths('board').goal,initial+10);assert.equal(sizing.active,false);
const keyboard=cols.get('goal').width;
event('pointerdown');event('pointermove',{clientX:10});event('pointerup');
assert.equal(T.readWidths('board').goal,keyboard+10);assert.equal(finished,2);
const saved=values.get(T.storageKey('board'));
event('pointerdown');event('pointermove',{clientX:100});event('pointercancel');
assert.equal(values.get(T.storageKey('board')),saved);assert.equal(cols.get('goal').width,keyboard+10);
event('keydown',{key:'ArrowLeft',shiftKey:true});event('keydown',{key:'Escape'});
assert.equal(values.get(T.storageKey('board')),saved);assert.equal(sizing.active,false);
area.clientWidth=300;sizing.layout();assert.equal(values.get(T.storageKey('board')),saved);
for(const [key,col] of cols)assert.ok(col.width>=T.columns[key].min);
area.clientWidth=1400;sizing.layout();assert.equal(cols.get('goal').width,keyboard+10);
values.set(T.storageKey('board'),'{bad');assert.deepEqual(T.readWidths('board'),{});
values.set(T.storageKey('board'),JSON.stringify({goal:1,id:Infinity,task:1000,status:300}));
assert.deepEqual(T.readWidths('board'),{status:300});
assert.equal(T.storageKey('board'),T.storageKey('goals'));assert.notEqual(T.storageKey('board'),T.storageKey('done'));
console.log('PASS table pointer/keyboard resize, cancel, minimum widths, saved preference retention and invalid storage; shipped table.js, no viewport sweep');
