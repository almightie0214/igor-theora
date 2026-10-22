import * as V from '/static/views.js';
const $=id=>document.getElementById(id);
const goalLink=id=>`<a href="/projects" data-design-goal="${V.esc(id)}">Goal ${V.esc(id)} 확인</a>`;
const count=n=>n>=1000?(n/1000).toFixed(1)+'k':String(n||0);
const tokens=t=>`입력 ${count((t?.uncached||0)+(t?.cached||0))} (캐시 ${count(t?.cached)}) · 출력 ${count(t?.output)}`;
const chatTitle=c=>c?.title||'새 대화';
function contextValue(model,used,window) {
 if(!model||!Number.isFinite(used)||used<0)return '측정값 없음';
 if(!window)return '창 크기 미확인';
 return `${count(used)} / ${count(window)} (${Math.round(used/window*100)}%)`;
}
function localTime(at) {
 if(!at||String(at).startsWith('0001'))return null;
 const d=new Date(at);if(!Number.isFinite(d.getTime()))return null;
 const pad=n=>String(n).padStart(2,'0');
 return {day:`${d.getFullYear()}-${pad(d.getMonth()+1)}-${pad(d.getDate())}`,clock:`${pad(d.getHours())}:${pad(d.getMinutes())}`};
}
const panelIcon=V.icons.panel;
const accept='image/png,image/jpeg,text/*,.md,.go,.js,.ts,.json,.yaml,.yml,.toml,.sql,.css,.html,.txt,.log';
const size=n=>n>=1048576?(n/1048576).toFixed(1)+' MiB':(n/1024).toFixed(1)+' KiB';
// A fold block names its own label and the text it hides; a wide screen shows
// everything, a narrow one keeps only the trigger and any [data-fold-keep].
const foldAttrs=(key,label)=>`data-fold="${V.esc(key)}" data-fold-label="${V.esc(label)}"`;
function modelTools() {
 return `<div id="design-model-tools" class="design-model-tools" ${foldAttrs('model','모델·추론')}><button id="design-fast" class="icon-btn" aria-label="빠른 모드" aria-pressed="false" aria-describedby="design-fast-note">${V.icons.zap}<small id="design-fast-note" hidden></small></button><button id="design-model" aria-label="모델" aria-haspopup="listbox" aria-expanded="false"></button><input id="design-effort" type="hidden"><div class="design-reasoning effort-control"><small>추론</small><input id="design-reasoning" type="range" min="0" step="1" aria-label="추론 강도" aria-describedby="design-effort-note" list="design-effort-ticks"><datalist id="design-effort-ticks"></datalist><small id="design-effort-note"></small></div></div>`;
}
function attachments(items) {
 return (items||[]).map(a=>`<a class="design-file" href="/api/design/attachment/${a.id}" target="_blank" rel="noopener">${a.mime.startsWith('image/')?`<img src="/api/design/attachment/${a.id}" alt="${V.esc(a.name)}" height="96">`:''}<span data-user>${V.esc(a.name)} · ${size(a.size)}</span></a>`).join('');
}
function composer() {
 return `<div class="design-delivery-tools" hidden><small id="design-delivery-note" role="status"></small><button id="design-edit-cancel" class="small-label" hidden>수정 닫기</button><button id="design-stop" class="small-label" hidden>중지</button></div>
<div id="design-files" class="design-files"></div><div class="design-compose"><button id="design-attach" class="icon-btn" aria-label="파일 첨부">${V.icons.plus}</button><textarea id="design-text" rows="1" aria-label="메시지 (32 KiB)"></textarea><button id="design-send" class="icon-btn btn-accent" aria-label="보내기 (Ctrl+Enter)" hidden>${V.icons.send}</button></div>
<div id="design-tools" class="design-compose-tools"><input id="design-file-input" type="file" multiple accept="${accept}" hidden>
<div id="design-timing" role="group" aria-label="메시지 전달 시점" hidden><button id="design-queue-mode" class="small-label" aria-pressed="true">끝나면 보내기</button><button id="design-steer-mode" class="small-label" aria-pressed="false">지금 끼어들기</button></div>
${modelTools()}
<div id="design-model-menu" hidden><input id="design-model-search" class="menu-search" type="search" role="combobox" aria-label="모델 검색" aria-autocomplete="list" aria-expanded="true" aria-controls="design-model-list"><div id="design-model-list" role="listbox" aria-label="모델"></div></div></div><small id="design-model-note" role="status"></small>`;
}

