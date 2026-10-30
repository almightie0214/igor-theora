import assert from 'node:assert/strict';
import {boot,run,flush,move,dispatch,$,document,requests,apiOverrides,writes,storage,context,rows,location} from './console_dom_fixture.mjs';
const list=(project='A',page=1,task='t')=>`/api/decisions?project=${project}&goal=g&task=${task}&page=${page}`;
const detail=(seq,project='A')=>`/api/decision/${seq}?project=${project}`;
const item=(seq='9007199254740993',project='A',task='t')=>({project,seq,goal:'g',task,situation:'상황 <script>unsafe</script>\n전문',choice:'선택 & 원문',reason:'근거\n끝까지 읽기',paths:['cmd/a','cmd/b'],verdict:'redirect',at:'2026-10-15T12:00:00Z',run_id:'9007199254740995',parent_run:'2',attempt:2,round:3,lane:true,advice:[{run_id:'9',request_id:seq,status:'redirect',instruction:'판정 원문\n지시 전체',result:'',started_at:'2026-10-15T12:00:00Z',finished_at:'2026-10-15T12:01:00Z'}],response_status:'unrecorded',question_status:'unlinked',task_chat:'7'});
const d=item();
const page=(entries=[d],project='A',number=1,total=entries.length)=>({project,rows:entries,total,page:number,goal_options:['g']});
const tab=name=>document.querySelector(`[data-detail-tab="${name}"]`);
const head=seq=>document.querySelector(`[data-decision-seq="${seq}"]`);
const refresh=()=>document.querySelector('[data-decision-refresh]');
const deferred=()=>{let resolve,reject;const promise=new Promise((yes,no)=>{resolve=yes;reject=no;});return {promise,resolve,reject};};
const reads=()=>requests.filter(p=>p.startsWith('/api/decision')).length;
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
assert.equal(new URL(runLink.href).searchParams.get('run'),d.run_id);
await $('log-copy').onclick();assert.equal(context.copied,$('detail-decisions').textContent);assert.ok(context.copied.includes(d.reason));
assert.equal($('task-message'),input);assert.equal(input.value,'지시 초안');assert.equal(input.selectionStart,2);assert.equal(log.textContent,'원본 로그 유지');
boot(location.href);await flush();assert.equal(run('state.detailTab'),'decision');assert.ok(head(d.seq),'remembered decision tab did not load');
head(d.seq).click();await flush();
// A changed response must keep the open D, reading position and focused descendant.
const box=$('detail-decisions');box.scrollTop=217;
box.querySelector('[data-decision-focus="'+d.seq+':chat"]').focus();
apiOverrides.set(detail(d.seq),{...d,reason:'새 근거'});
await run('readPanels({project:"A",tables:["events"]})');await flush();
assert.equal(head(d.seq).getAttribute('aria-expanded'),'true');assert.equal(box.scrollTop,217);
assert.equal(document.activeElement.dataset.decisionFocus,d.seq+':chat');assert.equal(document.activeElement.focusOptions.preventScroll,true);assert.match(box.textContent,/새 근거/);
// Failed refresh keeps the previous data and the last observed time, unlike an empty first read.
const failure={then(_yes,no){no(new Error('fixture read failed'));}};
apiOverrides.set(list(),failure);refresh().click();await flush();
assert.match(box.textContent,/결정을 불러오지 못했습니다/);assert.match(box.textContent,/마지막 확인/);assert.match(box.textContent,/새 근거/);
apiOverrides.set(list(),page());refresh().click();await flush();assert.equal(box.querySelector('[role="alert"]'),null);
// Hidden detail tabs do not read; their dirty state is consumed on selection.
tab('log').click();const hiddenReads=reads();await run('readPanels({project:"A",tables:["task_inputs","design_turns"]})');await flush();assert.equal(reads(),hiddenReads);
tab('decision').click();await flush();assert.ok(reads()>hiddenReads);
// A second tables event during a read cannot be lost.
const held=deferred();apiOverrides.set(list(),held.promise);
const reading=run('readPanels({project:"A",tables:["runs"]})');await flush();
const count=reads();const second=run('readPanels({project:"A",tables:["events","design_chats"]})');await flush();
apiOverrides.set(list(),page());held.resolve(page());await Promise.all([reading,second]);await flush();assert.ok(reads()>count);
// A hidden document defers external-source reads and fills them on its real visibility event.
const b=item('12','B');apiOverrides.set(list('B'),page([b],'B'));apiOverrides.set(detail('12','B'),b);
await move('/task/g/t?source=B');await flush();head('12').click();await flush();
const bReads=reads();document.hidden=true;await run('readPanels({project:"B",tables:["events"]})');await flush();assert.equal(reads(),bReads);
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
const absent={...d,task_chat:''};apiOverrides.set(detail(d.seq),absent);await run('readPanels({project:"A",tables:["design_chats"]})');await flush();assert.match(box.textContent,/대화 없음/);assert.equal(document.activeElement,head(d.seq));
assert.equal(writes.length,0,'read-only interactions wrote state');
console.log('PASS ConsoleDecisionTab: keyboard/memory/hiding/copy, full decision/advice/source links, empty/error/retry, source/Task/address guards, tables during read, hidden return, open/scroll/focus continuity, off-page D and read-only behavior');
