// Touch swipes must scroll, so only the order handle starts a touch reorder (§18.9).
const dragKinds=[
 {handle:'[data-priority-goal]',touch:'[data-priority-goal] .order-handle',skip:'button,a,input,label',item:'[data-priority-item]',list:'.priority-list',drop:priorityDropped},
 {handle:'tr[data-role-row]',touch:'tr[data-role-row] .order-handle',skip:'button,a,input,label,.model-menu,.effort-control',item:'tr[data-role-row]',list:'tbody[data-role]',drop:roleDropped},
 {handle:'.provider-table tr[data-account]',touch:'.provider-table tr[data-account] .order-handle',skip:'button,wa-button,a,input,label',item:'tr[data-account]',list:'tbody',drop:accountDropped},
];
let dragPointer=null;
document.addEventListener('pointerdown',event=>{
 const touch=event.pointerType==='touch';
 const kind=dragKinds.find(kind=>event.target.closest(touch?kind.touch:kind.handle));
 if(!kind || event.button!==0 || state.dragging || (!touch && !event.target.closest(kind.touch) && event.target.closest(kind.skip)))return;
 const line=event.target.closest(touch?kind.touch:kind.handle), entry=line.closest(kind.item), list=entry.closest(kind.list);
 if(entry.matches('tr[data-account]') && !accountOrderable(entry.closest('table')))return;
 if(entry.matches('tr[data-role-row]') && !roleOrderable())return;
 if(entry.matches('[data-priority-goal]') && !priorityOrderable(list))return;
 dragPointer={kind,id:event.pointerId,line,entry,list,x:event.clientX,y:event.clientY,order:[...list.querySelectorAll(kind.item)]};
});
document.addEventListener('pointermove',event=>{
 const d=dragPointer;
 if(!d || d.id!==event.pointerId)return;
 if(event.clientX<0 || event.clientY<0 || event.clientX>window.innerWidth || event.clientY>window.innerHeight){finishDrag(true);return;}
 if(!state.dragging) {
  if(Math.hypot(event.clientX-d.x,event.clientY-d.y)<6)return;
  closeMenus();
  const rect=d.entry.getBoundingClientRect();
  d.offsetX=d.x-rect.left;d.offsetY=d.y-rect.top;
  d.ghost=dragGhost(d.entry);d.ghost.setAttribute('aria-hidden','true');
  Object.assign(d.ghost.style,{position:'fixed',pointerEvents:'none',left:'0',top:'0',width:rect.width+'px'});
  document.body.append(d.ghost);
  d.entry.style.height=rect.height+'px';d.entry.classList.add('drag-placeholder');
  // Re-inserting the row drops capture held by it or its handle, so the list that stays put holds it.
  state.dragging=d;d.list.setPointerCapture(event.pointerId);
 }
 event.preventDefault();
 d.ghost.style.transform=`translate(${event.clientX-d.offsetX}px, ${event.clientY-d.offsetY}px)`;
 moveDragPlaceholder(d,event.clientX,event.clientY);
});
// A table row only renders inside a table, so its ghost is a one-row table with the source cell widths.
function dragGhost(entry) {
 const ghost=entry.cloneNode(true);
 if(entry.tagName!=='TR'){ghost.className='drag-ghost';return ghost;}
 [...ghost.children].forEach((cell,i)=>{cell.style.width=entry.children[i].getBoundingClientRect().width+'px';});
 const table=document.createElement('table');table.className='settings-table drag-ghost';table.append(ghost);
 return table;
}
function moveDragPlaceholder(d,x,y) {
 const list=d.list, rect=list.getBoundingClientRect(), row=d.entry.matches('tr[data-account],tr[data-role-row],[data-priority-goal]');
 if(row)d.valid=false;
 if(x<rect.left || x>rect.right || y<rect.top || y>rect.bottom)return;
 const items=[...list.querySelectorAll(d.kind.item)], others=items.filter(item=>item!==d.entry);
 if(row) {
  d.valid=items.some(item=>{const r=item.getBoundingClientRect();return x>=r.left && x<=r.right && y>=r.top && y<=r.bottom;});
  if(!d.valid)return;
 }
 const next=others.find(item=>{const r=item.getBoundingClientRect();return y<r.top+r.height/2;})||null;
 if(d.entry.nextElementSibling===next)return;
 const before=new Map(items.map(item=>[item,item.getBoundingClientRect().top]));
 for(const item of items){item.style.transition='none';item.style.transform='';}
 list.insertBefore(d.entry,next);
 for(const item of others) {
  const delta=before.get(item)-item.getBoundingClientRect().top;
  item.style.transform=`translateY(${delta}px)`;
  item.getBoundingClientRect();
  requestAnimationFrame(()=>{item.style.transition='transform .12s';item.style.transform='';});
 }
}
function finishDrag(cancel=false,discard=false) {
 const d=dragPointer;dragPointer=null;
 if(!d || !state.dragging)return;
 cancel=cancel || d.valid===false;
 state.dragged=!cancel;
 const list=d.list;
 if(cancel)for(const entry of d.order)list.append(entry);
 d.ghost.remove();d.entry.classList.remove('drag-placeholder');d.entry.style.height='';
 for(const entry of d.order){entry.style.transform='';entry.style.transition='';}
 if(d.list.hasPointerCapture(d.id))d.list.releasePointerCapture(d.id);
 state.dragging=null;
 const changed=!cancel && d.order.some((entry,index)=>list.querySelectorAll(d.kind.item)[index]!==entry);
 d.kind.drop(d,changed,discard);
 // A settings read that arrived mid-drag was deferred (view keeps settingsDirty); apply it now.
 if(!changed && !discard && state.settingsDirty)refresh();
}
