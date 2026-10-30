Object.assign(state,{goalRequest:null});
function revealDetail() {
 const panel=$('detail');
 paintPagePanel();
 panel.hidden=false;sizePanels();
 panel.scrollTop=0;
 if(panelRange().width<900)$('detail-back').focus({preventScroll:true});
}
function taskGoal() {
 return state.goal || boardData()?.goals?.find(g=>g.id===state.task?.goal && g.project===state.source) || {};
}
function paintGoal() {
 if(!state.goal)return;
 const box=$('goal-data');if(!box)return;
 const snapshotGoal=boardData()?.goals?.find(g=>g.id===state.goal.id && g.project===state.source);
 const control=state.task?.execution_control||snapshotGoal?.execution||state.goal.execution;
 const html=V.goalOverview({...state.goal,execution:control,execution_ui:bulkTarget('goal',state.source,state.goal.id,control)},state.selected,snapshotGoal?.issue_url)+(state.goal.status==='done'?'<div class="goal-close">'+V.actionButton(t('Goal 되돌리기'),'goal-revert',`data-goal="${V.esc(state.goal.id)}" data-source="${V.esc(state.source)}"`)+'</div>':'');
 if(box.innerHTML!==html){const focus=document.activeElement?.dataset.executionKey;box.innerHTML=html;if(focus)focusExecution(box,focus);}
}
async function loadGoal(force=false) {
 if(!state.task || state.goalRequest)return;
 if(state.goal && !force){paintGoal();return;}
 const serial=state.detailSerial, goal=state.task.goal;
 const request=get(sourcePath('/api/goal/'+encodeURIComponent(goal),state.source));state.goalRequest=request;
 if(!$('goal-data'))$('detail-goal').innerHTML=V.empty(t('Goal 불러오는 중…'));
 try {
  const data=await request;if(serial!==state.detailSerial)return;
  state.goal={...data,project:state.source};
  executionUI().observe({project:state.source,execution:data.execution,tasks:data.tasks,goals:[data]});
  if(!$('goal-data'))$('detail-goal').innerHTML=`<div id="goal-data"></div><div class="goal-close"><label>${V.esc(t('Goal 닫기 사유'))}<textarea id="close-reason" placeholder="${V.esc(t('사유'))}"></textarea></label>`+V.actionButton(t('Goal 닫기'),'goal-close','class="btn-danger"');paintGoal();
 }catch(error){if(!error.cancelled && serial===state.detailSerial){if(!state.goal)$('detail-goal').innerHTML=V.empty(t('Goal을 불러오지 못했습니다. 탭을 다시 선택하세요.'));fail(error);}}
 finally{if(serial===state.detailSerial)state.goalRequest=null;}
}
function draftStoreKey(){return 'composeDraft:'+(state.selected||'');}
function saveDraft() {
 const input=$('task-message');if(!input||!state.selected)return;
 remember(draftStoreKey(),JSON.stringify({text:input.value,start:input.selectionStart,end:input.selectionEnd,focused:document.activeElement===input}));
}
function restoreDraft(input) {
 if(!input)return;
 let saved=null;try{saved=JSON.parse(localStorage.getItem(draftStoreKey())||'');}catch{}
 if(!saved||typeof saved.text!=='string')return;
 input.value=saved.text;
 if(typeof input.setSelectionRange!=='function')return;
 const start=saved.start||0,end=saved.end??start;
 if(saved.focused)input.focus({preventScroll:true});
 input.setSelectionRange(start,end);
}
function bindCompose(input) {
 if(!input||input.dataset.bound)return;
 input.dataset.bound='true';
 let composing=false;
 input.addEventListener('compositionstart',()=>{composing=true;});
 input.addEventListener('compositionend',()=>{composing=false;saveDraft();});
 input.addEventListener('input',saveDraft);
 input.addEventListener('keyup',saveDraft);
 input.addEventListener('click',saveDraft);
 input.addEventListener('keydown',event=>{
  if(event.key!=='Enter')return;
  if(event.isComposing||composing||event.keyCode===229)return;
  if(!(event.ctrlKey||event.metaKey))return;
  event.preventDefault();
  const box=input.closest('#task-compose');
  const button=['answer','tell','grant'].map(action=>box?.querySelector('[data-action="'+action+'"]')).find(item=>item&&!item.hidden&&!item.disabled);
  if(button)writeAction(button);
 });
}
function paintLogNotice(count) {
 const pane=$('log-pane');if(!pane)return;
 let notice=pane.querySelector('.log-new');
 if(!count){notice?.remove();return;}
 if(!notice){
  notice=document.createElement('button');
  notice.type='button';notice.className='small-label log-new';
  notice.innerHTML='<span class="icon" data-icon="down"></span><span class="log-new-count"></span>';
  notice.onclick=()=>{const box=$('detail-log');box.scrollTop=box.scrollHeight;state.logNew=0;paintLogNotice(0);};
  pane.append(notice);paintIcons();
 }
 const label=t('새 로그 {0}개',count);
 notice.querySelector('.log-new-count').textContent=label;notice.setAttribute('aria-label',label);
}
function noteLog(bottom,added) {
 if(bottom)state.logNew=0;
 else if(added>0)state.logNew=(state.logNew||0)+added;
 paintLogNotice(state.logNew||0);
}
function bindLogFollow() {
 const box=$('detail-log');if(!box||box.dataset.follow)return;
 box.dataset.follow='1';
 box.addEventListener('scroll',()=>{if(box.scrollHeight-box.scrollTop-box.clientHeight<40){state.logNew=0;paintLogNotice(0);}});
}
function ensureWaiting(section) {
 let waiting=section.querySelector(':scope>.event-waiting');
 if(waiting)return waiting;
 waiting=document.createElement('div');
 waiting.className='event-waiting';
 waiting.innerHTML=`<span class="icon" data-icon="spinner"></span>${V.esc(t('다음 이벤트 대기 중'))}`;
 section.insertBefore(waiting,section.querySelector(':scope>.run-nested'));
 paintIcons();
 return waiting;
}
function toggleTaskDetail(target) {
 if(!$('detail').hidden && taskParts(target.dataset.task).join('/')===state.selected) {
  state.graphPick=null;closeTaskDetail(target);return;
 }
 if(target.matches('.graph-node'))selectGraphNode(target);
 openTask(target.dataset.task,true,target);
}
async function openTask(key,changeURL=true,opener=null,decision='') {
 if(changeURL && !screenByName(screen)?.list)return navigate(taskAddress(key,decision));
 saveDraft();
 if(!state.selected)detailHome=addressKey;
 // A graph shows one Task in several display Goals, so the return keeps the node that opened the detail (§18.4).
 if(opener || !state.selected){
  const node=opener||document.activeElement?.closest?.('[data-task]');
  detailOpener=node||null;detailGoal=node?.closest?.('[data-graph-goal]')?.dataset.graphGoal||'';
 }
 if(changeURL){state.runFocus='';address(taskAddress(key,decision),state.selected?'replace':'push');}
 detailAddress=addressKey;
 const parts=taskParts(key);key=parts.join('/');state.source=parts[0];state.taskRef=parts.slice(1).join('/');
 const serial=++state.detailSerial;state.logSerial++;state.selected=key;state.after=0;state.logNew=0;state.logBusy=false;revealDetail();markSelected();$('detail-log').replaceChildren();pruneRunHeads();paintLogNotice(0);$('detail-heading').replaceChildren();clearDetailActions();$('detail-overview').replaceChildren();$('detail-goal').replaceChildren();state.task=null;state.goal=null;state.goalRequest=null;
 resetDecisionTab();
 try {
  if(state.runFocus){detailTab('log');$('raw').setAttribute('aria-pressed','false');$('raw').classList.remove('btn-accent');}
  const task=await get(taskReadPath('/api/task/',key));
  if(serial!==state.detailSerial)return;
  if(!acceptExecution(state.source,task.execution_control)){await refresh();if(serial===state.detailSerial && state.selected===key)return openTask(key,false);return;}
  $('detail-heading').innerHTML=`<div id="detail-facts"></div><details id="task-compose"><summary>${V.esc(t('답변 · 지시'))}</summary><div id="task-questions" tabindex="0" role="region" aria-label="${V.esc(t('답변 · 지시'))}"></div><div class="compose-row"><textarea id="task-message" rows="3" placeholder="${V.esc(t('답변 · 지시'))}"></textarea><button data-action="answer" class="small-label btn-accent" hidden>${V.esc(t('답변'))}</button><button data-action="tell" class="small-label" hidden>${V.esc(t('지시'))}</button><button data-action="grant" class="small-label" hidden>${V.esc(t('예산 승인'))}</button></div></details>`;
  const compose=$('task-compose');
  let composeOpen=false;try{composeOpen=localStorage.getItem('compose')==='true';}catch{}
  compose.open=!!task.human_questions?.length||task.status==='blocked'&&(task.blocked_reason||'').startsWith('needs_input:')||composeOpen;
  compose.addEventListener('toggle',()=>remember('compose',String(compose.open)));
  task.project=state.source;task.project_name=state.projects.find(p=>p.id===state.source)?.name;task.related?.forEach(t=>t.project=state.source);
  restoreDraft($('task-message'));bindCompose($('task-message'));
  state.task=task;executionUI().observe({project:state.source,execution:task.execution_control,tasks:[task]});syncPolling();$('detail-overview').innerHTML=V.taskOverview(task,taskGoal());taskFacts(task);detailTab(state.detailTab);await loadLog();
 } catch(error) {if(serial===state.detailSerial)fail(error);}
}
function taskFacts(task) {
 task=executionTask(task);
 const facts=$('detail-facts'), html=V.detailFacts(task);
 if(facts.dataset.html!==html){
  const title=facts.querySelector('[data-detail-read]'), expanded=title?.getAttribute('aria-expanded')==='true', focused=document.activeElement===title;
  facts.innerHTML=html;facts.dataset.html=html;
  const node=facts.querySelector('[data-detail-read]');
  node.setAttribute('aria-expanded',String(expanded));
  const read=event=>{if(window.matchMedia('(width < 689px)').matches)V.readExpansion(node,event);};
  node.onclick=read;node.onkeydown=read;
  if(focused)node.focus({preventScroll:true});
 }
 const actions=$('detail-actions'), actionHTML=V.detailActions(task);
 if(actions&&actions.innerHTML!==actionHTML){const focused=actions.contains(document.activeElement)?document.activeElement?.dataset.executionKey:null;actions.innerHTML=actionHTML;if(focused)focusExecution(actions,focused);}
 const compose=$('task-compose'), active=!!task.task_inputs_active, answer=!active&&task.status==='blocked'&&(task.blocked_reason||'').startsWith('needs_input:'), tell=active?!V.taskEnded(task)&&!task.closed:task.status==='running' && task.stage!=='goal_review';
 const questions=$('task-questions');if(questions){questions.hidden=!active;const content=V.taskQuestions(task);if(questions.innerHTML!==content)questions.innerHTML=content;}
 const tellButton=compose.querySelector('[data-action="tell"]');tellButton.textContent=task.human_questions?.length?t('답변'):t('지시');
 compose.querySelector('[data-action="answer"]').hidden=!answer;
 compose.querySelector('[data-action="tell"]').hidden=!tell;
 const grant=task.status==='blocked'&&['budget_exhausted: ','line_budget: '].some(prefix=>(task.blocked_reason||'').startsWith(prefix));
 compose.querySelector('[data-action="grant"]').hidden=!grant;
 compose.hidden=!answer&&!tell&&!$('task-message').value&&!grant;
}
async function refreshTask(snapshotSerial) {
 const key=state.selected, serial=state.detailSerial;
 const task=await get(taskReadPath('/api/task/',key));
 if(serial!==state.detailSerial||snapshotSerial!==state.serial||!$('detail-facts')||!acceptExecution(state.source,task.execution_control))return;
 task.project=state.source;task.project_name=state.projects.find(p=>p.id===state.source)?.name;task.related?.forEach(t=>t.project=state.source);
 state.task=task;executionUI().observe({project:state.source,execution:task.execution_control,tasks:[task]});taskFacts(task);paintGoal();
 const data=$('overview-data'), html=V.taskOverviewData(task,taskGoal());
 if(data.innerHTML!==html){const open=data.querySelector('details')?.open;data.innerHTML=html;data.querySelector('details').open=open;}
}

