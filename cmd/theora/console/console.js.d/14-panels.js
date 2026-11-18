function clearDetailActions() {
 const actions=$('detail-actions');if(actions)actions.replaceChildren();
}
function clearTaskDetail(changeURL=true) {
 if(screen==='decisions')captureDecisionListPlace();
 saveDraft();
 state.selected='';state.detailSerial++;state.logSerial++;clearDetailActions();
 detailOpener=null;detailHome='';detailGoal='';$('detail').hidden=true;$('detail').classList.remove('expanded');
 if(screen==='decisions')paintDecisionList();
 markSelected();
 if(changeURL)address(home,'replace');
 if(changeURL)routeTask='';
 syncPolling();sizePanels();
}
function closeTaskDetail(opener=null) {
 const back={element:opener||detailOpener,task:state.selected,goal:detailGoal};
 clearTaskDetail();paintPagePanel();focusListTarget(back);
}
$('close-detail').onclick=()=>closeTaskDetail();
function paintExpand() {
  const button=$('expand'),expanded=$('detail').classList.contains('expanded');
  button.setAttribute('aria-label',expanded?t('축소'):t('확대'));
  button.innerHTML=V.icons[expanded?'collapse':'expand'];
}
$('expand').onclick=()=>{if(screen==='decisions')captureDecisionListPlace();$('detail').classList.toggle('expanded');sizePanels();paintExpand();};
paintExpand();
const panelWidths=new Map();
function panelKey(panel) {
 return ['panelWidth',panel.id,screen,state.project||state.source||currentProject(),panel.id==='detail'?state.taskRef:(state.projectDetail||currentProject())].join(':');
}
// Pane fit uses the stage width, not the viewport, because the sidebar sits outside the stage.
function panelRange() {
 const width=$('stage').getBoundingClientRect().width;
 return {width,min:Math.max(35,420/width*100),max:Math.min(75,(width-480)/width*100)};
}
function sizePanels() {
 const {width,min,max}=panelRange();
 for(const panel of [$('detail'),$('page-detail')]) {
  const key=panelKey(panel);
  if(!panelWidths.has(key)){
   let share=50;try{const saved=Number(localStorage.getItem(key));if(Number.isFinite(saved)&&saved>=35&&saved<=75)share=saved;}catch{}
   panelWidths.set(key,share);
  }
  const value=width<900?100:Math.min(max,Math.max(min,panelWidths.get(key)));
  panel.style.setProperty('--panel-width',value+'%');
  const handle=panel.querySelector('.panel-size');
  handle.setAttribute('aria-valuemin',width<900?'100':min.toFixed(2));handle.setAttribute('aria-valuemax',width<900?'100':max.toFixed(2));
  handle.setAttribute('aria-valuenow',value.toFixed(2));handle.setAttribute('aria-valuetext',Math.round(value)+'%');
 }
 const panel=[$('detail'),$('page-detail')].find(panel=>!panel.hidden);
 $('content-wrap').inert=!!panel&&(width<900||panel.classList.contains('expanded'));
 if(screen==='decisions')paintDecisionList();
 pruneRunHeads();
}
function focusListTarget(back) {
 paintPagePanel();
 if(screen==='tasks' && !$('page-detail').hidden && $('content-wrap').inert){$('priority-title')?.focus({preventScroll:true});return;}
 if(screen==='decisions'){focusDecisionRow();return;}
 const element=back?.element;
 if(element?.isConnected && !element.closest?.('[hidden]')){element.focus({preventScroll:true});return;}
 const matches=[...document.querySelectorAll('#content [data-task]')].filter(node=>node.dataset.task===back?.task);
 const slot=node=>node.closest('[data-graph-goal]')?.dataset.graphGoal||'';
 // The node that opened the detail is the one to take back, not the same Task in another Goal.
 const target=matches.find(node=>back?.goal && slot(node)===back.goal && !node.closest('[hidden]'))
  ||matches.find(node=>node.matches('tr[data-task]') && !node.closest('[hidden]'))
  ||matches.find(node=>!node.closest('[hidden]'))
  ||$('content')?.querySelector('.table-scroll');
 target?.focus({preventScroll:true});
}
function setPanelWidth(panel,value) {
 const {min,max}=panelRange();
 const share=Math.min(max,Math.max(min,value));panelWidths.set(panelKey(panel),share);
 remember(panelKey(panel),String(share));sizePanels();
}
for(const panel of [$('detail'),$('page-detail')]) {
 const handle=panel.querySelector('.panel-size');let drag=null;
 handle.addEventListener('keydown',event=>{
  if(!['ArrowLeft','ArrowRight'].includes(event.key))return;
  event.preventDefault();setPanelWidth(panel,parseFloat(panel.style.getPropertyValue('--panel-width'))+(event.key==='ArrowLeft'?1:-1));
 });
 handle.addEventListener('pointerdown',event=>{
  if(event.button!==0)return;
  event.preventDefault();drag={id:event.pointerId,start:parseFloat(panel.style.getPropertyValue('--panel-width')),x:event.clientX};handle.setPointerCapture(event.pointerId);
 });
 handle.addEventListener('pointermove',event=>{if(drag?.id===event.pointerId)setPanelWidth(panel,drag.start+(drag.x-event.clientX)/panelRange().width*100);});
 handle.addEventListener('pointerup',()=>{drag=null;});
 handle.addEventListener('pointercancel',()=>{if(drag)setPanelWidth(panel,drag.start);drag=null;});
 handle.addEventListener('lostpointercapture',()=>{drag=null;});
}
new ResizeObserver(sizePanels).observe($('stage'));
new MutationObserver(sizePanels).observe($('stage'),{subtree:true,attributes:true,attributeFilter:['hidden','class']});
$('detail-back').onclick=()=>closeTaskDetail();
$('raw').onclick=()=>{const raw=$('raw');raw.setAttribute('aria-pressed',String(raw.getAttribute('aria-pressed')!=='true'));state.logSerial++;state.logBusy=false;state.after=0;$('detail-log').replaceChildren();pruneRunHeads();loadLog();};
function detailTab(tab) {
 state.detailTab=['log','goal','task','decision'].includes(tab)?tab:'log';
 for (const button of document.querySelectorAll('[data-detail-tab]')) {
  const active=button.dataset.detailTab===state.detailTab;
  button.classList.toggle('active',active);button.setAttribute('aria-selected',String(active));button.tabIndex=active?0:-1;
 }
 $('detail-log').hidden=state.detailTab!=='log';$('log-pane').hidden=state.detailTab!=='log';$('raw').hidden=state.detailTab!=='log';
 $('detail-goal').hidden=state.detailTab!=='goal';$('detail-overview').hidden=state.detailTab!=='task';
 $('detail-decisions').hidden=state.detailTab!=='decision';
 if(state.detailTab==='decision'){paintDecisionTab();loadDecisionTab();}
 if(state.detailTab==='goal')loadGoal();
 if(['task','log'].includes(state.detailTab) && state.task && state.taskDirty){state.taskDirty=false;refreshTask(state.serial).catch(fail);}
}
for (const button of document.querySelectorAll('[data-detail-tab]')) button.onclick=()=>{remember('detailTab',button.dataset.detailTab);detailTab(button.dataset.detailTab);};
$('detail').querySelector('nav').addEventListener('keydown',event=>{
  const tabs=[...document.querySelectorAll('[data-detail-tab]')];
  const index=tabs.indexOf(document.activeElement);
  if(index<0||!['ArrowLeft','ArrowRight','Home','End'].includes(event.key))return;
  event.preventDefault();
  const next=event.key==='Home'?0:event.key==='End'?tabs.length-1:(index+(event.key==='ArrowRight'?1:-1)+tabs.length)%tabs.length;
  const button=tabs[next];
  remember('detailTab',button.dataset.detailTab);detailTab(button.dataset.detailTab);button.focus();
});
$('log-copy').onclick=async()=>{
  const panel=state.detailTab==='goal'?$('detail-goal'):state.detailTab==='task'?$('detail-overview'):state.detailTab==='decision'?$('detail-decisions'):$('detail-log');
  try{await navigator.clipboard.writeText(panel?.innerText||'');}catch(error){fail(error);}
};
try {state.detailTab=localStorage.getItem('detailTab')||'log';}catch{}
detailTab(state.detailTab);
function jsonReadError(error,source) {
 const text=String(error.message),name=['SyntaxError','TypeError','AbortError'].includes(error.name)?error.name:'Error';
 // Parser messages may quote private input; only complete known diagnostics are safe verbatim.
 const safe=/^(?:JSON Parse error: |JSON\.parse: )?(?:Unterminated string(?: in JSON)?|Unexpected EOF|Unexpected end of JSON input)(?: at position \d+(?: \(line \d+ column \d+\))?| at line \d+ column \d+ of the JSON data)?$/i.test(text);
 const position=text.match(/(?:at position \d+(?: \(line \d+ column \d+\))?|at line \d+ column \d+ of the JSON data)$/);
 const detail=safe?text:position?.[0]||'';
 return Object.assign(error,{message:name+(detail?' · '+detail:''),jsonSource:source});
}
function get(path,format='json') {
 const id=++readID, controller=new AbortController(), origin=addressKey;
 const jsonSource=format==='json'?'GET '+new URL(path,location.href).pathname:'';
 const cancelled=()=>Object.assign(new Error(t('읽기 취소')),{cancelled:true});
 // Finish locally even if a transport delivers its body after abort.
 const stopped=new Promise((_,reject)=>controller.signal.addEventListener('abort',()=>reject(cancelled()),{once:true}));
 const result=(async()=>{
  const response=await fetch(path,{cache:'no-store',signal:controller.signal});
  if(!response.ok)throw new Error(`${response.status}: ${await response.text()}`);
  try{return await response[format]();}
  catch(error){throw jsonSource?jsonReadError(error,jsonSource):error;}
 })();
 const promise=Promise.race([result,stopped]).then(data=>{
  if(origin===addressKey && !controller.signal.aborted){areaReadVersions.delete(path);clearAreaError(path);}
  return data;
 },error=>{
  if(controller.signal.aborted)throw cancelled();
  // The caller may wait for sibling reads before reporting this failure.
  const readVersion=areaReadVersions.get(path)??Symbol();areaReadVersions.set(path,readVersion);
  throw Object.assign(error,{address:origin,readPath:path,readVersion});
 }).finally(()=>liveReads.delete(id));
 liveReads.set(id,{address:origin,controller,promise});return promise;
}
