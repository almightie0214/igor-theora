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
function focusReady(node) {
 if(!node?.isConnected || node.closest('[hidden]'))return false;
 if(!node.hasAttribute('tabindex') && !node.matches('a[href],button,wa-button,input,wa-input,select,wa-select,textarea,wa-textarea,summary'))return false;
 return !node.matches('button,wa-button,input,wa-input,select,wa-select,textarea,wa-textarea,fieldset') || !node.disabled && !node.hasAttribute('disabled') && !node.closest('fieldset[disabled]');
}
function keepFocus(box,paint,{first,others=[]}={}) {
 const active=document.activeElement, saved=active && active!==box && box.contains(active)?focusPath(box,active):null;
 paint();
 if(!saved || box.closest('[hidden]'))return;
 const candidates=[first?.(),...focusTargets(box,saved),...others.map(other=>typeof other==='function'?other():document.querySelector(other))];
 candidates.find(focusReady)?.focus({preventScroll:true});
}
