import assert from 'node:assert/strict';
import * as F from './console_dom_fixture.mjs';
const {boot,flush,$,document,projects,response}=F;
boot('http://fixture.invalid/projects');await flush();

// Product debounce advances independently of the runner's wall clock.
let now=0;
const scheduled=new Map(),folderReads=[],inspects=[],creates=[],answers=new Map(),inspectAnswers=new Map();
let creation=response({path:'/isolated/new'}),inspectValue={state:'empty',actions:{}};
const projectAdds=[];
function installBoundary(){
 F.context.setTimeout=(fn,ms)=>{const id={};scheduled.set(id,{fn,at:now+ms});return id;};
 F.context.clearTimeout=id=>scheduled.delete(id);
 const baseFetch=F.context.fetch;
 F.context.fetch=async(path,options={})=>{
  const url=new URL(path,'http://fixture.invalid');
  if(url.pathname==='/api/project/folders'){
   const value=url.searchParams.get('path');folderReads.push(value);
   assert.ok(answers.has(value),'prepared folder request '+value);return await answers.get(value);
  }
  if(url.pathname==='/api/project/inspect'){
   const value=url.searchParams.get('path');inspects.push(value);
   return inspectAnswers.has(value)?await inspectAnswers.get(value):response(inspectValue);
  }
  if(url.pathname==='/project/folder'){creates.push(JSON.parse(options.body));return await creation;}
  if(url.pathname==='/project/add'){projectAdds.push(JSON.parse(options.body));return failure('등록 거부');}
  return baseFetch(path,options);
 };
}
installBoundary();
async function advance(ms){now+=ms;for(const [id,timer] of scheduled)if(timer.at<=now){scheduled.delete(id);timer.fn();}await flush();}
const action=name=>document.querySelector('[data-action="'+name+'"]');
const click=async name=>{const button=action(name);assert.ok(button,name+' exists');assert.equal(button.checkVisibility(),true,name+' is visible');button.click();await flush();};
const input=(id,value)=>{const node=$(id);node.value=value;node.dispatchEvent(new F.context.Event('input',{bubbles:true}));};
const list=(path,parent,names=[])=>({path,parent,folders:names.map(name=>({name,path:(path==='/'?'':path)+'/'+name}))});
const show=(path,parent,names=[])=>answers.set(path,response(list(path,parent,names)));
const wire=(path,parent,folders)=>answers.set(path,response({path,parent,folders}));
const failure=message=>({ok:false,status:400,text:async()=>message,json:async()=>({error:message})});
const rows=()=>document.querySelectorAll('#folder-list [role="treeitem"]');
const row=path=>{const node=rows().find(n=>n.dataset.path===path);assert.ok(node,'visible tree row '+path);assert.equal(node.checkVisibility(),true);return node;};
const rowNames=()=>rows().map(node=>node.textContent.trim());
const levels=()=>rows().map(node=>Number(node.getAttribute('aria-level')));
const pathIs=value=>{assert.equal($('folder-path').textContent,value);assert.deepEqual(rows().filter(n=>n.getAttribute('aria-selected')==='true').map(n=>n.dataset.path),[value]);};
const choose=async path=>{row(path).click();await flush();pathIs(path);};
const toggle=async path=>{const control=row(path).querySelector('[data-folder-toggle]');assert.ok(control,'expand control '+path);control.click();await flush();};
const double=async path=>{const target=row(path).querySelector('[data-user]');target.click();target.click();target.dispatchEvent(new F.context.Event('dblclick',{bubbles:true,cancelable:true}));await flush();};
function hold(path,map=answers){let resolve;map.set(path,new Promise(done=>resolve=done));return value=>resolve(value);}
async function escape(){const event=new F.context.Event('keydown',{cancelable:true});event.key='Escape';event.target=document.activeElement;F.dispatch('keydown',event);await flush();}
async function browse(path){input('project-path',path);await advance(300);inspects.length=0;await click('folder-browse');}
function roots(){show('/isolated','/',['A','B']);show('/','',['isolated']);wire('','',[{name:'/',path:'/'}]);}
async function treeKey(key,options={}){
 const event=new F.context.Event('keydown',{bubbles:true,cancelable:true});Object.assign(event,{key,...options});
 (options.target||$('folder-list')).dispatchEvent(event);await flush();return event.defaultPrevented;
}
function focusedPath(path,scrolled=true){
 pathIs(path);assert.equal(document.activeElement,row(path));
 assert.deepEqual(rows().filter(n=>n.getAttribute('tabindex')==='0').map(n=>n.dataset.path),[path]);
 assert.equal(row(path).focusOptions?.preventScroll,true);if(scrolled)assert.equal(row(path).scrollOptions?.block,'nearest');
}
async function keyboardTree(){
 await browse('/isolated');show('/isolated/B','/isolated',[]);
 assert.equal(await treeKey('ArrowDown'),true);focusedPath('/isolated/A');
 assert.equal(await treeKey('ArrowUp'),true);focusedPath('/isolated');
 await treeKey('ArrowDown');const start=folderReads.length,release=hold('/isolated/A');
 assert.equal(await treeKey('ArrowRight'),true);focusedPath('/isolated/A');
 assert.equal(row('/isolated/A').getAttribute('aria-busy'),'true');
 await treeKey('ArrowRight');assert.deepEqual(folderReads.slice(start),['/isolated/A']);
 release(response(list('/isolated/A','/isolated',['child'])));await flush();
 focusedPath('/isolated/A',false);assert.equal(row('/isolated/A').getAttribute('aria-expanded'),'true');
 await treeKey('ArrowRight');focusedPath('/isolated/A/child');
 await treeKey('ArrowUp');focusedPath('/isolated/A');
 assert.equal(await treeKey('ArrowLeft'),true);focusedPath('/isolated/A');
 assert.equal(row('/isolated/A').getAttribute('aria-expanded'),'false');
 await treeKey('ArrowLeft');focusedPath('/isolated');
 assert.equal(await treeKey('End'),true);focusedPath('/isolated/B');
 assert.equal(await treeKey('Home'),true);focusedPath('/');
 assert.equal(await treeKey('Enter'),true);focusedPath('/');assert.deepEqual(rowNames(),['/']);
 await treeKey('Enter');focusedPath('/');assert.deepEqual(rowNames(),['/','isolated','A','B']);
 await treeKey('End');await treeKey('ArrowUp');focusedPath('/isolated/A');
 // Descendant targets bubble to the tree, including after a pointer selection.
 await choose('/isolated/A');row('/isolated/A').focus();
 await treeKey('Enter',{target:row('/isolated/A').querySelector('[data-user]')});
 focusedPath('/isolated/A');assert.equal(row('/isolated/A').getAttribute('aria-expanded'),'true');
 await treeKey('ArrowDown');focusedPath('/isolated/A/child');
 await treeKey('ArrowDown');focusedPath('/isolated/B');
 const before=rowNames(),readCount=folderReads.length;
 for(const key of ['ArrowDown','ArrowUp','ArrowRight','ArrowLeft','Home','End','Enter']){
  assert.equal(await treeKey(key,{isComposing:true}),false);focusedPath('/isolated/B');
  assert.equal(row('/isolated/B').getAttribute('aria-expanded'),'false');
  assert.deepEqual(rowNames(),before);assert.equal(folderReads.length,readCount);
 }
 assert.equal(await treeKey('Tab'),false);assert.equal(await treeKey('x'),false);
 focusedPath('/isolated/B');assert.equal(folderReads.length,readCount);
 await treeKey('ArrowRight');assert.equal(row('/isolated/B').hasAttribute('aria-expanded'),false);
 for(const key of ['ArrowRight','ArrowLeft','Enter'])assert.equal(await treeKey(key),true);
 focusedPath('/isolated/B');assert.deepEqual(rowNames(),before);assert.equal(folderReads.length,readCount+1);
 await click('folder-cancel');
}

