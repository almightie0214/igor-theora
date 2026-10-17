// Executed in the same-origin host, against the shipped controller and HTTP APIs.
// Standard §9 / gate mapping (all in this TestConsoleStandard execution):
// contrast on six surfaces, selected+hover: (ar) contrastRules/hoverStates/surfaceChecks.
// monochrome hierarchy + dot/label: (y,ap) tableRows/graphStandard; human grayscale reading.
// focus outside selection: (j,o,ap) controlsAndStates/tableRows/graphStandard.
// three CSS viewports x both themes: Go runStandardBrowser + scan/overlayAppearance.
// browser zoom 200% AND text-only 200%: operator observation, not DPR emulation.
// clipping/scroll reachability: (f,t,u,w,ac,ad,af,am) appearance/splitLayout,
// shellInteraction/detailStandard/dialogFocus/designChecks; zoom states: operator.
// touch target dimensions: (x) touchTargets; physical touch overlap: operator.
// forbidden §10: (b-e,h,i,y,z,ad,ah,ai,ao,as) appearance/iconRules/tableRows,
// settingsShape/designChecks/banRules; spacing + repeated-label semantics: operator.
// Principles 'inspection': emptyFilter, long fixture text/source boxes, staleSnapshot,
// staleQuotas, settings*Checks, detailStandard, dialogFocus, overlayChecks cover errors,
// log arrival and focus return; HTTP execution/route tests retain keyboard and context.
// Actual IME, assistive technology, unfamiliar-icon comprehension, touch convenience,
// both 200% zoom modes: post-landing operator in operational browser (REVIEW-PROTOCOL §8).
// These observations have NOT been performed by this automated check.
const frame=document.querySelector('iframe');
function fonts(){
 const context=d().createElement('canvas').getContext('2d'),sample='Console 012345 한글';
 const width=family=>{context.font='13px '+family;return context.measureText(sample).width;};
 const resolve=stack=>stack.split(',').map(s=>s.trim()).find(family=>['system-ui','sans-serif','monospace'].includes(family)||['monospace','serif','sans-serif'].some(fallback=>width(family+','+fallback)!==width(fallback)));
 const body=w().getComputedStyle(d().body).fontFamily;
 const mono=w().getComputedStyle($('#detail-log')).fontFamily;
 return {body,mono,matchedBody:resolve(body),matchedMono:resolve(mono),method:'canvas fallback-width comparison; system-ui remains a platform generic, not a physical font name'};
}
const d=()=>frame.contentDocument, w=()=>frame.contentWindow;
const $=s=>d().querySelector(s), all=s=>[...d().querySelectorAll(s)];
const check=(ok,message)=>{if(!ok)throw Error(message);};
const wait=async fn=>{for(let i=0;i<300;i++){if(fn())return;await new Promise(r=>setTimeout(r,10));}throw Error('wait: '+fn);};
const visible=el=>el.checkVisibility({visibilityProperty:true,contentVisibilityAuto:true});
let screen='',theme='',screens=0,elements=0;
const metrics=[];
const base={
 bg:['#ffffff','#0f1011'],'bg-sub':['#f7f7f8','#151618'],'bg-hover':['#f1f1f3','rgba(255,255,255,.05)'],'bg-active':['#e6e6ea','rgba(255,255,255,.08)'],
 line:['#e6e6ea','#23252a'],'line-strong':['#70737d','#80838e'],text:['#1c1c1f','#ededef'],'text-sub':['#62636c','#b0b1ba'],muted:['#6f717c','#8b8d98'],
 accent:['#5b5bd6','#7c7cf0'],'accent-text':['#4848b8','#9a9aff'],'accent-fill':['#5b5bd6','#5b5bd6'],'on-accent':['#ffffff','#ffffff'],
 'accent-soft':['#eeeefc','rgba(124,124,240,.16)'],'accent-ring':['#5b5bd6','#7c7cf0'],'accent-strong':['#d9d9fb','rgba(124,124,240,.30)'],
 pending:['#8b8d98','#8b8d98'],ready:['#3b7cf0','#5b93f5'],running:['#0e9bb0','#2bb8cc'],blocked:['#e5484d','#ec5d62'],done:['#2f9e5e','#3db872'],warn:['#d98a0b','#f5a524'],
 'pending-bg':['#f1f1f3','rgba(139,141,152,.18)'],'ready-bg':['#e8f0fe','rgba(59,124,240,.18)'],'running-bg':['#e2f5f7','rgba(14,155,176,.20)'],
 'blocked-bg':['#fdeced','rgba(229,72,77,.18)'],'done-bg':['#e8f6ee','rgba(47,158,94,.18)'],'warn-bg':['#fef4e2','rgba(245,165,36,.18)'],
 'pending-icon':['#727580','#8b8d98'],'ready-icon':['#2865d5','#5b93f5'],'running-icon':['#087b8b','#2bb8cc'],'blocked-icon':['#c92d36','#ec5d62'],'done-icon':['#237e48','#3db872'],'warn-icon':['#a56600','#f5a524'],
 'danger-text':['#b4232d','#ff858a'],'danger-fill':['#c9343b','#c9343b'],'add-text':['#237e48','#3db872'],'del-text':['#b4232d','#ff858a']
};
for(const [alias,source] of Object.entries({danger:'blocked','danger-bg':'blocked-bg','danger-icon':'blocked-icon','log-read':'ready-bg','log-edit':'warn-bg','log-cmd':'running-bg','log-submit':'done-bg','log-flag':'blocked-bg'}))base[alias]=base[source];
const sizes={'fs-xs':'11px','fs-sm':'12px','fs-md':'13px','fs-read':'14px','fs-lg':'15px','fs-num':'20px','sp-1':'4px','sp-2':'8px','sp-3':'12px','sp-4':'16px','sp-6':'24px','r-sm':'4px','r-md':'6px','r-lg':'8px','r-full':'999px','dur-fast':'120ms ease-out','dur-pop':'160ms ease-out','tooltip-delay':'300ms'};
function selector(el){return el.tagName.toLowerCase()+(el.id?'#'+el.id:'')+(typeof el.className==='string'?'.'+el.className.trim().split(/\s+/).join('.'):'');}
function equal(actual,expected,label){check(actual===expected,`${label}: ${actual}; want ${expected}`);}
function colorEqual(actual,expected,label){
 const rgba=value=>{const parts=value.match(/[\d.]+/g).map(Number);if(parts.length===3)parts.push(1);return parts;};
 const a=rgba(actual),b=rgba(expected);
 check(a.length===4&&b.length===4&&a.every((n,i)=>Math.abs(n-b[i])<.001),`${label}: ${actual}; want ${expected}`);
}
function probe(property,value){
 const el=d().createElement('span');el.style[property]=value;d().body.append(el);
 const result=w().getComputedStyle(el)[property];el.remove();return result;
}
function tokens(){
 const root=w().getComputedStyle(d().documentElement), index=theme==='dark'?1:0;
 for(const [name,values] of Object.entries(base)){
  colorEqual(probe('color',`var(--${name})`),probe('color',values[index]),`token --${name}`);
  check(root.getPropertyValue('--'+name).trim()!=='',`missing --${name}`);
 }
 for(const [name,value] of Object.entries(sizes))equal(root.getPropertyValue('--'+name).trim(),value,'token --'+name);
 for(const name of ['select','selected','preview','preview-line'])equal(root.getPropertyValue('--'+name).trim(),'','retired --'+name);
 const shadow=theme==='dark'?'0 0 0 1px rgb(255 255 255/.06),0 8px 24px rgb(0 0 0/.50)':'0 0 0 1px rgb(0 0 0/.06),0 8px 24px rgb(0 0 0/.08)';
 equal(probe('boxShadow','var(--shadow-pop)'),probe('boxShadow',shadow),'token --shadow-pop');
}
function borders(el,s,label,line){
 const sides=['Top','Right','Bottom','Left'].map(side=>({width:parseFloat(s['border'+side+'Width']),color:s['border'+side+'Color']})).filter(side=>side.width>0);
 if(!sides.length)return;
 const quote=el.matches('.markdown blockquote') && sides.length===1 && sides[0].width===2 && sides[0].color===line;
 const tree=el.matches('.run-nested') && sides.length===1 && sides[0].width===1 && sides[0].color===line;
 if(quote||tree)return;
 check(sides.filter(side=>side.width>1).length!==1,label+' thick side border: '+JSON.stringify(sides));
 if(sides.length===1)equal(sides[0].color,line,label+' single-side divider color');
 check(sides.every(side=>side.color===sides[0].color),label+' mixed side colors: '+JSON.stringify(sides));
 if(sides.length<4)check(sides.every(side=>side.width<=1&&side.color===line),label+' colored side border: '+JSON.stringify(sides));
}
function corners(el,s,label,r=el.getBoundingClientRect()){
 const names=['borderTopLeftRadius','borderTopRightRadius','borderBottomLeftRadius','borderBottomRightRadius'];
 const circle=Math.abs(r.width-r.height)<.1 && names.every(name=>s[name].split(' ').every(part=>part==='50%' || (!part.includes('%')&&parseFloat(part)>=r.width/2)));
 for(const name of names){
  const value=s[name];
  check(['0px','4px','6px','8px'].includes(value)||circle,label+' '+name+': '+value+' on '+r.width+'×'+r.height);
 }
}
function appearance(){
 settingsShape();contrastRules();banRules();
 const line=probe('color','var(--line)'),pop=probe('boxShadow','var(--shadow-pop)'),ring=probe('boxShadow','inset 0 0 0 1px var(--accent-ring)'),focus=probe('boxShadow','0 0 0 2px var(--accent-soft)');
 for(const el of all('*').filter(visible)){
  const label=selector(el),s=w().getComputedStyle(el);
  check(parseFloat(s.fontWeight)<=600,label+' font-weight: '+s.fontWeight);
  check(parseFloat(s.fontSize)>=11,label+' font-size: '+s.fontSize);
  corners(el,s,label);borders(el,s,label,line);
  if(s.boxShadow!=='none'){
   const floating=el.matches('[popover],dialog,[role=menu],[role=listbox],[role=tooltip],.toast,#quota-list,.log-new');
   const segment=el.matches('.segments .active')&&s.boxShadow===probe('boxShadow','inset 0 0 0 1px var(--line)');
   const input=el.matches('input,select,textarea')&&el.matches(':focus');
   check((floating&&s.boxShadow===pop)||segment||s.boxShadow===ring||(input&&s.boxShadow===focus),label+' box-shadow: '+s.boxShadow);
  }
  for(const pseudo of ['::before','::after']){
   const ps=w().getComputedStyle(el,pseudo);
   if(ps.content==='none'||ps.content==='normal'||ps.display==='none')continue;
   check(!ps.backgroundImage.includes('gradient'),'(as) decorative gradient '+label+pseudo);
   check(parseFloat(ps.fontWeight)<=600 && parseFloat(ps.fontSize)>=11,label+pseudo+' font: '+ps.font);
   borders(el,ps,label+pseudo,line);
   corners(el,ps,label+pseudo,{width:parseFloat(ps.width),height:parseFloat(ps.height)});
   check(ps.boxShadow==='none'||ps.boxShadow===ring,label+pseudo+' box-shadow: '+ps.boxShadow);
  }
  elements++;
 }
 const root=d().documentElement,body=d().body;
 check(Math.max(root.scrollWidth,body.scrollWidth)<=w().innerWidth+1,'page scrollWidth: '+root.scrollWidth+'/'+body.scrollWidth);
 check(Math.max(root.scrollHeight,body.scrollHeight)<=w().innerHeight+1,'page scrollHeight: '+root.scrollHeight+'/'+body.scrollHeight);
}
// WCAG luminance: never round a ratio before comparing it to the threshold.
const rgba=value=>{const n=value.match(/[\d.]+/g).map(Number);return n.length===3?[...n,1]:n;};
const over=(front,back)=>front.slice(0,3).map((v,i)=>v*front[3]+back[i]*(1-front[3])).concat(1);
function ratio(a,b){
 const lum=c=>c.slice(0,3).map(v=>v/255).map(v=>v<=.04045?v/12.92:((v+.055)/1.055)**2.4).reduce((sum,v,i)=>sum+v*[.2126,.7152,.0722][i],0);
 const x=lum(a),y=lum(b);return (Math.max(x,y)+.05)/(Math.min(x,y)+.05);
}
function backdrop(el,cache){
 if(!el)return [255,255,255,1];
 if(cache.has(el))return cache.get(el);
 const bg=over(rgba(w().getComputedStyle(el).backgroundColor),backdrop(el.parentElement,cache));cache.set(el,bg);return bg;
}
function contrastValue(color,bg,min,label){
 const value=ratio(over(rgba(color),bg),bg);check(value>=min,'(ar) '+label+' contrast '+value+' < '+min+'; '+color+' on '+bg);
}
const hasText=el=>[...el.childNodes].some(n=>n.nodeType===3&&n.textContent.trim());
function contrastRules(){
 const cache=new Map(),failures=[];
 const measure=(...args)=>{try{contrastValue(...args);}catch(error){failures.push(error.message);}};
 for(const el of all('body *').filter(visible)){
  if(!el.checkVisibility({opacityProperty:true})||el.closest('svg'))continue;
  const s=w().getComputedStyle(el),bg=backdrop(el,cache),label=selector(el);
  if(hasText(el)||el.matches('input:not([type=checkbox]):not([type=radio]):not([type=range]):not([type=file]),textarea,select'))measure(s.color,bg,4.5,label+' text');
  if(el.matches('input[placeholder],textarea[placeholder]')&&!el.value)measure(w().getComputedStyle(el,'::placeholder').color,bg,4.5,label+' placeholder');
  for(const pseudo of ['::before','::after']){
   const ps=w().getComputedStyle(el,pseudo);
   if(ps.display!=='none'&&!['none','normal','""'].includes(ps.content))measure(ps.color,over(rgba(ps.backgroundColor),bg),4.5,label+pseudo);
  }
  if(el.matches('input:not([type=range]):not([type=checkbox]):not([type=radio]),textarea,select')){
   for(const side of ['Top','Right','Bottom','Left'])if(parseFloat(s['border'+side+'Width'])>0)measure(s['border'+side+'Color'],bg,3,label+' input border '+side);
  }
  if(s.boxShadow.includes('inset')&&!el.matches('.segments .active')){
   const color=s.boxShadow.match(/rgba?\([^)]+\)/)?.[0];if(color)measure(color,bg,3,label+' selection ring');
  }
 }
 for(const icon of all('svg[data-icon]').filter(visible)){
  if(!icon.checkVisibility({opacityProperty:true}))continue;
  // Status symbols have no adjacent readable label; dots with state text are exempt.
  const parent=icon.parentElement;
  if(!hasText(parent)||parent.matches('.icon-btn,.toast-icon'))measure(w().getComputedStyle(icon).color,backdrop(parent,cache),3,selector(parent)+' standalone icon');
 }
 check(!failures.length,failures.slice(0,30).join('\n'));
}
function smallStateText(){
 const names=['pending','ready','running','blocked','done','warn'],colors=names.map(name=>probe('color','var(--'+name+')'));
 const candidates=all('body *').filter(el=>visible(el)&&hasText(el)&&parseFloat(w().getComputedStyle(el).fontSize)<15);
 const root=d().documentElement,saved=root.style.cssText,style=d().createElement('style');
 // Dark --muted equals --pending, and --add-text equals --done. Resolve token
 // provenance as well as literal colors; do not exempt forbidden state-token text
 // merely because a neutral or a *-text token happens to have the same RGB value.
 const neutral=[...w().getComputedStyle(root)].filter(name=>name.endsWith('-text')).concat(['--text','--text-sub','--muted','--on-accent']);
 style.textContent='*,*::before,*::after{transition:none!important}';d().head.append(style);
 try{
  for(const name of neutral)root.style.setProperty(name,'rgb(1,2,3)');
  for(const name of names)root.style.setProperty('--'+name,'rgb(4,5,6)');
  for(const el of candidates){const color=w().getComputedStyle(el).color;check(color!=='rgb(4, 5, 6)'&&!colors.includes(color),'(as) small state text '+selector(el));}
 }finally{root.style.cssText=saved;void d().body.offsetWidth;style.remove();}
}
function banRules(){
 smallStateText();
 for(const el of all('body *').filter(visible)){
  const s=w().getComputedStyle(el),label=selector(el);
  // The stepped effort track is functional, not a decorative surface.
  check(!s.backgroundImage.includes('gradient')||el.matches('.effort-control input[type=range]'),'(as) decorative gradient '+label);
  if(el.matches('.badge,.chip')){const r=el.getBoundingClientRect();check(Math.abs(r.width-r.height)<.1||!['borderTopLeftRadius','borderTopRightRadius','borderBottomLeftRadius','borderBottomRightRadius'].some(k=>parseFloat(s[k])>=999),'(as) pill badge '+label);}
  if(el.matches('[role=tab],[data-detail-tab],[data-project-tab],.tabs button,.settings-nav a')){
   check(!s.textDecorationLine.includes('underline')&&parseFloat(s.borderBottomWidth)<=parseFloat(s.borderTopWidth),'(as) tab underline '+label);
   for(const pseudo of ['::before','::after']){const ps=w().getComputedStyle(el,pseudo);check(ps.content==='none'||ps.content==='normal'||ps.display==='none'||parseFloat(ps.height)>2,'(as) tab underline pseudo '+label);}
  }
  if(el.matches('tr,[role=row]'))equal(s.opacity,'1','(as) row opacity '+label);
  if(el.matches('button')&&/연결.*해제/.test(el.getAttribute('aria-label')||el.textContent))check(!el.querySelector('[data-icon=trash]'),'(as) disconnect trash '+label);
 }
 // A real one-line toolbar, not two rows hidden inside a 40px clipped shell.
 const bar=$('#filters');
 if(bar){const bs=w().getComputedStyle(bar);equal(bs.flexWrap,'nowrap','(as) toolbar wrap');
  for(const el of [...bar.children].filter(visible)){const r=el.getBoundingClientRect(),b=bar.getBoundingClientRect();check(r.top>=b.top-1&&r.bottom<=b.bottom+1,'(as) toolbar second line '+selector(el));}
 }
}
function sweepDetectors(){
 const el=d().createElement('div');el.textContent='검사';d().body.append(el);
 try{
  el.style.cssText='color:rgb(180,180,180);background:white';rejects(contrastRules,'low text contrast','text contrast');
  el.style.cssText='color:var(--running);font-size:12px';rejects(banRules,'small state color','small state text');
  el.style.cssText='background-image:linear-gradient(red,blue)';rejects(banRules,'decorative gradient','decorative gradient');
  el.className='badge';el.style.cssText='width:100px;height:20px;border-radius:999px';rejects(banRules,'pill badge','pill badge');
  el.className='';el.style.cssText='background:white;color:black;box-shadow:inset 0 0 0 1px #eee';rejects(contrastRules,'faint selected ring','selection ring');
  el.setAttribute('role','tab');el.style.cssText='text-decoration:underline';rejects(banRules,'tab underline','tab underline');
  el.removeAttribute('role');el.setAttribute('role','row');el.style.cssText='opacity:.4';rejects(banRules,'dim row','row opacity');
 }finally{el.remove();}
 const button=d().createElement('button'),icon=$('svg[data-icon]').cloneNode(true);button.setAttribute('aria-label','연결 해제');icon.dataset.icon='trash';button.append(icon);d().body.append(button);
 try{rejects(banRules,'disconnect trash','disconnect trash');button.style.cssText='background:white;color:#ddd';rejects(contrastRules,'faint standalone icon','standalone icon');}finally{button.remove();}
 const input=d().createElement('input');input.style.cssText='border:1px solid #eee;background:white';d().body.append(input);
 try{rejects(contrastRules,'faint input border','input border');}finally{input.remove();}
 // Translucent layers must be composed in ancestor order, not against white.
 const outer=d().createElement('div'),inner=d().createElement('span');outer.style.background='rgb(10,20,30)';inner.style.background='rgba(200,100,50,.5)';outer.append(inner);d().body.append(outer);
 try{equal(backdrop(inner,new Map()).join(','),'105,60,40,1','alpha composition');rejects(()=>contrastValue('rgb(118.7345909,118.7345909,118.7345909)',[255,255,255,1],4.5,'boundary'),'unrounded 4.495','contrast');}finally{outer.remove();}
 metrics.push('(ar/as) contrast, alpha composition, unrounded threshold and forbidden-style negative controls');
}
async function sweepHoverDetectors(){
 const button=d().createElement('button'),style=d().createElement('style');button.className='standard-bad-hover';button.style.cssText='position:fixed;top:0;left:0';button.textContent='검사';d().body.append(button);d().head.append(style);
 const segment=d().createElement('div');segment.className='segments';segment.style.cssText='position:fixed;top:40px;left:0';segment.innerHTML='<button class="active">선택</button>';d().body.append(segment);
 try{for(const [rule,expected] of [
  ['button.standard-bad-hover:hover{background:#123456}','control hover background'],
  ['button.standard-bad-hover:hover{background:var(--bg-hover);color:#123456}','hover text color'],
  ['tr[data-task].selected:hover{background:var(--bg-hover)}','selected tint'],
  ['.segments .active:hover{background:var(--bg-hover)}','selected control hover']
 ]){
  style.textContent=rule;let error;try{await hoverStates();}catch(e){error=e;}
  check(error?.message.includes(expected),'hover detector missed '+rule+': '+error);metrics.push('CSSOM rejects '+expected);
 }}finally{button.remove();style.remove();segment.remove();}
}
// Supplement the per-screen DOM sweep with the fixed token matrix once per theme.
// tokens() still validates those same token values on every screen.
function surfaceChecks(){
 const canvas=d().createElement('div');canvas.style.cssText='position:fixed;left:0;top:0';d().body.append(canvas);
 try{for(const base of ['bg','bg-sub'])for(const face of ['bg','bg-sub','bg-hover','bg-active','accent-soft','accent-strong']){
  canvas.style.background='var(--'+base+')';const child=d().createElement('span');child.style.background='var(--'+face+')';canvas.append(child);
  const bg=backdrop(child,new Map());for(const token of face==='accent-strong'?['text']:['text','text-sub'])contrastValue(probe('color','var(--'+token+')'),bg,4.5,base+'/'+face+'/'+token);
  contrastValue(probe('color','var(--line-strong)'),bg,3,base+'/'+face+'/input border');child.remove();
 }}finally{canvas.remove();}
}
function selectedStyle(el){
 const s=w().getComputedStyle(el),label=selector(el),sub=probe('color','var(--text-sub)');
 colorEqual(s.backgroundColor,probe('color','var(--accent-soft)'),label+' selected tint');
 equal(s.boxShadow,probe('boxShadow','inset 0 0 0 1px var(--accent-ring)'),label+' selected ring');
 for(const meta of [...el.querySelectorAll('small,.muted,.mono,.subtext,time')].filter(visible))colorEqual(w().getComputedStyle(meta).color,sub,selector(meta)+' selected meta');
}
function transitions(){
 void d().body.offsetWidth;
 for(const animation of d().getAnimations())if(animation instanceof w().CSSTransition)animation.finish();
 void d().body.offsetWidth;
}
const forbidden=/[▸▾▲▼⚡ϟ×✓↓→❚▶]|\p{Extended_Pictographic}/u;
function appText(el){
 const walk=d().createTreeWalker(el,w().NodeFilter.SHOW_TEXT);let text='',node;
 while((node=walk.nextNode()))if(!node.parentElement.closest('[data-user],svg'))text+=node.textContent;
 return text;
}
function iconRules(){
 for(const svg of all('svg[data-icon],button svg')){
  const label=selector(svg);equal(svg.getAttribute('viewBox'),'0 0 24 24',label+' viewBox');equal(svg.getAttribute('stroke'),'currentColor',label+' stroke');
  equal(svg.getAttribute('stroke-width'),'2.25',label+' stroke width');
  for(const el of [svg,...svg.querySelectorAll('*')])for(const attr of ['fill','stroke','color','style']){
   const value=el.getAttribute(attr);check(!value||['none','currentColor'].includes(value),label+' hardcoded '+attr+': '+value);
  }
 }
 for(const button of all('button').filter(visible)){
  const copy=button.cloneNode(true);copy.querySelectorAll('svg,#inbox-count').forEach(el=>el.remove());
  if(copy.textContent.trim()&&!button.matches('.icon-btn'))continue;
  const label=button.getAttribute('aria-label');check(label&&label.trim(),selector(button)+' missing aria-label');
  equal(button.dataset.tip,label,selector(button)+' tooltip name');check(!button.hasAttribute('title'),selector(button)+' duplicate title');
  if(!w().matchMedia('(hover: none)').matches&&!button.closest('#toolbar-menu,#bottom-tabs')){const r=button.getBoundingClientRect();check(r.width===r.height&&[24,28].includes(r.width),selector(button)+' icon size '+r.width+'×'+r.height);}
 }
 for(const block of all('.detail-toolbar,.detail-actions,.design-compose-entry,.model-line,#top-right,.bulk-execution'))check([...block.querySelectorAll(':scope >button.icon-btn')].filter(visible).length<=3,selector(block)+' needs more menu');
 for(const el of all('[data-tip]'))equal(el.dataset.tip,el.getAttribute('aria-label'),selector(el)+' data-tip name');
 const labels='button,thead th,.badge,.chip,nav a,.segments,[role=menuitem],[role=tab],.nav-label,#filters,#counts,.inbox-kind';
 for(const el of all(labels).filter(visible)){
  if(!el.closest('[data-user]'))check(!forbidden.test(appText(el)),selector(el)+' symbol label: '+appText(el));
  if(el.matches('.icon-btn,[data-tip]')){const label=el.closest('[data-user]')?el.dataset.appLabel:el.getAttribute('aria-label');if(label)check(!forbidden.test(label),selector(el)+' symbol name');}
 }
}
async function focusTips(){
 for(const button of all('button.icon-btn,[data-tip]').filter(el=>visible(el)&&!el.disabled&&!el.closest('[inert]')&&!(d().querySelector('dialog[open]')&&!el.closest('dialog')))){
  button.focus({preventScroll:true});
  check(d().activeElement===button,selector(button)+' could not focus');
  const tip=$('#control-tip');check(tip&&visible(tip),selector(button)+' focus tooltip hidden');
  equal(tip.textContent,button.getAttribute('aria-label'),selector(button)+' focus tooltip text');
  const ids=(button.getAttribute('aria-describedby')||'').split(' ');check(ids.includes(tip.id),selector(button)+' tooltip description missing');
  const r=tip.getBoundingClientRect();check(r.left>=0&&r.right<=w().innerWidth+1&&r.top>=0&&r.bottom<=w().innerHeight+1,selector(button)+' tooltip outside viewport '+JSON.stringify(r.toJSON()));
  button.blur();
 }
}
const englishWords=/\b(Blocked|Running|Ready|Pending|Done|paused|waiting|active|stopping|unselected|Implementer|Reviewer|Maestro|Briefer|Designer|Curator|Retro)\b/i;
function wordRules(){
 const labels='table,#counts,.badge,.chip,.detail-state,.run-heading,.run-nested-heading,.role h2,.role-inherited,.inbox-kind';
 for(const el of all(labels).filter(visible)){
  const copy=el.cloneNode(true);copy.querySelectorAll('[data-user],code,pre,.error-text').forEach(node=>node.remove());
  const walker=d().createTreeWalker(copy,w().NodeFilter.SHOW_TEXT),texts=[];
  while(walker.nextNode())texts.push(walker.currentNode.textContent);
  if(!el.closest('[data-user]'))check(!englishWords.test(texts.join(' ')),selector(el)+' English state/role: '+texts.join(' '));
 }
 const relativeText=/^(?:관측 |완료 )?(?:방금|\d+분(?: 이내)? (?:전|후)|\d+시간(?: \d+분)? (?:전|후)|\d+일 (?:전|후))$/;
 for(const el of all('body *').filter(el=>visible(el)&&!el.children.length&&!el.closest('[data-user],#control-tip'))){
  if(relativeText.test(el.textContent.trim()))check(el.matches('time[datetime][data-tip][tabindex="0"]'),selector(el)+' relative time semantics');
 }
 for(const el of all('time[data-tip]').filter(visible)){
  check(el.hasAttribute('datetime')&&Number.isFinite(Date.parse(el.dateTime)),selector(el)+' invalid datetime');
  equal(el.getAttribute('tabindex'),'0',selector(el)+' time focus');
  const parts=new Intl.DateTimeFormat('sv-SE',{timeZone:'Asia/Seoul',year:'numeric',month:'2-digit',day:'2-digit',hour:'2-digit',minute:'2-digit',hourCycle:'h23'}).format(new Date(el.dateTime));
  equal(el.dataset.tip,parts+' KST',selector(el)+' absolute KST');
  el.focus({preventScroll:true});check(d().activeElement===el,selector(el)+' time focus failed');
  const tip=$('#control-tip');check(tip&&visible(tip),selector(el)+' absolute tooltip hidden');equal(tip.textContent,parts+' KST',selector(el)+' absolute tooltip');el.blur();
  const address=w().location.href;
  el.dispatchEvent(new (w().PointerEvent)('pointerdown',{bubbles:true,pointerType:'touch'}));el.click();
  check(d().activeElement===el&&el.isConnected&&w().location.href===address,selector(el)+' timestamp tap activated container');
  check(visible(tip),selector(el)+' tap tooltip hidden');equal(tip.textContent,parts+' KST',selector(el)+' tap absolute tooltip');el.blur();
 }
 const roles={designer:'설계자',implementer:'구현자',reviewer:'검토자',maestro:'조율자',briefer:'보고자',curator:'정리자',retro:'회고자'};
 for(const el of all('.role[data-role]').filter(visible))equal(el.querySelector('h2').textContent,roles[el.dataset.role],selector(el)+' Korean role');
 for(const el of all('td,.count').filter(visible))equal(w().getComputedStyle(el).fontVariantNumeric,'tabular-nums',selector(el)+' numeric alignment');
}
function wordDetectors(){
 const el=d().createElement('span');el.className='badge';el.textContent='Blocked';d().body.append(el);
 try{rejects(wordRules,'English state detector','English state/role');el.setAttribute('data-user','');wordRules();}finally{el.remove();}
 const stage=all('td[data-col=stage] .subtext:not([data-user])').find(visible);check(stage,'generated stage fixture missing');const text=stage.textContent;
 try{stage.textContent='Running';rejects(wordRules,'generated stage detector','English state/role');}finally{stage.textContent=text;}
 const time=d().createElement('span');time.textContent='3분 전';d().body.append(time);
 try{rejects(wordRules,'relative element detector','relative time semantics');}finally{time.remove();}
 metrics.push('English generated state rejected; user original retained; relative time KST focus checked on each screen');
}
async function controlsAndStates(){
 iconRules();wordRules();await focusTips();
 for(const button of all('.compose-row button,[data-action="inbox-dismiss-all"]').filter(visible)){
  check(button.matches('.small-label'),selector(button)+' missing small-label');
  const style=w().getComputedStyle(button);equal(button.getBoundingClientRect().height,24,selector(button)+' small-label height');
  equal(style.fontSize,'12px',selector(button)+' small-label font');equal(style.paddingLeft,'8px',selector(button)+' small-label padding');
 }
 const handle=all('.column-size').find(el=>visible(el)&&!el.closest('[inert]'));
 if(handle){
  handle.focus({preventScroll:true});await transitions();
  check(d().activeElement===handle&&handle.matches(':focus-visible'),'column separator did not receive visible focus');
  const style=w().getComputedStyle(handle);
  equal(style.outlineWidth,'2px','column separator focus width');equal(style.outlineStyle,'solid','column separator focus style');
  colorEqual(style.outlineColor,probe('color','var(--accent)'),'column separator focus color');equal(style.outlineOffset,'2px','column separator focus offset');
  appearance();handle.blur();await transitions();
 }
 bulkButtons();
 for(const el of all('tr.selected,.graph-node.selected,#sidebar a.active,.settings-nav a.active,.design-chat.active,#quota-list .quota-account.selected').filter(visible))selectedStyle(el);
 for(const el of all('.icon-btn').filter(el=>visible(el)&&!el.closest('#toolbar-menu,#bottom-tabs'))){

  const r=el.getBoundingClientRect();check(r.width===r.height&&[24,28].includes(r.width),selector(el)+' icon button: '+r.width+'×'+r.height);
 }
 const input=all('input:not([type=checkbox]):not([type=radio]):not([type=range]):not([type=file]):not([type=hidden]),select,textarea').find(el=>visible(el)&&!el.closest('[inert]'));
 if(input){
  const label=selector(input);colorEqual(w().getComputedStyle(input).borderTopColor,probe('color','var(--line-strong)'),label+' input border');
  input.focus({preventScroll:true});await transitions();
  colorEqual(w().getComputedStyle(input).borderTopColor,probe('color','var(--accent)'),label+' focused border');
  equal(w().getComputedStyle(input).boxShadow,probe('boxShadow','0 0 0 2px var(--accent-soft)'),label+' focused ring');
  input.blur();await transitions();
 }
}
function bulkButtons(){
 for(const button of all('.bulk-execution button:not(.execution-icon)').filter(visible))equal(button.getBoundingClientRect().height,24,selector(button)+' bulk button height');
 for(const el of all('.until.small-label').filter(visible)){const style=w().getComputedStyle(el);equal(style.paddingLeft,'8px','until padding');equal(el.getBoundingClientRect().height,24,'until height');check(el.scrollWidth<=el.clientWidth,'until label clipped');}
 const button=all('#goal-data .bulk-execution button:not(.execution-icon)').find(visible);
 if(!button)return;
 const text=button.textContent,width=button.style.width;
 try{
  button.textContent='긴 동작 문구가 여러 줄로 표시되어도 글자를 자르지 않습니다';button.style.width='80px';
  check(button.getBoundingClientRect().height>24&&button.scrollHeight<=button.clientHeight+1&&button.scrollWidth<=button.clientWidth+1,'goal bulk button must grow for wrapped text');
  appearance();
 }finally{button.textContent=text;button.style.width=width;}
}
async function hoverStates(){
 transitions(); // Snapshot the stable unhovered state, including after a theme change.
 // Resolve each fixed theme color once, not through a DOM insertion per assertion.
 const colors=Object.fromEntries(['bg-hover','text','text-sub','accent-fill','on-accent','danger-text','danger-icon','danger'].map(name=>[name,probe('color','var(--'+name+')')]));
 // Preserve CSSOM source order and specificity; only replace the pseudo-class.
 // Remote debugging is deliberately not used to synthesize a pointer.
 const changes=[];
 for(const sheet of d().styleSheets)for(let i=0;i<sheet.cssRules.length;i++){
  const text=sheet.cssRules[i].cssText;if(!text.includes(':hover'))continue;
  changes.push({sheet,i,text});sheet.deleteRule(i);sheet.insertRule(text.replaceAll(':hover','.standard-hover'),i);
 }
 const targets=all('tr[data-task],tr[data-project],tr[data-compare][tabindex],.graph-node,#sidebar nav a,#project-list a,#quota-list .quota-account,.settings-nav a,.design-chat,.inbox-item,.model-menu [role=option],#engine-menu .btn').filter(visible);
 const handles=all('.column-size').filter(visible);
 const controls=all('button:not(:disabled),.btn').filter(el=>visible(el)&&!targets.includes(el));
 const textNodes=all('body *').filter(el=>visible(el)&&hasText(el)&&!el.closest('svg'));
 const original=new Map(textNodes.map(el=>[el,w().getComputedStyle(el).color]));
 const chosen=new Map(controls.filter(el=>el.matches('.active,[aria-pressed=true]')).map(el=>{
  const s=w().getComputedStyle(el);return [el,{backgroundColor:s.backgroundColor,color:s.color,boxShadow:s.boxShadow}];
 }));
 for(const el of [...targets,...handles,...controls])el.classList.add('standard-hover');
 try{
  await transitions();
  for(const el of [...targets,...controls].filter(el=>el.matches('.btn-danger,.menu-danger')))colorEqual(w().getComputedStyle(el).color,colors['danger-text'],selector(el)+' danger text hover color');
  for(const el of targets){
   if(el.matches('.selected,.active'))selectedStyle(el);
   else {
    colorEqual(w().getComputedStyle(el).backgroundColor,colors['bg-hover'],selector(el)+' hover');
    for(const meta of [...el.querySelectorAll('small,.muted,.mono,.subtext,time')].filter(visible))colorEqual(w().getComputedStyle(meta).color,colors['text-sub'],selector(meta)+' hover meta');
   }
  }
  for(const el of controls){
   const style=w().getComputedStyle(el),label=selector(el);
   if(chosen.has(el)){
    for(const [property,value] of Object.entries(chosen.get(el)))equal(style[property],value,label+' selected control hover '+property);
   }else{
    const primary=el.matches('.btn-accent');
    colorEqual(style.backgroundColor,colors[primary?'accent-fill':'bg-hover'],label+' control hover background');
    if(primary)colorEqual(style.color,colors['on-accent'],label+' primary hover color');
    if(el.matches('.icon-btn.icon-danger'))colorEqual(style.color,colors[theme==='dark'?'danger':'danger-icon'],label+' danger hover color');
   }
  }
  for(const el of textNodes){
   const color=w().getComputedStyle(el).color;
   if(color!==original.get(el))check(['text','text-sub'].some(name=>color===colors[name]),'(ar) hover text color '+selector(el)+': '+color);
  }
  appearance();
  const rows=targets.filter(el=>el.matches('tr[data-task]:not(.selected)'));
  try{for(const row of rows){row.classList.add('selected');selectedStyle(row);}if(rows.length)contrastRules();}
  finally{for(const row of rows)row.classList.remove('selected');}
 }finally{
  for(const el of [...targets,...handles,...controls])el.classList.remove('standard-hover');
  for(const {sheet,i,text} of changes){sheet.deleteRule(i);sheet.insertRule(text,i);}
 }
 await transitions();
}
function rejects(run,label,expected){
 let error;try{run();}catch(e){error=e;}
 check(error&&error.message.includes(expected),'checker did not reject '+label+' at '+expected+': '+error);metrics.push(label);
}
function checkDetectors(){
 const root=d().documentElement;
 root.style.setProperty('--running','#000');
 try{rejects(tokens,'token','token --running');}finally{root.style.removeProperty('--running');}
 for(const style of ['font-weight:700','font-size:10px','border-radius:10px','border-radius:4px / 5px','width:30px;height:20px;border-radius:50%','width:20px;height:20px;border-top-left-radius:50%','border:1px solid var(--line);border-left-width:3px','border:1px solid var(--line);border-left-color:red','border-left:1px solid red','box-shadow:inset 4px 0 var(--accent)','box-shadow:var(--shadow-pop)']){
  const el=d().createElement('div');el.className='standard-bad';el.style.cssText='position:fixed;top:0;left:0;width:30px;height:20px;'+style;d().body.append(el);
  try{rejects(appearance,style,'div.standard-bad');}finally{el.remove();}
 }
 root.style.minWidth=(w().innerWidth+10)+'px';
 try{rejects(appearance,'page overflow','page scrollWidth');}finally{root.style.minWidth='';}
}
function iconDetectors(){
 const el=d().createElement('button');el.className='icon-btn standard-icon';el.style.cssText='position:fixed;top:4px;left:4px';el.innerHTML=$('svg[data-icon]').outerHTML;d().body.append(el);
 try{
  rejects(iconRules,'missing icon name','missing aria-label');
  el.setAttribute('aria-label','검사');el.dataset.tip='다름';rejects(iconRules,'tooltip mismatch','tooltip name');el.dataset.tip='검사';
  el.title='검사';rejects(iconRules,'native tooltip','duplicate title');el.removeAttribute('title');
  const svg=el.querySelector('svg');svg.setAttribute('viewBox','0 0 16 16');rejects(iconRules,'old icon grid','viewBox');svg.setAttribute('viewBox','0 0 24 24');
  svg.setAttribute('stroke','red');rejects(iconRules,'icon color','stroke');svg.setAttribute('stroke','currentColor');
  svg.firstElementChild.setAttribute('fill','#000');rejects(iconRules,'path color','hardcoded fill');svg.firstElementChild.removeAttribute('fill');
  if(!w().matchMedia('(hover: none)').matches){el.style.width='30px';rejects(iconRules,'icon dimensions','icon size');el.style.width='';}
  el.className='standard-icon';el.removeAttribute('data-tip');el.textContent='표시 ⚡';rejects(iconRules,'emoji label','symbol label');
  el.textContent='표시 ▲';rejects(iconRules,'symbol label','symbol label');
  el.setAttribute('data-user','');iconRules();metrics.push('emoji user data excluded, app symbols rejected');
 }finally{el.remove();}
}
async function tipEvents(){
 const el=d().createElement('button');el.className='icon-btn';el.title='단축 동작 (Ctrl+Enter)';el.innerHTML=$('svg[data-icon]').outerHTML;d().body.append(el);
 const tip=()=>$('#control-tip');
 try{
  await wait(()=>el.dataset.tip);equal(el.getAttribute('aria-label'),'단축 동작 (Ctrl+Enter)','title-only accessible name');check(!el.hasAttribute('title'),'title-only duplicate tooltip');
  el.dispatchEvent(new (w().PointerEvent)('pointerover',{bubbles:true,pointerType:'mouse'}));
  d().dispatchEvent(new (w().Event)('scroll'));w().dispatchEvent(new (w().Event)('resize'));
  await new Promise(resolve=>setTimeout(resolve,150));check(!visible(tip()),'hover tooltip before delay');
  await wait(()=>visible(tip()));equal(tip().textContent,el.getAttribute('aria-label'),'hover tooltip');check(tip().querySelector('kbd'),'dim shortcut missing');
  check(Number(w().getComputedStyle(tip().querySelector('kbd')).opacity)<1,'shortcut not muted');
  el.dispatchEvent(new (w().PointerEvent)('pointerout',{bubbles:true,pointerType:'mouse'}));check(!visible(tip()),'hover tooltip not dismissed');
  el.focus();check(visible(tip()),'immediate focus tooltip');el.setAttribute('aria-label','바뀐 동작');await wait(()=>tip().textContent==='바뀐 동작');equal(el.dataset.tip,'바뀐 동작','dynamic tooltip label');
  el.dispatchEvent(new (w().KeyboardEvent)('keydown',{key:'Escape',bubbles:true}));check(!visible(tip()),'Escape tooltip');check(d().activeElement===el,'tooltip stole focus');
  el.blur();el.remove();
  const span=d().createElement('span');span.dataset.tip='상태 설명';span.textContent='설명';d().body.append(span);
  try{
   await wait(()=>span.getAttribute('tabindex')==='0');span.focus();check(visible(tip()),'data-tip focus');equal(tip().textContent,'상태 설명','data-tip name');
   span.dataset.tip='바뀐 상태 설명';await wait(()=>tip().textContent==='바뀐 상태 설명');equal(span.getAttribute('aria-label'),'바뀐 상태 설명','updated data-tip name');span.blur();
   let changes=0;const observer=new (w().MutationObserver)(records=>changes+=records.length);
   observer.observe(tip(),{childList:true,subtree:true});
   try{
    for(const name of ['설명(참고)','설명  (참고)','동작  (Ctrl+Enter)']){
     span.dataset.tip=name;await wait(()=>span.getAttribute('aria-label')===name);span.focus();
     // Compare synchronously so even a broken observer cannot starve cleanup.
     equal(tip().textContent,name,'tooltip must retain original spacing');
     check(tip().querySelector('kbd'),'parenthetical suffix missing');
     equal(w().getComputedStyle(tip()).whiteSpace,'pre-wrap','tooltip whitespace rendering');
     await new Promise(resolve=>setTimeout(resolve,0));const before=changes;
     const probe=d().createElement('span');d().body.append(probe);
     try{await new Promise(resolve=>setTimeout(resolve,0));equal(changes,before,'unrelated mutation rewrote tooltip');}finally{probe.remove();}
     span.blur();
    }
   }finally{observer.disconnect();}
  }finally{span.remove();}
  el.style.cssText='position:fixed;top:4px;left:4px';d().body.append(el);
  const danger=d().createElement('button'),menu=d().createElement('div');danger.className='btn-danger';danger.textContent='Goal 닫기';danger.style.cssText=el.style.cssText;
  menu.className='model-menu';menu.setAttribute('role','listbox');menu.style.cssText='position:fixed;top:40px;left:4px';menu.innerHTML='<button role="option" class="menu-danger">삭제</button>';d().body.append(danger,menu);
  const before=theme;
  try{
   for(theme of ['light','dark']){
    d().documentElement.dataset.theme=theme;
    for(const kind of ['icon-danger','btn-accent']){el.classList.add(kind);await hoverStates();el.classList.remove(kind);}
    el.setAttribute('aria-pressed','true');try{await hoverStates();}finally{el.removeAttribute('aria-pressed');}
   }
  }finally{theme=before;d().documentElement.dataset.theme=before;danger.remove();menu.remove();}
  metrics.push('synthetic pointer hover: delayed; focus: immediate; dynamic name, shortcut, Escape, data-tip; parentheses spacing and stable observer; primary/danger icon hover, danger text controls/menu targets and pressed-state retention in both themes');
 }finally{el.remove();}
}
function shellGeometry(){
 const bar=$('#filters'),r=bar.getBoundingClientRect();
 equal(r.height,40,'(n) toolbar height');
 const boxes=[...bar.children].filter(visible).map(el=>el.getBoundingClientRect());
 check(Math.max(...boxes.map(r=>r.top))<Math.min(...boxes.map(r=>r.bottom)),'(n) toolbar children not in one row');
 for(const box of boxes)check(box.left>=r.left&&box.right<=r.right+1,'(q) toolbar child outside horizontal bounds');
 equal(w().getComputedStyle(bar).paddingLeft,'12px','toolbar left padding');equal(w().getComputedStyle(bar).paddingRight,'12px','toolbar right padding');
 const width=$('#sidebar').getBoundingClientRect().width;
 check((w().innerWidth<689?[0]:w().innerWidth<1024?[48]:[48,220]).includes(width),'(o) sidebar width '+width);
 for(const el of all('#filters input,#filters select,#filters button,#filters .segments,#toolbar-menu input,#toolbar-menu select,#toolbar-menu button,#toolbar-menu .segments').filter(visible)){
  const small=el.matches('.small-label,.segments button');
  equal(el.getBoundingClientRect().height,small?24:28,'(p) '+selector(el)+' height');
 }
 const title=w().getComputedStyle($('#title'));equal(title.fontSize,'15px','toolbar title size');equal(title.fontWeight,'600','toolbar title weight');
 equal(all('#counts [data-count]').map(el=>el.dataset.count).join(','),'pending,ready,running,blocked','summary flow order');
 for(const el of all('#counts .name').filter(visible))colorEqual(w().getComputedStyle(el).color,probe('color','var(--text-sub)'),'summary label');
 for(const el of all('#sidebar nav a.active .icon').filter(visible))colorEqual(w().getComputedStyle(el).color,probe('color','var(--accent)'),'selected nav icon');
}
async function shellInteraction(){
 const original=frame.width;
 frame.width='1440';await wait(()=>w().innerWidth===1440);await new Promise(r=>setTimeout(r,30));
 const folded=d().body.classList.contains('collapsed');
 $('#collapse').click();await wait(()=>$('#sidebar').getBoundingClientRect().width===(folded?220:48));
 const path=w().location.pathname+w().location.search;
 await new Promise(resolve=>{frame.onload=resolve;frame.src=path;});await wait(()=>$('#board tr[data-task]'));
 equal(d().body.classList.contains('collapsed'),!folded,'(o) fold after reload');
 $('#collapse').click();await wait(()=>$('#sidebar').getBoundingClientRect().width===(folded?48:220));
 frame.width='600';await wait(()=>visible($('#toolbar-more')));await new Promise(r=>setTimeout(r,30));shellGeometry();
 $('#toolbar-more').click();await wait(()=>$('#toolbar-menu').matches(':popover-open')&&$('#toolbar-more').getAttribute('aria-expanded')==='true');
 check(visible($('#counts'))&&$('#counts').closest('#toolbar-menu'),'(q) overflow summary unavailable');
 equal($('#toolbar-more').getAttribute('aria-expanded'),'true','more aria');
 const menuItems=[...$('#toolbar-menu').querySelectorAll('button:not(:disabled),select,input,a')].filter(visible);
 check(menuItems.length>1,'more menu actions missing');
 $('#toolbar-menu').dispatchEvent(new (w().KeyboardEvent)('keydown',{key:'End',bubbles:true,cancelable:true}));equal(d().activeElement,menuItems.at(-1),'more End');
 $('#toolbar-menu').dispatchEvent(new (w().KeyboardEvent)('keydown',{key:'Home',bubbles:true,cancelable:true}));equal(d().activeElement,menuItems[0],'more Home');
 $('#toolbar-menu').dispatchEvent(new (w().KeyboardEvent)('keydown',{key:'ArrowDown',bubbles:true,cancelable:true}));equal(d().activeElement,menuItems[1],'more ArrowDown');
 $('#toolbar-menu').dispatchEvent(new (w().KeyboardEvent)('keydown',{key:'Escape',bubbles:true,cancelable:true}));equal(d().activeElement,$('#toolbar-more'),'more Escape focus');
 await wait(()=>$('#toolbar-more').getAttribute('aria-expanded')==='false');
 check(visible($('#search-toggle')),'(q) search did not fold after secondary actions');
 const input=$('#search');$('#search-toggle').click();check(visible(input)&&d().activeElement===input,'search icon did not focus input');
 input.value='unchanged search';input.setSelectionRange(2,6);
 frame.width='610';await new Promise(r=>setTimeout(r,30));
 check(input===$('#search')&&input.isConnected&&d().activeElement===input&&input.selectionStart===2&&input.selectionEnd===6,'resize lost connected search/selection');
 input.dispatchEvent(new (w().KeyboardEvent)('keydown',{key:'Escape',bubbles:true}));check(!visible(input),'Escape did not close search');
 d().body.dispatchEvent(new (w().KeyboardEvent)('keydown',{key:'/',bubbles:true,cancelable:true}));check(visible(input)&&d().activeElement===input,'slash did not open search');
 const typed=new (w().KeyboardEvent)('keydown',{key:'/',bubbles:true,cancelable:true});input.dispatchEvent(typed);check(!typed.defaultPrevented,'slash intercepted while typing');
 equal(input.value,'unchanged search','search value after width change');input.value='';input.blur();
 input.dispatchEvent(new (w().KeyboardEvent)('keydown',{key:'Escape',bubbles:true}));
 const movedCounts=$('#counts');frame.width='2000';await wait(()=>$('#counts').parentElement===$('#toolbar-right'));
 check($('#counts')===movedCounts,'overflow controls replaced on expansion');
 frame.width=original;await new Promise(r=>setTimeout(r,30));shellGeometry();
 metrics.push({shell:{toolbarHeight:$('#filters').getBoundingClientRect().height,sidebarWidth:$('#sidebar').getBoundingClientRect().width,controls:[28,24],overflowViewport:600,checks:'(n–q) one row/horizontal bounds; 48/220 toggle + HTTP reload; more summary; search icon/slash; connected input and selection across resize'}});
}
async function splitLayout(){
 const original=frame.width;
 frame.width='1440';await wait(()=>w().innerWidth===1440);await new Promise(r=>setTimeout(r,30));
 if(d().body.classList.contains('collapsed'))$('#collapse').click();
 const row=$('#board tr[data-task]'),key=row.dataset.task;
 row.click();await wait(()=>$('#detail-facts h2'));await new Promise(r=>setTimeout(r,20));
 let panel=$('#detail'),handle=panel.querySelector('.panel-size');
 const rect=el=>el.getBoundingClientRect(),area=()=>rect($('#stage')).width;
 check(rect($('#content-wrap')).width>=480&&rect(panel).width>=420,'(r) split minimum widths');
 check(Math.abs(rect(panel).width-area()/2)<=1,'(r) default split not 50%');
 equal(rect(handle).width,4,'separator width');equal(w().getComputedStyle(handle).cursor,'col-resize','separator cursor');
 check(d().elementFromPoint(rect(handle).left+2,rect(handle).top+60)===handle,'split separator cannot receive pointer input');
 equal(handle.getAttribute('role'),'separator','separator role');equal(handle.getAttribute('aria-orientation'),'vertical','separator orientation');
 const start=rect(panel).width;
 const arrow=key=>handle.dispatchEvent(new (w().KeyboardEvent)('keydown',{key,bubbles:true,cancelable:true}));
 handle.focus();arrow('ArrowRight');check(rect(panel).width<start,'(r) ArrowRight did not resize');
 const resized=rect(panel).width,path=w().location.pathname+w().location.search;
 await new Promise(resolve=>{frame.onload=resolve;frame.src=path;});await wait(()=>$('#detail-facts h2'));
 panel=$('#detail');handle=panel.querySelector('.panel-size');await new Promise(r=>setTimeout(r,30));
 check(Math.abs(rect(panel).width-resized)<=1,'(r) panel width not retained across HTTP reload');
 for(let n=0;n<100;n++)arrow('ArrowLeft');
 check(rect($('#content-wrap')).width>=479.9&&rect(panel).width<=area()*.75+1,'resize maximum exceeded list minimum');
 for(let n=0;n<100;n++)arrow('ArrowRight');
 check(rect(panel).width>=420&&rect(panel).width>=area()*.35-1,'resize minimum exceeded');
 check(Number(handle.getAttribute('aria-valuenow'))>=35,'separator value stale');
 metrics.push({split:{area:area(),initial:start,keyboard:resized,reloaded:resized,checks:'(r) 480/420 minima, 50% default, 4px accessible separator, arrows clamp, HTTP reload persistence'}});
 frame.width='390';await wait(()=>w().innerWidth===390);await new Promise(r=>setTimeout(r,30));
 const list=$('#content-wrap'),spacer=d().createElement('div');spacer.style.height='2000px';$('#content').append(spacer);list.scrollTop=120;const top=list.scrollTop;
 for(const mode of ['light','dark']){
  d().documentElement.dataset.theme=mode;
  check(!visible($('#sidebar')),'(s) phone sidebar visible');equal(rect($('#bottom-tabs')).height,56,'(s) bottom tabs height');
  check(rect(panel).width===area()&&visible($('#detail-back')),'(s) detail not full width with back');
  check(rect(panel).bottom<=rect($('#bottom-tabs')).top,'detail overlaps bottom navigation');
  $('#detail-back').click();check(panel.hidden&&!list.inert,'(s) back did not return to list');
  const selected=all('#board tr.selected').find(row=>row.dataset.task===key);check(selected,'(s) back lost selection');
  equal(list.scrollTop,top,'(s) back changed list scroll');equal(d().activeElement,selected,'back lost row focus');
  check(visible($('#bottom-tabs a.active')),'phone active navigation missing');
  selected.click();await wait(()=>!panel.hidden&&$('#detail-facts h2'));
 }
 spacer.remove();$('#close-detail').click();
 $('#bottom-more').click();await wait(()=>$('#bottom-menu').matches(':popover-open'));
 $('#bottom-quota').click();await wait(()=>$('#quota-card details').open);
 check(visible($('#quota-list'))&&$('#quota-list').getBoundingClientRect().bottom<=w().innerHeight-56,'phone usage status unreachable');
 $('#bottom-quota').click();check(!$('#quota-card details').open,'phone usage status did not toggle');
 $('#bottom-menu').hidePopover();
 frame.width='1024';await wait(()=>w().innerWidth===1024);await new Promise(r=>setTimeout(r,30));
 if(d().body.classList.contains('collapsed'))$('#collapse').click();
 for(const saved of [false,true]){
  if(d().body.classList.contains('collapsed')!==saved)$('#collapse').click();
  frame.width='1000';await wait(()=>$('#sidebar').getBoundingClientRect().width===48);
  check($('#collapse').disabled||!visible($('#collapse')),'(t) tablet expansion enabled');
  frame.width='1024';await wait(()=>$('#sidebar').getBoundingClientRect().width===(saved?48:220));
 }
 metrics.push('(s/t) 390px full-width back preserves actual selected row, scroll and focus in both themes, 56px active bottom tabs; 1000px locks 48; 1024px restores expanded and folded preference');
 // Project panels use exactly the same stage sizing and back behavior.
 await new Promise(resolve=>{frame.onload=resolve;frame.src='/projects';});await wait(()=>$('#page-detail-body [data-project-tab]'));
 await projectPanelWidth();
 frame.width='390';await wait(()=>w().innerWidth===390);await new Promise(r=>setTimeout(r,30));
 check(rect($('#page-detail')).width===area()&&visible($('[data-page-back]')),'project overlay/back missing');
 $('[data-page-back]').click();check($('#page-detail').hidden,'project back did not close');
 check($('.project-table tr.selected'),'project back lost selection');
 frame.width=original;
 await new Promise(resolve=>{frame.onload=resolve;frame.src='/tasks?view=status';});await wait(()=>$('#board tr[data-task]'));await new Promise(r=>setTimeout(r,30));
}
async function projectPanelWidth(){
 frame.width='1440';await wait(()=>w().innerWidth===1440);
 if(d().body.classList.contains('collapsed'))$('#collapse').click();
 await new Promise(r=>setTimeout(r,30));
 const rect=el=>el.getBoundingClientRect(),panel=()=>$('#page-detail'),width=()=>rect(panel()).width;
 const source=$('.project-table tr.selected [data-project]').dataset.project;
 const arrow=()=>panel().querySelector('.panel-size').dispatchEvent(new (w().KeyboardEvent)('keydown',{key:'ArrowLeft',bubbles:true,cancelable:true}));
 const initial=width();arrow();const automatic=width();check(automatic>initial,'automatic project panel did not resize');
 $('[data-page-close]').click();check(panel().hidden,'project panel did not close');
 all('.project-table button[data-project]').find(button=>button.dataset.project===source).click();
 await wait(()=>!panel().hidden&&$('#page-detail-body [data-project-tab]'));
 const reopened=width();check(Math.abs(reopened-automatic)<=1,'automatic project panel width lost on same-project reopen');
 arrow();const explicit=width();check(explicit>reopened,'explicit project panel did not resize');
 await new Promise(resolve=>{frame.onload=resolve;frame.src='/projects';});await wait(()=>$('#page-detail-body [data-project-tab]'));
 await new Promise(r=>setTimeout(r,30));const reloaded=width();
 equal($('.project-table tr.selected [data-project]').dataset.project,source,'reloaded project target');
 check(Math.abs(reloaded-explicit)<=1,'explicit project panel width lost on automatic HTTP reload');
 metrics.push({projectSplit:{initial,automatic,reopened,explicit,reloaded,checks:'same displayed project retains width through automatic open, explicit reopen and HTTP reload'}});
}
async function detailStandard(){
 const tabs=all('#detail nav [data-detail-tab]');
 equal(tabs.map(el=>el.textContent.trim()).join(' · '),'로그 · 개요 · Goal','(z) tab order');
 const navStyle=w().getComputedStyle($('#detail nav'));
 equal(navStyle.borderBottomWidth,'0px','(z) nav underline');
 for(const tab of tabs){
  const style=w().getComputedStyle(tab);
  equal(tab.getBoundingClientRect().height,24,'(z) tab height '+tab.textContent.trim());
  check(!style.textDecorationLine.includes('underline')&&style.borderBottomWidth==='0px','(z) tab underline '+tab.textContent.trim());
 }
 const active=tabs.find(el=>el.classList.contains('active'));
 colorEqual(w().getComputedStyle(active).backgroundColor,probe('color','var(--bg-active)'),'(z) selected tab');
 tabs[0].focus();
 tabs[0].dispatchEvent(new (w().KeyboardEvent)('keydown',{key:'ArrowRight',bubbles:true,cancelable:true}));
 equal(d().activeElement,tabs[1],'(z) ArrowRight');
 equal(tabs[1].getAttribute('aria-selected'),'true','(z) ArrowRight selects');
 tabs[1].dispatchEvent(new (w().KeyboardEvent)('keydown',{key:'End',bubbles:true,cancelable:true}));
 equal(d().activeElement,tabs.at(-1),'(z) End');
 tabs.at(-1).dispatchEvent(new (w().KeyboardEvent)('keydown',{key:'Home',bubbles:true,cancelable:true}));
 equal(d().activeElement,tabs[0],'(z) Home');
 tabs[0].click();
 await wait(()=>visible($('#detail-log .event')));
 const tag=$('.status-tag');
 equal(tag.getBoundingClientRect().height,20,'(z) status tag height');
 colorEqual(w().getComputedStyle(tag).backgroundColor,probe('color','var(--bg-active)'),'(z) status tag');
 equal(w().getComputedStyle($('#detail-facts .detail-title')).fontSize,'15px','(z) title size');
 equal(w().getComputedStyle($('#detail-facts .detail-title')).fontWeight,'600','(z) title weight');
 equal(w().getComputedStyle($('#detail-facts .detail-context')).fontSize,'12px','(z) context size');
 const row=all('#detail-log .event').find(visible);
 equal(row.getBoundingClientRect().height,32,'(aa) log row');
 const head=all('#detail-log .run-heading').find(visible);
 equal(head.getBoundingClientRect().height,32,'(aa) run head');
 const roles=/\b(implementer|reviewer|maestro|briefer|designer|curator|implement|review|brief|curate|retro|design|merge|watch|goal_review|design_review)\b/i;
 const roleText=all('#detail-log .run-role').map(el=>el.textContent).join(' ');
 check(roleText&&!roles.test(roleText),'(aa) English role: '+roleText);
 const gateOk=all('#detail-log .event').find(el=>el.querySelector('.event-text')?.textContent.includes('명령')&&el.querySelector('.event-result')?.textContent.trim()==='exit 0');
 const gateBad=all('#detail-log .event').find(el=>el.querySelector('.event-result')?.textContent.trim()==='exit 1 · 12s');
 check(gateOk&&gateOk.querySelector('.event-text .mono')?.textContent.includes('go test'),'(aa) gate success command');
 check(gateBad&&gateBad.querySelector('.event-text .mono')?.textContent.includes('go test'),'(aa) gate failure command');
 equal(w().getComputedStyle(gateOk.querySelector('.event-text .mono')).fontSize,'12px','(aa) gate command size');
 equal(w().getComputedStyle(gateOk.querySelector('.event-result')).fontSize,'12px','(aa) gate result size');
 equal(gateOk.querySelector('.event-result').dataset.tone,'ok','(aa) gate success tone');
 equal(gateBad.querySelector('.event-result').dataset.tone,'error','(aa) gate failure tone');
 const waiting=all('.event-waiting').find(visible);
 check(waiting&&waiting.textContent.includes('다음 이벤트 대기 중'),'(aa) waiting line');
 check(waiting.querySelector('svg[data-icon=spinner]'),'(aa) spinner');
 $('#task-compose').open=true;
 const area=$('#task-message');
 check(area.getBoundingClientRect().height>=72,'(ac) compose height '+area.getBoundingClientRect().height);
 area.focus();area.value='남길 글';area.setSelectionRange(1,3);
 area.dispatchEvent(new (w().Event)('input',{bubbles:true}));
 const saved=[...Object.keys(w().localStorage)].map(key=>[key,w().localStorage.getItem(key)]).find(([,value])=>String(value).includes('남길 글'));
 check(saved,'(ac) draft stored');
 const parsed=JSON.parse(saved[1]);
 equal(parsed.start,1,'(ac) cursor start');equal(parsed.end,3,'(ac) cursor end');
 area.dispatchEvent(new (w().CompositionEvent)('compositionstart',{bubbles:true}));
 const ime=new (w().KeyboardEvent)('keydown',{key:'Enter',bubbles:true,cancelable:true});
 area.dispatchEvent(ime);
 check(!ime.defaultPrevented,'(ac) composing Enter does not send');
 area.dispatchEvent(new (w().CompositionEvent)('compositionend',{bubbles:true}));
 const plain=new (w().KeyboardEvent)('keydown',{key:'Enter',bubbles:true,cancelable:true});
 area.dispatchEvent(plain);
 check(!plain.defaultPrevented,'(ac) Enter is a newline');
 const tell=$('#task-compose [data-action=tell]');
 tell.disabled=true;
 const send=new (w().KeyboardEvent)('keydown',{key:'Enter',ctrlKey:true,bubbles:true,cancelable:true});
 area.dispatchEvent(send);
 check(send.defaultPrevented,'(ac) Ctrl+Enter submits');
 tell.disabled=false;
 area.value='';
 const box=$('#detail-log'),previous=box.style.maxHeight;
 try{
  box.style.maxHeight='80px';box.scrollTop=0;
  await new Promise(r=>setTimeout(r,30));
  const top=box.scrollTop;
  check(box.scrollHeight-top-box.clientHeight>=40,'(ab) log must overflow past 40px');
  const before=all('#detail-log .event').length;
  const response=await fetch('/standard-log-event',{method:'POST'});
  check(response.ok,'(ab) fixture event '+response.status);
  d().dispatchEvent(new (w().Event)('visibilitychange'));
  await wait(()=>all('#detail-log .event').length>before);
  check(Math.abs(box.scrollTop-top)<1,'(ab) scroll moved '+box.scrollTop);
  const notice=$('.log-new');
  check(notice&&visible(notice)&&notice.textContent.includes('새 로그 1개'),'(ab) notice: '+(notice?notice.textContent:''));
  notice.click();
  await wait(()=>!$('.log-new')&&box.scrollHeight-box.scrollTop-box.clientHeight<40);
 }finally{box.style.maxHeight=previous;}
 metrics.push('(z) tabs 24 without underline; (aa) log row and run head 32 without English roles; (ab) held scroll shows 새 로그 1개; (ac) compose at least 72');
}
async function shellDetailSearch(){
 const original=frame.width,folded=d().body.classList.contains('collapsed');
 if(!folded)$('#collapse').click();
 frame.width='390';await wait(()=>visible($('#search-toggle')));await new Promise(r=>setTimeout(r,30));
 const input=$('#search'),value=input.value;
 for(const mode of ['light','dark']){
  d().documentElement.dataset.theme=mode;
  for(const method of ['icon','slash']){
   check(visible($('#detail')),'search test requires open detail');
   if(method==='icon')$('#search-toggle').click();
   else d().body.dispatchEvent(new (w().KeyboardEvent)('keydown',{key:'/',bubbles:true,cancelable:true}));
   check(visible(input)&&d().activeElement===input,'detail search did not open: '+method);
   const r=input.getBoundingClientRect();
   for(const x of [r.left+4,r.left+r.width/2,r.right-4])equal(d().elementFromPoint(x,r.top+r.height/2),input,'detail covers search '+method+' '+mode);
   input.value='visible cursor';input.setSelectionRange(2,6);
   equal(input.selectionStart,2,'detail search selection start');equal(input.selectionEnd,6,'detail search selection end');
   input.dispatchEvent(new (w().KeyboardEvent)('keydown',{key:'Escape',bubbles:true}));
   check(!visible(input)&&visible($('#detail')),'closing search lost detail');
  }
  const engine=$('#engine'),label=$('#engine .eng-label');
  check(visible(label)&&label.getBoundingClientRect().width>0,'narrow engine label hidden');
  const text=label.innerText.trim();check(text.includes('엔진'),'narrow engine state text missing');
  equal(engine.getAttribute('aria-label'),'엔진 상태 · '+text,'narrow engine accessible name');
  check(visible($('#engine .eng-dot')),'narrow engine status dot missing');shellGeometry();
  $('#toolbar-more').click();await wait(()=>$('#toolbar-menu').matches(':popover-open'));
  const bounds=$('#toolbar-menu').getBoundingClientRect();
  check(bounds.left>=8&&bounds.right<=w().innerWidth-8,'narrow toolbar menu outside viewport');
  $('#toolbar-menu').hidePopover();
 }
 input.value=value;input.blur();
 frame.width=original;await new Promise(r=>setTimeout(r,30));if(!folded)$('#collapse').click();
 await new Promise(r=>setTimeout(r,30));
 metrics.push('390px open Task detail: icon/slash search hit-test at left/center/right, focus and selection, both themes; visible engine dot + state label and accessible name');
}
function inside(el,label){
  const r=el.getBoundingClientRect();
  check(r.width>0&&r.left>=-1&&r.top>=-1&&r.right<=w().innerWidth+1&&r.bottom<=w().innerHeight+1,label+' outside '+JSON.stringify(r.toJSON()));
}
async function overlayAppearance(){
 for(theme of ['light','dark']){
  d().documentElement.dataset.theme=theme;await transitions();await hoverStates();appearance();screens++;
 }
}
async function compareEscapeChecks(dialog){
 const saved=w().fetch;let release;
 w().fetch=async(path,options)=>{
  if(String(path).startsWith('/api/compare/candidates'))return new (w().Response)(JSON.stringify({rows:[{project:'overlay',goal:'goal',id:'task',title:'완료 Task',touches:1}],total:1}),{headers:{'Content-Type':'application/json'}});
  if(String(path).startsWith('/compare/add'))return new Promise(resolve=>{release=()=>resolve(new (w().Response)(JSON.stringify({error:'overlay compare rejected'}),{status:500,headers:{'Content-Type':'application/json'}}));});
  return saved(path,options);
 };
 try{
  $('#compare-search').value='overlay';$('#compare-search').dispatchEvent(new (w().Event)('input',{bubbles:true}));
  await wait(()=>$('#compare-candidates [data-compare-source]'));
  const selected=$('#compare-candidates [data-compare-source]');selected.click();
  for(const arm of dialog.querySelectorAll('.compare-arm')){
   const button=arm.querySelector('.model-name');button.click();
   await wait(()=>arm.querySelector('.model-menu [data-pick]:not([data-pick=""])'));
   const menu=arm.querySelector('.model-menu');menu.dispatchEvent(new (w().KeyboardEvent)('keydown',{key:'Escape',bubbles:true,cancelable:true}));
   await new Promise(r=>setTimeout(r,30));
   check(dialog.open&&menu.hidden&&d().activeElement===button,'nested model Escape must keep compare open and focus its model button');
   button.click();menu.querySelector('[data-pick]:not([data-pick=""])').click();
  }
  const arms=$('#compare-arms'),values=[...arms.querySelectorAll('.compare-arm')].map(a=>a.dataset.model);
  $('#compare-form').dispatchEvent(new (w().Event)('submit',{bubbles:true,cancelable:true}));await wait(()=>release);
  dialog.dispatchEvent(new (w().KeyboardEvent)('keydown',{key:'Escape',bubbles:true,cancelable:true}));
  await new Promise(r=>setTimeout(r,30));check(dialog.open&&dialog.isConnected,'busy compare Escape discarded form');
  release();await wait(()=>$('#compare-error').textContent.includes('overlay compare rejected'));
  check(dialog.open&&$('#compare-arms')===arms&&selected.isConnected&&selected.checked,'failed compare discarded selected Tasks');
  check([...arms.querySelectorAll('.compare-arm')].every((a,i)=>a.dataset.model===values[i]),'failed compare discarded arms');
 }finally{w().fetch=saved;}
}
async function toastStackChecks(){
 const descriptor=Object.getOwnPropertyDescriptor(w().navigator,'clipboard');let cause='';
 const copy=()=>$('#inbox .source-box[data-source=argv] .source-copy');
 const previous=copy();
 d().dispatchEvent(new (w().Event)('visibilitychange'));
 await wait(()=>!previous.isConnected&&copy()?.isConnected);
 Object.defineProperty(w().navigator,'clipboard',{configurable:true,value:{writeText:async()=>{throw Error(cause);}}});
 try{
  for(let i=0;i<20;i++){cause='overlay clipboard '+i;const button=copy();check(button?.isConnected,'clipboard fixture needs current inbox button');button.click();await wait(()=>all('.toast-title').some(t=>t.textContent===cause));}
  const stack=$('#toasts');inside(stack,'toast stack');
  check(stack.scrollHeight>stack.clientHeight,'toast fixture must overflow');equal(w().getComputedStyle(stack).overflowY,'auto','toast stack scroll');
  for(const node of [stack.firstElementChild,stack.lastElementChild]){
   const close=node.querySelector('.toast-close');close.scrollIntoView({block:'nearest'});inside(close,'toast close after scroll');
  }
  check($('#area-error')?.textContent.includes(cause),'clipboard error must remain in its area');
  for(const toast of all('.toast-error').filter(t=>t.textContent.includes('overlay clipboard')))toast.querySelector('.toast-close').click();
  check($('#area-error')?.textContent.includes(cause),'closing toast lost area error');
  all('#sidebar nav a').find(a=>new URL(a.href).pathname==='/settings').click();await wait(()=>d().body.dataset.screen==='settings');
  check(!$('#area-error'),'old area error followed navigation');
 }finally{if(descriptor)Object.defineProperty(w().navigator,'clipboard',descriptor);else delete w().navigator.clipboard;}
}
async function dialogFocus(openerSel,dialogSel,label){
  let opener=$(openerSel);
  const menu=opener.closest('#toolbar-menu');
  if(menu&&!menu.matches(':popover-open')){$('#toolbar-more').click();await wait(()=>menu.matches(':popover-open'));opener=$(openerSel);}
  opener.focus();opener.click();
  await wait(()=>$(dialogSel)?.open);
  const dialog=$(dialogSel),box=dialog.getBoundingClientRect();
  if(label==='goal'||label==='compare'){
   const saved=w().fetch;let refreshed=false;
   w().fetch=async(path,options)=>{const response=await saved(path,options);if(label==='goal'?String(path).startsWith('/api/project-board'):String(path).split('?')[0]==='/api/compare')refreshed=true;return response;};
   try{d().dispatchEvent(new (w().Event)('visibilitychange'));await wait(()=>refreshed);await new Promise(r=>w().requestAnimationFrame(()=>w().requestAnimationFrame(r)));check(opener.isConnected,'(ag) refresh detached dialog opener');}
   finally{w().fetch=saved;}
  }
  if(label==='compare')await compareEscapeChecks(dialog);
  await overlayAppearance();
  inside(dialog,'(ad) '+label);
  check(box.width<=w().innerWidth-32+1,'(ad) dialog width '+Math.round(box.width));
  const confirm=[...dialog.querySelectorAll('button')].filter(b=>visible(b)&&b.textContent.trim()!=='취소').at(-1);
  check(confirm,'(ad) confirm hidden '+label);
  const cr=confirm.getBoundingClientRect();
  check(cr.top>=-1&&cr.bottom<=w().innerHeight+1,'(ad) confirm outside '+label);
  dialog.dispatchEvent(new (w().KeyboardEvent)('keydown',{key:'Escape',bubbles:true,cancelable:true}));
  await wait(()=>!$(dialogSel)?.open);
  await new Promise(r=>setTimeout(r,30));
  check(d().activeElement===opener,'(ag) '+label+' focus: active='+d().activeElement?.tagName+'#'+d().activeElement?.id+' opener connected='+opener.isConnected+' visible='+visible(opener)+' saved='+(dialog.returnFocus===opener));
}
async function overlayChecks(project){
  screen='error toast';
  const saved=w().fetch;
  w().fetch=(path,options)=>String(path)==='/api/snapshot'?saved(path,{...options,headers:{...(options?.headers||{}),'X-Standard-Fail':'snapshot'}}):saved(path,options);
  d().dispatchEvent(new (w().Event)('visibilitychange'));
  await wait(()=>$('.toast-error'));
  w().fetch=saved;
  const toast=$('.toast-error'),tr=toast.getBoundingClientRect();
  inside(toast,'(ad) toast');
  check(Math.abs(w().innerWidth-tr.right-16)<=1,'(ae) toast right '+tr.right);
  if(w().innerWidth<689){const bar=$('#bottom-tabs').getBoundingClientRect();check(Math.abs(bar.top-tr.bottom-16)<=1,'(ae) toast above bar');}
  else check(Math.abs(w().innerHeight-tr.bottom-16)<=1,'(ae) toast bottom '+tr.bottom);
  await scan();
  toast.querySelector('.toast-close')?.click();
  screen='engine menu';
  $('#engine').click();await wait(()=>$('#engine-menu').matches(':popover-open'));
  inside($('#engine-menu'),'(ad) engine menu');await overlayAppearance();
  $('#engine-menu').dispatchEvent(new (w().KeyboardEvent)('keydown',{key:'Escape',bubbles:true,cancelable:true}));
  await wait(()=>!$('#engine-menu').matches(':popover-open'));
  check(d().activeElement===$('#engine'),'(ag) engine menu focus');
  screen='inbox';
  if(!$('#inbox').matches(':popover-open'))$('#bell').click();
  await wait(()=>$('.source-box[data-source=argv]'));
  const box=$('.source-box[data-source=argv]'),style=w().getComputedStyle(box);
  equal(style.maxHeight,'240px','(af) source max-height');
  equal(style.overflowY,'auto','(af) source overflow');
  equal(w().getComputedStyle(box.querySelector('.source-text')).whiteSpace,'pre-wrap','(af) argv wrap');
  inside($('#inbox'),'(ad) inbox');await overlayAppearance();
  await toastStackChecks();
  if($('#inbox').matches(':popover-open'))$('#bell').click();
  await visit('/projects','[data-action=goal-add]');
  screen='goal dialog';await dialogFocus('[data-action=goal-add]','#goal-dialog','goal');
  await visit('/settings/accounts','[data-action=account-add]');
  screen='account dialog';await dialogFocus('[data-action=account-add]','#account-dialog','account');
  await visit('/compare','[data-action=compare-new]');
  screen='compare dialog';await dialogFocus('[data-action=compare-new]','#compare-dialog','compare');
  await visit('/settings/roles','.model-name');
  screen='model menu';
  const model=$('.model-name');model.click();await wait(()=>!$('.model-menu').hidden);
  inside($('.model-menu'),'(ad) model menu');await overlayAppearance();
  $('.model-menu').dispatchEvent(new (w().KeyboardEvent)('keydown',{key:'Escape',bubbles:true,cancelable:true}));
  await wait(()=>$('.model-menu').hidden);check(d().activeElement===model,'(ag) model menu focus');
  screen='usage list';
  if(w().innerWidth<689 && !$('#bottom-menu').matches(':popover-open')){$('#bottom-more').click();await wait(()=>$('#bottom-menu').matches(':popover-open'));}
  if(!$('#quota-menu').open)$('#quota-menu summary').click();
  await wait(()=>$('#quota-menu').open&&visible($('#quota-list')));
  inside($('#quota-list'),'(ad) quota list');await overlayAppearance();
  $('#quota-menu').dispatchEvent(new (w().KeyboardEvent)('keydown',{key:'Escape',bubbles:true,cancelable:true}));
  await wait(()=>!$('#quota-menu').open);
  screen='bulk confirm';
  await visit('/tasks?project='+encodeURIComponent(project),'#project-operations [data-execution-action=start]');
  const button=$('#project-operations [data-execution-action=start]'),calls=[];
  w().fetch=async(path,options={})=>{
   if(options.method==='POST'&&String(path).includes('/execution')){calls.push(JSON.parse(options.body));return new (w().Response)(JSON.stringify({project:calls.at(-1).project,generation:calls.at(-1).expected_generation}),{status:200,headers:{'Content-Type':'application/json'}});}
   return saved(path,options);
  };
  try{
   button.click();await wait(()=>$('dialog[open]'));
   check($('dialog[open]').textContent.includes('시작할까요'),'(av) sentence');await overlayAppearance();
   $('dialog[open] [data-action=confirm-cancel]').click();await wait(()=>!$('dialog[open]'));
   check(calls.length===0,'(av) cancel sent '+calls.length);
   await wait(()=>!$('#confirm-dialog'));
   const again=$('#project-operations [data-execution-action=start]');
   check(again&&!again.disabled,'(av) start missing after cancel');
   again.click();await wait(()=>$('dialog[open]'));
   $('dialog[open] [data-action=confirm-ok]').click();await wait(()=>calls.length===1);
   check(calls[0].scope===button.dataset.executionScope&&calls[0].project===button.dataset.executionSource,'(av) scope');
   check(calls.length===1,'(av) count');
  }finally{w().fetch=saved;}
  metrics.push('overlays: engine menu, inbox, dialogs, model menu, quota list, bulk confirm, error toast');
}
async function touchTargets(){
 if(w().innerWidth!==390)return;
 screen='deterministic coarse media fixture';
 await new Promise(resolve=>{frame.onload=resolve;frame.src='/touch-tasks';});await wait(()=>$('#board tr[data-task]'));
 for(const width of [1000,390]){
 frame.width=String(width);await wait(()=>w().innerWidth===width);
 $('#board tr[data-task]').click();await wait(()=>visible($('#detail nav [data-detail-tab]')));
 for(const mode of ['light','dark']){
  d().documentElement.dataset.theme=mode;await new Promise(r=>setTimeout(r,30));
   if(width===1000){
   check(visible($('#sidebar'))&&d().body.classList.contains('collapsed'),'touch tablet requires visible folded sidebar');
   equal($('#sidebar').getBoundingClientRect().width,48,'touch tablet sidebar width');
   const targets=[];
   for(const target of all('#sidebar nav a,#quota-card summary')){
    check(visible(target),'touch sidebar target hidden');const box=target.getBoundingClientRect();
    check(box.width>=44&&box.height>=44,'touch sidebar target '+selector(target)+' '+box.width+'×'+box.height);
    const side=$('#sidebar').getBoundingClientRect();check(box.left>=side.left&&box.right<=side.right,'touch sidebar target outside sidebar');
    targets.push({target:target.tagName==='A'?new URL(target.href).pathname:'usage summary',width:box.width,height:box.height});
   }
   metrics.push({touchSidebar:{width,theme:mode,targets}});
  }
  for(const tab of all('#detail nav [data-detail-tab]').filter(visible)){const box=tab.getBoundingClientRect();check(box.width>=44&&box.height>=44,'touch detail tab '+tab.textContent.trim()+' '+box.width+'×'+box.height);}
   for(const tool of all('#detail nav .icon-btn').filter(visible)){const box=tool.getBoundingClientRect();check(box.width>=44&&box.height>=44,'touch detail tool '+(tool.getAttribute('aria-label')||'')+' '+box.width+'×'+box.height);}
   for(const icon of all('.icon-btn').filter(el=>visible(el)&&!el.closest('#bottom-tabs,#toolbar-menu,.row-menu'))){
   const box=icon.getBoundingClientRect();check(box.width===44&&box.height>=44,'touch icon target '+selector(icon)+' '+box.width+'×'+box.height);
  }
  for(const cell of all('#board td,#board tr.group td'))check(cell.getBoundingClientRect().height>=44,'touch row below 44');
  check($('#filters').getBoundingClientRect().height>=44,'touch toolbar too short');
 }
 $('#close-detail').click();await wait(()=>$('#detail').hidden);
 }
 metrics.push('1000px coarse-media sidebar: visible 48px folded sidebar, all navigation links and quota summary at least 44×44 within sidebar bounds, both themes');
 $('#bottom-tabs a[href="/projects"]').click();await wait(()=>$('.project-table tr button[data-project]'));
 $('[data-page-back]').click();await wait(()=>$('.project-table .row-more'));
 const more=$('.project-table .row-more'),trigger=more.querySelector('button'),menu=more.querySelector('[popover]'),cell=more.closest('td');
 equal([...cell.querySelectorAll('button')].filter(visible).length,2,'touch row must have one action plus more');
 trigger.click();await wait(()=>menu.matches(':popover-open'));
 check([...menu.querySelectorAll('button')].filter(visible).length===2,'touch secondary actions lost');
 menu.dispatchEvent(new (w().KeyboardEvent)('keydown',{key:'Escape',bubbles:true,cancelable:true}));
 check(!menu.matches(':popover-open')&&d().activeElement===trigger,'touch menu Escape/focus');
 let command;const original=w().fetch;
 w().fetch=async(path,options)=>{
  if(String(path).startsWith('/execution')){command=JSON.parse(options.body);return new (w().Response)(JSON.stringify({error:'touch fixture rejects writes'}),{status:409,headers:{'Content-Type':'application/json'}});}
  return original(path,options);
 };
 const stop=menu.querySelector('[data-execution-action=stop]');check(stop&&!stop.disabled,'touch stop action missing');
 const source=stop.dataset.executionSource;trigger.click();stop.click();await wait(()=>$('dialog[open]'));$('dialog[open] [data-action="confirm-ok"]').click();await wait(()=>command);
 equal(command.action,'stop','touch secondary action');equal(command.scope,'project','touch command scope');equal(command.project,source,'touch command source');
 metrics.push('Deterministic coarse-media fixture (not physical touch): actual shipped CSS/controller, 44px icons/rows/toolbar in both themes; project row one action + more, Escape focus, secondary stop reaches /execution with original project; writes rejected by fixture');
}
function tableRows(){
 if(w().matchMedia('(hover: none), (pointer: coarse)').matches)return;
 for(const head of all('.task-table th,.project-table th,.goal-table th,.usage-table th,.run-table th').filter(visible))equal(head.getBoundingClientRect().height,32,'(u) '+selector(head)+' header');
 for(const row of all('.task-table tbody tr,.project-table tbody tr,.goal-table tbody tr,.usage-table tbody tr,.run-table tbody tr').filter(visible)){
  equal(row.getBoundingClientRect().height,row.matches('.group')?32:36,'(u) '+selector(row)+' row');
 }
 for(const cell of all('.task-table td[data-col=id]').filter(visible)){equal(w().getComputedStyle(cell).fontSize,'12px','ID type size');equal(w().getComputedStyle(cell).paddingLeft,'12px','ID cell padding');}
 for(const title of all('.task-table .full-title').filter(visible)){
  equal(w().getComputedStyle(title).whiteSpace,'nowrap','(v) title whitespace');equal(title.scrollHeight,title.clientHeight,'(v) title height');check(title.dataset.tip===title.textContent,'(v) full title tooltip');
 }
 const groups=all('#board tr.group').filter(visible).map(row=>row.querySelector('[data-group]').dataset.group).filter(status=>status!=='paused');
 if(groups.length)equal(groups.join(','),['pending','ready','running','blocked'].filter(status=>groups.includes(status)).join(','),'(y) flow order');
 for(const row of all('tr[data-task]').filter(visible)){
  check(row.getAttribute('aria-label'),'(y) accessible row status missing');
  const actions=row.querySelector('.row-actions');if(!actions||row.closest('[inert]'))continue;
  const selected=row.matches('.selected'),focused=row.contains(d().activeElement);
  equal(w().getComputedStyle(actions).opacity,selected||focused?'1':'0','(w) default row actions');
  const buttons=[...actions.querySelectorAll('button')].filter(el=>!el.closest('[popover]'));
  check(buttons.filter(el=>!el.querySelector('[data-icon=more]')).length<=2,'(w) too many actions');
  const prior=d().activeElement;row.focus({preventScroll:true});equal(w().getComputedStyle(actions).opacity,'1','(w) row focus actions');
  const child=buttons.find(el=>!el.disabled);if(child){child.focus({preventScroll:true});equal(w().getComputedStyle(actions).opacity,'1','(w) child focus actions');}
  row.classList.add('selected');selectedStyle(row);if(!selected)row.classList.remove('selected');
  if(prior?.isConnected)prior.focus({preventScroll:true});else d().activeElement.blur();
  const retry=actions.querySelector('[data-action=retry]');if(retry){equal(retry.textContent,'재시도','(w) retry label');check(retry.matches('.small-label'),'(w) retry component');equal(retry.getBoundingClientRect().height,24,'(w) retry height');}
 }
}
async function projectMenuRefresh(){
 const coarse=w().matchMedia('(hover: none), (pointer: coarse)').matches;
 if(coarse||$('#content-wrap').inert)return;
 const trigger=$('.project-table .row-more>button');
 if(!trigger){check(coarse,'desktop project more missing');return;}
 const original=w().fetch;let reads=0;
 w().fetch=async(...args)=>{const result=await original(...args);if(String(args[0]).startsWith('/api/snapshot'))reads++;return result;};
 const signal=()=>d().dispatchEvent(new (w().Event)('visibilitychange'));
 const settled=()=>!$('#snapshot-status .refreshing');
 try{
  trigger.focus();
  signal();await wait(()=>reads>=1&&settled());
  check(trigger.isConnected&&d().activeElement===trigger,'more trigger focus lost on unchanged refresh');
  trigger.click();await wait(()=>trigger.getAttribute('aria-expanded')==='true');
  const menu=trigger.parentElement.querySelector('.row-menu'), item=d().activeElement;
  check(menu.matches(':popover-open')&&menu.contains(item),'open more menu focus missing');
  const before=reads;
  signal();await wait(()=>reads>before&&settled());
  check(menu.isConnected&&menu.matches(':popover-open'),'open more menu lost on unchanged refresh');
  check(item.isConnected&&d().activeElement===item,'open menu focus lost');
  menu.hidePopover();
 }finally{w().fetch=original;}
}
async function staleSnapshot(){
 const original=w().fetch,rows=all('#board tr[data-task]'),html=rows.map(row=>row.innerHTML),summary=$('#counts').textContent;
 let failing=true,reads=0,release;
 w().fetch=async(path,options)=>{
  if(String(path)==='/api/snapshot'){
   reads++;await new Promise(resolve=>release=resolve);
   return original(path,{...options,headers:{'X-Standard-Fail':failing?'snapshot':''}});
  }
  return original(path,options);
 };
 const signal=()=>d().dispatchEvent(new (w().Event)('visibilitychange'));
 try{
  signal();await wait(()=>release);check($('#snapshot-status .refreshing'),'(au) revalidation spinner missing');
  check(rows.every((row,i)=>row==all('#board tr[data-task]')[i]&&row.innerHTML===html[i]),'(au) loading emptied rows');release();release=null;
  await wait(()=>$('#snapshot-status .stale'));
  check(rows.every((row,i)=>row==all('#board tr[data-task]')[i]&&row.innerHTML===html[i]),'(au) failure changed rows');
  check($('#counts').textContent.startsWith(summary),'(au) failure changed summary');
  const stale=$('#snapshot-status .stale');check(stale.textContent.includes('마지막 확인'),'(au) stale text missing');check(stale.dataset.tip.includes('standard snapshot unavailable'),'(au) stale cause missing');
  stale.focus();await wait(()=>visible($('#control-tip')));check($('#control-tip').textContent.includes('standard snapshot unavailable'),'(au) failure tooltip');stale.blur();
  failing=false;signal();await wait(()=>reads>=2&&release);release();release=null;await wait(()=>!$('#snapshot-status .stale')&&!$('#snapshot-status .refreshing'));
  metrics.push('(au) HTTP 503 snapshot: previous row nodes/content and counts retained; toolbar busy/stale/cause tooltip; HTTP success clears stale');
 }finally{w().fetch=original;release?.();}
}
async function initialList(){
 screen='/tasks?view=status';
 await new Promise(resolve=>{frame.onload=resolve;frame.src='/tasks?view=status&standard-load=1';});
 await wait(()=>all('#content .skeleton>div').length===3&&w().releaseSnapshot);
 for(const row of all('#content .skeleton>div'))equal(row.getBoundingClientRect().height,36,'initial skeleton row');
 check(!$('#board'), 'initial list must wait for snapshot');w().releaseSnapshot();
 await wait(()=>$('#board tr[data-task]'));await scan();
 metrics.push('Initial HTTP snapshot held: exactly three 36px skeleton rows; real response replaces them with board');
}
async function emptyFilter(){
 const before=new URL(w().location.href),search=$('#search');
 search.value='standard-no-match-923';search.dispatchEvent(new (w().Event)('input',{bubbles:true}));
 await wait(()=>$('#board-empty [data-clear-filter]'));
 check(!all('#board tr[data-task]').length,'filtered list is not empty');
 $('#board-empty [data-clear-filter]').click();await wait(()=>$('#board tr[data-task]')&&!$('#search').value);
 const after=new URL(w().location.href);check(!after.searchParams.get('q'),'clear filter left URL query');
 for(const key of ['project','view'])equal(after.searchParams.get(key),before.searchParams.get(key),'filter context '+key);
 metrics.push('No matching rows: clear-filter link restores actual board, clears query in URL, retains project/view');
}
async function staleQuotas(){
 const original=w().fetch,before=await (await original('/api/quotas')).json();let failing=true;
 w().fetch=(path,options)=>original(path,String(path)==='/api/quotas'?{...options,headers:{'X-Standard-Fail':failing?'quotas':''}}:options);
 const signal=()=>d().dispatchEvent(new (w().Event)('visibilitychange'));
 try{
  signal();await wait(()=>$('.quota-account .stale'));
  const list=$('#quota-list').innerHTML,stale=$('.quota-account .stale');
  check(list.includes('42%')&&stale.textContent.includes('마지막 확인'), 'quota failure discarded prior windows');
  check(stale.dataset.tip.includes('standard quotas unavailable'),'quota failure cause');
  const minutes=Math.max(0,Math.floor((Date.now()-Date.parse(before[0].observed_at))/60000));
  check(stale.textContent.includes(minutes+'분 전'),'quota timestamp must use observed_at');
  failing=false;signal();await wait(()=>!$('.quota-account .stale')&&!$('#snapshot-status .refreshing'));
  metrics.push('HTTP quota failure: saved windows and observed_at age retained; cause tooltip; next success removes warning');
 }finally{w().fetch=original;}
}
function graphNodesStandard(){
 for(const node of all('.graph-node')){
  const s=w().getComputedStyle(node),label='(ap) '+node.dataset.task;
  for(const side of ['Top','Right','Bottom','Left']){
   equal(s['border'+side+'Width'],'1px',label+' border width');
   colorEqual(s['border'+side+'Color'],probe('color','var(--line)'),label+' neutral border');
  }
  equal(s.borderRadius,'8px',label+' radius');equal(s.padding,'8px 12px',label+' padding');
  colorEqual(s.backgroundColor,probe('color','var(--bg)'),label+' face');
  equal(s.width,'200px',label+' width');equal(s.height,'96px',label+' height');
  const dot=node.querySelector('.dot'),status=node.querySelector('.graph-node-status span');
  check(dot&&status?.textContent.trim(),label+' status dot and label');
  const dotStyle=w().getComputedStyle(dot);
  equal(dotStyle.width,'6px',label+' dot width');equal(dotStyle.height,'6px',label+' dot height');
  colorEqual(dotStyle.backgroundColor,probe('color',`var(--${node.dataset.status==='paused'?'pending':node.dataset.status})`),label+' dot color');
  const id=w().getComputedStyle(node.querySelector('.mono')),title=w().getComputedStyle(node.querySelector('.graph-node-title'));
  equal(id.fontSize,'12px',label+' id size');check(id.fontFamily.includes('Mono')||id.fontFamily.includes('monospace'),label+' id mono');
  colorEqual(id.color,probe('color','var(--muted)'),label+' id muted');
  equal(title.fontSize,'13px',label+' title size');equal(title.fontWeight,'500',label+' title weight');equal(title.webkitLineClamp,'2',label+' title lines');
  check(node.scrollHeight<=node.clientHeight,label+' content clipped by card');
  node.classList.add('match');transitions();colorEqual(w().getComputedStyle(node).backgroundColor,probe('color','var(--accent-soft)'),label+' match tint');
  equal(w().getComputedStyle(node).boxShadow,'none',label+' match ring');equal(w().getComputedStyle(node).outlineStyle,'none',label+' match outline');node.classList.remove('match');
 }
}
async function graphStandard(){
 if(!$('.graph-node'))return;
 graphNodesStandard();
 const buttons=all('.graph-label .bulk-execution button');check(buttons.length,'(ap) graph Goal bulk controls fixture');
 for(const button of buttons){check(button.classList.contains('icon-btn'),'(ap) Goal icon button');equal(button.dataset.icon,button.dataset.executionAction==='start'?'playall':'pause','(ap) Goal action icon');}
 const edges=all('.graph-edge');check(edges.some(e=>e.classList.contains('done'))&&edges.some(e=>e.classList.contains('cross')),'(aq) completed and cross-Goal fixtures');
 for(const edge of edges){
  equal(w().getComputedStyle(edge).strokeWidth,'1px','(aq) base width');
  colorEqual(w().getComputedStyle(edge).stroke,probe('color','var(--line-strong)'),'(aq) base color '+edge.getAttribute('class'));
 }
 for(const arrow of all('.graph-arrow:not(.highlight)'))colorEqual(w().getComputedStyle(arrow).fill,probe('color','var(--line-strong)'),'(aq) base arrow');
 const node=all('.graph-node').find(n=>n.dataset.task.endsWith('/graph/b')),group=node.closest('[data-graph-goal]');
 const title=node.querySelector('.graph-node-title');equal(title.getBoundingClientRect().height,36,'(ap) two actual title lines');
 node.click();await wait(()=>!$('#detail').hidden&&node.classList.contains('selected'));await transitions();selectedStyle(node);
 // Narrow detail makes the graph inert; return to the list before keyboard focus.
 $('#detail-back').click();await wait(()=>$('#detail').hidden&&!$('#content-wrap').inert);
 equal(w().getComputedStyle(node.parentElement).overflow,'visible','(ap) focus not clipped by SVG card');
 node.focus();const focus=w().getComputedStyle(node);equal(focus.outlineWidth,'2px','(ap) focus width');equal(focus.outlineOffset,'2px','(ap) focus offset');colorEqual(focus.outlineColor,probe('color','var(--accent)'),'(ap) focus color');
 const incident=edges.filter(e=>e.closest('[data-graph-goal]')===group&&(e.dataset.edgeSource===node.dataset.task||e.dataset.edgeTarget===node.dataset.task));
 check(incident.some(e=>e.dataset.edgeSource===node.dataset.task)&&incident.some(e=>e.dataset.edgeTarget===node.dataset.task),'(aq) incoming and outgoing');
 const copies=all('.graph-highlight');equal(copies.length,incident.length,'(aq) incident only');
 equal(copies.map(e=>e.getAttribute('d')).join('|'),incident.map(e=>e.getAttribute('d')).join('|'),'(aq) actual incident routes');
 for(const edge of copies){equal(w().getComputedStyle(edge).strokeWidth,'1px','(aq) selected width');colorEqual(w().getComputedStyle(edge).stroke,probe('color','var(--accent)'),'(aq) selected color');}
 colorEqual(w().getComputedStyle(group.querySelector('.graph-arrow.highlight')).fill,probe('color','var(--accent)'),'(aq) selected arrow');
 node.dispatchEvent(new (w().KeyboardEvent)('keydown',{key:'Escape',bubbles:true}));equal(all('.graph-highlight').length,0,'(aq) clear edges');check(!node.classList.contains('selected'),'(ap) clear node');
 $('#close-detail').click();await wait(()=>$('#detail').hidden);node.blur();
 metrics.push('(ap)/(aq) graph geometry, status, two-line title, match, selection/focus; neutral completed/cross edges and incident-only accent in '+theme);
}
function designShape(){
 if(!$('.design-layout'))return;
 check(!$('select#design-mode'),'(ao) delivery select must be absent');
 const input=$('#design-text');check(input,'(am) composer missing');
 check(input.getBoundingClientRect().height>=72,'(am) composer below 72px');
 equal(w().getComputedStyle(input).overflowY,'auto','(am) composer internal scroll');
 for(const el of all('.design-message,.design-answer')){
  const style=w().getComputedStyle(el);
  check(el.getBoundingClientRect().width<=760,'(am) reading width '+el.getBoundingClientRect().width);
  equal(style.fontSize,'14px','(am) reading font');equal(style.lineHeight,'23px','(am) reading line height');
 }
 const timing=$('#design-timing'),buttons=all('#design-timing button').filter(visible);
 if(timing.hidden)equal(buttons.length,0,'(an) idle delivery controls');
 else {equal(buttons.length,2,'(an) answering delivery controls');equal(buttons.filter(b=>b.getAttribute('aria-pressed')==='true').length,1,'(an) exclusive delivery choice');}
}
async function designChecks(){
 check($('#design-timing').hidden,'(an) completed chat must hide delivery timing');
 const input=$('#design-text');input.value='표준 검사에서 답을 기다리는 메시지';input.dispatchEvent(new (w().Event)('input',{bubbles:true}));
 input.dispatchEvent(new (w().KeyboardEvent)('keydown',{key:'Enter',ctrlKey:true,bubbles:true,cancelable:true}));
 await wait(()=>!input.value&&!$('#design-timing').hidden);
 equal($('#design-queue-mode').getAttribute('aria-pressed'),'true','(an) default queue');
 $('#design-steer-mode').click();equal($('#design-steer-mode').getAttribute('aria-pressed'),'true','(an) steer selected');equal($('#design-queue-mode').getAttribute('aria-pressed'),'false','(an) queue deselected');
 $('#design-queue-mode').click();
 screen+=' answering';await scan();
 for(theme of ['light','dark']){
  d().documentElement.dataset.theme=theme;await transitions();
  input.value='긴 작성 내용\n'.repeat(150);input.dispatchEvent(new (w().Event)('input',{bubbles:true}));
  const height=input.getBoundingClientRect().height,area=$('.design-conversation').getBoundingClientRect().height;
  check(height>=72&&height<=Math.max(72,area*.4)+1,'(am) composer limit '+height+'/'+area);
  check(input.scrollHeight>input.clientHeight,'(am) long composer must scroll');
  const send=$('#design-send');equal(send.getAttribute('aria-label'),'보내기 (Ctrl+Enter)','draft keeps Send while answering');
  const tools=$('.design-model-tools');
  for(const control of ['#design-attach','#design-model','#design-reasoning','#design-fast']){
   const el=$(control);el.scrollIntoView({block:'nearest',inline:'nearest'});if(!el.disabled)el.focus({preventScroll:true});
   const r=el.getBoundingClientRect(),box=tools.getBoundingClientRect();
   check(r.left>=box.left+3&&r.right<=box.right-3&&r.top>=box.top+3&&r.bottom<=box.bottom-3,'composer control/focus outline clipped '+control);el.blur();
  }
  tools.scrollLeft=0;input.value='';input.dispatchEvent(new (w().Event)('input',{bubbles:true}));appearance();
 }
 $('#design-stop').click();await wait(()=>$('#design-timing').hidden);
 metrics.push('(am)/(an)/(ao) idle and answering in both themes: 72px composer, 40% internal scroll, 14/23 reading <=760, exclusive queue/steer label buttons, no select; toolbar controls reachable');
}
async function scan(){
 for(theme of ['light','dark']){
  d().documentElement.dataset.theme=theme;
  // Let color transitions finish; scans must observe stable computed values.
  await transitions();
  await new Promise(r=>setTimeout(r,10));shellGeometry();tokens();if(screens<2)surfaceChecks();designShape();await controlsAndStates();tableRows();await graphStandard();await hoverStates();appearance();if(screens===0){checkDetectors();iconDetectors();wordDetectors();sweepDetectors();await sweepHoverDetectors();await tipEvents();}screens++;
 }
}
async function visit(path,ready,prepare=()=>{}){
 screen=path;
 await new Promise(resolve=>{frame.onload=resolve;frame.src=path;});
 try{await wait(()=>$(ready));}catch(error){throw Error(error.message+'; '+d().body.innerText.slice(-3000));}prepare();
 await scan();
}
function settingsShape(){
 if(!$('.settings-body'))return;
 check(!$('.settings-body .card'),'(ah) bordered settings card remains');
 for(const el of all('.settings-section')){
  const s=w().getComputedStyle(el);
  check(['Top','Right','Bottom','Left'].every(side=>parseFloat(s['border'+side+'Width'])===0),'(ah) section borders '+selector(el));
 }
 check(!all('.settings-body input[type=checkbox],.settings-body [role=switch]').some(el=>!el.closest('#shown-models')),'(ai) binary setting uses checkbox/switch');
}
async function settingsLimitsChecks(){
 const input=$('#max-parallel-tasks'),status=$('[data-save=limits]'),original=Number(input.value),value=original===3?4:3;
 const saved=w().fetch;let release,started=0;
 w().fetch=async(path,options)=>{
  if(options?.method==='POST'&&String(path).startsWith('/settings/limits')){started=w().performance.now();await new Promise(resolve=>release=resolve);}
  return saved(path,options);
 };
 try{
  const at=w().performance.now();input.value=value;input.dispatchEvent(new (w().Event)('input',{bubbles:true}));
  equal(status.textContent,'저장 대기','(aj) pending beside field');
  check(status.parentElement===input.parentElement,'(aj) status must be beside field');
  await wait(()=>release);check(started-at>=480,'(aj) save before 0.5 seconds');
  equal(status.textContent,'저장 중','(aj) saving');check(status.querySelector('svg'),'(aj) spinner missing');
  equal(w().getComputedStyle(status.querySelector('svg')).animationName,'log-spin','saving spinner rotates');
  release();await wait(()=>status.textContent==='저장됨');check(status.querySelector('svg'),'(aj) check missing');
  const file=await (await saved('/standard-settings-file')).json();
  equal(file.limits.max_parallel_tasks,value,'(aj) fixture settings file');
 }finally{w().fetch=saved;}
 // A rejected value stays editable, survives leaving, and is retried explicitly.
 let calls=0;
 w().fetch=(path,options)=>{
  if(options?.method==='POST'&&String(path).startsWith('/settings/limits')){calls++;return Promise.resolve(new (w().Response)(JSON.stringify({error:'설정 저장 실패 · 다시 시도하세요'}),{status:500}));}
  return saved(path,options);
 };
 try{
  input.value='0';input.dispatchEvent(new (w().Event)('input',{bubbles:true}));
  check(!input.validity.valid,'limits invalid input accepted');
  input.value=original;input.dispatchEvent(new (w().Event)('input',{bubbles:true}));
  await wait(()=>$('#limits-section.save-failed'));
  equal(calls,1,'invalid limits must not be sent');equal(Number(input.value),original,'failed save lost input');
  for(theme of ['light','dark']){d().documentElement.dataset.theme=theme;await transitions();
   colorEqual(w().getComputedStyle(input).borderTopColor,probe('color','var(--danger)'),'failed field border');
   colorEqual(w().getComputedStyle($('#limits-section .model-error')).color,probe('color','var(--danger-text)'),'failed field message');}
  all('.settings-nav a').find(a=>a.pathname==='/settings/notify').click();await wait(()=>$('#retro-card'));
  all('.settings-nav a').find(a=>a.pathname==='/settings/budget').click();await wait(()=>$('#max-parallel-tasks'));
  equal(Number($('#max-parallel-tasks').value),original,'navigation lost failed draft');
  check($('#limits-section .model-error').textContent.includes('설정 저장 실패'),'navigation lost error');
 }finally{w().fetch=saved;}
 $('#limits-section [data-action=settings-retry]').click();await wait(()=>$('[data-save=limits]').textContent==='저장됨');
 equal((await (await saved('/standard-settings-file')).json()).limits.max_parallel_tasks,original,'retry durable value');
 // Navigation flushes a pending valid change, before the debounce expires.
 $('#max-parallel-tasks').value=value;$('#max-parallel-tasks').dispatchEvent(new (w().Event)('input',{bubbles:true}));
 all('.settings-nav a').find(a=>a.pathname==='/settings/notify').click();await wait(()=>$('#retro-card'));
 equal((await (await saved('/standard-settings-file')).json()).limits.max_parallel_tasks,value,'pending navigation durable value');
 metrics.push('(aj) 500ms pending → spinner saving → check saved; fixture file changed; invalid rejected; failed draft/error survive navigation, retry saved; navigation flushes pending value');
}
async function settingsInvalidDraftChecks(){
 const saved=w().fetch,data=await (await saved('/api/settings')).json();let posts=0,reads=0,active=0;
 w().fetch=async(path,options)=>{
  if(options?.method==='POST'&&String(path).startsWith('/settings/'))posts++;
  active++;
  try{const response=await saved(path,options);await response.clone().text();if(['/api/snapshot','/api/quotas'].includes(String(path).split('?')[0]))reads++;return response;}
  finally{active--;}
 };
 const change=input=>input.dispatchEvent(new (w().Event)('change',{bubbles:true}));
 const input=field=>field.dispatchEvent(new (w().Event)('input',{bubbles:true}));
 const go=async(page,ready)=>{all('.settings-nav a').find(a=>a.pathname==='/settings/'+page).click();await wait(()=>$(ready));};
 const background=async(field,error)=>{
  const value=field.value,before=reads;field.focus();
  d().dispatchEvent(new (w().Event)('visibilitychange'));await wait(()=>reads>=before+2);
  await new Promise(r=>w().requestAnimationFrame(()=>w().requestAnimationFrame(r)));await wait(()=>active===0);
  await new Promise(r=>w().requestAnimationFrame(()=>w().requestAnimationFrame(r)));
  check(field.isConnected&&d().activeElement===field,'background refresh detached or blurred invalid field');
  equal(field.value,value,'background refresh replaced invalid input');
  if(error)check($('#limits-section .model-error').textContent.includes(error),'background refresh lost validation error');
  equal(posts,0,'superseded or invalid draft posted on background refresh');
 };
 try{
  await go('budget','#max-parallel-tasks');
  const limits=$('#max-parallel-tasks');limits.value=data.limits.max_parallel_tasks===3?4:3;input(limits);limits.value=0;input(limits);
  await background(limits,'병렬 수는 1~16 정수입니다.');limits.value='';input(limits);await background(limits,'병렬 수는 1~16 정수입니다.');
  await go('accounts','[data-judge-enabled]');await go('budget','#max-parallel-tasks');
  equal($('#max-parallel-tasks').value,'','navigation must retain unsendable empty limit, not previous valid draft');
  $('#max-parallel-tasks').value=data.limits.max_parallel_tasks;input($('#max-parallel-tasks'));await wait(()=>$('[data-save=limits]').textContent==='저장됨');posts=0;
  await go('notify','[data-retro=at]');
  const every=$('[data-retro=every]'),at=$('[data-retro=at]'),next=data.retro.every==='1d'?'3d':'1d';every.value=next;change(every);at.value='';change(at);
  await background(at);
  await go('accounts','[data-judge-enabled]');await go('notify','[data-retro=every]');
  equal($('[data-retro=every]').value,next,'invalid retro must retain current selection');equal($('[data-retro=at]').value,'','invalid retro must retain empty time');
  $('[data-retro=every]').value=data.retro.every;change($('[data-retro=every]'));$('[data-retro=at]').value=data.retro.at;change($('[data-retro=at]'));await wait(()=>$('[data-save=retro]').textContent==='저장됨');posts=0;
  await go('roles','.role');
  const range=$('.role [name=effort]'),index=range.value,count=$('.role').querySelectorAll('.role-entry').length;
  range.value=(Number(range.value)+1)%(Number(range.max)+1);input(range);change(range);const effort=range.dataset.current;
  $('.role [data-action=role-add]').click();
  // The incomplete row supersedes the queued valid effort but cannot be sent.
  await new Promise(r=>setTimeout(r,520));
  await background($('.role .role-entry:last-child .model-name'));
  await go('accounts','[data-judge-enabled]');await go('roles','.role');
  equal($('.role [name=effort]').dataset.current,effort,'navigation lost unsendable role draft');
  equal($('.role').querySelectorAll('.role-entry').length,count+1,'navigation lost incomplete model row');equal(posts,0,'invalid role list posted');
  const last=$('.role .role-entry:last-child');last.querySelector('.model-name').click();last.querySelector('[data-move=delete]').click();
  const restored=$('.role [name=effort]');restored.value=index;input(restored);change(restored);await wait(()=>$('[data-save=roles]').textContent==='저장됨');
 }finally{w().fetch=saved;}
 metrics.push('invalid limits (zero/empty), retro time and incomplete model list remain unsendable; background visibility refresh preserves connected focused field, value and validation error; navigation retains invalid draft instead of stale valid payload');
}
async function settingsRoleChecks(){
 const range=$('.role [name=effort]'),choice=range.closest('.model-choice'),model=choice.querySelector('.model-pick');
 const rr=range.getBoundingClientRect(),mr=model.getBoundingClientRect();
 equal(rr.width,120,'slider track width');equal(rr.height,4,'slider track height');
 check(rr.left>=mr.right&&Math.abs(rr.top+rr.height/2-(mr.top+mr.height/2))<2,'slider must be directly right of model trigger');
 range.value=0;range.dispatchEvent(new (w().Event)('input',{bubbles:true}));
 range.dispatchEvent(new (w().KeyboardEvent)('keydown',{key:'ArrowRight',bubbles:true,cancelable:true}));
 equal(Number(range.value),1,'(ak) ArrowRight one step');equal(range.getAttribute('aria-valuetext'),range.dataset.current,'slider current accessible value');
 await wait(()=>$('[data-save=roles]').textContent==='저장됨');
 const roles=(await (await w().fetch('/standard-settings-file')).json()).roles;
 const saved=roles[range.closest('.role').dataset.role];equal((Array.isArray(saved)?saved[0]:saved).effort,range.dataset.current,'slider saved effort');
 metrics.push('(ak) real model effort slider ArrowRight moved one step and saved');
}
async function settingsRoleDraftChecks(){
 const saved=w().fetch,data=await (await saved('/api/settings')).json(),name=Object.keys(data.roles_inherited)[0];
 check(name,'inherited role fixture missing');
 const card=$(`[data-role="${name}"]`),range=card.querySelector('[name=effort]');
 range.value=(Number(range.value)+1)%(Number(range.max)+1);
 range.dispatchEvent(new (w().Event)('input',{bubbles:true}));const effort=range.dataset.current;
 w().fetch=(path,options)=>options?.method==='POST'&&String(path).startsWith('/settings/roles')?Promise.resolve(new (w().Response)(JSON.stringify({error:'역할 저장 실패'}),{status:500})):saved(path,options);
 try{
  range.dispatchEvent(new (w().Event)('change',{bubbles:true}));await wait(()=>card.classList.contains('save-failed'));
  all('.settings-nav a').find(a=>a.pathname==='/settings/budget').click();await wait(()=>$('#max-parallel-tasks'));
  all('.settings-nav a').find(a=>a.pathname==='/settings/roles').click();await wait(()=>$('.role'));
  const restored=$(`[data-role="${name}"]`);
  equal(restored.querySelector('[name=effort]').dataset.current,effort,'failed inherited role draft after navigation');
  equal(restored.querySelector('.role-inherited').textContent,'','failed edited role must not follow parent again');
 }finally{w().fetch=saved;}
 $(`[data-role="${name}"] [data-action=settings-retry]`).click();await wait(()=>$('[data-save=roles]').textContent==='저장됨');
 const accepted=await (await saved('/api/settings')).json();
 equal(accepted.roles[name][0].effort,effort,'inherited role retry payload');check(!accepted.roles_inherited[name],'changed role still inherited after retry');
 metrics.push('failed inherited-role effort survives navigation without following parent again; retry makes exactly that draft explicit');
}
async function settingsRoleQueueChecks(){
 const saved=w().fetch,range=$('.role [name=effort]'),statuses=[];let release;
 w().fetch=async(path,options)=>{
  if(options?.method==='POST'&&String(path).startsWith('/settings/roles')){
   if(!release)await new Promise(resolve=>release=resolve);
   const response=await saved(path,options);statuses.push(response.status);return response;
  }
  return saved(path,options);
 };
 const step=()=>{range.value=(Number(range.value)+1)%(Number(range.max)+1);range.dispatchEvent(new (w().Event)('input',{bubbles:true}));range.dispatchEvent(new (w().Event)('change',{bubbles:true}));};
 try{
  step();await wait(()=>release);step();const effort=range.dataset.current;release();
  await wait(()=>statuses.length===2&&$('[data-save=roles]').textContent==='저장됨');
  check(statuses.every(status=>status===200),'queued role edit incorrectly conflicts with own prior save');
  const data=await (await saved('/api/settings')).json();equal(data.roles.implementer[0].effort,effort,'newer role edit lost while saving');
 }finally{w().fetch=saved;}
 metrics.push('role edit made during an in-flight save follows the accepted revision; both writes succeed and newest effort persists');
}
async function settingsConflictDraftChecks(){
 const saved=w().fetch,data=await (await saved('/api/settings')).json(),range=$('.role [name=effort]'),effort=range.dataset.current;let failed=false,status;
 w().fetch=async(path,options)=>{
  if(options?.method==='POST'&&String(path).startsWith('/settings/roles')){
   if(!failed){failed=true;return new (w().Response)(JSON.stringify({error:'역할 저장 실패'}),{status:500});}
   const response=await saved(path,options);status=response.status;return response;
  }
  return saved(path,options);
 };
 try{
  range.value=(Number(range.value)+1)%(Number(range.max)+1);range.dispatchEvent(new (w().Event)('input',{bubbles:true}));range.dispatchEvent(new (w().Event)('change',{bubbles:true}));
  const draft=range.dataset.current;await wait(()=>$('.role.save-failed'));
  const changed=await saved('/settings/retro',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({revision:data.revision,retro:{every:data.retro.every==='1d'?'3d':'1d',at:data.retro.at}})});
  equal(changed.status,200,'external revision change');
  all('.settings-nav a').find(a=>a.pathname==='/settings/accounts').click();await wait(()=>$('#judge-key'));
  const old=$('[data-action=accounts-refresh]');old.click();await wait(()=>!old.isConnected);
  all('.settings-nav a').find(a=>a.pathname==='/settings/roles').click();await wait(()=>$('.role'));
  equal($('.role [name=effort]').dataset.current,draft,'fresh read must retain failed role value');
  $('.role [data-action=settings-retry]').click();await wait(()=>status===409);
  await wait(()=>$('.role [name=effort]').dataset.current===effort);
  check(!$('.role.save-failed'),'409 must clear conflicted draft errors');
 }finally{w().fetch=saved;}
 metrics.push('failed revisioned draft survives explicit refresh; retry keeps its original revision and actual API 409 reloads authoritative roles without overwriting an external edit');
}
async function settingsBinaryChecks(){
 const button=$('[data-judge-enabled]'),status=$('[data-save=judge]'),enabled=button.getAttribute('aria-pressed')==='true',saved=w().fetch;
 let release;
 w().fetch=async(path,options)=>{
  if(options?.method==='POST'&&String(path).startsWith('/judge/enabled'))await new Promise(resolve=>release=resolve);
  return saved(path,options);
 };
 try{
  button.click();equal(button.getAttribute('aria-pressed'),String(!enabled),'Jev icon toggle');
  equal(button.nextElementSibling.textContent,!enabled?'켜짐':'꺼짐','Jev current state text');
  equal(status.textContent,'저장 대기','Jev pending beside toggle');check(!release,'Jev saved without debounce');
  await wait(()=>release);equal(status.textContent,'저장 중','Jev saving');release();
  await wait(()=>status.textContent==='저장됨');
  equal((await (await saved('/api/settings')).json()).judge.enabled,!enabled,'Jev API persisted value');
 }finally{w().fetch=saved;}
 const input=$('#judge-key-input');input.value='not-a-real-key';
 let posts=0;
 w().fetch=(path,options)=>{if(options?.method==='POST'&&String(path).startsWith('/judge/key'))posts++;return saved(path,options);};
 try{input.dispatchEvent(new (w().Event)('input',{bubbles:true}));await new Promise(r=>setTimeout(r,510));equal(posts,0,'API key must not autosave');$('[data-action=key-cancel]').click();equal(input.value,'','API key cancel');}
 finally{w().fetch=saved;}
 metrics.push('Jev power toggle debounce, pending/saving/saved and API persistence; API key typing makes no request, cancel clears only draft');
}
async function settingsDisconnectChecks(){
 const button=$('[data-action=provider-disconnect]'),saved=w().fetch,open=w().open,enabled=$('[data-judge-enabled]').getAttribute('aria-pressed');
 let calls=0,reads=0,version=1,login='';
 const reply=data=>new (w().Response)(JSON.stringify(data),{status:200,headers:{'Content-Type':'application/json'}});
 w().open=()=>null;
 w().fetch=async(path,options)=>{
  const url=String(path).split('?')[0];
  if(options?.method==='POST'&&url==='/judge/enabled')return new (w().Response)(JSON.stringify({error:'Jev 저장 실패'}),{status:500});
  if(options?.method==='POST'&&url==='/provider/disconnect'){calls++;return reply({});}
  if(options?.method==='POST'&&url==='/provider/connect'){login='pending';return reply({code:'settings-login-code'});}
  if(url==='/api/settings'){
   reads++;const data=await (await saved(path,options)).json();
   if(calls){data.accounts[0].connected=false;data.accounts[0].name='확인 후 갱신 '+version;}
   if(login==='done')data.accounts.push({...data.accounts[0],key:'settings-login-test',name:'로그인 갱신 계정',connected:true,rank:2});
   return reply(data);
  }
  return saved(path,options);
 };
 try{
  $('[data-judge-enabled]').click();await wait(()=>$('#judge-key.save-failed'));
  button.click();await wait(()=>$('#settings-confirm')?.open);equal(calls,0,'(al) disconnected before confirmation');
  check($('#settings-confirm').textContent.includes(button.dataset.name+' 연결을 해제할까요? 다시 쓰려면 로그인해야 합니다.'),'(al) confirmation target/result');
  for(theme of ['light','dark']){d().documentElement.dataset.theme=theme;await transitions();appearance();}
  $('#settings-confirm [data-action=settings-confirm-cancel]').click();await wait(()=>!$('#settings-confirm'));equal(calls,0,'cancel disconnected account');
  button.click();await wait(()=>$('#settings-confirm')?.open);$('#settings-confirm [data-action=settings-confirm-ok]').click();await wait(()=>calls===1);
  await wait(()=>all('.provider-table strong').some(el=>el.textContent.includes('확인 후 갱신 1')));
  check($('.provider-table tr[data-account]').textContent.includes('연결 안 됨'),'disconnect refresh must paint fresh account state');
  equal($('[data-judge-enabled]').getAttribute('aria-pressed'),String(enabled!=='true'),'disconnect refresh lost failed draft');
  check($('#judge-key .model-error').textContent.includes('Jev 저장 실패'),'disconnect refresh lost draft error');
  const before=reads;version=2;$('[data-action=accounts-refresh]').click();
  await wait(()=>reads>before&&all('.provider-table strong').some(el=>el.textContent.includes('확인 후 갱신 2')));
  $('[data-action=account-add]').click();await wait(()=>$('#account-dialog')?.open);
  $('#account-dialog [data-action=provider-connect]').click();
  await wait(()=>!$('#account-dialog')&&$('#toasts [data-toast-key=login]'));
  all('.settings-nav a').find(a=>a.pathname==='/settings/notify').click();await wait(()=>$('#retro-card'));
  login='done';d().dispatchEvent(new (w().Event)('visibilitychange'));
  await wait(()=>!$('#toasts [data-toast-key=login]'));
  all('.settings-nav a').find(a=>a.pathname==='/settings/accounts').click();await wait(()=>$('[data-account="settings-login-test"]'));
  check(!$('#toasts [data-toast-key=login]'),'login completion must clear login toast despite failed draft');
  equal($('[data-judge-enabled]').getAttribute('aria-pressed'),String(enabled!=='true'),'login refresh lost failed draft');
 }finally{w().fetch=saved;w().open=open;}
 $('#judge-key [data-action=settings-retry]').click();await wait(()=>$('[data-save=judge]').textContent==='저장됨');
 metrics.push('(al) confirmed disconnect refreshes account state after failed autosave; explicit refresh and login completion also re-read settings while retaining draft value/error; cancel has no effects');
}
async function tab(button,ready){screen+=' '+button;$(button).click();await wait(()=>$(ready)&&visible($(ready)));await scan();}
try{
 await initialList();
 equal(all('#board tr.group').filter(visible).map(row=>row.querySelector('[data-group]').dataset.group).filter(status=>status!=='paused').join(','),'pending,ready,running,blocked','(y) complete flow fixture');
 await staleSnapshot();await staleQuotas();await emptyFilter();
 await shellInteraction();
  await splitLayout();
  check(all('[data-user]').some(el=>el.textContent.includes('🧪 표준 Goal')),'emoji Goal must remain in user data');
  check(all('[data-user]').some(el=>el.textContent.includes('🧪 Task 대기')),'emoji Task must remain in user data');
  check(all('[data-user]').some(el=>el.textContent.includes('🧪 프로젝트')),'emoji project must remain in user data');
  await tab('#bell','#inbox');$('#bell').click();
  await tab('#engine','#engine-menu');$('#engine').click();
 const project=$('#project-filter').options[1].value;
 const contractProject=[...$('#project-filter').options].find(option=>option.textContent.includes('🧪 프로젝트'))?.value;
 check(contractProject,'contract 1 project fixture missing');
 await visit('/tasks?project='+encodeURIComponent(contractProject),'#board tr[data-task]');
 if(visible($('#toolbar-more')))$('#toolbar-more').click();
 await new Promise(r=>setTimeout(r,10));shellGeometry();iconRules();appearance();
 const auto=$('#project-operations [data-execution-action=auto]');check(visible(auto),'contract 1 auto-start unavailable');
 equal(auto.getBoundingClientRect().height,24,'(p) auto-start small label height');
 if($('#toolbar-menu').matches(':popover-open'))$('#toolbar-menu').hidePopover();
 await visit('/tasks?project='+encodeURIComponent(project),'#board tr[data-task]');
 await visit('/task/ui/running','#detail-log .run-heading',()=>{$('#task-compose').open=true;});
 await detailStandard();
 await shellDetailSearch();
 check(visible($('#task-compose [data-action=tell]')),'instruction action not rendered');
 check(all('#detail-log .run-heading').length===2,'fixture must show both runs');
 check(all('#detail-log .event').length>=10,'fixture log events missing');
 await tab('[data-detail-tab=task]','#detail-overview .task-brief');
  const briefCell=$('#detail-overview .task-brief td.markdown');
  check(briefCell.textContent.includes('줄바꿈이 없으면'),'long brief missing');
  const briefStyle=w().getComputedStyle(briefCell);
  check(!['nowrap','pre'].includes(briefStyle.whiteSpace),'detail brief white-space '+briefStyle.whiteSpace);
  check(briefCell.scrollWidth<=briefCell.clientWidth+1,'detail brief clipped');
  check($('#detail-overview .task-brief').getBoundingClientRect().width<=$('#detail').clientWidth+1,'detail brief widened table');
  check(briefCell.getBoundingClientRect().height>36,'detail brief did not wrap');
 await tab('[data-detail-tab=goal]','#goal-data');
 await visit('/task/g/t?source='+encodeURIComponent(contractProject),'#detail-overview .task-brief');
 await tab('[data-detail-tab=goal]','#goal-data .bulk-execution button[data-execution-scope=goal]:not(.execution-icon)');
 await visit('/task/ui/blocked','#task-compose [data-action=answer]:not([hidden])');
 await visit('/task/ui/budget','#task-compose [data-action=grant]:not([hidden])',()=>{$('#task-compose').open=true;});
 await visit('/tasks?view=goals','#goal-board');
 await visit('/tasks?view=graph','.graph-node');
 await visit('/done?view=goals','.done-table');
 await visit('/done?view=tasks','.done-table tr[data-task]');
 await visit('/projects','#page-detail-body [data-project-tab]');
  await projectMenuRefresh();
 await tab('[data-project-tab=overview]','#page-detail-body .overview-values');
 await visit('/usage','.usage-table');
 $('[data-usage=stage]').click();await wait(()=>$('.usage-table th')?.textContent==='역할');await scan();
 await visit('/compare','tr[data-compare]');
 await visit('/compare/report/standard','.compare-arm-chip');
 const source=$('button[data-task="source/one"] [data-user]');check(source&&source.textContent.includes('🧪 비교 원본'),'compare source emoji must remain user data');
 const result=all('button[data-task]').find(button=>button.dataset.task.startsWith('theora-compare-'));check(result,'compare result fixture missing');
 const symbol=d().createTextNode(' ⚡');result.append(symbol);
 try{rejects(iconRules,'compare app result symbol','symbol label');}finally{symbol.remove();}
 metrics.push('compare source emoji retained; app result symbol rejected');
 await visit('/design/'+frame.dataset.chat,'.design-answer');await designChecks();
 for(const page of ['accounts','roles','notify','budget']){
  await visit('/settings/'+page,'.settings-body > *');
  if(page==='accounts'){await settingsBinaryChecks();await settingsDisconnectChecks();}
  if(page==='roles'){await settingsRoleChecks();await settingsRoleDraftChecks();await settingsRoleQueueChecks();await settingsConflictDraftChecks();}
  if(page==='budget'){await settingsLimitsChecks();await settingsInvalidDraftChecks();}
 }
 await overlayChecks(contractProject);
  await touchTargets();
 await fetch('/standard-result',{method:'POST',body:JSON.stringify({status:'pass',width:w().innerWidth,height:w().innerHeight,screens,elements,font:fonts(),browser:navigator.userAgent,metrics})});
}catch(error){
 await fetch('/standard-result',{method:'POST',body:JSON.stringify({status:'fail',width:w()?.innerWidth,height:w()?.innerHeight,screen,theme,screens,error:error.stack})});
}
