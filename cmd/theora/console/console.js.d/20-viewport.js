function paintIcons(){for(const el of document.querySelectorAll('[data-icon]:not(svg)'))el.innerHTML=V.icons[el.dataset.icon]||'';}
const touchLayout=window.matchMedia('(hover: none), (pointer: coarse)');
// One measurement of the visible viewport serves the shell and its floating surfaces (§2).
function viewportFit() {
 const view=window.visualViewport, style=document.documentElement.style;
 // A valid measurement is the visible page at scale 1 with finite, non-negative bounds (§2).
 const fit=!!view && view.scale===1 && Number.isFinite(view.width) && view.width>0 && Number.isFinite(view.height) && view.height>0 && Number.isFinite(view.offsetTop) && view.offsetTop>=0;
 if(!touchLayout.matches || !fit){style.removeProperty('--view-height');style.removeProperty('--view-top');return;}
 style.setProperty('--view-height',view.height+'px');
 style.setProperty('--view-top',view.offsetTop+'px');
}
window.addEventListener('resize',viewportFit);
window.visualViewport?.addEventListener('resize',viewportFit);
window.visualViewport?.addEventListener('scroll',viewportFit);
touchLayout.addEventListener('change',viewportFit);
viewportFit();
function touchRows() {
 const limit=touchLayout.matches?1:2;
 for(const cell of document.querySelectorAll('td[data-col=actions],.project-table td:last-child,.goal-group-actions>.bulk-execution')) {
  const region=cell.querySelector('.row-actions')||cell, prior=region.querySelector('.row-more');
  if(prior && region.dataset.actionLimit===String(limit))continue;
  if(prior){prior.before(...prior.querySelector('[popover]').children);prior.remove();}
  region.dataset.actionLimit=String(limit);
  const actions=[...region.querySelectorAll('button')];if(actions.length<=limit)continue;
  const more=document.createElement('span');more.className='row-more';
  const trigger=document.createElement('button');trigger.className='icon-btn';trigger.type='button';trigger.setAttribute('aria-label','행 동작 더 보기');trigger.setAttribute('aria-expanded','false');trigger.innerHTML=V.icons.more;
  const menu=document.createElement('div');menu.setAttribute('popover','auto');menu.className='row-menu';
  for(const action of actions.slice(limit))menu.append(action);
  trigger.onclick=event=>{event.stopPropagation();const r=trigger.getBoundingClientRect();menu.style.top=r.bottom+'px';menu.style.right=Math.max(8,window.innerWidth-r.right)+'px';menu.togglePopover();};
  menu.addEventListener('toggle',event=>{
   trigger.setAttribute('aria-expanded',String(event.newState==='open'));
   if(event.newState==='open'){
    menu.style.top=Math.max(8,Math.min(trigger.getBoundingClientRect().bottom,window.innerHeight-8-menu.offsetHeight))+'px';
    menu.querySelector('button:not(:disabled)')?.focus();
   }
  });
  menu.addEventListener('keydown',event=>V.menuKeys(event,menu,trigger,()=>menu.hidePopover()));
  more.append(trigger,menu);region.append(more);
 }
}
touchLayout.addEventListener('change',touchRows);
new MutationObserver(touchRows).observe($('content'),{subtree:true,childList:true});
