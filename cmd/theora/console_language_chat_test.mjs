import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
import {webcrypto} from 'node:crypto';
import * as F from './console_dom_fixture.mjs';
const {run,move,flush,$,document,Element,apiOverrides,snapshot,writes,V,push}=F;
const code=process.argv[2],english=code==='en';
const hangul=/[\u1100-\u11ff\u3130-\u318f\uac00-\ud7af]/;
const authored=['사용자 프로젝트','사람이 쓴 질문','agent가 쓴 답','리뷰어가 쓴 답','카드 질문 원문','카드 설명 원문','선택지 원문','선택지 설명 원문','덧붙인 사용자 글','승인 사유 원문','주입 자료 원문','사용자 초안','사용자 제목','사용자가 직접 쓴 retro 카드 메모'];
const withoutAuthored=text=>authored.reduce((out,value)=>out.replaceAll(value,''),text);
function translated(root) {
 assert.ok(root,'missing rendered chat surface');
 if(!english)return;
 const copy=root.cloneNode(true);
 for(const node of copy.querySelectorAll('[data-user]'))node.remove();
 assert.doesNotMatch(withoutAuthored(copy.textContent),hangul,root.id||root.className);
 for(const node of [copy,...copy.querySelectorAll('*')])for(const key of ['aria-label','aria-description','title','placeholder','data-tip'])assert.doesNotMatch(withoutAuthored(node.getAttribute(key)||''),hangul,key);
}
function render(html) {const node=new Element();node.innerHTML=html;document.body.append(node);return node;}
const target={provider:'codex',model:'model-a',effort:'high',context_tokens:100000};
const settings={assistant:{name:'',mode:'sandbox',folders:[],rules:[],detect_threshold:0.65},design_model:target,roles:{reviewer:[target]},models_shown:['codex:model-a'],models:{codex:[{id:'model-a',context_tokens:100000,reasoning_efforts:['low','high']}]}};
const rawReview='설계 검토 r2 (run 9)',rawStop='사용자가 생성을 정지했습니다.';
const reviewBody=authored[3]+'\n\n설계 리뷰 r99: PASS.\n\n1. [blocking] draft.md — '+authored[2];
const reviseHead='# Review findings\n반영한 판본은 draft_action review으로 다시 제안한다.\n';
// Old and new stored heads sit side by side so both must render as the same 검토 head.
const reviews=[
 {id:10,text:'설계 검토 · draft r2',answer:'설계 검토 r2: PASS. '+reviewBody,koRequest:'설계 검토 · draft r2',enRequest:'Design review · draft r2',koHead:'설계 검토 r2: PASS. ',enHead:'Design review r2: PASS. ',body:true},
 {id:16,text:'설계 리뷰 · draft r2',answer:'설계 리뷰 r2: PASS. '+reviewBody,koRequest:'설계 검토 · draft r2',enRequest:'Design review · draft r2',koHead:'설계 검토 r2: PASS. ',enHead:'Design review r2: PASS. ',body:true},
 {id:11,text:'설계 검토 · draft r3',answer:'설계 검토 r3: 수정 요청 — blocking 2, minor 1\n'+reviewBody,koRequest:'설계 검토 · draft r3',enRequest:'Design review · draft r3',koHead:'설계 검토 r3: 수정 요청 — blocking 2, minor 1\n',enHead:'Design review r3: Changes requested — blocking 2, minor 1\n',body:true},
 {id:17,text:'설계 리뷰 · draft r3',answer:'설계 리뷰 r3: 수정 요청 — blocking 2, minor 1\n'+reviewBody,koRequest:'설계 검토 · draft r3',enRequest:'Design review · draft r3',koHead:'설계 검토 r3: 수정 요청 — blocking 2, minor 1\n',enHead:'Design review r3: Changes requested — blocking 2, minor 1\n',body:true},
 {id:12,text:'설계 검토 · draft r4',answer:'설계 검토 r4: PASS (run 9 재사용).',koRequest:'설계 검토 · draft r4',enRequest:'Design review · draft r4',koHead:'설계 검토 r4: PASS (run 9 재사용).',enHead:'Design review r4: PASS (run 9 reused).',body:false},
 {id:18,text:'설계 리뷰 · draft r4',answer:'설계 리뷰 r4: PASS (run 9 재사용).',koRequest:'설계 검토 · draft r4',enRequest:'Design review · draft r4',koHead:'설계 검토 r4: PASS (run 9 재사용).',enHead:'Design review r4: PASS (run 9 reused).',body:false}
];
const revises=[
 {id:19,text:reviseHead+'설계 검토 r1 (run 9)의 지적을 반영한다.\n'+reviewBody},
 {id:20,text:reviseHead+'설계 리뷰 r1 (run 9)의 지적을 반영한다.\n'+reviewBody}
];
const room={chat:{id:7,project:'A',project_name:authored[0],title:'retro 카드 12',mode:'sandbox',folders:[],model:target,pending_choice:5},turns:[
 {id:1,kind:'review',text:rawReview,answer:authored[3],delivery:'done'},
 {id:21,kind:'review',text:'설계 리뷰 r3 (run 11)',answer:authored[3],delivery:'done'},
 {id:14,text:'retro 카드 12를 상담하자',answer:authored[2],delivery:'done'},
 {id:15,text:authored[13],answer:authored[2],delivery:'done'},
 {id:2,text:authored[1],error:rawStop,delivery:'done'},
 {id:3,text:authored[1],answer:authored[2],delivery:'done',answered_model:'model-a',created_at:'2026-01-01T01:00:00Z',answered_at:'2026-01-01T01:01:02Z',usage:{uncached:2,cached:3,output:4}},
 {id:4,text:authored[1],delivery:'queued',edit_version:1},
 {id:5,text:authored[1],answer:authored[2],delivery:'done',decision:{questions:[{title:authored[4],description:authored[5],recommended:'keep',options:[{id:'keep',label:authored[6],description:authored[7]}]}]}},
 ...reviews.map(({id,text,answer})=>({id,kind:'review',text,answer,delivery:'done'})),
 ...revises.map(({id,text})=>({id,kind:'revise',text,answer:authored[2],delivery:'done'})),
 {id:13,text:'설계 리뷰 · draft r2',answer:'설계 리뷰 r2: PASS. '+reviewBody,delivery:'done'}
],drafts:[{id:'draft',title:authored[12],revision:2,ready:true,body:{design:authored[11],tasks:[]}}]};
apiOverrides.set('/api/settings',settings);
apiOverrides.set('/api/design',{chats:[room.chat,{id:8,project:'A',project_name:authored[0],title:authored[1],pending:true,unread_answers:1},{id:9,project:'A',title:authored[12],error:'failure',unread_errors:2}]});
apiOverrides.set('/api/design/7',room);
apiOverrides.set('/design/choice/answer',{chat:7,turn:6});
run('globalThis').crypto=webcrypto;
run('globalThis').TextEncoder=TextEncoder;
run('globalThis').TextDecoder=TextDecoder;
run('globalThis').btoa=btoa;
run('ResizeObserver.prototype.disconnect=function(){}; MutationObserver.prototype.disconnect=function(){}; state.snapshot.providers=[{id:"codex",name:"Codex",connected:true}];');
const designCode=(await readFile(new URL('./console/design.js',import.meta.url),'utf8')).replace(/^import .*;\r?\n/gm,'').replace('export function create','function create');
run(`Object.assign(design,(()=>{${designCode}\nreturn create(get,post,navigate,fail,()=>view(++state.serial),drawLogRun,toast);})());`);
await move('/design/7?source=A');
assert.ok($('design-text'));assert.ok($('design-model'));assert.ok(document.querySelector('[data-choice="5"]'));
for(const review of reviews){
 const request=document.querySelector(`[data-message="${review.id}:system"]`),answer=document.querySelector(`[data-message="${review.id}:answer"] div[data-user]`);
 assert.ok(request);assert.ok(answer);
 assert.equal(request.textContent.trim(),english?review.enRequest:review.koRequest);
 const header=english?review.enHead:review.koHead;
 assert.equal(answer.querySelector('p').textContent,header+(review.body?authored[3]:''));
 if(english)assert.doesNotMatch(answer.querySelector('p').textContent.slice(0,header.length),hangul);
 if(review.body){assert.equal(answer.querySelector('li').textContent,'[blocking] draft.md — '+authored[2]);assert.equal(answer.querySelectorAll('p')[1].textContent,'설계 리뷰 r99: PASS.');}
}
// The revise label gets its revision from the head of either stored form; the details keep the stored text.
for(const revise of revises){
 const card=document.querySelector(`[data-message="${revise.id}:system"]`);
 assert.ok(card,revise.id+' revise turn missing');
 assert.equal(card.querySelector('p').textContent.trim(),english?'Address review findings · r1':'검토 지적 반영 · r1');
 assert.equal(card.querySelector('details summary').textContent,english?'View review findings':'검토 지적 보기');
 assert.match(card.querySelector('details pre').textContent,new RegExp(revise.text.split('\n')[2].replace(/[.*+?^${}()|[\]\\]/g,'\\$&')));
}
assert.equal(document.querySelector('[data-message="13:user"] .design-message').textContent,'설계 리뷰 · draft r2');
assert.equal(document.querySelector('[data-message="13:answer"] div[data-user] p').textContent,'설계 리뷰 r2: PASS. '+authored[3]);
translated($('content'));
const titles=document.querySelector('.design-list').querySelectorAll('a.design-chat strong').map(node=>node.textContent);
assert.ok(titles.some(title=>(english?/^Retrospective card 12$/:/^회고 카드 12$/).test(title)),JSON.stringify(titles));
assert.equal(document.querySelector('[data-message="14:user"] .design-message').textContent,english?'Let\'s discuss retrospective card 12':'회고 카드 12를 상담하자');
assert.equal(document.querySelector('[data-message="15:user"] .design-message').textContent,authored[13]);
assert.match(document.querySelector('[data-message="1:system"]').textContent,english?/Design review r2 \(run 9\)/i:/설계 검토 r2 \(run 9\)/);
assert.match(document.querySelector('[data-message="21:system"]').textContent,english?/Design review r3 \(run 11\)/i:/설계 검토 r3 \(run 11\)/);
assert.equal(document.querySelector('[data-message="2:answer"] .error-text').textContent,english?'The user stopped generation.':rawStop);
assert.match(document.querySelector('[data-message="3:user"]').textContent,/사람이 쓴 질문/);
assert.match(document.querySelector('[data-message="3:answer"]').textContent,/agent가 쓴 답/);
assert.match(document.querySelector('.design-draft-body').textContent,/사용자 초안/);
if(english)assert.doesNotMatch(document.querySelector('.design-heading .assistant-answer-heading').textContent,hangul);
console.log('PASS '+code+' real chat list/composer/draft, raw review/stopped/code-title English display and unchanged human/agent text');

