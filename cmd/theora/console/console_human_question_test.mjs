import assert from 'node:assert/strict';
import {run,flush,move,$,document,rows,push,writes,snapshot,sourceInboxes,location,V} from './console_dom_fixture.mjs';

run('t=consoleText');
// The fixture dispatches key events but does not supply native activation.
async function enterFocused() {
 const target=document.activeElement;
 assert.ok(target.matches('a[href],button'));
 if(target.dispatchEvent({type:'keydown',key:'Enter',bubbles:true,preventDefault(){this.defaultPrevented=true;}}))target.click();
 await flush();
}
const question={seq:42,chat:1,summary:'Choose <path>\nsecond\nthird',instruction:'Select a path',reason:'Human permission required'};
for(const row of rows)Object.assign(row,{status:'running',stage:'implement',attempt:1,human_questions:[question,{...question,seq:43,summary:'Another displayed question'},{...question,seq:45,chat:undefined,summary:'Next question'}]});
const notice={chat:1,title:'Goal <title>',kind:'human_question',key:'human-question:42',question_seq:42,goal:'g',task:'t',seq:1,text:question.summary,instruction:question.instruction,reason:question.reason};
const siblingQuestion={...question,seq:44,summary:'Choose a retry policy'};
rows.push({...rows[1],id:'retry',seq:2,title:'Retry',human_questions:[siblingQuestion]});
const sibling={...notice,key:'human-question:44',question_seq:44,task:'retry',seq:2,text:siblingQuestion.summary};
snapshot.inbox=[notice,sibling];sourceInboxes.set('B',[{...notice},sibling]);
const openInbox=()=>{if($('inbox').hidden)$('bell').click();};
const questionButton=label=>document.querySelectorAll('#inbox button[data-action="design-open"][data-source="B"]').find(b=>b.textContent.includes(label));
const dismissButton=label=>document.querySelectorAll('#inbox button[data-action="inbox-dismiss"][data-source="B"]').find(b=>b.getAttribute('aria-label').includes(label));
for(const label of ['T-1','T-2']) {
 await move('/design/1?source=A');await push();openInbox();
 assert.equal($('inbox-count').textContent,'4');
 const target=questionButton(label);
 assert.ok(target,`missing visible question button for ${label}`);
 assert.ok(target.textContent.includes('Goal <title>'));assert.ok(!target.textContent.includes(question.reason));
 target.focus();
 if(label==='T-2'){
  rows[1].round=2;
  await push();
  assert.equal(run('sourceViews.get("B").tasks.find(task=>task.id==="t").round'),rows[1].round);
  assert.ok(document.activeElement===questionButton('T-2'),'SSE lost focus on the second B question sharing a chat and a cross-source key');
 }
 await enterFocused();
 assert.equal(location.pathname,'/design/1');assert.equal(location.searchParams.get('source'),'B');
}
await move('/task/g/t?source=B&from=tasks');
assert.match($('detail-heading').textContent,/Beta Task/);assert.equal($('task-compose').open,true);
assert.match($('task-questions').textContent,/답할 질문 #42/);assert.ok($('task-questions').textContent.includes(question.reason));
assert.equal($('task-questions').querySelector('path'),null);assert.ok($('task-questions').textContent.includes('Choose <path>'));
const detailLink=$('task-questions').querySelector('[data-question="43"] a[data-goal-chat]');
assert.ok(detailLink);assert.equal(detailLink.textContent,'Goal 대화');
assert.equal($('task-questions').querySelector('[data-question="42"] a').href,detailLink.href);
assert.equal($('task-questions').querySelector('[data-question="45"] a'),null);
// Board SSE adds a question but carries a link only for the newest question.
const beforeBoardUpdate=rows[1].human_questions;
detailLink.focus();
rows[1].human_questions=[...beforeBoardUpdate.map(q=>({...q,chat:undefined})),{...question,seq:46,summary:'Posted later'}];
await push();
assert.ok($('task-questions').querySelector('[data-question="46"] a[data-goal-chat]'));
assert.ok(document.activeElement===$('task-questions').querySelector('[data-question="43"] a[data-goal-chat]'),'detail lost focus on a still-open question with a shared chat URL');
rows[1].human_questions=beforeBoardUpdate;
await enterFocused();
assert.equal(location.pathname,'/design/1');assert.equal(location.searchParams.get('source'),'B');
await move('/task/g/t?source=B&from=tasks');
const tell=()=>document.querySelector('#task-compose [data-action="tell"]');
assert.equal(tell().hidden,false);assert.equal(tell().textContent,'답변');
const input=$('task-message');input.value='Beta answer';input.selectionStart=2;input.selectionEnd=4;input.focus();
rows[1].status='paused';rows[1].pause_reason='user_stop';await push();
assert.equal($('task-message'),input);assert.equal(input.value,'Beta answer');assert.equal(input.selectionStart,2);assert.equal(document.activeElement,input);assert.equal(tell().hidden,false);
tell().click();await flush();
const sent=writes.find(w=>w.url.pathname==='/task/tell');assert.ok(sent);assert.equal(sent.url.searchParams.get('project'),'B');
assert.deepEqual(Object.fromEntries(new URLSearchParams(sent.options.body)),{task:'g/t',text:'Beta answer'});
assert.equal(rows[1].status,'paused');
for(const stage of ['gate','review','merge']) {
 Object.assign(rows[1],{status:'running',stage,human_questions:[]});await push();
 assert.equal(tell().hidden,false);assert.match($('task-questions').textContent,/일반 지시/);
}
Object.assign(rows[1],{status:'blocked',blocked_reason:'Older question'});await push();
assert.equal(tell().hidden,false);assert.equal(document.querySelector('#task-compose [data-action="answer"]'),null);
assert.match($('task-questions').textContent,/막힘에 대한 지시/);assert.match($('task-questions').textContent,/Older question/);
Object.assign(rows[1],{status:'paused',pause_reason:'answer_wait',human_questions:[question]});await push();
assert.equal(tell().hidden,false);assert.equal(V.taskHint(rows[1]),'답 대기');
openInbox();
const dismiss=dismissButton('T-1');assert.ok(dismiss);assert.ok(dismissButton('T-2'));
dismiss.focus();dismiss.dispatchEvent({type:'focusin',bubbles:true});
assert.equal(document.activeElement,dismiss);assert.match($('control-tip').textContent,/알림 지우기.*T-1/);
dismiss.click();await flush();
assert.equal(questionButton('T-1'),undefined);assert.ok(questionButton('T-2'));
assert.ok(document.querySelector('#inbox [data-action="design-open"][data-source="A"]'));
assert.equal(document.activeElement,dismissButton('T-2'));
assert.equal(writes.at(-1).url.pathname,'/inbox/dismiss');assert.equal(writes.at(-1).url.searchParams.get('project'),'B');
assert.deepEqual(JSON.parse(writes.at(-1).options.body),{keys:[notice.key]});
Object.assign(rows.at(-1),{status:'paused',pause_reason:'answer_wait'});
await move('/tasks?project=B');await push();
const boardLink=()=>document.querySelector('#board tr[data-task="B/g/t"] a[data-goal-chat]');
const siblingLink=()=>document.querySelector('#board tr[data-task="B/g/retry"] a[data-goal-chat]');
assert.ok(boardLink());assert.equal(boardLink().textContent,'Goal 대화');assert.equal(siblingLink().href,boardLink().href);
assert.ok(document.querySelector('#board a[data-goal-chat]')===boardLink());
siblingLink().focus();
for(const item of rows.filter(row=>row.project==='B'&&row.goal==='g'))item.goal_title='Renamed Goal';
await push();
assert.match(siblingLink().closest('tr').textContent,/Renamed Goal/);
assert.ok(document.activeElement===siblingLink(),'board lost focus on a still-waiting Task with a shared chat URL');
const before=writes.length;await enterFocused();
assert.equal(location.pathname,'/design/1');assert.equal(location.searchParams.get('source'),'B');assert.equal(writes.length,before);
console.log('PASS human questions: Goal room links in inbox, detail and board and full escaped detail question/reason, colliding-source navigation, smallest-seq target, paused draft/focus and tell source, gate/review/merge and blocked/general tell, same-Goal Task identity and dismiss key/source/focus isolation, SSE inbox, detail and board focus and Enter navigation');
