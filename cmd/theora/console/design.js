import * as V from '/static/views.js';
const $=id=>document.getElementById(id);
const goalLink=id=>`<a href="/projects" data-design-goal="${V.esc(id)}">Goal ${V.esc(id)} 확인 →</a>`;
const tokens=(u,o)=>`비캐시 입력 ${u||0} · 출력 ${o||0} 토큰`;
function chatBadge(c) {
 const tone=c.goal_id?'done':c.pending?'running':c.error?'blocked':'pending';
 const label=c.goal_id?`등록됨 G-${c.goal_seq}`:c.pending?'답하는 중':c.error?'오류':'대화 중';
 return `<span class="badge ${tone}">${V.esc(label)}</span>`;
}
function chatList(chats,id) {
 return `<button id="design-new">새 대화</button>`+(chats.length?chats.map(c=>`<a class="design-chat ${c.id===id?'active':''}" href="/design/${c.id}"><strong>${V.esc(c.draft_id?`${c.draft_id} (${c.draft_title})`:c.title)}</strong><small>${V.relative(c.updated_at)}</small>${chatBadge(c)}</a>`).join(''):V.empty('아직 대화가 없습니다. 새 대화로 설계를 시작하세요.'));
}
function thread(data,engine,warning) {
 const c=data?.chat;
 const heading=c?.goal_id?`G-${c.goal_seq} ${V.esc(c.goal_id)} (${V.esc(c.draft_title)}) 등록됨 · ${goalLink(c.goal_id)}`:V.esc(c?.title||'새 대화');
 const turns=(data?.turns||[]).map(t=>`<article><strong>사용자 · ${V.stamp(t.created_at)}</strong><p class="design-message">${V.esc(t.text)}</p><strong>설계자 · ${V.stamp(t.answered_at)}</strong>${t.error?`<p class="error-text">${V.esc(t.error)}</p>`:t.answer?V.md(t.answer):`<p class="muted">${engine==='stopped'?'엔진이 꺼져 있습니다. 엔진을 켜면 설계자가 답합니다.':'설계자가 답하는 중입니다…'}</p>`}<small>${tokens(t.uncached,t.output)}</small></article>`).join('');
 return `<h2>${heading}</h2><small>${tokens(c?.uncached,c?.output)}</small><p class="warning">${V.esc(warning?'경고: '+warning:'')}</p><div id="design-thread">${turns}</div>${c?.goal_id?`<p>등록된 대화입니다. 수정은 Goal 화면이나 goal update로 합니다. ${goalLink(c.goal_id)}</p>`:'<label>메시지 (32 KiB)<textarea id="design-text" rows="3"></textarea></label><button id="design-send" '+(c?.pending?'disabled':'')+'>보내기 (Ctrl+Enter)</button>'}<p id="design-error" class="error-text" role="alert"></p>`;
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
 return `<div class="row"><h2>초안 r${c?.revision||0}</h2><button id="design-register" title="${reason}" ${reason?'disabled':''}>Goal로 등록</button></div><nav class="tabs">${[['design','설계'],['tasks','Task'],['json','JSON']].map(([k,v])=>`<button data-draft-tab="${k}" class="${tab===k?'active':''}">${v}</button>`).join('')}</nav><div class="design-draft-body">${body}</div>`;
}

// One console owns the current draft, outstanding actions and confirmation dialog.
export function create(get,post,navigate,fail,reload) {
 let data=null,tab='design',warning='',warningChat=0,sending=false,registering=false,dialog=null;
 async function draw(root,id,engine,valid) {
  const [list,detail]=await Promise.all([get('/api/design'),id?get('/api/design/'+id):null]);
  if(!valid())return;
  data=detail;
  // Capture after the reads, so text typed during a request is retained too.
  const text=$('design-text')?.value||'',top=$('design-thread')?.scrollTop||0,focus=document.activeElement?.id;
  root.innerHTML=`<div class="design-layout"><aside class="design-list">${chatList(list.chats,id)}</aside><section class="design-conversation">${thread(data,engine,warningChat===id?warning:'')}</section><section class="design-draft">${draftPanel(data,tab)}</section></div>`;
  if($('design-text'))$('design-text').value=text;
  $('design-thread').scrollTop=top;
  if(focus==='design-text')$('design-text')?.focus({preventScroll:true});
  $('design-new').onclick=()=>navigate('/design');
  if($('design-send')){ $('design-send').disabled=!!data?.chat.pending||sending; $('design-send').onclick=send; }
  if($('design-text'))$('design-text').onkeydown=event=>{if(event.ctrlKey && event.key==='Enter'){event.preventDefault();send();}};
  $('design-register').onclick=confirm;
  for(const button of root.querySelectorAll('[data-draft-tab]'))button.onclick=()=>{tab=button.dataset.draftTab;reload();};
  if($('design-copy'))$('design-copy').onclick=()=>navigator.clipboard.writeText(JSON.stringify(data.draft,null,2)).catch(fail);
 }
 async function send() {
  if(sending || data?.chat.pending || data?.chat.goal_id)return;
  const input=$('design-text'),text=input?.value||'',chat=data?.chat.id||0;
  if(!text.trim() || new TextEncoder().encode(text).length>32768){$('design-error').textContent='메시지는 비어 있지 않은 32 KiB 이하의 text여야 합니다';return;}
  sending=true;$('design-send').disabled=true;
  try {
   const result=await post('/design/send',{chat,text});
   if(result.status!==200){if($('design-error'))$('design-error').textContent=result.error;return;}
   if(input.isConnected)input.value='';
   if(location.pathname===(chat?'/design/'+chat:'/design') && $('design-text')?.value===text)$('design-text').value='';
   if(location.pathname===(chat?'/design/'+chat:'/design')) {
    if(chat)await reload();else await navigate('/design/'+result.chat);
   }
  } catch(error){fail(error);}
  finally{sending=false;if($('design-send'))$('design-send').disabled=!!data?.chat.pending;}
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