const card=document.querySelector('[data-choice="5"]');
assert.match(card.textContent,/카드 질문 원문/);assert.match(card.textContent,/선택지 원문/);
assert.equal(card.querySelector('[data-choice-note]'),null);
const option=card.querySelector('[data-choice-option="keep"]');assert.ok(option);option.onchange();
assert.equal(card.querySelectorAll('[data-choice-option]').length,1);
const note=card.querySelector('textarea[data-choice-note]');assert.ok(note);
const noteHint=english?'Add a note (optional)':'덧붙이기 (선택)';
assert.equal(note.getAttribute('aria-label'),noteHint);assert.equal(note.placeholder,noteHint);
assert.equal(card.querySelector('input[type="file"]'),null);
note.value='  '+authored[8]+'\n원문 그대로  ';note.oninput();
assert.equal(card.querySelector('legend').textContent,english?'Choose an answer':'답을 선택하세요');
translated(card);translated(document.querySelector('.design-input'));
assert.equal($('design-text').disabled,false,'pending decision must not lock the composer');
assert.equal($('design-attach').disabled,false);
assert.equal($('design-text').placeholder,english?'Sending a message closes the decision card':'글을 보내면 결정 카드가 닫힙니다');
card.querySelector('[data-choice-advance]').click();await flush();
const answer=writes.filter(item=>item.url.pathname==='/design/choice/answer').at(-1);assert.ok(answer,'the displayed decision button did not send');
const answerBody=JSON.parse(answer.options.body);
assert.equal(answerBody.chat,7);assert.equal(answerBody.source_turn_id,5);
assert.deepEqual(answerBody.answers,[{option_id:'keep',text:'  '+authored[8]+'\n원문 그대로  '}]);
assert.equal(answer.url.searchParams.get('project'),'A');
console.log('PASS '+code+' decision legend/note/composer hints translate, composer stays available, and selection sends the original note unchanged');

