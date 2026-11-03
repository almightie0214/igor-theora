import assert from 'node:assert/strict';
import {body,requests,E} from './console_dom_fixture.mjs';

{
 const original=globalThis.fetch,calls=[],replies=[],control={available:true,generation:10};
 const ui=E.create({paint(){}}),task={project:'A',goal:'g',id:'t',execution_control:control};
 globalThis.fetch=async(path,options)=>{calls.push({path,body:JSON.parse(options.body)});return new Promise(resolve=>replies.push(resolve));};
 const reply=(generation)=>replies.at(-1)({ok:true,status:200,json:async()=>({project:'A',accepted:true,generation,control:{...control,generation}})});
 try {
  const start=ui.command(task,'start'),goals=['b','a'],priority=ui.priority('A',goals,control);goals.reverse();
  const duplicate=await ui.priority('A',[],control);assert.equal(duplicate.sent,false);
  await new Promise(resolve=>setImmediate(resolve));assert.equal(calls.length,1);assert.equal(calls[0].path,'/execution?project=A');
  reply(11);await start;await new Promise(resolve=>setImmediate(resolve));
  assert.deepEqual(calls[1],{path:'/execution/priority?project=A',body:{project:'A',goals:['b','a'],expected_generation:11}});
  const stop=ui.command({...task,id:'other'},'stop');await new Promise(resolve=>setImmediate(resolve));assert.equal(calls.length,2);
  reply(12);await priority;await new Promise(resolve=>setImmediate(resolve));
  assert.equal(calls[2].body.expected_generation,12);assert.equal(calls[2].body.action,'stop');reply(13);await stop;
  const clear=ui.priority('A',[],control);await new Promise(resolve=>setImmediate(resolve));assert.deepEqual(calls[3].body.goals,[]);
  reply(14);await clear;
 } finally {globalThis.fetch=original;}
 console.log('PASS priority requests share the execution queue: start → priority → stop use reply generations, fixed Goal order, duplicate priority held, empty list accepted');
}

