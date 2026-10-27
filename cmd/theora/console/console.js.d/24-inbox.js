Object.assign(state,{inboxHidden:new Set(),setupRoles:undefined,setupHosting:[],setupFromStartup:false});
const inboxTitle=n=>{
 const text=String(n.title||''),prefix={run_request:'🔧 ',decision:'🧭 ',engine_stopped:'🛑 '}[n.kind];
 const title=text?V.chatTitle({title:prefix&&text.startsWith(prefix)?text.slice(prefix.length):text}):'';
 if(n.kind==='maestro'&&title==='Maestro')return V.roleName('maestro');
 return n.kind==='decision'?title.replace(/^(Maestro|Designer|Implementer|Reviewer|Briefer|Curator|Retro)( 결정| 판단)/i,(_,name,suffix)=>suffix===' 결정'?t('{0} 결정',V.roleName(name.toLowerCase())):t('{0} 판단',V.roleName(name.toLowerCase()))):title;
};
const inboxKey=(project,key)=>JSON.stringify([project,key]);
const inboxButtonKey=button=>button?inboxKey(button.dataset.source,button.dataset.key):null;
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
 if(hosting.length)steps.push(`${V.esc(t('GitHub 작업(issue 사본·PR)에 gh (선택)'))} · <span data-user>${hosting.map(project=>V.esc(project.name)).join(' · ')}</span><br><code>winget install --id GitHub.cli -e --source winget</code> → <code>gh auth login</code> ${V.actionButton(t('다시 확인'),'hosting-check')}`);
 return `<div class="inbox-item" data-setup><strong class="inbox-title">${t('처음 설정')}</strong><ol>${steps.map(step=>`<li>${step}</li>`).join('')}</ol></div>`;
}
function paintInbox() {
 const all=inboxItems(),present=new Set(all.map(n=>inboxKey(n.project,n.key)));
 for(const key of state.inboxHidden)if(!present.has(key))state.inboxHidden.delete(key);
 const shown=all.filter(n=>!state.inboxHidden.has(inboxKey(n.project,n.key)));
 const focus=$('inbox').contains(document.activeElement)?inboxButtonKey(document.activeElement?.closest('[data-action="inbox-dismiss"]')):null;
 const kinds={needs_input:t("질문"),blocked:V.statusName('blocked'),maestro:t('{0} 결정',V.roleName('maestro')),decision:t('{0} 결정',V.roleName('maestro')),retro:t("자가개선"),landing_check:t("착륙 확인"),design_ready:t("설계 등록"),engine_stopped:t("엔진 정지"),restart_failing:t('엔진 재시작 중'),restart_steady:t('엔진 실행 중'),release:'release',auth_paused:t("계정"),push_failed:t("전송 실패")};
 const setup=setupInbox(),count=shown.length+(setup?1:0);
 $('inbox-count').textContent=count;$('inbox-count').hidden=count===0;
 const items=shown.map(n=>{
  const task=n.task?sourceViews.get(n.project)?.tasks?.find(t=>t.goal===n.goal && t.id===n.task):null;
  const source=`data-source="${V.esc(n.project)}"`,project=`<span data-user>${V.esc(n.project_name)}</span>`;
  const title=n.task&&!['handover','landing_check'].includes(n.kind)?V.esc(V.taskLabel(task||{...n,id:n.task,title:n.task_title||inboxTitle(n)})):V.esc(inboxTitle(n));
  const message=String(n.text||''),body=V.esc(n.kind==='landing_check'?message:message.split('\n').slice(0,2).join('\n'));
  const line=`<div class="inbox-line">${project}<span class="inbox-kind">${n.kind==='handover'?V.esc(t('{0} 분석',n.assistant_name)):n.kind==='decision'?V.esc(inboxTitle(n)):kinds[n.kind]||V.esc(n.kind)}</span><strong data-user class="inbox-title">${title}</strong><span class="inbox-time">${V.timeTag(n.at)}</span></div>`;
  const text=line+(body?`<span data-user class="inbox-body">${body}</span>`:'');
  if (n.kind==='run_request') return `<div class="inbox-item"><div class="inbox-line">${project}<span class="inbox-kind">${t("명령 승인")}</span><strong data-user class="inbox-title">${V.esc(inboxTitle(n))}</strong><span class="inbox-time">${V.timeTag(n.at)}</span></div>${V.sourceBox(n.argv,true,'argv')}${n.text?V.sourceBox(n.text,true,'text'):''}<div class="dialog-actions">${[false,true].map(approve=>V.actionButton(approve?t("승인"):t("거부"),'approve-command',`class="${approve?'btn-accent':''}" data-goal="${V.esc(n.goal)}" data-task-id="${V.esc(n.task)}" data-seq="${n.seq}" data-approve="${approve}" ${source}`)).join('')}</div></div>`;
  if (n.kind==='design_ready') return `<button class="inbox-item" data-action="design-open" data-chat="${n.chat}" ${source}>${text}</button>`+V.actionButton(t("등록"),'design-register',`data-chat="${n.chat}" data-goal="${V.esc(n.goal)}" data-revision="${n.revision}" ${source}`);
  if (n.kind==='handover') return `<button class="inbox-item" data-action="design-open" data-chat="${n.chat}" ${source}>${text}</button>`;
  if (n.kind==='retro') return `<button class="inbox-item" data-action="design-chat" data-card="${V.esc(n.id)}" ${source}>${text}</button>`;
  if (n.task) {
   const grant=task?.status==='blocked'&&['budget_exhausted: ','line_budget: '].some(prefix=>(task.blocked_reason||'').startsWith(prefix));
   return `<button class="inbox-item" data-task="${V.esc(n.goal+'/'+n.task)}" ${source}>${text}</button>`+(grant?V.actionButton(t("예산 승인"),'grant',`data-grant-ref="${V.esc(n.goal+'/'+n.task)}" ${source}`):'');
  }
  if (n.kind==='auth_paused') return `<a class="inbox-item" href="/settings/accounts">${text}</a>`;
  if (n.url && /^https?:\/\//i.test(n.url)) return `<a class="inbox-item" href="${V.esc(n.url)}" target="_blank" rel="noopener noreferrer">${text}</a>`;
  return `<div class="inbox-item">${text}</div>`;
 }).map((item,i)=>`<div class="inbox-row">${item}<button class="icon-btn inbox-dismiss" data-action="inbox-dismiss" data-key="${V.esc(shown[i].key)}" data-source="${V.esc(shown[i].project)}" aria-label="${V.esc(t("알림 지우기"))}">${V.icons.x}</button></div>`).join('');
 $('inbox').innerHTML=setup||items?`<div class="inbox-head"><strong>${t("알림")}</strong>${items?`<button class="small-label" data-action="inbox-dismiss-all">${V.icons.checkcheck}${t('모두 읽음')}</button>`:''}</div>${setup}${items}`:V.empty(t("볼 것이 없습니다"));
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
posted('hosting-check',{send:()=>post('/engine/wake',{}),refresh:false});
onAction('design-open', async button=>{showInbox(false);await navigate('/design/'+button.dataset.chat+'?source='+encodeURIComponent(button.dataset.source));});
onAction('inbox-dismiss', button=>dismissInbox([button],button));
onAction('inbox-dismiss-all', button=>dismissInbox([...$('inbox').querySelectorAll('[data-action="inbox-dismiss"]')],button));
posted('approve-command',{send:button=>post('/task/approve_run',{goal:button.dataset.goal,task:button.dataset.taskId,seq:Number(button.dataset.seq),approve:button.dataset.approve==='true'},button.dataset.source||'')});
posted('design-register',{send:async button=>{
 const result=await post('/design/register',{chat:Number(button.dataset.chat),goal:button.dataset.goal,revision:Number(button.dataset.revision)},button.dataset.source);
 if(result.status!==200)throw new Error(result.error);
 toast(t('Goal {0}를 등록했습니다.',result.goal)+(result.warning?' '+result.warning:''),'info');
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
  const result=await post('/design/send',{chat:0,text:`retro 카드 ${card.id}를 상담하자`,attachments:[{name:card.id+'.md',mime:'text/plain',data:card.source}],model:{...form.model}},card.project);
  if(result.status!==200)throw new Error(result.error||t("설계 상담을 열지 못했습니다."));
  form.dialog.close();await navigate('/design/'+result.chat+'?source='+encodeURIComponent(card.project));
 }catch(error){if(form.dialog.open)$('retro-start-error').textContent=error.message;else fail(error);}
 finally{if(form.busy)state.writeBusy=false;form.busy=false;if(form.dialog.isConnected)retroStartControls(form);}
}
onAction('retro-start-submit', button=>submitRetroStart(button.closest('dialog').retroStart));
onAction('retro-start-cancel', button=>{const dialog=button.closest('dialog');if(!dialog.retroStart.busy)dialog.close();});
posted('retro-run',{send:()=>post('/retro/run',{})});
