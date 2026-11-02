import assert from 'node:assert/strict';
import {boot,run,flush,move,dispatch,$,document,requests,apiOverrides,writes,storage,context,rows,location,eventStream,back,Element} from './console_dom_fixture.mjs';
const list=(project='A',page=1,task='t')=>`/api/decisions?project=${project}&goal=g&task=${task}&page=${page}`;
const detail=(seq,project='A')=>`/api/decision/${seq}?project=${project}`;
const item=(seq='9007199254740993',project='A',task='t')=>({project,seq,goal:'g',task,situation:'상황 <script>unsafe</script>\n전문',choice:'선택 & 원문',reason:'근거\n끝까지 읽기',paths:['cmd/a','cmd/b'],verdict:'redirect',at:'2026-10-15T12:00:00Z',run_id:'9007199254740995',parent_run:'2',attempt:2,round:3,lane:true,advice:[{run_id:'9',request_id:seq,status:'redirect',instruction:'판정 원문\n지시 전체',result:'',started_at:'2026-10-15T12:00:00Z',finished_at:'2026-10-15T12:01:00Z'}],response_status:'unrecorded',question_status:'unlinked',task_chat:'7',responses:[],questions:[]});
const d=item();
const page=(entries=[d],project='A',number=1,total=entries.length)=>({project,rows:entries,total,page:number,goal_options:['g']});
const tab=name=>document.querySelector(`[data-detail-tab="${name}"]`);
const head=seq=>document.querySelector(`[data-decision-seq="${seq}"]`);
const refresh=()=>document.querySelector('[data-decision-refresh]');
const deferred=()=>{let resolve,reject;const promise=new Promise((yes,no)=>{resolve=yes;reject=no;});return {promise,resolve,reject};};
const reads=()=>requests.filter(p=>p.startsWith('/api/decision')).length;
const tables=message=>eventStream.handlers.tables({data:JSON.stringify(message)});
function key(node,value) {node.focus();node.dispatchEvent({type:'keydown',key:value,bubbles:true,preventDefault(){this.defaultPrevented=true;},stopPropagation(){this.stopped=true;}});}
const verdictRows=[['waiting','대기'],['running','실행 중'],['ok','통과'],['error','실패'],['unrecorded','미기록']].map(([verdict,label],index)=>({...item(String(index+20)),verdict,label}));
apiOverrides.set(list(),page([d,...verdictRows]));apiOverrides.set(detail(d.seq),d);
await move('/task/g/t?source=A');
assert.equal(run('state.detailTab'),'log');assert.equal($('detail-decisions').hidden,true);
assert.deepEqual(document.querySelectorAll('[data-detail-tab]').map(n=>n.dataset.detailTab),['log','task','decision','goal']);
const input=$('task-message');input.value='지시 초안';input.selectionStart=2;input.selectionEnd=4;
const log=$('detail-log');log.textContent='원본 로그 유지';
const before=reads();key(tab('task'),'ArrowRight');await flush();
assert.equal(run('state.detailTab'),'decision');assert.equal(document.activeElement,tab('decision'));
assert.equal(storage.get('detailTab'),'decision');assert.equal(tab('decision').getAttribute('aria-selected'),'true');assert.equal(tab('decision').tabIndex,0);
for(const id of ['detail-log','log-pane','detail-overview','detail-goal','raw'])assert.equal($(id).hidden,true,id);
assert.equal($('detail-decisions').hidden,false);assert.ok(reads()>before);
key(tab('decision'),'End');await flush();assert.equal(run('state.detailTab'),'goal');
key(tab('goal'),'Home');assert.equal(run('state.detailTab'),'log');
key(tab('log'),'ArrowLeft');assert.equal(run('state.detailTab'),'goal');
tab('decision').click();await flush();assert.equal(reads(),before+1,'clean tab was fetched again');
for(const row of verdictRows)assert.ok(head(row.seq).textContent.includes(row.label),row.verdict);
assert.ok(head(d.seq));head(d.seq).click();await flush();
assert.equal(head(d.seq).getAttribute('aria-expanded'),'true');
// Native button activation supplies Enter/Space clicks after uncancelled keyboard input.
for(const [value,expanded] of [['Enter','false'],[' ','true']]) {
 const node=head(d.seq);assert.equal(node.tagName,'BUTTON');
 const event={type:'keydown',key:value,bubbles:true,preventDefault(){this.defaultPrevented=true;}};
 node.dispatchEvent(event);if(!event.defaultPrevented)node.click();await flush();
 assert.equal(head(d.seq).getAttribute('aria-expanded'),expanded);
}
for(const text of [d.situation,d.choice,d.reason,'cmd/a\ncmd/b','판정 원문\n지시 전체','시도 2 · 검토 3회차','미기록','연결 없음'])assert.ok($('detail-decisions').textContent.includes(text),text);
assert.equal($('detail-decisions').querySelector('script'),null);
const chat=$('detail-decisions').querySelector('[data-decision-focus="'+d.seq+':chat"]');
assert.equal(new URL(chat.href).pathname,'/design/7');assert.equal(new URL(chat.href).searchParams.get('source'),'A');assert.equal(chat.textContent,'Task 대화');
const runLink=$('detail-decisions').querySelector('[data-decision-focus="'+d.seq+':run"]');
assert.equal(new URL(runLink.href).searchParams.get('run'),d.run_id);assert.equal(new URL(runLink.href).searchParams.get('source'),'A');assert.equal(new URL(runLink.href).pathname,'/task/g/t');
await $('log-copy').onclick();assert.equal(context.copied,$('detail-decisions').textContent);assert.ok(context.copied.includes(d.reason));
assert.equal($('task-message'),input);assert.equal(input.value,'지시 초안');assert.equal(input.selectionStart,2);assert.equal(log.textContent,'원본 로그 유지');
tab('log').click();$('raw').click();await flush();const rawLog=log.textContent;
assert.ok(rawLog.includes('raw A'));tab('decision').click();await flush();
assert.equal($('raw').hidden,true);assert.equal($('raw').getAttribute('aria-pressed'),'true');assert.equal(log.textContent,rawLog);
boot(location.href);await flush();assert.equal(run('state.detailTab'),'decision');assert.ok(head(d.seq),'remembered decision tab did not load');
head(d.seq).click();await flush();
// A changed response must keep the open D, reading position and focused descendant.
const box=$('detail-decisions');box.scrollTop=217;
box.querySelector('[data-decision-focus="'+d.seq+':chat"]').focus();
apiOverrides.set(detail(d.seq),{...d,reason:'새 근거'});
await tables({project:'A',tables:['events']});await flush();
assert.equal(head(d.seq).getAttribute('aria-expanded'),'true');assert.equal(box.scrollTop,217);
assert.equal(document.activeElement.dataset.decisionFocus,d.seq+':chat');assert.equal(document.activeElement.focusOptions.preventScroll,true);assert.match(box.textContent,/새 근거/);
// Failed refresh keeps the previous data and the last observed time, unlike an empty first read.
const failure={then(_yes,no){no(new Error('fixture read failed'));}};
apiOverrides.set(list(),failure);refresh().click();await flush();
assert.match(box.textContent,/결정을 불러오지 못했습니다/);assert.match(box.textContent,/마지막 확인/);assert.match(box.textContent,/새 근거/);
box.querySelector('[data-decision-fold="error"]').open=true;box.querySelector('[data-decision-focus="error"]').focus();
await tables({project:'A',tables:['events']});await flush();assert.equal(box.querySelector('[data-decision-fold="error"]').open,true);assert.equal(document.activeElement.dataset.decisionFocus,'error');
apiOverrides.set(list(),page());refresh().click();await flush();assert.equal(box.querySelector('[role="alert"]'),null);
// Hidden detail tabs do not read; their dirty state is consumed on selection.
tab('log').click();const hiddenReads=reads();await tables({project:'A',tables:['task_inputs','design_turns']});await flush();assert.equal(reads(),hiddenReads);
tab('decision').click();await flush();assert.ok(reads()>hiddenReads);
// A second tables event during a read cannot be lost.
const held=deferred();apiOverrides.set(list(),held.promise);
const reading=tables({project:'A',tables:['runs']});await flush();
const count=reads();const second=tables({project:'A',tables:['events','design_chats']});await flush();
const fresh={...d,choice:'읽기 중 변경 반영'};apiOverrides.set(list(),page([fresh]));apiOverrides.set(detail(d.seq),fresh);held.resolve(page());await Promise.all([reading,second]);await flush();assert.ok(reads()>count);assert.ok(box.textContent.includes(fresh.choice));
apiOverrides.set(list(),page());apiOverrides.set(detail(d.seq),d);
// A hidden document defers external-source reads and fills them on its real visibility event.
const b=item('12','B');apiOverrides.set(list('B'),page([b],'B'));apiOverrides.set(detail('12','B'),b);
await move('/task/g/t?source=B');await flush();head('12').click();await flush();
const bReads=reads();document.hidden=true;dispatch('visibilitychange',{});await tables({project:'B',tables:['events']});await flush();assert.equal(reads(),bReads);
apiOverrides.set(detail('12','B'),{...b,choice:'B 복귀 갱신'});document.hidden=false;dispatch('visibilitychange',{});await flush();assert.match(box.textContent,/B 복귀 갱신/);
// Changing source while a detail read is held discards both its success and error.
for(const reject of [false,true]) {
 await move('/task/g/t?source=A');await flush();
 const late=deferred();apiOverrides.set(detail(d.seq),late.promise);head(d.seq).click();await flush();
 await move('/task/g/t?source=B');await flush();
 if(reject)late.reject(new Error('late A error'));else late.resolve({...d,reason:'late A reason'});
 await flush();assert.ok(head('12'));assert.ok(!box.textContent.includes('late A'));assert.equal(box.querySelector('[role="alert"]'),null);
 apiOverrides.set(detail(d.seq),d);
}
// Task identity is independent of source identity.
rows.push({...rows[0],id:'other',title:'Other Task'});apiOverrides.set(list('A',1,'other'),page([]));
await move('/task/g/t?source=A');await flush();const oldTask=deferred();apiOverrides.set(list(),oldTask.promise);refresh().click();await flush();
await move('/task/g/other?source=A');oldTask.resolve(page());await flush();assert.match(box.textContent,/결정 기록이 없습니다/);assert.equal(head(d.seq),null);apiOverrides.set(list(),page());
// First failure, retry and a truly empty list have different outcomes.
apiOverrides.set(list(),failure);await move('/task/g/t?source=A');await flush();assert.match(box.textContent,/결정을 불러오지 못했습니다/);assert.ok(!box.textContent.includes('결정 기록이 없습니다'));
apiOverrides.set(list(),page([]));refresh().click();await flush();assert.match(box.textContent,/결정 기록이 없습니다/);assert.equal(box.querySelector('[role="alert"]'),null);
// Direct D selection works off-page; paging does not remove its independent detail.
apiOverrides.set(list(),page([item('11')],'A',1,51));apiOverrides.set(list('A',2),page([item('10')],'A',2,51));apiOverrides.set(detail(d.seq),d);
await move('/task/g/t?source=A&decision='+d.seq);await flush();assert.equal(run('state.detailTab'),'decision');assert.equal(head(d.seq).getAttribute('aria-expanded'),'true');assert.ok(box.textContent.includes(d.reason));
box.querySelector('[data-decision-page="2"]').click();await flush();assert.ok(head('10'));assert.equal(head(d.seq).getAttribute('aria-expanded'),'true');assert.ok(box.textContent.includes(d.reason));
// A held D read must not delay or overwrite a different D at the same Task address.
const lateD=deferred();apiOverrides.set(detail('66'),lateD.promise);
await move('/task/g/t?source=A&decision=66');await flush();
apiOverrides.set(detail('67'),{...d,seq:'67',reason:'새 D 전문'});
await move('/task/g/t?source=A&decision=67');await flush();assert.ok(head('67'));assert.match(box.textContent,/새 D 전문/);
lateD.resolve({...d,seq:'66',reason:'옛 D 전문'});await flush();assert.ok(!box.textContent.includes('옛 D 전문'));
apiOverrides.set(detail('55'),item('55','A','other'));
await move('/task/g/t?source=A&decision=55');await flush();assert.match(box.textContent,/다른 Task의 결정입니다/);assert.equal(run('state.taskRef'),'g/t');
await move('/task/g/t?source=A&decision='+d.seq);await flush();box.querySelector('[data-decision-focus="'+d.seq+':chat"]').focus();
const absent={...d,task_chat:''};apiOverrides.set(detail(d.seq),absent);await tables({project:'A',tables:['design_chats']});await flush();assert.match(box.textContent,/대화 없음/);assert.equal(document.activeElement,head(d.seq));
// The history fields mirror DecisionView/DecisionResponse/DecisionQuestion, not inferred text links.
const human={seq:'9007199254741101',body:'{"human_question":{"request_id":9007199254741081,"verdict":"human","summary":"사람 선택 필요 <b>원문</b>","instruction":"사람에게 확인","reason":"권한 경계"}}'.replace('권한 경계','권한 경계 '+'사람 판단의 긴 원문 '.repeat(200)),at:d.at,chat_id:'7',turn_id:'9007199254741103',answers:[{input_id:'9007199254741105',source_turn:'9007199254741107',body:'A 유지\n사람 답 <img src=x>',at:d.at},{input_id:'9007199254741109',source_turn:'9007199254741111',body:'추가 답 & 원문',at:d.at}]};
const advice=(run_id,request_id,status,instruction,h)=>({run_id,request_id,status,run_status:status==='running'?'running':status==='error'?'failed':'succeeded',instruction:status==='error'?'':instruction,result:h?h.body.slice('{"human_question":'.length,-1):status==='running'?'':status==='error'?`{"request_id":${request_id},"error":"${instruction}"}`:`{"request_id":${request_id},"verdict":"${status}","summary":"판정 전문","instruction":"${instruction}","reason":"판정 근거"}`,started_at:d.at,finished_at:status==='running'?'':d.at,...(h?{human_question:h}:{})});
const history={...d,lane:false,parent_run:'',source_decision:'3',source_input:'9007199254741001',response_status:'recorded',question_status:'linked',responses:[
 {seq:'9007199254741121',run_id:'9007199254741123',at:d.at,situation:'첫 응답 상황',choice:'지시 수용',reason:'첫 응답 이유',source_input:human.answers[0].input_id},
 {seq:'9007199254741125',run_id:'9007199254741127',at:d.at,situation:'두 번째 응답 상황',choice:'일부 거절',reason:'두 번째 근거\n모두 읽기'}],
 advice:d.advice,
 questions:[{seq:'9007199254741081',run_id:d.run_id,question:'명시 질문\nD'+d.seq,context:'질문 맥락 <script>bad()</script>',advice:[advice('103','9007199254741081','error','판정 실패'),advice('105','9007199254741081','human','사람에게 확인',human)]},
 {seq:'9007199254741083',run_id:d.run_id,question:'두 번째 질문',context:'후속 맥락',advice:[advice('107','9007199254741083','answer','검토자 답 원문')]},
 {seq:'9007199254741085',run_id:d.run_id,question:'진행 질문',context:'',advice:[advice('109','9007199254741085','running','')]},
 {seq:'9007199254741087',run_id:d.run_id,question:'미판정 질문',context:'',advice:[]},
 {seq:'9007199254741089',run_id:d.run_id,question:'답 대기 질문',context:'사람 답을 기다림',advice:[advice('111','9007199254741089','human','추가 판단 요청',{...human,seq:'9007199254741113',body:'{"human_question":{"request_id":9007199254741089,"verdict":"human","summary":"추가 판단","instruction":"추가 판단 요청","reason":"사람 소유"}}',chat_id:'',turn_id:'',answers:[]})]}]};