roots();await click('project-add');await click('folder-browse');
assert.equal($('folder-dialog').open,true);assert.equal($('project-dialog').open,true);
assert.equal(projects.find(p=>p.current).path,'/isolated/A');
assert.deepEqual(folderReads,['/isolated','/','']);
assert.deepEqual(rowNames(),['/','isolated','A','B']);assert.deepEqual(levels(),[1,2,3,3]);
pathIs('/isolated');assert.equal(row('/isolated').scrollOptions?.block,'nearest');
assert.equal(document.activeElement,action('folder-cancel'));
await click('folder-cancel');assert.equal($('project-path').value,'');assert.equal($('project-name').value,'');
assert.equal($('folder-dialog'),null);assert.equal(document.activeElement,action('folder-browse'));

answers.set('/isolated/missing',{...failure('폴더가 없습니다'),status:404});
const fallbackStart=folderReads.length;await browse('/isolated/missing');
assert.deepEqual(folderReads.slice(fallbackStart),['/isolated/missing','/isolated','/','']);
pathIs('/isolated');assert.deepEqual(rowNames(),['/','isolated','A','B']);assert.deepEqual(levels(),[1,2,3,3]);
await escape();assert.equal($('project-path').value,'/isolated/missing');
assert.equal($('folder-dialog'),null);assert.equal($('project-dialog').open,true);assert.equal(document.activeElement,action('folder-browse'));

