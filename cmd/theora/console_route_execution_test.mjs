import assert from 'node:assert/strict';
import {body,requests,E} from './console_dom_fixture.mjs';

// Commands consume their replies; the row that draws a request decides when it stops waiting.
{
 const original=globalThis.fetch, calls=[], applied=[], replies=[];
 const control={contract:1,available:true,generation:1};
 const row=generation=>({generation});
 const task=(id,generation=1)=>({project:'A',goal:'g',id,execution_control:{...control,generation}});
 const ui=E.create({get:()=>assert.fail('command re-read its target'),refresh:()=>assert.fail('command refreshed the whole screen'),paint(){},apply:view=>applied.push(view)});
 globalThis.fetch=async(path,options)=>{calls.push(JSON.parse(options.body));return new Promise(resolve=>replies.push(resolve));};
 try {
  const first=ui.command(task('a'),'stop');
  assert.equal(ui.decorate(task('b')).execution_busy,false,'one command blocks another Task');
  const second=ui.command(task('b'),'start');
  await new Promise(resolve=>setImmediate(resolve));
  assert.equal(calls.length,1,'project commands race with the same generation');
  const reply=(n,generation,state='stopping',ok=true)=>replies[n]({ok,status:ok?200:409,json:async()=>({project:'A',generation,accepted:ok,control:{...control,generation},...(!ok?{error:'generation changed'}:{})})});
  reply(0,2);await first;
  assert.equal(applied.length,0,'reply must acknowledge only; rows belong to SSE');
  assert.equal(ui.decorate(task('a')).execution_busy,true,'a row older than the reply still waits');
  const older={project:'A',goal:'g',id:'a',execution:row(1)}, same={project:'A',goal:'g',id:'a',execution:row(2)}, newer={project:'A',goal:'g',id:'a',execution:row(3)};
  assert.equal(ui.decorate(same).execution_busy,false,'the row that reached the reply is done');
  assert.equal(ui.decorate(newer).execution_busy,false);
  assert.equal(ui.decorate(older).execution_busy,true,'a later stale row reused another row judgement');
  assert.equal(ui.decorate(same).execution_busy,false);
  assert.equal(ui.decorate(task('a')).execution_busy,true,'the control generation is the row generation when the row has none');
  await new Promise(resolve=>setImmediate(resolve));
  assert.equal(calls.length,2);assert.equal(calls[1].expected_generation,2,'queued click used an obsolete generation');
  reply(1,3,'waiting');await second;
  assert.equal(applied.length,0);assert.equal(ui.decorate(task('b')).execution_error,'');
  const third=ui.command(task('a',2),'start');
  await new Promise(resolve=>setImmediate(resolve));reply(2,4,'waiting',false);await third;
  assert.equal(applied.length,0,'conflict reply changed rows');
  assert.equal(ui.decorate(task('a')).execution_error,'generation changed');
  assert.equal(ui.decorate(task('a',2)).execution_busy,false,'an error reply releases the request immediately');
  const late=ui.command(task('a',4),'stop');
  await new Promise(resolve=>setImmediate(resolve));ui.accept('A',{...control,generation:6});reply(3,5);await late;
  assert.equal(applied.length,0,'late command overwrote a newer server observation');
  assert.equal(ui.decorate(task('a',4)).execution_busy,true,'late reply kept the older row waiting');
  const stopping=ui.command(task('a',6),'stop');
  await new Promise(resolve=>setImmediate(resolve));
  ui.observe({project:'A',execution:{...control,generation:7},tasks:[{...task('a',6),status:'paused',execution:{state:'paused',stopping:false}}]});reply(4,7);await stopping;
  assert.equal(applied.length,0,'delayed stop reply overwrote streamed completion');
  const partial=ui.command(task('a',7),'stop');
  await new Promise(resolve=>setImmediate(resolve));
  ui.observe({project:'A',execution:{...control,generation:8},tasks:[{...task('b'),status:'paused',execution:{state:'paused',stopping:false}}]});reply(5,8);await partial;
  assert.equal(applied.length,0,'reply must not apply Task rows');
  assert.equal(ui.decorate(task('a',7)).execution_error,'','accepted command was reported as an error');
  const next=ui.command(task('b',7),'start');
  await new Promise(resolve=>setImmediate(resolve));
  assert.equal(calls.length,7,'an enabled target with an older cached control dropped its click');
  assert.equal(calls[6].expected_generation,8);reply(6,9,'waiting');await next;
 } finally {globalThis.fetch=original;}
 console.log('PASS execution commands: independent targets, ordered generations, per-row waiting until the reply generation, immediate error release, conflicts and stale replies without follow-up reads or stop polling');
}
// A confirmed list reserves all its fixed keys before the first send and reports each outcome apart.
{
 const original=globalThis.fetch, calls=[], replies=[];
 const control=generation=>({contract:1,available:true,generation});
 const seq={a:1,b:2,c:3,d:4};
 const row=(id,generation=1,extra={})=>({project:'B',goal:'g',id,seq:seq[id],execution_control:{...control(1),generation},execution:{generation},...extra});
 const rows=new Map(['a','b','c','d'].map(id=>[id,row(id)]));
 const latest=ref=>rows.get(ref.id)||null;
 const ui=E.create({paint(){}});
 const reply=(n,body,ok=true)=>replies[n]({ok,status:ok?200:409,json:async()=>body});
 const sends=project=>calls.filter(call=>call.body.project===project);
 globalThis.fetch=async(path,options)=>{calls.push({path,body:JSON.parse(options.body)});return new Promise(resolve=>replies.push(resolve));};
 try {
  // A target that cannot be controlled is unsent, and it stops the list before any request.
  const blocked=await ui.commandGroup([{project:'B',goal:'g',id:'x',seq:9},{project:'B',goal:'g',id:'a',seq:1}],'start',()=>null);
  assert.deepEqual([blocked.total,blocked.sent,blocked.unsent,blocked.failed.reason,blocked.failed.accepted],[2,0,2,'대상을 찾을 수 없습니다.',null],'a blocked target was sent or reported as accepted');
  assert.equal(calls.length,0,'a blocked group sent a request');
  assert.equal((await ui.command({...rows.get('a'),execution_control:{contract:1,available:false,generation:1}},'start')).sent,false,'an unavailable control sent a request');
  const group=ui.commandGroup(['c','a','b'].map(id=>({project:'B',goal:'g',id,seq:seq[id]})),'start',latest);
  await new Promise(resolve=>setImmediate(resolve));
  assert.equal(sends('B').length,1,'the group sent more than one request before the first reply');
  assert.equal(sends('B')[0].body.target,'g/a','the group did not send targets in stable order');
  assert.equal(sends('B')[0].body.expected_generation,1,'the first target sent a missing or stale generation instead of its row control');
  // Every fixed key is reserved, so neither an individual click nor another group sends it.
  const single=ui.command(rows.get('b'),'stop');
  await new Promise(resolve=>setImmediate(resolve));
  assert.deepEqual([ui.decorate(rows.get('b')).execution_busy,ui.decorate(rows.get('b')).execution_pending],[true,'start'],'the reserved row did not keep the group request visible');
  const twice=await ui.commandGroup([{project:'B',goal:'g',id:'b',seq:2}],'start',latest);
  assert.deepEqual([twice.sent,twice.unsent,twice.failed.reason],[0,1,'이미 진행 중인 일괄 요청이 있습니다.'],'a second group sent a reserved target');
  assert.equal(sends('B').length,1,'a reserved target was sent twice');
  reply(0,{project:'B',generation:5,accepted:true,control:control(5)});
  await new Promise(resolve=>setImmediate(resolve));
  assert.equal(sends('B').length,2);assert.equal(sends('B')[1].body.target,'g/b');
  assert.equal(sends('B')[1].body.expected_generation,5,'the next target reused an obsolete generation');
  reply(1,{project:'B',generation:6,accepted:false,error:'generation changed'},false);
  const outcome=await group;
  assert.deepEqual([outcome.total,outcome.sent,outcome.accepted,outcome.refused,outcome.unsent],[3,2,1,1,1],'the group counted a refusal as acceptance');
  // The accepted target still waits for its row generation; a reply never changes the row itself.
  assert.equal(ui.decorate(rows.get('a')).execution_busy,true,'an accepted group target stopped waiting at the reply');
  assert.equal(ui.decorate(row('a',5)).execution_busy,false,'the row that reached the group reply kept waiting');
  assert.deepEqual(outcome.failed,{project:'B',target:'g/b',reason:'generation changed',accepted:false},'the first failure lost its project or target');
  assert.equal(sends('B').length,2,'a refused target did not stop the remaining targets');
  assert.deepEqual([(await single).sent,(await single).accepted],[false,null],'a reserved target took an individual click');
  assert.equal(sends('B').length,2,'the reservation itself sent a request');
  // The unreached target was only reserved, so it becomes clickable again.
  const released=ui.command(rows.get('c'),'start');
  await new Promise(resolve=>setImmediate(resolve));
  assert.equal(sends('B').length,3,'the unsent target kept its group reservation');
  assert.equal(sends('B')[2].body.expected_generation,6,'the released target reused an obsolete generation');
  reply(2,{project:'B',generation:7,accepted:true,control:control(7)});await released;
  assert.equal(ui.decorate(rows.get('c')).execution_busy,true,'a normal reply released the row before its generation');
  rows.set('c',row('c',7));
  assert.equal(ui.decorate(rows.get('c')).execution_busy,false,'the row that reached the reply kept waiting');
  // An accepted request whose follow-up failed is accepted, and its row still waits.
  rows.set('a',row('a',5));
  const partial=ui.command(rows.get('a'),'stop');
  await new Promise(resolve=>setImmediate(resolve));
  reply(3,{project:'B',generation:8,accepted:true,error:'wake failed',control:control(8)});
  const partialResult=await partial;
  assert.deepEqual([partialResult.accepted,partialResult.error.message,ui.decorate(rows.get('a')).execution_error],[true,'wake failed','wake failed'],'an accepted request with an error was read as a refusal');
  assert.equal(ui.decorate(rows.get('a')).execution_busy,true,'an accepted request with an error dropped its wait');
  // A reply that cannot be read is unknown: not a refusal, not a success, and it releases the click.
  const lost=ui.command(rows.get('d'),'start');
  await new Promise(resolve=>setImmediate(resolve));
  replies[4]({ok:true,status:200,json:async()=>{throw new Error('broken body');}});
  const lostResult=await lost;
  assert.deepEqual([lostResult.sent,lostResult.accepted],[true,null],'an unreadable reply became a refusal or a success');
  assert.equal(ui.decorate(rows.get('d')).execution_busy,false,'an unreadable reply kept the row waiting');
  assert.equal(ui.decorate(rows.get('d')).execution_error,'broken body');
  // Sources keep their own latest generation and never share a queue.
  const foreign={project:'A',goal:'g',id:'a',seq:1,execution_control:control(2),execution:{generation:2}};
  const other=ui.command(foreign,'stop');
  await new Promise(resolve=>setImmediate(resolve));
  assert.equal(sends('A').length,1,'the other source waited on this source queue');
  assert.equal(sends('A')[0].body.expected_generation,2,'the other source used this source generation');
  reply(5,{project:'A',generation:3,accepted:true,control:control(3)});await other;
  assert.equal(ui.decorate(rows.get('a')).execution_busy,true,'another source reply released this source row');
  // A reply without an acceptance marker is unconfirmed: it stops the list and is never counted as either.
  const silent=ui.commandGroup([{project:'B',goal:'g',id:'d',seq:4},{project:'B',goal:'g',id:'b',seq:2}],'start',latest);
  await new Promise(resolve=>setImmediate(resolve));
  const beforeSilent=sends('B').length;
  reply(6,{project:'B',generation:9,control:control(9)});
  const silentOutcome=await silent;
  assert.deepEqual([silentOutcome.sent,silentOutcome.accepted,silentOutcome.refused,silentOutcome.unconfirmed,silentOutcome.unsent],[1,0,0,1,1],'an unmarked reply was counted as acceptance or refusal');
  assert.equal(silentOutcome.failed.target,'g/b','an unconfirmed reply lost the target it stopped at');
  assert.equal(sends('B').length,beforeSilent,'an unconfirmed reply did not stop the remaining targets');
  // A newer row control is what the next group send expects, not a remembered older value.
  rows.set('a',row('a',12,{execution_control:control(11)}));
  const fresh=ui.commandGroup([{project:'B',goal:'g',id:'a',seq:1}],'start',latest);
  await new Promise(resolve=>setImmediate(resolve));
  assert.equal(sends('B').at(-1).body.expected_generation,11,'a group send ignored the row control generation');
  reply(7,{project:'B',generation:12,accepted:true,control:control(12)});await fresh;
  // A source-less error body is a plain server refusal of the request: its message is kept.
  const plain=ui.command({...rows.get('d'),execution_control:control(9)},'start');
  await new Promise(resolve=>setImmediate(resolve));
  replies[8]({ok:false,status:400,json:async()=>({error:'expected one JSON object'})});
  const plainResult=await plain;
  assert.deepEqual([plainResult.accepted,plainResult.error.message],[null,'expected one JSON object'],'a source-less error became a source mismatch or lost its cause');
 } finally {globalThis.fetch=original;}
 console.log('PASS group requests: pre-send block, all fixed keys reserved before the first send, individual click and second group refused, row-control generation sent, stable order, per-source latest generation, refusal/unconfirmed mid-way stop with unsent release, accepted-with-error kept, unreadable and source-less replies kept unconfirmed');
}