apiOverrides.set(list(),page([history]));apiOverrides.set(detail(d.seq),history);refresh().click();await flush();
for(const text of ['원천 결정','원천 입력','#'+history.source_input,'기록됨','사람 판단 필요','답변','미기록','실행 중','답 미기록',...history.responses.flatMap(r=>[r.situation,r.choice,r.reason,r.seq,r.run_id]),...history.questions.flatMap(q=>[q.question,q.context,q.seq]),...human.answers.flatMap(a=>[a.body,a.input_id,a.source_turn]),human.body,human.seq,human.turn_id,'판정 근거','검토자 답 원문'])assert.ok(box.textContent.includes(text),text);
assert.equal(box.querySelector('script'),null);assert.equal(box.querySelector('img'),null);
const related=()=>box.querySelector('[data-decision-focus="'+d.seq+':question:9007199254741081:105:human:chat"]');
assert.equal(new URL(related().href).pathname,'/design/7');assert.equal(new URL(related().href).searchParams.get('source'),'A');assert.match(related().textContent,/관련 대화/);
assert.equal(box.querySelector('[data-decision-focus="'+d.seq+':chat"]'),null,'linked room was advertised as an unrelated Task room');
related().click();await flush();assert.equal(run('screen'),'design');assert.equal(run('state.source'),'A');assert.equal(location.pathname,'/design/7');
await back(-1);await flush();assert.equal(run('state.detailTab'),'decision');assert.equal(head(d.seq).getAttribute('aria-expanded'),'true');
const responseLink=box.querySelector('[data-decision-focus="'+d.seq+':response:'+history.responses[1].seq+':decision"]');
assert.equal(new URL(responseLink.href).searchParams.get('decision'),history.responses[1].seq);
assert.equal(new URL(responseLink.href).searchParams.get('source'),'A');
assert.equal(new URL(box.querySelector('[data-decision-focus="'+d.seq+':source"]').href).searchParams.get('decision'),'3');
const rawKey=d.seq+':question:9007199254741081:105:human:body';
const raw=()=>box.querySelector('[data-decision-focus="'+rawKey+'"]');
assert.equal(raw().textContent,human.body);raw().parentElement.scrollTop=93;raw().focus();box.scrollTop=217;
box.querySelector('[data-decision-focus="'+rawKey+':copy"]').click();await flush();assert.equal(context.copied,human.body);
// Stable source identities keep focus even if another judgment is inserted before it.
history.questions[0].advice.unshift(advice('102','9007199254741081','error','앞선 실패'));
apiOverrides.set(detail(d.seq),history);await tables({project:'A',tables:['task_inputs','design_turns']});await flush();
assert.equal(document.activeElement.dataset.decisionFocus,rawKey);assert.equal(raw().parentElement.scrollTop,93);assert.equal(box.scrollTop,217);assert.equal(head(d.seq).getAttribute('aria-expanded'),'true');
// A hidden browser box exposes zero offsets; only the visible DOM owns a reading position.
const offsets=['scrollTop','scrollLeft'].map(name=>[name,Object.getOwnPropertyDescriptor(Element.prototype,name)]);
let hiddenOffsets=0;
for(const [name,descriptor] of offsets)Object.defineProperty(Element.prototype,name,{...descriptor,
 get(){if(this.closest('[hidden]')){if(this.closest('#detail-decisions'))hiddenOffsets++;return 0;}return descriptor.get.call(this);},
 set(value){if(!this.closest('[hidden]'))descriptor.set.call(this,value);}
});
try {
 for(const failed of [false,true]) {
  const places=[...box.querySelectorAll('[data-decision-scroll]')].map((node,index)=>{
   node.scrollTop=node.querySelector('.source-text').textContent.length>1000?41+index:0;node.scrollLeft=0;return [node.dataset.decisionScroll,node.scrollTop,node.scrollLeft];
  });
  assert.ok(places.length>1);assert.ok(places.some(([,top])=>top>0));box.scrollTop=217;box.scrollLeft=0;
  const inFlight=deferred();apiOverrides.set(detail(d.seq),inFlight.promise);refresh().click();await flush();
  const kept=raw();tab('log').focus();tab('log').click();
  const changed={...history,reason:'숨김 중 받은 새 근거'};
  if(failed)inFlight.reject(new Error('숨김 중 조회 실패'));else inFlight.resolve(changed);
  await flush();
  assert.equal(hiddenOffsets,0,'hidden offsets were treated as a reading position');
  assert.equal(raw(),kept,'hidden response replaced the reading DOM');assert.equal(document.activeElement,tab('log'));
  const afterRead=reads();tab('decision').focus();tab('decision').click();await flush();
  assert.equal(reads(),afterRead,'completed hidden read was fetched again instead of painted');
  assert.equal(box.scrollTop,217);assert.equal(box.scrollLeft,0);assert.equal(head(d.seq).getAttribute('aria-expanded'),'true');
  for(const [key,top,left] of places){const node=box.querySelector('[data-decision-scroll="'+key+'"]');assert.equal(node.scrollTop,top,key);assert.equal(node.scrollLeft,left,key);}
  assert.equal(document.activeElement,tab('decision'));
  if(failed){assert.match(box.textContent,/숨김 중 조회 실패/);assert.match(box.textContent,/마지막 확인/);}
  else assert.match(box.textContent,/숨김 중 받은 새 근거/);
  console.log(`PASS hidden in-flight ${failed?'error':'success'}: zero hidden offset reads, reading DOM kept, pending result painted on return without GET, panel/raw scroll and selected-tab focus kept`);
 }
}finally{for(const [name,descriptor] of offsets)Object.defineProperty(Element.prototype,name,descriptor);}
// Losing a display removes only that link: canonical question/answers remain, and Task room is distinct.
const noDisplay=structuredClone(history);delete noDisplay.questions[0].advice.at(-1).human_question.chat_id;delete noDisplay.questions[0].advice.at(-1).human_question.turn_id;
related().focus();apiOverrides.set(detail(d.seq),noDisplay);await tables({project:'A',tables:['design_chats']});await flush();
assert.equal(related(),null);assert.equal(document.activeElement,head(d.seq));
assert.ok(box.textContent.includes(human.answers[0].body));
const separate=box.querySelector('[data-decision-focus="'+d.seq+':chat"]');assert.equal(separate.textContent,'Task 대화');assert.equal(new URL(separate.href).pathname,'/design/7');
assert.equal(writes.length,0,'read-only interactions wrote state');
console.log('PASS ConsoleDecisionTab: keyboard/memory/hiding/copy and raw log/draft kept; full decision/advice/multiple responses/questions/human answers and source identities; related chat round-trip vs separate Task chat; empty/error/retry, late source/Task/address replies, tables during read/hidden return, open/scroll/focus continuity including raw text and error, off-page D, zero writes');
console.log(`Environment: ${process.version} ${process.platform}/${process.arch}; shipped console assets, isolated DOM/API, actual history JSON field names; browser layout/touch/IME and merged reader integration not tested`);