await keyboardTree();
await browse('');show('/isolated/A','/isolated',['child']);show('/isolated/B','/isolated',['other']);
let start=folderReads.length;await choose('/isolated/A');assert.equal(folderReads.length,start);
await toggle('/isolated/A');assert.deepEqual(folderReads.slice(start),['/isolated/A']);
assert.deepEqual(rowNames(),['/','isolated','A','child','B']);assert.equal(row('/isolated/A/child').getAttribute('aria-level'),'4');
start=folderReads.length;await toggle('/isolated/A');assert.equal(row('/isolated/A').getAttribute('aria-expanded'),'false');
await double('/isolated/A');assert.equal(row('/isolated/A').getAttribute('aria-expanded'),'true');
await double('/isolated/A');assert.equal(row('/isolated/A').getAttribute('aria-expanded'),'false');assert.equal(folderReads.length,start);
await toggle('/isolated/A');await choose('/isolated/A/child');await toggle('/isolated');pathIs('/isolated');
await toggle('/isolated');assert.equal(row('/isolated/A/child').getAttribute('aria-level'),'4');
show('/isolated/A/child','/isolated/A',[]);await toggle('/isolated/A/child');
assert.equal(row('/isolated/A/child').hasAttribute('aria-expanded'),false);

// A loading node has one request, with the last toggle deciding its expansion.
const releaseB=hold('/isolated/B');start=folderReads.length;
await double('/isolated/B');assert.equal(row('/isolated/B').getAttribute('aria-busy'),'true');await toggle('/isolated/B');
assert.deepEqual(folderReads.slice(start),['/isolated/B']);releaseB(response(list('/isolated/B','/isolated',['other'])));await flush();
assert.equal(row('/isolated/B').getAttribute('aria-expanded'),'false');
await toggle('/isolated/B');assert.equal(folderReads.length,start+1);row('/isolated/B/other');

await click('folder-cancel');await browse('');answers.set('/isolated/A',failure('읽기 거부'));
start=folderReads.length;await toggle('/isolated/A');
assert.deepEqual(folderReads.slice(start),['/isolated/A']);assert.equal(row('/isolated/A').getAttribute('aria-expanded'),'false');
pathIs('/isolated');assert.deepEqual(rowNames(),['/','isolated','A','B']);assert.match($('folder-error').textContent,/읽기 거부/);
await choose('/isolated/B');assert.equal($('folder-error').textContent,'');

