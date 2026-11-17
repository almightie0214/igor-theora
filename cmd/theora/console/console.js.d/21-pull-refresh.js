let pullCandidate=null,pullRequest=null;
const pullState=document.createElement('wa-callout');
pullState.setAttribute('variant','neutral');pullState.setAttribute('appearance','plain');
pullState.className='pull-refresh-state';pullState.hidden=true;pullState.setAttribute('role','status');
$('stage').append(pullState);
function paintPullState(phase) {
 if(pullState.dataset.phase===phase && !pullState.hidden)return;
 pullState.dataset.phase=phase;pullState.hidden=false;
 const label=phase==='busy'?t('새로고침 중'):phase==='ready'?t('놓으면 새로고침'):t('당겨서 새로고침');
 pullState.innerHTML='<wa-icon slot="icon" class="'+(phase==='busy'?'refreshing':'')+'" name="'+(phase==='busy'?'spinner':phase==='ready'?'refresh':'down')+'" aria-hidden="true"></wa-icon><span>'+V.esc(label)+'</span>';
}
function clearPullCandidate() {
 pullCandidate?.watch.disconnect();pullCandidate=null;
 if(!pullRequest)pullState.hidden=true;
}
function cancelPullRefresh() {
 clearPullCandidate();pullRequest?.abort();pullState.hidden=true;
}
function pullSurfaceOpen() {
 return !!document.querySelector('dialog[open],wa-dialog[open],wa-popover[open],wa-select[open],[popover]:popover-open') || !$('inbox').hidden || !!$('quota-menu')?.open;
}
function pullEnvironment() {
 return window.innerWidth<689 && touchLayout.matches && !document.hidden && !document.body.inert && (window.visualViewport?.scale??1)===1;
}
function pullEditable(node) {
 return !!node?.closest('input,wa-input,textarea,wa-textarea,select,wa-select,[contenteditable]');
}
function pullPath(target) {
 const path=[];
 for(let node=target;node;node=node.parentElement){
  path.push(node);if(node===$('stage'))return path;
 }
 return [];
}
function pullPathValid(g) {
 return g.path.length>0 && g.path[0].checkVisibility() && g.path.every((node,i)=>node.isConnected && !node.inert && !node.hidden && getComputedStyle(node).display!=='none' && node.scrollTop<=0 && (i===g.path.length-1 || node.parentElement===g.path[i+1]));
}
function pullCandidateValid(g) {
 return pullEnvironment() && g.address===location.href && g.navigation===state.navigation && !pullSurfaceOpen() && !pullEditable(document.activeElement) && pullPathValid(g);
}
function samplePull(g,touch) {
 const dx=touch.clientX-g.x,dy=touch.clientY-g.y;
 if(!g.owned){
  if(Math.hypot(dx,dy)<6 || Math.abs(dx)===Math.abs(dy))return true;
  if(dy<=0 || dy<=Math.abs(dx))return false;
  g.owned=true;
 }
 g.distance=dy;paintPullState(dy>=88?'ready':'pull');return true;
}
async function reloadFromPull(g) {
 const request=new AbortController();pullRequest=request;paintPullState('busy');
 const current=()=>g.address===location.href && g.navigation===state.navigation && !document.hidden;
 try {
  await leavePage({id:'pull-refresh-confirm',title:t('새로고침'),note:t('새로고침하면 작성 중인 내용이 사라질 수 있습니다. 계속할까요?'),confirm:t('새로고침'),signal:request.signal,current,commit:()=>location.reload()});
 }finally{if(pullRequest===request){pullRequest=null;pullState.hidden=true;}}
}
document.addEventListener('touchstart',event=>{
 // A second contact ends this input, rather than becoming a new first finger.
 if(pullCandidate){cancelPullRefresh();return;}
 if(pullRequest || state.languageBusy || !pullEnvironment() || event.touches.length!==1 || !event.cancelable || pullSurfaceOpen() || pullEditable(document.activeElement))return;
 const target=event.target;
 if(String(window.getSelection()||'') || target.closest('input,wa-input,textarea,wa-textarea,select,wa-select,button,wa-button,a[href],label,summary,[contenteditable],iframe,img,image,[role="img"],[role="slider"],[role="button"],[role="separator"],.design-file,.design-photo-viewer,.order-handle,.panel-size,.column-size,[draggable="true"]'))return;
 const touch=event.touches[0],g={path:pullPath(target),id:touch.identifier,x:touch.clientX,y:touch.clientY,distance:0,owned:false,address:location.href,navigation:state.navigation};
 if(!pullCandidateValid(g))return;
 g.watch=new MutationObserver(records=>{
  if(pullCandidate!==g)return;
  const removed=records.some(record=>[...record.removedNodes].some(node=>g.path.some(part=>node.contains(part))));
  if(removed || !pullCandidateValid(g))cancelPullRefresh();
 });
 pullCandidate=g;g.watch.observe(document.body,{childList:true,subtree:true,attributes:true,attributeFilter:['hidden','inert','open','class','style']});
}, {capture:true,passive:true});
document.addEventListener('touchmove',event=>{
 const g=pullCandidate;if(!g)return;
 const touch=[...event.touches].find(touch=>touch.identifier===g.id);
 if(event.touches.length!==1 || !touch || !event.cancelable || !pullCandidateValid(g) || !samplePull(g,touch)){cancelPullRefresh();return;}
 if(g.owned)event.preventDefault();
}, {capture:true,passive:false});
document.addEventListener('touchend',event=>{
 const g=pullCandidate;if(!g)return;
 const touch=[...event.changedTouches].find(touch=>touch.identifier===g.id);
 const ready=event.touches.length===0 && touch && pullCandidateValid(g) && samplePull(g,touch) && g.owned && g.distance>=88;
 clearPullCandidate();if(ready)void reloadFromPull(g).catch(fail);
},true);
document.addEventListener('touchcancel',cancelPullRefresh,true);
document.addEventListener('scroll',()=>{if(pullCandidate && !pullCandidateValid(pullCandidate))cancelPullRefresh();},true);
for(const type of ['toggle','wa-show'])document.addEventListener(type,()=>{if(pullCandidate && pullSurfaceOpen())cancelPullRefresh();},true);
document.addEventListener('focusin',()=>{if(pullCandidate && pullEditable(document.activeElement))cancelPullRefresh();},true);
document.addEventListener('visibilitychange',()=>{if(document.hidden)cancelPullRefresh();});
window.addEventListener('blur',cancelPullRefresh);
window.addEventListener('popstate',cancelPullRefresh);
window.addEventListener('hashchange',cancelPullRefresh);
window.addEventListener('resize',cancelPullRefresh);
window.visualViewport?.addEventListener('resize',cancelPullRefresh);
window.visualViewport?.addEventListener('scroll',cancelPullRefresh);
touchLayout.addEventListener('change',cancelPullRefresh);
