// Real shipped modules + HTTP + Chromium DOM, temporary projects and profiles.
import assert from 'node:assert/strict';
import {spawn} from 'node:child_process';
import {createServer,request} from 'node:http';
import {join} from 'node:path';
const origin=new URL(process.argv[2]),profile=process.argv[3],source=process.argv[4],mode=process.argv[5]||'task';
let receive,width;
async function browser() {
 const args=['--headless','--disable-gpu','--no-sandbox','--no-first-run','--no-default-browser-check','--disable-background-networking','--disable-sync','--force-device-scale-factor=1','--window-size=1600,1100','--user-data-dir='+join(profile,String(width)),`http://127.0.0.1:${proxy.address().port}/fixture-host`];
 for(const name of ['chromium','chromium-browser','google-chrome','chrome','C:/Program Files/Google/Chrome/Application/chrome.exe','msedge','C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe']) {
  const child=spawn(name,args,{stdio:['ignore','pipe','pipe']});
  const result=await new Promise((resolve,reject)=>{
   let stderr='',reported;const timer=setTimeout(()=>{child.kill();reject(new Error('Browser timeout: '+stderr));},mode==='reads'?540000:135000);
   receive=value=>{reported=value;child.kill();};
   child.stderr.on('data',data=>stderr+=data);
   child.once('error',error=>{clearTimeout(timer);error.code==='ENOENT'?resolve(null):reject(error);});
   child.once('close',code=>{clearTimeout(timer);reported?resolve(reported):reject(new Error('Browser exited '+code+': '+stderr));});
  });
  if(!result)continue;
  assert.equal(result.status,'pass',result.error);assert.equal(result.viewport,width);
  console.log('Actual DOM PASS',name,JSON.stringify(result));return;
 }
 throw new Error('Required Chromium/Edge browser not found');
}
async function checkDOM(source,width) {
 const frame=document.querySelector('iframe'),w=()=>frame.contentWindow,d=()=>frame.contentDocument;
 const $=s=>d().querySelector(s),all=s=>[...d().querySelectorAll(s)];
 const check=(v,message)=>{if(!v)throw new Error(message);};
 const wait=async predicate=>{for(let n=0;n<1500;n++){if(predicate())return;await new Promise(r=>setTimeout(r,20));}throw new Error('Timeout '+predicate);};
 const row=id=>$('tr[data-task="'+source+'/'+id+'"]');
 const button=id=>row(id)?.querySelector('[data-action="task-execution"]');
 const reads=[],writes=[];let hold=null,release,fail=false,taskHold='',taskRelease=null,taskFail='';
 await wait(()=>button('g/b'));
 const original=w().fetch;
 const timeout=w().setTimeout.bind(w());
 w().setTimeout=(fn,ms,...args)=>{check(ms!==1000,'Task control started a one-second polling timer');return timeout(fn,ms,...args);};
 w().fetch=async(path,options={})=>{
  reads.push(path);
  if(taskFail && String(path).includes('/api/task/'+taskFail+'?')){taskFail='';return new (w().Response)('task unavailable',{status:503});}
  if(taskHold && String(path).includes('/api/task/'+taskHold+'?')){taskHold='';await new Promise(resolve=>{taskRelease=resolve;});}
  if(fail && options.method==='POST' && path.startsWith('/execution')){fail=false;const body=JSON.parse(options.body);body.expected_generation--;options={...options,body:JSON.stringify(body)};}
  const response=await original(path,options);
  if(options.method==='POST' && path.startsWith('/execution')) {
   writes.push({path,body:JSON.parse(options.body)});
   if(hold)await new Promise(resolve=>{release=resolve;hold=null;});
  }
  return response;
 };
 function action(id,want,disabled=false) {
  const b=button(id);check(b,'missing button '+id);check(b.dataset.executionAction===want,'wrong action '+id);check(b.disabled===disabled,'disabled '+id);
  check(b.getAttribute('aria-label').includes(row(id).querySelector('td[data-col="id"]').textContent.trim()),'missing target name '+id);
 }
 for(const [id,want,disabled] of [['matrix/pauseoff','start'],['matrix/pauseon','stop'],['g/a','start'],['matrix/readyon','stop'],['g/b','start'],['matrix/pendingon','stop'],['matrix/stopping','start',true]])action(id,want,!!disabled);
 check(!row('matrix/blocked').querySelector('.blocked-mark'),'grouped row repeats blocked state');
 check(row('matrix/blocked').getAttribute('aria-label').includes('막힘'),'blocked accessible state missing');
 check(!button('matrix/blocked'),'blocked row exposes unavailable start');
 for(const b of all('#board .execution-icon')){const box=b.getBoundingClientRect();check(box.width===24&&box.height===24,'row action must be 24px: '+box.width+'×'+box.height);}
 check(row('matrix/pauseoff').closest('tbody') && !row('matrix/pauseoff').hidden,'paused task omitted');
 check(button('matrix/stopping').getAttribute('aria-label').includes('일시정지 중'),'stopping labeled completed');
 check(row('matrix/stopping').getBoundingClientRect().height===36,'disabled reason expanded stopping row');
 const reason=row('matrix/stopping').querySelector('.row-actions small');check(reason&&reason.textContent==='일시정지 확인 대기'&&reason.scrollHeight===reason.clientHeight,'disabled row reason missing or wraps');
 check(!all('[data-action="run-until"]').length,'until remains in contract 1');
 check(!all('#engine-actions [data-action^="run-"]').length,'old global run control remains');
 const table=$('#board'),wrap=table.closest('.table-scroll');
 const handle=table.querySelector('[data-size="stage"]');handle.focus();
 handle.dispatchEvent(new (w().KeyboardEvent)('keydown',{key:'ArrowRight',bubbles:true}));
 handle.dispatchEvent(new (w().KeyboardEvent)('keyup',{key:'ArrowRight',bubbles:true}));
 const saved=w().localStorage.getItem('theora.table.board');
 let column=table.querySelector('col[data-col="stage"]').getAttribute('width');
 const scrollWidth=wrap.scrollWidth,clientWidth=wrap.clientWidth;
 if(width<570){check(scrollWidth>clientWidth,'narrow table does not preserve columns');wrap.scrollLeft=scrollWidth;check(wrap.scrollLeft>0,'narrow table cannot scroll');}
 check(saved,'column width not saved');
 const target=row('g/b');target.focus();target.dispatchEvent(new (w().KeyboardEvent)('keydown',{key:'Enter',bubbles:true}));
 await wait(()=>$('#detail-facts h2'));
 $('#detail [data-detail-tab="task"]').click();
 await wait(()=>$('.execution-range'));
 check($('.execution-range').textContent.includes('first'),'prerequisite missing from start scope');
 const dep=$('.execution-range [data-task]');dep.focus();check(d().activeElement===dep,'keyboard prerequisite link unreachable');
 check(dep.dataset.task===source+'/g/a','prerequisite source lost');
 dep.dispatchEvent(new (w().PointerEvent)('pointerdown',{pointerType:'touch',bubbles:true}));dep.click();
 await wait(()=>$('#detail-facts h2')?.textContent.includes('first'));
 $('#close-detail').click();
 // The 220px sidebar leaves a smaller split at 1024px. Let the existing
 // table sizing observer fit that area before measuring command stability.
 await new Promise(resolve=>w().requestAnimationFrame(()=>w().requestAnimationFrame(resolve)));
 column=table.querySelector('col[data-col="stage"]').getAttribute('width');
 // Native button semantics with synthetic keyboard/click and touch/click events.
 const start=button('g/b');start.scrollIntoView({block:'center',inline:'center'});start.focus();
 check(d().activeElement===start && w().getComputedStyle(start).outlineStyle!=='none','button focus invisible');
 const box=start.getBoundingClientRect();check(box.width===24 && box.height===24 && box.left>=0 && box.right<=w().innerWidth,'start button is clipped or unreachable');
 start.dispatchEvent(new (w().KeyboardEvent)('keydown',{key:'Enter',bubbles:true}));start.click();
 await wait(()=>button('g/b')?.dataset.executionAction==='stop'&&!button('g/b').disabled);
 check($('#detail').hidden,'Task command also opened row');
 check(writes.length===1 && writes[0].body.project===source && new URL(writes[0].path,w().location).searchParams.get('project')===source,'command source mismatch');
 check(writes[0].body.scope==='task' && writes[0].body.target==='g/b' && Number.isInteger(writes[0].body.expected_generation),'command target/generation mismatch');
 check(button('g/a').dataset.executionAction==='stop','start did not select prerequisite');
 check($('#board')===table && table.querySelector('col[data-col="stage"]').getAttribute('width')===column && w().localStorage.getItem('theora.table.board')===saved,'command reset table widths');
 const stop=button('g/b');stop.dispatchEvent(new (w().PointerEvent)('pointerdown',{pointerType:'touch',bubbles:true}));stop.click();
 await wait(()=>button('g/b')?.dataset.executionAction==='start'&&!button('g/b').disabled);
 check(button('g/a').dataset.executionAction==='stop','Task stop deselected prerequisite');
 for(const id of ['matrix/pauseon','matrix/readyon','matrix/pendingon']) {
  button(id).click();await wait(()=>button(id)?.dataset.executionAction==='start'&&!button(id).disabled);
  check($('#detail').hidden,'selected waiting task stop opened a detail');
 }
 // A stopping reply keeps only that Task disabled; completion arrives by SSE.
 button('matrix/active').click();
 await wait(()=>button('matrix/active')?.disabled && button('matrix/active').getAttribute('aria-label').includes('일시정지 중'));
 check(button('matrix/active').getAttribute('aria-label').includes('일시정지'),'missing stop progress');
 check(!button('g/b').disabled,'stopping one Task disabled another Task');
 check(!reads.some(p=>p.startsWith('/api/task/matrix/active?project='+source)),'stop re-read its target');
 await original('/fixture/finish');
 await wait(()=>!button('matrix/active')?.disabled && button('matrix/active')?.dataset.executionAction==='start');
 check(row('matrix/active').textContent.includes('일시정지'),'actual stop did not display paused');
 // Failure stays beside the target through fresh snapshots, not a global success.
 fail=true;button('matrix/pauseoff').click();
 await wait(()=>row('matrix/pauseoff')?.querySelector('.error-text')&&!button('matrix/pauseoff').disabled);
 check(button('matrix/pauseoff').dataset.executionAction==='start','failed generation request changed selection');
 button('matrix/pauseoff').click();await wait(()=>button('matrix/pauseoff')?.dataset.executionAction==='stop'&&!button('matrix/pauseoff').disabled);
 check(row('matrix/pauseoff').textContent.includes('일시정지'),'selected paused task shown as running');
 button('matrix/pauseoff').click();await wait(()=>button('matrix/pauseoff')?.dataset.executionAction==='start'&&!button('matrix/pauseoff').disabled);
 // Delay an already-consumed command reply, navigate away to another source,
 // and ensure it cannot render its reply snapshot or error into that source.
 const beforeDelay=writes.length;hold=true;button('g/b').click();await wait(()=>release);
 const projects=await (await original('/api/projects')).json(),other=projects.projects.find(p=>p.id!==source).id;
 const link=all('#project-list a').find(a=>new URL(a.href).searchParams.get('project')===other);link.click();
 await wait(()=>$('tr[data-task="'+other+'/g/b"]'));
 release();await wait(()=>writes.length===beforeDelay+1);await new Promise(r=>setTimeout(r,200));
 check($('#project-filter').value===other && !row('g/b'),'late reply overwrote new source');
 const otherData=await (await original('/api/project-board?project='+other)).json();
 check(otherData.tasks.find(t=>t.goal==='g'&&t.id==='a').execution.selected===false,'command changed other project');
 // Return and remove only b again, leaving the prerequisite selected.
 all('#project-list a').find(a=>new URL(a.href).searchParams.get('project')===source).click();
 await wait(()=>button('g/b')?.dataset.executionAction==='stop'&&!button('g/b').disabled);button('g/b').click();
 await wait(()=>button('g/b')?.dataset.executionAction==='start'&&!button('g/b').disabled);
 $('[data-board-view="goals"]').click();await wait(()=>$('#goal-board tr[data-task]'));
 const done=row('g/done');check(done && !done.querySelector('[data-action="task-execution"]'),'done has a command');
 done.click();await wait(()=>$('#detail-facts h2'));
 check(!$('#detail-actions [data-action="task-execution"]')&&!$('#detail-facts [data-action="task-execution"]'),'done detail has a command');
 $('#close-detail').click();
 row('g/b').click();
 await wait(()=>$('#detail-actions [data-action="task-execution"]')?.dataset.executionKey===source+'/g/b');
 const writesBefore=writes.length;
 taskHold='g/a';
 row('g/a').click();
 await wait(()=>typeof taskRelease==='function');
 check(!$('#detail-actions [data-action="task-execution"]'),'previous command stayed during delayed read');
 taskRelease();
 await wait(()=>$('#detail-actions [data-action="task-execution"]')?.dataset.executionKey===source+'/g/a');
 const readsBefore=reads.length;
 taskFail='g/b';
 row('g/b').click();
 await wait(()=>reads.length>readsBefore && $('#toasts')?.textContent.includes('503'));
 check(!$('#detail-actions [data-action="task-execution"]'),'failed read restored a command');
 check(writes.length===writesBefore,'stale detail command was sent');
 $('#close-detail').click();
 // Graph nodes keep their original detail route; action stays in that detail.
 $('[data-board-view="graph"]').click();await wait(()=>$('.graph-node[data-task="'+source+'/g/b"]'));
 $('.graph-node[data-task="'+source+'/g/b"]').dispatchEvent(new (w().KeyboardEvent)('keydown',{key:'Enter',bubbles:true}));
 await wait(()=>$('#detail-actions [data-action="task-execution"]'));
 check($('#detail-actions [data-action="task-execution"]').dataset.executionKey===source+'/g/b','graph detail lost command source');
 check(!all('[data-action="run-until"]').length,'until reappeared in detail');
 return {width,source,commands:writes,prerequisite:'g/a',pausedVisible:true,keyboardAndTouch:'synthetic DOM events; native buttons',columnWidth:column,scrollWidth,clientWidth};
}
async function checkBulkDOM(source,width) {
 const frame=document.querySelector('iframe'),w=()=>frame.contentWindow,d=()=>frame.contentDocument;
 const $=s=>d().querySelector(s),all=s=>[...d().querySelectorAll(s)];
 const check=(v,message)=>{if(!v)throw new Error(message);};
 const wait=async predicate=>{for(let n=0;n<1500;n++){if(predicate())return;await new Promise(r=>setTimeout(r,20));}throw new Error('Timeout '+predicate);};
 const bulk=(root,action)=>$(root+' [data-action="bulk-execution"][data-execution-action="'+action+'"]');
 const task=id=>$('tr[data-task="'+source+'/'+id+'"] [data-action="task-execution"]');
 const project=action=>bulk('#project-operations',action);
 const data=async()=>await (await original('/api/project-board?project='+source)).json();
 const selected=(data,id)=>data.goal_tasks.find(t=>t.goal+'/'+t.id===id)?.execution.selected;
 const writes=[],reads=[];let fail=false,hold=false,release;
 await wait(()=>project('start'));
 const original=w().fetch;
 const timeout=w().setTimeout.bind(w());
 w().setTimeout=(fn,ms,...args)=>{check(ms!==1000,'Bulk control started a one-second polling timer');return timeout(fn,ms,...args);};
 w().fetch=async(path,options={})=>{
  reads.push(path);
  if(fail && options.method==='POST' && path.startsWith('/execution')){fail=false;const body=JSON.parse(options.body);body.expected_generation--;options={...options,body:JSON.stringify(body)};}
  const response=await original(path,options);
  if(options.method==='POST' && path.startsWith('/execution')){writes.push({path,body:JSON.parse(options.body)});if(hold)await new Promise(r=>{release=r;hold=false;});}
  return response;
 };
 async function click(button) {
  check(button && !button.disabled,'bulk button unavailable');
  const menu=$('#toolbar-menu');
  if(button.closest('#toolbar-menu')&&!menu.matches(':popover-open')){$('#toolbar-more').click();await wait(()=>menu.matches(':popover-open'));}
  if(!button.closest('#toolbar-menu')&&menu.matches(':popover-open')){menu.hidePopover();await wait(()=>!menu.matches(':popover-open'));}
  const rowMenu=button.closest('.row-menu');
  if(rowMenu&&!rowMenu.matches(':popover-open')){rowMenu.parentElement.querySelector('button').click();await wait(()=>rowMenu.matches(':popover-open'));}
  button.scrollIntoView({block:'center',inline:'center'});button.focus();
  check(d().activeElement===button && w().getComputedStyle(button).outlineStyle!=='none','bulk focus invisible');
  const box=button.getBoundingClientRect();check(box.left>=0 && box.right<=w().innerWidth && box.height>=24,'bulk button clipped '+JSON.stringify(box.toJSON()));
  const name=button.getAttribute('aria-label');check(name.includes(button.textContent.trim()),'accessible action missing');
  button.dispatchEvent(new (w().PointerEvent)('pointerdown',{pointerType:'touch',bubbles:true}));
  button.dispatchEvent(new (w().KeyboardEvent)('keydown',{key:'Enter',bubbles:true}));button.click();
   if(button.dataset.action==='bulk-execution' && button.dataset.executionAction!=='auto'){await wait(()=>$('dialog[open]'));check($('dialog[open]').textContent.includes('미완료 Task 전체를')&&!/Task \d+개/.test($('dialog[open]').textContent),'bulk sentence must describe unfiltered scope');$('dialog[open] [data-action="confirm-ok"]').click();}
 }
 const idle=()=>project('start')&&!project('start').disabled;
 const row=id=>$('tr[data-task="'+source+'/'+id+'"]');
 const projects=await (await original('/api/projects')).json(),p=projects.projects.find(p=>p.id===source),other=projects.projects.find(p=>p.id!==source).id;
 check(!$('#project-operations').textContent.includes(p.name) && $('#title').textContent==='Task 보드','project name repeated outside selector');
 check(project('start').getAttribute('aria-label').includes(p.name),'operations target name missing');
 check(project('auto').textContent.includes('OFF') && project('auto').title.includes('새 등록만'),'auto default/meaning missing');
 check($('#project-operations').closest('#toolbar-right,#toolbar-menu') && $('#search').parentElement===$('#toolbar-left') && $('#filters')===$('header'),'operations must stay in unified toolbar or its menu');
 function wideHeader() {
  if(width<1024)return;
  const header=$('header').getBoundingClientRect();
  check(!$('#project-operations>strong') && project('auto').title.includes('기존 작업 소급 시작 안 함'),'project name or auto-start explanation');
  const boxes=all('#toolbar-left,#toolbar-right').map(el=>el.getBoundingClientRect()).filter(r=>r.width>0);
  check(header.height===40 && Math.max(...boxes.map(r=>r.top))<Math.min(...boxes.map(r=>r.bottom)),'selected contract 1 project header must be one row: '+header.height);
  for(const box of boxes)check(box.left>=header.left && box.right<=header.right,'wide header control clipped');
 }
 wideHeader();$('#collapse').click();wideHeader();$('#collapse').click();wideHeader();
 const selectedHeaderHeight=$('header').getBoundingClientRect().height;
 // Search hides rows, never narrows the command snapshot scope.
 $('#search').value='second';$('#search').dispatchEvent(new (w().Event)('input',{bubbles:true}));
 await wait(()=>row('g/b')&&!row('g/a'));
 await click(project('start'));await wait(()=>idle() && task('g/b')?.dataset.executionAction==='stop');
 check(!row('other/a'),'search did not hide unrelated Goal');
 let snapshot=await data();check(selected(snapshot,'other/a') && selected(snapshot,'matrix/pauseoff'),'search narrowed project start');
 check(writes[0].body.scope==='project' && writes[0].body.target==='' && !('q' in writes[0].body),'project request uses filtered rows');
 $('#search').value='';$('#search').dispatchEvent(new (w().Event)('input',{bubbles:true}));await wait(()=>task('matrix/pauseoff'));
 // A paused task can be stopped alone, then selected by another full start
 // while other tasks are still selected/running. The two bulk buttons remain.
 await click(task('matrix/pauseoff'));await wait(()=>task('matrix/pauseoff')?.dataset.executionAction==='start'&&!task('matrix/pauseoff').disabled);
 await click(project('start'));await wait(()=>idle() && task('matrix/pauseoff')?.dataset.executionAction==='stop');
 check(row('matrix/pauseoff').textContent.includes('일시정지'),'selected paused inflated to running');
 await click(project('auto'));await wait(()=>idle() && project('auto').textContent.includes('ON'));
 check(writes.at(-1).body.enabled===true,'auto request lost enabled');
 await click(project('stop'));await wait(()=>idle() && project('auto').textContent.includes('OFF') && task('matrix/active')?.disabled);
 check(project('stop').getAttribute('aria-busy')!=='true','bulk command waited for individual Tasks to stop');
 check(!task('g/b').disabled,'bulk shutdown disabled an idle Task');
 await original('/fixture/finish');await wait(()=>idle() && project('auto').textContent.includes('OFF'));
 snapshot=await data();check(snapshot.execution[source].auto_start===false && snapshot.goal_tasks.filter(t=>!t.goal.startsWith('theora-')).every(t=>!t.execution.selected),'project stop did not clear auto/selection');
 // Existing Goal headings and Goal detail each expose separate start/stop.
 $('[data-board-view="goals"]').click();await wait(()=>$('#goal-board'));
 const heading='[data-goal-group="'+source+'/g"]';
 const goalRoot=()=>$(heading)?.closest('.goal-group-actions');
 const goal=action=>goalRoot()?.querySelector('[data-execution-action="'+action+'"]');
 await wait(()=>goal('start'));
 await click(goal('start'));await wait(()=>idle()&&!goal('start').disabled && task('g/b')?.dataset.executionAction==='stop');
 check($('#detail').hidden && !$(heading).closest('tr').nextElementSibling.hidden,'Goal command folded/opened a row');
 check(writes.at(-1).body.scope==='goal' && writes.at(-1).body.target==='g','Goal heading target lost');
 row('g/b').click();await wait(()=>$('#detail-facts h2'));$('#detail [data-detail-tab="goal"]').click();
 await wait(()=>bulk('#goal-data','stop'));
 await click(bulk('#goal-data','stop'));await wait(()=>!bulk('#goal-data','stop').disabled && task('g/b')?.dataset.executionAction==='start');
 check(bulk('#goal-data','start').getAttribute('aria-label').includes(p.name),'Goal detail source missing');
 $('#close-detail').click();
 // Failures remain beside the matching control, including after a new read.
 fail=true;await click(project('start'));await wait(()=>idle() && $('#project-operations .error-text'));
 check(!selected(await data(),'g/b'),'failed request selected rows');
 await click(project('start'));await wait(()=>idle() && !$('#project-operations .error-text'));
 // Delayed consumed response must never redraw or command the other source.
 hold=true;await click(goal('stop'));await wait(()=>release);
 all('#project-list a').find(a=>new URL(a.href).searchParams.get('project')===other).click();
 await wait(()=>$('#project-filter').value===other && project('start'));
 release();await new Promise(r=>setTimeout(r,250));
 check($('#project-filter').value===other && !row('g/b'),'late bulk response overwrote source');
 const otherData=await (await original('/api/project-board?project='+other)).json();check(!selected(otherData,'g/a'),'bulk changed other project');
 // All-projects query and comparison have no anonymous project-wide buttons.
 $('#project-filter').value='';$('#project-filter').dispatchEvent(new (w().Event)('change',{bubbles:true}));
 await wait(()=>$('#project-filter').value==='' && $('#project-operations').hidden && !all('#project-operations [data-action="bulk-execution"]').length);
 check(!all('#engine-actions [data-action="bulk-execution"]').length,'anonymous global action');
 all('#sidebar nav a').find(a=>new URL(a.href).pathname==='/compare').click();await wait(()=>d().body.dataset.screen==='compare');
 check($('#project-operations').hidden && !all('[data-action="bulk-execution"]').length,'comparison gained project controls');
 const compareChecks=await checkCompareDOM(w,d);
 all('#sidebar nav a').find(a=>new URL(a.href).pathname==='/projects').click();await wait(()=>$('.bulk-project-table'));
 if($('#content-wrap').inert){$('[data-page-back]').click();await wait(()=>!$('#content-wrap').inert);}
 check(!$('#area-error') && $('#content-wrap').getBoundingClientRect().width>0,'previous screen error must not follow navigation: area='+$('#area-error')?.textContent+' width='+$('#content-wrap').getBoundingClientRect().width);
 const listButton=action=>$('.project-table [data-execution-source="'+source+'"][data-execution-action="'+action+'"]');
 check(all('.project-table [data-execution-action="start"]').length===2,'project row controls missing');
 await click(listButton('start'));await wait(()=>listButton('start') && !listButton('start').disabled);
 check(writes.at(-1).body.project===source && writes.at(-1).body.scope==='project','project row source lost');
 await click(listButton('stop'));await wait(()=>listButton('stop') && !listButton('stop').disabled);
 check((await data()).execution[source].auto_start===false,'list stop left auto on');
 // Contract 0 source still renders the old Goal UI without new controls.
 await original('/fixture/zero');all('#project-list a').find(a=>new URL(a.href).searchParams.get('project')===source).click();
 await wait(()=>$('#project-filter').value===source && $('#goal-board') && $('#project-operations').hidden);
 check($('#project-operations').hidden && !all('[data-action="bulk-execution"]').length,'contract 0 UI changed');
 await original('/fixture/reset');
 $('[data-board-view="status"]').click();await wait(()=>project('start') && task('g/a'));
 // Leave the bulk-started Goal for Go's real Git + fake-provider admission.
 await click(project('stop'));await wait(()=>project('stop')?.disabled);await original('/fixture/finish');await wait(idle);
 $('[data-board-view="goals"]').click();await wait(()=>goal('start'));
 await click(goal('start'));await wait(()=>idle() && task('g/a')?.dataset.executionAction==='stop');
 check(writes.every(({path,body})=>body.project===source && new URL(path,w().location).searchParams.get('project')===source && Number.isInteger(body.expected_generation)),'command provenance/generation mismatch');
 return {width,source,compareChecks,selectedHeaderHeight,commands:writes,searchIndependent:true,pausedReincluded:true,autoStopOff:true,goalHeadingAndDetail:true,listRows:true,contractZeroUnchanged:true,input:'synthetic keyboard/touch DOM; native buttons'};
}
// Held fetches deliberately ignore abort until released: both immediate
// cancellation and a transport that delivers a late response must be harmless.
async function checkReadsDOM(source,width) {
 const frame=document.querySelector('iframe'),w=()=>frame.contentWindow,d=()=>frame.contentDocument;
 const $=s=>d().querySelector(s),all=s=>[...d().querySelectorAll(s)];
 const check=(v,message)=>{if(!v)throw new Error(message);};
 const wait=async predicate=>{for(let n=0;n<750;n++){if(predicate())return;await new Promise(r=>setTimeout(r,20));}throw new Error('Timeout '+predicate);};
 const pause=()=>new Promise(r=>setTimeout(r,80));
 const results=[],failures=[];
 let original,holds,requests,latest,logRows;
 const row=id=>$('tr[data-task="'+source+'/'+id+'"]');
 function go(path) {
  const a=d().createElement('a');a.href=path;d().body.append(a);a.click();a.remove();
 }
 const search=text=>{$('#search').value=text;$('#search').dispatchEvent(new (w().Event)('input',{bubbles:true}));};
 const notify=()=>w().fixtureBase().catch(()=>{});
 const hold=(match,method='GET')=>{const h={match,method,started:false,finished:false,processed:0};holds.push(h);return h;};
 const aborted=(h,label)=>check(h.signal?.aborted===true,label+' must abort the old read');
 const clean=label=>{check(!$('#area-error'),label+' wrote a new screen error: '+$('#area-error')?.textContent);check(!$('#toasts').textContent.includes('scope-old')&&!$('#toasts').textContent.includes('읽기 취소')&&!$('#toasts').textContent.includes('AbortError'),label+' emitted a cancelled-read toast');};
 async function reset() {
  w().localStorage.setItem('detailTab','log');
  frame.src='/tasks?project='+source+'&view=status&case='+Math.random();
  await new Promise(resolve=>frame.addEventListener('load',resolve,{once:true}));
  await wait(()=>row('g/a') && !$('#snapshot-status .refreshing'));
  original=w().fetch.bind(w());holds=[];requests=[];latest=false;logRows=null;
  w().fetch=async(path,options={})=>{
   const method=options.method||'GET',entry={path:String(path),method,body:options.body,signal:options.signal};requests.push(entry);
   const h=holds.find(h=>!h.started&&h.method===method&&entry.path.includes(h.match));
   if(h){h.started=true;h.signal=options.signal;h.entry=entry;await new Promise(resolve=>h.release=resolve);h.processed++;h.finished=true;if(h.failure)return new (w().Response)(method==='POST'?JSON.stringify({error:'scope-write-failed'}):'scope-old',{status:500,headers:{'Content-Type':'application/json'}});}
   if(logRows && entry.path.includes('/api/log/g/a?'))return new (w().Response)(JSON.stringify(entry.path.includes('&event=')?{kind:'note',text:'scope body'}:logRows),{headers:{'Content-Type':'application/json'}});
   const response=await original(path,options);
   if(latest && method==='GET' && response.ok && /\/api\/(snapshot|project-board|task\/|goal\/)/.test(entry.path)) {
    const data=await response.json();
    if(data.engine)data.engine.revision='scope-latest';
    if(data.title!==undefined)data.title='scope-latest';
    for(const key of ['tasks','goal_tasks'])for(const t of data[key]||[])t.title='scope-latest';
    return new (w().Response)(JSON.stringify(data),{headers:{'Content-Type':'application/json'}});
   }
   return response;
  };
 }
 async function task(id='g/a') {row(id).click();await wait(()=>$('#detail-facts h2'));await wait(()=>!$('#detail-log').textContent.includes('불러오는 중'));$('#detail [data-detail-tab="task"]').click();await pause();}
 async function run(name,fn) {
  await reset();
  try {await fn();results.push(name+' PASS');}
  catch(error){failures.push(name+': '+error.message);}
  finally {for(const h of holds)h.release?.();}
 }
 await run('① compare late 500',async()=>{
  const h=hold('/api/compare');h.failure=true;go('/compare');await wait(()=>h.started);
  go('/projects');await wait(()=>$('.project-table'));aborted(h,'①');clean('① immediately');
  h.release();await wait(()=>h.finished);await pause();clean('① after 500');
 });
 for(const kind of ['task','back','source','row-search'])await run('② '+kind,async()=>{
  if(kind==='back'){go('/tasks?project='+source+'&view=status&q=first');await wait(()=>row('g/a')&&$('#search').value==='first');}
  await task();
  const h=hold('/api/task/g/a?');notify();await wait(()=>h.started);latest=true;
  if(kind==='task')row('g/b').click();
  if(kind==='back')w().history.back();
  if(kind==='source'){
   const other=all('#project-list a').find(a=>new URL(a.href).searchParams.get('project')!==source);other.click();
  }
  if(kind==='row-search')search('first');
  await wait(()=>h.signal?.aborted || kind==='task'&&$('#detail-facts h2')?.textContent.includes('second') || kind==='source'&&$('#project-filter').value!==source || kind==='back'&&!w().location.search.includes('q=first') || kind==='row-search'&&$('#search').value==='first');
  aborted(h,'② '+kind);h.release();
  if(kind==='source'||kind==='back')await wait(()=>$('#board tr[data-task]'));
  else await wait(()=>$('#detail-facts h2')?.textContent.includes('scope-latest'));
 });
 await run('③ settings cancellation and models',async()=>{
  const h=hold('/api/settings');go('/settings/accounts');await wait(()=>h.started);
  go('/settings/notify');await wait(()=>$('[data-action="telegram-token"]'));
  aborted(h,'③ settings');h.release();
  const m=hold('/api/settings/models');go('/settings/roles');await wait(()=>m.started);
  go('/settings/notify');await wait(()=>$('[data-action="telegram-token"]'));aborted(m,'③ models');m.release();
  go('/settings/roles');await wait(()=>$('.role')&&!$('#shown-models [aria-busy="true"]'));
  await wait(()=>requests.filter(r=>r.path.includes('/api/settings/models')).length>=2);
 });
 for(const kind of ['execution','post'])await run('④ '+kind+' survives navigation',async()=>{
  let h;
  if(kind==='execution') {h=hold('/execution','POST');h.failure=true;row('g/b').querySelector('[data-action="task-execution"]').click();}
  else {const projects=await (await original('/api/projects')).json(),own=projects.projects.find(p=>p.current).id;go('/tasks?project='+own+'&view=status');await wait(()=>$('tr[data-task="'+own+'/matrix/blocked"]'));$('tr[data-task="'+own+'/matrix/blocked"]').click();await wait(()=>$('#detail-facts h2'));$('#detail [data-detail-tab="goal"]').click();await wait(()=>$('#close-reason'));$('#close-reason').value='scope reason';h=hold('/goal/close','POST');h.failure=true;$('[data-action="goal-close"]').click();}
  await wait(()=>h.started);go('/projects');await wait(()=>$('.project-table'));
  check(!h.signal?.aborted,'④ write was aborted');h.release();await wait(()=>$('#toasts').textContent.includes('scope-write-failed'));
  check(h.processed===1 && requests.filter(r=>r.method==='POST'&&r.path.includes(h.match)).length===1,'④ write did not finish exactly once');
  const body=kind==='execution'?JSON.parse(h.entry.body):Object.fromEntries(h.entry.body);
  check(kind==='execution'?body.project===source&&body.target==='g/b':body.goal==='matrix'&&body.reason==='scope reason','④ original write target changed');
  check(!$('#area-error'),'④ old write error followed navigation');
 });
 await run('⑤ current read failure',async()=>{
  const h=hold('/api/compare');h.failure=true;go('/compare');await wait(()=>h.started);h.release();await wait(()=>$('#area-error')?.textContent.includes('scope-old'));
 });
 for(const kind of ['refresh','log','initial','goal'])await run('⑥ '+kind+' restarts on search',async()=>{
  let h;
  if(kind==='initial'){h=hold('/api/task/g/a?');row('g/a').click();}
  else {await task();if(kind==='goal'){h=hold('/api/goal/g?');$('#detail [data-detail-tab="goal"]').click();}else{if(kind==='log')$('#detail [data-detail-tab="log"]').click();h=hold(kind==='log'?'/api/log/g/a?':'/api/task/g/a?');notify();}}
  await wait(()=>h.started);latest=true;search('first');await wait(()=>w().location.search.includes('q=first'));
  aborted(h,'⑥ '+kind);h.release();
  await wait(()=>$('#detail-facts h2')?.textContent.includes('scope-latest'));
  if(kind==='goal')await wait(()=>$('#goal-data')?.textContent.includes('scope-latest'));
  if(kind==='log')await wait(()=>requests.filter(r=>r.path.includes('/api/log/g/a?')).length>=3);
  check(w().location.pathname==='/task/g/a'&&!$('#detail').hidden,'⑥ detail target lost');
 });
 await run('⑥ expanded event body restarts',async()=>{
  logRows=[{run:1,header:'run 1 g/a/a1/implement-r1 [passed]',open:false,events:[{seq:1,kind:'note',label:'note',more:true,at:'2026-10-17T00:00:00Z',text:'scope event'}]}];
  await task();$('#detail [data-detail-tab="log"]').click();const h=hold('&event=1');$('#detail-log .event').click();await wait(()=>h.started);
  search('first');await wait(()=>w().location.search.includes('q=first'));aborted(h,'⑥ event');
  await wait(()=>$('#detail-log .source-text')?.textContent==='scope body');h.release();
 });
 await run('⑦ notification refresh restarts',async()=>{
  const a=hold('/api/projects'),b=hold('/api/quotas');notify();await wait(()=>a.started&&b.started);
  latest=true;go('/tasks?project='+source+'&view=status&q=first');await wait(()=>w().location.search.includes('q=first'));
  aborted(a,'⑦ projects');aborted(b,'⑦ quotas');a.release();b.release();notify();
  await wait(()=>row('g/a'));await pause();
  check(requests.filter(r=>r.path==='/api/projects').length>=2&&requests.filter(r=>r.path==='/api/quotas').length>=2,'⑦ base panel reads did not restart');check(!requests.some(r=>r.path==='/api/snapshot'||r.path.startsWith('/api/project-board')),'⑦ base re-read the board');
 });
 await run('⑧ rapid two-letter search retains detail',async()=>{
  await task();const a=hold('/api/task/g/a?');notify();await wait(()=>a.started);
  search('f');const b=hold('/api/task/g/a?');await wait(()=>b.started);
  search('fi');await wait(()=>w().location.search.includes('q=fi'));aborted(a,'⑧ original');aborted(b,'⑧ first letter');
  a.release();b.release();await wait(()=>$('#detail-facts h2')?.textContent.includes('first')&&!$('#detail').hidden);
  check(w().location.pathname==='/task/g/a','⑧ rapid search lost the Task address');
 });
 await run('⑨ Goal reason survives restarted reads',async()=>{
  // Use the local source so the Goal close editor is present.
  const projects=await (await original('/api/projects')).json(),own=projects.projects.find(p=>p.current).id;
  go('/tasks?project='+own+'&view=status');await wait(()=>$('tr[data-task="'+own+'/g/a"]'));
  $('tr[data-task="'+own+'/g/a"]').click();await wait(()=>$('#detail-facts h2'));$('#detail [data-detail-tab="goal"]').click();await wait(()=>$('#close-reason'));
  const input=$('#close-reason');input.value='keep my reason';
  const h=hold('/api/goal/g?');notify();await wait(()=>h.started);search('first');await wait(()=>w().location.search.includes('q=first'));
  aborted(h,'⑨');h.release();await wait(()=>requests.filter(r=>r.path.includes('/api/goal/g?')).length>=2);await pause();
  check($('#close-reason')===input&&input.value==='keep my reason','⑨ Goal close reason was erased');
 });
 check(!failures.length,results.join('\n')+'\n'+failures.join('\n'));
 return {width,source,scenarios:results};
}

