function currentTheme(id) {return V.themes.find(theme=>theme.id===id)||Th.customThemes().find(theme=>theme.id===id)||V.themes[0];}
function applyTheme(id) {Th.apply(currentTheme(id));}
let savedTheme,themePaint=null;
function restoreThemePreview() {if(route==='/settings/theme'&&themePaint)themePaint();else applyTheme(savedTheme);}
try { savedTheme=localStorage.getItem('theme'); state.quota=localStorage.getItem('quota')||'codex'; } catch {}
applyTheme(savedTheme);
try {const saved=localStorage.getItem('boardView');if(['status','goals','graph'].includes(saved))state.boardView=saved;}catch{}
Object.assign(state,{boardProjectGroups:false,boardProjectFolds:new Set(),boardStatusFolds:new Set()});
try {state.boardProjectGroups=localStorage.getItem('boardProjectGroups')==='on';}catch{}
try {
 const folds=JSON.parse(localStorage.getItem('boardProjectFolds'));
 if(Array.isArray(folds) && folds.every(id=>typeof id==='string'))state.boardProjectFolds=new Set(folds);
}catch{}
const remember=(key,value)=>{try{localStorage.setItem(key,value);}catch{}};
savedTheme=currentTheme(savedTheme).id;
const themeMenu=$('theme-menu');
function paintThemes() {
 const customs=Th.customThemes();
 themeMenu.innerHTML=V.themeCards(V.themes,customs,savedTheme);
 for(const card of themeMenu.querySelectorAll('[data-custom]'))for(const [key,value] of Object.entries(customs.find(t=>t.id===card.dataset.custom).vars))card.style.setProperty(key,value);
}
function selectTheme(id) {
 savedTheme=id;remember('theme',id);applyTheme(id);paintThemes();
 if(route==='/settings/theme'){$('content').replaceChildren();paintSettings(state.settings||{});}
}
paintThemes();
for(const type of ['pointerover','focusin'])themeMenu.addEventListener(type,event=>{
 const card=event.target.closest('.theme-card');if(card&&!card.hasAttribute('data-maker'))applyTheme(card.dataset.custom||card.dataset.theme);
});
themeMenu.addEventListener('pointerleave',restoreThemePreview);
themeMenu.addEventListener('wa-show',event=>{if(event.target===themeMenu){$('theme').setAttribute('aria-expanded','true');shellSurfaceSpace(themeMenu);}});
themeMenu.addEventListener('wa-after-hide',event=>{
 if(event.target!==themeMenu)return;
 $('theme').setAttribute('aria-expanded','false');restoreThemePreview();
 const toolbar=$('toolbar-menu');
 if(toolbar.contains($('theme')) && !toolbar.open){toolbar.show().then(()=>$('theme').focus({preventScroll:true}));return;}
 $('theme').focus({preventScroll:true});
});
themeMenu.addEventListener('click',event=>{
 const card=event.target.closest('.theme-card');if(!card)return;
 if(card.hasAttribute('data-maker')){themeMenu.hide();navigate('/settings/theme');return;}
 savedTheme=card.dataset.custom||card.dataset.theme;remember('theme',savedTheme);
 for(const item of themeMenu.querySelectorAll('.theme-card'))item.setAttribute('aria-pressed',String(item===card));
 themeMenu.hide();
 if(route==='/settings/theme'){$('content').replaceChildren();paintSettings(state.settings||{});}
});