function chatBadge(c,open) {
 const tone=c.pending?'running':c.error?'blocked':'pending';
 const label=c.pending?'답하는 중':c.error?'오류':'';
 // A count group is its own flex child, so the 240px list wraps it below the
 // title instead of squeezing the title away.
 const counts=c.id===open?'':(c.unread_answers>0||c.unread_errors>0?`<span class="design-chat-badges">${c.unread_answers>0?`<span class="badge open">${V.esc('새 답 '+c.unread_answers)}</span>`:''}${c.unread_errors>0?`<span class="badge blocked">${V.esc('새 오류 '+c.unread_errors)}</span>`:''}</span>`:'');
 return (c.kind==='telegram'?'<span class="badge">Telegram</span>':'')+(label?`<span class="badge ${tone}">${V.esc(label)}</span>`:'')+counts;
}
function chatList(chats,id) {
 // The list pane carries its own way back so the body can stay hidden and inert.
 return `<button id="design-list-back" class="small-label" hidden>뒤로</button><button id="design-new" class="small-label">새 대화</button>`+(chats.length?chats.map(c=>`<a class="design-chat ${c.id===id?'active':''}" href="/design/${c.id}"><strong data-user>${V.esc(chatTitle(c))}</strong><small>${V.timeTag(c.updated_at)}</small>${chatBadge(c,id)}</a>`).join(''):V.empty('아직 대화가 없습니다. 새 대화로 설계를 시작하세요.'));
}
function turnRequest(t,clock) {
 if(t.kind==='review'||t.kind==='revise') {
  const revision=t.text.match(/^설계 리뷰 (r\d+) \(run \d+\)/m)?.[1]||'';
  const label=t.kind==='review'?t.text:`리뷰 지적 반영 · ${revision}`;
  const details=t.kind==='revise'?`<details class="design-findings"><summary>리뷰 지적 보기</summary>${V.sourceBox(t.text,true,'text')}</details>`:'';
  return `<div class="design-system" data-message="${t.id}:system"><p>${V.esc(label)} ${clock}</p>${details}</div>`;
 }
 return `<div class="design-user" data-message="${t.id}:user">${t.kind==='answer'?'<small class="design-choice-reply">결정 카드에 답함</small>':''}<div class="design-user-row"><p data-user class="design-message">${V.esc(t.text)}</p></div><div class="design-files">${attachments(t.attachments)}</div><div class="design-queue" data-queue="${t.id}">${clock}<small class="small-label" data-delivery="${t.id}" role="status"></small>${t.delivery==='queued'?['now','edit','cancel'].map((action,i)=>`<button class="small-label" data-queue-action="${action}" data-turn="${t.id}">${['지금 보내기','수정','취소'][i]}</button>`).join(''):''}</div></div>`;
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
const choiceRadios=(source,question,i)=>question.options.map(o=>`<label><input type="radio" name="choice-${source}-${i}" data-choice-option="${V.esc(o.id)}"><strong>${V.esc(o.label)}</strong>${o.id===question.recommended?'<small class="design-recommended">추천</small>':''}<span>${V.esc(o.description||'')}</span></label>`).join('')+`<label><input type="radio" name="choice-${source}-${i}" data-choice-option="">직접 입력</label>`;
// A question that is not open yet shows only its title card; the console fills
// its fieldset the first time the question opens.
function choiceQuestion(question,i) {
 return `<section class="design-choice design-choice-question" data-choice-question="${i}"><h3>${V.esc(question.title)}</h3>${question.description?`<p>${V.esc(question.description)}</p>`:''}<button class="design-choice-fold" data-choice-fold hidden></button><fieldset data-choice-fieldset hidden></fieldset></section>`;
}
function decisionCard(t,answers,pending) {
 const d=t.decision;if(!d?.questions)return '';
 const answer=answers.find(a=>a.kind==='answer'&&a.source_turn_id===t.id);
 let body,cls='design-choice';
 if(answer) {cls+=' design-choice-done';body=choiceAnswerLines(answer.text,d.questions.map(q=>q.title)).map(line=>`<p data-user class="design-choice-answer">✓ ${V.esc(line)}</p>`).join('');}
 else if(pending) {cls='design-choice-group';body=`<div class="design-choice-questions">${d.questions.map(choiceQuestion).join('')}</div><button class="design-choice-send btn-accent" data-choice-send disabled>선택 보내기</button><p data-choice-error class="error-text" role="alert"></p>`;}
 else body=d.questions.map(q=>`<h3>${V.esc(q.title)}</h3>`).join('');
 return `<section class="${cls}" data-choice="${t.id}" aria-label="결정 질문">${body}</section>`;
}
function completedDuration(t) {
 if(!localTime(t.created_at)||!localTime(t.answered_at))return '';
 const seconds=(Date.parse(t.answered_at)-Date.parse(t.created_at))/1000;
 return seconds>=0?` · 소요 ${Math.floor(seconds/60)}분 ${Math.floor(seconds%60)}초`:'';
}
function thread(data,engine,profile) {
 const c=data?.chat,usage=`누적 사용량 · ${tokens(c)}`;
 // The accumulated usage and context are read from a fold at the same place, so
 // the heading keeps only the title, status and menu (§3.2).
 const heading=`<button id="design-list-toggle" class="icon-btn" aria-label="대화 목록" data-tip="대화 목록" hidden>${V.icons.list}</button><h2 class="assistant-answer-heading">${V.assistantIdentity(profile)}</h2><p data-user>${V.esc(chatTitle(c))}</p>${c?'<button id="design-menu-button" class="icon-btn" popovertarget="design-chat-menu" aria-label="대화 메뉴" data-tip="대화 메뉴" aria-haspopup="menu" aria-expanded="false">'+V.icons.more+'</button><div id="design-chat-menu" class="row-menu" popover role="menu" aria-label="대화 메뉴">'+['설정','압축','초기화','삭제'].map((label,i)=>`${i===3?'<div class="menu-sep" role="separator"></div>':''}<button class="btn${i===3?' btn-danger':''}" role="menuitem" data-chat-action="${['scope','compact','reset','delete'][i]}">${label}</button>`).join('')+'</div>':''}${c?`<small class="design-chat-stats" ${foldAttrs('usage:'+c.id,'사용량 · '+tokens(c))}><span data-fold-content>${usage}<span id="design-context"></span></span></small>`:''}${(data?.drafts||[]).filter(d=>d.goal_id).map(d=>goalLink(d.goal_id)).join(' · ')}`;
 let day='';
 const time=at=>{
  const local=localTime(at);if(!local)return {divider:'',clock:''};
  const divider=day===local.day?'':`<div class="design-date">${local.day}</div>`;day=local.day;
  return {divider,clock:`<time datetime="${V.esc(at)}" title="${V.esc(V.stamp(at))}">${local.clock}</time>`};
 };
 const turns=(data?.turns||[]).map(t=>{
  const user=time(t.created_at),answer=time(t.answered_at);
  // The turn's answer time stays visible; its model, elapsed time and tokens are
  // read from the turn's own fold in the same line (§3.2).
  const detail=t.answer||t.answered_model?`${V.esc(t.answered_model)}${!t.answered_model?'실제 모델 미측정':''}${completedDuration(t)} · ${tokens(t)} · 마지막 완료 요청 컨텍스트 ${contextValue(t.answered_model,t.context_used,t.context_window)}`:'';
  const meta=detail?`<small ${foldAttrs('turn:'+t.id,'모델·토큰')}>${answer.clock?`<span data-fold-keep>${answer.clock} · </span>`:''}<span data-fold-content>${detail}</span></small>`:answer.clock?`<small>${answer.clock}</small>`:'';
  return `<article data-thread-turn="${t.id}">${user.divider}${turnRequest(t,user.clock)}${answer.divider}<div class="design-answer" data-message="${t.id}:answer">${t.answer?`<div class="assistant-answer-heading">${V.assistantIdentity(profile)}</div>`:''}${t.run_id||(!t.answer&&!t.error&&!['queued','steer','cancelled'].includes(t.delivery))?`<div data-progress="${t.id}"></div>`:''}${t.error?`<p data-user class="error-text">${V.esc(t.error)}</p>`:t.delivery==='steered'?`<p data-user class="muted">${V.esc(t.answer)}</p>`:t.answer?`<div data-user>${V.md(t.answer)}</div>`:''}${meta}${V.assistantTurn(t)}${decisionCard(t,data.turns,c?.pending_choice===t.id)}</div></article>`;
 }).join('');
 return {heading,usage,messages:turns};
}
function inputPanel() {
 return `${composer()}<p id="design-error" class="error-text" role="alert"></p>`;
}
function draftPanel(drafts,tab,current) {
 const d=current?.body;
 let body='설계자가 초안을 저장하면 여기에 보입니다.';
 if(d) {
  if(tab==='design')body=`<div data-user>${V.md(d.design||'')}</div>`;
  if(tab==='tasks')body=V.tableFrame('design-tasks','',d.tasks.map(t=>`<tr><td data-col="id" data-user>${V.esc(t.id)}</td><td data-col="title" data-user>${V.esc(t.title)}</td><td data-col="deps" data-user>${V.esc((t.deps||[]).join(', '))}</td><td data-col="touches" data-user>${V.esc((t.touches||[]).join(', '))}</td></tr>`).join(''),{arrow:V.icons.down});
  if(tab==='json')body=`<pre data-user>${V.esc(JSON.stringify(d,null,2))}</pre>`;
 }
 return `<div class="design-draft-heading"><h2>초안 r${current?.revision||0}</h2><nav aria-label="초안 목록">${drafts.map(d=>`<button data-draft-id="${V.esc(d.id)}" aria-pressed="${d===current}" data-user>${V.esc(d.id)} · ${V.esc(d.title)}</button>`).join('')}</nav><nav class="panel-tabs" aria-label="초안 보기">${[['design','설계'],['tasks','Task'],['json','JSON']].map(([k,v])=>`<button data-draft-tab="${k}" aria-pressed="${tab===k}" class="${tab===k?'active':''}">${v}</button>`).join('')}</nav>${d?`<button id="design-copy" class="icon-btn" aria-label="초안 JSON 복사">${V.icons.copy}</button>`:''}${current?.ready?'<button id="design-register" class="small-label">등록</button>':''}</div><div class="design-draft-body">${body}</div>`;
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

// One console owns the current draft and outstanding chat actions.
export function create(get,post,navigate,fail,reload,drawLogRun,toast) {
 let selectedDraft='',chatDialog=null;
 // A fold is page memory, not a stored choice: opening a block never posts, and
 // a new conversation starts with its secondary blocks folded (§3.2).
 const folds=new Set();
 const undoResults=new Map();
 const currentChat=()=>location.pathname==='/design/'+chatID;
 let data=null,tab='design',sending=false,stopping=false,stopTarget=null,accepted=null;
 let modelWrites=Promise.resolve(),modelChange=0,modelSaving=0,modelDirty=false;
 let settings=null,chatID=null,selected='',effort='high',tier='',contextTokens=0,modelOptions=[],modelIndex=0,files=[],adding=Promise.resolve(),fileError='',draftState=null;
 try {const value=localStorage.getItem('theora.design.draft');if(value==='open'||value==='closed')draftState=value;}catch{}
 // Serialize reads, writes and accepted-send edits so a late response cannot
 // overwrite a newer draft. Storage failures never change the live composer.
 const pendingFiles=new Map();
 let composeDB,composeQueue=Promise.resolve();
 function composeTask(action) {
  const result=composeQueue.then(async()=>{
   if(!composeDB)composeDB=new Promise((resolve,reject)=>{
    const open=indexedDB.open('theora-design',1);
    open.onupgradeneeded=()=>open.result.createObjectStore('compose');
    open.onsuccess=()=>resolve(open.result);open.onerror=()=>reject(open.error);
   });
   return action(await composeDB);
  });
  composeQueue=result.catch(()=>{});return result;
 }
 function composeIO(db,mode,key,value) {
  return new Promise((resolve,reject)=>{
   const tx=db.transaction('compose',mode),store=tx.objectStore('compose');
   const request=mode==='readonly'?store.get(key):value?.text||value?.files.length?store.put(value,key):store.delete(key);
   tx.oncomplete=()=>resolve(request.result);tx.onerror=()=>reject(tx.error);tx.onabort=()=>reject(tx.error);
  });
 }
 const composeValue=(text,items)=>({text,files:items.map(f=>({name:f.name,mime:f.mime,blob:new Blob([f.bytes],{type:f.mime})}))});
 function saveCompose() {
  if(choiceState?.typing&&choiceState.chat===chatID)return;
  if(!currentEditor(editor)||editor.editing)return;
  const key=editor.composeKey??(chatID||0),value=composeValue(editor.input.value,files);
  const pending=pendingFiles.get(key);if(pending){pending.text=editor.input.value;pending.files=files;}
  composeTask(db=>composeIO(db,'readwrite',key,value)).catch(()=>{});
 }
 async function loadCompose(e,key) {
  if(choiceState?.typing&&choiceState.chat===chatID)return;
  const change=e?.change,oldFiles=files,pending=pendingFiles.get(key);
  if(pending){e.input.value=pending.text;files=pending.files;paintFiles();resizeText();return;}
  try {
   const value=await composeTask(db=>composeIO(db,'readonly',key));
   if(!value)return;
   const loaded=await Promise.all(value.files.map(f=>readFile(new File([f.blob],f.name,{type:f.mime}))));
   if(!currentEditor(e)||(chatID||0)!==key||e.change!==change||files!==oldFiles||e.editing)return;
   e.input.value=value.text;files=loaded;paintFiles();resizeText();
  }catch{}
 }
 const sameFile=(a,b)=>a.name===b.name&&a.mime===b.mime&&a.bytes.length===b.bytes.length&&a.bytes.every((byte,i)=>byte===b.bytes[i]);
 function unsentFiles(items,sent) {
  const remaining=sent.slice();
  return items.filter(f=>{const index=remaining.findIndex(item=>sameFile(item,f));if(index<0)return true;remaining.splice(index,1);return false;});
 }
 async function acceptedCompose(chat,result,request,active) {
  if(request.edit)return;
  if((chatID||0)===chat&&!editor?.editing)await editor?.composeLoad;
  if(active()||((chatID||0)===chat&&currentEditor(editor)&&!editor.editing)) {
   editor.change++;
   if(editor.input.value===request.payload.text&&!editor.composing){editor.input.value='';resizeText();}
   files=unsentFiles(files,request.files);paintFiles();
   const value=composeValue(editor.input.value,files);
   editor.composeKey=result.chat;
   const pending=pendingFiles.get(chat);
   if(pending){pending.text=editor.input.value;pending.files=files;if(!chat){pending.key=result.chat;pendingFiles.delete(0);pendingFiles.set(result.chat,pending);}}
   composeTask(async db=>{await composeIO(db,'readwrite',result.chat,value);if(!chat)await composeIO(db,'readwrite',0,null);}).catch(()=>{});
  }else {
   const pending=pendingFiles.get(chat);
   if(pending) {
    if(pending.text===request.payload.text)pending.text='';
    pending.files=unsentFiles(pending.files,request.files);
    if(!chat){pending.key=result.chat;pendingFiles.delete(0);pendingFiles.set(result.chat,pending);}
    const value=composeValue(pending.text,pending.files);
    composeTask(async db=>{await composeIO(db,'readwrite',result.chat,value);if(!chat)await composeIO(db,'readwrite',0,null);}).catch(()=>{});
    return;
   }
   await composeTask(async db=>{
    const value=await composeIO(db,'readonly',chat)||{text:'',files:[]};
    if(value.text===request.payload.text)value.text='';
    const remaining=[],sentFiles=request.files.slice();
    for(const f of value.files) {
     const bytes=new Uint8Array(await f.blob.arrayBuffer());
     const index=sentFiles.findIndex(sent=>sent.name===f.name&&sent.mime===f.mime&&sent.bytes.length===bytes.length&&sent.bytes.every((b,i)=>b===bytes[i]));
     if(index<0)remaining.push(f);else sentFiles.splice(index,1);
    }
    value.files=remaining;await composeIO(db,'readwrite',result.chat,value);
    if(!chat)await composeIO(db,'readwrite',0,null);
   }).catch(()=>{});
  }
 }
 const progress=new Map();
 let stream=null,choiceState=null;
 let progressTimer=null,progressValid=()=>false,engineState='stopped';
 // A narrow screen shows one of the body, the list and the draft; the other panes
 // stay in the document, hidden and inert (§3.1). A wide screen keeps three columns.
 let panel='chat',readValid=()=>false,listPlace=null,pickedChat=false;
 const narrowScreen=()=>{
  if(typeof window==='undefined')return false;
  const query=window.matchMedia?.('(width < 1000px)');
  return query?query.matches:window.innerWidth<1000;
 };
 const draftWanted=()=>draftState?draftState==='open':!!data?.drafts?.some(d=>!d.goal_id||d.ready);
 // The stored draft choice is a wide-screen choice: on a narrow screen the open
 // pane decides, so a stored open draft never covers the body the person entered.
 const draftOpen=()=>narrowScreen()?panel==='draft':draftWanted();
 // A failed switch clears the body and its composer, so a body without one cannot
 // be entered: the list stays the only pane and the same chat is chosen again.
 const bodyReady=()=>!!$('design-text');
 // The pane the draw intends to show, and whether that pane is really displayed
 // now: measuring or restoring the reading only happens once it is (§3.1).
 const bodyWanted=()=>!narrowScreen()||(panel==='chat'&&bodyReady());
 const bodyPane=()=>document.querySelector('.design-layout .design-conversation');
 const bodyShown=()=>bodyWanted()&&!!bodyPane()&&!bodyPane().hidden;
 // A pane taken out of display loses its scroll offset, so the list keeps the
 // place it showed whenever the body or the draft covers it (§3.1, 원칙 11).
 const listNode=()=>document.querySelector('.design-layout .design-list');
 function saveListPlace() {const node=listNode();if(node&&!node.hidden)listPlace={top:node.scrollTop,left:node.scrollLeft};}
 function restoreListPlace() {const node=listNode();if(node&&!node.hidden&&listPlace){node.scrollTop=listPlace.top;node.scrollLeft=listPlace.left;}}
 // A width change repaints the panes; it never reads the list or the chat again.
 if(typeof window!=='undefined'){
  const query=window.matchMedia?.('(width < 1000px)');
  if(query?.addEventListener)query.addEventListener('change',()=>paintPanels());
 }
 let reading=null,readingThread=null,readingClose=()=>{},readingApplied=0,readingHeight=0,readingView=0,editor=null;
 const currentEditor=e=>!!e&&editor===e&&e.input.isConnected&&$('design-text')===e.input;
 function put(node,html) {
  if(node.designHTML===html)return;
  const card=data?.chat.pending_choice&&node.matches('.design-messages')?node.querySelector(`[data-choice="${data.chat.pending_choice}"]`):null;
  if(card){putChoiceMessages(node,html,card);node.designHTML=html;return;}
  node.innerHTML=html;node.designHTML=html;
 }
 function putChoiceMessages(node,html,card) {
  // Keep the live question and both ancestors connected. Only its transcript
  // siblings change; moving the input out and back would terminate native IME.
  const staged=document.createElement('div');staged.innerHTML=html;
  const answer=card.parentElement,article=answer.parentElement,keys=new Set();
  for(const next of [...staged.children]) {
   const key=next.dataset.threadTurn;keys.add(key);
   const current=node.querySelector(`[data-thread-turn="${key}"]`);
   if(current!==article) {if(current)current.replaceWith(next);else node.append(next);continue;}
   const nextAnswer=next.querySelector('.design-answer'),nextCard=nextAnswer.querySelector('[data-choice]');
   for(const child of [...article.children])if(child!==answer)child.remove();
   for(const child of [...next.children])if(child!==nextAnswer)answer.before(child);
   for(const child of [...answer.children])if(child!==card)child.remove();
   for(const child of [...nextAnswer.children])if(child!==nextCard)card.before(child);
  }
  for(const child of [...node.children])if(!keys.has(child.dataset.threadTurn))child.remove();
 }
 function applyReading() {
  // A covered body keeps the last position it showed; measuring a hidden pane
  // would overwrite it with zero sizes (§3.1).
  if(!readingThread?.isConnected||!bodyShown())return;
  restoreReading(readingThread,reading);
  const next=captureReading(readingThread);next.bottom=reading.bottom;reading=next;
  readingApplied=readingThread.scrollTop;readingHeight=readingThread.scrollHeight;readingView=readingThread.clientHeight;
  paintStreamJump();
 }
 function changeReading(action) {action();applyReading();}
 function watchReading(root,position) {
  readingThread=$('design-thread');reading=position;applyReading();
  const thread=readingThread;
  const adjust=()=>applyReading();
  const scroll=()=>{
   if(!bodyShown())return;
   if(readingHeight!==thread.scrollHeight||readingView!==thread.clientHeight){adjust();return;}
   if(Math.abs(thread.scrollTop-readingApplied)<1)return;
   reading=captureReading(thread);readingApplied=thread.scrollTop;paintStreamJump();
  };
  const sizes=new ResizeObserver(adjust);
  for(const node of [thread,root.querySelector('.design-messages'),root.querySelector('.design-input')])sizes.observe(node);
  const leaving=new MutationObserver(()=>{if(!thread.isConnected)readingClose();});
  leaving.observe(root,{childList:true});
  thread.addEventListener('scroll',scroll);thread.addEventListener('load',adjust,true);
  readingClose=()=>{chatDialog?.close();sizes.disconnect();leaving.disconnect();thread.removeEventListener('scroll',scroll);thread.removeEventListener('load',adjust,true);closeStream();clearInterval(progressTimer);progressTimer=null;readingThread=null;reading=null;};
 }
 function paintContext() {
  const node=$('design-context');if(!node)return;
  const c=data?.chat,first=settings?.roles.reviewer?.[0];
  const colon=selected.indexOf(':');
  const choice=selected?selected.slice(0,colon)+'/'+selected.slice(colon+1):first?first.provider+'/'+first.model:'';
  const observed=contextValue(c?.context_model,c?.context_used,c?.context_window);
  const label=c?.context_model?`마지막 완료 요청 · 턴 ${c.context_turn} · ${c.context_model} 컨텍스트 ${observed}`:'측정값 없음';
  const text=' · '+(c?.context_model&&choice!==c.context_model?'선택 모델 컨텍스트: 다음 요청에서 확인 · '+label:label);
  if(node.textContent!==text){node.textContent=text;node.title=text;}
 }
 // The stored draft choice belongs to the wide three-column layout. On a narrow
 // screen one pane is open, so returning to the body is not a saved preference.
 function toggleDraft(open) {
  changeReading(()=>{
   if(narrowScreen())panel=open?'draft':'chat';
   else {draftState=open?'open':'closed';try {localStorage.setItem('theora.design.draft',draftState);}catch{}}
   paintPanels();
  });
  if(open&&!$('design-draft-toggle')?.hidden)$('design-draft-toggle').focus();
  else if(!open)returnToBody('design-draft-toggle');
 }
 function paintPanels() {
  const layout=document.querySelector('.design-layout');if(!layout)return;
  const narrow=narrowScreen(),fallback=narrow&&!bodyReady();
  const list=panel==='list'||fallback,showChat=bodyWanted(),showDraft=!fallback&&draftOpen();
  saveListPlace();
  layout.classList.toggle('draft-closed',!showDraft);
  for(const [node,shown] of [[layout.querySelector('.design-list'),!narrow||list],[layout.querySelector('.design-conversation'),showChat],[layout.querySelector('.design-draft'),showDraft]]) {
   if(!node)continue;
   // A hidden pane keeps its DOM and takes no focus or press until it returns.
   node.hidden=!shown;node.inert=!shown;
  }
  restoreListPlace();
  const listToggle=$('design-list-toggle'),draftToggle=$('design-draft-toggle'),back=$('design-list-back');
  if(listToggle)listToggle.hidden=!(narrow&&showChat);
  if(draftToggle)draftToggle.hidden=(narrow&&list)||fallback;
  if(back)back.hidden=!(narrow&&list&&!fallback);
  if(draftToggle){draftToggle.setAttribute('aria-expanded',String(showDraft));draftToggle.title=showDraft?'초안 닫기':'초안 열기';draftToggle.setAttribute('aria-label',draftToggle.title);}
  applyFolds(layout,focusFoldKey());
 }
 function focusList(node) {
  if(!node)return;
  // A browser scrolls the list to reveal a focused row; the place it showed wins.
  node.focus({preventScroll:true});
 }
 function showList() {changeReading(()=>{panel='list';paintPanels();});
  focusList(document.querySelector('.design-list a.active')||$('design-new'));}
 // A plain click on a chat link or 새 대화 is a person's choice, so it returns to
 // the body even when the route lands on the chat that is already open (§3.1).
 function markPick(event) {
  if(!narrowScreen())return;
  if(event&&(event.button>0||event.ctrlKey||event.shiftKey||event.metaKey||event.altKey))return;
  pickedChat=true;
 }
 // Returning from a pane lands on its trigger or the live composer and stores
 // the turns the body now shows (§3.1). A width change does neither, and on a
 // wide screen nothing covered the body, so its draw already stored them.
 function returnToBody(trigger) {changeReading(()=>{panel='chat';paintPanels();});
  const node=trigger&&$(trigger);if(node&&!node.hidden)node.focus();else $('design-text')?.focus();
  if(narrowScreen()&&data?.chat)markRead(chatID,readValid);}
 async function draw(root,id,engine,valid) {
  const entering=!root.querySelector('.design-layout');
  // A person's own pick returns to the body; an SSE redraw of the chat already
  // open leaves the pane they are using alone (§3.1).
  const picked=pickedChat;pickedChat=false;
  let list,detail,config;
  try {
   [list,detail,config]=await Promise.all([get('/api/design'),id?get('/api/design/'+id):null,entering?get('/api/settings'):null]);
  }catch(error) {
   if(!valid())return;
   if(!entering&&chatID!==id) {
    readingClose();editor=null;chatID=null;
    root.querySelector('.design-conversation').replaceChildren();
    root.querySelector('.design-draft').replaceChildren();
    // The body is empty until a retry succeeds, so the list stays operable and
    // the same chat can be chosen again (§3.1 failure boundary).
    if(narrowScreen()){panel='list';paintPanels();
     focusList(document.querySelector('.design-list a.active')||$('design-new'));}
   }
   throw error;
  }
  if(!valid())return;
  if(config)settings=config;
  const sameChat=chatID===id&&!entering;
  data=detail;
  for(const t of data?.turns||[])t.undo_result=undoResults.get(t.id);
  if(accepted?.chat===id&&detail?.turns.some(t=>t.id===accepted.turn))accepted=null;
  if(!sameChat) {
   chatDialog?.close();selectedDraft='';
   accepted=null;sending=false;
   chatID=id;files=[];fileError='';progress.clear();
   setRoomModel(data?.chat.model||settings?.roles.reviewer?.[0]);
  }
  if(sameChat&&!modelSaving&&!editor?.editing)setRoomModel(data?.chat.model);
  // Capture after the reads, without touching the connected composer. A hidden
  // body keeps the last position it showed instead of measuring a zero pane.
  const position=sameChat&&bodyShown()?captureReading($('design-thread')):sameChat&&reading?reading:{bottom:true,top:0};
  if(sameChat&&reading)position.bottom=reading.bottom;
  if(!sameChat) {
   // Opening a chat always lands on its body, whatever pane the list left open.
   const fromList=panel==='list';panel='chat';
   readingClose();editor=null;
   const panes=`<section class="design-conversation"><div class="design-heading"></div><div id="design-thread"><div class="design-messages"></div></div><div class="design-input">${inputPanel()}</div></section><section class="design-draft"></section>`;
   if(entering) {
    root.innerHTML=`<div class="design-layout"><button id="design-draft-toggle" class="icon-btn">${panelIcon}</button><aside class="design-list"></aside>${panes}</div>`;
    $('design-draft-toggle').onclick=()=>toggleDraft(!draftOpen());
   }else {
    const next=document.createElement('div');next.innerHTML=panes;
    for(const selector of ['.design-conversation','.design-draft'])root.querySelector(selector)?.replaceWith(next.querySelector(selector));
   }
   bindEditor();if(editor)editor.composeLoad=loadCompose(editor,id||0);
   updateContents(root,list,id,engine,valid,position,sameChat);
   if(fromList&&narrowScreen())$('design-list-toggle')?.focus();
   return;
  }
  if(picked&&narrowScreen()) {
   // The chosen chat is already open, so its panes and composer stay connected.
   panel='chat';
   updateContents(root,list,id,engine,valid,position,sameChat);
   $('design-list-toggle')?.focus();
   if(data?.chat)markRead(chatID,readValid);
   return;
  }
  updateContents(root,list,id,engine,valid,position,sameChat);
 }
 function bindEditor() {
  const input=$('design-text');if(!input)return;
  const e={input,composing:false,retry:null,editing:null,mode:'queue'};editor=e;e.change=0;
  for(const type of ['input','compositionstart','compositionend'])input.addEventListener(type,()=>{e.change++;});
  input.addEventListener('compositionstart',()=>{e.composing=true;});
  input.addEventListener('compositionend',()=>{e.composing=false;resizeText();});
  input.onkeydown=event=>{
   if(event.isComposing||e.composing)return;
   if(event.key==='Enter'&&event.ctrlKey){event.preventDefault();send();}
  };
  input.oninput=resizeText;
  input.addEventListener('input',saveCompose);
  input.onpaste=event=>{const images=[...event.clipboardData.items].filter(i=>i.kind==='file'&&i.type.startsWith('image/')).map(i=>i.getAsFile()).filter(Boolean);if(images.length){event.preventDefault();queueFiles(images);}};
  $('design-send').onclick=send;
  $('design-stop').onclick=stop;
  for(const mode of ['queue','steer'])$('design-'+mode+'-mode').onclick=()=>{e.mode=mode;paintSend();};
  $('design-edit-cancel').onclick=()=>{if(!sending&&!e.retry?.uncertain){e.editing=null;e.retry=null;fileError='';saveCompose();paintFiles();}};
  $('design-attach').onclick=()=>$('design-file-input').click();
  $('design-file-input').onchange=event=>{queueFiles([...event.target.files]);event.target.value='';};
  bindModels();
  paintFiles();resizeText();
 }
 function foldOf(node) {
  // Standard DOM parent navigation: a real element exposes parentElement/parentNode.
  for(let n=node;n;n=n.parentElement||n.parentNode)if(n.dataset?.fold)return n;
  return null;
 }
 // The trigger names the block it opens; the model fold also names the current
 // model, so a closed fold still reads what it would change (§3.2).
 const foldName=block=>block.dataset.fold==='model'?'모델 · '+(currentModel().model||''):block.dataset.foldLabel;
 // A fold belongs to this conversation, so another chat starts folded (§3.2).
 const foldKey=block=>block.dataset.fold==='model'?'model:'+(data?.chat?.id||0):block.dataset.fold;
 function foldFace(button,name,open) {
  const face=name+'\u0000'+open;
  if(button.designFoldFace===face)return;
  button.designFoldFace=face;button.innerHTML=V.chevron(!open)+`<span>${V.esc(name)}</span>`;
 }
 function applyFolds(root,focusFold) {
  const narrow=narrowScreen();
  // A wide screen shows every block; a narrow one folds it away until this page
  // opens it, and the trigger exists only while the screen is narrow (§3.2).
  for(const block of root.querySelectorAll('[data-fold]')) {
   let button=block.designFold;
   if(!narrow){button?.remove();block.designFold=null;block.removeAttribute('data-folded');block.removeAttribute('data-fold-open');continue;}
   if(!button||!button.isConnected){
    button=document.createElement('button');button.type='button';button.className='small-label design-fold';
    button.innerHTML=V.chevron(false)+`<span>${V.esc(block.dataset.foldLabel)}</span>`;
    block.append(button);block.designFold=button;
   }
   const open=folds.has(foldKey(block));
   button.setAttribute('aria-expanded',String(open));
   foldFace(button,foldName(block),open);
   // The trigger leads the block it opens; one marker folds the rest away.
   block.setAttribute('data-fold-open','');
   block.toggleAttribute('data-folded',!open);
   button.onclick=()=>{
    // Reading a block is a page choice: it never posts and never saves (§3.2).
    if(!folds.has(foldKey(block)))folds.add(foldKey(block));else folds.delete(foldKey(block));
    applyFolds(root,block.dataset.fold);
   };
  }
  // A turn the redraw removed leaves nothing to reopen later.
  for(const key of [...folds])if(key.startsWith('turn:')&&!root.querySelector(`[data-fold="${key}"]`))folds.delete(key);
  if(focusFold){const again=root.querySelector(`[data-fold="${focusFold}"]`)?.designFold;if(again)again.focus();}
 }
 // Every path that replaces the thread or heading DOM re-applies the folds with
 // the focus the person was using, so no redraw loses an open block (§3.2).
 // The focused trigger dies with the replaced DOM, so read it before the put.
 function focusFoldKey() {
  const active=document.activeElement;
  return active?.className?.split(' ')?.includes('design-fold')?foldOf(active)?.dataset.fold||null:null;
 }
 function updateContents(root,list,id,engine,valid,position,sameChat) {
  readValid=valid;
  const focusFold=focusFoldKey();
  const logTops=[...progress.values()].flatMap(p=>[...p.node.querySelectorAll('.design-progress-log')].map(node=>({node,top:node.scrollTop})));
  const listNode=root.querySelector('.design-list'),draftNode=root.querySelector('.design-draft');
  const listTop=listNode?.scrollTop||0,listLeft=listNode?.scrollLeft||0,draftTop=draftNode?.querySelector('.design-draft-body')?.scrollTop||0;
  const content=thread(data,engine,settings?.assistant);
  put(listNode,chatList(list.chats,id));
  put(root.querySelector('.design-heading'),content.heading);
  put(root.querySelector('.design-messages'),content.messages);
  const drafts=(data?.drafts||[]).filter(d=>!d.goal_id||d.ready),current=drafts.find(d=>d.id===selectedDraft)||drafts[0];
  selectedDraft=current?.id||'';
  put(draftNode,draftPanel(drafts,tab,current));draftNode.querySelector('.design-draft-body').scrollTop=draftTop;
  applyFolds(root,focusFold);
  if(listNode){listNode.scrollTop=listTop;listNode.scrollLeft=listLeft;}
  if($('design-new'))$('design-new').onclick=()=>{markPick();navigate('/design').catch(fail);};
  for(const link of listNode?.querySelectorAll('a.design-chat')||[])link.onclick=event=>markPick(event);
  if($('design-list-toggle'))$('design-list-toggle').onclick=showList;
  if($('design-list-back'))$('design-list-back').onclick=()=>returnToBody('design-list-toggle');
  if(stopTarget&&stopTarget.chat===data?.chat.id&&!data.turns.some(t=>t.id===stopTarget.turn&&!t.answer&&!t.error))stopTarget=null;
  paintSend();
  if(editor)paintModels();
  mountProgress(root,engine,valid);paintQueue(root);mountChoice(root);bindAssistant(root);bindChatMenu(root);
  for(const {node,top} of logTops)node.scrollTop=top;
  paintContext();
  if(sameChat){reading=position;applyReading();}else watchReading(root,position);
  mountStream(root);
  paintPanels();
  // Now that the body is displayed, restore the position it kept instead of
  // measuring the hidden pane (§3.1, 원칙 11).
  applyReading();
  for(const button of root.querySelectorAll('[data-draft-tab]'))button.onclick=()=>{tab=button.dataset.draftTab;reload();};
  for(const button of root.querySelectorAll('[data-draft-id]'))button.onclick=()=>{selectedDraft=button.dataset.draftId;reload().catch(fail);};
  if($('design-copy'))$('design-copy').onclick=()=>navigator.clipboard.writeText(JSON.stringify(current.body,null,2)).catch(fail);
  const register=$('design-register');
  if(register)register.onclick=async()=>{
   if(register.disabled)return;
   register.disabled=true;
   try {
    const result=await post('/design/register',{chat:id,goal:current.id,revision:current.revision});
    if(result.status!==200)throw new Error(result.error);
    toast(`Goal ${result.goal}를 등록했습니다.`+(result.warning?' '+result.warning:''),'info');
    if(chatID===id&&currentChat())await reload();
   }catch(error){fail(error);}
   finally{register.disabled=false;}
  };
  markRead(id,valid);
 }
 // Reading is stored only for turns this draw showed in a visible tab of the
 // current chat. A draw also happens in a hidden tab and for a chat the person
 // already left, so both are checked here and not by skipping the draw.
 const readMarks=new Set();
 function markRead(id,valid) {
  const chat=data?.chat;
  // The body must be the pane in view: a list or draft covering it showed nothing (§3.1).
  if(!chat||chat.id!==id||chatID!==id||document.hidden||!valid()||!bodyShown())return;
  const turns=(data.turns||[]).filter(t=>t.unread===true).map(t=>t.id);
  if(!turns.length)return;
  const key=id+':'+turns.join(',');
  if(readMarks.has(key))return;
  readMarks.add(key);
  // A failed request leaves the badges as its only sign, and the next draw asks again.
  post('/design/read',{chat:id,turns}).catch(()=>{}).finally(()=>readMarks.delete(key));
 }
 function bindChatMenu(root) {
  const menu=$('design-chat-menu'),opener=$('design-menu-button');if(!menu)return;
  let last=false;
  menu.ontoggle=event=>{
   const open=event.newState==='open';opener.setAttribute('aria-expanded',String(open));
   if(!open){if(opener.isConnected&&!chatDialog?.open)opener.focus();return;}
   const r=opener.getBoundingClientRect();
   menu.style.top=Math.max(8,Math.min(r.bottom,window.innerHeight-8-menu.getBoundingClientRect().height))+'px';
   menu.style.right=Math.max(8,Math.min(window.innerWidth-r.right,window.innerWidth-menu.getBoundingClientRect().width-8))+'px';
   const items=menu.querySelectorAll('button');items[last?items.length-1:0]?.focus();last=false;
  };
  menu.onkeydown=event=>V.menuKeys(event,menu,opener,()=>menu.hidePopover());
  opener.onkeydown=event=>{if(['ArrowDown','ArrowUp'].includes(event.key)){event.preventDefault();last=event.key==='ArrowUp';menu.showPopover();}};
  for(const button of root.querySelectorAll('[data-chat-action]'))button.onclick=()=>{
   const chat=data.chat,action=button.dataset.chatAction;
   $('design-chat-menu').hidePopover();
   if(action==='compact'){changeChat(chat,action,{}).catch(fail);return;}
   const dialog=document.createElement('dialog');chatDialog=dialog;
   const scope=action==='scope';
   const body=scope?`<label>모드<select id="chat-mode"><option value="sandbox" ${chat.mode==='sandbox'?'selected':''}>안전 모드</option><option value="unrestricted" ${chat.mode==='unrestricted'?'selected':''}>자유 모드</option></select></label><label>작업 폴더 (한 줄에 하나)<textarea id="chat-folders" data-user>${V.esc((chat.folders||[]).join('\n'))}</textarea></label>`:'';
   dialog.innerHTML=V.dialogShell({title:scope?'대화 설정':action==='delete'?'대화 삭제':'대화 초기화',note:scope?'이 대화의 범위만 바꿉니다.':action==='delete'?'대화·첨부·초안을 삭제할까요? Goal과 실행 기록은 남습니다.':'이전 완료 턴을 다음 문맥에서 빼고 checkpoint를 비울까요? 화면 기록과 초안은 남습니다.',body:body+'<p class="error-text" role="alert"></p>',confirm:scope?'저장':action==='delete'?'삭제':'초기화'});
   // The dialog owns its buttons, not the global settings dispatcher.
   for(const node of dialog.querySelectorAll('[data-action]')){node.setAttribute('data-chat-dialog',node.dataset.action);node.removeAttribute('data-action');}
   let busy=false;
   dialog.addEventListener('cancel',event=>{if(busy)event.preventDefault();});
   dialog.querySelector('[data-chat-dialog="dialog-cancel"]').onclick=()=>{if(!busy)dialog.close();};
   const confirm=dialog.querySelector('[data-chat-dialog="dialog-confirm"]');
   if(action==='delete'){confirm.classList.remove('btn-accent');confirm.classList.add('btn-danger');}
   confirm.onclick=async()=>{
    if(busy)return;busy=true;confirm.disabled=true;
    try {
     const fields=scope?{mode:dialog.querySelector('#chat-mode').value,folders:dialog.querySelector('#chat-folders').value.split('\n').filter(s=>s!=='')}:{};
     await changeChat(chat,action,fields);dialog.close();
    }catch(error){dialog.querySelector('.error-text').textContent=error.message;}
    finally{busy=false;confirm.disabled=false;}
   };
   dialog.addEventListener('close',()=>{dialog.remove();if(chatDialog===dialog)chatDialog=null;if(button.isConnected)$('design-menu-button')?.focus();});
   document.body.append(dialog);dialog.showModal();
  };
 }
 async function changeChat(chat,action,fields) {
  const result=await post('/design/'+action,{chat:chat.id,...fields});
  if(result.status!==200)throw new Error(result.error);
  if(result.warnings?.length)fail(new Error(result.warnings.map(w=>w.folder+' ('+w.operation+'): '+w.error).join('\n')));
  if(chatID!==chat.id||!currentChat())return;
  if(action==='delete')await navigate('/design');else await reload();
 }
 function assistantClocks(root) {
  for(const clock of root.querySelectorAll('[data-ask-until]')) {
   const seconds=Math.max(0,Math.ceil((Date.parse(clock.dataset.askUntil)-Date.now())/1000));
   clock.textContent=`(남은 시간 ${Math.floor(seconds/60)}:${String(seconds%60).padStart(2,'0')})`;
   if(!seconds)clock.closest('.assistant-ask').innerHTML='<p data-ask-result>만료 · 실행하지 않음</p>';
  }
 }
 function bindAssistant(root) {
  assistantClocks(root);
  for(const button of root.querySelectorAll('[data-assistant-decision]'))button.onclick=async()=>{
   const card=button.closest('.assistant-ask');
   for(const b of card.querySelectorAll('button'))b.disabled=true;
   try {
    const result=await post('/design/decide',{run:Number(card.dataset.askRun),seq:Number(card.dataset.askSeq),decision:button.dataset.assistantDecision});
    if(result.status!==200||result.warning){fileError=result.warning||result.error;paintFiles();}
    await reload();
   }catch(error){card.querySelector('.error-text').textContent=error.message;for(const b of card.querySelectorAll('button'))b.disabled=false;fail(error);}
  };
  for(const button of root.querySelectorAll('[data-assistant-undo]'))button.onclick=()=>{
   const turn=data.turns.find(t=>t.id===Number(button.dataset.assistantUndo));
   V.confirmAssistantUndo(turn,button,async()=>{
    const result=await post('/design/undo',{turn:turn.id});
    if(result.status!==200)throw new Error(result.error);
    undoResults.set(turn.id,`되돌림: ${result.restored.join(', ')||'없음'}\n뒤에 바뀌어 건너뜀: ${result.skipped.join(', ')||'없음'}`);
   },()=>reload().catch(fail));
  };
 }
 function mountProgress(root,engine,valid) {
  progressValid=valid;engineState=engine;
  for(const t of data?.turns||[]) {
   let slot=root.querySelector(`[data-progress="${t.id}"]`);
   let p=progress.get(t.id);
   if(!slot&&!p?.node.isConnected){progress.delete(t.id);continue;}
   if(!slot&&p.runID!==t.run_id)slot=p.node;
   if(!p||p.runID!==t.run_id) {
    const node=document.createElement('div');node.className='design-progress';
    node.innerHTML=t.run_id?`<button class="design-progress-head" aria-expanded="false"><span class="design-progress-arrow chevron folded">${V.icons.down}</span> <span class="design-typing"><i></i><i></i><i></i></span> <span class="design-progress-text"></span> <span class="design-progress-activity"></span></button><div class="design-progress-log" hidden><p class="error-text" hidden></p><section data-run="${t.run_id}"><div class="run-heading"></div></section></div>`:'<p class="muted"><span class="design-typing"><i></i><i></i><i></i></span> <span class="design-progress-text"></span></p>';
    p={node,runID:t.run_id,after:0,open:false,opened:false,follow:false,logTop:0,busy:0,loaded:false,queue:Promise.resolve(),calls:new Map(),activity:'시작하는 중'};
    progress.set(t.id,p);
    if(t.run_id)node.querySelector('button').onclick=()=>changeReading(()=>{
     const log=node.querySelector('.design-progress-log');
     p.open=!p.open;node.querySelector('button').setAttribute('aria-expanded',String(p.open));
     node.querySelector('.design-progress-arrow').classList.toggle('folded',!p.open);
     if(p.open) {
      log.hidden=false;
      // The hidden box keeps no reliable offset, so reopening uses the fold state.
      log.scrollTop=p.opened?(p.follow?log.scrollHeight:p.logTop):0;
      p.opened=true;
     }else {
      p.follow=log.scrollHeight-log.scrollTop-log.clientHeight<40;p.logTop=log.scrollTop;log.hidden=true;
     }
     if(p.open&&!p.loaded)loadProgress(t.id,p);
     progressClocks();
    });
   }
   const pending=!t.answer&&!t.error&&!['queued','steer','cancelled'].includes(t.delivery);
   p.pending=pending;p.turn=t;if(slot)slot.replaceWith(p.node);paintProgress(p);
   if(!p.loaded&&p.runID)loadProgress(t.id,p);
  }
  progressClocks();
 }
 function elapsed(start,end=Date.now()) {
  const n=Math.max(0,Math.floor((end-Date.parse(start))/1000));
  return n>=3600?`${Math.floor(n/3600)}시간 ${Math.floor(n%3600/60)}분`:n>=60?`${Math.floor(n/60)}분 ${n%60}초`:`${n}초`;
 }
 function paintProgress(p) {changeReading(()=>{
  const t=p.turn,stopped=!p.runID&&engineState==='stopped';
  let text=t.error?'작업 기록':`${elapsed(t.created_at,Date.parse(t.answered_at))} 동안 작업`;
  if(p.pending)text=stopped?'엔진이 꺼져 있습니다. 엔진을 켜면 설계자가 답합니다.':`${p.runID?'생각 중':'시작하는 중'} · ${elapsed(t.created_at)}`;
  p.node.querySelector('.design-progress-text').textContent=text;
  const activity=p.node.querySelector('.design-progress-activity');
  if(activity)activity.textContent=p.pending?(p.commentary?.trimEnd().split('\n').at(-1)||p.activity):'';
  p.node.querySelector('.design-typing').hidden=!p.pending||stopped;
 });}
 function progressActivity(p,events) {
  for(const e of events) {
   if(e.kind==='tool_call'){p.calls.set(e.call||e.seq,e);p.activity=toolActivity(e);}
   else if(e.kind==='tool_result'){
    p.calls.delete(e.call||[...p.calls.keys()].at(-1));
    const last=[...p.calls.values()].at(-1);p.activity=last?toolActivity(last):'모델 응답을 기다리는 중';
   }else if(e.kind==='model_request')p.activity='모델 응답을 기다리는 중';
  }
 }
 async function confirmInput(p,events) {
  if(p.applied)return;
  for(const e of events.filter(e=>e.kind==='model_request')) {
   // Checkpoint requests share the event kind, including failed checkpoints
   // without a preceding compaction note. Inspect the existing request detail.
   const body=await get('/api/log/theora-designer/designer?event='+e.seq);
   if(body.kind==='model_request'&&typeof body.text==='string'&&!body.text.split('\n\n',2)[1]?.startsWith('user:\n# 요약할 기록\n')){p.applied=true;return;}
  }
 }
 function toolActivity(e) {
  const labels={read_file:'파일을 읽는 중',list_dir:'폴더를 보는 중',search:'검색하는 중',save_draft:'초안을 저장하는 중',reply:'답을 정리하는 중'};
  const path=['read_file','list_dir','search'].includes(e.label)?' · '+Array.from(e.text||'').slice(0,60).join(''):'';
  return (labels[e.label]||e.label+' 실행 중')+path;
 }
 function loadProgress(id,p,fresh=false) {
  if(!p.runID||!progressValid())return;
  if(p.busy&&!fresh)return p.queue;
  p.busy++;
  return progressTask(id,p,()=>get('/api/log/theora-designer/designer?run='+p.runID+'&after='+(p.loaded?p.after:0)),true).finally(()=>{p.busy--;});
 }
 function progressTask(id,p,read,initial=false) {
  // A same-chat detail read may advance its draw serial while this run is live.
  const valid=()=>p.node.isConnected&&currentChat()&&progress.get(id)===p;
  p.queue=p.queue.then(async()=>{
   if(!valid())return;
   let runs=await read();
   if(!valid())return;
   // Until the first full snapshot succeeds, pushes do not cover its earlier rows.
   if(!initial&&!p.loaded) {
    p.waiting ||= new Map();
    for(const run of runs)for(const e of run.events)p.waiting.set(e.seq,e);
    return;
   }
   const prior=[],seen=new Set([p.runID]);
   let previous=initial&&!p.loaded&&runs.find(run=>run.run===p.runID);
   while(previous) {
    const from=Number(previous.events.find(e=>e.kind==='note'&&e.label==='continued_from')?.text);
    if(!Number.isSafeInteger(from)||from<=0||seen.has(from))break;
    seen.add(from);
    previous=(await get('/api/log/theora-designer/designer?run='+from)).find(run=>run.run===from);
    if(previous)prior.unshift(previous);
   }
   if(!valid())return;
   if(!p.loaded&&p.waiting)runs=runs.map(run=>({...run,events:
    [...new Map([...p.waiting.values(),...run.events].map(e=>[e.seq,e])).values()].sort((a,b)=>a.seq-b.seq)
   }));
   for(const run of runs)await confirmInput(p,run.events.filter(e=>e.seq>p.after));
   if(!valid())return;
   changeReading(()=>{
    const log=p.node.querySelector('.design-progress-log'),open=!log.hidden;
    // Measure the box before drawing, as the log screen does.
    const top=log.scrollTop,rows=log.querySelectorAll('.event,.log-commentary').length,bottom=log.scrollHeight-top-log.clientHeight<40;
    const section=log.querySelector('[data-run="'+p.runID+'"]');
    for(const run of prior) {
     const earlier=document.createElement('section');earlier.innerHTML='<div class="run-heading"></div>';
     log.insertBefore(earlier,section);
     drawLogRun(earlier,run,'theora-designer/designer');
    }
    for(const run of runs) {
     const events=run.events.filter(e=>e.seq>p.after);
     progressActivity(p,events);
     p.after=Math.max(p.after,drawLogRun(section,{...run,events},'theora-designer/designer'));
    }
    // A folded box keeps its remembered offset; the first rows start at the top.
    if(open)log.scrollTop=rows?(bottom?log.scrollHeight:top):0;
    log.querySelector('.error-text').hidden=true;p.loaded ||= initial;p.waiting=null;
    paintProgress(p);paintQueue(document);
   });
  }).catch(error=>{
   if(!error.cancelled&&valid())changeReading(()=>{const line=p.node.querySelector('.error-text');line.textContent='로그를 불러오지 못했습니다: '+error.message;line.hidden=false;});
  });
  return p.queue;
 }
 async function log(message) {
  if(message.goal!=='theora-designer'||message.task!=='designer')return;
  let changed=false;
  await Promise.all([...progress].map(([id,p])=>{
   const runs=message.runs.filter(run=>run.run===p.runID);
   if(runs.length)return progressTask(id,p,()=>{
    if(runs.some(run=>run.events.some(e=>e.seq>p.after&&e.kind==='note'&&['assistant_ask','assistant_decision','assistant_blocked'].includes(e.label))))changed=true;
    return runs;
   });
  }));
  if(changed&&progressValid())await reload();
 }
 function refreshLogs() {
  return Promise.all([...progress].map(([id,p])=>loadProgress(id,p,true)));
 }
 function progressClocks() {
  const pending=progressValid()&&[...progress.values()].some(p=>p.pending);
  if(!pending){clearInterval(progressTimer);progressTimer=null;}
  if(pending&&!progressTimer)progressTimer=setInterval(()=>{
   if(!progressValid()){progressClocks();return;}
   for(const p of progress.values())if(p.pending)paintProgress(p);
   assistantClocks(document);
  },1000);
 }
 function closeStream() {
  if(!stream)return;
  stream.source?.close();stream.node.remove();stream.jump.remove();stream=null;
 }
 function streamActive(s) {
  const active=stream===s&&s.thread.isConnected&&chatID===s.chat&&currentChat();
  if(!active&&stream===s)closeStream();
  return active;
 }
 function mountStream(root) {
  const turn=data?.turns?.find(t=>t.delivery==='running'&&t.run_id&&!t.answer&&!t.error&&!t.stopping);
  if(!turn||data.chat.stopping){closeStream();return;}
  if(stream&&(stream.chat!==chatID||stream.turn!==turn.id||stream.run!==turn.run_id))closeStream();
  if(!stream) {
   const node=document.createElement('div');node.className='design-stream';
   node.innerHTML='<small class="design-stream-status" role="status"></small><div class="design-stream-items"></div><button class="small-label design-stream-jump" hidden>새 응답으로 이동</button>';
   stream={chat:chatID,turn:turn.id,run:turn.run_id,node,jump:node.querySelector('button'),root,thread:$('design-thread'),seq:0,items:new Map(),done:false};
   const s=stream;
   s.jump.onclick=()=>{if(streamActive(s)){reading.bottom=true;applyReading();paintStreamJump();}};
   connectStream(s);
  }
  if(!stream.done)changeReading(()=>{
   root.querySelector(`[data-message="${turn.id}:answer"]`)?.append(stream.node);
   root.querySelector('.design-heading').append(stream.jump);
  });
 }
 function streamStatus(s,text) {
  if(streamActive(s))changeReading(()=>{s.node.querySelector('.design-stream-status').textContent=text;});
 }
 function paintStreamJump() {
  if(stream)stream.jump.hidden=stream.done||!!reading?.bottom||!stream.items.size;
 }
 function connectStream(s) {
  streamStatus(s,'실시간 응답 연결 중');
  try {
   const source=new EventSource(`/api/design/stream/${s.chat}?turn=${s.turn}&run=${s.run}`);s.source=source;
   source.onopen=()=>{if(streamActive(s)&&!s.done)streamStatus(s,'실시간 응답 · 미확정');};
   source.onerror=()=>{
    if(!streamActive(s)||s.done)return;
    streamStatus(s,source.readyState===2?'실시간 연결 실패 · 화면을 새로고침해 다시 연결하세요':'실시간 연결 끊김 · 재접속 중 (마지막 표시 유지)');
   };
   for(const kind of ['snapshot','update','terminal'])source.addEventListener(kind,event=>{
    if(!streamActive(s)||s.done)return;
    try {receiveStream(s,kind,JSON.parse(event.data),Number(event.lastEventId));}
    catch {source.close();streamStatus(s,'실시간 응답을 읽지 못했습니다 · 화면을 새로고침하세요');}
   });
  }catch {streamStatus(s,'실시간 연결 실패 · 화면을 새로고침해 다시 연결하세요');}
 }
 function receiveStream(s,kind,value,seq) {
  if(kind==='terminal') {
   if(value.chat?.id!==s.chat||!value.turns?.some(t=>t.id===s.turn))return;
   s.done=true;s.source.close();
   // The read-only terminal omits delivery and chat input/usage state. Keep
   // the last full detail until GET succeeds; it alone can replace that state.
   changeReading(()=>{s.node.querySelector('.design-stream-items').replaceChildren();s.jump.remove();});
   streamStatus(s,'응답 종료 · 저장 상태 확인 중');
   Promise.resolve(reload()).catch(error=>{
     if(error.cancelled)return;
    streamStatus(s,'저장 상태 확인 실패 · 화면을 새로고침하세요 (이전 상태 유지)');
    fail(error);
   });return;
  }
  if(value.chat!==s.chat||value.turn!==s.turn||value.run!==s.run||!Number.isSafeInteger(seq)||seq<0)return;
  if(seq<s.seq||(kind==='update'&&seq===s.seq))return;
  changeReading(()=>{
   if(kind==='snapshot') {
    s.items.clear();
    s.node.querySelector('.design-stream-items').replaceChildren();
    for(const event of value.items||[])foldStream(s,event,true);
   }else {
    for(const event of value.events||[])if(event.seq>s.seq&&event.seq<=seq){foldStream(s,event);s.seq=event.seq;}
   }
   const p=progress.get(s.turn);
   if(p){p.commentary=[...s.items.values()].filter(item=>item.kind==='commentary').at(-1)?.text;paintProgress(p);}
   s.seq=seq;paintStreamJump();
  });
 }
 function foldStream(s,e,snapshot=false) {
  const key=`${e.request}:${e.attempt}:${e.kind}:${e.item}`;
  let item=s.items.get(key);
  if(e.op==='reset'){item?.node?.remove();s.items.delete(key);}
  else {
   if(!item) {
    item={kind:e.kind,text:snapshot?e.text||'':'',truncated:false};s.items.set(key,item);
    if(e.kind==='reply') {
     const node=document.createElement('div');node.className='design-stream-item';
     node.innerHTML='<small></small><div class="design-stream-text"></div>';item.node=node;
     s.node.querySelector('.design-stream-items').append(node);
    }
   }
   if(e.op==='append'&&!snapshot)item.text+=e.text||'';
   if(e.op==='begin')item.text=e.text||'';
   item.truncated=item.truncated||e.truncated||e.op==='truncated';
   // Partial Markdown is text, never HTML; only the stored answer goes through V.md.
   if(item.node) {
    item.node.querySelector('.design-stream-text').textContent=item.text.trimEnd();
    item.node.querySelector('small').textContent='답변 작성 중 · 미확정'+(item.truncated?' · 미리보기 한도 도달':'');
   }
  }
 }
 function resizeText() {changeReading(()=>{
  const input=$('design-text');if(!input)return;
  paintSend();input.style.height='auto';input.style.height=input.scrollHeight+'px';
 });}
 function currentModel() {
  const first=settings?.roles.reviewer?.[0];
  if(!selected)return first||{};
  const colon=selected.indexOf(':');
  return {provider:selected.slice(0,colon),model:selected.slice(colon+1),effort,service_tier:tier,context_tokens:contextTokens};
 }
 function modelCapability(m=currentModel()) {
  const items=settings?.models;
  if(items?.status?.[m.provider]?.ok===false)return {};
  const found=items?.[m.provider]?.find(item=>item.id===m.model);
  return found?.capability_lookup_failed?{}:found||{};
 }
 const modelLevels=V.modelLevels,fastTier=V.fastTier;
 function setRoomModel(m) {
  if(!m)return;
  modelDirty=false;
  selected=m.provider+':'+m.model;effort=m.effort||'';tier=m.service_tier||'';contextTokens=m.context_tokens||0;
 }
 function saveModel() {
  modelDirty=true;
  const chat=chatID,model={...currentModel()},change=++modelChange;
  if(!chat)return;
  modelSaving++;
  modelWrites=modelWrites.then(()=>post('/design/model',{chat,model})).then(result=>{
   if(chatID===chat&&modelChange===change){setRoomModel(result.model);paintModels();}
  }).catch(fail).finally(()=>{modelSaving--;});
 }
 function chooseModel(value) {
  const previous=currentModel();selected=value;
  const colon=value.indexOf(':'),provider=value.slice(0,colon),model=value.slice(colon+1);
  const saved=Object.values(settings.roles).flat().find(r=>r.provider===provider&&r.model===model);
  const c=modelCapability({provider,model}),levels=modelLevels(c);
  const stored=saved||(previous.provider===provider&&previous.model===model?previous:{});
  effort=stored.effort||previous.effort||'';
  tier=stored.service_tier||(Array.isArray(c.service_tiers)?previous.service_tier:'')||'';
  // Admission owns the window rules for a new choice, not another role's window.
  contextTokens=0;
  let changed=false;
  if(levels.length&&!levels.includes(effort)&&!stored.effort) {effort=levels.includes('high')?'high':levels[0];changed=true;}
  if(Array.isArray(c.service_tiers)&&tier&&tier!=='default'&&!c.service_tiers.some(t=>t.id===tier)) {tier='default';changed=true;}
  $('design-model-note').textContent=changed?'이 모델의 지원에 맞춰 다음 전송 설정을 기본값으로 바꿨습니다.':'';
  paintModels();modelMenu(false);saveModel();
 }
 function modelMenu(open) {
  $('design-model-menu').hidden=!open;$('design-model').setAttribute('aria-expanded',String(open));
  if(open){$('design-model-search').value='';paintModelList();$('design-model-search').focus();}
 }
 function bindModels() {
  const button=$('design-model'),search=$('design-model-search'),picker=$('design-tools');
  button.onclick=()=>modelMenu($('design-model-menu').hidden);
  button.onkeydown=event=>{if(['ArrowDown','ArrowUp'].includes(event.key)){event.preventDefault();modelMenu(true);}};
  picker.addEventListener('focusout',event=>{if(!picker.contains(event.relatedTarget))modelMenu(false);});
  search.oninput=()=>{modelIndex=0;paintModelList();};
  search.onkeydown=event=>{
   if(event.isComposing)return;
   if(event.key==='Escape'){event.preventDefault();modelMenu(false);button.focus();return;}
   const options=$('design-model-list').querySelectorAll('[role=option]');
   if(!options.length)return;
   if(['ArrowDown','ArrowUp','Home','End','Enter'].includes(event.key))event.preventDefault();
   if(event.key==='Enter'){chooseModel(options[modelIndex].dataset.value);button.focus();return;}
   if(event.key==='ArrowDown')modelIndex=(modelIndex+1)%options.length;
   if(event.key==='ArrowUp')modelIndex=(modelIndex+options.length-1)%options.length;
   if(event.key==='Home')modelIndex=0;
   if(event.key==='End')modelIndex=options.length-1;
   markModelOption();
  };
  $('design-reasoning').oninput=()=>{
   const c=modelCapability(),levels=modelLevels(c),value=levels[Number($('design-reasoning').value)];
   if(!value||$('design-reasoning').disabled)return;
   effort=value;contextTokens=0;paintModels();saveModel();
  };
  $('design-fast').onclick=()=>{
   const fast=fastTier(modelCapability());if(!fast||$('design-fast').disabled)return;
   tier=tier===fast.id?'default':fast.id;contextTokens=0;paintModels();saveModel();
  };
 }
 function paintModelList() {
  const query=$('design-model-search').value.toLowerCase(),list=$('design-model-list');
  const options=modelOptions.filter(o=>o.label.toLowerCase().includes(query));
  // Providers are the group heads, so an option shows only its model id (UI 표준 §5.10). The index stays
  // the filtered option order, which is the same order the providers appear in.
  const groups=V.providerIDs().map(provider=>{
   const rows=options.map((option,index)=>[option,index]).filter(([option])=>option.value.startsWith(provider+':'));
   if(!rows.length)return '';
   const name=V.providerName(provider);
   return `<div role="group" aria-label="${V.esc(name)}"><div class="menu-head">${V.esc(name)}</div>${rows.map(([option,index])=>{
    const model=option.value.slice(provider.length+1),picked=option.value===selected;
    return `<button id="design-model-option-${index}" class="menu-item" role="option" tabindex="-1" data-value="${V.esc(option.value)}" aria-selected="${picked}" title="${V.esc(model)}"><span class="menu-check" aria-hidden="true">${picked?V.icons.check:''}</span><span class="menu-label">${V.esc(model)}</span></button>`;
   }).join('')}</div>`;
  }).join('');
  put(list,groups||'<p>일치하는 모델 없음</p>');
  for(const option of list.querySelectorAll('[role=option]'))option.onclick=()=>{chooseModel(option.dataset.value);$('design-model').focus();};
  modelIndex=Math.max(0,Math.min(modelIndex,options.length-1));markModelOption();
 }
 function markModelOption() {
  const options=$('design-model-list').querySelectorAll('[role=option]'),active=options[modelIndex];
  for(const option of options)option.classList.toggle('active',option===active);
  const search=$('design-model-search');
  if(active){search.setAttribute('aria-activedescendant',active.id);active.scrollIntoView({block:'nearest'});}
  else search.removeAttribute('aria-activedescendant');
 }
 function paintModels() {
  const select=$('design-model');if(!select||!settings)return;
  const items=settings.models;
  modelOptions=[];
  for(const provider of V.providerIDs()) {
   const names=new Set((items[provider]||[]).map(m=>m.id));
   if(selected.startsWith(provider+':'))names.add(selected.slice(provider.length+1));
   for(const model of [...names].sort())modelOptions.push({value:provider+':'+model,label:provider+' / '+model});
  }
  select.value=selected;select.title=modelOptions.find(o=>o.value===selected)?.label||selected;put(select,`<span>${V.esc(currentModel().model||'')}</span>`);
  // The folded model line names the current choice, so it reads while closed.
  const tools=$('design-model-tools'),button=tools?.designFold;
  if(button)foldFace(button,foldName(tools),button.getAttribute('aria-expanded')==='true');
  if(!$('design-model-menu').hidden)paintModelList();
  paintEffort();paintContext();
 }
 function paintEffort() {
  const select=$('design-effort');if(!select)return;
  const m=currentModel(),c=modelCapability(m),levels=modelLevels(c),range=$('design-reasoning');
  const index=levels.indexOf(m.effort),fast=fastTier(c);
  // Keep stored selections visible even when capability metadata excludes them.
  select.value=m.effort||'';select.disabled=!selected;
  range.max=String(Math.max(0,levels.length-1));range.value=String(Math.max(0,index));
  range.disabled=!levels.length;
  V.effortTrack(range);
  range.setAttribute('aria-valuetext',[m.effort||'선택 없음',V.effortNote(c,m.effort)].filter(Boolean).join(' · '));
  put($('design-effort-ticks'),(levels.length?levels:[m.effort]).map((e,i)=>`<option value="${i}" label="${V.esc(e)}"></option>`).join(''));
  $('design-effort-note').textContent=range.getAttribute('aria-valuetext');
  const button=$('design-fast'),on=!!fast&&m.service_tier===fast.id;
  button.hidden=!fast;
  button.disabled=!fast;button.setAttribute('aria-pressed',String(on));
  const reason=fast?'Fast: 추가 사용량이 생길 수 있습니다.':'';
  button.title=reason;
  $('design-fast-note').textContent=reason+(m.service_tier&&m.service_tier!=='default'&&!on?` · 저장 선택 ${m.service_tier}${fast?' (Fast 아님)':''}`:'');
  $('design-model').designModel={...m,context_tokens:m.context_tokens||0};
 }
 function paintFiles() {changeReading(()=>{
  if(!$('design-files'))return;
  $('design-files').innerHTML=files.map((a,i)=>`<span class="design-file"><span data-user>${V.esc(a.name)} · ${size(a.bytes.length)}</span><button data-remove-file="${i}" data-user data-app-label="첨부 제거" class="icon-btn" aria-label="${V.esc(a.name)} 제거">${V.icons.x}</button></span>`).join('');
  for(const [i,chip] of [...$('design-files').children].entries())if(files[i].preview)chip.prepend(files[i].preview);
  for(const button of $('design-files').querySelectorAll('[data-remove-file]'))button.onclick=()=>{if(data?.chat.pending_choice)return;if(sending)return;files.splice(Number(button.dataset.removeFile),1);editor.change++;saveCompose();paintFiles();};
  $('design-error').textContent=fileError;resizeText();
 });}
 function queueFiles(incoming) {
  if(data?.chat.pending_choice)return;
  if(sending)return;
  const e=editor,key=e.composeKey??(chatID||0),editing=e.editing;e.change++;
  // Keep only in-flight attachment drafts here. Navigation may replace the
  // editor, but not the draft to which this selection belongs.
  let draft=pendingFiles.get(key);
  if(!draft){draft={key,text:e.input.value,files,jobs:0};if(!editing)pendingFiles.set(key,draft);}
  draft.jobs++;
  const visible=()=>currentEditor(editor)&&(editor.composeKey??(chatID||0))===draft.key&&editor.editing===editing&&!data?.chat.pending_choice;
  adding=adding.then(async()=>{
   if(visible())fileError='';
   for(const file of incoming) {
    try {
     const a=await readFile(file);
     if(editing&&!currentEditor(e))continue;
     if(visible()){draft.text=editor.input.value;draft.files=files;}
     if(draft.files.length>=5)throw Error('첨부는 한 턴에 5개까지입니다');
     const next=[...draft.files,a],total=next.reduce((n,f)=>n+f.bytes.length,0),text=next.filter(f=>f.mime==='text/plain').reduce((n,f)=>n+f.bytes.length,0);
     if(total>10*1048576||text>256*1024)throw Error('첨부 합계는 10 MiB, text 합계는 256 KiB까지입니다');
     draft.files=next;
     if(visible()){files=next;editor.change++;paintFiles();saveCompose();}
     else if(!editing){const value=composeValue(draft.text,next);composeTask(db=>composeIO(db,'readwrite',draft.key,value)).catch(()=>{});}
    }catch(error){if(visible()){fileError=error.message;paintFiles();}}
   }
  }).finally(()=>{if(--draft.jobs===0&&pendingFiles.get(draft.key)===draft)pendingFiles.delete(draft.key);});
 }
 async function readFile(file) {
  if(!file.name||new TextEncoder().encode(file.name).length>200||/[\/\\\x00]/.test(file.name))throw Error('첨부 이름은 경로 구분자 없이 1–200 byte여야 합니다');
  let blob=file,mime=file.type;
  if(mime==='image/png'||mime==='image/jpeg') {
   const image=await createImageBitmap(file);
   try {
    const longest=Math.max(image.width,image.height);
    if(longest>2000) {
     const canvas=document.createElement('canvas');canvas.width=Math.max(1,Math.round(image.width*2000/longest));canvas.height=Math.max(1,Math.round(image.height*2000/longest));
     canvas.getContext('2d').drawImage(image,0,0,canvas.width,canvas.height);
     blob=await new Promise((resolve,reject)=>canvas.toBlob(b=>b?resolve(b):reject(Error('이미지를 줄이지 못했습니다')),mime,0.9));
    }
   }finally{image.close();}
   if(blob.size>5*1048576)throw Error('이미지는 하나에 5 MiB까지입니다');
  }else {
   if(!mime.startsWith('text/')&&!/\.(md|go|js|ts|json|yaml|yml|toml|sql|css|html|txt|log)$/i.test(file.name))throw Error('text, png, jpeg 파일만 첨부할 수 있습니다');
   mime='text/plain';
   if(blob.size>256*1024)throw Error('text 합계는 256 KiB까지입니다');
  }
  const bytes=new Uint8Array(await blob.arrayBuffer());
  if(mime==='text/plain') {
   try {new TextDecoder('utf-8',{fatal:true}).decode(bytes);}catch{throw Error('text 파일은 UTF-8이어야 합니다');}
   if(bytes.includes(0))throw Error('text 파일에는 NUL을 넣을 수 없습니다');
  }
  let binary='';for(const b of bytes)binary+=String.fromCharCode(b);
  const preview=mime.startsWith('image/')?await imagePreview(bytes,mime,file.name):null;
  return {name:file.name,mime,bytes,data:btoa(binary),preview};
 }
 async function imagePreview(bytes,mime,name) {
  const image=await createImageBitmap(new Blob([bytes],{type:mime}));
  try {
   const preview=document.createElement('canvas'),scale=Math.min(1,96/Math.max(image.width,image.height));
   preview.width=Math.max(1,Math.round(image.width*scale));preview.height=Math.max(1,Math.round(image.height*scale));
   preview.setAttribute('role','img');preview.setAttribute('aria-label',name);
   const context=preview.getContext('2d');
   if(!context)throw Error('이미지 미리보기를 만들지 못했습니다');
   context.drawImage(image,0,0,preview.width,preview.height);
   return preview;
  }finally{image.close();}
 }
 function paintQueue(root) {
  const labels={ready:'수용됨 · 실행 대기',queued:'대기열',steer:'반영 대기 · 현재 단계가 끝나면 반영',running:'반영 중 · 모델 요청 대기',done:'작업 종료',cancelled:'취소됨',steered:'추가 지시로 이어가는 중'};
  for(const t of data?.turns||[]) {
   const node=root.querySelector(`[data-delivery="${t.id}"]`),p=progress.get(t.id);
   if(node)node.textContent=(p?.runID===t.run_id&&p?.applied&&t.delivery!=='steered'?'반영됨':labels[t.delivery]||'')+(t.delivery==='queued'&&data.chat.queue_paused?' · 자동 전송 정지':'');
  }
  for(const button of root.querySelectorAll('[data-queue-action]')) {
   button.disabled=sending||!!accepted||!!data?.chat.registering_turn_id||(!!data?.chat.pending_choice&&button.dataset.queueAction!=='cancel');
   button.onclick=()=>queueAction(button.dataset.queueAction,Number(button.dataset.turn));
  }
 }
 function renderQueue() {
  const root=document.querySelector('.design-layout');if(!root)return;
  changeReading(()=>{const focusFold=focusFoldKey();put(root.querySelector('.design-messages'),thread(data,engineState,settings?.assistant).messages);applyFolds(root,focusFold);mountProgress(root,engineState,progressValid);paintQueue(root);mountChoice(root);mountStream(root);});
 }
 async function editQueue(t) {
  const e=editor,change=e.change,oldFiles=files;
  if(e.composing||e.retry?.uncertain||e.editing||e.input.value||files.length){fileError='작성 중인 메시지와 첨부를 먼저 보내거나 비운 뒤 수정하세요';paintFiles();return;}
  sending=true;paintSend();paintQueue(document);
  try {
   await adding;
   const loaded=[];
   for(const a of t.attachments||[]) {
    const bytes=new Uint8Array(await get('/api/design/attachment/'+a.id,'arrayBuffer'));let binary='';for(const b of bytes)binary+=String.fromCharCode(b);
    const preview=a.mime.startsWith('image/')?await imagePreview(bytes,a.mime,a.name):null;
    loaded.push({name:a.name,mime:a.mime,bytes,data:btoa(binary),preview});
   }
   if(!currentEditor(e)||data?.chat.pending_choice||e.change!==change||e.composing||files!==oldFiles||files.length||e.input.value)return;
   e.retry=null;e.editing={id:t.id,edit_version:t.edit_version};e.input.value=t.text;e.change++;
   files=loaded;
   fileError='';paintFiles();paintModels();e.input.focus();
  }catch(error){if(!error.cancelled && currentEditor(e)){fileError=error.message;paintFiles();}}
  finally{if(currentEditor(e)){sending=false;paintSend();paintQueue(document);}}
 }
 async function queueAction(action,id) {
  const e=editor,t=data?.turns.find(t=>t.id===id);
  if(!currentEditor(e)||!t||sending||accepted||(data.chat.pending_choice&&action!=='cancel'))return;
  if(action==='edit'){await editQueue(t);return;}
  const chat=chatID;
  sending=true;paintSend();paintQueue(document);
  try {
   const result=await post('/design/queue/'+action,{chat,turn:t.id,edit_version:t.edit_version});
   if(!currentEditor(e)||chatID!==chat)return;
   if(result.status===200&&result.input){data.turns=data.turns.map(t=>t.id===result.turn?result.input:t);renderQueue();}
   else {fileError=result.error;paintFiles();}
   await reload();
  }catch(error){if(currentEditor(e))fail(error);}
  finally{if(currentEditor(e)){sending=false;paintSend();paintQueue(document);}}
 }
 function mountChoice(root) {
  const source=data?.chat.pending_choice,chat=chatID;
  if(!source){endTyping();choiceState=null;return;}
  if(choiceState?.source!==source||choiceState.chat!==chat) {
   const questions=(data?.turns||[]).find(t=>t.id===source)?.decision?.questions||[];
   choiceState={chat,source,questions,answers:questions.map(()=>null),open:0,typing:false,stash:'',retry:null,busy:false,error:''};
  }
  const node=root.querySelector(`[data-choice="${source}"]`);if(!node)return;
  paintChoice(choiceState,node);
 }
// The open question is the first unanswered one until the person opens another.
 const nextOpen=(state,from)=>state.answers.findIndex((answer,i)=>i>=from&&!answer);
 function paintChoice(state,node) {
  const open=state.open;
  for(const card of node.querySelectorAll('section[data-choice-question]')) {
   const i=Number(card.dataset.choiceQuestion),answer=state.answers[i],shown=i===open;
   const fieldset=card.querySelector('[data-choice-fieldset]'),fold=card.querySelector('[data-choice-fold]');
   if(shown&&!fieldset.children.length)fieldset.innerHTML=`<legend>답을 선택하거나 직접 입력하세요</legend>${choiceRadios(state.source,state.questions[i],i)}`;
   fieldset.hidden=!shown;
   fold.hidden=!answer||shown;
   card.classList.toggle('design-choice-folded',!!answer&&!shown);
   if(!fold.hidden)fold.textContent=`✓ ${state.questions[i].title}: ${answer.option_id?choiceLabel(state,i,answer.option_id):answer.text}`;
   fold.onclick=()=>{
    if(state.busy||state.retry)return;
    endTyping();state.open=i;paintChoice(state,node);
   };
   for(const radio of fieldset.querySelectorAll('[data-choice-option]')) {
    radio.checked=(!!answer&&(answer.option_id?answer.option_id===radio.dataset.choiceOption:radio.dataset.choiceOption===''))||(state.typing&&shown&&radio.dataset.choiceOption==='');
    radio.disabled=state.busy||!!state.retry;
    radio.onchange=()=>{
     if(state.busy||state.retry)return;
     if(radio.dataset.choiceOption){
      endTyping();
      state.answers[i]={option_id:radio.dataset.choiceOption};
      // Every answered question folds, the last one too; -1 shows none open.
      state.open=nextOpen(state,0);
      paintChoice(state,node);
      return;
     }
     startTyping(state,i);paintChoice(state,node);
     // paintSend unlocks the composer, so focus only after that pass.
     $('design-text')?.focus();
    };
   }
  }
  const error=node.querySelector?.('[data-choice-error]');
  if(error)error.textContent=state.error;
  // Folding the last answer closes every question, so the card itself names
  // the send: picking an option never posts on its own.
  const send=node.querySelector?.('[data-choice-send]');
  if(send){send.disabled=!choiceDone(state)||state.typing||state.busy;send.textContent=state.busy?'답 확인 중…':state.retry?'같은 답 재확인':'선택 보내기';send.onclick=()=>answerChoice(state);}
  paintSend();
 }
 const choiceLabel=(state,i,id)=>state.questions[i].options.find(o=>o.id===id)?.label||'';
 // Direct input moves to the chat composer: its own draft is stashed, not saved.
 function startTyping(state,i) {
  if(!state.typing)state.stash=$('design-text')?.value||'';
  state.typing=true;state.open=i;
  const input=$('design-text');
  if(input){input.value='';resizeText();}
 }
 function endTyping() {
  const state=choiceState;
  if(!state?.typing)return;
  const stash=state.stash;
  state.typing=false;state.stash='';
  // Another chat's composer must not receive this card's stashed draft.
  const input=chatID===state.chat&&currentEditor(editor)?$('design-text'):null;
  if(input){input.value=stash;resizeText();}
 }
 function setChoiceAnswer(state,text) {
  state.answers[state.open]={text};
  endTyping();
  state.open=nextOpen(state,0);
  paintChoice(state,document.querySelector(`[data-choice="${state.source}"]`)||document);
 }
 async function answerChoice(state) {
  if(state!==choiceState||state.busy)return;
  if(state.answers.some(answer=>!answer))return;
  if(!state.retry) {
   const model=modelDirty?$('design-model').designModel:null;
   state.retry={chat:state.chat,source_turn_id:state.source,request_id:crypto.randomUUID(),accepts_choices:true,answers:state.answers.map(answer=>answer.option_id?{option_id:answer.option_id}:{text:answer.text}),...(model?{model:{...model}}:{})};
  }
  state.busy=true;state.error='';mountChoice(document);
  try {
   const result=await post('/design/choice/answer',state.retry);
   if(result.status!==200){state.error=result.error;if(result.status<500)state.retry=null;}
   if(choiceState===state)await reload();
  }catch(error){if(error.cancelled)return;state.error='답 전송 결과 미확인 · 같은 답을 재확인하세요';fail(error);}
  finally{state.busy=false;if(choiceState===state)mountChoice(document);}
 }
 const pendingTurn=()=>{
  const turns=(data?.turns||[]).filter(t=>!t.answer&&!t.error),run=data?.chat.current_run;
  if(run)return turns.find(t=>t.run_id===run);
  const running=turns.find(t=>t.delivery==='running');if(running)return running;
  // Without an executing run, retain Stop-before-start for a ready input.
  return turns.find(t=>t.delivery==='ready'||!t.delivery);
 };
 const hasDraft=()=>!!$('design-text')?.value.trim()||!!files.length;
 const stopWaiting=()=>stopping||data?.chat.stopping||!!(stopTarget&&stopTarget.chat===data?.chat.id);
 const choiceDone=(state)=>!!state&&state.answers.length>0&&state.answers.every(answer=>!!answer);
 function paintSend() {
  const button=$('design-send');if(!button)return;
  if(editor?.retry&&!editor.retry.uncertain&&!editor.editing&&!editor.input.value&&!files.length)editor.retry=null;
  const stop=$('design-stop');if(stop){stop.hidden=!pendingTurn()&&!stopWaiting();stop.disabled=sending||stopWaiting();stop.textContent=stopWaiting()?'생성 정리 중':'중지';}
  const timing=$('design-timing');if(timing)timing.hidden=!pendingTurn();
  for(const mode of ['queue','steer']){const node=$('design-'+mode+'-mode');if(node){node.setAttribute('aria-pressed',String((editor?.mode||'queue')===mode));node.disabled=!!data?.chat.pending_choice;}}
  const note=$('design-delivery-note');if(note)note.textContent=editor?.editing?'대기 메시지 수정 중 · 닫아도 작성값은 남습니다':editor?.retry?'전송 재시도 · 같은 요청으로 결과를 확인합니다':data?.chat.queue_paused?'대기열 자동 전송 정지 · 보내기/지금 보내기로 재개':!!pendingTurn()&&editor?.mode==='steer'?'현재 단계가 끝나면 반영 (호출을 강제 중단하지 않음)':'';
  if($('design-edit-cancel'))$('design-edit-cancel').hidden=!editor?.editing;
  button.hidden=!hasDraft()&&!editor?.retry?.uncertain;
  button.disabled=sending||!!accepted||stopWaiting()||!!data?.chat.pending_choice;
  button.setAttribute('aria-label','보내기 (Ctrl+Enter)');
  const input=$('design-text');
  if(input)input.placeholder='';
  const locked=!!data?.chat.pending_choice;
  for(const id of ['design-text','design-attach','design-file-input'])if($(id))$(id).disabled=locked;
  for(const node of $('design-files')?.querySelectorAll('[data-remove-file]')||[])node.disabled=locked;
  if(locked&&note)note.textContent='결정 카드에 먼저 답하세요 · 작성 중인 메시지와 첨부는 유지됩니다';
  if(locked&&choiceState) {
   const state=choiceState,done=choiceDone(state);
   if(input){input.disabled=!state.typing;input.placeholder=state.typing?`${state.questions[state.open]?.title||''}에 답 입력`:'';}
   button.hidden=!state.typing&&!done;
   button.disabled=state.busy||stopWaiting()||sending;
   button.setAttribute('aria-label',state.typing?'이 답 적기':state.busy?'답 확인 중…':state.retry?'같은 답 재확인':'선택 보내기');
   if(note)note.textContent=state.error||(state.typing?'':done?'모두 답했습니다 · 선택 보내기':'결정 카드에 먼저 답하세요 · 작성 중인 메시지와 첨부는 유지됩니다');
  }
  if(note){if(!note.textContent&&pendingTurn())note.textContent='응답 중';note.parentElement.hidden=!note.textContent&&!!stop?.hidden;}
 }
 async function stop() {
  const turn=pendingTurn(),chat=data?.chat.id;
  if(!turn||!chat||sending||stopWaiting())return;
  const target={chat,turn:turn.id};
  stopping=true;paintSend();
  try {
   const result=await post('/design/stop',target);
   if(result.status===200)stopTarget=target;
   else if(data?.chat.id===chat){fileError=result.error;paintFiles();}
   if(result.status===200&&stream?.chat===chat&&stream.turn===turn.id){stream.done=true;stream.source?.close();stream.items.clear();stream.node.querySelector('.design-stream-items').replaceChildren();streamStatus(stream,'생성 정지 · 저장 상태 확인 중');}
   if(data?.chat.id===chat&&currentChat())await reload();
  }catch(error){fail(error);}
  finally{stopping=false;paintSend();}
 }
 async function send() {
  if(editor?.composing)return;
  if(sending || stopWaiting())return;
  if(accepted)return;
  // A pending card owns send: direct input folds into its question, and a
  // fully answered card posts once. Neither path queues or edits a message.
  if(choiceState) {
   if(!data?.chat.pending_choice||choiceState.busy)return;
   if(choiceState.typing) {
    const text=$('design-text')?.value||'';
    if(!text.trim())return;
    setChoiceAnswer(choiceState,text);paintSend();return;
   }
   if(choiceDone(choiceState))answerChoice(choiceState);
   return;
  }
  const input=$('design-text'),e=editor,change=e?.change,text=input?.value||'',chat=chatID||0;
  if(!currentEditor(e))return;
  const active=()=>currentEditor(e)&&chatID===chat;
  if(!e.retry?.uncertain&&new TextEncoder().encode(text).length>32768){fileError='메시지는 32 KiB 이하의 text여야 합니다';paintFiles();return;}
  const choice=$('design-model').value,chosenEffort=$('design-effort').value;
  const mode=data?.chat.queue_paused?'steer':(editor?.mode||'queue');
  const payload={chat,text,mode:pendingTurn()?mode:'send',accepts_choices:true};
  if(choice&&modelDirty){const colon=choice.indexOf(':');payload.model={...$('design-model').designModel,provider:choice.slice(0,colon),model:choice.slice(colon+1),effort:chosenEffort};}
  sending=true;paintSend();
  try {
   await adding;
   if(!active())return;
   if(!e.retry?.uncertain&&!text.trim()&&!files.length){fileError='메시지나 첨부를 추가하세요';paintFiles();return;}
   payload.attachments=files.map(({name,mime,data})=>({name,mime,data}));
   const intent=JSON.stringify(payload),edit=e.editing;
   if(!e.retry||(!e.retry.uncertain&&e.retry.intent!==intent))e.retry={intent,payload:{...payload,request_id:crypto.randomUUID()},change,files:[...files],edit};
   const request=e.retry;
   request.uncertain=true;
   const result=request.edit?await post('/design/queue/edit',{...request.payload,mode:undefined,request_id:undefined,turn:request.edit.id,edit_version:request.edit.edit_version}):await post('/design/send',request.payload);
   request.uncertain=result.status>=500;
   if(result.status===200)await acceptedCompose(chat,result,request,active);
   if(!active())return;
   if(result.status!==200){fileError=result.error;paintFiles();return;}
   accepted={chat:result.chat,turn:result.turn};
   if(result.input){data=data||{chat:{id:result.chat},turns:[]};data.turns=data.turns.some(t=>t.id===result.turn)?data.turns.map(t=>t.id===result.turn?result.input:t):data.turns.concat(result.input);renderQueue();}
   e.retry=null;e.editing=null;
   files=files.filter(f=>!request.files.includes(f));fileError='';paintFiles();
   if(e.change===request.change&&!e.composing){input.value='';resizeText();}
   if(request.edit)saveCompose();
   paintSend();
   if(chat)await reload().catch(error=>{if(!error.cancelled)throw error;});
   else await navigate('/design/'+result.chat,{chat:result.chat,current:active,adopt:()=>{chatID=result.chat;}});
  } catch(error){if(currentEditor(e)){fileError=accepted?'메시지는 수용됨 · 저장 상태를 다시 불러오세요':'전송 결과 미확인 · 같은 요청을 재전송하세요';paintFiles();fail(error);}}
  finally{if(currentEditor(e)){sending=false;paintSend();paintQueue(document);}}
 }
 return {draw,log,refreshLogs};
}
