Object.assign(state,{compareData:null,compareForm:null});
async function drawCompare(serial) {
 const path=route, report=path.startsWith('/compare/report/');
 const data=await get(report?'/api'+path:'/api/compare');
 if(serial!==state.serial || path!==route)return;
 state.compareData=data;paintCompare();
}
for(const name of ['goal-stop','goal-start'])
 posted(name,{goalPending:true, send:button=>post('/run/goal',{goal:button.dataset.goal,action:name.slice(5)},button.dataset.source||'')});
function paintCompare() {
 if(!state.compareData || screen!=='compare')return;
 const wrap=$('content-wrap'), top=wrap.scrollTop;
 const report=route.startsWith('/compare/report/');
 if(report && state.compareData.id!==route.split('/')[3])return;
 if(!report && !state.compareData.compares)return;
 $('content').innerHTML=report?V.compareReport(state.compareData,state.goalPending):V.compareList(state.compareData);
 wrap.scrollTop=top;
 if(report)return;
 const back=state.pageFocus;state.pageFocus=null;
 if(back?.compare)[...$('content').querySelectorAll('tr[data-compare]')].find(row=>row.dataset.compare===back.compare)?.focus({preventScroll:true});
}
async function compareDialog(opener) {
 if($('compare-dialog'))return;
 const ids=new Set((state.compareData?.compares||[]).map(c=>c.id)), date=new Date();
 const prefix='c'+String(date.getMonth()+1).padStart(2,'0')+String(date.getDate()).padStart(2,'0')+'-';
 let n=1;while(ids.has(prefix+n))n++;
 const dialog=document.createElement('dialog');dialog.id='compare-dialog';dialog.innerHTML=V.compareDialog(prefix+n);
 const form={dialog,selected:new Set(),page:1,rows:[],serial:0,busy:false,models:{},tools:[]};
 state.compareForm=form;document.body.append(dialog);
 dialog.returnFocus=opener||document.activeElement;dialog.onclose=()=>{const back=dialog.returnFocus;form.serial++;dialog.remove();if(state.compareForm===form)state.compareForm=null;queueMicrotask(()=>returnFocus(back));};
 dialog.oncancel=event=>{if(form.busy)event.preventDefault();};
 $('compare-arms').innerHTML=['a','b'].map(name=>V.compareArm(name)).join('');
 $('compare-search').oninput=()=>{form.page=1;loadCompareCandidates(form);};
 $('compare-candidates').onchange=event=>{
  const key=event.target.dataset.compareSource;if(!key)return;
  if(event.target.checked)form.selected.add(key);else form.selected.delete(key);
  $('compare-count').textContent=t('선택 {0}개',form.selected.size);
 };
 $('compare-form').onsubmit=event=>{event.preventDefault();submitCompare(form);};
 dialog.showModal();loadCompareCandidates(form);
 try {
  form.models=(await get('/api/settings')).models;
  if(state.compareForm!==form)return;
  for(const arm of dialog.querySelectorAll('.compare-arm'))arm.querySelector('.model-menu').innerHTML=V.modelMenu('compare',arm.dataset.model,form.models);
 }catch(error){if(!error.cancelled && state.compareForm===form)$('compare-error').textContent=error.message;}
}
async function loadCompareCandidates(form) {
 const serial=++form.serial, page=form.page, query=$('compare-search').value;
 $('compare-more').disabled=true;
 if(page===1){form.rows=[];$('compare-candidates').innerHTML=V.empty(t('불러오는 중…'));}
 try {
  const data=await get(`/api/compare/candidates?q=${encodeURIComponent(query)}&page=${page}`);
  if(state.compareForm!==form || serial!==form.serial)return;
  form.rows=page===1?data.rows:form.rows.concat(data.rows);
  form.tools=data.without_tools||[];
  for(const arm of form.dialog.querySelectorAll('.compare-arm-card')){
   const selected=new Set([...arm.querySelectorAll('[name=without]:checked')].map(input=>input.value));
   arm.querySelector('.compare-without').innerHTML=V.compareWithout(form.tools,selected);
  }
  $('compare-candidates').innerHTML=V.compareCandidates(form.rows,form.selected);
  $('compare-more').hidden=page*50>=data.total;
 }catch(error){if(!error.cancelled && state.compareForm===form && serial===form.serial){form.page=Math.max(1,page-1);$('compare-error').textContent=error.message;}}
 finally{if(state.compareForm===form && serial===form.serial)$('compare-more').disabled=false;}
}
function pickCompareModel(option) {
 const arm=option.closest('.compare-arm'), value=option.dataset.pick;
 closeMenus();arm.dataset.model=value;
 const r=selectedModel(arm),button=arm.querySelector('.model-name'),c=entryCapability(arm,state.compareForm.models),select=arm.querySelector('[name=effort]');
 button.textContent=r.provider+'/'+r.model;button.focus();
 const current=select.value||'high',levels=V.modelLevels(c),note=V.effortNote(c,current);
 select.innerHTML=[...new Set([...(levels.length?levels:[current]),...(note?[current]:[])])].map(e=>`<option value="${V.esc(e)}" ${e===current?'selected':''}>${V.esc(e)}${e===current&&note?' · '+note:''}</option>`).join('');
 select.value=current;entryFast(arm,c,true);
 arm.querySelector('.model-menu').innerHTML=V.modelMenu('compare',value,state.compareForm.models);
}
async function compareAction(action,button) {
 if(action==='compare-new'){await compareDialog(button);return;}
 const form=state.compareForm;if(!form || form.busy)return;
 if(action==='compare-cancel'){form.dialog.close();return;}
 if(action==='compare-more'){form.page++;await loadCompareCandidates(form);return;}
 if(action==='compare-model-clear'){
  const entry=button.closest('.compare-arm');entry.dataset.model='';entry.dataset.tier='';
  entry.querySelector('.model-name').textContent=t('모델 선택');entryFast(entry,{},true);
  entry.querySelector('.model-menu').innerHTML=V.modelMenu('compare','',form.models);return;
 }
 if(action==='compare-arm-add'){
  const names=new Set([...form.dialog.querySelectorAll('[name=arm]')].map(input=>input.value));
  let n=1;while(names.has('arm'+n))n++;
  $('compare-arms').insertAdjacentHTML('beforeend',V.compareArm('arm'+n,form.models,form.tools));return;
 }
 if(action==='compare-arm-delete'){
  if(form.dialog.querySelectorAll('.compare-arm-card').length>2)button.closest('.compare-arm-card').remove();
 }
}
function compareRole(entry) {
 const r=selectedModel(entry);
 return r.model?[{...r,effort:entry.querySelector('[name=effort]').value,service_tier:entry.dataset.tier||''}]:null;
}
function comparePlan(form) {
 const arms={};
 for(const arm of form.dialog.querySelectorAll('.compare-arm-card')) {
  const name=arm.querySelector('[name=arm]').value, implementer=compareRole(arm.querySelector('[data-compare-role=implementer]'));
  if(Object.hasOwn(arms,name))throw new Error(t('arm 이름이 중복됩니다.'));
  if(!implementer)throw new Error(t('각 arm의 모델을 선택하세요.'));
  const reviewer=compareRole(arm.querySelector('[data-compare-role=reviewer]'));
  const without=[...arm.querySelectorAll('[name=without]:checked')].map(input=>input.value),contracts=arm.querySelector('[name=contracts]').value;
  arms[name]={implementer,...(reviewer?{reviewer}:{}),...(without.length?{without}:{}),...(contracts?{contracts}:{})};
 }
 const grader=compareRole(form.dialog.querySelector('[data-compare-role=grader]'));
 if(!grader)throw new Error(t('심판 모델을 선택하세요.'));
 return {id:form.dialog.querySelector('[name=id]').value,grader,arms,tasks:[...form.selected]};
}
async function submitCompare(form) {
 if(form.busy || state.writeBusy)return;
 const button=form.dialog.querySelector('[type=submit]'), fields=form.dialog.querySelector('fieldset');
 try {
  const plan=comparePlan(form);
  if(!plan.tasks.length)throw new Error(t('Task를 선택하세요.'));
  form.busy=true;state.writeBusy=true;fields.disabled=true;button.disabled=true;$('compare-error').textContent='';
  await post('/compare/add',plan);
  form.dialog.close();await navigate('/compare/report/'+plan.id);
 }catch(error){if(form.dialog.open)$('compare-error').textContent=error.message;else fail(error);}
 finally{if(form.busy)state.writeBusy=false;form.busy=false;fields.disabled=false;button.disabled=false;}
}
for(const name of ['compare-new','compare-cancel','compare-more','compare-arm-add','compare-arm-delete','compare-model-clear'])
 onAction(name, button=>compareAction(name,button));

