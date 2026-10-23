import assert from 'node:assert/strict';
import * as F from './console_dom_fixture.mjs';
const {boot,flush,$,document,projects,response}=F;
boot('http://fixture.invalid/projects');await flush();

// The debounce is product time, not a wall-clock wait in the runner.
let now=0;
const scheduled=new Map();
F.context.setTimeout=(fn,ms)=>{const id={};scheduled.set(id,{fn,at:now+ms});return id;};
F.context.clearTimeout=id=>scheduled.delete(id);
async function advance(ms){now+=ms;for(const [id,timer] of scheduled)if(timer.at<=now){scheduled.delete(id);timer.fn();}await flush();}
const action=name=>document.querySelector('[data-action="'+name+'"]');
const click=async name=>{const button=action(name);assert.ok(button,name+' exists');assert.equal(button.checkVisibility(),true,name+' is visible');button.click();await flush();};
const input=(id,value)=>{const node=$(id);node.value=value;node.dispatchEvent(new F.context.Event('input',{bubbles:true}));};
const list=(path,parent,names=[])=>({path,parent,folders:names.map(name=>({name,path:(path==='/'?'':path)+'/'+name}))});
const folderReads=[],inspects=[],creates=[],answers=new Map();
const baseFetch=F.context.fetch;
let creation=response({path:'/isolated/new'});
F.context.fetch=async(path,options={})=>{
 const url=new URL(path,'http://fixture.invalid');
 if(url.pathname==='/api/project/folders'){
  const value=url.searchParams.get('path');folderReads.push(value);
  assert.ok(answers.has(value),'prepared folder request '+value);
  return await answers.get(value);
 }
 if(url.pathname==='/api/project/inspect'){
  inspects.push(url.searchParams.get('path'));return response({state:'empty',actions:{}});
 }
 if(url.pathname==='/project/folder'){
  creates.push(JSON.parse(options.body));return await creation;
 }
 return baseFetch(path,options);
};
const show=(path,parent,names=[])=>answers.set(path,response(list(path,parent,names)));
const failure=message=>({ok:false,status:400,text:async()=>message,json:async()=>({error:message})});
const openRows=()=>document.querySelectorAll('#folder-list [data-action="folder-open"]');
const rowNames=()=>openRows().map(node=>node.textContent.trim());
const pathIs=value=>assert.equal($('folder-path').textContent,value);
const unchanged=()=>{assert.equal($('project-path').value,'');assert.equal($('project-name').value,'');};
function hold(path){let resolve;answers.set(path,new Promise(done=>resolve=done));return value=>resolve(value);}
async function escape(){
 const event=new F.context.Event('keydown',{cancelable:true});
 event.key='Escape';event.target=document.activeElement;
 F.dispatch('keydown',event);await flush();
}

show('/isolated','/', ['A','B']);show('/','',['isolated']);
await click('project-add');
await click('folder-browse');
assert.equal($('folder-dialog').open,true);assert.equal($('project-dialog').open,true);
assert.deepEqual(folderReads,['/isolated']);assert.equal(projects.find(p=>p.current).path,'/isolated/A');
pathIs('/isolated');assert.deepEqual(rowNames(),['A','B']);
await click('folder-cancel');unchanged();assert.equal($('folder-dialog'),null);
assert.equal(document.activeElement,action('folder-browse'));

input('project-path','/isolated/missing');
answers.set('/isolated/missing',{...failure('폴더가 없습니다'),status:404});
const start=folderReads.length;await click('folder-browse');
assert.deepEqual(folderReads.slice(start),['/isolated/missing','/isolated']);
pathIs('/isolated');assert.deepEqual(rowNames(),['A','B']);
await escape();assert.equal($('project-path').value,'/isolated/missing');
assert.equal($('folder-dialog'),null);assert.equal($('project-dialog').open,true);
assert.equal(document.activeElement,action('folder-browse'));

input('project-path','');await advance(300);inspects.length=0;
await click('folder-browse');
show('/isolated/A','/isolated',['child']);show('/isolated/B','/isolated',['other']);
openRows()[0].click();await flush();
assert.equal(folderReads.at(-1),'/isolated/A');pathIs('/isolated/A');assert.deepEqual(rowNames(),['child']);
await click('folder-up');assert.equal(folderReads.at(-1),'/isolated');pathIs('/isolated');

// Both an older success and an older failure must leave the newer destination intact.
for(const oldResult of [response(list('/isolated/A','/isolated',['late'])),failure('늦은 오류')]){
 const release=hold('/isolated/A');openRows()[0].click();await flush();
 openRows()[1].click();await flush();pathIs('/isolated/B');assert.deepEqual(rowNames(),['other']);
 release(oldResult);await flush();pathIs('/isolated/B');assert.deepEqual(rowNames(),['other']);
 assert.equal($('folder-error').textContent,'');await click('folder-up');
}
// Ordinary navigation failure is not startup fallback and must keep the displayed list.
answers.set('/isolated/A',failure('읽기 거부'));
const beforeFailure=folderReads.length;openRows()[0].click();await flush();
assert.deepEqual(folderReads.slice(beforeFailure),['/isolated/A']);pathIs('/isolated');
assert.deepEqual(rowNames(),['A','B']);assert.match($('folder-error').textContent,/읽기 거부/);

