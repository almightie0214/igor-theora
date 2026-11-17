Object.assign(state,{editFocus:false,navFolded:false,navHold:false});
const appWindow=!!window.chrome?.webview;
const gesturePreferences=G.createPreferences({appWindow,storage:()=>localStorage});
const sidebarWidth=window.matchMedia('(width < 1024px)');
let sidebarSaved;
try{sidebarSaved=localStorage.getItem('sidebarFold');}catch{}
function sidebarFold(folded) {
 folded=sidebarWidth.matches || folded;
 document.body.classList.toggle('collapsed',folded);
 $('collapse').disabled=sidebarWidth.matches;
 const button=$('collapse'),label=folded?t('사이드바 펼치기'):t('사이드바 접기');
 button.setAttribute('aria-expanded',String(!folded));button.setAttribute('aria-label',label);button.dataset.tip=label;button.querySelector('wa-icon')?.setAttribute('label',label);
}
sidebarFold(sidebarSaved==='true');
sidebarWidth.addEventListener('change',()=>sidebarFold(sidebarSaved==='true'));
$('collapse').onclick=()=>{if(sidebarWidth.matches)return;sidebarSaved=String(!document.body.classList.contains('collapsed'));sidebarFold(sidebarSaved==='true');remember('sidebarFold',sidebarSaved);};
function showInbox(open) {
 $('inbox').hidden=!open;
 $('bell').setAttribute('aria-expanded',String(open));
 if(open){V.placeSurface($('inbox'),$('bell'),document.querySelector('.design-input'));[...$('inbox').querySelectorAll('button:not(:disabled),wa-button:not([disabled])')].find(el=>!el.disabled && el.checkVisibility())?.focus();}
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
 const field=node?.closest?.('input,wa-input,textarea,wa-textarea,[contenteditable]');
 if(!field)return false;
 if(field.getAttribute('disabled')!==null || field.getAttribute('readonly')!==null)return false;
 if(['INPUT','WA-INPUT'].includes(field.tagName))return !['range','checkbox','radio','submit','button','file'].includes((field.getAttribute('type')||'text').toLowerCase());
 return field.getAttribute('contenteditable')!=='false';
}
// WA owns coordinates. Bound its public body to the larger side of the anchor
// because the host has no rendered box and popup shift does not shift vertically.
function shellSurfaceSpace(menu) {
 const anchor=$(menu.getAttribute('for'));if(!anchor?.isConnected)return;
 const root=document.documentElement,style=getComputedStyle(root),number=name=>parseFloat(style.getPropertyValue(name))||0;
 const top=number('--view-top')+number('--safe-top')+8;
 const bottom=number('--view-top')+(number('--view-height')||window.innerHeight||root.clientHeight)-number('--safe-bottom')-8;
 const rect=anchor.getBoundingClientRect(),above=Math.max(0,rect.top-top-4),below=Math.max(0,bottom-rect.bottom-4);
 const body=menu.shadowRoot?.querySelector('[part="body"]'),scroll=body?[body.scrollTop,body.scrollLeft]:null;
 menu.setAttribute('placement',above>below?'top':'bottom');menu.setAttribute('distance','4');
 menu.style.setProperty('--shell-surface-height',Math.max(above,below)+'px');
 if(body){
  const width=body.getBoundingClientRect().width,left=number('--view-left')+number('--safe-left')+8;
  const right=number('--view-left')+(number('--view-width')||window.innerWidth||root.clientWidth)-number('--safe-right')-8;
  const natural=rect.left+(rect.width-width)/2;
  menu.setAttribute('skidding',String(Math.max(left,Math.min(natural,right-width))-natural));
  body.scrollTop=scroll[0];body.scrollLeft=scroll[1];
 }
}
document.querySelectorAll('#toolbar-menu,#language-menu,#engine-menu,#bottom-menu,#theme-menu').forEach(menu=>{
 let frame=0;
 menu.addEventListener('wa-after-show',event=>{if(event.target===menu)shellSurfaceSpace(menu);});
 // Reposition can follow a parent's asynchronous layout or scroll. Rebound the
 // public body next frame, without closing/recreating either surface.
 menu.addEventListener('wa-reposition',event=>{
  if(event.target!==menu || frame || !menu.open)return;
  frame=requestAnimationFrame(()=>{frame=0;if(menu.open)shellSurfaceSpace(menu);});
 });
});
function shellButtonLabel(button,show) {
 button.querySelector('.shell-tool-label')?.remove();
 if(!show)return;
 const label=document.createElement('span');label.className='shell-tool-label';label.setAttribute('aria-hidden','true');label.textContent=button.getAttribute('aria-label');button.append(label);
}
function navFold(open) {
 const nav=$('bottom-tabs');
 if(!nav || open===state.navFolded)return;
 state.navFolded=open;
 shellButtonLabel($('bottom-more'),open);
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
 navFold(state.editFocus || $('toolbar-menu').open);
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
 if(hold || state.editFocus || next===$('toolbar-more') || $('toolbar-menu').open)return;
 navFold(false);
});
// A pointer press does not focus a button in Safari, so the press itself keeps the fold until the menu answers.
document.addEventListener('pointerdown',event=>{state.navHold=state.navFolded && !!event.target.closest?.('#toolbar-more');});
$('bottom-menu').addEventListener('wa-show',event=>{
 if(event.target!==$('bottom-menu'))return;
 $('bottom-more').setAttribute('aria-expanded','true');shellSurfaceSpace($('bottom-menu'));
});
$('bottom-menu').addEventListener('wa-after-show',event=>{if(event.target===$('bottom-menu'))$('bottom-menu').querySelector('a')?.focus();});
$('bottom-menu').addEventListener('wa-after-hide',event=>{
 if(event.target!==$('bottom-menu'))return;
 $('bottom-more').setAttribute('aria-expanded','false');
 if($('bottom-more').checkVisibility())$('bottom-more').focus({preventScroll:true});
});
$('bottom-menu').addEventListener('keydown',event=>V.menuKeys(event,$('bottom-menu'),$('bottom-more'),()=>$('bottom-menu').hide()));
$('bottom-quota').onclick=()=>{const details=$('quota-card').querySelector('details');if(details){details.open=!details.open;details.querySelector('summary')?.focus();}};
document.querySelectorAll('#bottom-tabs,#bottom-menu').forEach(menu=>menu.addEventListener('click',event=>{
 if(!event.target.closest('a'))return;
 if($('bottom-menu').open)$('bottom-menu').hide();
 if(!state.navFolded)return;
 state.editFocus=false;$('toolbar-menu').hide();navFold(false);
}));
queueMicrotask(phoneNav);
const toolbarMoved=new Map();
let toolbarTimer, toolbarWidth=0;
function toolbarAction(label,action) {
 return `<wa-button variant="neutral" appearance="plain" class="icon-btn" data-action="${action}" aria-label="${V.esc(label)}"><wa-icon name="plus" label="${V.esc(label)}"></wa-icon></wa-button>`;
}
function paintCreate() {
 const create=screen==='projects'?[t('프로젝트 추가'),'project-add']:screen==='tasks'?[t('Goal 추가'),'goal-add']:screen==='compare' && route==='/compare'?[t('비교 만들기'),'compare-new']:null;
 const box=$('page-create');
 box.hidden=!create;if(box.querySelector('wa-button')?.dataset.action!==create?.[1])box.innerHTML=create?toolbarAction(...create):'';
}
function resetToolbar() {
 const menu=$('toolbar-menu');
 if(menu.open)menu.hide();
 for(const [node,{parent,next}] of [...toolbarMoved].reverse()) {
  if(!node.isConnected)continue;
  if(node.matches('wa-button.icon-btn'))shellButtonLabel(node,false);
  if(next?.parentElement===parent)next.before(node);else parent.append(node);
 }
 toolbarMoved.clear();$('toolbar-more').hidden=!state.navFolded;
 $('filters').classList.remove('search-folded','search-open');
 $('search-toggle').hidden=true;$('search-toggle').setAttribute('aria-expanded','false');
}
function foldTool(node) {
 if(node.hidden || toolbarMoved.has(node) || !node.getBoundingClientRect().width)return;
 toolbarMoved.set(node,{parent:node.parentElement,next:node.nextElementSibling});
 if(node.matches('wa-button.icon-btn'))shellButtonLabel(node,true);
 $('toolbar-menu').append(node);$('toolbar-more').hidden=false;
}
function fitToolbar() {
 const bar=$('filters'),style=getComputedStyle(bar),width=bar.clientWidth-parseFloat(style.paddingLeft)-parseFloat(style.paddingRight);
 if(!Number.isFinite(width))return;
 if(width>toolbarWidth && !$('toolbar-menu').open && !$('search').matches(':focus'))resetToolbar();
 if(!$('toolbar-menu').open && !$('search').matches(':focus'))toolbarWidth=width;
 else toolbarWidth=Math.min(toolbarWidth,width);
 const overflowing=()=>$('toolbar-left').getBoundingClientRect().width+$('toolbar-right').getBoundingClientRect().width+8>width;
 const tools=$('page-tools');
 if(window.innerWidth-49<640)for(const node of [tools,$('project-operations'),$('engine-actions'),$('language'),$('theme')])foldTool(node);
 for(const id of ['project-operations','engine-actions','page-summary','counts']) {
  const node=$(id);if(overflowing() && node)foldTool(node);
 }
 if((overflowing() || phoneWidth.matches) && !$('search').hidden) {
  bar.classList.add('search-folded');$('search-toggle').hidden=false;
  if($('search').matches(':focus')){bar.classList.add('search-open');$('search-toggle').setAttribute('aria-expanded','true');}
 }
 for(const node of [tools,$('project-filter'),$('language'),$('theme')])if(overflowing())foldTool(node);
}
function scheduleToolbar() {
 clearTimeout(toolbarTimer);toolbarTimer=setTimeout(fitToolbar,0);
}
if(appWindow) {
 window.chrome.webview.addEventListener('message',event=>{
  if(!['maximized','restored'].includes(event.data))return;
  if(!document.documentElement.classList.contains('app-window')) {
   document.documentElement.classList.add('app-window');
   const button=$('collapse'),focused=document.activeElement===button;
   $('toolbar-left').prepend(button);
   if(focused)button.focus({preventScroll:true});
   $('window-controls').hidden=false;
  }
  const maximized=event.data==='maximized',button=$('window-maximize'),label=maximized?t('이전 크기로 복원'):t('최대화');
  button.innerHTML=`<wa-icon name="${maximized?'restore':'maximize'}" label="${V.esc(label)}"></wa-icon>`;
  button.setAttribute('aria-label',label);button.dataset.tip=label;button.querySelector('wa-icon')?.setAttribute('label',label);
  scheduleToolbar();
 });
 for(const command of ['minimize','maximize','close'])$('window-'+command).onclick=()=>window.chrome.webview.postMessage(command);
 window.chrome.webview.postMessage('titlebar');
}
new ResizeObserver(scheduleToolbar).observe($('filters'));
if(typeof MutationObserver!=='undefined')new MutationObserver(scheduleToolbar).observe($('filters'),{subtree:true,childList:true,characterData:true,attributes:true,attributeFilter:['hidden']});
function openSearch() {
 if($('search').hidden)return;
 if($('toolbar-menu').open)$('toolbar-menu').hide();
 if($('filters').classList.contains('search-folded'))$('filters').classList.add('search-open');
 $('search-toggle').setAttribute('aria-expanded','true');$('search').focus();
}
function closeSearch() {
 $('filters').classList.remove('search-open');$('search-toggle').setAttribute('aria-expanded','false');
}
$('search').addEventListener('blur',scheduleToolbar);
$('search-toggle').onclick=()=>{$('filters').classList.contains('search-open')?closeSearch():openSearch();};
// Web Awesome closes other popovers when opening a child. Keep the folded
// toolbar visible until its child has dismissed and returned focus.
const shellChildren=()=>[$('language-menu'),themeMenu,$('bottom-menu')].filter(menu=>$('toolbar-menu').contains($(menu.getAttribute('for'))));
let toolbarChild=null;
$('toolbar-menu').addEventListener('wa-hide',event=>{
 if(event.target!==$('toolbar-menu'))return;
 const child=shellChildren().find(menu=>menu.open);
 if(child){toolbarChild=child;event.preventDefault();}
});
$('toolbar-menu').addEventListener('wa-show',event=>{
 if(event.target!==$('toolbar-menu'))return;
 state.navHold=false;$('toolbar-more').setAttribute('aria-expanded','true');shellSurfaceSpace($('toolbar-menu'));
 const items=[...$('toolbar-menu').querySelectorAll('wa-button,wa-select,wa-input,button,select,input,a')];
 items.forEach(node=>node.removeAttribute('autofocus'));
 (toolbarChild?$(toolbarChild.getAttribute('for')):items.find(node=>!node.disabled && !node.hidden))?.setAttribute('autofocus','');
 scheduleToolbar();
});
$('toolbar-menu').addEventListener('wa-after-show',event=>{
 if(event.target!==$('toolbar-menu'))return;
 if(toolbarChild){
  const child=toolbarChild;toolbarChild=null;
  requestAnimationFrame(()=>{const target=child.open?child.querySelector('[aria-checked=true],.theme-card[aria-pressed=true],a'):$(child.getAttribute('for'));target?.focus({preventScroll:true});});
  return;
 }
 [...$('toolbar-menu').querySelectorAll('wa-button,wa-select,wa-input,button,select,input,a')].find(node=>!node.disabled && node.checkVisibility())?.focus();
});
$('toolbar-menu').addEventListener('wa-after-hide',event=>{
 if(event.target!==$('toolbar-menu'))return;
 $('toolbar-more').setAttribute('aria-expanded','false');toolbarChild=null;
 if(!state.editFocus)navFold(false);
 if((document.activeElement===document.body || $('toolbar-menu').contains(document.activeElement)) && $('toolbar-more').checkVisibility())$('toolbar-more').focus({preventScroll:true});
 scheduleToolbar();
});
$('toolbar-menu').addEventListener('keydown',event=>{
 if(themeMenu.open || $('language-menu').open || event.target.matches('wa-select') && event.target.open)return;
 if(event.defaultPrevented)return;
 if(event.key==='Escape'){event.preventDefault();event.stopPropagation?.();$('toolbar-menu').hide();$('toolbar-more').focus();return;}
 if(!['ArrowDown','ArrowUp','Home','End'].includes(event.key) || event.target.matches('input,select,wa-input,wa-select'))return;
 const items=[...$('toolbar-menu').querySelectorAll('button:not(:disabled),wa-button:not([disabled]),select,wa-select,input,wa-input,a')].filter(node=>node.checkVisibility());
 if(!items.length)return;
 event.preventDefault();const current=items.indexOf(document.activeElement);
 const index=event.key==='Home'?0:event.key==='End'?items.length-1:(current+(event.key==='ArrowDown'?1:-1)+items.length)%items.length;
 items[index].focus();
});
document.addEventListener('keydown',event=>{
 if(event.key==='/' && !event.ctrlKey && !event.metaKey && !event.altKey && !event.target.closest('input,wa-input,textarea,wa-textarea,select,wa-select,[contenteditable]') && !$('search').hidden){event.preventDefault();openSearch();}
 if(event.key==='Escape' && !event.defaultPrevented && !state.columnMenu && $('filters').classList.contains('search-open')){closeSearch();$('search-toggle').focus();}
});