// Creation refreshes the selected parent's children, not the new child's list.
await choose('/isolated');await click('folder-new');assert.equal($('folder-new-row').hidden,false);
assert.equal(document.activeElement,$('folder-name'));input('folder-name','new');
let finishCreate;creation=new Promise(resolve=>finishCreate=resolve);
await click('folder-create');assert.equal(action('folder-create').disabled,true);
action('folder-create').click();$('folder-name').dispatchEvent({type:'keydown',key:'Enter',preventDefault(){this.defaultPrevented=true;}});await flush();
assert.deepEqual(creates,[{path:'/isolated',name:'new'}]);
const busyRows=rowNames(),busyReads=folderReads.length,busyFocus=document.activeElement;
for(const key of ['ArrowDown','ArrowUp','ArrowRight','ArrowLeft','Home','End','Enter']){
 assert.equal(await treeKey(key),false);pathIs('/isolated');assert.deepEqual(rowNames(),busyRows);
 assert.equal(row('/isolated').getAttribute('aria-expanded'),'true');assert.equal(row('/isolated/A').getAttribute('aria-expanded'),'false');
 assert.equal(folderReads.length,busyReads);assert.equal(creates.length,1);assert.equal(document.activeElement,busyFocus);
}
show('/isolated','/',['A','B','new']);start=folderReads.length;finishCreate(response({path:'/isolated/new'}));await flush();
assert.deepEqual(folderReads.slice(start),['/isolated']);pathIs('/isolated/new');assert.equal(row('/isolated').getAttribute('aria-expanded'),'true');
assert.equal($('folder-new-row').hidden,true);assert.equal(row('/isolated/new').scrollOptions?.block,'nearest');
await click('folder-new');input('folder-name','duplicate');creation=failure('이미 있는 이름입니다');
const beforeRejected=rowNames();$('folder-name').dispatchEvent({type:'keydown',key:'Enter',preventDefault(){this.defaultPrevented=true;}});await flush();
assert.deepEqual(creates.at(-1),{path:'/isolated/new',name:'duplicate'});assert.equal(creates.length,2);
assert.equal($('folder-new-row').hidden,false);assert.equal($('folder-name').value,'duplicate');
assert.match($('folder-error').textContent,/이미 있는 이름입니다/);pathIs('/isolated/new');assert.deepEqual(rowNames(),beforeRejected);
await click('folder-new-cancel');assert.equal($('folder-new-row').hidden,true);
await click('folder-pick');assert.equal($('folder-dialog'),null);assert.equal($('project-dialog').open,true);
assert.equal($('project-path').value,'/isolated/new');assert.equal($('project-name').value,'new');assert.equal(document.activeElement,$('project-path'));
assert.deepEqual(inspects,[]);await advance(299);assert.deepEqual(inspects,[]);await advance(1);assert.deepEqual(inspects,['/isolated/new']);
input('project-name','chosen name');show('/isolated/new','/isolated',[]);await click('folder-browse');await choose('/isolated');await click('folder-pick');
assert.equal($('project-name').value,'chosen name');await advance(300);assert.equal(inspects.at(-1),'/isolated');

roots();await click('folder-browse');await click('folder-new');input('folder-name','created');creation=response({path:'/isolated/created'});
answers.set('/isolated',failure('다시 읽기 거부'));await click('folder-create');
assert.match($('folder-error').textContent,/다시 읽기 거부/);assert.deepEqual(rowNames(),['/','isolated','A','B']);pathIs('/isolated');
// A stale read exposes cached children; failure must move their selection before hiding them.
const failStale=hold('/isolated');start=folderReads.length;await toggle('/isolated');await toggle('/isolated');
assert.deepEqual(folderReads.slice(start),['/isolated']);assert.equal(row('/isolated').getAttribute('aria-busy'),'true');
await treeKey('ArrowRight');focusedPath('/isolated/A');
failStale(failure('재조회 거부'));await flush();
assert.match($('folder-error').textContent,/재조회 거부/);assert.equal(row('/isolated').getAttribute('aria-expanded'),'false');
assert.deepEqual(rowNames(),['/','isolated']);focusedPath('/isolated',false);
await treeKey('ArrowUp');focusedPath('/');await treeKey('ArrowDown');focusedPath('/isolated');
show('/isolated','/',['A','B','created']);start=folderReads.length;await toggle('/isolated');
assert.deepEqual(folderReads.slice(start),['/isolated']);row('/isolated/created');assert.equal($('folder-error').textContent,'');await click('folder-cancel');

