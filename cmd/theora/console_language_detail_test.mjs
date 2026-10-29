import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
import {boot,run,flush,move,$,document,rows,apiOverrides,setExecutionControls,Element} from './console_dom_fixture.mjs';

// Expanded cut notices use the browser's Element.after operation.
Element.prototype.after=function(node){this.parentElement.insertBefore(node,this.nextElementSibling);};
const code=process.argv[2];
const L=await import('data:text/javascript;base64,'+Buffer.from(await readFile(new URL('./console/lang.js',import.meta.url),'utf8')).toString('base64'));
assert.equal(L.langCode,code);
assert.equal(run('langCode'),code);
const hangul=/[\u1100-\u11ff\u3130-\u318f\uac00-\ud7af]/;
function translated(root,omit='') {
 assert.ok(root,'expected rendered language surface');
 if(code!=='en')return;
 const copy=root.cloneNode(true);
 for(const node of copy.querySelectorAll('[data-user]'+(omit?','+omit:'')))node.remove();
 assert.doesNotMatch(copy.textContent,hangul,root.id||root.className);
 for(const node of [copy,...copy.querySelectorAll('*')])for(const key of ['title','aria-label','aria-description','placeholder','data-tip','data-app-label']) {
  assert.doesNotMatch(node.getAttribute(key)||'',hangul,key+' in '+(root.id||root.className));
 }
}
const clearToasts=()=>run(`for(const node of [...$('toasts').children])removeToast(node);clearAreaError();`);
const control={generation:1,available:true,auto_start:false};
setExecutionControls({A:control});
Object.assign(rows[0],{title:'사용자 Task 제목',goal_title:'사용자 Goal 제목',status:'running',stage:'implement',execution_control:control,execution:{selected:true,active:true,stopping:false,state:'active',generation:1}});
const at='2026-10-15T12:00:00Z';
const logs=[{run:7,header:'병합 tree gate · run 7 [running]',model:'사용자 모델',open:true,events:[
 {seq:1,at,kind:'model_request',effort:'high'},
 {seq:2,at,kind:'model_response',calls:0,model:'first',message:'response',usage:'12 / 3',more:true},
 {seq:3,at,kind:'tool_call',label:'read_file',call:'read-a',text:'README.md',more:true},
 {seq:4,at,kind:'tool_result',label:'read_file',call:'read-a',text:'README.md',result:'exit 1',tone:'error',more:true},
 {seq:5,at,kind:'tool_call',label:'run',call:'run-a',text:'go test ./core/lang',more:true},
 {seq:6,at,kind:'model_request',refresh:true},
 {seq:7,at,kind:'model_response',refresh:true,calls:0,usage:'4 / 0',more:true}
]}];
apiOverrides.set('/api/log/g/t',logs);
boot('http://fixture.invalid/task/g/t?source=A&from=tasks&project=A');await flush();
assert.equal($('detail').hidden,false);
assert.equal(document.querySelector('.detail-title').textContent,'사용자 Task 제목');
assert.ok(document.querySelector('.detail-title').hasAttribute('data-user'));
assert.match(document.querySelector('.run-model').textContent,/사용자 모델/);
assert.ok(document.querySelector('.run-model').hasAttribute('data-user'));
for(const id of ['task-compose','raw','log-copy','detail-back','expand','close-detail','collapse','page-create'])translated($(id));
for(const node of document.querySelectorAll('[data-detail-tab]'))translated(node);
translated(document.querySelector('.run-heading'));
// The board task owns kind chips and role/status dictionaries; this task owns the surrounding log text.
translated($('detail-log'),'.kind-chip');
assert.ok(document.querySelector('.kind-error'));
assert.ok(document.querySelector('.event-waiting'));
assert.equal(document.querySelector('[data-call="run-a"] .event-result').textContent,L.t('실행 중…'));
apiOverrides.set('/api/log/g/t',{seq:4,kind:'tool_result',format:'text',text:'사용자 로그 원문… 12자 더 (원문 보기)'});
document.querySelector('[data-call="read-a"]').click();await flush();
assert.equal(document.querySelector('.event-detail [data-user]')?.textContent,'사용자 로그 원문',document.querySelector('.event-detail')?.innerHTML);
translated(document.querySelector('.event-detail'));
assert.ok(document.querySelector('.source-cut'));translated(document.querySelector('.source-cut'));
$('expand').click();translated($('expand'));assert.equal($('detail').classList.contains('expanded'),true);
$('expand').click();
console.log('PASS '+code+' detail chrome/composer, log heading/wait/model/tools/cut notice, Korean user title/model/body, error tone');

