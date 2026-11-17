function focusKeys(node) {
 return node.getAttributeNames().filter(name=>name==='id' || name==='href' && node.tagName==='A' || name.startsWith('data-') && !['data-tip','data-used','data-sort-value'].includes(name)).map(name=>[name,node.getAttribute(name)]);
}
function focusPeers(box,tag,firstClass) {
 return [...box.querySelectorAll(tag)].filter(node=>(node.getAttribute('class')||'').trim().split(/\s+/)[0]===firstClass);
}
function focusPath(box,active) {
 const nodes=[];
 for(let node=active;node!==box;node=node.parentElement)nodes.unshift(node);
 const path=nodes.map(node=>({node,tag:node.tagName,keys:focusKeys(node)})).filter(step=>step.keys.length || step.node===active);
 const firstClass=(active.getAttribute('class')||'').trim().split(/\s+/)[0];
 const ordinals=[box,...path.slice(0,-1).map(step=>step.node)].map(root=>focusPeers(root,active.tagName,firstClass).indexOf(active));
 return {path,firstClass,ordinals};
}
function focusTargets(box,{path,firstClass,ordinals}) {
 let root=box,matched=-1,target=null;
 const ancestors=[];
 for(const [index,step] of path.entries()) {
  const nodes=[...root.querySelectorAll(step.tag)];
  // Only names present in the freshly painted range can identify its elements.
  const keys=step.keys.filter(([name])=>nodes.some(node=>node.hasAttribute(name)));
  const last=index===path.length-1;
  if(!keys.length) {
   if(last)target=focusPeers(root,step.tag,firstClass)[ordinals[matched+1]];
   continue;
  }
  const found=nodes.filter(node=>keys.every(([name,value])=>node.getAttribute(name)===value)).sort((a,b)=>focusKeys(a).length-focusKeys(b).length)[0];
  if(!found)break;
  if(last)target=found;
  else {ancestors.unshift(found);root=found;matched=index;}
 }
 return [target,...ancestors];
}
// Identity selection must not measure an unregistered or not-yet-rendered WA host.
function focusCandidate(node) {
 if(!node?.isConnected || node.closest('[hidden],[inert]') || node.disabled || node.hasAttribute('disabled'))return false;
 if(!node.hasAttribute('tabindex') && !node.matches('a[href],button,wa-button,input,wa-input,select,wa-select,textarea,wa-textarea,wa-tab,summary'))return false;
 return !node.matches('button,wa-button,input,wa-input,select,wa-select,textarea,wa-textarea') || !node.closest('fieldset[disabled]');
}
function focusReady(node) {
 return focusCandidate(node) && node.checkVisibility({visibilityProperty:true});
}
function focusActive() {
 let node=document.activeElement;
 while(node?.shadowRoot?.activeElement)node=node.shadowRoot.activeElement;
 return node;
}
function focusConcealed(node) {
 for(let parent=node;parent;parent=parent.parentElement) {
  const style=getComputedStyle(parent);
  if(style.display==='none' || style.contentVisibility==='hidden' || ['hidden','collapse'].includes(style.visibility))return true;
  if(parent!==node && parent.tagName==='DETAILS' && !parent.open) {
   const summary=[...parent.children].find(child=>child.tagName==='SUMMARY');
   if(!summary?.contains(node))return true;
  }
 }
 return false;
}
// Pending restoration and the synchronous paint stack have different lifetimes.
let focusPending=null,focusPainting=null;
function restoreFocus(intent,{first,others=[]}) {
 const {box,saved}=intent;
 const candidates=[first?.(),...focusTargets(box,saved),...others.map(other=>typeof other==='function'?other():document.querySelector(other))];
 const target=candidates.find(node=>focusCandidate(node) && (node.tagName.startsWith('WA-') || focusReady(node)));
 if(!target || document.hidden || box.closest('[hidden],[inert]')){intent.cancel();return;}
 intent.target=target;
 // A nested paint can choose a newer identity. Preserve it if an enclosing paint
 // subsequently replaces that subtree again, rather than resurrecting its old key.
 for(let parent=intent.parent;parent;parent=parent.parent)if(parent.box.contains(target)) {
  parent.saved=focusPath(parent.box,target);parent.options={others:parent.options.others};parent.nested=intent;
 }
 if(!target.tagName.startsWith('WA-')){intent.cancel();target.focus({preventScroll:true});intent.restored=true;return;}
 const baseline=focusActive(),controller=new AbortController();
 const observer=new MutationObserver(records=>{
  const concealed=records.some(record=>record.target.contains(target)) && focusConcealed(target);
  if(!intent.valid() || concealed)intent.cancel();
 });
 const cancel=intent.cancel;
 intent.cancel=()=>{observer.disconnect();controller.abort();cancel();};
 intent.valid=()=>focusPending===intent && !document.hidden && box.isConnected && focusCandidate(target) && focusActive()===baseline;
 const listen=(root,type,handler)=>root.addEventListener(type,handler,{capture:true,signal:controller.signal});
 listen(document,'focusin',intent.cancel);listen(document,'focusout',intent.cancel);
 listen(window,'blur',intent.cancel);
 listen(document,'visibilitychange',()=>{if(document.hidden)intent.cancel();});
 // Display can depend on any ancestor attribute (including details.open), or
 // on moving the target out of a summary. Observe state, never render dimensions.
 observer.observe(document.body,{subtree:true,childList:true,attributes:true});
 observer.observe(document.documentElement,{attributes:true});
 const result=(async()=>{
  await customElements.whenDefined(target.tagName.toLowerCase());
  if(!intent.valid())return;
  await target.updateComplete;
  if(!intent.valid())return;
  // Some WA controls focus their host (e.g. wa-tab); only their public focus()
  // contract is used. A shadowRoot alone says nothing about render readiness.
  if(!focusReady(target)){intent.cancel();return;}
  intent.cancel();target.focus({preventScroll:true});intent.restored=true;
 })().finally(()=>intent.cancel());
 result.catch(fail);
 return result;
}
function keepFocus(box,paint,options={}) {
 const previous=focusPending,parent=focusPainting,active=document.activeElement;
 let source=active && active!==box && box.contains(active)?active:null;
 if(!source && previous?.valid()) {
  const pending=previous.painting?focusTargets(previous.box,previous.saved).find(focusCandidate):previous.target;
  if(pending && pending!==box && box.contains(pending))source=pending;
 }
 const saved=source?focusPath(box,source):null,before=focusActive();
 const intent=saved?{box,saved,target:source,options,parent,painting:true}:null;
 if(intent) {
  previous?.cancel();focusPending=intent;
  intent.cancel=()=>{if(focusPending===intent)focusPending=null;};
  intent.valid=()=>focusPending===intent;
 }
 if(intent)focusPainting=intent;
 try {paint();}catch(error){focusPending?.cancel();throw error;}
 finally {focusPainting=parent;if(intent)intent.painting=false;}
 if(!intent)return;
 // A newer nested intent owns a surviving target. Otherwise use the identity it
 // handed to this paint, resolving it against the final DOM only once.
 if(focusPending!==intent) {
  const nested=focusPending || intent.nested;
  if(!nested || nested.target.isConnected || !focusPending && !nested.restored)return;
  focusPending?.cancel();focusPending=intent;
 }
 const after=focusActive();
 if(after!==before && document.activeElement!==document.body){intent.cancel();return;}
 return restoreFocus(intent,intent.options);
}