// Superseding the parent's read must discard either outcome from its older read.
for(const oldResult of [response(list('/isolated/B','/isolated',['late'])),failure('늦은 오류')]){
 roots();await browse('');await choose('/isolated/B');const release=hold('/isolated/B');await toggle('/isolated/B');
 await click('folder-new');input('folder-name','new');show('/isolated/B','/isolated',['new']);creation=response({path:'/isolated/B/new'});
 start=folderReads.length;await click('folder-create');assert.deepEqual(folderReads.slice(start),['/isolated/B']);pathIs('/isolated/B/new');
 const accepted=rowNames(),acceptedError=$('folder-error').textContent;assert.equal(acceptedError,'');
 release(oldResult);await flush();assert.deepEqual(rowNames(),accepted);pathIs('/isolated/B/new');assert.equal($('folder-error').textContent,acceptedError);
 await click('folder-cancel');
}

roots();input('project-path','/isolated');const releaseClosed=hold('/isolated');await click('folder-browse');await click('folder-cancel');
show('/isolated','/',['B']);await click('folder-browse');pathIs('/isolated');assert.deepEqual(rowNames(),['/','isolated','B']);
releaseClosed(response(list('/isolated','/',['old visit'])));await flush();assert.deepEqual(rowNames(),['/','isolated','B']);await click('folder-cancel');

// Responses retain input spelling, while list entries supply the canonical keys.
wire('i:\\work\\sub','i:\\work',[{name:'x',path:'i:\\work\\sub\\x'}]);
wire('i:\\work','i:\\',[{name:'Sub',path:'i:\\work\\Sub'}]);
wire('i:\\','',[{name:'Work',path:'i:\\Work'}]);wire('','',[{name:'I:\\',path:'I:\\'}]);
await browse('i:\\work\\sub');assert.deepEqual(rowNames(),['I:\\','Work','Sub','x']);assert.deepEqual(levels(),[1,2,3,4]);pathIs('I:\\Work\\Sub');
wire('I:\\Work\\Sub\\x','I:\\Work\\Sub',[]);start=folderReads.length;await toggle('I:\\Work\\Sub\\x');
assert.deepEqual(folderReads.slice(start),['I:\\Work\\Sub\\x']);await click('folder-pick');assert.equal($('project-path').value,'I:\\Work\\Sub');

wire('i:\\data\\work','i:\\data',[]);
wire('i:\\data','i:\\',[{name:'Work',path:'i:\\data\\Work'},{name:'work',path:'i:\\data\\work'}]);
wire('i:\\','',[{name:'data',path:'i:\\data'}]);
await browse('i:\\data\\work');assert.deepEqual(rowNames(),['I:\\','data','Work','work']);assert.deepEqual(levels(),[1,2,3,3]);
pathIs('I:\\data\\work');assert.equal(row('I:\\data\\Work').getAttribute('aria-expanded'),'false');
await click('folder-pick');assert.equal($('project-path').value,'I:\\data\\work');
wire('i:\\data\\WORK','i:\\data',[]);await browse('i:\\data\\WORK');
assert.deepEqual(rowNames(),['I:\\','data','Work','work','i:\\data\\WORK']);assert.deepEqual(levels(),[1,2,3,3,1]);pathIs('i:\\data\\WORK');await click('folder-cancel');
wire('i:\\data\\only','i:\\data',[]);answers.set('i:\\data',failure('조상 읽기 거부'));
await browse('i:\\data\\only');assert.deepEqual(rowNames(),['I:\\','i:\\data\\only']);assert.deepEqual(levels(),[1,1]);
pathIs('i:\\data\\only');assert.match($('folder-error').textContent,/조상 읽기 거부/);await click('folder-cancel');await click('project-cancel');

