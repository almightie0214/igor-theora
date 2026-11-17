function paintIcons(){for(const el of document.querySelectorAll('[data-icon]:not(svg)'))el.innerHTML=V.icons[el.dataset.icon]||'';}
const touchLayout=window.matchMedia('(hover: none), (pointer: coarse)');
function viewportFit() {
 const view=window.visualViewport, style=document.documentElement.style;
 const toasts=$('toasts');
 if(touchLayout.matches){if(toasts.parentElement!==$('workspace'))$('stage').before(toasts);}
 else if(toasts.parentElement!==document.body)document.body.append(toasts);
 const fit=!!view && view.scale===1 && Number.isFinite(view.width) && view.width>0 && Number.isFinite(view.height) && view.height>0 && Number.isFinite(view.offsetTop) && view.offsetTop>=0 && Number.isFinite(view.offsetLeft) && view.offsetLeft>=0;
 for(const [name,key] of [['height','height'],['top','offsetTop'],['width','width'],['left','offsetLeft']]) {
  if(touchLayout.matches && fit)style.setProperty('--view-'+name,view[key]+'px');
  else style.removeProperty('--view-'+name);
 }
 for(const surface of document.querySelectorAll('[popover]'))if(surface.matches(':popover-open') && surface.surfaceAnchor)V.placeSurface(surface,surface.surfaceAnchor);
 for(const menu of document.querySelectorAll('#toolbar-menu[open],#language-menu[open],#engine-menu[open],#bottom-menu[open],#theme-menu[open]'))shellSurfaceSpace(menu);
 if(!$('inbox').hidden)V.placeSurface($('inbox'),$('bell'),document.querySelector('.design-input'));
 const quota=$('quota-menu');if(quota?.open)placeQuota();
}
window.addEventListener('resize',viewportFit);
window.visualViewport?.addEventListener('resize',viewportFit);
window.visualViewport?.addEventListener('scroll',viewportFit);
touchLayout.addEventListener('change',viewportFit);
viewportFit();
document.addEventListener('toggle',event=>{
 const target=event.target;
 if(target.id==='quota-menu'){
  const summary=target.querySelector('summary');
  if(target.open)placeQuota();
  else (summary.checkVisibility()?summary:$('bottom-more')).focus({preventScroll:true});
 }
 if(target.matches('.project-row-menu .row-menu')){
  const trigger=target.parentElement.querySelector('[data-action="project-menu"]');
  if(event.newState==='open')V.placeSurface(target,trigger);
  else if(trigger?.checkVisibility())trigger.focus({preventScroll:true});
 }
},true);
function touchRows() {
 const limit=touchLayout.matches?1:2;
 for(const cell of document.querySelectorAll('td[data-col=actions]')) {
  const region=cell.querySelector('.row-actions')||cell, prior=region.querySelector('.row-more');
  if(prior && region.dataset.actionLimit===String(limit))continue;
  if(prior){prior.before(...prior.querySelector('[popover]').children);prior.remove();}
  region.dataset.actionLimit=String(limit);
  const actions=[...region.querySelectorAll('button,wa-button')];if(actions.length<=limit)continue;
  const more=document.createElement('span');more.className='row-more';
  const trigger=document.createElement('button');trigger.className='icon-btn';trigger.type='button';trigger.setAttribute('aria-label',t('행 동작 더 보기'));trigger.setAttribute('aria-expanded','false');trigger.innerHTML=V.icons.more;
  const menu=document.createElement('div');menu.setAttribute('popover','auto');menu.className='row-menu';
  for(const action of actions.slice(limit))menu.append(action);
  trigger.onclick=event=>{event.stopPropagation();menu.togglePopover();};
  menu.addEventListener('toggle',event=>{
   trigger.setAttribute('aria-expanded',String(event.newState==='open'));
   if(event.newState==='open'){
    V.placeSurface(menu,trigger);
    [...menu.querySelectorAll('button:not(:disabled),wa-button:not([disabled])')].find(el=>!el.disabled && el.checkVisibility())?.focus();
   }
  });
  menu.addEventListener('toggle',event=>{if(event.newState==='closed' && trigger.checkVisibility())trigger.focus({preventScroll:true});});
  menu.addEventListener('click',event=>{if(event.target.closest('button,wa-button'))menu.hidePopover();});
  menu.addEventListener('keydown',event=>V.menuKeys(event,menu,trigger,()=>menu.hidePopover()));
  more.append(trigger,menu);region.append(more);
 }
}
touchLayout.addEventListener('change',touchRows);
new MutationObserver(touchRows).observe($('content'),{subtree:true,childList:true});
