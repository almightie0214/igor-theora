let mouseGesture=null,mouseTail=null,mouseEpoch=0,mouseRecording=null;
function mouseStrokeValue(g) {
 return {sequence:g.stroke.sequence,points:g.stroke.points.map(point=>({...point}))};
}
function openMouseRecording(target,callbacks) {
 mouseRecording?.close();resetMouseInput();
 const recording={target,callbacks,close:()=>{
  if(mouseRecording!==recording)return;
  resetMouseInput();recording.watch.disconnect();mouseRecording=null;
 }};
 recording.watch=new MutationObserver(records=>{
  if(!target.isConnected || records.some(record=>[...record.removedNodes].some(node=>node.contains(target))))recording.close();
 });
 recording.watch.observe(document.body,{childList:true,subtree:true});
 mouseRecording=recording;
 return recording.close;
}
function clearMouseCandidate() {
 const g=mouseGesture;mouseGesture=null;
 if(!g)return;
 g.watch.disconnect();g.feedback?.remove();
 if(g.target.hasPointerCapture(g.id))g.target.releasePointerCapture(g.id);
}
function cancelMouseGesture() {
 const g=mouseGesture;++mouseEpoch;clearMouseCandidate();
 if(g?.recording===mouseRecording)g?.recording?.callbacks.cancel?.();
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
 return g.target.isConnected && (!g.box || g.box.isConnected) && (!g.recording || g.recording===mouseRecording && g.recording.target.isConnected && g.recording.target.contains(g.target)) && g.address===location.href && g.navigation===state.navigation;
}
function mouseAction(g) {
 const action=gesturePreferences.read().bindings.find(binding=>binding.sequence===g.stroke.sequence)?.action;
 return {action,available:!!action && (!['top','bottom'].includes(action) || !!g.box?.isConnected)};
}
function sampleMouse(g,event) {
 G.sampleStroke(g.stroke,event);
 if(g.recording){
  if(g.recording===mouseRecording)g.recording.callbacks.progress?.(mouseStrokeValue(g));
  return;
 }
 if(!g.stroke.sequence)return;
 if(!g.feedback){
  g.feedback=document.createElement('div');g.feedback.id='mouse-feedback';g.feedback.setAttribute('popover','manual');
  g.feedback.innerHTML='<svg aria-hidden="true"><polyline></polyline></svg><div class="mouse-feedback-note" role="status"></div>';
  document.body.append(g.feedback);g.feedback.showPopover();
 }
 g.feedback.querySelector('polyline').setAttribute('points',g.stroke.points.map(point=>point.x+','+point.y).join(' '));
 const {action,available}=mouseAction(g),note=g.feedback.querySelector('[role="status"]');
 const label=!action?t('연결된 기능 없음'):!available?t('스크롤 대상 없음'):t('놓으면: {0}',V.gestureActionNames[action]);
 note.textContent=V.gestureArrows(g.stroke.sequence)+' · '+label;
 V.placeSurface(note,{isConnected:true,getBoundingClientRect:()=>({top:event.clientY-16,bottom:event.clientY+16,right:event.clientX+16})});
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
 if(event.pointerType!=='mouse' || event.button!==2 || event.buttons!==2)return;
 if(mouseRecording?!mouseRecording.target.contains(event.target):!gesturePreferences.read().enabled || mouseNativeTarget(event.target))return;
 const g={id:event.pointerId,target:event.target,box:mouseRecording?null:mouseScrollBox(event.target),address:location.href,navigation:state.navigation,stroke:G.startStroke(event),recording:mouseRecording};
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
 if(mouseGesture!==g)return;
 const {action,available}=mouseAction(g);
 clearMouseCandidate();
 if(g.recording){
  if(g.recording===mouseRecording){
   if(g.stroke.sequence)g.recording.callbacks.complete?.(mouseStrokeValue(g));
   else g.recording.callbacks.cancel?.();
  }
 }else if(available)void runMouseAction(action,g,mouseEpoch).catch(fail);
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
 if(event.key==='Escape' && mouseGesture?.recording){event.preventDefault();event.stopPropagation();}
 if(['Escape','ContextMenu','F10'].includes(event.key))resetMouseInput();
},true);
window.addEventListener('blur',resetMouseInput);
window.addEventListener('popstate',cancelMouseGesture);
window.addEventListener('hashchange',cancelMouseGesture);
document.addEventListener('visibilitychange',()=>{if(document.hidden)resetMouseInput();});
