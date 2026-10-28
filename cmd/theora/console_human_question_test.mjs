import assert from 'node:assert/strict';
import {run,flush,move,$,document,rows,push,writes,snapshot,sourceInboxes,location,V} from './console_dom_fixture.mjs';

run('t=consoleText');
const question={seq:42,summary:'Choose <path>\nsecond\nthird',instruction:'Select a path',reason:'Human permission required'};
for(const row of rows)Object.assign(row,{status:'running',stage:'implement',attempt:1,task_inputs_active:true,human_questions:[question,{...question,seq:43,summary:'Next question'}]});
const notice={kind:'human_question',key:'human-question:42',question_seq:42,goal:'g',task:'t',text:question.summary,instruction:question.instruction,reason:question.reason};
snapshot.inbox=[notice];sourceInboxes.set('B',[{...notice}]);
await move('/design/1?source=A');await push();if($('inbox').hidden)$('bell').click();
assert.equal($('inbox-count').textContent,'2');
assert.ok($('inbox').textContent.includes(question.summary));assert.ok($('inbox').textContent.includes(question.reason));
const target=document.querySelector('#inbox [data-task="g/t"][data-source="B"]');target.click();await flush();
assert.equal(location.pathname,'/task/g/t');assert.equal(location.searchParams.get('source'),'B');
assert.match($('detail-heading').textContent,/Beta Task/);assert.equal($('task-compose').open,true);
assert.match($('task-questions').textContent,/답할 질문 #42/);assert.ok($('task-questions').textContent.includes(question.reason));
assert.equal($('task-questions').querySelector('path'),null);assert.ok($('task-questions').textContent.includes('Choose <path>'));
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
Object.assign(rows[1],{status:'blocked',blocked_reason:'needs_input: Older question'});await push();
assert.equal(tell().hidden,false);assert.equal(document.querySelector('#task-compose [data-action="answer"]').hidden,true);
assert.match($('task-questions').textContent,/막힘에 대한 지시/);assert.match($('task-questions').textContent,/Older question/);
Object.assign(rows[1],{status:'paused',pause_reason:'answer_wait'});await push();
assert.equal(tell().hidden,false);assert.equal(V.taskHint(rows[1]),'답 대기');
if($('inbox').hidden)$('bell').click();
const dismiss=document.querySelector('#inbox [data-action="inbox-dismiss"][data-source="B"]');dismiss.click();await flush();
assert.ok(document.querySelector('#inbox [data-task="g/t"][data-source="A"]'));assert.equal(document.querySelector('#inbox [data-task="g/t"][data-source="B"]'),null);
assert.equal(writes.at(-1).url.pathname,'/inbox/dismiss');assert.equal(writes.at(-1).url.searchParams.get('project'),'B');
console.log('PASS human questions: full escaped question/reason, colliding-source detail navigation, smallest-seq target, paused draft/focus and tell source, gate/review/merge and blocked/general tell, dismiss isolation');
