export function dialogShell({title,note='',body='',cancel=t('취소'),confirm='',cancelAction='dialog-cancel',confirmAction='dialog-confirm'}) {
 const ok=confirm?`<wa-button type="button" variant="brand" appearance="accent" class="btn-accent" data-action="${esc(confirmAction)}">${esc(confirm)}</wa-button>`:'';
 return `<h2>${esc(title)}</h2>${note?`<p class="dialog-note">${esc(note)}</p>`:''}<div class="dialog-body">${body}</div><div class="dialog-actions"><wa-button type="button" variant="neutral" appearance="outlined" data-action="${esc(cancelAction)}">${esc(cancel)}</wa-button>${ok}</div>`;
}
export function placeSurface(surface,opener,before=null) {
 surface.surfaceAnchor=opener;
 if(!opener?.isConnected)return;
 const scrollTop=surface.scrollTop,scrollLeft=surface.scrollLeft;
 const list=surface.dataset.place==='right'?surface.querySelector('[role=listbox]'):null,listTop=list?.scrollTop;
 const doc=surface.ownerDocument,win=doc.defaultView,root=doc.documentElement;
 const style=win?.getComputedStyle?.(root)||root.style;
 const number=name=>parseFloat(style.getPropertyValue(name))||0;
 const left=number('--view-left')+number('--safe-left')+8,top=number('--view-top')+number('--safe-top')+8;
 const right=number('--view-left')+(number('--view-width')||win.innerWidth||root.clientWidth)-number('--safe-right')-8;
 const edge=number('--view-top')+(number('--view-height')||win.innerHeight||root.clientHeight)-number('--safe-bottom')-8;
 const bottom=before?.checkVisibility()?Math.min(edge,before.getBoundingClientRect().top-8):edge;
 const menu=surface.dataset.place==='right'?opener:surface;
 const entry=menu.hasAttribute('data-reserve')?menu.closest('.design-input'):null;
 const row=entry?.querySelector('.design-compose-row');
 surface.style.right='auto';surface.style.bottom='auto';
 if(row){
  // Both surfaces derive their bounds from the same entry, not each other's last placement.
  const scale=Math.min(1,Math.max(0,right-left-12)/(280+288)),setting=280*scale,models=288*scale;
  const end=Math.min(bottom,row.getBoundingClientRect().top-8);
  surface.style.setProperty('--model-surface-width',(surface===menu?setting:models)+'px');
  surface.style.setProperty('--surface-room',Math.max(0,end-top)+'px');
  const anchor=entry.querySelector('#design-model').getBoundingClientRect(),box=surface.getBoundingClientRect();
  const start=Math.max(left,Math.min(anchor.right-setting,right-setting-12-models));
  surface.style.left=(surface===menu?start:start+setting+12)+'px';
  surface.style.top=(end-box.height)+'px';
 }else{
  surface.style.setProperty('--surface-room',Math.max(0,bottom-top)+'px');
  const r=opener.getBoundingClientRect(),box=surface.getBoundingClientRect();
  if(surface.dataset.place==='right'){
   surface.style.left=Math.max(left,Math.min(r.right+8,right-box.width))+'px';
   surface.style.top=Math.max(top,Math.min(r.top,bottom-box.height))+'px';
  }else{
   const below=Math.max(0,bottom-Math.max(top,r.bottom+4)),above=Math.max(0,Math.min(bottom,r.top-4)-top);
   const down=surface.dataset.place==='above'?!(box.height<=above||above>below):box.height<=below||below>=above;
   surface.style.setProperty('--surface-room',Math.max(0,down?below:above)+'px');
   const reserve=Math.max(0,parseFloat(surface.dataset.reserve)||0);
   surface.style.left=Math.max(left,Math.min(r.right-box.width,right-box.width-reserve))+'px';
   surface.style.top=Math.max(top,Math.min(down?r.bottom+4:r.top-4-Math.min(box.height,above),bottom-Math.min(box.height,down?below:above)))+'px';
  }
 }
 // Measuring with more room may clamp the scroll offset; restore only after the final limits and position are in place.
 surface.scrollTop=scrollTop;surface.scrollLeft=scrollLeft;if(list)list.scrollTop=listTop;
}
export function bindTips(doc) {
 const win=doc.defaultView;
 if(!win?.MutationObserver)return;
 const tip=doc.createElement('wa-tooltip');tip.id='control-tip';tip.className='control-tip';tip.setAttribute('role','tooltip');tip.setAttribute('trigger','manual');tip.setAttribute('without-arrow','');tip.setAttribute('distance','6');doc.body.append(tip);
 let target=null,timer=null,pending=null;
 const label=el=>el.getAttribute('aria-label')||el.dataset.tip||el.getAttribute('title')||'';
 function prepare(el,attribute='') {
  if(!el.matches('button,wa-button,[data-tip]'))return;
  const iconOnly=el.matches('button,wa-button')&&(el.classList.contains('icon-btn')||el.querySelector('svg,wa-icon')&&!el.textContent.trim()),name=attribute==='data-tip'&&el.dataset.tip?el.dataset.tip:label(el),description=el.getAttribute('title');
  if(iconOnly){
   el.classList.add('icon-btn');el.removeAttribute('title');
   if(description&&description!==name)el.setAttribute('aria-description',description);
  }
  if(iconOnly||el.hasAttribute('data-tip')){
   if(name&&el.getAttribute('aria-label')!==name)el.setAttribute('aria-label',name);
   if(el.dataset.tip!==name)el.dataset.tip=name;
   if(!el.matches('button,wa-button,a[href],input,select,textarea,[tabindex]'))el.setAttribute('tabindex','0');
  }
 }
 function hide() {
  clearTimeout(timer);timer=null;pending=null;
  if(target){const ids=(target.getAttribute('aria-describedby')||'').split(' ').filter(id=>id&&id!==tip.id);if(ids.length)target.setAttribute('aria-describedby',ids.join(' '));else target.removeAttribute('aria-describedby');}
  target=null;tip.open=false;
 }
 function show(el) {
  hide();if(!el.isConnected||!label(el))return;target=el;
  const text=label(el),shortcut=/(\([^()]+\))$/.exec(text);
  tip.replaceChildren(doc.createTextNode(shortcut?text.slice(0,shortcut.index):text));
  if(shortcut){const key=doc.createElement('kbd');key.textContent=shortcut[1];tip.append(key);}
  el.setAttribute('aria-describedby',[(el.getAttribute('aria-describedby')||''),tip.id].filter(Boolean).join(' '));
  tip.anchor=el;tip.open=true;
 }
 const control=event=>event.target.closest('button.icon-btn,wa-button.icon-btn,[data-tip]');
 doc.querySelectorAll('button,wa-button,[data-tip]').forEach(prepare);
 new win.MutationObserver(records=>{
  records=records.filter(record=>!tip.contains(record.target));
  if(!records.length)return;
  for(const record of records){
   if(record.type==='attributes')prepare(record.target,record.attributeName);
   for(const node of record.addedNodes||[])if(node.nodeType===1){prepare(node);node.querySelectorAll('button,wa-button,[data-tip]').forEach(prepare);}
  }
  if(target&&(!target.isConnected||target.hidden))hide();
  else if(target&&tip.textContent!==label(target))show(target);
 }).observe(doc.body,{childList:true,subtree:true,attributes:true,attributeFilter:['aria-label','title','data-tip','hidden']});
 doc.addEventListener('pointerover',event=>{const el=control(event);if(!el||el.contains(event.relatedTarget))return;hide();pending=el;timer=win.setTimeout(()=>{pending=null;show(el);},300);});
 doc.addEventListener('pointerout',event=>{const el=control(event);if(el&&(el===target||el===pending)&&!el.contains(event.relatedTarget))hide();});
 doc.addEventListener('focusin',event=>{const el=control(event);if(el)show(el);else if(target)hide();});
 doc.addEventListener('focusout',event=>{const el=event.target.closest?.('button.icon-btn,wa-button.icon-btn,[data-tip]');if(el&&(el===target||el===pending))hide();});
 doc.addEventListener('pointerdown',event=>{if(target||pending)hide();});
 // Reading a timestamp must not activate its surrounding row, link or button.
 doc.addEventListener('click',event=>{const el=event.target.closest('time[data-tip]');if(el){event.preventDefault();event.stopPropagation();el.focus();show(el);}},true);
 doc.addEventListener('keydown',event=>{if(event.key==='Escape'&&(target||pending))hide();});
 // A reflow while the pointer is still entering must not cancel the delay.
 const hideShown=()=>{if(target)hide();};
 doc.addEventListener('scroll',hideShown,true);win.addEventListener('resize',hideShown);
 doc.addEventListener('visibilitychange',()=>{if(doc.hidden)hide();});
}
