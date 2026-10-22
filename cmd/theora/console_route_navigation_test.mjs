import assert from 'node:assert/strict';
import {boot,run,flush,move,dispatch,$,document,body,counts,requests,rows,projects,row,push,V,apiOverrides,storage,snapshot,location,windowHandlers} from './console_dom_fixture.mjs';

async function checkNavigationAndDetail() {
 boot('http://fixture.invalid/tasks');
 const link=document.createElement('a');link.href='/projects';document.body.append(link);
 let prevented=false;
 dispatch('click',{target:link,button:0,preventDefault(){prevented=true;}});
 assert.equal(prevented,false,'first snapshot must precede link interception');
 const serial=run('state.serial');
 run("history.pushState(null,'','/projects')");await windowHandlers.popstate();
 assert.equal(run('state.serial'),serial);await flush();assert.equal(document.body.dataset.screen,'projects');
 for(const extra of [{ctrlKey:true},{shiftKey:true},{metaKey:true},{altKey:true},{button:1},{target:'_blank'},{origin:'https://other.invalid'}]) {
  link.href=(extra.origin||location.origin)+'/tasks';if(extra.target)link.setAttribute('target',extra.target);
  prevented=false;const before=location.href;
  dispatch('click',{button:0,...extra,target:link,preventDefault(){prevented=true;}});
  await flush();assert.equal(prevented,false);assert.equal(location.href,before);
  link.removeAttribute('target');
 }
 link.href='/tasks?view=status';prevented=false;
 const before=requests.length;
 dispatch('click',{target:link,button:0,preventDefault(){prevented=true;}});await flush();
 assert.equal(prevented,true);assert.equal(location.pathname,'/tasks');assert.ok($('board'));
 await move('/projects');await move('/done');await move('/tasks');
 assert.ok(!requests.slice(before).some(p=>/^\/api\/(snapshot|quotas)(\?|$)/.test(p)),'navigation re-read snapshot/quotas');link.remove();
 // Replies from an abandoned screen cannot replace the new board.
 for(const [path,api,data] of [
  ['/done?view=tasks','/api/project-done',{projects,view:'tasks',rows:[],groups:[],page:1,total:0,counts:counts()}],
  ['/usage','/api/usage',{rows:[],total:{uncached:1,input:2,output:3,runs:1}}]]) {
  let release;apiOverrides.set(api,new Promise(r=>release=r));
  const reading=run('navigate('+JSON.stringify(path)+')');await flush();
  await run("navigate('/tasks?view=status')");await flush();const board=$('board');release(data);await reading;await flush();
  assert.equal($('board'),board,'abandoned '+path+' painted a late reply');apiOverrides.delete(api);
 }
 // Same done-row output path as the removed markup assertion, with hostile title/id.
 const done=document.createElement('div');
 const hostile='"<img src=x onerror=bad()> javascript:bad() &';
 const task={...rows[0],title:hostile,id:hostile,status:'done'};
 done.innerHTML=V.doneTable({view:'tasks',rows:[task],groups:[],page:1,total:1});
 const doneRow=done.querySelector('tr[data-task]');
 assert.equal(doneRow.getAttribute('role'),'button');assert.equal(doneRow.getAttribute('tabindex'),'0');
 assert.equal(doneRow.dataset.task,'A/g/'+hostile);assert.ok(doneRow.textContent.includes(hostile));
 assert.equal(doneRow.querySelector('img,a,[onerror]'),null);
 // Real detail opening, persistent compose setting, and streamed updates.
 await move('/task/g/t');
 const compose=$('task-compose');compose.open=true;
 for(const fn of compose.handlers.toggle||[])fn();assert.equal(storage.get('compose'),'true');
 $('close-detail').onclick();await move('/task/g/t');assert.equal($('task-compose').open,true,'compose setting was not remembered');
 $('close-detail').onclick();storage.set('compose','false');
 const prior={...rows[0]};Object.assign(rows[0],{status:'blocked',blocked_reason:'needs_input: answer'});
 await move('/task/g/t');assert.equal($('task-compose').open,true,'answerable task opens compose');
 const kept=$('task-compose'),message=$('task-message');message.value='unsent text';kept.open=false;
 rows[0].title='Streamed title';await push();
 assert.equal($('task-compose'),kept);assert.equal($('task-message'),message);assert.equal(message.value,'unsent text');assert.equal(kept.open,false);
 Object.assign(rows[0],prior);
 // Structured log updates keep expanded event nodes, rather than only their text.
 const log=[{run:901,header:'run 901 g/t/a1/implement-r1 [succeeded]',events:[{seq:1,kind:'note',label:'메모',at:'2026-01-02T03:04:05Z',text:'expand me',more:true}]}];
 apiOverrides.set('/api/log/g/t',log);await run('loadLog()');
 const section=$('log-run-901'),line=section.querySelector('.event'),time=line.querySelector('time');
 assert.match(time.textContent,/^\d{2}:\d{2}:\d{2}$/);assert.equal(time.getAttribute('title'),V.stamp(log[0].events[0].at));
 apiOverrides.set('/api/log/g/t',{kind:'note',text:'expanded body'});
 run('toggleEventDetail(document.querySelector("#log-run-901 .event"))');await flush();
 apiOverrides.set('/api/log/g/t',log);
 const expanded=line.querySelector('.event-detail');assert.match(expanded.textContent,/expanded body/);
 log[0].events.push({seq:2,kind:'note',label:'메모',at:hostile,text:'new event'});
 await run('loadLog()');
 const invalidTime=section.querySelectorAll('time')[1];assert.equal(invalidTime.getAttribute('title'),'—');assert.equal(invalidTime.textContent,'—');assert.equal(invalidTime.querySelector('img,a,[onerror]'),null);
 assert.equal($('log-run-901'),section);assert.equal(section.querySelector('.event'),line);assert.equal(line.querySelector('.event-detail'),expanded);assert.equal(line.getAttribute('aria-expanded'),'true');assert.equal(expanded.hidden,false);
 apiOverrides.delete('/api/log/g/t');boot('http://fixture.invalid/tasks');await flush();
 console.log('PASS navigation guards, pre-base popstate, no snapshot/quota reads; done-row role/escaping; compose storage/answer/SSE identity; expanded log identity and clock/title');
}
await checkNavigationAndDetail();