// Application-generated text inside data-user approval code is checked separately.
const asks=['pending','allow','deny','expired'].map((status,index)=>({run:42,status,request:{kind:'edit',tool:'edit_file',seq:index+1,at:'2099-01-01T00:00:00Z',path:status==='pending'?'/notes/draft.txt':'/notes/사용자 초안.txt',bytes:42,old:authored[1],new:authored[2],reason:authored[9],outside:true}}));
const assistantTurn={id:12,asks,blocked:[{source:'web',text:authored[10]}],undo:['/notes/draft.txt']};
const assistant=render(V.assistantApprovals(assistantTurn)+V.assistantUndo(assistantTurn));
translated(assistant);
assert.equal(assistant.querySelector('.assistant-ask h3').textContent,english?'🔐 Approval request':'🔐 승인 요청');
assert.equal(assistant.querySelector('.assistant-blocked summary').textContent,english?'⚠ Suspected injection flagged: web':'⚠ 주입 의심 표시: web');
const approvalCode=assistant.querySelector('.assistant-ask code').textContent;
if(english)assert.doesNotMatch(withoutAuthored(approvalCode),hangul);
assert.match(approvalCode,/사람이 쓴 질문/);assert.match(approvalCode,/agent가 쓴 답/);
assert.match(assistant.querySelector('.assistant-reason').textContent,/승인 사유 원문/);
const askStatuses=assistant.querySelectorAll('[data-ask-result]');
assert.equal(askStatuses.length,3);
for(const [index,expected] of [[0,english?'Edit ·  · Approved this time':'고치기 ·  · 이번 승인'],[2,english?'Edit ·  · Expired · Not executed':'고치기 ·  · 만료 · 실행하지 않음']]){
 const copy=askStatuses[index].cloneNode(true);copy.querySelector('[data-user]').remove();
 assert.equal(copy.textContent,expected);
}
for(const result of askStatuses){
 assert.equal(result.querySelector('[data-user]').textContent,'사용자 초안.txt');
 const copy=result.cloneNode(true);
 for(const node of copy.querySelectorAll('[data-user]'))node.remove();
 if(english)assert.doesNotMatch(copy.textContent,hangul);
}
translated(render(V.assistantSettings(settings.assistant)));
translated(render(V.mcpContent({servers:[]})));
console.log('PASS '+code+' assistant approval status/code framing and profile/MCP surfaces translate without changing authored operands');
assistant.remove();