{
 const original=globalThis.fetch, calls=[], applied=[], replies=[];
 const control={available:true,generation:1};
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
{
 const original=globalThis.fetch,control=generation=>({available:true,generation});
 const row=(project,id,generation=1)=>({project,goal:'g',id,seq:Number(id)||1,execution_control:control(generation),execution:{generation}});
 const tick=()=>new Promise(resolve=>setImmediate(resolve));
 try {
  for(const [mode,accepted,reason] of [
   ['refused',false,'generation changed'],['wake',true,'wake failed'],['lost',null,'network lost'],
   ['broken',null,'broken body'],['foreign',null,'명령 출처가 일치하지 않습니다.'],
   ['silent',null,'명령 접수를 확인할 수 없습니다.'],['plain',null,'expected one JSON object']
  ]) {
   const calls=[],replies=[],targets=[row('C','1',30),row('B','2',20),row('A','2',10),row('B','1',20),row('A','1',10)];
   const latest=ref=>targets.find(t=>t.project===ref.project && t.id===ref.id);
   const ui=E.create({paint(){}});
   globalThis.fetch=async(path,options)=>{calls.push({path,body:JSON.parse(options.body)});return new Promise((resolve,reject)=>replies.push({resolve,reject}));};
   const group=ui.commandGroup(targets,'start',latest);await tick();
   assert.deepEqual(calls[0],{path:'/execution?project=A',body:{project:'A',scope:'tasks',action:'start',targets:['g/1','g/2'],expected_generation:10}});
   const single=await ui.command(row('B','1',20),'stop');assert.equal(single.sent,false);
   const twice=await ui.commandGroup([row('C','1',30)],'stop',latest);
   assert.deepEqual([twice.sent,twice.unsent,twice.failed.reason],[0,1,'이미 진행 중인 일괄 요청이 있습니다.']);
   assert.equal(ui.decorate(row('C','1',30)).execution_pending,'start');
   replies[0].resolve({ok:true,status:200,json:async()=>({project:'A',generation:11,accepted:true,control:control(11)})});await tick();
   assert.deepEqual(calls[1],{path:'/execution?project=B',body:{project:'B',scope:'tasks',action:'start',targets:['g/1','g/2'],expected_generation:20}});
   if(mode==='lost')replies[1].reject(new Error(reason));
   else replies[1].resolve({ok:mode==='silent',status:mode==='silent'?200:500,json:async()=>{
    if(mode==='broken')throw new Error(reason);
    if(mode==='foreign')return {project:'A',accepted:true,generation:99,control:control(99)};
    if(mode==='plain')return {error:reason};
    return {project:'B',generation:21,control:control(21),...(mode==='silent'?{}:{accepted,error:reason})};
   }});
   const outcome=await group;
   assert.deepEqual([outcome.total,outcome.sent,outcome.accepted,outcome.refused,outcome.unconfirmed,outcome.unsent],
    [5,4,accepted===true?4:2,accepted===false?2:0,accepted===null?2:0,1],mode);
   assert.deepEqual(outcome.failed,{project:'B',target:'g/1',reason,accepted},mode);
   assert.equal(calls.length,2,'the first failed project did not stop the remaining project');
   for(const id of ['1','2']) {
    assert.equal(ui.decorate(row('A',id,10)).execution_busy,true);
    assert.equal(ui.decorate(row('A',id,11)).execution_busy,false);
    assert.equal(ui.decorate(row('B',id,20)).execution_busy,accepted===true,mode);
    assert.equal(ui.decorate(row('B',id,20)).execution_error,reason,mode);
   }
   const released=ui.command(row('C','1',30),'start');await tick();assert.equal(calls.length,3);
   assert.equal(calls[2].body.expected_generation,30);
   replies[2].resolve({ok:true,status:200,json:async()=>({project:'C',accepted:true,generation:31,control:control(31)})});await released;
  }
  // All fixed targets are checked before any project is sent, including a later project's missing target.
  const ui=E.create({paint(){}}),targets=[row('A','1'),row('B','1')],calls=[],replies=[];
  globalThis.fetch=async(path,options)=>{calls.push(JSON.parse(options.body));return new Promise(resolve=>replies.push(resolve));};
  const absent=await ui.commandGroup(targets,'stop',ref=>ref.project==='B'?null:targets.find(t=>t.project===ref.project));
  assert.deepEqual([absent.sent,absent.unsent,absent.failed.project],[0,2,'B']);assert.equal(calls.length,0);
  const busy=ui.command(row('A','9'),'start');await tick();
  let available=true,generation=1;
  const latest=ref=>available?{...ref,execution_control:control(generation)}:null;
  const queued=ui.commandGroup([row('A','1')],'stop',latest);
  available=false;
  replies[0]({ok:true,status:200,json:async()=>({project:'A',accepted:true,generation:2,control:control(2)})});await busy;
  const stale=await queued;assert.equal(stale.unsent,1);assert.equal(calls.length,1,'a target removed while queued was sent');
  available=true;generation=7;
  const fresh=ui.commandGroup([row('A','1')],'stop',latest);await tick();assert.equal(calls[1].expected_generation,7);
  const next=ui.command(row('A','3',1),'start');await tick();assert.equal(calls.length,2);
  replies[1]({ok:true,status:200,json:async()=>({project:'A',accepted:true,generation:8,control:control(8)})});await fresh;await tick();
  assert.equal(calls[2].expected_generation,8,'the batch left the shared source queue');
  replies[2]({ok:true,status:200,json:async()=>({project:'A',accepted:true,generation:9,control:control(9)})});await next;
 } finally {globalThis.fetch=original;}
 console.log('PASS batch requests: stable project/list order, source generations and queue, atomic per-project acceptance/refusal/unconfirmed/wake outcomes, fixed reservations, unsent release, all-target preflight and queued-target revalidation');
}
