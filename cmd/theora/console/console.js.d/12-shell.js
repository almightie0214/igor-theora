Object.assign(state,{editFocus:false,navFolded:false,navHold:false});
const sidebarWidth=window.matchMedia('(width < 1024px)');
let sidebarSaved;
try{sidebarSaved=localStorage.getItem('sidebarFold');}catch{}
function sidebarFold(folded) {
 folded=sidebarWidth.matches || folded;
 document.body.classList.toggle('collapsed',folded);
 $('collapse').disabled=sidebarWidth.matches;
 const button=$('collapse'),label=folded?'사이드바 펼치기':'사이드바 접기';
 button.setAttribute('aria-expanded',String(!folded));button.setAttribute('aria-label',label);button.dataset.tip=label;
}
sidebarFold(sidebarSaved==='true');
sidebarWidth.addEventListener('change',()=>sidebarFold(sidebarSaved==='true'));
$('collapse').onclick=()=>{if(sidebarWidth.matches)return;sidebarSaved=String(!document.body.classList.contains('collapsed'));sidebarFold(sidebarSaved==='true');remember('sidebarFold',sidebarSaved);};
function showInbox(open) {
 $('inbox').hidden=!open;
 $('bell').setAttribute('aria-expanded',String(open));
}
$('bell').onclick=()=>showInbox($('inbox').hidden);
document.addEventListener('click',event=>{
 if(!$('inbox').hidden && !event.target.closest('#inbox,#bell'))showInbox(false);
 const quota=$('quota-menu');
 if(quota?.open && !event.target.closest('#quota-card,#bottom-quota'))quota.open=false;
});
const phoneWidth=window.matchMedia('(width < 689px)');
// The phone shell keeps its bottom nav in the column; an editable focus folds it into the header menu (§18.4).
function editableField(node) {
 const field=node?.closest?.('input,textarea,[contenteditable]');
 if(!field)return false;
 if(field.getAttribute('disabled')!==null || field.getAttribute('readonly')!==null)return false;
 if(field.tagName==='INPUT')return !['range','checkbox','radio','submit','button','file'].includes((field.getAttribute('type')||'text').toLowerCase());
 return field.getAttribute('contenteditable')!=='false';
}
function navFold(open) {
 const nav=$('bottom-tabs');
 if(!nav || open===state.navFolded)return;
 state.navFolded=open;
 state.navHold=false;
 if(open){$('toolbar-menu').append(nav);$('toolbar-more').hidden=false;return;}
 const borrowed=$('toolbar-menu').contains(document.activeElement)||document.activeElement===$('toolbar-more');
 $('workspace').append(nav);$('toolbar-more').hidden=!toolbarMoved.size;
 // The restored nav link takes the focus its borrowed header menu held.
 if(borrowed)nav.querySelector('a[href="/'+(screen||'tasks')+'"]')?.focus();
}
function phoneNav() {
 const card=$('quota-card');
 if(phoneWidth.matches)$('phone-quota').append(card);else document.querySelector('.side-bottom').append(card);
 // A width change re-decides the fold from the focus that is still held.
 state.editFocus=phoneWidth.matches && editableField(document.activeElement);
 navFold(state.editFocus || $('toolbar-menu').matches(':popover-open'));
 scheduleToolbar();
}
phoneWidth.addEventListener('change',phoneNav);
// An editable focus folds the bottom nav; the fold outlasts it only while the header menu stays open.
document.addEventListener('focusin',event=>{
 if(!phoneWidth.matches)return;
 state.editFocus=editableField(event.target);
 if(state.editFocus)navFold(true);
});
document.addEventListener('focusout',event=>{
 if(!phoneWidth.matches)return;
 const next=event.relatedTarget;
 // A press on the header trigger is consumed by the very next focus ending.
 const hold=state.navHold;state.navHold=false;
 state.editFocus=editableField(next);
 // Pressing the header trigger or using the open menu belongs to the fold, so it keeps it.
 if(hold || state.editFocus || next===$('toolbar-more') || $('toolbar-menu').matches(':popover-open'))return;
 navFold(false);
});
// A pointer press does not focus a button in Safari, so the press itself keeps the fold until the menu answers.
document.addEventListener('pointerdown',event=>{state.navHold=state.navFolded && !!event.target.closest?.('#toolbar-more');});
$('bottom-menu').addEventListener('toggle',event=>$('bottom-more').setAttribute('aria-expanded',String(event.newState==='open')));
$('bottom-quota').onclick=()=>{const details=$('quota-card').querySelector('details');if(details){details.open=!details.open;details.querySelector('summary')?.focus();}};
document.querySelectorAll('#bottom-tabs,#bottom-menu').forEach(menu=>menu.addEventListener('click',event=>{
 if(!event.target.closest('a'))return;
 if($('bottom-menu').matches(':popover-open'))$('bottom-menu').hidePopover();
 // A folded nav link ends the fold and closes the header menu it borrowed (§18.4).
 if(!state.navFolded)return;
 state.editFocus=false;$('toolbar-menu').hidePopover();navFold(false);
}));
queueMicrotask(phoneNav);
const toolbarMoved=new Map();
let toolbarTimer, toolbarWidth=0;
function toolbarAction(label,action) {
 return `<button class="icon-btn" data-action="${action}" aria-label="${label}">${V.icons.plus}</button>`;
}
function paintCreate() {
 const create=screen==='projects'?['프로젝트 추가','project-add']:screen==='tasks'?['Goal 추가','goal-add']:screen==='compare' && route==='/compare'?['비교 만들기','compare-new']:null;
 const box=$('page-create');
 box.hidden=!create;if(box.querySelector('button')?.dataset.action!==create?.[1])box.innerHTML=create?toolbarAction(...create):'';
}
function resetToolbar() {
 const menu=$('toolbar-menu');
 if(menu.matches(':popover-open'))menu.hidePopover();
 for(const [node,{parent,next}] of [...toolbarMoved].reverse()) {
  if(!node.isConnected)continue;
  if(next?.parentElement===parent)next.before(node);else parent.append(node);
 }
 toolbarMoved.clear();$('toolbar-more').hidden=!state.navFolded;
 $('filters').classList.remove('search-folded','search-open');
 $('search-toggle').hidden=true;$('search-toggle').setAttribute('aria-expanded','false');
}
function foldTool(node) {
 if(node.hidden || toolbarMoved.has(node) || !node.getBoundingClientRect().width)return;
 toolbarMoved.set(node,{parent:node.parentElement,next:node.nextElementSibling});
 $('toolbar-menu').append(node);$('toolbar-more').hidden=false;
}
function fitToolbar() {
 const bar=$('filters'), width=bar.getBoundingClientRect().width;
 if(!Number.isFinite(width))return;
 if(width>toolbarWidth && !$('toolbar-menu').matches(':popover-open') && !$('search').matches(':focus'))resetToolbar();
 if(!$('toolbar-menu').matches(':popover-open') && !$('search').matches(':focus'))toolbarWidth=width;
 else toolbarWidth=Math.min(toolbarWidth,width);
 const overflowing=()=>$('toolbar-left').getBoundingClientRect().width+$('toolbar-right').getBoundingClientRect().width+8>width-24;
 const tools=$('page-tools');
 if(window.innerWidth-49<640)for(const node of [tools,$('project-operations'),$('engine-actions'),$('theme')])foldTool(node);
 for(const id of ['project-operations','engine-actions','run-mode','page-summary','counts']) {
  const node=$(id);if(overflowing() && node)foldTool(node);
 }
 if((overflowing() || phoneWidth.matches) && !$('search').hidden) {
  bar.classList.add('search-folded');$('search-toggle').hidden=false;
  if($('search').matches(':focus')){bar.classList.add('search-open');$('search-toggle').setAttribute('aria-expanded','true');}
 }
 // Very small windows keep all selectors reachable in the same menu.
 for(const node of [tools,$('project-filter'),$('theme')])if(overflowing())foldTool(node);
}
function scheduleToolbar() {
 clearTimeout(toolbarTimer);toolbarTimer=setTimeout(fitToolbar,0);
}
new ResizeObserver(scheduleToolbar).observe($('filters'));
if(typeof MutationObserver!=='undefined')new MutationObserver(scheduleToolbar).observe($('filters'),{subtree:true,childList:true,characterData:true,attributes:true,attributeFilter:['hidden']});
function openSearch() {
 if($('search').hidden)return;
 if($('toolbar-menu').matches(':popover-open'))$('toolbar-menu').hidePopover();
 if($('filters').classList.contains('search-folded'))$('filters').classList.add('search-open');
 $('search-toggle').setAttribute('aria-expanded','true');$('search').focus();
}
function closeSearch() {
 $('filters').classList.remove('search-open');$('search-toggle').setAttribute('aria-expanded','false');
}
$('search').addEventListener('blur',scheduleToolbar);
$('search-toggle').onclick=()=>{$('filters').classList.contains('search-open')?closeSearch():openSearch();};
$('toolbar-more').onclick=()=>{
 const menu=$('toolbar-menu');
 if(menu.matches(':popover-open')){menu.hidePopover();return;}
 const r=$('toolbar-more').getBoundingClientRect();
 menu.style.top=r.bottom+4+'px';menu.style.right='8px';menu.showPopover();
 const width=document.documentElement.clientWidth;
 menu.style.right=Math.max(8,Math.min(width-r.right,width-menu.getBoundingClientRect().width-8))+'px';
 menu.querySelector('button:not(:disabled),select,input,a')?.focus();
};
$('toolbar-menu').addEventListener('toggle',event=>{state.navHold=false;$('toolbar-more').setAttribute('aria-expanded',String(event.newState==='open'));if(event.newState==='closed' && !state.editFocus)navFold(false);scheduleToolbar();});
$('toolbar-menu').addEventListener('keydown',event=>{
 if(themeMenu.matches(':popover-open'))return;
 if(event.key==='Escape'){event.preventDefault();$('toolbar-menu').hidePopover();$('toolbar-more').focus();return;}
 if(!['ArrowDown','ArrowUp','Home','End'].includes(event.key) || event.target.matches('input,select'))return;
 const items=[...$('toolbar-menu').querySelectorAll('button:not(:disabled),select,input,a')].filter(node=>node.checkVisibility());
 if(!items.length)return;
 event.preventDefault();const current=items.indexOf(document.activeElement);
 const index=event.key==='Home'?0:event.key==='End'?items.length-1:(current+(event.key==='ArrowDown'?1:-1)+items.length)%items.length;
 items[index].focus();
});
document.addEventListener('keydown',event=>{
 if(event.key==='/' && !event.ctrlKey && !event.metaKey && !event.altKey && !event.target.closest('input,textarea,select,[contenteditable]') && !$('search').hidden){event.preventDefault();openSearch();}
 if(event.key==='Escape' && !state.columnMenu && $('filters').classList.contains('search-open')){closeSearch();$('search-toggle').focus();}
});