await click('folder-up');pathIs('/');
answers.set('',response({path:'',parent:'',folders:[{name:'/',path:'/'}]}));
await click('folder-up');assert.equal(folderReads.at(-1),'');pathIs('드라이브');
for(const name of ['folder-up','folder-new','folder-pick'])assert.equal(action(name).disabled,true,name+' on drives');
openRows()[0].click();await flush();pathIs('/');await click('folder-open');pathIs('/isolated');

await click('folder-new');assert.equal($('folder-new-row').hidden,false);
assert.equal(document.activeElement,$('folder-name'));input('folder-name','new');
let finishCreate;creation=new Promise(resolve=>finishCreate=resolve);
await click('folder-create');assert.equal(action('folder-create').disabled,true);
// A second click and Enter during the same submission cannot duplicate the write.
action('folder-create').click();
$('folder-name').dispatchEvent({type:'keydown',key:'Enter',preventDefault(){this.defaultPrevented=true;}});await flush();
assert.deepEqual(creates,[{path:'/isolated',name:'new'}]);
show('/isolated/new','/isolated',['kept child']);finishCreate(response({path:'/isolated/new'}));await flush();
pathIs('/isolated/new');assert.equal(folderReads.at(-1),'/isolated/new');assert.equal($('folder-new-row').hidden,true);
assert.equal($('project-path').value,'');assert.equal($('project-name').value,'');

await click('folder-new');input('folder-name','duplicate');creation=failure('이미 있는 이름입니다');
$('folder-name').dispatchEvent({type:'keydown',key:'Enter',preventDefault(){this.defaultPrevented=true;}});await flush();
assert.deepEqual(creates.at(-1),{path:'/isolated/new',name:'duplicate'});assert.equal(creates.length,2);
assert.equal($('folder-new-row').hidden,false);assert.equal($('folder-name').value,'duplicate');
assert.match($('folder-error').textContent,/이미 있는 이름입니다/);pathIs('/isolated/new');assert.deepEqual(rowNames(),['kept child']);
await click('folder-new-cancel');assert.equal($('folder-new-row').hidden,true);

await click('folder-pick');assert.equal($('folder-dialog'),null);assert.equal($('project-dialog').open,true);
assert.equal($('project-path').value,'/isolated/new');assert.equal($('project-name').value,'new');
assert.equal(document.activeElement,$('project-path'));assert.deepEqual(inspects,[]);
await advance(299);assert.deepEqual(inspects,[]);await advance(1);assert.deepEqual(inspects,['/isolated/new']);

// Explicit names and other project inputs survive selection.
input('project-name','chosen name');await click('folder-browse');await click('folder-up');await click('folder-pick');
assert.equal($('project-name').value,'chosen name');await advance(300);assert.equal(inspects.at(-1),'/isolated');

// A response owned by a canceled picker must not redraw a later visit.
const releaseClosed=hold('/isolated');await click('folder-browse');await click('folder-cancel');
show('/isolated','/',['B']);await click('folder-browse');pathIs('/isolated');assert.deepEqual(rowNames(),['B']);
releaseClosed(response(list('/isolated','/',['old visit'])));await flush();assert.deepEqual(rowNames(),['B']);
await click('folder-cancel');await click('project-cancel');

// Use the connected project row menu, not a direct dialog call, for move.
const projectMenu=document.querySelector('[data-action="project-menu"]');projectMenu.click();await flush();
const move=document.querySelector('[data-action="project-move"]');assert.equal(move.disabled,false);move.click();await flush();
assert.equal($('project-path').value,move.dataset.path);
show(move.dataset.path,'/isolated',['target']);
const moveStart=folderReads.length;await click('folder-browse');
assert.deepEqual(folderReads.slice(moveStart),[move.dataset.path]);pathIs(move.dataset.path);
show(move.dataset.path+'/target',move.dataset.path,[]);openRows()[0].click();await flush();
const inspectStart=inspects.length;await click('folder-pick');
assert.equal($('project-path').value,move.dataset.path+'/target');assert.equal($('project-dialog').open,true);
assert.equal($('folder-dialog'),null);assert.equal(document.activeElement,$('project-path'));
await advance(300);assert.deepEqual(inspects.slice(inspectStart),[move.dataset.path+'/target']);
assert.equal($('project-status').textContent,'빈 폴더');await click('project-cancel');
// Windows separators reach a drive root and then the drive list without looping.
await click('project-add');input('project-path','I:\\work\\missing\\');
answers.set('I:\\work\\missing\\',{...failure('폴더가 없습니다'),status:404});
answers.set('I:\\work',failure('읽기 거부'));
answers.set('I:\\',response({path:'I:\\',parent:'',folders:[]}));
const driveStart=folderReads.length;await click('folder-browse');
assert.deepEqual(folderReads.slice(driveStart),['I:\\work\\missing\\','I:\\work','I:\\']);pathIs('I:\\');
await click('folder-up');pathIs('드라이브');
await click('folder-cancel');assert.equal($('project-path').value,'I:\\work\\missing\\');await click('project-cancel');
console.log('folder picker: add, fallback, navigation races, drives, creation, selection, cancel and move passed');