const proxy=createServer((req,res)=>{
 if(req.url==='/fixture-host') {res.setHeader('Content-Type','text/html');res.end(`<iframe width="${width}" height="900" frameborder="0" src="/tasks?project=${source}&view=status"></iframe><script type="module" src="/fixture-check.js"></script>`);return;}
 if(req.url==='/fixture-result') {let text='';req.on('data',data=>text+=data);req.on('end',()=>{res.end('OK');receive(JSON.parse(text));});return;}
 if(req.url==='/fixture-check.js') {res.setHeader('Content-Type','text/javascript');res.end(`${checkCompareDOM}\nlet result;try{const metrics=await (${mode==='reads'?checkReadsDOM:mode==='bulk'?checkBulkDOM:checkDOM})(${JSON.stringify(source)},${width});result={status:'pass',browser:navigator.userAgent,viewport:document.querySelector('iframe').contentWindow.innerWidth,metrics};}catch(error){result={status:'fail',error:error.stack};}await fetch('/fixture-result',{method:'POST',body:JSON.stringify(result)});`);return;}
 if(mode==='reads' && req.url==='/static/console.js'){request(new URL(req.url,origin),response=>{let code='';response.on('data',part=>code+=part);response.on('end',()=>{res.setHeader('Content-Type','text/javascript');res.end(code+'\nwindow.fixtureBase=()=>screenBase({sources:[...sourceViews].map(([project,snapshot])=>({project,snapshot}))});');});}).end();return;}
 const headers={...req.headers,host:origin.host};if(headers.origin)headers.origin=origin.origin;
 const upstream=request(new URL(req.url,origin),{method:req.method,headers},response=>{res.writeHead(response.statusCode,response.headers);response.pipe(res);});
 upstream.on('error',error=>res.destroy(error));res.on('close',()=>upstream.destroy());req.pipe(upstream);
});
await new Promise(resolve=>proxy.listen(0,'127.0.0.1',resolve));
console.log('Environment',process.platform,process.version,'temporary projects, isolated Chromium profiles, ephemeral HTTP/SSE; shipped assets');
try {for(width of mode==='reads'?[1440]:mode==='bulk'?[1440,2000,1024,390]:[1440,1024,390]){await fetch(new URL('/fixture/reset',origin));await browser();}}
finally {proxy.closeAllConnections();await new Promise(resolve=>proxy.close(resolve));}

