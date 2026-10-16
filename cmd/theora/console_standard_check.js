// Executed in the same-origin host, against the shipped controller and HTTP APIs.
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
 const line=probe('color','var(--line)'),pop=probe('boxShadow','var(--shadow-pop)'),ring=probe('boxShadow','inset 0 0 0 1px var(--accent-ring)'),focus=probe('boxShadow','0 0 0 2px var(--accent-soft)');
 for(const el of all('*').filter(visible)){
  const label=selector(el),s=w().getComputedStyle(el);
  check(parseFloat(s.fontWeight)<=600,label+' font-weight: '+s.fontWeight);
  check(parseFloat(s.fontSize)>=11,label+' font-size: '+s.fontSize);
  corners(el,s,label);borders(el,s,label,line);
  if(s.boxShadow!=='none'){
   const floating=el.matches('[popover],dialog,[role=menu],[role=listbox],[role=tooltip],.toast,#quota-list,.log-new');
   const input=el.matches('input,select,textarea')&&el.matches(':focus');
   check((floating&&s.boxShadow===pop)||s.boxShadow===ring||(input&&s.boxShadow===focus),label+' box-shadow: '+s.boxShadow);
  }
  for(const pseudo of ['::before','::after']){
   const ps=w().getComputedStyle(el,pseudo);
   if(ps.content==='none'||ps.content==='normal'||ps.display==='none')continue;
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
function selectedStyle(el){
 const s=w().getComputedStyle(el),label=selector(el);
 colorEqual(s.backgroundColor,probe('color','var(--accent-soft)'),label+' selected tint');
 equal(s.boxShadow,probe('boxShadow','inset 0 0 0 1px var(--accent-ring)'),label+' selected ring');
 for(const meta of [...el.querySelectorAll('small,.muted,.mono,.subtext,time')].filter(visible))colorEqual(w().getComputedStyle(meta).color,probe('color','var(--text-sub)'),selector(meta)+' selected meta');
}
function transitions(){
 void d().body.offsetWidth;
 for(const animation of d().getAnimations())if(animation instanceof w().CSSTransition)animation.finish();
 void d().body.offsetWidth;
}
async function controlsAndStates(){
 const handle=all('.column-size').find(visible);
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
 for(const el of all('.icon-btn').filter(visible)){
  const r=el.getBoundingClientRect();check(r.width===r.height&&[24,28].includes(r.width),selector(el)+' icon button: '+r.width+'×'+r.height);
 }
 const input=all('input:not([type=checkbox]):not([type=radio]):not([type=range]):not([type=file]):not([type=hidden]),select,textarea').find(visible);
 if(input){
  const label=selector(input);colorEqual(w().getComputedStyle(input).borderTopColor,probe('color','var(--line-strong)'),label+' input border');
  input.focus({preventScroll:true});await transitions();
  colorEqual(w().getComputedStyle(input).borderTopColor,probe('color','var(--accent)'),label+' focused border');
  equal(w().getComputedStyle(input).boxShadow,probe('boxShadow','0 0 0 2px var(--accent-soft)'),label+' focused ring');
  input.blur();await transitions();
 }
}
function bulkButtons(){
 for(const button of all('.bulk-execution button:not(.execution-icon)').filter(visible))equal(button.getBoundingClientRect().height,28,selector(button)+' bulk button height');
 const button=all('#goal-data .bulk-execution button:not(.execution-icon)').find(visible);
 if(!button)return;
 const text=button.textContent,width=button.style.width;
 try{
  button.textContent='긴 동작 문구가 여러 줄로 표시되어도 글자를 자르지 않습니다';button.style.width='80px';
  check(button.getBoundingClientRect().height>28&&button.scrollHeight<=button.clientHeight+1&&button.scrollWidth<=button.clientWidth+1,'goal bulk button must grow for wrapped text');
  appearance();
 }finally{button.textContent=text;button.style.width=width;}
}
async function hoverStates(){
 // Preserve CSSOM source order and specificity; only replace the pseudo-class.
 // Remote debugging is deliberately not used to synthesize a pointer.
 const changes=[];
 for(const sheet of d().styleSheets)for(let i=0;i<sheet.cssRules.length;i++){
  const text=sheet.cssRules[i].cssText;if(!text.includes(':hover'))continue;
  changes.push({sheet,i,text});sheet.deleteRule(i);sheet.insertRule(text.replaceAll(':hover','.standard-hover'),i);
 }
 const targets=all('tr[data-task],.graph-node,#sidebar nav a,#project-list a,#quota-list .quota-account').filter(visible);
 const handles=all('.column-size').filter(visible);
 for(const el of [...targets,...handles])el.classList.add('standard-hover');
 try{
  await transitions();
  for(const el of targets){
   if(el.matches('.selected,.active'))selectedStyle(el);
   else {
    colorEqual(w().getComputedStyle(el).backgroundColor,probe('color','var(--bg-hover)'),selector(el)+' hover');
    for(const meta of [...el.querySelectorAll('small,.muted,.mono,.subtext,time')].filter(visible))colorEqual(w().getComputedStyle(meta).color,probe('color','var(--text-sub)'),selector(meta)+' hover meta');
   }
  }
  appearance();
 }finally{
  for(const el of [...targets,...handles])el.classList.remove('standard-hover');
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
async function scan(){
 for(theme of ['light','dark']){
  d().documentElement.dataset.theme=theme;
  // Let color transitions finish; scans must observe stable computed values.
  await transitions();
  tokens();await controlsAndStates();await hoverStates();appearance();if(screens===0)checkDetectors();screens++;
 }
}
async function visit(path,ready){
 screen=path;
 await new Promise(resolve=>{frame.onload=resolve;frame.src=path;});
 await wait(()=>$(ready));
 await scan();
}
async function tab(button,ready){screen+=' '+button;$(button).click();await wait(()=>$(ready)&&visible($(ready)));await scan();}
try{
 await visit('/tasks?view=status','#board tr[data-task]');
 const project=$('#project-filter').options[1].value;
 const contractProject=[...$('#project-filter').options].find(option=>option.textContent.includes('🧪 프로젝트'))?.value;
 check(contractProject,'contract 1 project fixture missing');
 await visit('/tasks?project='+encodeURIComponent(project),'#board tr[data-task]');
 await visit('/task/ui/running','#detail-log .run-heading');
 check(all('#detail-log .run-heading').length===2,'fixture must show both runs');
 check(all('#detail-log .event').length>=10,'fixture log events missing');
 await tab('[data-detail-tab=task]','#detail-overview .task-brief');
 await tab('[data-detail-tab=goal]','#goal-data');
 await visit('/task/g/t?source='+encodeURIComponent(contractProject),'#detail-overview .task-brief');
 await tab('[data-detail-tab=goal]','#goal-data .bulk-execution button[data-execution-scope=goal]:not(.execution-icon)');
 await visit('/tasks?view=goals','#goal-board');
 await visit('/tasks?view=graph','.graph-node');
 await visit('/done?view=goals','.done-table');
 await visit('/done?view=tasks','.done-table tr[data-task]');
 await visit('/projects','#page-detail-body [data-project-tab]');
 await tab('[data-project-tab=overview]','#page-detail-body .overview-values');
 await visit('/usage','.usage-table');
 await visit('/compare','tr[data-compare]');
 await visit('/compare/report/standard','.compare-arm-chip');
 await visit('/design/'+frame.dataset.chat,'.design-answer');
 for(const page of ['accounts','roles','notify','budget'])await visit('/settings/'+page,'.settings-body > *');
 await fetch('/standard-result',{method:'POST',body:JSON.stringify({status:'pass',width:w().innerWidth,height:w().innerHeight,screens,elements,font:fonts(),browser:navigator.userAgent,metrics})});
}catch(error){
 await fetch('/standard-result',{method:'POST',body:JSON.stringify({status:'fail',width:w()?.innerWidth,height:w()?.innerHeight,screen,theme,screens,error:error.stack})});
}
