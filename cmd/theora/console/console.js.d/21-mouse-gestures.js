let mouseGesture=null,mouseTail=null,mouseEpoch=0;
function clearMouseCandidate() {
 const g=mouseGesture;mouseGesture=null;
 if(!g)return;
 g.watch.disconnect();
 if(g.target.hasPointerCapture(g.id))g.target.releasePointerCapture(g.id);
}
function cancelMouseGesture() {
 ++mouseEpoch;clearMouseCandidate();
}
function resetMouseInput() {
 mouseTail=null;cancelMouseGesture();
}
function mouseScrollBox(target) {
 for(let node=target;node;node=node.parentElement) {
  if(['auto','scroll'].includes(getComputedStyle(node).overflowY) && node.scrollHeight>node.clientHeight)return node;
 }
 return null;
}
function mouseNativeTarget(target) {
 if(String(window.getSelection()||''))return true;
 if(target.closest('input,textarea,select,[contenteditable],a[href],img,image,[role="img"]'))return true;
 // App titlebar regions belong to the host, including their noninteractive descendants.
 for(let node=target;node;node=node.parentElement) {
  const region=getComputedStyle(node).getPropertyValue('app-region')||getComputedStyle(node).getPropertyValue('-webkit-app-region');
  if(region==='no-drag')return false;
  if(region==='drag')return true;
 }
 return false;
}
function mouseCandidateValid(g) {
 return g.target.isConnected && (!g.box || g.box.isConnected) && g.address===location.href && g.navigation===state.navigation;
}
function sampleMouse(g,event) {
 const dx=event.clientX-g.x,dy=event.clientY-g.y;
 if(Math.hypot(dx,dy)<6 || Math.abs(dx)===Math.abs(dy))return;
 const direction=Math.abs(dx)>Math.abs(dy)?(dx<0?'L':'R'):(dy<0?'U':'D');
 if(!g.sequence.endsWith(direction))g.sequence+=direction;
 g.x=event.clientX;g.y=event.clientY;
}
async function runMouseAction(action,g,epoch) {
 if(action==='back' || action==='forward') {
  if(!await leaveSettings() || epoch!==mouseEpoch || !mouseCandidateValid(g))return;
  history[action]();
 }else if(g.box?.isConnected) {
  g.box.scrollTop=action==='top'?0:Math.max(0,g.box.scrollHeight-g.box.clientHeight);
  // Native scroll events update the existing reading/follow owners; no synthetic reading state.
 }
}
gesturePreferences.subscribe(resetMouseInput);
document.addEventListener('pointerdown',event=>{
 resetMouseInput();
 if(!gesturePreferences.read().enabled || event.pointerType!=='mouse' || event.button!==2 || event.buttons!==2)return;
 if(mouseNativeTarget(event.target))return;
 const g={id:event.pointerId,target:event.target,box:mouseScrollBox(event.target),address:location.href,navigation:state.navigation,x:event.clientX,y:event.clientY,sequence:''};
 g.watch=new MutationObserver(records=>{
  if(mouseGesture!==g)return;
  const removed=records.some(record=>[...record.removedNodes].some(node=>node.contains(g.target) || g.box && node.contains(g.box)));
  if(removed || !mouseCandidateValid(g))cancelMouseGesture();
 });
 g.watch.observe(document.body,{childList:true,subtree:true});
 mouseGesture=g;mouseTail={id:g.id,menu:true,aux:true};
 g.target.setPointerCapture(g.id);
},true);
document.addEventListener('pointermove',event=>{
 const g=mouseGesture;if(!g || event.pointerId!==g.id)return;
 if(event.buttons!==2 || !mouseCandidateValid(g)){resetMouseInput();return;}
 sampleMouse(g,event);event.preventDefault();
},true);
document.addEventListener('pointerup',event=>{
 const g=mouseGesture;if(!g || event.pointerId!==g.id)return;
 if(event.button!==2 || event.buttons!==0 || !mouseCandidateValid(g)){resetMouseInput();return;}
 sampleMouse(g,event);
 const action=gesturePreferences.read().bindings.find(binding=>binding.sequence===g.sequence)?.action;
 clearMouseCandidate();
 if(action)void runMouseAction(action,g,mouseEpoch).catch(fail);
},true);
function mouseTailEvent(event) {
 return mouseTail && event.button===2 && (!event.pointerType || event.pointerType==='mouse') && (event.pointerId===undefined || event.pointerId===mouseTail.id);
}
document.addEventListener('contextmenu',event=>{
 if(!mouseTailEvent(event) || !mouseTail.menu)return;
 event.preventDefault();mouseTail.menu=false;
},true);
document.addEventListener('auxclick',event=>{
 if(!mouseTailEvent(event) || !mouseTail.aux)return;
 event.preventDefault();event.stopPropagation();mouseTail.aux=false;
},true);
document.addEventListener('pointercancel',event=>{if(mouseGesture?.id===event.pointerId)resetMouseInput();},true);
document.addEventListener('lostpointercapture',event=>{if(mouseGesture?.id===event.pointerId)resetMouseInput();},true);
document.addEventListener('keydown',event=>{
 if(['Escape','ContextMenu','F10'].includes(event.key))resetMouseInput();
},true);
window.addEventListener('blur',resetMouseInput);
window.addEventListener('popstate',cancelMouseGesture);
window.addEventListener('hashchange',cancelMouseGesture);
document.addEventListener('visibilitychange',()=>{if(document.hidden)resetMouseInput();});
