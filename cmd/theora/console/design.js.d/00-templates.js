import {t} from '/static/lang.js';
import * as V from '/static/views.js';
const $=id=>document.getElementById(id);
const goalLink=(id,source='',menu=false)=>`<a ${menu?'role="menuitem" ':''}href="/projects" data-source="${V.esc(source)}" data-design-goal="${V.esc(id)}">${t('Goal {0} 확인',V.esc(id))}</a>`;
const count=n=>n>=1000000?(n/1000000).toFixed(1).replace(/\.0$/,'')+'M':n>=1000?(n/1000).toFixed(1)+'k':String(n||0);
const tokens=turn=>`${t('입력 {0} (캐시 {1}) · 출력 {2}',count((turn?.uncached||0)+(turn?.cached||0)),count(turn?.cached),count(turn?.output))}`;
const chatTitle=V.chatTitle;
const phoneScreen=()=>typeof window!=='undefined'&&(window.matchMedia?.('(width < 689px)')?.matches??window.innerWidth<689);
function contextValue(model,used,window) {
 if(!model||!Number.isFinite(used)||used<0)return t('측정값 없음');
 if(!window)return t('창 크기 미확인');
 return `${count(used)} / ${count(window)}`;
}
function localTime(at) {
 if(!at||String(at).startsWith('0001'))return null;
 const d=new Date(at);if(!Number.isFinite(d.getTime()))return null;
 const pad=n=>String(n).padStart(2,'0');
 return {day:`${d.getFullYear()}-${pad(d.getMonth()+1)}-${pad(d.getDate())}`,clock:`${pad(d.getHours())}:${pad(d.getMinutes())}`};
}
function timeMark(at) {
 const local=localTime(at);
 return local?`<time datetime="${V.esc(at)}" title="${V.esc(V.stamp(at))}">${local.clock}</time>`:'';
}
const panelIcon=V.icons.panel;
const accept='image/png,image/jpeg,text/*,.md,.go,.js,.ts,.json,.yaml,.yml,.toml,.sql,.css,.html,.txt,.log';
const size=n=>n>=1048576?(n/1048576).toFixed(1)+' MiB':(n/1024).toFixed(1)+' KiB';
const foldAttrs=(key,label)=>`data-fold="${V.esc(key)}" data-fold-label="${V.esc(label)}"`;
const projectPath=(path,source)=>source?path+(path.includes('?')?'&':'?')+'project='+encodeURIComponent(source):path;
const chatPath=(id,source)=>'/design'+(id?'/'+id:'')+(source?'?source='+encodeURIComponent(source):'');
const isPhoto=a=>a.mime==='image/png'||a.mime==='image/jpeg';
function attachment(a,source,media='') {
 const path=projectPath('/api/design/attachment/'+a.id,source),label=`<span data-user>${V.esc(a.name)} · ${size(a.size)}</span>`;
 return isPhoto(a)?`<button type="button" class="design-file" ${media} data-photo-id="${V.esc(a.id)}" aria-label="${V.esc(t('사진 보기')+' · '+a.name)}"><img src="${path}" alt="" height="96">${label}</button>`:`<a class="design-file" ${media} href="${path}" target="_blank" rel="noopener">${label}</a>`;
}
function attachments(items,source) {
 return (items||[]).map(a=>attachment(a,source)).join('');
}
function bubbleFiles(items,render) {
 if(!items?.length)return '';
 let photos=0;
 const body=items.map((a,i)=>{
  photos=isPhoto(a)?photos+1:0;
  const cell=!isPhoto(a)?'file':photos%2&&!isPhoto(items[i+1]||{})?'wide':'photo';
  const item=render(a,i,`data-media="${cell}"`);
  if(!isPhoto(a))return item;
  return (photos%2?'<div class="design-bubble-media">':'')+item+(photos%2===0||cell==='wide'?'</div>':'');
 }).join('');
 return `<div class="design-files design-bubble-files">${body}</div>`;
}
function localFileLabel(a,i,attr) {
 const label=`<span data-user>${V.esc(a.name)} · ${size(a.bytes.length)}</span>`;
 return isPhoto(a)?`<button type="button" ${attr}="${i}" aria-label="${V.esc(t('사진 보기')+' · '+a.name)}">${label}</button>`:label;
}
function composer() {
 return `<span id="design-stop-status" class="design-sr" role="status"></span><div id="design-files" class="design-files"></div><div class="design-compose-row"><div id="design-project-line" hidden></div><div class="design-compose-controls"><button id="design-attach" class="icon-btn" aria-label="${t("파일 첨부")}" data-tip="${t("파일 첨부")}">${V.icons.plus}</button><div class="design-compose"><button id="design-edit-cancel" class="icon-btn" aria-label="${t('수정 닫기')}" data-tip="${t('수정 닫기')}" hidden>${V.icons.x}</button><textarea id="design-text" rows="1" aria-label="${t("메시지 (32 KiB)")}"></textarea><button id="design-model" aria-label="${t("모델")}" aria-haspopup="listbox" aria-expanded="false" aria-controls="design-model-menu" popovertarget="design-model-menu"></button><input id="design-effort" type="hidden"></div><div id="design-action" role="group"><span id="design-context-read" tabindex="0"></span><button id="design-send" class="icon-btn chat-action-icon" aria-label="${t("보내기 (Ctrl+Enter)")}" aria-describedby="design-context-read" data-tip="${t("보내기 (Ctrl+Enter)")}" hidden>${V.icons.arrowUp}</button><button id="design-stop" class="icon-btn chat-action-icon" aria-label="${t("중지")}" aria-describedby="design-context-read" data-tip="${t("중지")}" hidden>${V.icons.square}</button></div></div></div>
<input id="design-file-input" type="file" multiple accept="${accept}" hidden>
<div id="design-model-menu" popover="auto" role="group" aria-label="${t('모델')}" hidden><div class="design-model-heading"><strong id="design-effort-name"></strong><button id="design-model-name" type="button" popovertarget="design-model-side" aria-haspopup="listbox" aria-expanded="false" aria-controls="design-model-side"></button></div><div class="design-menu-context" aria-describedby="design-context-note"><span class="context-label">${t("컨텍스트")}</span><strong class="context-value"></strong><span class="context-percent"></span><small id="design-context-note" class="context-note"></small></div><div class="design-reasoning effort-control"><small>${t("추론")}</small><input id="design-reasoning" type="range" min="0" step="1" aria-label="${t("추론 강도")}" aria-describedby="design-effort-note" list="design-effort-ticks"><datalist id="design-effort-ticks"></datalist><small id="design-effort-note"></small></div><button id="design-fast" class="icon-btn" aria-label="${t("빠른 모드")}" aria-pressed="false" aria-describedby="design-fast-note">${V.icons.zap}<small id="design-fast-note" hidden></small></button><div id="design-model-side" popover="manual" aria-label="${t('모델')}" data-place="right"><input id="design-model-search" class="menu-search" type="search" role="combobox" aria-label="${t("모델 검색")}" aria-autocomplete="list" aria-expanded="true" aria-controls="design-model-list"><span id="design-model-count" aria-live="polite"></span><div id="design-model-list" role="listbox" aria-label="${t("모델")}"></div></div></div><small id="design-model-note" role="status"></small>`;
}

