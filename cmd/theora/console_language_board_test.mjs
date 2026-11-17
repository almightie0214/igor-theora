import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
import * as F from './console_dom_fixture.mjs';
const {V,run,boot,move,flush,document,Element,rows,goals,apiOverrides,setExecutionControls,$}=F;
const code=process.argv[2],english=code==='en';
const L=await import('data:text/javascript;base64,'+Buffer.from(await readFile(new URL('./console/lang.js',import.meta.url),'utf8')).toString('base64'));
assert.equal(L.langCode,code);
const hangul=/[\u1100-\u11ff\u3130-\u318f\uac00-\ud7af]/;
const user=['사용자 프로젝트','사용자 Goal','사용자 Task','사용자 사유'];
const authored=text=>user.reduce((out,value)=>out.replaceAll(value,''),text);
function translated(root) {
 assert.ok(root,'missing rendered surface');
 if(!english)return;
 const copy=root.cloneNode(true);
 for(const node of copy.querySelectorAll('[data-user]'))node.remove();
 assert.doesNotMatch(copy.textContent,hangul);
 for(const node of [copy,...copy.querySelectorAll('*')])for(const key of ['aria-label','aria-description','title','placeholder','data-tip','data-app-label'])assert.doesNotMatch(authored(node.getAttribute(key)||''),hangul,key);
 // User-marked execution controls still contain application-generated labels.
 for(const button of root.querySelectorAll('[data-app-label]')){
  assert.doesNotMatch(button.dataset.appLabel,hangul);
  assert.doesNotMatch(authored(button.getAttribute('aria-description')||''),hangul);
 }
}
function render(html) {const root=new Element();root.innerHTML=html;document.body.append(root);return root;}
assert.equal(V.statusNames.running,english?'Running':'실행 중');
assert.equal(run('T.columns.task.label'),english?'Title':'제목');
assert.equal(run('T.columns.status.label'),english?'Status':'상태');
for(const name of run('Object.keys(T.tables)'))translated(render(run(`T.tableFrame(${JSON.stringify(name)},'','')`)));
translated(render(run(`T.columnMenu(T.columns.status.label,false)`)));
translated(render(run(`T.columnMenu(T.columns.goal.label,true)`)));
translated(render(V.themeCards(V.themes,[],'dark')));
translated(render(V.sourceBox('source… 12자 더 (원문 보기)')));
translated(render(V.dialogShell({title:'title'})));
const now=Date.parse('2026-01-10T00:00:00Z');
for(const seconds of [0,70,3600,3720,86400,90000,-10,-70,-3600,-3720,-86400,-90000]){
 const result=V.relative(new Date(now-seconds*1000).toISOString(),now);
 if(english)assert.doesNotMatch(result,hangul);
}
if(english)assert.equal(V.relative(new Date(now-3720000).toISOString(),now),'1 hours 2 minutes ago');
translated(render(V.stale('0001-01-01T00:00:00Z','not observed')));
translated(render(V.stale(new Date(now).toISOString(),'old')));
const control={generation:1,available:true,auto_start:false};
setExecutionControls({A:control,B:control});
const base={...rows[0],project:'A',project_name:user[0],goal_title:user[1],title:user[2],goal:'g',execution_control:control,attempt:2,round:3};
rows.splice(0,rows.length,...['running','paused','blocked','pending','ready'].map((status,i)=>({...base,id:'t'+i,seq:i+1,status,stage:'implement',blocked_reason:user[3],deps:['t3'],links:i?['t0']:[],waits:i===4?['t0']:[],execution:{selected:i===0,active:i===0,stopping:false}})));
goals.splice(0,goals.length,{...goals[0],project:'A',project_name:user[0],id:'g',title:user[1],status:'open',priority:1,stopped:true,total:5,done:0,waits_for:[{kind:'dep',goal:'g',seq:1}]});
boot('http://fixture.invalid/tasks?project=A');await flush();
translated($('content'));
assert.equal($('content').querySelector('[data-task="A/g/t0"]').dataset.status,'running');
assert.equal($('content').querySelector('[data-task="A/g/t1"]').dataset.status,'paused');
assert.ok($('content').querySelector('[data-user]').textContent.includes(user[1]));
await move('/tasks?view=goals&project=A');translated($('content'));
assert.ok($('content').querySelector('[data-goal-group]'));
await move('/tasks?view=graph&project=A');translated($('content'));
assert.ok($('content').querySelector('.graph-edge.wait'));
assert.equal($('content').querySelector('[data-task="A/g/t0"]').dataset.status,'running');
translated(render(await V.boardGraph([],[])));
translated(render(await V.boardGraph([],[],'missing')));
translated(render(V.goalPriority([{project:{id:'A',name:user[0]},items:goals,available:true}])));
translated(render(V.goalPriority([])));
translated(render(V.finishedGoals(2,false)));
for(const action of ['start','stop']){
 const confirm=V.groupConfirm(action,[{name:user[0],tasks:['T-1','T-2']}]);
 translated(render(V.dialogShell({title:'confirm',note:confirm.note,body:confirm.body})));
}
const host={state:'running',projects:[{path:'/two',status:'unavailable',reason:'bad config <value>'},{path:'/one',status:'leaving',reason:'worker pending'}]};
const projectTable=render(V.projects({goals:[],projects:[{id:'one',path:'/one',name:user[0],engine:host},{id:'two',path:'/two',name:'Other',engine:host}]}));
const engineCells=projectTable.querySelectorAll('td[data-col="engine"]');
assert.equal(engineCells[0].textContent,(english?'Detaching':'내보내는 중')+'worker pending');
assert.equal(engineCells[1].textContent,(english?'Unavailable':'맡지 못함')+'bad config <value>');
translated(projectTable);
console.log('PASS '+code+' module-time labels, tables/filters, themes/source/time, real status/Goal/ELK graph board and user text, priority/confirmation/empty states; per-path host project state and reason');