await move('/design?source=A');translated($('content'));
$('design-model').click();translated($('design-model-menu'));
$('design-model-menu').hidePopover();
console.log('PASS '+code+' new chat and opened model picker use the selected language');

for(const [levels,ko,en,disabled] of [
 [undefined,'지원 미확인','Support unconfirmed',true],
 [[],'강도 미지원','Effort unsupported',true],
 [['low','medium'],'지원 목록에 없음','Not in supported list',false],
 [['low','high'],'','',false]
]){
 const capability={id:'model-a',context_tokens:100000,...(levels?{reasoning_efforts:levels}:{})};
 settings.models.codex=[capability];
 await move('/tasks');await move('/design?source=A');
 const expected=english?en:ko;
 assert.equal($('design-effort').value,'high');assert.equal($('design-reasoning').disabled,disabled);
 assert.equal($('design-effort-note').textContent,'high'+(expected?' · '+expected:''));translated(document.querySelector('.design-input'));
 const widget=render(V.roleEffortInner('high',capability)),range=widget.querySelector('[name="effort"]');
 assert.equal(widget.textContent,'high'+(expected?' · '+expected:''));assert.equal(!!range,!disabled);
 if(range){assert.equal(range.getAttribute('aria-label'),english?'Effort':'강도');assert.equal(range.dataset.current,'high');}
 translated(widget);widget.remove();
}
console.log('PASS '+code+' shared effort renderer and chat keep the saved value, control availability, and all three capability notices plus empty supported notice');