async function checkCompareDOM(w,d) {
 const $=s=>d().querySelector(s),all=s=>[...d().querySelectorAll(s)];
 const check=(ok,msg)=>{if(!ok)throw new Error('compare: '+msg);};
 const wait=async fn=>{for(let i=0;i<1000;i++){if(fn())return;await new Promise(r=>setTimeout(r,20));}throw new Error('compare timeout '+fn);};
 const original=w().fetch,requests=[],plans=[];
 const response=data=>new (w().Response)(JSON.stringify(data),{headers:{'Content-Type':'application/json'}});
 w().fetch=async(path,options={})=>{
  const url=new URL(path,w().location);requests.push(url.pathname+url.search);
  if(url.pathname==='/api/compare')return response({compares:[]});
  if(url.pathname==='/api/settings/models')return response({codex:[{id:'model-a',listed:true},{id:'model-b',listed:true}]});
  if(url.pathname==='/api/compare/candidates'){
   const page=Number(url.searchParams.get('page'));
   return response({rows:Array.from({length:page===1?50:1},(_,i)=>({goal:'g',id:'done'+(i+(page-1)*50),seq:i+1,goal_seq:1,title:'Done <script> "',touches:1})),total:51});
  }
  if(url.pathname==='/compare/add'){plans.push(JSON.parse(options.body));return response({goal:'theora-compare-browser'});}
  if(url.pathname.startsWith('/api/compare/report/'))return response({id:'browser',goal:'g',arms:[],summary:[],pairs:[],tasks:{done:0,total:0},pairs_total:0});
  return original(path,options);
 };
 try {
  $('#sidebar a[href="/projects"]').click();await wait(()=>d().body.dataset.screen==='projects');$('#sidebar a[href="/compare"]').click();
  await wait(()=>$('[data-action="compare-new"]'));$('[data-action="compare-new"]').click();await wait(()=>$('#compare-dialog .model-menu [data-pick]')&&all('[data-compare-source]').length===50);
  check($('#compare-error').getAttribute('role')==='alert','error role');
  const submit=()=>$('#compare-form').dispatchEvent(new (w().Event)('submit',{bubbles:true,cancelable:true}));
  submit();await wait(()=>$('#compare-error').textContent.includes('모델을 선택'));check(plans.length===0,'invalid model posted');
  for(const [i,arm] of all('.compare-arm').entries()) {
   const trigger=arm.querySelector('.model-name');check(trigger.getAttribute('aria-haspopup')==='listbox','model list relationship');trigger.click();check(trigger.getAttribute('aria-expanded')==='true','model not expanded');
   arm.querySelector('[data-pick="codex:model-'+(i?'b':'a')+'"]').click();
   check(arm.querySelector('.model-menu').getAttribute('role')==='listbox','list role');
   if(!i)arm.querySelector('.fast-toggle').click();
   arm.querySelector('[name=effort]').value=i?'medium':'high';
  }
  check($('.fast-toggle').getAttribute('aria-pressed')==='true','fast selected');
  const names=all('[name=arm]');names[1].value=names[0].value;submit();await wait(()=>$('#compare-error').textContent.includes('중복'));check(plans.length===0,'duplicate arms posted');names[1].value='b';
  $('[data-action="compare-arm-add"]').click();await wait(()=>all('.compare-arm').length===3);all('[data-action="compare-arm-delete"]').at(-1).click();await wait(()=>all('.compare-arm').length===2);
  $('[data-compare-source]').click();check($('#compare-count').textContent==='선택 1개','selection count');
  $('#compare-more').click();await wait(()=>all('[data-compare-source]').length===51);check(requests.some(p=>p.includes('page=2')),'second page absent');check($('#compare-more').hidden,'more not hidden at end');
  check(!$('#compare-candidates script'),'candidate HTML injected');
  $('#compare-form [name=id]').value='browser';submit();await wait(()=>w().location.pathname==='/compare/report/browser'&&!$('#compare-dialog'));
  check(plans.length===1,'registration count');const plan=plans[0];
  check(plan.id==='browser'&&JSON.stringify(plan.tasks)===JSON.stringify(['g/done0']),'plan id/tasks');
  check(JSON.stringify(plan.arms)===JSON.stringify({a:[{provider:'codex',model:'model-a',effort:'high',service_tier:'priority'}],b:[{provider:'codex',model:'model-b',effort:'medium',service_tier:'default'}]}),'arm plan '+JSON.stringify(plan.arms));
  return 'dialog model/duplicate errors, listbox/fast ARIA, add/delete arms, 50+1 paging, plan priority/default and report navigation';
 }finally{w().fetch=original;}
}
