Object.assign(state,{inboxHidden:new Set(),setupRoles:undefined,setupHosting:[],setupFromStartup:false});
const inboxTitle=n=>{
 const text=String(n.title||''),prefix={engine_stopped:'🛑 '}[n.kind];
 const title=text?V.chatTitle({title:prefix&&text.startsWith(prefix)?text.slice(prefix.length):text}):'';
 return title;
};
const inboxKey=(project,key)=>JSON.stringify([project,key]);
const inboxOccurrenceKey=node=>node?inboxKey(node.dataset.source,node.dataset.key):null;
function inboxActionFocus(box) {
 const active=document.activeElement,row=active?.closest('.inbox-row'),action=active?.dataset.action;
 if(!action||!row||!box.contains(row))return;
 const key=inboxOccurrenceKey(row);
 return ()=>{
  const next=[...box.querySelectorAll('.inbox-row')].find(item=>inboxOccurrenceKey(item)===key);
  return next&&[...next.querySelectorAll('[data-action]')].find(control=>control.dataset.action===action);
 };
}
const inboxItems=()=>state.projects.flatMap(p=>(sourceViews.get(p.id)?.inbox||[]).map(n=>({...n,project:p.id,project_name:n.project_name||p.name})));
function setupInbox() {
 const providers=state.snapshot?.providers, engine=state.snapshot?.engine;
 if(!engine?.error && Array.isArray(engine?.setup_needed)){state.setupRoles=engine.setup_needed;state.setupHosting=engine.projects||[];state.setupFromStartup=true;}
 else if(!state.setupFromStartup) {
  const view=state.projects.filter(p=>!p.error).map(p=>sourceViews.get(p.id)).find(view=>!view?.engine?.error&&Array.isArray(view?.engine?.setup_needed));
  if(view){state.setupRoles=view.engine.setup_needed;state.setupHosting=view.engine.projects||[];}
 }
 const accountsMissing=Array.isArray(providers)&&!providers.some(provider=>provider.connected);
 const needed=V.roleTableOrder.filter(name=>(state.setupRoles||[]).includes(name));
 const hosting=state.setupHosting.filter(project=>['gh_missing','gh_login'].includes(project.hosting_reason));
 if(!accountsMissing&&!needed.length&&!hosting.length)return '';
 const steps=[];
 if(accountsMissing)steps.push(`<a href="/settings/accounts">${t('프로바이더 계정 추가')}</a>`);
 if(needed.length)steps.push(`<a href="/settings/roles">${V.esc(t('역할별 모델 고르기 ({0})',needed.map(V.roleName).join(' · ')))}</a>`);
 if(hosting.length)steps.push(`${V.esc(t('GitHub 작업(issue 사본)에 gh (선택)'))} · <span data-user>${hosting.map(project=>V.esc(project.name)).join(' · ')}</span><br><code>winget install --id GitHub.cli -e --source winget</code> → <code>gh auth login</code> ${V.actionButton(t('다시 확인'),'hosting-check')}`);
 return `<div class="inbox-item" data-setup><strong class="inbox-title">${t('처음 설정')}</strong><ol>${steps.map(step=>`<li>${step}</li>`).join('')}</ol></div>`;
}
function inboxNoticeItem(n,text,source,linked) {
 if (n.kind==='design_ready') return `<button class="inbox-item" data-action="design-open" data-chat="${n.chat}" ${source}>${text}</button>`+V.actionButton(t("등록"),'design-register',`data-chat="${n.chat}" data-goal="${V.esc(n.goal)}" data-revision="${n.revision}" ${source}`);
 if (n.kind==='design_ask') return `<button class="inbox-item" data-action="design-open" data-chat="${n.chat}" ${source}>${text}</button>`+V.actionButton(n.ask==='revise'?t('수정'):t('작성'),'design-ask',`data-chat="${n.chat}" data-turn="${n.source_turn_id}" ${source}`);
 if (linked) return `<button class="inbox-item" data-action="design-open" data-chat="${n.chat}" ${source}>${text}</button>`;
 if (n.kind==='retro') return `<button class="inbox-item" data-action="design-chat" data-card="${V.esc(n.id)}" ${source}>${text}</button>`;
 if (n.kind==='failure_choice') return `<button class="inbox-item" data-action="cycle-open" data-task="${V.esc(n.goal+'/'+n.task)}" data-run="${n.run}" ${source}>${text}</button>`;
 if (n.task) return `<button class="inbox-item" data-task="${V.esc(n.goal+'/'+n.task)}" ${source}>${text}</button>`;
 if (n.kind==='auth_paused') return `<a class="inbox-item" href="/settings/accounts">${text}</a>`;
 if (n.url && /^https?:\/\//i.test(n.url)) return `<a class="inbox-item" href="${V.esc(n.url)}" target="_blank" rel="noopener noreferrer">${text}</a>`;
 return `<div class="inbox-item">${text}</div>`;
}
function paintInbox() {
 const all=inboxItems(),present=new Set(all.map(n=>inboxKey(n.project,n.key)));
 for(const key of state.inboxHidden)if(!present.has(key))state.inboxHidden.delete(key);
 const shown=all.filter(n=>!state.inboxHidden.has(inboxKey(n.project,n.key)));
 const kinds={failure_choice:t("실패 처리"),human_question:t("질문"),blocked:V.statusName('blocked'),retro:t("자가개선"),design_ready:t("설계 등록"),engine_stopped:t("엔진 정지"),release:'release',auth_paused:t("계정"),push_failed:t("전송 실패")};
 const setup=setupInbox(),count=shown.length+(setup?1:0);
 $('inbox-count').textContent=count;$('inbox-count').hidden=count===0;
 const items=shown.map(n=>{
  const task=n.task?sourceViews.get(n.project)?.tasks?.find(t=>t.goal===n.goal && t.id===n.task):null;
  const source=`data-source="${V.esc(n.project)}"`,project=`<span data-user>${V.esc(n.project_name)}</span>`;
  const linked=n.kind==='human_question'&&n.chat;
  const taskIdentity=linked?V.taskLabel({id:n.task,seq:n.seq||task?.seq},false):'';
  const title=linked?[taskIdentity,n.title].filter(Boolean).join(' · '):n.task?V.taskLabel(task||{...n,id:n.task,title:n.task_title||inboxTitle(n)}):inboxTitle(n);
  const message=String(n.text||''),body=linked?'':V.esc(n.kind==='human_question'?[message,n.instruction,n.reason].filter(Boolean).join('\n'):message.split('\n').slice(0,2).join('\n'));
  const kind=n.kind==='design_ask'?(n.ask==='revise'?t('초안 수정'):t('초안 작성')):kinds[n.kind]||V.esc(n.kind);
  const line=`<div class="inbox-line">${project}<span class="inbox-kind">${kind}</span><strong data-user class="inbox-title">${V.esc(title)}</strong><span class="inbox-time">${V.timeTag(n.at)}</span></div>`;
  const text=line+(body?`<span ${n.kind==='failure_choice'?'':'data-user'} class="inbox-body">${body}</span>`:'');
  const item=inboxNoticeItem(n,text,source,linked),dismiss=t("알림 지우기");
  const dismissLabel=linked?[dismiss,n.project_name,n.title,taskIdentity].filter(Boolean).join(' · '):dismiss;
  return `<div class="inbox-row" data-key="${V.esc(n.key)}" ${source}>${item}<button class="icon-btn inbox-dismiss" data-action="inbox-dismiss" data-key="${V.esc(n.key)}" ${source} aria-label="${V.esc(dismissLabel)}">${V.icons.x}</button></div>`;
 }).join('');
 const box=$('inbox'), html=setup||items?`<div class="inbox-head"><strong>${t("알림")}</strong>${items?`<button class="small-label" data-action="inbox-dismiss-all">${V.icons.checkcheck}${t('모두 읽음')}</button>`:''}</div>${setup}${items}`:V.empty(t("볼 것이 없습니다"));
 keepFocus(box,()=>{box.innerHTML=html;},{first:inboxActionFocus(box)});
}
function dismissInbox(selected,button) {
 const buttons=[...$('inbox').querySelectorAll('[data-action="inbox-dismiss"]')],index=buttons.indexOf(button);
 const focus=index<0?null:inboxOccurrenceKey(buttons[index+1]||buttons[index-1]),groups=new Map();
 for(const b of selected) {
  const source=b.dataset.source,key=b.dataset.key;
  state.inboxHidden.add(inboxKey(source,key));
  if(!groups.has(source))groups.set(source,[]);groups.get(source).push(key);
 }
 paintInbox();
 ([...$('inbox').querySelectorAll('[data-action="inbox-dismiss"]')].find(b=>inboxOccurrenceKey(b)===focus)||$('bell')).focus({preventScroll:true});
 for(const [source,keys] of groups)post('/inbox/dismiss',{keys},source).catch(error=>{
  for(const key of keys)state.inboxHidden.delete(inboxKey(source,key));
  paintInbox();fail(error);
 });
}
posted('hosting-check',{send:()=>post('/engine/wake',{}),refresh:false});
onAction('cycle-open', async button=>{
 showInbox(false);
 const url=new URL(taskAddress(button.dataset.source+'/'+button.dataset.task),location.href);
 url.searchParams.set('run',button.dataset.run);
 await navigate(url.pathname+url.search);
});
onAction('design-open', async button=>{showInbox(false);await navigate(V.designChatPath(button.dataset.chat,button.dataset.source));});
onAction('inbox-dismiss', button=>dismissInbox([button],button));
onAction('inbox-dismiss-all', button=>dismissInbox([...$('inbox').querySelectorAll('[data-action="inbox-dismiss"]')],button));
posted('design-ask',{send:async button=>{
 const result=await post('/design/choice/answer',{chat:Number(button.dataset.chat),source_turn_id:Number(button.dataset.turn),request_id:crypto.randomUUID(),accepts_choices:true,answers:[{option_id:'go'}]},button.dataset.source);
 if(result.status!==200)throw new Error(result.error);
 return result;
},refresh:false});
posted('design-register',{send:async button=>{
 const result=await post('/design/register',{chat:Number(button.dataset.chat),goal:button.dataset.goal,revision:Number(button.dataset.revision)},button.dataset.source);
 if(result.status!==200)throw new Error(result.error);
 toast(t('Goal {0}를 등록했습니다.',result.goal),'info');
 return result;
}});
onAction('design-chat', button=>retroStartDialog(button));
async function retroStartDialog(button) {
 if($('retro-start-dialog'))return;
 showInbox(false);
 const dialog=document.createElement('dialog');dialog.id='retro-start-dialog';dialog.innerHTML=V.retroStartDialog(button.dataset.card);
 dialog.setAttribute('aria-label',t("설계 상담 시작"));dialog.returnFocus=$('bell');
 const form={dialog,source:button.dataset.source,card:button.dataset.card,settings:null,model:{},busy:false};
 dialog.retroStart=form;
 dialog.addEventListener('close',()=>{dialog.remove();queueMicrotask(()=>$('bell').focus({preventScroll:true}));});
 dialog.oncancel=event=>{if(form.busy)event.preventDefault();};
 document.body.append(dialog);
 $('retro-start-form').onsubmit=event=>{event.preventDefault();submitRetroStart(form);};
 $('retro-start-model').onchange=()=>{if(form.settings&&!form.busy)chooseRetroStartModel(form,$('retro-start-model').value);};
 retroStartControls(form);dialog.showModal();$('retro-start-model').focus();
 $('retro-start-note').textContent=t("모델 설정을 불러오는 중…");
 try {
  const settings=await get('/api/settings');
  if(!dialog.isConnected)return;
  form.settings=settings;
  const first=settings.design_model||settings.roles?.reviewer?.[0];
  if(first){form.model={provider:first.provider,model:first.model,effort:first.effort||''};if(first.service_tier)form.model.service_tier=first.service_tier;}
  $('retro-start-model').innerHTML=V.retroStartModels(settings,form.model);
  $('retro-start-model').value=form.model.provider?form.model.provider+':'+form.model.model:'';
  $('retro-start-note').textContent='';paintRetroStartEffort(form);retroStartControls(form);
 }catch(error){if(dialog.isConnected){$('retro-start-note').textContent='';$('retro-start-error').textContent=error.message;}}
}
function retroStartCapability(form) {
 const {provider,model}=form.model,items=form.settings?.models;
 if(items?.status?.[provider]?.ok===false)return {};
 const found=items?.[provider]?.find(item=>item.id===model);
 return found?.capability_lookup_failed?{}:found||{};
}
function chooseRetroStartModel(form,value) {
 const previous=form.model,colon=value.indexOf(':'),provider=value.slice(0,colon),model=value.slice(colon+1);
 const saved=Object.values(form.settings.roles||{}).flat().find(r=>r.provider===provider&&r.model===model);
 const stored=saved||(previous.provider===provider&&previous.model===model?previous:{});
 form.model=value?{provider,model,effort:stored.effort||previous.effort||''}:{};
 const levels=V.modelLevels(retroStartCapability(form));
 const changed=levels.length&&!levels.includes(form.model.effort)&&!stored.effort;
 if(changed)form.model.effort=levels.includes('high')?'high':levels[0];
 $('retro-start-note').textContent=changed?t("이 모델의 지원에 맞춰 추론을 바꿨습니다."):'';
 paintRetroStartEffort(form);retroStartControls(form);
}
function paintRetroStartEffort(form) {
 const box=$('retro-start-effort'),c=retroStartCapability(form),levels=V.modelLevels(c);
 box.innerHTML=V.roleEffortInner(form.model.effort||'',c);
 const range=box.querySelector('[name=effort]');if(!range)return;
 const paint=()=>{
  const text=[form.model.effort,V.effortNote(c,form.model.effort)].filter(Boolean).join(' · ');
  range.dataset.current=form.model.effort;range.setAttribute('aria-valuetext',text);box.querySelector('output').textContent=text;V.effortTrack(range);
 };
 range.oninput=()=>{if(form.busy||!levels[Number(range.value)])return;form.model.effort=levels[Number(range.value)];paint();};
 paint();
}
function retroStartControls(form) {
 for(const control of form.dialog.querySelectorAll('button,input,select'))control.disabled=form.busy;
 form.dialog.querySelector('[data-action="retro-start-submit"]').disabled=form.busy||!form.settings||!form.model.provider||!form.model.model;
}
async function submitRetroStart(form) {
 if(form.busy||state.writeBusy||!form.settings||!form.model.provider||!form.model.model)return;
 try {
  const card=inboxItems().find(n=>n.project===form.source&&n.kind==='retro'&&n.id===form.card);
  if(!card)throw new Error(t("카드가 더 이상 열려 있지 않습니다."));
  form.busy=true;state.writeBusy=true;retroStartControls(form);$('retro-start-error').textContent='';
  const detail=await get(sourcePath('/api/retro-card/'+encodeURIComponent(card.id),card.project));
  const result=await post('/design/send',{chat:0,text:`retro 카드 ${card.id}를 상담하자`,attachments:[{name:card.id+'.md',mime:'text/plain',data:detail.source}],model:{...form.model}},card.project);
  if(result.status!==200)throw new Error(result.error||t("설계 상담을 열지 못했습니다."));
  form.dialog.close();await navigate('/design/'+result.chat+'?source='+encodeURIComponent(card.project));
 }catch(error){if(form.dialog.open)$('retro-start-error').textContent=error.message;else fail(error);}
 finally{if(form.busy)state.writeBusy=false;form.busy=false;if(form.dialog.isConnected)retroStartControls(form);}
}
onAction('retro-start-submit', button=>submitRetroStart(button.closest('dialog').retroStart));
onAction('retro-start-cancel', button=>{const dialog=button.closest('dialog');if(!dialog.retroStart.busy)dialog.close();});
posted('retro-run',{send:()=>post('/retro/run',{})});