// Real execution buttons reach the shared owner; language must not alter acceptance or refusal.
clearToasts();
let finish,reply;
const sent=[];
globalThis.fetch=async(path,options)=>{sent.push({path,body:JSON.parse(options.body)});await new Promise(resolve=>finish=resolve);return {ok:true,status:200,json:async()=>reply};};
const button=()=>document.querySelector('#detail-actions [data-action="task-execution"]');
assert.ok(button());button().click();await flush();
assert.equal(button().getAttribute('aria-busy'),'true');
assert.deepEqual(sent[0].body,{project:'A',scope:'task',action:'stop',target:'g/t',expected_generation:1});
reply={project:'A',accepted:false};finish();await flush();
assert.equal(button().hasAttribute('disabled'),false);
assert.ok(document.querySelector('#detail-actions .error-text'));
translated(document.querySelector('#detail-actions .error-text'));translated($('toasts'));
assert.equal($('toasts').children.at(-1).getAttribute('role'),'alert');
clearToasts();button().click();await flush();
reply={project:'A',accepted:true,generation:2,control:{...control,generation:2}};finish();await flush();
assert.equal(button().getAttribute('aria-busy'),'true');assert.equal($('toasts').children.length,0);
const observed={...rows[0],execution:{selected:false,active:false,stopping:false,state:'paused',generation:2},status:'paused'};
run('screenRows('+JSON.stringify({project:'A',execution:{...control,generation:2},tasks:[observed],goal_tasks:[observed]})+')');await flush();
assert.equal(button().hasAttribute('disabled'),false);assert.equal(button().dataset.executionAction,'start');
console.log('PASS '+code+' execution refusal is an alert and unlocks; acceptance waits for matching SSE generation');

// The application's registered stream listener creates the platform lifecycle notifications.
function engine(update) {return run('events.handlers.rows({data:JSON.stringify({project:"A",engine:'+JSON.stringify(update)+'})})');}
const live={...run('state.snapshot.engine'),state:'running',pid:80,revision:'x',ui_revision:'x',last_exit:0};
await engine(live);await flush();clearToasts();
await engine({...live,rebuild:{stage:'failed',head:'abcdef1234567890',error:'compiler stopped'}});await flush();
let toast=document.querySelector('[data-toast-key="rebuild:engine"]');assert.equal(toast.getAttribute('role'),'alert');translated(toast);
await engine({...live,rebuild:{stage:'ready',head:'abcdef1234567890'}});await flush();
assert.equal(document.querySelector('[data-toast-key="rebuild:engine"]'),null);
const waiting=code==='en'?'Engine waiting to restart':'엔진 재시작 대기 중';
assert.equal($('engine').querySelector('.eng-label').textContent,waiting);
assert.equal($('engine').getAttribute('aria-label'),L.t('엔진 상태 · {0}',waiting));translated($('engine'));
await engine({...live,pid:81,last_exit:3});await flush();
toast=document.querySelector('[data-toast-key="engine-state:engine"]');assert.equal(toast.getAttribute('role'),'status');translated(toast);
await engine({...live,state:'stopped',pid:81,last_exit:1});await flush();
toast=document.querySelector('[data-toast-key="engine-state:engine"]');assert.equal(toast.getAttribute('role'),'alert');translated(toast);
console.log('PASS '+code+' stream-driven ready state is translated without a rebuild toast; failure/replacement/engine-error toasts retain alert/status classification');

clearToasts();apiOverrides.set('/api/log/g/t',[]);await move('/tasks?project=A');
const bulk=document.querySelector('#project-operations [data-execution-action="start"]');assert.ok(bulk);bulk.click();await flush();
assert.ok($('confirm-dialog').open);
translated($('confirm-dialog').querySelector('h2'));translated($('confirm-dialog').querySelector('.dialog-note'));translated($('confirm-dialog').querySelector('[data-action="confirm-ok"]'));
const before=sent.length;$('confirm-dialog').querySelector('[data-action="confirm-cancel"]').click();await flush();assert.equal(sent.length,before);
console.log('PASS '+code+' project execution confirmation names its full scope and cancellation sends nothing');
console.log('Environment: '+process.version+' '+process.platform+'/'+process.arch+'; rendered '+code+' index, shipped console/execution/views modules, isolated DOM/API; layout not tested');