const raw='병합 tree gate · run 3 [running]';
assert.equal(V.runHeading(raw),english?'Merged tree gate · run 3 [Running]':'병합 tree gate · run 3 [실행 중]');
const gate={run:3,header:raw,open:true,events:[{seq:3,kind:'command_failed',label:'실패',text:'go test · exit 1'}]};
apiOverrides.set('/api/log/g/t0',[{run:2,header:'run 2 g/t0/a2/merge-r3 [running] · 병합 tree gate 중',open:true,events:[],gates:[gate]}]);
await move('/task/g/t0?source=A');await flush();
const nested=$('log-run-3');assert.ok(nested);assert.equal(nested.parentElement.id,'log-run-2');assert.equal(nested.classList.contains('run-nested'),true);
translated(nested);translated($('log-run-2').querySelector('.run-heading'));
const chip=nested.querySelector('.kind-chip');assert.ok(chip.classList.contains('kind-error'));assert.equal(chip.textContent,english?'Failed':'실패');
const failed=render(V.eventChip({kind:'tool_result',label:'실패',tone:'error'}));translated(failed);assert.ok(failed.querySelector('.kind-error'));
for(const label of ['read_file','list_dir','search','edit_file','write_file','delete_file','run','submit','submit_review','모델','모델 전환','응답 모델','캐시 갱신'])translated(render(V.eventChip({kind:'note',label})));
console.log('PASS '+code+' raw merge gate grouped under merge run, English display, unchanged failure tone');

for(const kind of ['api_key','oauth']){
 const row=render('<table><tbody>'+V.accountRow({provider:'codex',key:'a',kind,rank:1,name:'account',connected:true})+'</tbody></table>');
 const button=row.querySelector('[data-action="provider-disconnect"]');assert.ok(button);
 assert.equal(button.querySelector('wa-icon').getAttribute('name'),'x');
 assert.equal(button.getAttribute('aria-label'),english?'Disconnect':'연결 해제');
 translated(row);
 // Display text is not the operation selector, even for a caller-provided label.
 const arbitrary=render(V.actionButton('arbitrary label','provider-disconnect',''));
 assert.equal(arbitrary.querySelector('wa-icon').getAttribute('name'),'x');
}
console.log('PASS '+code+' account disconnection uses x for api_key and oauth independent of wording');
console.log('Environment: '+process.version+' '+process.platform+'/'+process.arch+'; shipped console/views/table/ELK with isolated DOM/API, no native layout or operational state');
