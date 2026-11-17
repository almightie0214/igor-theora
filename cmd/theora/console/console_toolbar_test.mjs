import assert from 'node:assert/strict';
import {document,run,flush,move,dispatch,boot,V,projects,writes,mediaDefaults,mediaChange,viewport,viewportEvent,snapshot} from './console_dom_fixture.mjs';
const $=id=>document.getElementById(id);
assert.ok(document.querySelector('#sidebar a[href="/design"]'),'sidebar design link');
const hostile='" onclick="bad()><img src=x>',panel=document.createElement('div');
run('globalThis.chatTestGoal='+JSON.stringify(hostile));
panel.innerHTML=run('V.projectPanel({project:{id:"A",name:"A"},engine:{state:"running"},goals:[{id:chatTestGoal,title:chatTestGoal,total:0,done:0}]})');
const decode=s=>s.replace(/&(?:amp|lt|gt|quot|#39);/g,c=>({'&amp;':'&','&lt;':'<','&gt;':'>','&quot;':'"','&#39;':"'"}[c]));
assert.equal(decode(panel.querySelector('tr[id]').id),'project-goal-'+hostile);
assert.equal(panel.querySelector('tr[id]').getAttribute('onclick'),null);assert.equal(panel.querySelector('img'),null);
run(`
 const toolbarFetch=fetch;
 function toolbarAnalysis(q,name='sample') {
  const measure={recorded:20,confirmed:20,confirmed_n:1,missing_n:0,unknown_n:0,invalid_n:0};
  const aggregate={tokens:Object.fromEntries(['input','uncached','cached','output','write','write_5m','write_1h','input_output'].map(k=>[k,measure])),hit:.5,reuse:.2,hit_input:20,hit_cached:10,reuse_sum:.2,coverage:{total:1,hit_n:1,hit_m:1,reuse_n:1,reuse_m:1}};
  return {available:true,home_available:true,as_of:'2026-01-01T00:00:00Z',from:q.get('from'),to:q.get('to'),zone:q.get('zone'),bucket:q.get('bucket'),by:q.get('by'),filters:{},facets:{},total:aggregate,rows:[{...aggregate,key:name}],series:[],relations:[],quotas:[]};
 }
 fetch=async(path,options)=>{
  const url=new URL(path,location), reply=data=>({ok:true,status:200,json:async()=>data});
  if(url.pathname==='/api/usage'&&url.searchParams.get('mode')==='analysis')return reply(toolbarAnalysis(url.searchParams));
  if(url.pathname==='/api/compare')return reply({compares:[{id:'sample',arms:[{name:'a',provider:'codex',model:'m'}],pairs:2,tasks:{done:1,total:4},summary:[{arm:'a',passed:1,n:2,grade_passed:1}]}]});
  if(url.pathname==='/api/compare/report/sample')return reply({id:'sample',goal:'g',grader:{provider:'claude',model:'judge'},arms:[{name:'a',provider:'codex',model:'m',implementer:{provider:'codex',model:'m'},reviewer:{provider:'claude',model:'review'},without:['delegate'],contracts:'123456789'}],summary:[{arm:'a',n:2,passed:1,grade_passed:1,grade_blocking:3,r1_passed:1,rounds_mean:1.5,questions:2,outcomes:{gate_failed:1},findings:7,cause_unresolved:1,cause_total:2,implement_uncached:12000,implement_output:3000,review_uncached:1000,review_output:200,other_uncached:50,other_output:10,cache_rate:0.5,implement_mean_min:1,review_mean_min:2,gate_mean_min:0.5,wall_mean_min:4.5,lanes:2,lines_median:30,grade_uncached:40,grade_output:4}],paired:[],pairs:[{pair:1,source:'g/t',source_title:'<img src=x onerror=bad> \"',source_seq:{goal:7,task:71},arms:{a:{task:'p1-a',finished:true,outcome:'passed',grade:'pass',grade_blocking:3,attempt:1,rounds:2,tokens:16260,wall_min:4.5}}}],tasks:{done:1,total:2},pairs_total:1});
  if(url.pathname==='/api/settings')return reply({accounts:[],models:{},roles:{}});
  if(url.pathname==='/api/settings/cache')return reply({days:7,since:null,rows:[]});
  const response=await toolbarFetch(path,options);
  if(url.pathname==='/api/project-board'){
   const data=await response.json();data.execution={A:{generation:1,available:true,auto_start:false}};
   return reply(data);
  }
  return response;
 };
 state.snapshot.execution={available:true,generation:1};header(state.snapshot);
`);
function toolbar(visible=true) {
 const header=document.querySelector('header'),filters=$('filters');
 assert.equal(filters.hidden,false);
  if(!visible)assert.equal($('page-tools').hidden,true);
 assert.equal(filters,header);assert.equal(filters.parent,$('workspace'));
 assert.equal($('content-wrap').children[0],$('content'));
 for(const id of ['page-tools','page-summary','project-operations','project-filter','search']){
  assert.equal(header.contains($(id)),true,id+' missing from header');
  assert.equal(filters.contains($(id)),true,id+' missing from toolbar');
 }
}
for(const path of ['/tasks','/done']){
 await move(path);toolbar();
 assert.equal($('page-tools').parent,$('toolbar-left'));
 assert.deepEqual($('toolbar-left').children.slice(0,5).map(n=>n.id),['title','page-create','project-filter','page-tools','search']);
 assert.ok($('page-tools').querySelector(path==='/tasks'?'[data-board-view]':'[data-done-view]'));
 assert.equal($('project-filter').hidden,false);assert.equal($('search').hidden,false);
 assert.equal($('project-operations').hidden,true);
 assert.equal($('title').textContent,path==='/tasks'?'Task 보드':'작업 이력');
}
await move('/tasks?project=A&q=Alpha');toolbar();
assert.equal($('title').textContent,'Task 보드');
assert.equal($('project-filter').value,'A');assert.equal($('search').value,'Alpha');
assert.equal($('project-operations').parent,$('toolbar-right'));
assert.equal($('project-operations').hidden,false);
assert.deepEqual($('project-operations').querySelectorAll('button').map(n=>n.textContent),['','자동시작 OFF']);
const auto=$('project-operations').querySelector('[data-execution-action="auto"]');
assert.match(auto.getAttribute('title'),/기본 OFF.*ON 이후 새 등록만.*기존 작업 소급 시작 안 함/);
assert.equal(auto.getAttribute('aria-pressed'),'false');
// Text nodes only: target names in accessibility/title attributes remain intact.
const visibleText=node=>node.hidden||node.id==='engine'?'':['option','wa-option'].includes(node.tag)?'':node._text+node.children.map(visibleText).join('');
assert.doesNotMatch(visibleText(document.querySelector('header'))+visibleText($('filters')),/Alpha/);
assert.ok($('project-filter').querySelectorAll('wa-option').some(n=>n.textContent==='Alpha'));
assert.match(auto.getAttribute('aria-label'),/Alpha/);
await run('refresh()');toolbar();assert.equal($('search').value,'Alpha');
await move('/done?project=A');toolbar();assert.equal($('project-operations').hidden,true);
await move('/projects');toolbar();
assert.equal($('page-summary').parent,$('toolbar-right'));
assert.match($('page-summary').textContent,/프로젝트 2 · Goal \d+ · 실행 \d+ · 대기 \d+/);
assert.equal($('page-create').parent,$('toolbar-left'));assert.equal($('page-create').querySelector('wa-button').getAttribute('aria-label'),'프로젝트 추가');
await checkProjectCreate();
await checkProjectManage();
await move('/usage');toolbar();
assert.equal($('page-tools').parent,$('toolbar-left'));
assert.deepEqual($('page-tools').querySelectorAll('[data-usage-query="by"] option').map(n=>n.textContent),['프로바이더','계정','모델','역할','Goal','Task']);
assert.equal($('page-summary').parent,$('toolbar-right'));assert.equal($('page-summary').hidden,true);assert.match($('content').textContent,/응답 기록 기준/);
for(const id of ['project-filter','search'])assert.equal($(id).hidden,true);
$('page-tools').querySelector('[data-usage-query="by"]').value='model';dispatch('change',{target:$('page-tools').querySelector('[data-usage-query="by"]')});await flush();
assert.equal($('content').querySelector('th').textContent,'모델');assert.ok($('content').querySelectorAll('th').some(n=>n.textContent==='기록 요청/시도'));
await move('/usage-view');toolbar();assert.ok($('page-tools').querySelector('[data-usage-query="by"]'));
await move('/compare');toolbar();assert.equal($('page-create').parent,$('toolbar-left'));
assert.ok($('page-create').querySelector('[data-action="compare-new"]'));assert.equal($('content').querySelector('[data-action="compare-new"]'),null);
const compareOpener=$('page-create').querySelector('[data-action="compare-new"]');
await run('refresh()');await flush();
assert.equal($('page-create').querySelector('[data-action="compare-new"]')===compareOpener,true,'background compare refresh must retain dialog opener');
assert.equal($('page-create').contains(compareOpener),true);
for(const path of ['/compare/report/sample','/design','/settings/accounts']){await move(path);await flush();toolbar(false);}
await move('/tasks?project=A');toolbar();assert.equal($('project-operations').hidden,false);
{
 await move('/usage?by=goal');
 run(`
  const usageRaceFetch=fetch;
  let releaseGoalUsage,releaseStageUsage;const releasedUsage=new Set();
  fetch=async(path,options)=>{
   const url=new URL(path,location);
   if(url.pathname!=='/api/usage'||url.searchParams.get('mode')!=='analysis')return usageRaceFetch(path,options);
   const by=url.searchParams.get('by');
   if(!releasedUsage.has(by))await new Promise(resolve=>{const release=()=>{releasedUsage.add(by);resolve();};if(by==='goal')releaseGoalUsage=release;else releaseStageUsage=release;});
   return {ok:true,status:200,json:async()=>toolbarAnalysis(url.searchParams,by==='goal'?'goal-only':'implement')};
  };
 `);
 const content=$('usage-results'),paint=Object.getOwnPropertyDescriptor(Object.getPrototypeOf(content),'innerHTML'),painted=[];
 Object.defineProperty(content,'innerHTML',{configurable:true,get(){return paint.get.call(this);},set(text){paint.set.call(this,text);painted.push({heading:this.querySelector('th')?.textContent,text:this.textContent});}});
 const reading=run('refresh()');
 await flush();
 assert.equal(run('typeof releaseGoalUsage'),'function','Goal usage request was not held');
 const grouping=$('page-tools').querySelector('[data-usage-query="by"]');grouping.value='stage';dispatch('change',{target:grouping});
 await flush();
 run('releaseGoalUsage()');
 await flush();
 assert.equal(run('typeof releaseStageUsage'),'function','role click did not queue its own request');
 assert.ok(painted.every(p=>p.heading!=='역할'||!p.text.includes('goal-only')),'Goal response appeared under a role heading');
 run('releaseStageUsage()');
 await reading;await flush();
 assert.equal(content.querySelector('th').textContent,'역할');
 assert.match(content.textContent,/구현/);
 assert.doesNotMatch(content.textContent,/goal-only/);
 assert.ok(painted.every(p=>p.heading!=='역할'||!p.text.includes('goal-only')),'mixed usage classification was painted');
 delete content.innerHTML;
 run('fetch=usageRaceFetch');
}
await checkShellRoutes();
async function checkProjectCreate() {
 // The shared DOM fixture lacks only these dialog operations.
 const proto=Object.getPrototypeOf(document.createElement('dialog'));
 proto.showModal=function(){this.open=true;};
 proto.close=function(){this.open=false;this.onclose?.();for(const fn of this.handlers.close||[])fn();};
 const box=$('page-create'),markup=Object.getOwnPropertyDescriptor(proto,'innerHTML');
 // Browsers serialize a self-closing SVG path with an explicit closing tag.
 Object.defineProperty(box,'innerHTML',{configurable:true,get(){return markup.get.call(this).replace(/<path ([^>]+)\/>/g,'<path $1></path>');},set(text){markup.set.call(this,text);}});
 const opener=box.querySelector('wa-button');opener.focus();await run('refresh()');await flush();
 assert.equal(box.querySelector('wa-button'),opener,'project refresh discarded the dialog opener');
 opener.click();await flush();
 assert.equal($('project-dialog').open,true);assert.equal($('project-dialog').getAttribute('aria-label'),'프로젝트 추가');
 assert.equal($('project-path').value,'');assert.equal($('project-name').value,'');assert.equal(document.activeElement,$('project-path'));
 $('project-dialog').querySelector('[data-action="project-cancel"]').click();await flush();assert.equal(document.activeElement,opener);
 run(`
  const projectFetch=fetch;let projectMode='failure',projectBody,projectTarget,projectReads=0;const goalPosts=[];
  const projectOutput='+ .theora/config/theora.json\\ngate: 없음\\ngit: initialized\\ncommit: abcdef123456\\n목록: 기록됨';
  fetch=async(path,options)=>{
   const url=new URL(path,location);
   if(url.pathname==='/api/project/inspect')return {ok:true,status:200,json:async()=>({state:'empty',branch:'main',head:'',branches:[],actions:{init:true,files:[]}})};
   if(url.pathname==='/project/add'){
    projectBody=JSON.parse(options.body);projectTarget=url.searchParams.get('project');
    const ok=projectMode!=='failure',data=ok?{output:projectMode==='warn'?projectOutput.replace('목록: 기록됨','목록: WARN locked'):projectOutput,warn:projectMode==='warn'}:{error:'invalid primary repository\\nbranch mismatch\\n프로젝트 검증 실패'};
    return {ok,status:ok?200:400,text:async()=>JSON.stringify(data)};
   }
   if(url.pathname==='/goal/add'){goalPosts.push({source:url.searchParams.get('project')||'',body:JSON.parse(options.body)});return {ok:true,status:200,text:async()=>'{}'};}
   if(url.pathname==='/api/projects')projectReads++;
   return projectFetch(path,options);
  };
 `);
 opener.click();await flush();$('project-path').value='/isolated/new';$('project-name').value='새 프로젝트';
 await run('readProjectInspect($("project-dialog"))');await flush();
 const nameInput=$('project-name');nameInput.focus();nameInput.selectionStart=1;nameInput.selectionEnd=4;
 const count=writes.length;viewport.height=500;viewport.offsetTop=32;viewportEvent('resize');viewportEvent('scroll');
 assert.equal($('project-name')===nameInput,true);assert.equal(document.activeElement===nameInput,true);
 assert.equal(nameInput.value,'새 프로젝트');assert.equal(nameInput.selectionStart,1);assert.equal(nameInput.selectionEnd,4);assert.equal(writes.length,count);
 $('project-dialog').querySelector('[data-action="project-submit"]').click();await flush();
 assert.equal($('project-dialog').open,true);assert.equal($('project-path').value,'/isolated/new');assert.equal($('project-name').value,'새 프로젝트');
 assert.equal($('project-error').textContent,'invalid primary repository\nbranch mismatch\n프로젝트 검증 실패');
 assert.equal(run('projectTarget'),null);assert.deepEqual(JSON.parse(run('JSON.stringify(projectBody)')),{name:'새 프로젝트',path:'/isolated/new',branch:'main',new_branch:false});
 $('project-name').value='';
 $('project-dialog').querySelector('[data-action="project-submit"]').click();await flush();
 assert.deepEqual(JSON.parse(run('JSON.stringify(projectBody)')),{path:'/isolated/new',branch:'main',new_branch:false});
 assert.equal(Object.hasOwn(JSON.parse(run('JSON.stringify(projectBody)')),'branch'),true);
 run("projectMode='warn'");
 $('project-dialog').querySelector('[data-action="project-submit"]').click();await flush();
 assert.equal($('project-dialog'),null);assert.equal(document.activeElement,opener);
 const warning=$('toasts').querySelector('[data-toast-key="project-add"]');assert.equal(warning.getAttribute('role'),'status');
 assert.match(warning.textContent,/목록: WARN locked/);assert.equal(warning.dataset.toastStay,'true');
 assert.equal(document.querySelector('.project-table a[href="/tasks?project=C"]'),null);assert.ok(run('projectReads')>0);
 projects.push({id:'C',name:'New project',path:'/isolated/new',branch:'main',current:false});
 run("projectMode='success';projectReads=0");opener.click();await flush();$('project-path').value='/isolated/new';$('project-name').value='새 프로젝트';
 await run('readProjectInspect($("project-dialog"))');await flush();
 $('project-dialog').querySelector('[data-action="project-submit"]').click();await flush();
 assert.equal($('project-dialog'),null);assert.equal(document.activeElement,opener);assert.ok(run('projectReads')>0);
 assert.ok(document.querySelector('.project-table a[href="/tasks?project=C"]'),'successful add did not refresh the project rows');
 const notice=$('toasts').querySelector('[data-toast-key="project-add"]');assert.equal(notice.getAttribute('role'),'status');
 assert.ok(notice.textContent.includes(run('projectOutput')));assert.equal(notice.dataset.toastStay,undefined);
 projects.pop();run("closeToast('project-add')");
 for(const scope of ['','A','B']) {
  await move('/tasks?project='+scope);
  assert.equal($('page-create').hidden,false);
  const goal=$('page-create').querySelector('wa-button');assert.equal(goal.getAttribute('aria-label'),'Goal 추가');goal.click();await flush();
  assert.equal($('goal-dialog').open,true);assert.ok($('goal-json'));assert.match($('goal-dialog').textContent,/Goal 추가/);
  assert.equal($('goal-project').value,scope);
  $('goal-project').value=scope||'B';
  $('goal-json').value='{"goal":"every"}';run('goalPosts.length=0');
  $('goal-dialog').querySelector('[data-action="goal-submit"]').click();await flush();
  assert.deepEqual(JSON.parse(run('JSON.stringify(goalPosts)')),[{source:scope||'B',body:{goal:'every'}}]);
  assert.equal($('goal-dialog').open,false);
  goal.click();await flush();$('goal-dialog').querySelector('[data-action="goal-cancel"]').click();await flush();assert.equal(document.activeElement,goal);
 }
 run('fetch=projectFetch');
 await move('/tasks?project=');
 $('page-create').querySelector('wa-button').click();await flush();
 assert.equal($('goal-project').value,'');run('goalPosts.length=0');
 $('goal-json').value='{"goal":"none"}';
 $('goal-dialog').querySelector('[data-action="goal-submit"]').click();await flush();
 assert.equal(run('goalPosts.length'),0);assert.equal($('goal-error').textContent,'Goal을 등록할 프로젝트를 고르세요.');assert.equal($('goal-dialog').open,true);
 $('goal-dialog').querySelector('[data-action="goal-cancel"]').click();await flush();
 delete box.innerHTML;
 console.log('PASS project/Goal create: dialog, input/error retention, shared write target, success list refresh/summary, persistent registry WARN, whole/one-project Goal create with a required project choice');
}
async function checkProjectManage() {
 await move('/projects');
 const opener=$('page-create').querySelector('wa-button');
 run(`
  const manageFetch=fetch;let inspects=[],posts=[],inspectMode='no_git',holdAdd=false,addAborted=false;
  fetch=async(path,options={})=>{
   const url=new URL(path,location);
   const reply=(data,ok=true)=> ({ok,status:ok?200:400,json:async()=>data,text:async()=>JSON.stringify(data)});
   if(url.pathname==='/api/project/inspect'){
    inspects.push(url.searchParams.get('path'));
    if(inspectMode==='git')return reply({state:'git',branch:'main',actions:{init:false,files:[],gate:'\ucd08\uc548',guide:false}});
     if(inspectMode==='listed')return reply({state:'git',branch:'main',theora:true,actions:{init:false,files:[],gate:'\ucd08\uc548',guide:false}});
    return reply({state:'no_git',theora:true,branch:'main',actions:{init:true,files:['.gitignore'],gate:'\uc5c6\uc74c',guide:true}});
   }
   if(url.pathname==='/project/add' && holdAdd){
    return new Promise((_,reject)=>{options.signal.addEventListener('abort',()=>{addAborted=true;reject(new Error('aborted'));});});
   }
   if(options.method==='POST' && url.pathname.startsWith('/project/')){
    const body=JSON.parse(options.body);posts.push({path:url.pathname,body});
    if(inspectMode==='fail')return reply({error:'invalid primary repository'},false);
    return reply({output:'\ubaa9\ub85d: \uae30\ub85d\ub428'});
   }
   return manageFetch(path,options);
  };
 `);
 const waitInspect=async()=>{await new Promise(r=>setTimeout(r,400));await flush();};
 opener.click();await flush();
 const path=$('project-path'), name=$('project-name');
 path.value='/isolated/new';path.dispatchEvent({type:'input'});await flush();
 assert.equal(name.value,'new','path did not fill the untouched name');
 assert.equal(run('inspects.length'),0,'inspect ran before the path settled');
 name.value='\uc0ac\ub78c\uc774 \uace0\uce5c \uc774\ub984';name.dispatchEvent({type:'input'});
 path.value='/isolated/other';path.dispatchEvent({type:'input'});await waitInspect();
 assert.equal(name.value,'\uc0ac\ub78c\uc774 \uace0\uce5c \uc774\ub984','an edited name was overwritten');
 assert.equal(run('inspects.length'),1,'a burst of path edits inspected more than once');
 assert.equal($('project-status').dataset.state,'no_git');
 assert.equal($('project-status').textContent,'git 없음');
 assert.equal($('project-actions').textContent,'git init · .gitignore·설정 유지 · gate 없음 · main에 commit 1개');
 assert.equal($('project-start').hidden,false,'a directory without git hid the start choice');
 run("inspects.length=0;inspectMode='git'");
 path.value='/isolated/git';path.dispatchEvent({type:'input'});await waitInspect();
 assert.equal($('project-status').dataset.state,'git');
 assert.equal($('project-status').textContent,'git 있음 · main');
 assert.equal($('project-actions').textContent,'설정 생성');
 assert.equal($('project-start').hidden,true,'a repository still offered init or clone');
 run("inspectMode='listed'");
 path.value='/isolated/listed';path.dispatchEvent({type:'input'});await waitInspect();
 assert.equal($('project-status').textContent,'Theora 프로젝트 · 목록에만 추가');
 assert.equal($('project-actions').textContent,'설정 유지');
 run("inspectMode='git'");
 run("inspectMode='no_git'");
 path.value='/isolated/nogit';path.dispatchEvent({type:'input'});await waitInspect();
 assert.equal($('project-status').dataset.state,'no_git');
 assert.equal($('project-start').hidden,false);
 const clone=$('project-start').querySelector('input[value="clone"]');
 clone.checked=true;clone.click();await flush();
 assert.equal($('project-clone-row').hidden,false);
 assert.equal($('project-actions').textContent,'clone 뒤 결정');
 run('posts.length=0');
 $('project-dialog').querySelector('[data-action="project-submit"]').click();await flush();
 assert.equal(run('posts.length'),0,'clone without an address was sent');
 assert.equal($('project-error').textContent,'저장소 주소를 입력하세요.');
 assert.equal($('project-dialog').open,true);
 $('project-clone').value='https://example.invalid/repo.git';
 run("inspectMode='fail'");
 $('project-dialog').querySelector('[data-action="project-submit"]').click();await flush();
 assert.equal($('project-dialog').open,true);
 assert.equal(path.value,'/isolated/nogit');assert.equal(name.value,'사람이 고친 이름');assert.equal($('project-clone').value,'https://example.invalid/repo.git');
 assert.equal(clone.checked,true);
 assert.match($('project-error').textContent,/invalid primary repository/);
 assert.equal(JSON.parse(run('JSON.stringify(posts.at(-1).body)')).clone,'https://example.invalid/repo.git');
 run("holdAdd=true;addAborted=false");
 $('project-dialog').querySelector('[data-action="project-submit"]').click();await flush();
 assert.notEqual($('project-dialog').querySelector('[data-action="project-cancel"]').disabled,true,'cancel was disabled while the add was in progress');
 $('project-dialog').querySelector('[data-action="project-cancel"]').click();await flush();
 assert.equal($('project-dialog'),null,'cancel left the dialog open');
 assert.equal(run('addAborted'),true,'cancel did not abort the request');
 assert.equal(document.activeElement,opener);
 projects[1].busy='실행 중';run('state.projects.find(p=>p.name==="Beta").busy="실행 중"');await move('/projects');await flush();
 const beta=action=>document.querySelector('[data-action="'+action+'"][data-name="Beta"]');
 const trigger=beta('project-rename').closest('.project-row-menu').querySelector('[data-action="project-menu"]');
 trigger.click();await flush();
 const menu=document.querySelector('[data-name="Beta"]').closest('.row-menu');
 assert.equal(menu.matches(':popover-open'),true);
 assert.equal(trigger.getAttribute('aria-expanded'),'true');
 assert.equal(document.activeElement,beta('project-rename'));
 menu.dispatchEvent({type:'keydown',key:'Escape',target:document.activeElement,preventDefault(){}});
 assert.equal(menu.matches(':popover-open'),false,'Escape left the project menu open');
 assert.equal(document.activeElement,trigger,'Escape did not return focus to the menu button');
 trigger.click();await flush();
 assert.deepEqual([...menu.querySelectorAll('[role="menuitem"]')].map(n=>n.dataset.action),['project-rename','project-prefix','project-move','project-remove']);
 assert.equal(beta('project-rename').hasAttribute('disabled'),false);
 assert.equal(beta('project-remove').hasAttribute('disabled'),true);
 assert.equal(beta('project-move').getAttribute('title'),'실행 중');
 run('posts.length=0');beta('project-remove').click();await flush();
 assert.equal($('project-confirm'),null);assert.equal(run('posts.length'),0,'a busy remove was sent');
 delete projects[1].busy;run('delete state.projects.find(p=>p.name==="Beta").busy');await move('/projects');await flush();
 beta('project-remove').click();await flush();
 assert.match($('project-confirm').textContent,/목록에서만 뺍니다\. 폴더와 기록은 남습니다/);
 $('project-confirm').querySelector('[data-action="project-remove-cancel"]').click();await flush();
 assert.equal($('project-confirm'),null);assert.equal(run('posts.length'),0,'cancel removed the project');
 beta('project-remove').click();await flush();
 run("inspectMode='no_git'");
 $('project-confirm').querySelector('[data-action="project-remove-ok"]').click();await flush();
 const removed=JSON.parse(run('JSON.stringify(posts.at(-1))'));
 assert.equal(removed.path,'/project/remove');assert.equal(removed.body.name,'Beta');assert.notEqual(removed.body.name,'B');
 run('fetch=manageFetch');delete projects[1].busy;
 console.log('PASS project manage: name fill, inspect choice, clone address, kept failure input, row menu, remove confirm, in-progress cancel');
}
async function checkShellRoutes() {
 for(const [path,screen] of [['/','tasks'],['/usage-view','usage']]){await move(path);assert.equal(document.body.dataset.screen,screen);assert.ok($('content').children.length);}
 for(const [by,label] of [['goal','Goal'],['stage','역할'],['model','모델']]) {
  await move('/usage?by='+by);await flush();
  assert.equal($('content').querySelector('.usage-analysis-table th').textContent,label);
  assert.deepEqual($('content').querySelectorAll('.usage-analysis-table th').slice(1,5).map(n=>n.textContent),['전체 입력','비캐시 입력','캐시 읽기','출력']);
 }
 await move('/tasks?view=graph');assert.equal($('search').hidden,false);
 const summary=$('quota-menu').querySelector('summary'),collapse=$('collapse'),summaryParent=summary.parent,collapseParent=collapse.parent;
 const summaryIndex=summaryParent.children.indexOf(summary),collapseIndex=collapseParent.children.indexOf(collapse);
 for(const open of [true,false]){
  run('document.getElementById("quota-menu").open='+open+';for(const fn of document.getElementById("quota-menu").handlers.toggle||[])fn()');await flush();await run('quotas()');
  assert.equal(run('state.quotaOpen'),open);
  assert.equal($('quota-menu').querySelector('summary'),summary);assert.equal(summary.parent,summaryParent);assert.equal(summaryParent.children.indexOf(summary),summaryIndex);
  assert.equal($('collapse'),collapse);assert.equal(collapse.parent,collapseParent);assert.equal(collapseParent.children.indexOf(collapse),collapseIndex);
 }
 run(`const shellFetch=fetch;let settingsReads=0,cacheReads=0,settingsRelease,cacheRelease;fetch=async(path,options)=>{
  const url=new URL(path,location);
  if(url.pathname==='/api/settings'){settingsReads++;if(settingsRelease===null)await new Promise(r=>settingsRelease=r);}
  if(url.pathname==='/api/settings/cache'){cacheReads++;if(cacheRelease===null)await new Promise(r=>cacheRelease=r);}
  return shellFetch(path,options);
 };`);
 await move('/settings/accounts');assert.equal(run('settingsReads'),1);assert.equal(run('cacheReads'),0);
 await move('/settings/notify');assert.equal(run('settingsReads'),1);assert.equal(run('cacheReads'),0);
 await move('/tasks');await move('/settings/accounts');assert.equal(run('settingsReads'),2);
 await move('/tasks');run('settingsRelease=null');const late=run("navigate('/settings/accounts')");await flush();
 await move('/tasks');const board=$('board');run('settingsRelease()');await late;await flush();assert.equal($('board'),board);assert.equal(document.querySelector('.settings-layout'),null);
 await move('/settings/accounts');run('cacheRelease=null');await move('/settings/execution');assert.equal(run('cacheReads'),1);
 const old=document.querySelector('[data-cache-report]');let writes=0;Object.defineProperty(old,'innerHTML',{set(){writes++;}});
 await move('/settings/accounts');await move('/settings/execution');assert.equal(run('cacheReads'),2);
 assert.notEqual(document.querySelector('[data-cache-report]'),old);
 run('cacheRelease()');await flush();assert.equal(writes,0,'late cache response painted an obsolete card');
 run('fetch=shellFetch');
 const root=document.createElement('div');
 const hostile='\"<img src=x onerror=bad()> javascript:bad() &',q={key:hostile,provider:'codex',name:hostile+' name',rank:1,connected:false,windows:[]};
 root.innerHTML=V.quotaDetails(q,hostile);
 const choices=[{key:'first',provider:'codex',connected:true,state:'idle'},{key:'active',provider:'codex',connected:true,state:'active'}];
 for(const [choice,key] of [['first','first'],['active','active'],['codex','active'],['missing','first']])assert.equal(V.quotaChoice(choices,choice).key,key);
 assert.equal(V.quotaChoice([{...choices[0],connected:false}], 'codex').key,'first');assert.equal(V.quotaChoice([], 'missing'),undefined);
 const account=root.querySelector('[data-quota]');assert.equal(account.dataset.quota,hostile);assert.ok(account.textContent.includes(hostile));
 assert.equal(account.getAttribute('role'),'button');assert.equal(account.getAttribute('tabindex'),'0');assert.equal(account.getAttribute('aria-pressed'),'true');assert.equal(account.querySelector('img,[onerror]'),null);
 console.log('PASS home/usage-view, usage column order/model responses, graph search, quota summary/collapse identity; settings entry/submenu/late response, cache only on tab and late report ignored');
}
console.log('PASS page toolbar: actual route rendering, left/right controls on five screens, hidden design/settings/report, plain board/done titles, selected-project name only in option text, auto-start title, refresh and route round-trip');

await move('/compare');
assert.deepEqual($('content').querySelectorAll('th').map(n=>n.textContent),['비교','arm','쌍','진행','결과']);
assert.match($('content').textContent,/sample.*codex\/m.*2.*전체 4 \/ 완료 1.*1\/2/);
$('content').querySelector('tr[data-compare]').click();await flush();
assert.equal(run('route'),'/compare/report/sample');
const reportTable=name=>$('content').querySelector('[data-table="'+name+'"]');
assert.deepEqual(reportTable('compare-summary').querySelectorAll('th').map(n=>n.textContent),['arm','시도','passed','심판 pass','심판 blocking','r1 PASS','라운드 평균','질문','실패 종류','findings','원인 미해결']);
const summaryCells=reportTable('compare-summary').querySelectorAll('tbody td').map(n=>n.textContent);
assert.deepEqual(summaryCells,['a','2','1','1','3','1','1.5','2','gate_failed: 1','7','1/2']);
for(const text of ['AL-7/T-71','검토 2회차','16260','4.5m','claude/judge'])assert.ok($('content').textContent.includes(text),text);
assert.equal(reportTable('compare-cost').querySelector('tbody td[data-col="implement_uncached"]').textContent,'12000');
assert.equal(reportTable('compare-cost').querySelector('tbody td[data-col="implement_output"]').textContent,'3000');
assert.equal($('content').querySelector('img'),null);assert.ok($('content').textContent.includes('<img src=x onerror=bad> "'));
for(const [action,label] of [['goal-start','시작 중…'],['goal-stop','일시정지 중…']]) {
 run('state.goalPending='+JSON.stringify({goal:'g',action})+';paintCompare()');
 const b=$('content').querySelector('[data-action="'+action+'"]');assert.ok(b.hasAttribute('disabled'));assert.equal(b.getAttribute('aria-busy'),'true');assert.match(b.textContent,new RegExp(label));
}
run('state.goalPending=null');snapshot.judge={name:'Jev',status:'정상',url:'https://typesafe.invalid',today:{requests:1,input:2,output:3,cost:'$1'},month:{requests:2,input:4,output:6,cost:'$2'},all:{requests:3,input:6,output:9,cost:'$3'}};await move('/usage');
assert.equal($('judge-usage').querySelector('h3').textContent,'Jev');
for(const text of ['오늘 (UTC)','이번 달 (UTC)','전체','비용 (추정)'])assert.ok($('judge-usage').textContent.includes(text));
console.log('PASS comparison list/report headers, summary/cell formats, escaped source, row navigation/pending; Jev usage table');

{
 const root=document.createElement('div'),hostile='<img src=x onerror="bad"> \"',url='https://typesafe.invalid/?q=\" onclick=\"bad';
 const j={name:hostile,status:hostile,cap:hostile,url,today:{requests:1,input:2,output:3,cost:hostile},month:{requests:1,input:2,output:3,cost:hostile},all:{requests:1,input:2,output:3,cost:hostile}};
 for(const html of [V.judgeLine(j),V.judgeUsage(j)]){root.innerHTML=html;assert.equal(root.querySelector('img'),null);assert.equal(root.querySelector('[onclick]'),null);assert.ok(root.textContent.includes(hostile));assert.equal(root.querySelector('a').getAttribute('href'),url);assert.equal(root.querySelector('a').getAttribute('rel'),'noopener noreferrer');}
}

for(const [saved,theme,scheme] of [['dark','dark','dark'],['unknown-theme','light','light']]) {
 run(`remember('theme',${JSON.stringify(saved)})`);
 boot('http://fixture.invalid/tasks');await flush();
 assert.equal(document.documentElement.dataset.theme,theme,'stored theme '+saved);
 assert.equal(document.documentElement.dataset.scheme,scheme,'stored scheme '+saved);
}
run("applyTheme('paper-clay')");
assert.equal(document.documentElement.dataset.theme,'paper-clay');
assert.equal(document.documentElement.dataset.scheme,'light');
console.log('PASS theme startup: saved dark, unknown id defaults to light; paper-clay applies light scheme');

{
 const menu=$('theme-menu'),all=menu.querySelectorAll('.theme-card'),cards=all.filter(c=>!c.hasAttribute('data-custom')&&!c.hasAttribute('data-maker'));
 assert.equal(all.at(-1).hasAttribute('data-maker'),true);
 assert.equal(menu.getAttribute('for'),'theme');
 assert.equal($('theme').getAttribute('aria-label'),'테마');
 assert.equal(menu.tag==='wa-popover',true);
 assert.equal(menu.parent,document.body);
 menu.show();await flush();
 assert.equal(cards.length,28);
 assert.deepEqual(cards.map(card=>card.dataset.theme),V.themes.map(theme=>theme.id));
 assert.deepEqual(cards.map(card=>card.dataset.scheme),V.themes.map(theme=>theme.scheme));
 assert.deepEqual(cards.filter(card=>card.getAttribute('aria-pressed')==='true').map(card=>card.dataset.theme),['light']);
 for(const [type,id] of [['pointerover','emerald'],['focusin','paper-clay']]) {
  const card=cards.find(card=>card.dataset.theme===id),theme=V.themes.find(theme=>theme.id===id);
  card.focus();
  for(const fn of menu.handlers[type]||[])fn({target:card.querySelector('.theme-read')});
  assert.equal(document.documentElement.dataset.theme,id,type);
  assert.equal(document.documentElement.dataset.scheme,theme.scheme,type);
  assert.equal(run("localStorage.getItem('theme')"),'unknown-theme','preview must not save');
  assert.deepEqual(cards.filter(card=>card.getAttribute('aria-pressed')==='true').map(card=>card.dataset.theme),['light']);
  for(const fn of menu.handlers.pointerleave||[])fn({target:menu});
  assert.equal(document.documentElement.dataset.theme,'light');
  assert.equal(document.documentElement.dataset.scheme,'light');
  assert.equal(document.activeElement,card,'pointerleave must not move focus');
 }
 const dark=cards.find(card=>card.dataset.theme==='dark');
 for(const fn of menu.handlers.pointerover||[])fn({target:dark});
 dark.focus();
 menu.hide();await flush();
 assert.equal(document.documentElement.dataset.theme,'light');
 assert.equal(document.documentElement.dataset.scheme,'light');
 assert.equal(document.activeElement,$('theme'));
 menu.show();await flush();
 cards.find(card=>card.dataset.theme==='emerald').querySelector('.theme-read').click();await flush();
 assert.equal(run("localStorage.getItem('theme')"),'emerald');
 assert.equal(document.documentElement.dataset.theme,'emerald');
 assert.equal(document.documentElement.dataset.scheme,'dark');
 assert.equal(document.activeElement,$('theme'));
 assert.deepEqual(cards.filter(card=>card.getAttribute('aria-pressed')==='true').map(card=>card.dataset.theme),['emerald']);
 for(const fn of menu.handlers.focusin||[])fn({target:cards[0]});
 for(const fn of menu.handlers.pointerleave||[])fn({target:menu});
 assert.equal(document.documentElement.dataset.theme,'emerald','return to newly saved theme');
 assert.equal(document.documentElement.dataset.scheme,'dark');
 boot('http://fixture.invalid/tasks');await flush();
 assert.equal(document.documentElement.dataset.theme,'emerald');
 assert.equal(document.documentElement.dataset.scheme,'dark');
 assert.deepEqual($('theme-menu').querySelectorAll('[aria-pressed="true"]').map(card=>card.dataset.theme),['emerald']);
 console.log('PASS theme picker: 28 cards, delegated pointer/focus preview without saving, leave retains focus, close restores theme and opener focus, click persists selection across startup');
 const theme=$('theme'),toolbar=$('toolbar-menu'),picker=$('theme-menu'),focus=theme.focus;
 theme.bounds={width:28};run('foldTool($("theme"))');
 assert.equal(theme.parent,toolbar);
 theme.focus=function(options){if(toolbar.open)focus.call(this,options);};
 toolbar.show();await flush();theme.click();await flush();theme.focus();
 let prevented=false;
 for(const fn of toolbar.handlers.keydown||[])fn({key:'Escape',target:theme,preventDefault(){prevented=true;}});
 assert.equal(toolbar.open,true,'Esc with child open must not close parent');
 assert.equal(prevented,false,'leave child dismissal to native Esc');
 picker.hide();await flush();
 assert.equal(document.activeElement,theme);
 theme.click();await flush();$('content').focus();toolbar.hide();picker.hide();await flush();
 assert.equal(toolbar.open,true,'reopen parent before returning focus');
 assert.equal(document.activeElement,theme,'return focus to a visible theme button');
 assert.equal(document.documentElement.dataset.theme,'emerald');
 theme.focus=focus;run('resetToolbar()');
 console.log('PASS folded theme focus: Esc leaves parent open for native child dismissal; closing both reopens parent before focusing theme');
}
{
 const menu=$('toolbar-menu'),select=$('project-filter');
 select.bounds={width:120};run('foldTool($("project-filter"))');
 menu.show();await flush();select.open=true;await flush();
 const option=select.querySelector('wa-option');assert.ok(option);
 // WA owns option navigation and dismissal; test only the parent's boundary.
 for(const target of [select,option])for(const key of ['ArrowDown','ArrowUp','Home','End','Escape']) {
  target.focus();assert.equal(document.activeElement,target);
  const event={type:'keydown',key,bubbles:true,defaultPrevented:false,preventDefault(){this.defaultPrevented=true;},stopPropagation(){this.stopped=true;}};
  target.dispatchEvent(event);await flush();
  assert.equal(event.defaultPrevented,false,target.tag+' '+key+' must remain owned by the select');
  assert.notEqual(event.stopped,true,target.tag+' '+key+' must reach the select');
  assert.equal(document.activeElement,target,target.tag+' '+key+' must not move parent focus');
  assert.equal(menu.open,true,target.tag+' '+key+' must not dismiss the toolbar');
 }
 select.open=false;menu.hide();await flush();run('resetToolbar()');
 console.log('PASS folded select boundary: host and light-DOM option navigation/Escape remain child-owned without moving focus or closing the toolbar');
}
boot('http://fixture.invalid/tasks?project=B');await flush();
assert.equal($('page-create').hidden,false);assert.equal($('page-create').querySelector('wa-button').getAttribute('aria-label'),'Goal 추가');
console.log('PASS direct filtered board entry: Goal create appears for another project without waiting on the project list');

await checkViewportFrame();
await checkFloatingPanels();
await checkSurfaceReading();
async function checkSurfaceReading() {
 mediaDefaults.set('(hover: none), (pointer: coarse)',true);
 Object.assign(viewport,{width:390,height:240,offsetTop:0,offsetLeft:0,scale:1});
 boot('http://fixture.invalid/tasks');await flush();
 run(`state.quotas=Array.from({length:30},(_,i)=>({provider:'codex',key:'read-'+i,rank:i+1,name:'계정 '+i,connected:true,windows:[]}));state.quota='read-29';quotas();`);
 const menu=$('quota-menu'),list=$('quota-list'),summary=menu.querySelector('summary');
 const rows=list.querySelectorAll('[data-quota]'),last=rows.at(-1),before=writes.length;
 summary.bounds={left:0,right:28,top:200,bottom:228,width:28,height:28};
 // Model the browser's scroll clamp when a layout read enlarges this long list's visible box.
 const total=rows.length*40;let position=0;
 const height=()=>Math.min(total,360,parseFloat(list.style.getPropertyValue('--surface-room'))||viewport.height);
 const clamp=()=>{position=Math.max(0,Math.min(position,total-height()));};
 Object.defineProperty(list,'scrollTop',{configurable:true,get(){clamp();return position;},set(value){position=value;clamp();}});
 list.getBoundingClientRect=()=>{clamp();return {left:0,right:320,top:0,bottom:height(),width:320,height:height()};};
 menu.open=true;viewportEvent('resize');
 list.scrollTop=total-200;list.scrollLeft=12;last.focus({preventScroll:true});
 const top=list.scrollTop,left=list.scrollLeft;assert.ok(top>0);
 for(const type of ['resize','scroll']) {
  viewportEvent(type);
  assert.equal(list.scrollTop,top,'surface measurement lost the reading position on '+type);assert.equal(list.scrollLeft,left);
  assert.equal(list.querySelectorAll('[data-quota]').at(-1)===last,true);assert.equal(document.activeElement===last,true);
  assert.equal(run('state.quota'),'read-29');assert.equal(writes.length,before);
 }
 const contents=()=>({keys:list.querySelectorAll('[data-quota]').map(row=>row.dataset.quota),text:list.textContent,tips:list.querySelectorAll('[data-tip]').map(node=>node.dataset.tip)});
 const bounds=list.getBoundingClientRect;let measured=null;
 list.getBoundingClientRect=()=>{measured=contents();return bounds();};
 run(`
  const quotaReadFetch=fetch, quotaReadPaths=[];
  let quotaReadFails=false,quotaReadEmpty=false;
  fetch=async(path,options)=>{
   quotaReadPaths.push(path);
   if(new URL(path,location).pathname!=='/api/quotas')return quotaReadFetch(path,options);
   if(quotaReadFails)return {ok:false,status:503,text:async()=>JSON.stringify({error:'quota read unavailable'})};
   if(quotaReadEmpty)return {ok:true,status:200,json:async()=>state.quotas};
   return {ok:true,status:200,json:async()=>[
    ...state.quotas.map(row=>({...row,windows:[{label:'new window',used_percent:40}],error:'account query failed'})),
    {provider:'codex',key:'added',rank:31,name:'새 계정',connected:true,windows:[]},
    {provider:'codex',key:'disconnected',rank:32,name:'끊긴 계정',connected:false,windows:[]}
   ]};
  };
 `);
 for(const fails of [false,true]) {
  measured=null;run('quotaReadPaths.length=0;quotaReadFails='+fails);
  const reading=run('readPanels({project:currentProject(),tables:["quotas"]})');
  if(fails)await assert.rejects(reading,/quota read unavailable/);else await reading;
  await flush();
  assert.deepEqual(measured,contents(),'quota response must measure its final contents without a viewport event');
  assert.ok(list.querySelector('[data-quota="added"]'),'quota response did not add the account');
  assert.equal(list.querySelector('[data-quota="disconnected"]'),null);
  assert.ok(measured.tips.some(tip=>tip.includes(fails?'quota read unavailable':'account query failed')));assert.match(measured.text,/new window/);
  assert.equal(menu.open,true);assert.equal($('quota-menu').querySelector('summary'),summary);
  assert.equal(list.scrollTop,top);assert.equal(list.scrollLeft,left);
  assert.equal(document.activeElement.dataset.quota,'read-29');assert.equal(document.activeElement.isConnected,true);
  assert.equal(document.activeElement.getAttribute('aria-pressed'),'true');assert.equal(run('state.quota'),'read-29');
  assert.deepEqual(JSON.parse(run('JSON.stringify(quotaReadPaths)')),['/api/quotas']);assert.equal(writes.length,before);
 }
 run(`quotaReadEmpty=true;state.quotas=state.quotas.map(row=>({...row,connected:false}));state.quotaReadError='';state.quotaPending=0;state.snapshot.engine.state='running';quotas();`);
 let settingsLink=list.querySelector('a[href="/settings/accounts"]');assert.ok(settingsLink);settingsLink.focus({preventScroll:true});
 const emptyRows=run('JSON.stringify(state.quotas)');
 for(const fails of [true,false]) {
  const previous=settingsLink;run('quotaReadPaths.length=0;quotaReadFails='+fails);
  const reading=run('readPanels({project:currentProject(),tables:["quotas"]})');
  if(fails)await assert.rejects(reading,/quota read unavailable/);else await reading;
  await flush();settingsLink=list.querySelector('a[href="/settings/accounts"]');
  assert.notEqual(settingsLink,previous);assert.equal(previous.isConnected,false);assert.equal(settingsLink.isConnected,true);
  assert.equal(document.activeElement,settingsLink,'empty quota settings link lost focus after '+(fails?'failure':'success'));
  assert.equal(menu.open,true);assert.equal(run('JSON.stringify(state.quotas)'),emptyRows);
  assert.equal(!!list.querySelector('.quota-status')?.dataset.tip.includes('quota read unavailable'),fails);
  assert.deepEqual(JSON.parse(run('JSON.stringify(quotaReadPaths)')),['/api/quotas']);assert.equal(writes.length,before);
 }
 run('fetch=quotaReadFetch');
 menu.open=false;mediaDefaults.clear();
 console.log('PASS surface reading: viewport events and quota success/error responses measure final contents while retaining scroll, focused account and selection without extra requests or writes');
}
async function checkFloatingPanels() {
 mediaDefaults.set('(hover: none), (pointer: coarse)',true);
 Object.assign(viewport,{width:390,height:844,offsetTop:0,offsetLeft:0,scale:1});
 boot('http://fixture.invalid/tasks');await flush();
 const trigger=$('engine');trigger.click();await flush();
 const menu=$('engine-menu'),item=document.activeElement,route=run('location.href'),before=writes.length;
 assert.equal(menu.open,true);
 viewport.height=420;viewport.offsetTop=48;viewportEvent('resize');viewportEvent('scroll');
 assert.equal(menu.open,true);assert.equal(document.activeElement===item,true);
 assert.equal(run('location.href'),route);assert.equal(writes.length,before);
 const escape={type:'keydown',key:'Escape',target:item,defaultPrevented:false,preventDefault(){this.defaultPrevented=true;},stopPropagation(){}};
 menu.dispatchEvent(escape);dispatch('keydown',escape);
 assert.equal(escape.defaultPrevented,true);await flush();assert.equal(menu.open,false);assert.equal(document.activeElement===trigger,true);
 item.focus();assert.equal(document.activeElement===trigger,true,'a closed popover cannot take focus');
 trigger.click();await flush();$('content').click();await flush();
 assert.equal(menu.open,false);assert.equal(document.activeElement===trigger,true,'native outside dismissal returns to the trigger');
 const filter=$('content').querySelector('[data-column-filter]');filter.click();await flush();
 const input=run('state.columnMenu.input');input.value='Alpha';input.selectionStart=1;input.selectionEnd=3;
 const surface=run('state.columnMenu.root'),bounds=surface.getBoundingClientRect;
 let measured=surface.querySelectorAll('[data-column-value]').map(n=>n.dataset.columnValue);
 surface.getBoundingClientRect=()=>{measured=surface.querySelectorAll('[data-column-value]').map(n=>n.dataset.columnValue);return bounds.call(surface);};
 dispatch('input',{target:input});input.focus();
 assert.deepEqual(measured,surface.querySelectorAll('[data-column-value]').map(n=>n.dataset.columnValue),'filter placement measured the previous result list');
 viewport.width=844;viewport.height=390;viewport.offsetTop=0;viewportEvent('resize');
 assert.equal(run('state.columnMenu.input')===input,true);assert.equal(input.value,'Alpha');
 assert.equal(input.selectionStart,1);assert.equal(input.selectionEnd,3);assert.equal(document.activeElement===input,true);assert.equal(writes.length,before);
 dispatch('keydown',{key:'ArrowDown',target:input,preventDefault(){}});dispatch('keydown',{key:'Enter',target:input,preventDefault(){}});
 assert.equal(run('state.tableOrders.board.filters.goal.size'),1,'the still-open filter selects its original Goal after rotation');
 dispatch('keydown',{key:'Escape',target:input,preventDefault(){}});
 assert.equal(run('state.columnMenu'),null);assert.equal(document.activeElement===filter,true);
 input.focus();assert.equal(document.activeElement===filter,true,'removed filter input cannot take focus');
 const overflow=document.createElement('table');overflow.innerHTML='<tbody><tr><td data-col="actions">'+V.smallButton('A')+V.smallButton('B','disabled')+V.smallButton('C')+'</td></tr></tbody>';$('content').append(overflow);await flush();
 const more=overflow.querySelector('.row-more'),rowMenu=more.querySelector('[popover]'),rowTrigger=more.querySelector('button');
 assert.deepEqual(rowMenu.querySelectorAll('wa-button').map(node=>node.textContent),['B','C'],'common hosts must enter row overflow in DOM order');
 rowTrigger.click();await flush();const enabled=rowMenu.querySelectorAll('wa-button')[1];assert.equal(document.activeElement,enabled,'row menu skips disabled hosts');
 enabled.click();assert.equal(rowMenu.matches(':popover-open'),false);assert.equal(document.activeElement,rowTrigger);overflow.remove();
 mediaDefaults.clear();
 console.log('PASS floating panels: open engine/filter viewport changes retain focus, input selection and target without writes; Escape/native outside dismissal restore opener and closed inputs cannot focus');
}
async function checkViewportFrame() {
 mediaDefaults.set('(hover: none), (pointer: coarse)',true);
 mediaDefaults.set('(width < 689px)',true);
 boot('http://fixture.invalid/tasks?project=A&q=Alpha');await flush();
 const path=()=>run('location.pathname+location.search');
 const search=$('search');
 assert.equal($('bottom-tabs').parent===$('workspace'),true,'the bottom nav belongs to the phone column');
 search.value='Alpha';search.selectionStart=2;search.selectionEnd=4;search.focus();
 const before=path(),writesBefore=writes.length;
 const stillThere=(label)=>{
  assert.equal(path(),before,label+' must not route');
  assert.equal($('search')===search,true,label+' must keep the input node');
  assert.equal(search.value,'Alpha',label+' must keep the typed text');
  assert.equal(search.selectionStart,2,label+' must keep the input selection');assert.equal(search.selectionEnd,4);
  assert.equal(document.activeElement===search,true,label+' must keep the input focus');
  assert.equal(run('state.query'),'Alpha',label+' must keep the search state');
  assert.equal(writes.length,writesBefore,label+' must not write');
 };
 viewport.height=520;viewport.offsetTop=40;viewportEvent('resize');stillThere('a visible-viewport resize');
 viewportEvent('scroll');stillThere('a visible-viewport scroll');
 for(const bad of [()=>{viewport.height=-1;},()=>{viewport.height=0;},()=>{viewport.height=NaN;},()=>{viewport.scale=2;},()=>{viewport.offsetTop=-3;},()=>{viewport.width=0;}]) {
  Object.assign(viewport,{width:390,height:704,offsetTop:0,scale:1});bad();
  viewportEvent('resize');stillThere('an invalid measurement '+JSON.stringify({...viewport}));
 }
 Object.assign(viewport,{width:390,height:660,offsetTop:0,scale:1});viewportEvent('resize');stillThere('a further valid measurement');
 run('delete window.visualViewport');viewportEvent('resize');stillThere('a missing visible-viewport API');
 stillThere('the whole viewport sequence');

 boot('http://fixture.invalid/tasks?project=A&q=Alpha');await flush();
 const input=$('search'),menu=$('toolbar-menu');
 input.value='Alpha';input.selectionStart=1;input.selectionEnd=3;
 input.focus();dispatch('focusin',{target:input});
 assert.equal($('bottom-tabs').parent===menu,true,'the folded nav belongs to the header menu');
 assert.equal($('bottom-tabs').querySelectorAll('a').length,4);
 assert.equal($('toolbar-more').hidden,false);
 assert.equal(document.activeElement===input,true,'folding must not move focus off the editing input');
 assert.equal(input.selectionStart,1,'folding must not touch the editing selection');assert.equal(input.selectionEnd,3);
 const writesAtFold=writes.length;
 dispatch('pointerdown',{target:$('content')});
 dispatch('focusout',{target:input});
 assert.equal($('bottom-tabs').parent===$('workspace'),true,'an unrelated press does not keep the fold');
 input.focus();dispatch('focusin',{target:input});
 // Safari does not focus a pressed button, so a press and a focus end without a target must both keep the fold.
 dispatch('pointerdown',{target:$('toolbar-more')});
 dispatch('focusout',{target:input});
 assert.equal($('bottom-tabs').parent===menu,true,'pressing the header trigger keeps the folded links before the menu opens');
 assert.equal($('toolbar-more').hidden,false,'the trigger stays reachable through the press');
 $('toolbar-more').click();await flush();
 assert.equal(menu.open,true);
 assert.equal($('bottom-tabs').parent===menu,true,'the menu the press opened still holds the folded links');
 const link=$('bottom-tabs').querySelector('a[href="/done"]');
 dispatch('focusout',{target:input,relatedTarget:link});
 assert.equal($('bottom-tabs').parent===menu,true,'focus moving into the header menu keeps the fold');
 link.click();await flush();
 assert.equal(run('location.pathname'),'/done','the folded nav link must reach its own screen');
 assert.equal(document.body.dataset.screen,'done');
 assert.equal($('title').textContent,'작업 이력');
 assert.equal($('bottom-tabs').parent===$('workspace'),true,'following the folded link returns the original nav');
 assert.equal($('bottom-tabs').querySelector('a[href="/done"]').classList.contains('active'),true);
 assert.equal(menu.open,false);
 assert.equal($('toolbar-more').hidden,true,'ending the fold releases the header menu button');
 assert.equal(writes.length,writesAtFold,'the folded nav link must not write');

 const area=document.createElement('textarea');$('content').append(area);
 area.value='draft';area.selectionStart=1;area.selectionEnd=4;
 area.focus();dispatch('focusin',{target:area});
 assert.equal($('bottom-tabs').parent===menu,true,'a textarea is an editable field');
 mediaChange('(width < 689px)',false);await flush();
 assert.equal($('bottom-tabs').parent===$('workspace'),true,'widening past the phone width restores the nav');
 mediaChange('(width < 689px)',true);await flush();
 assert.equal($('bottom-tabs').parent===menu,true,'narrowing back with the same edit focus folds the nav again');
 assert.equal(document.activeElement===area,true,'the width change must keep the editing focus');
 assert.equal(area.value,'draft');assert.equal(area.selectionStart,1);assert.equal(area.selectionEnd,4);
 assert.equal(writes.length,writesAtFold,'the width change must not write');
 dispatch('focusout',{target:area});
 assert.equal($('bottom-tabs').parent===$('workspace'),true,'ending the edit restores the original nav');
 area.remove();
 const controls=[['range',(()=>{const n=document.createElement('input');n.setAttribute('type','range');return n;})()],['checkbox',(()=>{const n=document.createElement('input');n.setAttribute('type','checkbox');return n;})()],['readonly',(()=>{const n=document.createElement('input');n.setAttribute('readonly','');return n;})()]];
 for(const [name,node] of controls) {
  $('content').append(node);node.focus();dispatch('focusin',{target:node});
  assert.equal($('bottom-tabs').parent===$('workspace'),true,name+' focus must not fold the nav');
  mediaChange('(width < 689px)',false);mediaChange('(width < 689px)',true);
  assert.equal($('bottom-tabs').parent===$('workspace'),true,name+' focus must not fold the nav after a width change');
  dispatch('focusout',{target:node});node.remove();
 }
 mediaDefaults.clear();
 console.log('PASS viewport frame: measurement, scroll, invalid values and a missing visible-viewport API keep the route, search, input node/selection/focus and write nothing; an editable focus folds the same nav into the header menu, a width change re-decides the fold from that focus, its link reaches the same screen and the original nav returns');
}
