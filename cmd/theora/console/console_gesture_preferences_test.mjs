import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';

const source=await readFile(new URL('./console/gestures.js',import.meta.url),'utf8');
const G=await import('data:text/javascript;base64,'+Buffer.from(source).toString('base64'));
const defaults={enabled:true,bindings:[{sequence:'L',action:'back'},{sequence:'R',action:'forward'},{sequence:'U',action:'top'},{sequence:'D',action:'bottom'}]};
const values=new Map();
const storage={getItem:key=>values.get(key)??null,setItem:(key,value)=>values.set(key,value)};
const open=(appWindow=false,access=()=>storage)=>G.createPreferences({appWindow,storage:access});
const browserKey='theora.gestures.browser',appKey='theora.gestures.app';
let preferences=open();
assert.deepEqual(preferences.read(),defaults);
assert.equal(preferences.readError,null);
assert.equal(values.size,0,'reading defaults must not write storage');
const detached=preferences.read();detached.enabled=false;detached.bindings[0].action='bottom';
assert.deepEqual(preferences.read(),defaults,'readers cannot change the authoritative snapshot');
console.log('PASS defaults: ON, four directions, no write on read, detached snapshots');

const edited={enabled:false,bindings:[{sequence:' ↓ d →r  ↑u ← l ',action:'top'},{sequence:'l',action:'back'},{sequence:'l r',action:'forward'}]};
const canonical={enabled:false,bindings:[{sequence:'DRUL',action:'top'},{sequence:'L',action:'back'},{sequence:'LR',action:'forward'}]};
preferences.apply(edited);
assert.deepEqual(preferences.read(),canonical,'arrows, lowercase, whitespace and repeated directions normalize; prefixes coexist');
edited.bindings[0].sequence='U';
assert.deepEqual(preferences.read(),canonical,'editing an applied input cannot bypass validation');
assert.equal(values.size,0,'memory application is separate from saving');
preferences.save();
assert.deepEqual(JSON.parse(values.get(browserKey)),canonical);
assert.deepEqual(open().read(),canonical,'a new instance reads OFF and edited mappings');
assert.deepEqual(open(true).read(),defaults,'browser changes do not seed app preferences');
const app=open(true);app.apply({enabled:true,bindings:[]});app.save();
assert.deepEqual(JSON.parse(values.get(appKey)),{enabled:true,bindings:[]});
assert.deepEqual(open(true).read(),{enabled:true,bindings:[]},'an intentionally empty mapping stays empty on reopen');
assert.deepEqual(open().read(),canonical,'saving app preferences cannot replace browser preferences');
console.log('PASS normalized mappings, exact prefix distinction, OFF reload, empty mappings and environment separation');

const expanded={enabled:true,bindings:['reload','new-chat','tasks','done','usage','settings'].map((action,i)=>({sequence:'LR'.repeat(i+1),action}))};
preferences.apply(expanded);preferences.save();
assert.deepEqual(open().read(),expanded,'all six additional actions persist and reopen without seeding new defaults');
assert.deepEqual(open(true).read(),{enabled:true,bindings:[]},'expanded actions do not replace an explicit empty environment');
console.log('PASS six additional action IDs persist and reopen with no implicit bindings');

const validBinding={sequence:'L',action:'back'};
for(const [name,input] of [
 ['enabled type',{enabled:'false',bindings:[]}],
 ['snapshot type',[]],
 ['bindings type',{enabled:false,bindings:{}}],
 ['binding type',{enabled:false,bindings:[null]}],
 ['sequence type',{enabled:false,bindings:[{sequence:1,action:'back'}]}],
 ['empty sequence',{enabled:false,bindings:[{sequence:'  ',action:'back'}]}],
 ['unknown direction',{enabled:false,bindings:[{sequence:'LX',action:'back'}]}],
 ['normalized duplicate',{enabled:false,bindings:[validBinding,{sequence:' ← l ',action:'top'}]}],
 ['unknown action',{enabled:false,bindings:[{sequence:'U',action:'run'}]}]
]) {
 const before=preferences.read(),saved=values.get(browserKey);
 assert.throws(()=>preferences.apply(input),TypeError,name);
 assert.deepEqual(preferences.read(),before,name+' must not apply partially');
 assert.equal(values.get(browserKey),saved,name+' must not change durable values');
}
console.log('PASS invalid snapshots, fields, directions, actions and normalized duplicates leave memory and storage unchanged');