snapshot.inbox=[
 {kind:'retro',id:'12',key:'retro:12',title:'retro title',text:authored[11]},
 {kind:'human_question',chat:8,question_seq:5,key:'human-question:5',title:'T-5'},
 {kind:'design_ready',chat:7,goal:'draft',revision:2,key:'ready:7',title:authored[12],text:authored[11]},
 {kind:'run_request',goal:'g',task:'t',seq:3,key:'request:3',title:'command',argv:'["echo","hello"]',text:authored[9]},
 {kind:'auth_paused',key:'auth',title:'account',text:''},
 {kind:'push_failed',key:'push',title:'push',text:''},
 {kind:'engine_stopped',key:'stopped',title:'engine',text:''}
];
await push();$('bell').click();assert.equal($('inbox').hidden,false);translated($('inbox'));
const sendCount=()=>writes.filter(item=>item.url.pathname==='/design/send').length;
const openRetro=async()=>{
 if($('inbox').hidden)$('bell').click();
 const retro=$('inbox').querySelector('[data-action="design-chat"]');assert.ok(retro);retro.click();await flush();
 const dialog=$('retro-start-dialog');assert.ok(dialog?.open);translated(dialog);
 assert.equal($('inbox').hidden,true);return dialog;
};
let dialog=await openRetro();
assert.equal(dialog.querySelector('h2').textContent,english?'Start design consultation':'설계 상담 시작');
assert.equal(dialog.querySelector('[data-action="retro-start-submit"]').textContent,english?'Start design':'설계 시작');
assert.match(dialog.querySelector('.dialog-note').textContent,english?/retrospective card 12/i:/회고 카드 12/);
assert.doesNotMatch(dialog.querySelector('.dialog-note').textContent,/retro 카드/);
const beforeCancel=sendCount();
dialog.querySelector('[data-action="retro-start-cancel"]').click();await flush();
assert.equal($('retro-start-dialog'),null);assert.equal(sendCount(),beforeCancel);assert.equal(document.activeElement,$('bell'));
dialog=await openRetro();
$('retro-start-model').value='';$('retro-start-model').onchange();await flush();
const unselected=dialog.querySelector('[data-action="retro-start-submit"]');assert.equal(unselected.disabled,true);
unselected.click();await flush();assert.equal(sendCount(),beforeCancel);assert.equal(dialog.open,true);
$('retro-start-model').value='codex:model-a';$('retro-start-model').onchange();await flush();
assert.equal(unselected.disabled,false);
const savedRetro=snapshot.inbox.find(item=>item.kind==='retro');snapshot.inbox=snapshot.inbox.filter(item=>item!==savedRetro);await push();
unselected.click();await flush();
assert.equal(sendCount(),beforeCancel);assert.equal(dialog.open,true);
assert.equal($('retro-start-error').textContent,english?'This card is no longer open.':'카드가 더 이상 열려 있지 않습니다.');translated(dialog);
dialog.querySelector('[data-action="retro-start-cancel"]').click();await flush();
snapshot.inbox.push(savedRetro);await push();dialog=await openRetro();
apiOverrides.set('/api/retro-card/12?project=A',{id:'12',source:'original retro body'});
apiOverrides.set('/design/send',{chat:19});
apiOverrides.set('/api/design/19',{chat:{id:19,title:'retro 카드 12',model:target},turns:[],drafts:[]});
const submit=dialog.querySelector('[data-action="retro-start-submit"]');assert.equal(submit.disabled,false);submit.click();await flush();
const send=writes.filter(item=>item.url.pathname==='/design/send').at(-1);assert.ok(send,'retro dialog did not send');
const payload=JSON.parse(send.options.body);
assert.match(payload.text.split('\n')[0],/^retro 카드 12(?:\b|를)/,'retro recognition prefix must not follow the UI language');
assert.equal(payload.text,'retro 카드 12를 상담하자');
assert.deepEqual(payload.attachments,[{name:'12.md',mime:'text/plain',data:'original retro body'}]);
assert.equal(send.url.searchParams.get('project'),'A');
assert.equal(dialog.open,false);
console.log('PASS '+code+' real inbox and retro dialog translate, while accepted retro first line/source/body keep their raw recognition contract');
console.log('Environment: '+process.version+' '+process.platform+'/'+process.arch+'; shipped console/design/views and language dictionary; isolated DOM/API; no layout or operational state');
