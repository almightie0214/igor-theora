import assert from 'node:assert/strict';
import {boot,run,flush,move,dispatch,$,document,body,html,requests,rows,goals,timers,apiOverrides,snapshot,location} from './console_dom_fixture.mjs';

async function checkHiddenRounds() {
 await move('/task/g/t?view=goals');
 if($('raw').getAttribute('aria-pressed')==='true'){$('raw').onclick();await flush();}
 const current=run('events'),external=run('projectStreams.get("B")'),before=requests.length,dom=body.innerHTML;
 const frame=(type,data)=>current.handlers[type]({data:JSON.stringify(data)});
 document.hidden=true;dispatch('visibilitychange',{});
 assert.notEqual(current.closed,true,'current stream must stay open');assert.notEqual(external.closed,true);
 rows[0].title='Latest current change';rows[1].title='Latest foreign change';
 await frame('rows',{project:'A',tasks:[rows[0]],goal_tasks:[rows[0]]});
 await external.handlers.rows({data:JSON.stringify({project:'B',tasks:[rows[1]],goal_tasks:[rows[1]]})});
 const log={run:12,header:'run 12 g/t/a1/implement-r1 [running]',open:true,events:[{seq:7,at:'2026-10-17T00:00:00Z',kind:'note',label:'note',text:'hidden log gap'}]};
 await frame('log',{project:'A',goal:'g',task:'t',runs:[log]});
 await frame('tables',{project:'A',tables:['tasks','events']});await flush();
 assert.equal(requests.length,before);assert.equal(body.innerHTML,dom,'hidden rows/log must not change DOM');assert.equal(run('state.after'),0);
 assert.equal(run('state.snapshot.tasks[0].title'),'Latest current change','hidden rows must merge into the snapshot');
 apiOverrides.set('/api/log/g/t',[log]);
 document.hidden=false;dispatch('visibilitychange',{});await flush();
 assert.equal(run('events'),current);assert.equal(run('projectStreams.get("B")'),external);
 assert.match($('content').textContent,/Latest foreign change/);assert.match($('content').textContent,/Latest current change/);
 assert.match($('detail-heading').textContent,/Latest current change/);
 assert.match($('detail-log').textContent,/hidden log gap/);assert.equal(run('state.after'),7);
 assert.equal(requests.slice(before).filter(p=>p.startsWith('/api/log/')).length,1);
 assert.ok(requests.slice(before).some(p=>p.includes('&after=0')));apiOverrides.delete('/api/log/g/t');
 document.hidden=true;dispatch('visibilitychange',{});run('let hiddenReloads=0;location.reload=()=>hiddenReloads++');
 const engine=JSON.parse(run('JSON.stringify(state.snapshot.engine)'));
 await frame('rows',{project:'A',engine:{...engine,ui_page:'page-hidden'}});
 await frame('rows',{project:'A',engine:{...engine,ui_page:'page-hidden'}});
 assert.equal(run('hiddenReloads'),1,'hidden page change reloads immediately, exactly once');
 rows[0].title='Alpha Task';rows[1].title='Beta Task';
 boot('http://fixture.invalid/tasks?project=A&view=status',html,true);await flush();
 assert.ok($('board'),'hidden startup must draw its first base');assert.match($('content').textContent,/Alpha Task/);
 assert.equal($('title').textContent,'Task 보드');assert.notEqual(run('events.closed'),true);assert.equal(run('projectStreams.size'),1);
 boot('http://fixture.invalid/tasks');await flush();assert.equal(timers.size,0);
 await move('/task/g/t?source=B&from=tasks&project=A&view=status');
 const foreign=run('projectStreams.get("B")'),start=requests.length;
 document.hidden=true;dispatch('visibilitychange',{});
 const foreignLog={...log,events:[{...log.events[0],seq:8,text:'foreign hidden log gap'}]};
 await foreign.handlers.log({data:JSON.stringify({project:'B',goal:'g',task:'t',runs:[foreignLog]})});
 assert.equal(requests.length,start);assert.doesNotMatch($('detail-log').textContent,/foreign hidden log gap/);
 apiOverrides.set('/api/log/g/t',[foreignLog]);
 document.hidden=false;dispatch('visibilitychange',{});await flush();
 assert.equal(run('projectStreams.get("B")'),foreign);
 assert.match($('detail-log').textContent,/foreign hidden log gap/);
 assert.equal(requests.slice(start).filter(path=>path.startsWith('/api/log/')&&path.includes('project=B')).length,1);
 apiOverrides.delete('/api/log/g/t');

 console.log('PASS hidden: all engine source streams retained; rows/log/tables cause no DOM changes or GETs; return paints rows and reads cursor gap once; hidden page reloads once and first base draws board');
}
await checkHiddenRounds();