// Move starts from the real connected project row menu.
roots();document.querySelector('[data-action="project-menu"]').click();await flush();
const move=document.querySelector('[data-action="project-move"]');assert.equal(move.disabled,false);move.click();await flush();
const movePath=move.dataset.path;assert.equal($('project-path').value,movePath);show(movePath,'/isolated',['target']);
start=folderReads.length;await click('folder-browse');assert.deepEqual(folderReads.slice(start),[movePath,'/isolated','/','']);pathIs(movePath);
await choose(movePath+'/target');const inspectStart=inspects.length;await click('folder-pick');
assert.equal($('project-path').value,movePath+'/target');assert.equal($('project-dialog').open,true);assert.equal($('folder-dialog'),null);
assert.equal(document.activeElement,$('project-path'));await advance(300);assert.deepEqual(inspects.slice(inspectStart),[movePath+'/target']);
assert.equal($('project-status').textContent,'빈 폴더');await click('project-cancel');

// A current project at the root yields the empty starting path without state injection.
projects.find(p=>p.current).path='/';scheduled.clear();boot('http://fixture.invalid/projects');await flush();installBoundary();
wire('','',[{name:'/',path:'/'}]);await click('project-add');start=folderReads.length;await click('folder-browse');
assert.deepEqual(folderReads.slice(start),['']);assert.deepEqual(rowNames(),['/']);assert.deepEqual(levels(),[1]);
assert.equal($('folder-path').textContent,'폴더를 고르세요');assert.deepEqual(rows().filter(n=>n.getAttribute('aria-selected')==='true'),[]);
for(const name of ['folder-new','folder-pick'])assert.equal(action(name).disabled,true);
start=folderReads.length;assert.equal(await treeKey('ArrowDown'),true);focusedPath('/');assert.equal(folderReads.length,start);
for(const name of ['folder-new','folder-pick'])assert.equal(action(name).disabled,false);
await click('folder-cancel');await click('project-cancel');
// An edit invalidates the old branch before debounce, and only that path's result permits add.
const branchData=branch=>({state:'git',branch,head:branch,branches:[branch,'topic'],actions:{init:false,files:[]}});
const change=(id,value)=>{const node=$(id);node.value=value;node.dispatchEvent(new F.context.Event('change',{bubbles:true}));};
const noAdd=async()=>{const count=projectAdds.length;assert.equal(action('project-submit').disabled,true);await click('project-submit');assert.equal(projectAdds.length,count);};
await click('project-add');await noAdd();assert.equal($('project-branch-row').hidden,true);
inspectValue=branchData('develop');input('project-path','/isolated/A');await noAdd();await advance(300);
change('project-branch-choice','topic');
const finishB=hold('/isolated/B',inspectAnswers);input('project-path','/isolated/B');await noAdd();
assert.equal($('project-branch-row').hidden,true);await advance(300);await noAdd();
finishB(response(branchData('release')));await flush();await click('project-submit');
assert.deepEqual(projectAdds.at(-1),{name:'B',path:'/isolated/B',branch:'release',new_branch:false});
await click('project-cancel');inspectAnswers.clear();