function chatTime(at) {
 const local=localTime(at);if(!local)return '';
 const today=localTime(new Date()),text=local.day===today.day?local.clock:local.day.slice(0,4)===today.day.slice(0,4)?local.day.slice(5):local.day;
 const stamp=V.esc(V.stamp(at));
 return `<time datetime="${V.esc(at)}" title="${stamp}" data-tip="${stamp}" tabindex="0">${text}</time>`;
}
function chatTone(project,id) {
 let hash=2166136261;const key=JSON.stringify([project,id]);
 for(let i=0;i<key.length;i++)hash=Math.imul(hash^key.charCodeAt(i),16777619);
 return (hash>>>0)%6;
}
function chatBadge(c,open) {
 const name=c.pending?'spinner':c.error?'triangle':'';
 const label=c.pending?t('답하는 중'):c.error?t('오류'):'';
 const total=(c.unread_answers||0)+(c.unread_errors||0);
 const status=name?`<span class="design-chat-status ${name}" role="img" aria-label="${label}" title="${label}">${V.icons[name]}</span>`:'';
 const unread=!open&&total>0?`<span class="unread-count" role="img" aria-label="${t('읽지 않은 답 {0}개',total)}">${total}</span>`:'';
 return status+unread;
}
const chatDeleteNote=t('작업 중에는 삭제할 수 없습니다. 먼저 중지하세요.');
const chatDeleteReason=chat=>chat?.delete_reason||(chat?.running?chatDeleteNote:'');
function chatActions(chat) {
 const note=V.esc(chatDeleteReason(chat));
 return [t('설정'),t('압축'),t('초기화'),t('삭제')].map((label,i)=>`${i===3?'<div class="menu-sep" role="separator"></div>':''}<button class="btn${i===3?' btn-danger':''}" role="menuitem" data-chat-action="${['scope','compact','reset','delete'][i]}"${i===3&&note?` aria-disabled="true" title="${note}" data-tip="${note}" aria-description="${note}"`:''}>${label}</button>`).join('')+`<small data-chat-delete-note${note?'':' hidden'}>${note}</small>`;
}
function chatGroup(group,id,source,folded,limit,back='') {
 const key=V.esc(group.project),name=V.esc(group.name),closed=folded.has(group.project);
 const open=c=>c.id===id&&(!c.project||c.project===source);
 const visible=group.chats.filter((c,i)=>i<limit||open(c)||c.pending||(c.unread_answers||0)+(c.unread_errors||0)>0);
 const rows=visible.map(c=>{
  const title=chatTitle(c),initial=[...title][0],userTitle=c.title===title?' data-user':'';
  return `<div class="design-chat-row ${open(c)?'active':''}"><a class="design-chat ${open(c)?'active':''}" href="${chatPath(c.id,c.project)}"><span class="design-chat-initial" aria-hidden="true" data-tone="${chatTone(group.project,c.id)}"${userTitle}>${V.esc(initial)}</span><span class="design-chat-content"><span class="design-chat-line"><strong data-user>${V.esc(title)}</strong>${chatTime(c.updated_at)}${chatBadge(c,open(c))}</span><small class="design-chat-preview">${c.preview_mine?V.esc(t('나: ')):''}<span data-user>${V.esc(c.preview||'')}</span></small></span></a><button class="icon-btn row-actions" data-chat-menu="${c.id}" data-project="${V.esc(c.project||'')}" aria-label="${V.esc(t('{0} 대화 메뉴',title))}" data-tip="${V.esc(t('{0} 대화 메뉴',title))}" aria-haspopup="menu" aria-expanded="false">${V.icons.more}</button></div>`;
 }).join('');
 const more=visible.length<group.chats.length?`<button class="small-label" data-chat-more="${key}">${t("더 보기")}</button>`:'';
 return `<div class="design-group"><div class="design-group-head">${back}<button data-chat-group="${key}" aria-expanded="${!closed}">${V.chevron(closed)}<span data-user title="${name}">${name}</span></button><button class="icon-btn" data-chat-new="${key}" aria-label="${t('{0} 새 대화',name)}" data-tip="${t('{0} 새 대화',name)}">${V.icons.plus}</button></div>${closed?'':rows+more}</div>`;
}
function chatList(list,id,source,folded,limits) {
 const groups=new Map();
 for(const c of list.chats) {
  const project=c.project||'';
  if(!groups.has(project))groups.set(project,{project,name:c.project_name||'',chats:[]});
  groups.get(project).chats.push(c);
 }
 for(const p of list.projects||[])if(!p.error&&!groups.has(p.id))groups.set(p.id,{project:p.id,name:p.name,chats:[]});
 const errors=[list.registry_error,...(list.projects||[]).filter(p=>p.error).map(p=>p.name+': '+p.error)].filter(Boolean);
 const failure=list.partial?`<p class="error-text" role="alert">${t("일부 프로젝트 조회 불가 ")}<span data-user>${V.esc(errors.join(' · '))}</span></p>`:'';
 const phone=phoneScreen(),back=phone?`<button id="design-list-back" class="icon-btn" aria-label="${t('뒤로')}" hidden>${V.icons.reply}</button>`:`<button id="design-list-back" class="small-label" hidden>${t('뒤로')}</button>`;
 return (phone?'':back)+failure+(groups.size?[...groups.values()].map((g,i)=>chatGroup(g,id,source,folded,limits.get(g.project)||5,phone&&i===0?back:'')).join(''):(phone?back:'')+V.empty(list.partial?t('불러온 대화가 없습니다.'):t('아직 대화가 없습니다.')));
}
function reviewText(text) {
 return text
  .replace(/^설계 (?:리뷰|검토) · (\S+) (r\d+)(?=\n|$)/,(_,goal,revision)=>t('설계 검토 · {0} {1}',goal,revision))
  .replace(/^설계 (?:리뷰|검토) (r\d+): 수정 요청 — blocking (\d+), minor (\d+)(?=\n|$)/,(_,revision,blocking,minor)=>t('설계 검토 {0}: 수정 요청 — blocking {1}, minor {2}',revision,blocking,minor))
  .replace(/^설계 (?:리뷰|검토) (r\d+): PASS \(run (\d+) 재사용\)\./,(_,revision,run)=>t('설계 검토 {0}: PASS (run {1} 재사용).',revision,run))
  .replace(/^설계 (?:리뷰|검토) (r\d+): PASS\./,(_,revision)=>t('설계 검토 {0}: PASS.',revision))
  .replace(/^설계 (?:리뷰|검토) (r\d+) \(run (\d+)\)/,(_,revision,run)=>t('설계 검토 {0} (run {1})',revision,run));
}
const bodyCopyButton=(kind,id,text)=>text?`<button type="button" class="icon-btn design-body-copy" data-copy-body="${kind}" data-copy-id="${V.esc(id)}" aria-label="${t('복사')}" data-tip="${t('복사')}">${V.icons.copy}</button>`:'';
function turnRequest(turn,clock,source) {
 if(turn.kind==='answer')return '';
 if(turn.kind==='review'||turn.kind==='revise') {
  const revision=turn.text.match(/^설계 (?:리뷰|검토) (r\d+) \(run \d+\)/m)?.[1]||'';
  const label=turn.kind==='review'?reviewText(turn.text):t('검토 지적 반영 · {0}',revision);
  const details=turn.kind==='revise'?`<details class="design-findings"><summary>${t("검토 지적 보기")}</summary>${V.sourceBox(turn.text,true,'text')}</details>`:'';
  return `<div class="design-system" data-message="${turn.id}:system"><p>${V.esc(label)} ${clock}</p>${details}</div>`;
 }
 const waiting=['queued','steer'].includes(turn.delivery);
 const actions=waiting?`<div id="design-actions-${turn.id}" class="design-queue-actions" data-queue="${turn.id}">${['toggle','edit','cancel'].map((action,i)=>`<button class="small-label" data-queue-action="${action}" data-turn="${turn.id}">${[turn.delivery==='steer'?t('끼어들기 취소'):t('끼어들기'),t('수정'),t('취소')][i]}</button>`).join('')}</div>`:'';
 const media=bubbleFiles(turn.attachments,(a,i,attr)=>attachment(a,source,attr));
 const body=turn.text?`<p data-user class="design-message">${V.esc(V.retroCardText(turn.text))}</p>`:'';
 return `<div class="design-user" data-message="${turn.id}:user"><div class="design-bubble mine"${waiting?` data-queue-bubble="${turn.id}"`:''}><div class="design-user-row" id="design-message-${turn.id}">${media}${body}</div><div class="design-bubble-meta design-queue">${bodyCopyButton('user',turn.id,turn.text)}${clock}<span data-delivery="${turn.id}"></span></div></div>${actions}</div>`;
}
const choiceAnswerLines=(text,titles)=>{
 const parts=[];let current=[];
 for(const line of text.split('\n')){
  if(current.length&&titles.some(title=>line.startsWith(title+': '))){parts.push(current.join('\n'));current=[];}
  current.push(line);
 }
 parts.push(current.join('\n'));
 return parts;
};
const choiceRadios=(source,question,i)=>[...question.options.filter(o=>o.id===question.recommended),...question.options.filter(o=>o.id!==question.recommended)].map(o=>`<div class="design-choice-option" data-choice-item><label><input type="radio" name="choice-${source}-${i}" data-choice-option="${V.esc(o.id)}"><strong>${V.esc(o.label)}</strong>${o.id===question.recommended?`<small class="design-recommended">${t("추천")}</small>`:''}<span>${V.esc(o.description||'')}</span></label></div>`).join('')+`<div class="design-choice-option" data-choice-item><label><input type="radio" name="choice-${source}-${i}" data-choice-option="">${t("직접 입력")}</label></div>`;
function choiceQuestion(question,i) {
 return `<section class="design-choice-question" data-choice-question="${i}"><h3><button class="design-choice-head" data-choice-head aria-expanded="false">${V.esc(question.title)}</button></h3><fieldset data-choice-fieldset hidden></fieldset></section>`;
}
function decisionCard(turn,answers,pending,source) {
 const d=turn.decision;if(!d?.questions)return '';
 const answer=answers.find(a=>a.kind==='answer'&&a.source_turn_id===turn.id);
 let body,cls='design-choice';
 if(answer) {
  cls+=' design-choice-done';
  body=choiceAnswerLines(answer.text,d.questions.map(q=>q.title)).map(line=>`<p data-user class="design-choice-answer">✓ ${V.esc(line)}</p>`).join('');
  body+=`<div class="design-files">${attachments(answer.attachments,source)}</div><div class="design-choice-meta">${timeMark(answer.created_at)}<span data-delivery="${answer.id}"></span></div>`;
 }
 else if(turn.choice_closed_at) {
  cls+=' design-choice-closed';
  body=d.questions.map(q=>`<h3>${V.esc(q.title)}</h3>`).join('')+`<div class="design-choice-meta">${timeMark(turn.choice_closed_at)}<small class="design-choice-reply">${t("닫음")}</small></div>`;
 }
 else if(pending) body=`<button class="icon-btn design-choice-close" data-choice-close aria-label="${t("결정 카드 닫기")}" data-tip="${t("결정 카드 닫기")}">${V.icons.x}</button><div class="design-choice-questions">${d.questions.map(choiceQuestion).join('')}</div><div class="design-choice-foot" hidden><small data-choice-status role="status"></small><p data-choice-error class="error-text" role="alert"></p></div>`;
 else body=d.questions.map(q=>`<h3>${V.esc(q.title)}</h3>`).join('');
 return `<section class="${cls}" data-choice="${turn.id}" aria-label="${t("결정 질문")}">${body}</section>`;
}
function completedDuration(turn) {
 if(!localTime(turn.created_at)||!localTime(turn.answered_at))return '';
 const seconds=(Date.parse(turn.answered_at)-Date.parse(turn.created_at))/1000;
 return seconds>=0?` · ${t('소요 {0}분 {1}초',Math.floor(seconds/60),Math.floor(seconds%60))}`:'';
}
function chatHeading(data,profile,source) {
 const c=data?.chat,phone=phoneScreen(),usage=c?`<small class="design-chat-stats" ${phone?'':foldAttrs('usage:'+c.id,t('사용량')+' · '+tokens(c))}><span data-fold-content>${t('누적 사용량')} · ${tokens(c)}</span></small>`:'';
 const links=(data?.drafts||[]).filter(d=>d.goal_id).map(d=>goalLink(d.goal_id,source,phone)).join(' · ');
 const reading=phone?`<div class="design-menu-reading"><p data-user>${V.esc(chatTitle(c))}</p>${usage}</div>${links}<div class="menu-sep" role="separator"></div>`:'';
 return `<button id="design-list-toggle" class="icon-btn" aria-label="${t("대화 목록")}" data-tip="${t("대화 목록")}" hidden>${V.icons.list}</button><h2 class="assistant-answer-heading" aria-label="${V.esc(profile?.name||'Theora')}">${V.assistantIdentity(profile)}</h2><p data-user>${V.esc(chatTitle(c))}</p>${c?`<button id="design-menu-button" class="icon-btn" popovertarget="design-chat-menu" aria-label="${t("대화 메뉴")}" data-tip="${t("대화 메뉴")}" aria-haspopup="menu" aria-expanded="false">`+V.icons.more+`</button><div id="design-chat-menu" class="row-menu" popover role="menu" aria-label="${t("대화 메뉴")}">`+reading+chatActions(c)+'</div>':''}${phone?'':usage+links}`;
}
function answerBubble(turn,clock,source) {
 if(!turn.answer&&!turn.error)return '';
 const detail=`${V.esc(turn.answered_model||'')}${!turn.answered_model?t('실제 모델 미측정'):''}${completedDuration(turn)} · ${tokens(turn)}`;
 const body=turn.error?`<p data-user class="error-text">${V.esc(t(turn.error))}</p>`:turn.delivery==='steered'?`<p data-user class="muted">${V.esc(turn.answer)}</p>`:`<div data-user>${V.md(turn.kind==='review'?reviewText(turn.answer):turn.answer,'design-turn-'+source+'/'+turn.id,source)}</div>`;
 const label=t('다른 프로젝트로 보내기');
 const forward=turn.answer&&turn.forwardable===true?`<button type="button" class="icon-btn design-forward" data-forward-turn="${turn.id}" aria-haspopup="menu" aria-expanded="false" aria-controls="design-forward-${turn.id}" aria-label="${label}" data-tip="${label}">${V.icons.forward}</button><div id="design-forward-${turn.id}" class="row-menu" popover="auto" role="menu" aria-label="${label}"></div>`:'';
 // 메타 접힘이 popover까지 숨기지 않도록 모든 동작 요소를 keep 줄 안에 둔다.
 return `<div class="design-bubble theirs">${body}<div class="design-bubble-meta" ${foldAttrs('turn:'+turn.id,t('모델·토큰'))}><span data-fold-content hidden>${detail}</span><div data-fold-keep>${forward}${bodyCopyButton('answer',turn.id,turn.error?t(turn.error):turn.answer)}<button type="button" class="design-fold" aria-expanded="false" aria-label="${t('모델·토큰')}${clock?' · '+localTime(turn.answered_at).clock:''}">${clock||t('모델·토큰')}</button></div></div></div>`;
}
function thread(data,engine,profile,source) {
 const c=data?.chat,usage=`${t('누적 사용량')} · ${tokens(c)}`,heading=chatHeading(data,profile,source);
 let day='';
 const time=at=>{
  const local=localTime(at);if(!local)return {divider:'',clock:''};
  const divider=day===local.day?'':`<div class="design-date">${local.day}</div>`;day=local.day;
  return {divider,clock:timeMark(at)};
 };
 const turns=(data?.turns||[]).filter(turn=>turn.delivery!=='cancelled').map(turn=>{
  const user=time(turn.created_at),answer=time(turn.answered_at);
  if(turn.kind==='task_question')return `<article data-thread-turn="${turn.id}">${user.divider}<div class="design-answer" data-message="${turn.id}:answer"><div class="design-answer-column"><div class="design-bubble theirs"><small>${t('Task 질문')}</small><p data-user class="design-message">${V.esc(turn.answer||'')}</p><small data-task-answer-status>${V.esc(turn.task_answer_status||'')}</small><div class="design-bubble-meta">${bodyCopyButton('answer',turn.id,turn.answer)}${answer.clock}</div></div></div></div></article>`;
  const work=turn.run_id||(!turn.answer&&!turn.error&&!['queued','steer','cancelled'].includes(turn.delivery))?`<div class="design-work" data-progress="${turn.id}"></div>`:'';
  return `<article data-thread-turn="${turn.id}">${user.divider}${turnRequest(turn,user.clock,source)}${answer.divider}<div class="design-answer" data-message="${turn.id}:answer">${V.assistantPhoto(profile)}<div class="design-answer-column">${work}${answerBubble(turn,answer.clock,source)}${V.assistantTurn(turn)}${decisionCard(turn,data.turns,c?.pending_choice===turn.id,source)}</div></div></article>`;
 }).join('');
 return {heading,usage,messages:turns};
}
function localBubble(r) {
 const id=V.esc(r.payload.request_id),busy=r.state==='sending';
 const label=busy?t('보내는 중'):r.state==='uncertain'?t('전송 결과 미확인 · 눌러서 다시 확인'):t('보내지 못함 · 눌러서 입력칸으로 되돌리기');
 const icon=busy?`<span class="design-delivery-icon spinner" role="img" tabindex="0" aria-label="${label}" title="${label}" data-tip="${label}">${V.icons.spinner}</span>`:`<button class="icon-btn design-local-action" data-local-action="${id}" aria-label="${label}" aria-description="${V.esc(r.reason||'')}" title="${V.esc(label+(r.reason?' · '+r.reason:''))}" data-tip="${V.esc(label+(r.reason?' · '+r.reason:''))}">${V.icons[r.state==='rejected'?'alert':'triangle']}</button>`;
 const media=bubbleFiles(r.files,(f,i,attr)=>`<span class="design-file" ${attr}>${localFileLabel(f,i,'data-local-photo')}</span>`);
 const body=r.payload.text?`<p data-user class="design-message">${V.esc(r.payload.text)}</p>`:'';
 return `<div class="design-user" data-local="${id}" data-state="${r.state}"><div class="design-bubble mine">${media}${body}<div class="design-bubble-meta">${bodyCopyButton('local',r.payload.request_id,r.payload.text)}${timeMark(r.at)}${icon}</div></div></div>`;
}
function inputPanel() {
 return `${composer()}<p id="design-error" class="error-text" role="alert"></p>`;
}
function draftPanel(drafts,tab,current,source) {
 const d=current?.body;
 let body=t('설계자가 초안을 저장하면 여기에 보입니다.');
 if(d) {
  if(tab==='design')body=`<div data-user>${V.md(d.design||'','design-draft-'+current.id,source)}</div>`;
  if(tab==='tasks') {
   body=V.tableFrame('design-tasks','',d.tasks.map(turn=>`<tr><td data-col="id" data-user>${V.esc(turn.id)}</td><td data-col="title" data-user>${V.esc(turn.title)}</td><td data-col="deps" data-user>${V.esc((turn.deps||[]).join(', '))}</td><td data-col="touches" data-user>${V.esc((turn.touches||[]).join(', '))}</td></tr>`).join(''),{arrow:V.icons.down});
   body+=d.tasks.filter(task=>task.spec).map(task=>`<details class="design-task-spec"><summary>${V.chevron(false)}<span data-user>${V.esc(task.id+' · '+task.title)}</span></summary><div data-user class="markdown">${V.md(task.spec,'design-draft-task-'+current.id+'/'+task.id,source)}</div></details>`).join('');
  }
  if(tab==='json')body=`<pre data-user>${V.esc(JSON.stringify(d,null,2))}</pre>`;
 }
 return `<div class="design-draft-heading"><h2>${t('초안 r{0}',current?.revision||0)}</h2><nav aria-label="${t("초안 목록")}">${drafts.map(d=>`<button data-draft-id="${V.esc(d.id)}" aria-pressed="${d===current}" data-user>${V.esc(d.id)} · ${V.esc(d.title)}</button>`).join('')}</nav><nav class="panel-tabs" aria-label="${t("초안 보기")}">${[['design',t('설계')],['tasks','Task'],['json','JSON']].map(([k,v])=>`<button data-draft-tab="${k}" aria-pressed="${tab===k}" class="${tab===k?'active':''}">${v}</button>`).join('')}</nav>${d?`<button id="design-copy" class="icon-btn" aria-label="${t("초안 JSON 복사")}">${V.icons.copy}</button>`:''}${current?.ready?`<button id="design-register" class="small-label">${t("등록")}</button>`:''}</div><div class="design-draft-body">${body}</div>`;
}

function captureReading(thread) {
 const top=thread.scrollTop,edge=thread.getBoundingClientRect().top;
 const anchor=[...thread.querySelectorAll('[data-message]')].find(node=>node.getBoundingClientRect().bottom>edge);
 return {bottom:thread.scrollHeight-top-thread.clientHeight<40,top,key:anchor?.dataset.message,offset:anchor?anchor.getBoundingClientRect().top-edge:0};
}
function restoreReading(thread,position) {
 const anchor=position.key?thread.querySelector(`[data-message="${position.key}"]`):null;
 const top=position.bottom?thread.scrollHeight:anchor?thread.scrollTop+anchor.getBoundingClientRect().top-thread.getBoundingClientRect().top-position.offset:position.top;
 thread.scrollTop=Math.max(0,Math.min(top,thread.scrollHeight-thread.clientHeight));
}