for(const name of ['answer','tell'])
 posted(name,{send:button=>post('/task/'+name,{task:state.taskRef,text:$('task-message').value},button.dataset.source||state.source,true)});
posted('grant',{send:button=>{
 const reason=button.dataset.grantRef?prompt(t('예산 승인 이유')):$('task-message').value, source=button.dataset.source||(button.dataset.grantRef?'':state.source);
 if(!reason||!reason.trim())throw new Error(t('예산 승인 이유를 입력하세요.'));
 return post('/task/grant',{task:button.dataset.grantRef||state.taskRef,reason},source,true);
}});
posted('goal-close',{send:()=>post('/goal/close',{goal:state.taskRef.split('/')[0],reason:$('close-reason').value},state.source,true)});
onAction('goal-revert',button=>{
 if($('goal-revert-confirm'))return;
 const dialog=document.createElement('dialog');dialog.id='goal-revert-confirm';
 dialog.dataset.goal=button.dataset.goal;dialog.dataset.source=button.dataset.source;
 dialog.innerHTML=V.dialogShell({title:t('Goal 되돌리기'),note:t('이 Goal의 착륙한 변경을 되돌리는 Goal을 등록하고 시작할까요?'),confirm:t('Goal 되돌리기'),cancelAction:'goal-revert-cancel',confirmAction:'goal-revert-ok'});
 dialog.addEventListener('close',()=>{dialog.remove();returnFocus(button);});
 document.body.append(dialog);dialog.showModal();
});
onAction('goal-revert-cancel',()=>{$('goal-revert-confirm')?.close();});
posted('goal-revert-ok',{send:async()=>{
 const dialog=$('goal-revert-confirm'), goal=dialog.dataset.goal, source=dialog.dataset.source;
 dialog.close();
 const result=await post('/goal/revert',{goal},source,true);
 toast(t('되돌림 Goal {0} 시작을 요청했습니다.',result.message.trim()),'info');
 return result;
}});