// Old success or failure cannot repopulate branches during debounce or after a newer result.
for(const afterNew of [false,true])for(const oldResult of [response(branchData('old')),failure('옛 조회 실패')]){
 await click('project-add');const finishA=hold('/isolated/A',inspectAnswers);
 input('project-path','/isolated/A');await advance(300);input('project-path','/isolated/B');
 if(!afterNew){finishA(oldResult);await flush();await noAdd();assert.equal($('project-status').textContent,'');}
 inspectValue=branchData('release');await advance(300);change('project-branch-choice','topic');
 if(afterNew){finishA(oldResult);await flush();}
 assert.equal($('project-branch-choice').value,'topic');assert.equal($('project-error').textContent,'');
 assert.equal($('project-status').textContent,'git 있음 · release');await click('project-submit');
 assert.deepEqual(projectAdds.at(-1),{name:'B',path:'/isolated/B',branch:'topic',new_branch:false});
 await click('project-cancel');inspectAnswers.clear();
}
// The folder picker dispatches the same path input boundary as direct editing.
roots();await click('project-add');inspectValue=branchData('develop');
input('project-path','/isolated/A');await advance(300);change('project-branch-choice','topic');
show('/isolated/A','/isolated',[]);await click('folder-browse');await choose('/isolated/B');await click('folder-pick');
assert.equal($('project-path').value,'/isolated/B');await noAdd();
const finishFolder=hold('/isolated/B',inspectAnswers);await advance(300);await noAdd();
finishFolder(failure('현재 경로 조회 실패'));await flush();await noAdd();assert.match($('project-status').textContent,/현재 경로 조회 실패/);
inspectAnswers.clear();input('project-path','/isolated/B');inspectValue=branchData('release');await advance(300);
await click('project-submit');assert.deepEqual(projectAdds.at(-1),{name:'B',path:'/isolated/B',branch:'release',new_branch:false});
await click('project-cancel');

// Branch choices are the local list, with the inspected default and an explicit new-name path.
await click('project-add');
inspectValue={state:'git',branch:'develop',head:'develop',branches:['develop','topic'],actions:{init:false,files:[]}};
input('project-path','/isolated/repo');await advance(300);
assert.equal($('project-branch-choice').hidden,false);
assert.deepEqual($('project-branch-choice').options.map(option=>option.value),['develop','topic','']);
assert.equal($('project-branch-choice').value,'develop');assert.equal($('project-branch-name-row').hidden,true);
change('project-branch-choice','topic');await click('project-submit');
assert.deepEqual(projectAdds.at(-1),{name:'repo',path:'/isolated/repo',branch:'topic',new_branch:false});
assert.equal($('project-dialog').open,true);assert.equal($('project-branch-choice').value,'topic');assert.match($('project-error').textContent,/등록 거부/);
change('project-branch-choice','');assert.equal($('project-branch-name-row').hidden,false);
const addCount=projectAdds.length;await click('project-submit');assert.equal(projectAdds.length,addCount);assert.match($('project-error').textContent,/브랜치 이름/);
input('project-branch-name','theora-main');await click('project-submit');
assert.deepEqual(projectAdds.at(-1),{name:'repo',path:'/isolated/repo',branch:'theora-main',new_branch:true});
assert.equal($('project-branch-name').value,'theora-main');
inspectValue={state:'empty',branch:'main',head:'',branches:[],actions:{init:true,files:[]}};
input('project-path','/isolated/empty');await advance(300);
assert.equal($('project-branch-choice').hidden,true);assert.equal($('project-branch-name').value,'main');
input('project-branch-name','start');await click('project-submit');
assert.deepEqual(projectAdds.at(-1),{name:'empty',path:'/isolated/empty',branch:'start',new_branch:false});
const clone=document.querySelector('#project-start input[value="clone"]');clone.checked=true;
clone.dispatchEvent(new F.context.Event('change',{bubbles:true}));
assert.equal($('project-branch-row').hidden,true);input('project-clone','https://example.invalid/repo.git');
await click('project-submit');assert.deepEqual(projectAdds.at(-1),{name:'empty',path:'/isolated/empty',clone:'https://example.invalid/repo.git'});
await click('project-cancel');
console.log('folder picker: navigation, races, creation, cancel, move and project branch choices passed');
