import * as V from '/static/views.js';
const $=id=>document.getElementById(id);
const goalLink=id=>`<a href="/projects" data-design-goal="${V.esc(id)}">Goal ${V.esc(id)} 확인 →</a>`;
const count=n=>n>=1000?(n/1000).toFixed(1)+'k':String(n||0);
const tokens=t=>`입력 ${count((t?.uncached||0)+(t?.cached||0))} (캐시 ${count(t?.cached)}) · 출력 ${count(t?.output)}`;
const chatTitle=c=>c?.draft_id?`${c.draft_id} (${c.draft_title})`:c?.title||'새 대화';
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
const icon=path=>`<svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true"><path d="${path}"/></svg>`;
const panelIcon=icon('M14 3v18 M3 3h18v18H3z');
const accept='image/png,image/jpeg,text/*,.md,.go,.js,.ts,.json,.yaml,.yml,.toml,.sql,.css,.html,.txt,.log';
const efforts={codex:['low','medium','high','xhigh'],claude:['low','medium','high'],xai:['low','high']};
const size=n=>n>=1048576?(n/1048576).toFixed(1)+' MiB':(n/1024).toFixed(1)+' KiB';
function attachments(items) {
 return (items||[]).map(a=>`<a class="design-file" href="/api/design/attachment/${a.id}" target="_blank" rel="noopener">${a.mime.startsWith('image/')?`<img src="/api/design/attachment/${a.id}" alt="${V.esc(a.name)}" height="96">`:''}<span>${V.esc(a.name)} · ${size(a.size)}</span></a>`).join('');
}
function composer() {
 return `<div class="design-compose"><div id="design-files" class="design-files"></div><div class="design-compose-entry"><textarea id="design-text" rows="1" aria-label="메시지 (32 KiB)"></textarea><button id="design-send" aria-label="보내기 (Ctrl+Enter)" title="보내기 (Ctrl+Enter)">${icon('M12 19V5 M5 12l7-7 7 7')}</button></div><div class="design-compose-tools"><button id="design-attach" class="icon-btn" title="파일 첨부" aria-label="파일 첨부">${icon('M21 11l-9 9a5 5 0 0 1-7-7L15 3a3 3 0 0 1 4 4L9 17a1 1 0 0 1-2-2l9-9')}</button><input id="design-file-input" type="file" multiple accept="${accept}" hidden><div class="design-model-tools"><select id="design-model" aria-label="모델"></select><select id="design-effort" aria-label="추론 강도"></select></div></div></div>`;
}
function chatBadge(c) {
 const tone=c.goal_id?'done':c.pending?'running':c.error?'blocked':'pending';
 const label=c.goal_id?`등록됨 G-${c.goal_seq}`:c.pending?'답하는 중':c.error?'오류':'대화 중';
 return `<span class="badge ${tone}">${V.esc(label)}</span>`;
}
function chatList(chats,id) {
 return `<button id="design-new">새 대화</button>`+(chats.length?chats.map(c=>`<a class="design-chat ${c.id===id?'active':''}" href="/design/${c.id}"><strong>${V.esc(chatTitle(c))}</strong><small>${V.relative(c.updated_at)}</small>${chatBadge(c)}</a>`).join(''):V.empty('아직 대화가 없습니다. 새 대화로 설계를 시작하세요.'));
}
function thread(data,engine,warning) {
 const c=data?.chat;
 const heading=V.esc(chatTitle(c))+(c?.goal_id?` · G-${c.goal_seq} 등록됨 · ${goalLink(c.goal_id)}`:'');
 let day='';
 const time=at=>{
  const local=localTime(at);if(!local)return {divider:'',clock:''};
  const divider=day===local.day?'':`<div class="design-date">${local.day}</div>`;day=local.day;
  return {divider,clock:`<time datetime="${V.esc(at)}" title="${V.esc(V.stamp(at))}">${local.clock}</time>`};
 };
 const turns=(data?.turns||[]).map(t=>{
  const user=time(t.created_at),answer=time(t.answered_at);
  return `<article>${user.divider}<div class="design-user" data-message="${t.id}:user"><p class="design-message">${V.esc(t.text)}</p><div class="design-files">${attachments(t.attachments)}</div>${user.clock}</div>${answer.divider}<div class="design-answer" data-message="${t.id}:answer">${t.run_id||(!t.answer&&!t.error)?`<div data-progress="${t.id}"></div>`:''}${t.error?`<p class="error-text">${V.esc(t.error)}</p>`:t.answer?V.md(t.answer):''}${answer.clock}${t.answer||t.answered_model?`<small>${V.esc(t.answered_model)} · ${tokens(t)} · 마지막 완료 요청 컨텍스트 ${contextValue(t.answered_model,t.context_used,t.context_window)}</small>`:''}</div></article>`;
 }).join('');
 return `<div class="design-heading"><h2>${heading}</h2><small>${tokens(c)}<span id="design-context"></span></small></div><p class="warning">${V.esc(warning?'경고: '+warning:'')}</p><div id="design-thread"><div class="design-messages">${turns}</div></div><div class="design-input">${c?.goal_id?`<p>등록된 대화입니다. 수정은 Goal 화면이나 goal update로 합니다. ${goalLink(c.goal_id)}</p>`:composer()}<p id="design-error" class="error-text" role="alert"></p></div>`;
}
function draftPanel(data,tab) {
 const c=data?.chat,d=data?.draft;
 const reason=!d?'초안이 없습니다':c.pending?'설계자가 답하는 중입니다':c.goal_id?'이미 등록된 대화입니다':'';
 let body='설계자가 초안을 저장하면 여기에 보입니다.';
 if(d) {
  if(tab==='design')body=V.md(d.design||'');
  if(tab==='tasks')body='<div class="md-table"><table><thead><tr><th>id</th><th>제목</th><th>deps</th><th>touches</th></tr></thead><tbody>'+d.tasks.map(t=>`<tr><td>${V.esc(t.id)}</td><td>${V.esc(t.title)}</td><td>${V.esc((t.deps||[]).join(', '))}</td><td>${V.esc((t.touches||[]).join(', '))}</td></tr>`).join('')+'</tbody></table></div>';
  if(tab==='json')body=`<button id="design-copy">복사</button><pre>${V.esc(JSON.stringify(d,null,2))}</pre>`;
 }
 return `<div class="design-draft-heading"><h2>초안 r${c?.revision||0}</h2><nav class="panel-tabs" aria-label="초안 보기">${[['design','설계'],['tasks','Task'],['json','JSON']].map(([k,v])=>`<button data-draft-tab="${k}" aria-pressed="${tab===k}" class="${tab===k?'active':''}">${v}</button>`).join('')}<button id="design-register" title="${reason}" ${reason?'disabled':''}>Goal로 등록</button></nav></div><div class="design-draft-body">${body}</div>`;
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

// One console owns the current draft, outstanding actions and confirmation dialog.
export function create(get,post,navigate,fail,reload,drawLogRun) {
 let data=null,tab='design',warning='',warningChat=0,sending=false,stopping=false,stopTarget=null,registering=false,dialog=null;
 let settings=null,models=null,modelsRequested=false,modelRound=0,chatID=null,selected='',effort='high',files=[],adding=Promise.resolve(),fileError='',draftState=null;
 try {const value=localStorage.getItem('theora.design.draft');if(value==='open'||value==='closed')draftState=value;}catch{}
 const progress=new Map();
 let progressTimer=null,logTimer=null,progressValid=()=>false,engineState='stopped';
 const draftOpen=()=>draftState?draftState==='open':!!data?.draft;
 let reading=null,readingThread=null,readingClose=()=>{},readingApplied=0,readingHeight=0,readingView=0;
 function applyReading() {
  if(!readingThread?.isConnected)return;
  restoreReading(readingThread,reading);
  const next=captureReading(readingThread);next.bottom=reading.bottom;reading=next;
  readingApplied=readingThread.scrollTop;readingHeight=readingThread.scrollHeight;readingView=readingThread.clientHeight;
 }
 function changeReading(action) {action();applyReading();}
 function watchReading(root,position) {
  readingThread=$('design-thread');reading=position;applyReading();
  const thread=readingThread;
  const adjust=()=>applyReading();
  const scroll=()=>{
   if(readingHeight!==thread.scrollHeight||readingView!==thread.clientHeight){adjust();return;}
   if(Math.abs(thread.scrollTop-readingApplied)<1)return;
   reading=captureReading(thread);readingApplied=thread.scrollTop;
  };
  const sizes=new ResizeObserver(adjust);
  for(const node of [thread,root.querySelector('.design-messages'),root.querySelector('.design-input')])sizes.observe(node);
  const leaving=new MutationObserver(()=>{if(!thread.isConnected)readingClose();});
  leaving.observe(root,{childList:true});
  thread.addEventListener('scroll',scroll);thread.addEventListener('load',adjust,true);
  readingClose=()=>{sizes.disconnect();leaving.disconnect();thread.removeEventListener('scroll',scroll);thread.removeEventListener('load',adjust,true);readingThread=null;reading=null;};
 }
 function paintContext() {
  const node=$('design-context');if(!node)return;
  const c=data?.chat,first=settings?.roles.designer?.[0];
  const colon=selected.indexOf(':');
  const choice=selected?selected.slice(0,colon)+'/'+selected.slice(colon+1):first?first.provider+'/'+first.model:'';
  const observed=contextValue(c?.context_model,c?.context_used,c?.context_window);
  const label=c?.context_model?`마지막 완료 요청 · 턴 ${c.context_turn} · ${c.context_model} 컨텍스트 ${observed}`:'측정값 없음';
  node.textContent=' · '+(c?.context_model&&choice!==c.context_model?'선택 모델 컨텍스트: 다음 요청에서 확인 · '+label:label);
  node.title=node.textContent;
 }
 function toggleDraft(open) {changeReading(()=>{
  draftState=open?'open':'closed';
  try {localStorage.setItem('theora.design.draft',draftState);}catch{}
  const layout=document.querySelector('.design-layout');
  layout?.classList.toggle('draft-closed',!open);
  layout?.querySelector('.design-draft')?.toggleAttribute('hidden',!open);
  const button=$('design-draft-toggle');
  button?.setAttribute('aria-expanded',String(open));
  if(button){button.title=open?'초안 닫기':'초안 열기';button.setAttribute('aria-label',button.title);}
 });}
 async function draw(root,id,engine,valid) {
  const entering=!root.querySelector('.design-layout');
  const [list,detail,config]=await Promise.all([get('/api/design'),id?get('/api/design/'+id):null,entering||!settings?get('/api/settings'):null]);
  if(!valid())return;
  if(config)settings=config;
  if(entering){models=null;modelsRequested=false;modelRound++;}
  const sameChat=chatID===id&&!entering;
  data=detail;
  if(chatID!==id) {
   chatID=id;files=[];fileError='';progress.clear();
   const last=data?.turns?.at(-1)?.model;
   selected=last?last.provider+':'+last.model:'';effort=last?.effort||'high';
  }
  // Capture after the reads, so text typed during a request is retained too.
  const text=sameChat?$('design-text')?.value||'':'',focus=document.activeElement?.id;
  const position=sameChat?captureReading($('design-thread')):{bottom:true,top:0};
  if(sameChat&&reading)position.bottom=reading.bottom;
  readingClose();
  const logTops=[...progress.values()].flatMap(p=>[...p.node.querySelectorAll('.design-progress-log,.event-detail')].map(node=>({node,top:node.scrollTop})));
  const listTop=root.querySelector('.design-list')?.scrollTop||0,draftTop=root.querySelector('.design-draft-body')?.scrollTop||0;
  root.innerHTML=`<div class="design-layout ${draftOpen()?'':'draft-closed'}"><button id="design-draft-toggle" class="icon-btn" aria-expanded="${draftOpen()}" aria-label="${draftOpen()?'초안 닫기':'초안 열기'}" title="${draftOpen()?'초안 닫기':'초안 열기'}">${panelIcon}</button><aside class="design-list">${chatList(list.chats,id)}</aside><section class="design-conversation">${thread(data,engine,warningChat===id?warning:'')}</section><section class="design-draft" ${draftOpen()?'':'hidden'}>${draftPanel(data,tab)}</section></div>`;
  root.querySelector('.design-list').scrollTop=listTop;root.querySelector('.design-draft-body').scrollTop=draftTop;
  if($('design-text'))$('design-text').value=text;
  if(focus==='design-text')$('design-text')?.focus({preventScroll:true});
  $('design-new').onclick=()=>navigate('/design');
  if(stopTarget&&stopTarget.chat===data?.chat.id&&!data.turns.some(t=>t.id===stopTarget.turn&&!t.answer&&!t.error))stopTarget=null;
  paintSend();
  if($('design-send'))$('design-send').onclick=()=>pendingTurn()?stop():send();
  if($('design-text')) {
   $('design-text').onkeydown=event=>{if(event.ctrlKey && event.key==='Enter'){event.preventDefault();send();}};
   $('design-text').oninput=resizeText;
   $('design-text').onpaste=event=>{const images=[...event.clipboardData.items].filter(i=>i.kind==='file'&&i.type.startsWith('image/')).map(i=>i.getAsFile()).filter(Boolean);if(images.length){event.preventDefault();queueFiles(images);}};
   $('design-attach').onclick=()=>$('design-file-input').click();
   $('design-file-input').onchange=event=>{queueFiles([...event.target.files]);event.target.value='';};
   $('design-model').onchange=()=>{selected=$('design-model').value;effort='high';paintEffort();paintContext();};
   $('design-effort').onchange=()=>{effort=$('design-effort').value;};
   paintModels();paintFiles();resizeText();loadModels();
  }
  mountProgress(root,engine,valid);
  for(const {node,top} of logTops)node.scrollTop=top;
  paintContext();watchReading(root,position);
  $('design-draft-toggle').onclick=()=>toggleDraft(!draftOpen());
  $('design-register').onclick=confirm;
  for(const button of root.querySelectorAll('[data-draft-tab]'))button.onclick=()=>{tab=button.dataset.draftTab;reload();};
  if($('design-copy'))$('design-copy').onclick=()=>navigator.clipboard.writeText(JSON.stringify(data.draft,null,2)).catch(fail);
 }
 function mountProgress(root,engine,valid) {
  progressValid=valid;engineState=engine;
  for(const t of data?.turns||[]) {
   const slot=root.querySelector(`[data-progress="${t.id}"]`);if(!slot){progress.delete(t.id);continue;}
   let p=progress.get(t.id);
   if(!p||p.runID!==t.run_id) {
    const node=document.createElement('div');node.className='design-progress';
    node.innerHTML=t.run_id?'<button class="design-progress-head" aria-expanded="false"><span class="design-progress-arrow">▸</span> <span class="design-typing"><i></i><i></i><i></i></span> <span class="design-progress-text"></span></button><div class="design-progress-log" hidden><p class="error-text" hidden></p><section><div class="run-heading"></div></section></div>':'<p class="muted"><span class="design-typing"><i></i><i></i><i></i></span> <span class="design-progress-text"></span></p>';
    p={node,runID:t.run_id,after:0,open:false,busy:false,loaded:false,final:false,calls:new Map(),activity:'시작하는 중'};
    progress.set(t.id,p);
    if(t.run_id)node.querySelector('button').onclick=()=>changeReading(()=>{
     p.open=!p.open;node.querySelector('button').setAttribute('aria-expanded',String(p.open));
     node.querySelector('.design-progress-arrow').textContent=p.open?'▾':'▸';
     node.querySelector('.design-progress-log').hidden=!p.open;
     if(p.open&&!p.loaded)loadProgress(t.id,p);
     progressClocks();
    });
   }
   const pending=!t.answer&&!t.error;
   if(p.pending&&!pending)p.final=true;
   p.pending=pending;p.turn=t;slot.replaceWith(p.node);paintProgress(p);
   if(pending||p.final)loadProgress(t.id,p);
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
  if(p.pending)text=stopped?'엔진이 꺼져 있습니다. 엔진을 켜면 설계자가 답합니다.':`${p.runID?p.activity:'설계자 차례를 기다리는 중'} · ${elapsed(t.created_at)}`;
  p.node.querySelector('.design-progress-text').textContent=text;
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
 function toolActivity(e) {
  const labels={read_file:'파일을 읽는 중',list_dir:'폴더를 보는 중',search:'검색하는 중',save_draft:'초안을 저장하는 중',reply:'답을 정리하는 중'};
  const path=['read_file','list_dir','search'].includes(e.label)?' · '+Array.from(e.text||'').slice(0,60).join(''):'';
  return (labels[e.label]||e.label+' 실행 중')+path;
 }
 async function loadProgress(id,p) {
  if(!p.runID||p.busy||!progressValid())return;
  p.busy=true;const pending=p.pending;
  try {
   const runs=await get('/api/log/theora-designer/designer?run='+p.runID+'&after='+p.after);
   if(!progressValid()||progress.get(id)!==p)return;
   changeReading(()=>{
   const log=p.node.querySelector('.design-progress-log');
   for(const run of runs) {
    progressActivity(p,run.events);
    p.after=Math.max(p.after,drawLogRun(log.querySelector('section'),run,'theora-designer/designer'));
   }
   log.querySelector('.error-text').hidden=true;p.loaded=true;
   if(!pending)p.final=false;
   paintProgress(p);
   });
  }catch(error){
   if(progressValid()&&progress.get(id)===p)changeReading(()=>{const line=p.node.querySelector('.error-text');line.textContent='로그를 불러오지 못했습니다: '+error.message;line.hidden=false;});
  }finally{p.busy=false;progressClocks();}
 }
 function progressClocks() {
  const active=progressValid(),pending=active&&[...progress.values()].some(p=>p.pending);
  const needsLog=p=>p.runID&&(p.pending||p.final||(p.open&&!p.loaded));
  const logs=active&&[...progress.values()].some(needsLog);
  if(!pending){clearInterval(progressTimer);progressTimer=null;}
  if(!logs){clearInterval(logTimer);logTimer=null;}
  if(pending&&!progressTimer)progressTimer=setInterval(()=>{
   if(!progressValid()){progressClocks();return;}
   for(const p of progress.values())if(p.pending)paintProgress(p);
  },1000);
  if(logs&&!logTimer)logTimer=setInterval(()=>{
   if(!progressValid()){progressClocks();return;}
   for(const [id,p] of progress)if(needsLog(p))loadProgress(id,p);
  },2000);
 }
 function resizeText() {changeReading(()=>{
  const input=$('design-text');if(!input)return;
  input.style.height='auto';input.style.height=Math.min(input.scrollHeight,220)+'px';
 });}
 function paintModels() {
  const select=$('design-model');if(!select)return;
  const configured=new Set(Object.values(settings.roles).flat().map(r=>r.provider+':'+r.model));
  const shown=settings.models_shown||[],items=models||settings.models;
  const first=settings.roles.designer?.[0];
  let options=`<option value="">기본 (${V.esc(first?.model||'')})</option>`;
  for(const provider of ['codex','claude','xai']) {
   const names=new Set((items[provider]||[]).map(m=>m.id));
   for(const r of Object.values(settings.roles).flat())if(r.provider===provider)names.add(r.model);
   if(selected.startsWith(provider+':'))names.add(selected.slice(provider.length+1));
   for(const model of [...names].sort()) {
    const key=provider+':'+model;
    if(shown.length&&!shown.includes(key)&&!configured.has(key)&&key!==selected)continue;
    options+=`<option value="${V.esc(key)}">${V.esc(provider+' / '+model)}</option>`;
   }
  }
  select.innerHTML=options;select.value=selected;paintEffort();paintContext();
 }
 function paintEffort() {
  const select=$('design-effort');if(!select)return;
  const levels=efforts[selected.split(':')[0]]||['low','medium','high'];
  if(!levels.includes(effort))effort='high';
  select.innerHTML=levels.map(e=>`<option ${e===effort?'selected':''}>${e}</option>`).join('');
  select.disabled=!selected;
 }
 async function loadModels() {
  if(modelsRequested)return;modelsRequested=true;
  const round=modelRound;
  try {const fresh=await get('/api/settings/models');if(round!==modelRound)return;models=fresh;paintModels();}catch(error){if(round===modelRound)fail(error);}
 }
 function paintFiles() {changeReading(()=>{
  if(!$('design-files'))return;
  $('design-files').innerHTML=files.map((a,i)=>`<span class="design-file"><span>${V.esc(a.name)} · ${size(a.bytes.length)}</span><button data-remove-file="${i}" class="icon-btn" aria-label="${V.esc(a.name)} 제거">×</button></span>`).join('');
  for(const button of $('design-files').querySelectorAll('[data-remove-file]'))button.onclick=()=>{if(sending)return;files.splice(Number(button.dataset.removeFile),1);paintFiles();};
  $('design-error').textContent=fileError;
 });}
 function queueFiles(incoming) {
  if(sending||data?.chat.goal_id)return;
  const chat=chatID;
  adding=adding.then(async()=>{
   if(chat!==chatID)return;
   fileError='';
   for(const file of incoming) {
    if(chat!==chatID)return;
    try {
     if(files.length>=5)throw Error('첨부는 한 턴에 5개까지입니다');
     const a=await readFile(file);
     if(chat!==chatID)return;
     const next=[...files,a],total=next.reduce((n,f)=>n+f.bytes.length,0),text=next.filter(f=>f.mime==='text/plain').reduce((n,f)=>n+f.bytes.length,0);
     if(total>10*1048576||text>256*1024)throw Error('첨부 합계는 10 MiB, text 합계는 256 KiB까지입니다');
     files.push(a);
    }catch(error){if(chat!==chatID)return;fileError=error.message;}
    paintFiles();
   }
  });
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
  return {name:file.name,mime,bytes,data:btoa(binary)};
 }
 const pendingTurn=()=>data?.turns?.find(t=>!t.answer&&!t.error);
 const stopWaiting=()=>stopping||data?.chat.stopping||!!(stopTarget&&stopTarget.chat===data?.chat.id);
 function paintSend() {
  const button=$('design-send');if(!button)return;
  const busy=!!pendingTurn()||stopWaiting();
  button.disabled=sending||stopWaiting();
  button.title=stopWaiting()?'생성 정리 중':busy?'생성 정지':'보내기 (Ctrl+Enter)';
  button.setAttribute('aria-label',button.title);
  button.innerHTML=icon(busy?'M6 6h12v12H6z':'M12 19V5 M5 12l7-7 7 7');
 }
 async function stop() {
  const turn=pendingTurn(),chat=data?.chat.id;
  if(!turn||!chat||sending||stopWaiting()||data.chat.goal_id)return;
  const target={chat,turn:turn.id};
  stopping=true;paintSend();
  try {
   const result=await post('/design/stop',target);
   if(result.status===200)stopTarget=target;
   else if(data?.chat.id===chat){fileError=result.error;paintFiles();}
   if(data?.chat.id===chat&&location.pathname==='/design/'+chat)await reload();
  }catch(error){fail(error);}
  finally{stopping=false;paintSend();}
 }
 async function send() {
  if(sending || stopWaiting() || data?.chat.pending || data?.chat.goal_id)return;
  const input=$('design-text'),text=input?.value||'',chat=data?.chat.id||0;
  if(!text.trim() || new TextEncoder().encode(text).length>32768){fileError='메시지는 비어 있지 않은 32 KiB 이하의 text여야 합니다';paintFiles();return;}
  const choice=$('design-model').value,chosenEffort=$('design-effort').value;
  const payload={chat,text};
  if(choice){const colon=choice.indexOf(':');payload.model={provider:choice.slice(0,colon),model:choice.slice(colon+1),effort:chosenEffort};}
  sending=true;paintSend();
  try {
   await adding;
   if((data?.chat.id||0)!==chat)return;
   payload.attachments=files.map(({name,mime,data})=>({name,mime,data}));
   const result=await post('/design/send',payload);
   if(result.status!==200){if((data?.chat.id||0)===chat){fileError=result.error;paintFiles();}return;}
   if((data?.chat.id||0)===chat){files=[];fileError='';paintFiles();}
   if(input.isConnected)input.value='';
   if(location.pathname===(chat?'/design/'+chat:'/design') && $('design-text')?.value===text)$('design-text').value='';
   if(location.pathname===(chat?'/design/'+chat:'/design')) {
    resizeText();
    if(chat)await reload();else await navigate('/design/'+result.chat);
   }
  } catch(error){fail(error);}
  finally{sending=false;paintSend();}
 }
 function confirm() {
  if(!data?.draft || data.chat.pending || data.chat.goal_id)return;
  const d=data.draft,chat=data.chat.id,revision=data.chat.revision;
  dialog?.remove();dialog=document.createElement('dialog');dialog.id='design-dialog';
  const cross=d.tasks.flatMap(t=>t.deps||[]).filter(dep=>dep.includes('/')).length;
  dialog.innerHTML=`<h2>Goal ${V.esc(d.id)} (${V.esc(d.title)})를 등록합니다.</h2><p>Task ${d.tasks.length}개${cross?`, 다른 Goal 의존 ${cross}개`:''}. 등록하면 엔진이 다음 tick에 main에 Design ${V.esc(d.id)} commit을 발행하고 Task를 시작합니다.</p><ul>${d.tasks.map(t=>`<li>${V.esc(t.id)} · deps: ${V.esc((t.deps||[]).join(', '))}</li>`).join('')}</ul><p id="design-register-error" class="error-text" role="alert"></p><button id="design-confirm">등록</button><button id="design-cancel">취소</button>`;
  document.body.append(dialog);dialog.showModal();
  $('design-cancel').onclick=()=>dialog.close();
  $('design-confirm').onclick=()=>register(chat,revision,d.id);
 }
 async function register(chat,revision,goal) {
  if(registering)return;
  const shown=dialog,button=$('design-confirm'),error=$('design-register-error');
  registering=true;button.disabled=true;$('design-cancel').disabled=true;
  shown.oncancel=event=>event.preventDefault();
  try {
   const result=await post('/design/register',{chat,revision});
   if(result.status===409 || result.status===400) {
    error.textContent=result.error||'초안이 바뀌었습니다. 다시 확인하세요';
    if(error.textContent.includes('이미 같은 id의 Goal'))error.insertAdjacentHTML('beforeend',goalLink(goal));
    // Goal을 등록하는 중입니다: keep this error inside the confirmation.
    return;
   }
   if(result.status!==200){error.textContent=result.error;return;}
   warning=result.warning||'';warningChat=chat;
   shown.close();await reload();
  } catch(err){error.textContent=err.message;}
  finally{registering=false;button.disabled=false;$('design-cancel').disabled=false;shown.oncancel=null;}
 }
 return {draw};
}