for(const [name,saved] of [['broken JSON','{'],['invalid stored value',JSON.stringify({enabled:false,bindings:[{sequence:'U',action:'delete'}]})]]) {
 values.set(browserKey,saved);
 const broken=open();
 assert.ok(broken.readError instanceof Error,name+' is exposed to the settings caller');
 assert.deepEqual(broken.read(),defaults,name+' starts with safe defaults');
 assert.equal(values.get(browserKey),saved,name+' is not overwritten just by reading');
}
for(const [name,access] of [
 ['storage property',()=>{throw new Error('storage access denied');}],
 ['storage read',()=>({getItem(){throw new Error('read denied');},setItem:storage.setItem})]
]) {
 const broken=open(false,access);
 assert.ok(broken.readError instanceof Error,name);
 assert.deepEqual(broken.read(),defaults,name);
 broken.apply(canonical);
 assert.deepEqual(broken.read(),canonical,name+' still permits valid in-memory OFF');
}
console.log('PASS corrupt JSON, invalid saved data and inaccessible storage expose read errors without overwriting');

values.set(browserKey,JSON.stringify(defaults));
let denied=true;
const writeError=new Error('write denied');
const failing=open(false,()=>({getItem:storage.getItem,setItem(key,value){if(denied)throw writeError;storage.setItem(key,value);}}));
failing.apply(canonical);
assert.throws(()=>failing.save(),error=>error===writeError,'write failure is returned to the caller');
assert.deepEqual(failing.read(),canonical,'failed persistence keeps current OFF and mapping');
assert.deepEqual(open().read(),defaults,'a new instance still sees the last durable snapshot');
const latest={enabled:false,bindings:[]};failing.apply(latest);denied=false;failing.save();
assert.deepEqual(open().read(),latest,'retry saves the latest in-memory value, not a failed old snapshot');
let inaccessible=false;
const accessError=new Error('storage access denied on save');
const lost=open(false,()=>{if(inaccessible)throw accessError;return storage;});
lost.apply(canonical);inaccessible=true;
assert.throws(()=>lost.save(),error=>error===accessError);
assert.deepEqual(lost.read(),canonical);
assert.deepEqual(open().read(),latest);
console.log('PASS failed writes/access keep OFF in memory, distinguish durable values, and retry the latest snapshot');

const F=await import('./console_dom_fixture.mjs');
F.storage.set(browserKey,JSON.stringify(canonical));
F.storage.set(appKey,JSON.stringify({enabled:true,bindings:[]}));
const shellSnapshot=()=>JSON.parse(F.run('JSON.stringify(gesturePreferences.read())'));
F.boot('http://fixture.invalid/tasks');await F.flush();
assert.deepEqual(shellSnapshot(),canonical,'the actual browser shell uses its environment preferences');
F.run('gesturePreferences.apply({enabled:false,bindings:[]})');
await F.move('/done?project=B');
assert.deepEqual(shellSnapshot(),latest,'project/list navigation retains the unsaved in-memory value of the shared instance');
assert.deepEqual(JSON.parse(F.storage.get(browserKey)),canonical,'navigation does not silently persist the memory-only edit');
F.boot('http://fixture.invalid/tasks',F.html,false,null,{addEventListener(){},postMessage(){}});await F.flush();
assert.deepEqual(shellSnapshot(),{enabled:true,bindings:[]},'the actual app shell uses the separate app key');
console.log('PASS actual shell initialization and navigation share the environment preference owner');
console.log(`Environment: ${process.version} ${process.platform}/${process.arch}; shipped gestures.js and console shell, isolated DOM/API and Map storage; no operating state or real browser/device used`);
