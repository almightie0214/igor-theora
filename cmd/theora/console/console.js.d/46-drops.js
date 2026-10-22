function roleDropped(d,changed,discard) {
 if(changed) {
  const name=d.list.dataset.role, order=[...d.list.querySelectorAll('tr[data-role-row]')].map(row=>Number(row.dataset.roleRow)), base=roleArray(name);
  roleEdit(name,entries=>{entries.length=0;entries.push(...order.map(at=>base[at]));});
 }
 if(discard)return;
 if(state.modelsPaint){state.modelsPaint=false;fillModelChoices();}
 if(state.rolesPaint){state.rolesPaint=false;for(const name of V.roleTableOrder)paintRole(name);}
 if(state.saveQueue.size){clearTimeout(state.saveTimer);state.saveTimer=setTimeout(()=>{state.saveTimer=null;flushSettings();},500);}
}
// The server rejects anything but a permutation of the provider's keys.
// Saves run one at a time and only the latest order per provider is sent, so a quick second move cannot be overtaken.
const accountOrders=new Map();
let accountOrderBusy=false;
async function accountDropped(d,changed) {
 if(!changed)return;
 accountOrders.set(d.entry.dataset.provider,[...d.list.querySelectorAll('tr[data-account]')].map(row=>row.dataset.account));
 if(accountOrderBusy)return;
 accountOrderBusy=true;
 try {
  while(accountOrders.size) {
   const [provider,accounts]=accountOrders.entries().next().value;
   accountOrders.delete(provider);
   await post('/provider/order',{provider,accounts});
  }
 } catch(error){accountOrders.clear();fail(error);}
 finally{accountOrderBusy=false;}
 await refresh(true);
}
document.addEventListener('pointerup',event=>{
 if(dragPointer?.id!==event.pointerId)return;
 if(state.dragging && dragPointer.entry.matches('tr[data-account],[data-priority-goal]'))moveDragPlaceholder(dragPointer,event.clientX,event.clientY);
 finishDrag();
});
document.addEventListener('pointercancel',event=>{if(dragPointer?.id===event.pointerId)finishDrag(true);});
document.addEventListener('lostpointercapture',event=>{
 const d=dragPointer;
 // A child's implicit capture can move to our handle; only losing the handle's ownership cancels (§18.9).
 if(d?.id===event.pointerId && !d.line.hasPointerCapture(d.id))finishDrag(true);
});
document.addEventListener('pointerout',event=>{if(!event.relatedTarget)finishDrag(true);});
window.addEventListener('blur',()=>finishDrag(true));
const loginMark=(data,provider)=>({provider,keys:data.accounts.filter(a=>a.provider===provider).map(a=>a.key),error:JSON.stringify(data.login_error)});
function loginDone(data) {
 const pending=state.loginPending;
 return data.accounts.some(a=>a.provider===pending.provider && !pending.keys.includes(a.key)) ||
  (data.login_error?.provider===pending.provider && JSON.stringify(data.login_error)!==pending.error);
}
