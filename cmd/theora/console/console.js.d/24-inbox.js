Object.assign(state,{inboxHidden:new Set()});
const inboxTitle=n=>{
 const text=String(n.title||''),prefix={run_request:'🔧 ',decision:'🧭 ',engine_stopped:'🛑 '}[n.kind];
 const title=prefix&&text.startsWith(prefix)?text.slice(prefix.length):text;
 if(n.kind==='maestro'&&title==='Maestro')return V.roleName('maestro');
 return n.kind==='decision'?title.replace(/^(Maestro|Designer|Implementer|Reviewer|Briefer|Curator|Retro)(?= 결정| 판단)/i,name=>V.roleName(name.toLowerCase())):title;
};
const inboxKey=(project,key)=>JSON.stringify([project,key]);
const inboxButtonKey=button=>button?inboxKey(button.dataset.source,button.dataset.key):null;
const inboxItems=()=>state.projects.flatMap(p=>(sourceViews.get(p.id)?.inbox||[]).map(n=>({...n,project:p.id,project_name:n.project_name||p.name})));
function paintInbox() {
 const all=inboxItems(),present=new Set(all.map(n=>inboxKey(n.project,n.key)));
 for(const key of state.inboxHidden)if(!present.has(key))state.inboxHidden.delete(key);
 const shown=all.filter(n=>!state.inboxHidden.has(inboxKey(n.project,n.key)));
 const focus=$('inbox').contains(document.activeElement)?inboxButtonKey(document.activeElement?.closest('[data-action="inbox-dismiss"]')):null;
 const kinds={needs_input:'질문',blocked:V.statusName('blocked'),maestro:V.roleName('maestro')+' 결정',decision:V.roleName('maestro')+' 결정',retro:'자가개선',design_ready:'설계 등록',engine_stopped:'엔진 정지',release:'release',auth_paused:'계정',push_failed:'전송 실패'};
 $('inbox-count').textContent=shown.length;
 const items=shown.map(n=>{
  const task=n.task?sourceViews.get(n.project)?.tasks?.find(t=>t.goal===n.goal && t.id===n.task):null;
  const source=`data-source="${V.esc(n.project)}"`,project=`<span data-user>${V.esc(n.project_name)}</span>`;
  const title=n.task?V.esc(V.taskLabel(task||{...n,id:n.task,title:n.task_title||inboxTitle(n)})):V.esc(inboxTitle(n));
  const body=V.esc(String(n.text||'').split('\n').slice(0,2).join('\n'));
  const line=`<div class="inbox-line">${project}<span class="inbox-kind">${n.kind==='decision'?V.esc(inboxTitle(n)):kinds[n.kind]||V.esc(n.kind)}</span><strong data-user class="inbox-title">${title}</strong><span class="inbox-time">${V.timeTag(n.at)}</span></div>`;
  const text=line+(body?`<span data-user class="inbox-body">${body}</span>`:'');
  if (n.kind==='run_request') return `<div class="inbox-item"><div class="inbox-line">${project}<span class="inbox-kind">명령 승인</span><strong data-user class="inbox-title">${V.esc(inboxTitle(n))}</strong><span class="inbox-time">${V.timeTag(n.at)}</span></div>${V.sourceBox(n.argv,true,'argv')}${n.text?V.sourceBox(n.text,true,'text'):''}<div class="dialog-actions">${[false,true].map(approve=>V.actionButton(approve?'승인':'거부','approve-command',`class="${approve?'btn-accent':''}" data-goal="${V.esc(n.goal)}" data-task-id="${V.esc(n.task)}" data-seq="${n.seq}" data-approve="${approve}" ${source}`)).join('')}</div></div>`;
  if (n.kind==='design_ready') return `<button class="inbox-item" data-action="design-open" data-chat="${n.chat}" ${source}>${text}</button>`+V.actionButton('등록','design-register',`data-chat="${n.chat}" data-goal="${V.esc(n.goal)}" data-revision="${n.revision}" ${source}`);
  if (n.kind==='retro') return `<button class="inbox-item" data-action="design-chat" data-card="${V.esc(n.id)}" ${source}>${text}</button>`;
  if (n.task) {
   const grant=task?.status==='blocked'&&['budget_exhausted: ','line_budget: '].some(prefix=>(task.blocked_reason||'').startsWith(prefix));
   return `<button class="inbox-item" data-task="${V.esc(n.goal+'/'+n.task)}" ${source}>${text}</button>`+(grant?V.actionButton('예산 승인','grant',`data-grant-ref="${V.esc(n.goal+'/'+n.task)}" ${source}`):'');
  }
  if (n.kind==='auth_paused') return `<a class="inbox-item" href="/settings/accounts">${text}</a>`;
  if (n.url && /^https?:\/\//i.test(n.url)) return `<a class="inbox-item" href="${V.esc(n.url)}" target="_blank" rel="noopener noreferrer">${text}</a>`;
  return `<div class="inbox-item">${text}</div>`;
 }).map((item,i)=>`<div class="inbox-row">${item}<button class="icon-btn inbox-dismiss" data-action="inbox-dismiss" data-key="${V.esc(shown[i].key)}" data-source="${V.esc(shown[i].project)}" aria-label="알림 지우기">${V.icons.x}</button></div>`).join('');
 $('inbox').innerHTML=items?`<div class="inbox-head"><strong>알림</strong><button class="small-label" data-action="inbox-dismiss-all">${V.icons.checkcheck}모두 읽음</button></div>${items}`:V.empty('볼 것이 없습니다');
 if(focus)[...$('inbox').querySelectorAll('[data-action="inbox-dismiss"]')].find(b=>inboxButtonKey(b)===focus)?.focus({preventScroll:true});
}
function dismissInbox(selected,button) {
 const buttons=[...$('inbox').querySelectorAll('[data-action="inbox-dismiss"]')],index=buttons.indexOf(button);
 const focus=index<0?null:inboxButtonKey(buttons[index+1]||buttons[index-1]),groups=new Map();
 for(const b of selected) {
  const source=b.dataset.source,key=b.dataset.key;
  state.inboxHidden.add(inboxKey(source,key));
  if(!groups.has(source))groups.set(source,[]);groups.get(source).push(key);
 }
 paintInbox();
 ([...$('inbox').querySelectorAll('[data-action="inbox-dismiss"]')].find(b=>inboxButtonKey(b)===focus)||$('bell')).focus({preventScroll:true});
 for(const [source,keys] of groups)post('/inbox/dismiss',{keys},source).catch(error=>{
  for(const key of keys)state.inboxHidden.delete(inboxKey(source,key));
  paintInbox();fail(error);
 });
}
onAction('design-open', async button=>{showInbox(false);await navigate('/design/'+button.dataset.chat+'?source='+encodeURIComponent(button.dataset.source));});
onAction('inbox-dismiss', button=>dismissInbox([button],button));
onAction('inbox-dismiss-all', button=>dismissInbox([...$('inbox').querySelectorAll('[data-action="inbox-dismiss"]')],button));
posted('approve-command',{send:button=>post('/task/approve_run',{goal:button.dataset.goal,task:button.dataset.taskId,seq:Number(button.dataset.seq),approve:button.dataset.approve==='true'},button.dataset.source||'')});
posted('design-register',{send:async button=>{
 const result=await post('/design/register',{chat:Number(button.dataset.chat),goal:button.dataset.goal,revision:Number(button.dataset.revision)},button.dataset.source);
 if(result.status!==200)throw new Error(result.error);
 toast(`Goal ${result.goal}를 등록했습니다.`+(result.warning?' '+result.warning:''),'info');
 return result;
}});
posted('design-chat',{send:async button=>{
 const card=inboxItems().find(n=>n.project===button.dataset.source&&n.kind==='retro'&&n.id===button.dataset.card);
 if(!card)throw new Error('카드가 더 이상 열려 있지 않습니다.');
 const result=await post('/design/send',{chat:0,text:`retro 카드 ${card.id}를 상담하자`,attachments:[{name:card.id+'.md',mime:'text/plain',data:card.source}]},card.project);
 if(result.status!==200)throw new Error(result.error||'설계 상담을 열지 못했습니다.');
 showInbox(false);navigate('/design/'+result.chat+'?source='+encodeURIComponent(card.project));return result;
}});
posted('retro-run',{send:()=>post('/retro/run',{})});
