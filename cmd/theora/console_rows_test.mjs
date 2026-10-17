// The shipped controller receives the same JSON frames as EventSource.
import assert from 'node:assert/strict';
process.argv[2]='rows';
const F=await import('./console_project_route_test.mjs');
const {run,flush,move,$,document,requests,rows,projects,baseFor,timers,apiOverrides}=F;
const frame=(type,data)=>run(`events.handlers.${type}({data:${JSON.stringify(JSON.stringify(data))}})`);
const tables=(names,project='A')=>frame('tables',{project,tables:names});
const delta=(project,tasks,extra={})=>frame('rows',{project,tasks,goal_tasks:tasks,...extra});
await flush();
assert.ok($('board'));
assert.ok(!requests.some(p=>p.startsWith('/api/snapshot')||p.startsWith('/api/project-board')),'base must be the board read');
const before=requests.length;
const untouched=document.querySelector('tr[data-task="B/g/t"]');
await delta('A',[{...rows[0],title:'Pushed Alpha',status:'running'}],{counts:{ready:0,blocked:0,running:1,pending:0,done:1}});await flush();
assert.equal(requests.length,before);assert.match($('content').textContent,/Pushed Alpha/);
assert.equal(document.querySelector('[data-count="running"] strong').textContent,'1');
assert.equal(document.querySelector('tr[data-task="B/g/t"]'),untouched);
await delta('B',[{...rows[1],title:'Pushed Beta'}]);await flush();
assert.equal(requests.length,before);assert.match($('content').textContent,/Pushed Beta/);
console.log('PASS base/rows: no board GET, one row and counts, untouched DOM and external source isolation');

await run('openTask("A/g/t")');await flush();
const log={project:'A',goal:'g',task:'t',runs:[{run:12,header:'run 12 g/t/a1/implement-r1 [running]',open:true,events:[{seq:7,at:'2026-10-17T00:00:00Z',kind:'note',label:'note',text:'push log line'}]}],after:99};
let n=requests.length;await frame('log',log);await flush();
assert.equal(requests.length,n);assert.match($('detail-log').textContent,/push log line/);assert.equal(run('state.after'),7,'cursor must follow this Task, not global after');
await frame('log',log);await frame('log',{...log,project:'B'});assert.equal($('detail-log').querySelectorAll('.event').length,1,'duplicate or foreign log frame was appended');
const next=baseFor('A');next.snapshot.tasks[0].title='Reconnected Alpha';next.snapshot.goal_tasks[0].title='Reconnected Alpha';
n=requests.length;await frame('base',{sources:[next]});await flush();
assert.match($('content').textContent,/Reconnected Alpha/);
assert.equal(requests.slice(n).filter(p=>p.startsWith('/api/log/')).length,1);assert.ok(requests.slice(n).some(p=>p.includes('&after=7')));
assert.ok(!requests.slice(n).some(p=>p.startsWith('/api/project-board')||p.startsWith('/api/snapshot')));
$('raw').onclick();await flush();n=requests.length;
await frame('log',log);assert.equal(requests.length,n);assert.equal($('detail-log').textContent,'raw A');
await tables(['events']);await flush();assert.deepEqual(requests.slice(n),['/log/g/t?project=A']);assert.equal($('detail-log').textContent,'raw A');
console.log('PASS log: append without GET; source isolation; base reads once after the Task cursor; raw remains separate');

await move('/tasks');n=requests.length;await tables(['design_turns']);await tables(['model_usage']);await flush();assert.equal(requests.length,n);
await move('/design/1');n=requests.length;await tables(['design_turns']);await flush();assert.deepEqual(requests.slice(n),['/api/design']);
const usage={total:{uncached:0,input:0,output:0,runs:0},rows:[]};apiOverrides.set('/api/usage',usage);await move('/usage');n=requests.length;await tables(['model_usage']);await flush();assert.deepEqual(requests.slice(n),['/api/usage?by=goal']);
let release;apiOverrides.set('/api/usage',new Promise(resolve=>release=resolve));n=requests.length;
const firstRead=tables(['runs']);await flush();const secondRead=tables(['model_usage']),thirdRead=tables(['judge_usage']);await flush();
assert.equal(requests.length,n+1,'overlapping panel reads must share their first round');
apiOverrides.set('/api/usage',usage);release(usage);await Promise.all([firstRead,secondRead,thirdRead]);await flush();assert.equal(requests.length,n+2,'queued table changes require exactly one later read');
apiOverrides.set('/api/compare',{compares:[]});await move('/compare');n=requests.length;await tables(['runs']);await flush();assert.deepEqual(requests.slice(n),['/api/compare']);
console.log('PASS fixed table scopes: only visible design, usage and compare panels read; never board/snapshot');

const settings={accounts:[],roles:{},models:{},credits:{},revision:'1'};
apiOverrides.set('/api/settings',settings);apiOverrides.set('/api/settings/models',{});apiOverrides.set('/api/settings/budget',{error:'isolated'});
await move('/settings/accounts');await flush();
for(const success of [true,false]) {
 run('state.loginPending={provider:"codex",keys:[],error:"null"}');
 settings.accounts=success?[{provider:'codex',key:'codex',rank:1,state:'active',connected:true}]:[];
 settings.login_error=success?null:{provider:'codex',message:'fixture login denied',at:'2026-10-17T00:00:00Z'};
 n=requests.length;await tables(['login']);await flush();
 assert.equal(requests.slice(n).filter(p=>p==='/api/settings').length,1);assert.equal(run('state.loginPending'),null);
 assert.ok(!requests.slice(n).some(p=>p.startsWith('/api/project-board')));
 if(!success)assert.match($('content').textContent,/fixture login denied/);
}
console.log('PASS login: account panel and pending login finish on both success and failure');

await move('/tasks');const third={id:'C',name:'Third',path:'/isolated/C',current:false};projects.push(third);rows.push({...rows[1],project:'C',project_name:'Third',title:'New source'});
n=requests.length;await tables(['projects']);await flush();assert.equal(requests.slice(n).filter(p=>p==='/api/projects').length,1);
assert.match(run('projectStreams.get("C").path'),/B%2CC/);assert.match($('content').textContent,/New source/);
await move('/done?project=B&view=tasks');await flush();assert.ok(run('projectStreams.has("B")'));
const completed={...rows[1],title:'Completed by external push',status:'done'};rows[1]=completed;
n=requests.length;await delta('B',[completed]);await tables(['tasks'],'B');await flush();
assert.match($('content').textContent,/Completed by external push/);
assert.deepEqual(requests.slice(n).filter(p=>p.startsWith('/api/')),['/api/project-done?project=B&q=&view=tasks&sort=completed&dir=desc&page=1']);
assert.equal(timers.size,0,'no browser periodic refresh timer');
console.log('PASS registry base subscription and external completed-page update; zero refresh intervals');
run('let rowReloads=0;location.reload=()=>rowReloads++');
const engine=JSON.parse(run('JSON.stringify(state.snapshot.engine)'));
await frame('rows',{project:'A',engine:{...engine,ui_pid:10001}});
await frame('rows',{project:'A',engine:{...engine,ui_pid:10002}});
assert.equal(run('rowReloads'),1,'a changed UI pid in rows reloads exactly once');
console.log('PASS UI revision: rows reload once without polling');
console.log(`Environment ${process.version} ${process.platform}/${process.arch}; shipped console assets, isolated VM DOM/API frames; layout not tested`);
