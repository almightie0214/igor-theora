Object.assign(state,{editFocus:false,navFolded:false,navHold:false});
const appWindow=!!window.chrome?.webview;
const sidebarWidth=window.matchMedia('(width < 1024px)');
let sidebarSaved;
try{sidebarSaved=localStorage.getItem('sidebarFold');}catch{}
function sidebarFold(folded) {
 folded=sidebarWidth.matches || folded;
 document.body.classList.toggle('collapsed',folded);
 $('collapse').disabled=sidebarWidth.matches;
 const button=$('collapse'),label=folded?t('사이드바 펼치기'):t('사이드바 접기');
 button.setAttribute('aria-expanded',String(!folded));button.setAttribute('aria-label',label);button.dataset.tip=label;
}
sidebarFold(sidebarSaved==='true');
sidebarWidth.addEventListener('change',()=>sidebarFold(sidebarSaved==='true'));
$('collapse').onclick=()=>{if(sidebarWidth.matches)return;sidebarSaved=String(!document.body.classList.contains('collapsed'));sidebarFold(sidebarSaved==='true');remember('sidebarFold',sidebarSaved);};
function showInbox(open) {
 $('inbox').hidden=!open;
 $('bell').setAttribute('aria-expanded',String(open));
 if(open){V.placeSurface($('inbox'),$('bell'),document.querySelector('.design-input'));$('inbox').querySelector('button')?.focus();}
 else $('bell').focus({preventScroll:true});
}
$('bell').onclick=()=>showInbox($('inbox').hidden);
document.addEventListener('click',event=>{
 if(!$('inbox').hidden && !event.target.closest('#inbox,#bell'))showInbox(false);
 const quota=$('quota-menu');
 if(quota?.open && !event.target.closest('#quota-card,#bottom-quota'))quota.open=false;
});
const phoneWidth=window.matchMedia('(width < 689px)');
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
 if(borrowed)nav.querySelector('a[href="/'+(screen||'tasks')+'"]')?.focus();
}
function phoneNav() {
 const card=$('quota-card');
 if(phoneWidth.matches)$('phone-quota').append(card);else document.querySelector('.side-bottom').append(card);
 state.editFocus=phoneWidth.matches && editableField(document.activeElement);
 navFold(state.editFocus || $('toolbar-menu').matches(':popover-open'));
 scheduleToolbar();
}
phoneWidth.addEventListener('change',phoneNav);
document.addEventListener('focusin',event=>{
 if(!phoneWidth.matches)return;
 state.editFocus=editableField(event.target);
 if(state.editFocus)navFold(true);
});
document.addEventListener('focusout',event=>{
 if(!phoneWidth.matches)return;
 const next=event.relatedTarget;
 const hold=state.navHold;state.navHold=false;
 state.editFocus=editableField(next);
 if(hold || state.editFocus || next===$('toolbar-more') || $('toolbar-menu').matches(':popover-open'))return;
 navFold(false);
});
// A pointer press does not focus a button in Safari, so the press itself keeps the fold until the menu answers.
document.addEventListener('pointerdown',event=>{state.navHold=state.navFolded && !!event.target.closest?.('#toolbar-more');});
$('bottom-menu').addEventListener('toggle',event=>{
 $('bottom-more').setAttribute('aria-expanded',String(event.newState==='open'));
 if(event.newState==='open')V.placeSurface($('bottom-menu'),$('bottom-more'));
 else if($('bottom-more').checkVisibility())$('bottom-more').focus({preventScroll:true});
});
$('bottom-menu').addEventListener('keydown',event=>V.menuKeys(event,$('bottom-menu'),$('bottom-more'),()=>$('bottom-menu').hidePopover()));
$('bottom-quota').onclick=()=>{const details=$('quota-card').querySelector('details');if(details){details.open=!details.open;details.querySelector('summary')?.focus();}};
document.querySelectorAll('#bottom-tabs,#bottom-menu').forEach(menu=>menu.addEventListener('click',event=>{
 if(!event.target.closest('a'))return;
 if($('bottom-menu').matches(':popover-open'))$('bottom-menu').hidePopover();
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
 const create=screen==='projects'?[t('프로젝트 추가'),'project-add']:screen==='tasks'?[t('Goal 추가'),'goal-add']:screen==='compare' && route==='/compare'?[t('비교 만들기'),'compare-new']:null;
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
 const bar=$('filters'),style=getComputedStyle(bar),width=bar.clientWidth-parseFloat(style.paddingLeft)-parseFloat(style.paddingRight);
 if(!Number.isFinite(width))return;
 if(width>toolbarWidth && !$('toolbar-menu').matches(':popover-open') && !$('search').matches(':focus'))resetToolbar();
 if(!$('toolbar-menu').matches(':popover-open') && !$('search').matches(':focus'))toolbarWidth=width;
 else toolbarWidth=Math.min(toolbarWidth,width);
 const overflowing=()=>$('toolbar-left').getBoundingClientRect().width+$('toolbar-right').getBoundingClientRect().width+8>width;
 const tools=$('page-tools');
 if(window.innerWidth-49<640)for(const node of [tools,$('project-operations'),$('engine-actions'),$('app-install'),$('language'),$('theme')])foldTool(node);
 for(const id of ['project-operations','engine-actions','page-summary','counts']) {
  const node=$(id);if(overflowing() && node)foldTool(node);
 }
 if((overflowing() || phoneWidth.matches) && !$('search').hidden) {
  bar.classList.add('search-folded');$('search-toggle').hidden=false;
  if($('search').matches(':focus')){bar.classList.add('search-open');$('search-toggle').setAttribute('aria-expanded','true');}
 }
 for(const node of [tools,$('project-filter'),$('app-install'),$('language'),$('theme')])if(overflowing())foldTool(node);
}
function scheduleToolbar() {
 clearTimeout(toolbarTimer);toolbarTimer=setTimeout(fitToolbar,0);
}
const titlebarMode=window.matchMedia('(display-mode: window-controls-overlay)');
const standaloneMode=window.matchMedia('(display-mode: standalone)');
const collapseHome=$('collapse').parentElement;
let appPrompt=null,appInstalling=false;
function paintAppInstall() {
 $('app-install').hidden=!appPrompt || standaloneMode.matches || titlebarMode.matches;
 scheduleToolbar();
}
function titlebarHeader() {
 const button=$('collapse'),parent=titlebarMode.matches?$('toolbar-left'):collapseHome;
 if(button.parentElement!==parent) {
  const focused=document.activeElement===button;
  parent.prepend(button);
  if(focused)button.focus({preventScroll:true});
 }
 paintAppInstall();
}
titlebarMode.addEventListener('change',titlebarHeader);
standaloneMode.addEventListener('change',paintAppInstall);
navigator.windowControlsOverlay?.addEventListener('geometrychange',scheduleToolbar);
window.addEventListener('beforeinstallprompt',event=>{
 event.preventDefault();appPrompt=event;paintAppInstall();
});
window.addEventListener('appinstalled',()=>{appPrompt=null;paintAppInstall();});
$('app-install').onclick=async()=>{
 if(!appPrompt || appInstalling)return;
 const prompt=appPrompt;appInstalling=true;$('app-install').disabled=true;
 try {await prompt.prompt();await prompt.userChoice;}
 catch(error){toast(error.message);}
 finally {
  if(appPrompt===prompt)appPrompt=null;
  appInstalling=false;$('app-install').disabled=false;paintAppInstall();
 }
};
titlebarHeader();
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
 menu.showPopover();V.placeSurface(menu,$('toolbar-more'));
 menu.querySelector('button:not(:disabled),select,input,a')?.focus();
};
$('toolbar-menu').addEventListener('toggle',event=>{
 state.navHold=false;$('toolbar-more').setAttribute('aria-expanded',String(event.newState==='open'));
 if(event.newState==='open')V.placeSurface($('toolbar-menu'),$('toolbar-more'));
 else {if(!state.editFocus)navFold(false);if($('toolbar-more').checkVisibility())$('toolbar-more').focus({preventScroll:true});}
 scheduleToolbar();
});
$('toolbar-menu').addEventListener('keydown',event=>{
 if(themeMenu.matches(':popover-open') || $('language-menu').matches(':popover-open'))return;
 if(event.defaultPrevented)return;
 if(event.key==='Escape'){event.preventDefault();event.stopPropagation?.();$('toolbar-menu').hidePopover();$('toolbar-more').focus();return;}
 if(!['ArrowDown','ArrowUp','Home','End'].includes(event.key) || event.target.matches('input,select'))return;
 const items=[...$('toolbar-menu').querySelectorAll('button:not(:disabled),select,input,a')].filter(node=>node.checkVisibility());
 if(!items.length)return;
 event.preventDefault();const current=items.indexOf(document.activeElement);
 const index=event.key==='Home'?0:event.key==='End'?items.length-1:(current+(event.key==='ArrowDown'?1:-1)+items.length)%items.length;
 items[index].focus();
});
document.addEventListener('keydown',event=>{
 if(event.key==='/' && !event.ctrlKey && !event.metaKey && !event.altKey && !event.target.closest('input,textarea,select,[contenteditable]') && !$('search').hidden){event.preventDefault();openSearch();}
 if(event.key==='Escape' && !event.defaultPrevented && !state.columnMenu && $('filters').classList.contains('search-open')){closeSearch();$('search-toggle').focus();}
});
