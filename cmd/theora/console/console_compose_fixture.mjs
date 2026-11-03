import {File} from 'node:buffer';
import {readFile} from 'node:fs/promises';
import * as F from './console_dom_fixture.mjs';
// The same isolated database survives a new shell boot, as IndexedDB does across reloads.
export async function composeStore() {
 globalThis.document=F.document;globalThis.designViews=F.V;globalThis.File=File;
 Object.defineProperty(globalThis,'location',{configurable:true,get:()=>F.location});
 globalThis.window={matchMedia:()=>({matches:false}),addEventListener(){}};globalThis.localStorage={getItem:()=>null,setItem(){}};
 globalThis.ResizeObserver=class{observe(){}disconnect(){}};globalThis.MutationObserver=class{observe(){}disconnect(){}};
 const records=new Map(),held=[],operations=[],stops=[];let holdWrites=false,failWrites=false;
 function holdOperation(match){
  let entered,complete;
  const reached=new Promise(resolve=>entered=resolve);
  stops.push({match,enter:operation=>{complete=operation.finish;entered(operation);}});
  return {entered:reached,finish:error=>{if(!complete)throw new Error('operation has not entered');complete(error);}};
 }
 const database={createObjectStore(){},transaction(_store,mode){
  const tx={objectStore(){return {get:key=>operation('get',key),put:(value,key)=>operation('put',key,value),delete:key=>operation('delete',key)};}};
  const operation=(kind,key,value)=>{
   const request={},entry={kind,key,value},finish=error=>{
    if(error||mode==='readwrite'&&failWrites){tx.error=error||new Error('compose disk full');entry.error=tx.error;tx.onerror?.();return;}
    if(kind==='get')request.result=records.get(key);if(kind==='put')records.set(key,value);if(kind==='delete')records.delete(key);entry.completed=true;tx.oncomplete?.();
   };
   operations.push(entry);
   setImmediate(()=>{
    const index=stops.findIndex(stop=>stop.match(entry));
    if(index>=0)stops.splice(index,1)[0].enter({...entry,finish});
    else if(holdWrites&&mode==='readwrite')held.push(finish);else finish();
   });return request;
  };return tx;
 }};
 globalThis.indexedDB={open(){const req={result:database};setImmediate(()=>req.onsuccess?.());return req;}};
 const source=(await readFile(new URL('./console/design.js',import.meta.url),'utf8')).replace("import * as V from '/static/views.js';",'const V=globalThis.designViews;');
 const D=await import('data:text/javascript;base64,'+Buffer.from(source).toString('base64'));
 return {D,records,held,operations,holdOperation,setHoldWrites:value=>{holdWrites=value;},setFailWrites:value=>{failWrites=value;}};
}
