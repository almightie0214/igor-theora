import assert from 'node:assert/strict';
import {boot,run,flush,move,dispatch,$,document,html,requests,rows,goals,timers,apiOverrides,snapshot,location} from './console_dom_fixture.mjs';

const noStream=()=>{assert.ok(!run('events'),'a hidden tab kept the engine stream');assert.equal(run('projectStreams.size'),0,'a hidden tab kept a source stream');};

async function checkHiddenRounds() {
 await move('/task/g/t?view=goals');
 if($('raw').getAttribute('aria-pressed')==='true'){$('raw').onclick();await flush();}
 const current=run('events'),external=run('projectStreams.get("B")'),before=requests.length;
 const log={run:12,header:'run 12 g/t/a1/implement-r1 [running]',open:true,events:[{seq:7,at:'2026-10-17T00:00:00Z',kind:'note',label:'note',text:'hidden log gap'}]};
 document.hidden=true;dispatch('visibilitychange',{});
 assert.equal(current.closed,true,'a hidden tab kept the engine stream open');assert.equal(external.closed,true,'a hidden tab kept an external source stream open');noStream();
 await flush();assert.equal(requests.length,before,'closing the streams made a read');
 rows[0].title='Latest current change';rows[1].title='Latest foreign change';apiOverrides.set('/api/log/g/t',[log]);
 document.hidden=false;dispatch('visibilitychange',{});await flush();
 const reopened=run('events');assert.notEqual(reopened,current,'the reopened engine stream reused a closed one');assert.notEqual(reopened.closed,true);
 assert.equal(run('projectStreams.get("B").path'),'/events?project=B');
 assert.match($('content').textContent,/Latest foreign change/);assert.match($('content').textContent,/Latest current change/);
 assert.match($('detail-heading').textContent,/Latest current change/);
 assert.match($('detail-log').textContent,/hidden log gap/);assert.equal(run('state.after'),7);
 assert.equal(requests.slice(before).filter(p=>p.startsWith('/api/log/')).length,1);
 assert.ok(requests.slice(before).some(p=>p.includes('&after=0')));apiOverrides.delete('/api/log/g/t');
 document.hidden=true;dispatch('visibilitychange',{});run('let hiddenReloads=0;location.reload=()=>hiddenReloads++');
 const page=snapshot.engine.ui_page;snapshot.engine.ui_page='page-hidden';
 document.hidden=false;dispatch('visibilitychange',{});await flush();
 assert.equal(run('hiddenReloads'),1,'the reopened base did not reload once for the page change it missed');snapshot.engine.ui_page=page;
 rows[0].title='Alpha Task';rows[1].title='Beta Task';
 boot('http://fixture.invalid/tasks?project=A&view=status',html,true);await flush();
 noStream();assert.equal($('board'),null,'a hidden tab drew without a base');
 document.hidden=false;dispatch('visibilitychange',{});await flush();
 assert.ok($('board'),'the first visible base must draw the board');assert.match($('content').textContent,/Alpha Task/);
 assert.equal($('title').textContent,'Task 보드');assert.notEqual(run('events.closed'),true);assert.equal(run('projectStreams.size'),1);
 boot('http://fixture.invalid/tasks');await flush();assert.equal(timers.size,0);
 await move('/task/g/t?source=B&from=tasks&project=A&view=status');
 const foreign=run('projectStreams.get("B")'),start=requests.length;
 document.hidden=true;dispatch('visibilitychange',{});
 assert.equal(foreign.closed,true,'a hidden tab kept a foreign source stream open');noStream();
 apiOverrides.set('/api/log/g/t',[{...log,events:[{...log.events[0],seq:8,text:'foreign hidden log gap'}]}]);
 document.hidden=false;dispatch('visibilitychange',{});await flush();
 assert.notEqual(run('projectStreams.get("B")'),foreign,'the reopened foreign stream reused a closed one');
 assert.match($('detail-log').textContent,/foreign hidden log gap/);
 assert.equal(requests.slice(start).filter(path=>path.startsWith('/api/log/')&&path.includes('project=B')).length,1);apiOverrides.delete('/api/log/g/t');
 console.log('PASS hidden: both streams close with no read while hidden, each return reopens them and one base resynchronizes rows, detail and the log cursor; a page change observed only after that base reloads once; hidden startup opens no stream and its first visible base draws the board');
}
await checkHiddenRounds();
