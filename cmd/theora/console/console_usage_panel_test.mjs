// This fixture does not measure layout.
import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
import vm from 'node:vm';
const read = name => readFile(new URL(name,import.meta.url),'utf8');
const dataURL = text => 'data:text/javascript;base64,'+Buffer.from(text).toString('base64');
const graph = dataURL(await read('console/graph.js'));
const V = await import(dataURL((await read('console/views.js')).replace("'./graph.js'",JSON.stringify(graph))));
const L = await import(dataURL(await read('console/lang.js')));
const script = await read('console/console.js');
const section = (start,end) => script.slice(script.indexOf(start),script.indexOf(end,script.indexOf(start)));
const now=Date.parse('2026-10-15T12:00:00Z'), future=new Date(now+3*3600000+12*60000).toISOString();
for(const [hours,minutes,want] of [[53,0,'2일 5시간 후'],[53,30,'2일 5시간 후'],[48,0,'2일 후'],[-79,0,'3일 7시간 전'],[-72,0,'3일 전'],[3,16,'3시간 16분 후']]) {
 const at=new Date(now+hours*3600000+minutes*60000).toISOString();
 assert.equal(V.relative(at,now),want);
}
for(const [render,hours,want] of [[V.resetText,53,'2일 5시간 후'],[V.resetText,-79,'리셋 지남']]) {
 assert.equal(render(new Date(now+hours*3600000).toISOString(),now),want);
}
const dayReset=new Date(now+53*3600000).toISOString();
const dayWindow=V.quotaWindows({windows:[{label:'1주 · Fable',used_percent:12.8,resets_at:dayReset}]},now);
const [,windowTip,windowLabel,windowReset]=dayWindow.match(/^<div class="quota-bar[^"]*" data-used="13"><span class="quota-label[^"]*"[^>]* tabindex="0" data-tip="([^"]*)">([^<]*)<\/span><small class="quota-reset-time">((?:(?!<\/small>)[\s\S])*)<\/small><strong class="quota-percent">13%<\/strong><\/div>$/)||[];
assert.equal(windowLabel,'1주 · Fable');assert.equal(windowTip,windowLabel);assert.match(windowReset,/>2일 5시간 후<\/time>/);
console.log('PASS day display: days plus whole hours in both directions, zero hours omitted, minutes below a day only, past reset unchanged, one bar with focusable full-label tooltip, reset, percent');
for(const [name,want] of [['alpha@example.invalid','al***@example.invalid'],['a@example.invalid','***@example.invalid'],['ab@example.invalid','a***@example.invalid'],['팀 별칭','팀 별칭']])assert.equal(V.quotaName(name),want);
for(const [value,want] of [[0,'0'],['0','0'],['62400.651','62,400.65'],[null,'—'],['','—'],['unlimited','unlimited']])assert.equal(V.quotaCredits(value),want);
for(const at of [new Date(now-1).toISOString(),new Date(now).toISOString(),'',null,'0001-01-01T00:00:00Z','bad']) {
 const html=V.quotaWindows({windows:[{label:'5h',used_percent:12.8,resets_at:at}]},now);
 assert.match(html,/갱신 대기/);assert.doesNotMatch(html,/리셋 지남|10\/15/);
}
const fresh=V.quotaWindows({windows:[{label:'5h',used_percent:12.8,resets_at:future}]},now);
assert.ok(fresh.includes('data-tip="2026-10-16 00:12 KST"'));assert.ok(fresh.includes('tabindex="0"'));assert.ok(fresh.includes('datetime="'+future+'"'));
assert.match(fresh,/3시간 12분 후/);assert.match(fresh,/>13%/);assert.ok(fresh.includes(`data-tip="${V.stamp(future)}"`));
assert.match(V.quotaWindows({windows:[{label:'1주',used_percent:0,resets_at:new Date(now+1).toISOString()}]},now),/1분 이내 후/);
assert.match(V.quotaCells({connected:true,windows:[{label:'5h',used_percent:1,resets_at:'2020-01-01T00:00:00Z'}]}),/리셋 지남/);
console.log('PASS display: short emails, alias, credits, integer %, future/boundary/past/missing reset, settings unchanged');

const nextReset=new Date(Date.now()+86400000).toISOString();
const windows=[{label:'5h',used_percent:12.8,resets_at:nextReset},{label:'1주',used_percent:81,resets_at:nextReset}];
const rows=[
 {provider:'codex',key:'codex-2',rank:2,name:'ab@example.invalid',connected:true,state:'idle',plan:'Plus',credits:0,windows:[windows[0]]},
 {provider:'claude',key:'claude',rank:1,name:'팀 별칭',connected:true,state:'active',plan:'Max',windows:[windows[1]]},
 {provider:'codex',key:'codex',rank:1,name:'alpha@example.invalid',connected:true,state:'active',plan:'Pro',credits:'62400.651',windows},
 {provider:'codex',key:'disconnected',rank:3,name:'끊긴 계정',connected:false,observed_at:new Date(now).toISOString(),windows},
 {provider:'coral',key:'coral',connected:false,windows:[]},
];
const originalRows=JSON.stringify(rows);
const nodes=new Map(), listeners=new Map(), timers=new Map();let timerID=0;
const document={activeElement:null,querySelector(){return null;},addEventListener(type,fn){listeners.set(type,fn);},dispatch(type,event){listeners.get(type)(event);}};
class Node {
 constructor(id='',parent=null,dataset={}){this.id=id;this.parent=parent;this.dataset=dataset;this.scrollTop=0;this.children=[];this.attrs={};this._html='';this.handlers=new Map();this.opened=false;this.className='';const props=new Map();this.style={setProperty:(key,value)=>props.set(key,String(value)),getPropertyValue:key=>props.get(key)||'',removeProperty:key=>props.delete(key)};}
 setAttribute(key,value){this.attrs[key]=String(value);}
 getAttribute(key){if(key==='id')return this.id||null;if(key==='class')return this.className||null;if(key.startsWith('data-'))return this.dataset[key.slice(5).replace(/-([a-z])/g,(_,c)=>c.toUpperCase())]??null;return this.attrs[key]??null;}
 hasAttribute(key){return this.getAttribute(key)!==null;}
 getAttributeNames(){return [...new Set([...Object.keys(this.attrs),...(this.id?['id']:[]),...Object.keys(this.dataset).map(k=>'data-'+k.replace(/[A-Z]/g,c=>'-'+c.toLowerCase()))])];}
 get tagName(){return (this.tag||'div').toUpperCase();}
 get parentElement(){return this.parent;}
 get ownerDocument(){return document;}
 getBoundingClientRect(){return {top:0,left:0,right:0,bottom:0,width:0,height:0};}
 get isConnected(){return this===document.body||!!this.parent?.isConnected||nodes.get(this.id)===this;}
 checkVisibility({visibilityProperty=false}={}) {
  if(!this.isConnected||this.style.getPropertyValue('display')==='contents')return false;
  let visibility='';
  for(let node=this;node;node=node.parentElement) {
   if(node.hidden||node.hasAttribute('hidden')||node.style.getPropertyValue('display')==='none')return false;
   visibility ||= node.style.getPropertyValue('visibility');
  }
  return !visibilityProperty||!['hidden','collapse'].includes(visibility);
 }
 contains(node){return node===this||this.children.some(child=>child.contains(node));}
 addEventListener(type,fn){this.handlers.set(type,fn);}
 set open(value){if(this.opened===value)return;this.opened=value;if(!this.queued){this.queued=true;queueMicrotask(()=>{this.queued=false;this.handlers.get('toggle')?.();});}}
 get open(){return this.opened;}
 set innerHTML(html){
  if(document.activeElement!==this&&this.contains(document.activeElement))document.activeElement=document.body;
  for(const child of this.children)child.parent=null;
  this._html=html;this.children=[];
   if(this.id==='quota-list')for(const match of html.matchAll(/class="(quota-bar [^"]*)" data-used="([^"]+)"/g)){
    const node=new Node('',this,{used:match[2]});node.className=match[1];this.children.push(node);
   }
  if(this.id==='quota-card'){
   const menu=new Node('quota-menu',this),summary=new Node('',menu),list=new Node('quota-list',menu);
   summary.tag='summary';menu.children=[summary,list];this.children=[menu];nodes.set(menu.id,menu);nodes.set(list.id,list);
  }
  if(this.id==='quota-list')for(const match of html.matchAll(/data-quota="([^"]+)"[^>]*>/g)){
   const row=new Node('',this,{quota:match[1]});row.tag='div';row.attrs.tabindex='0';this.children.push(row);
   const offset=html.indexOf('</div>',match.index), fragment=html.slice(match.index,offset);
   if(fragment.includes('href="/settings/accounts"')){const link=new Node('',row);link.tag='a';link.attrs.href='/settings/accounts';row.children.push(link);}
  }
 }
 get innerHTML(){return this._html.replace(/ data-user(?=[ >])/g,'');}
 querySelector(selector){return this.querySelectorAll(selector)[0]||null;}
 querySelectorAll(selector){return this.children.flatMap(node=>[...(node.matches(selector)?[node]:[]),...node.querySelectorAll(selector)]);}
 closest(selector){return this.matches(selector)?this:this.parent?.closest(selector)||null;}
 matches(selector){return selector.split(',').some(part=>{
  const tag=part.match(/^[a-z][\w-]*/i);if(tag&&tag[0].toUpperCase()!==this.tagName)return false;
  const id=part.match(/#([\w-]+)/);if(id&&id[1]!==this.id)return false;
  for(const [,name] of part.matchAll(/\.([\w-]+)/g))if(!this.className.split(/\s+/).includes(name))return false;
  for(const [,name,quoted,bare] of part.matchAll(/\[([\w-]+)(?:=(?:"([^"]*)"|([^\]\s]+)))?\]/g)){
   const value=quoted??bare;if(!this.hasAttribute(name)||value!==undefined&&this.getAttribute(name)!==value)return false;
  }
  return true;
 });}
 focus(options){assert.deepEqual({...options},{preventScroll:true});document.activeElement=this;}
 click(){document.dispatch('click',{target:this,button:0,preventDefault(){}});}
}
document.body=new Node('fixture-body');
document.documentElement=new Node();document.defaultView={innerWidth:1200,innerHeight:900};
nodes.set('quota-card',new Node('quota-card'));nodes.set('snapshot-status',new Node('snapshot-status'));
// Only modeled DOM state is checked here; the fixture has no layout engine.
for(const [name,change,boxVisible,cssVisible=boxVisible] of [
 ['connected',()=>{},true],
 ['detached',parent=>parent.parent=null,false],
 ['hidden ancestor',parent=>parent.setAttribute('hidden',''),false],
 ['hidden target',(_parent,child)=>child.hidden=true,false],
 ['display:none ancestor',parent=>parent.style.setProperty('display','none'),false],
 ['display:contents target',(_parent,child)=>child.style.setProperty('display','contents'),false],
 ['visibility:hidden ancestor',parent=>parent.style.setProperty('visibility','hidden'),true,false],
 ['visibility:collapse target',(_parent,child)=>child.style.setProperty('visibility','collapse'),true,false],
 ['visible descendant override',(parent,child)=>{parent.style.setProperty('visibility','hidden');child.style.setProperty('visibility','visible');},true],
 ['inert and disabled remain visible',(parent,child)=>{parent.setAttribute('inert','');child.setAttribute('disabled','');},true]
]) {
 const parent=new Node('',document.body),child=new Node('',parent);parent.children=[child];
 change(parent,child);
 assert.equal(child.checkVisibility(),boxVisible,name+' box visibility');
 assert.equal(child.checkVisibility({visibilityProperty:true}),cssVisible,name+' requested CSS visibility');
}
console.log('PASS local DOM visibility: connected/detached, hidden, display, requested visibility inheritance and inert/disabled separation');
const apiRows=structuredClone(rows), apiSnapshot={providers:[{id:'codex',name:'Codex',login:true,key:false,connected:true},{id:'claude',name:'Claude',login:true,key:true,connected:true},{id:'xai',name:'xAI',login:true,key:false,connected:true},{id:'coral',name:'Coral',login:false,key:true,connected:true},{id:'hive',name:'Hive',login:false,key:true,connected:true}],engine:{state:'running'}};
const state={quotas:structuredClone(rows),quota:'codex',quotaHTML:null,quotaOpen:false,quotaPending:0,quotaTimer:null,quotaError:'',snapshot:structuredClone(apiSnapshot),serial:0,uiRestart:null};
V.setProviderSource(()=>state.snapshot?.providers||[]);
let posts=[], reads=[], nextPost=()=>Promise.resolve({}), notices=[], tick=Date.now();
class PanelDate extends Date {static now(){return tick;}}
const context=vm.createContext({...L,V,state,document,$:id=>nodes.get(id),Date:PanelDate,console,
 onAction(){},
 setTimeout(fn){timers.set(++timerID,fn);return timerID;},clearTimeout(id){timers.delete(id);},
 post(path,body){posts.push({path,body});return nextPost();},
 get:async path=>{reads.push(path);assert.ok(['/api/snapshot','/api/quotas'].includes(path));return structuredClone(path==='/api/quotas'?apiRows:apiSnapshot);},
 paintPush(){},readVisiblePanels:async()=>{state.quotas=await context.get('/api/quotas');vm.runInContext('quotas();quotaProgress();accountQuotas();roleBadges()',context);},header(){},view:async()=>{},accountQuotas(){},roleBadges(){},markSelected(){},closeToast(){},fail:e=>notices.push(e.message),remember(){},closeMenus(){},menuKey(){}});
// Quota declarations must not capture another feature's top-level DOM registration.
const quotaCalls=['quotaProgress','finishQuota','refreshQuota'].map(name=>{
 const match=script.match(new RegExp(`^(?:async )?function ${name}\\([^]*?^\\}`,'m'));
 assert.ok(match,'missing quota declaration: '+name);return match[0];
}).join('\n');
vm.runInContext(section('function focusKeys(','function closeToast(')+section('function quotas()','function resetTables()')+quotaCalls+section('async function refresh(reloadSettings','function revealDetail()')+section("document.addEventListener('click',event=>{\n const read=","$('search').oninput"),context);
const draw=()=>vm.runInContext('quotas()',context), receive=()=>{state.snapshot=structuredClone(apiSnapshot);return vm.runInContext('refresh()',context);};
const flush=()=>new Promise(resolve=>setImmediate(resolve));
const menu=()=>nodes.get('quota-menu'), list=()=>nodes.get('quota-list');
const toggle=async open=>{menu().open=open;await flush();};
const key=(node,value)=>{let prevented=false;document.dispatch('keydown',{target:node,key:value,preventDefault(){prevented=true;}});assert.ok(prevented);};
draw();assert.equal(posts.length,0);
let html=list().innerHTML;
assert.equal((html.match(/<h3>Codex<\/h3>/g)||[]).length,1);assert.equal((html.match(/<h3>Claude<\/h3>/g)||[]).length,1);
assert.ok(html.indexOf('data-quota="codex"')<html.indexOf('data-quota="codex-2"'));
assert.equal((html.match(/class="quota-bar /g)||[]).length,4);
for(const raw of ['alpha@example.invalid','ab@example.invalid','사용 중','대기</span>','연결됨','class="card'])assert.ok(!html.includes(raw),raw);
assert.doesNotMatch(html,/<p[ >]/);assert.equal(nodes.get('quota-card').getAttribute('aria-label'),'사용현황');
const summary=menu().querySelector('summary');assert.match(summary.innerHTML,/al\*\*\*@example.invalid/);assert.ok(!summary.innerHTML.includes('alpha@example.invalid'));
for(const html of [list().innerHTML,summary.innerHTML])assert.doesNotMatch(html,/data-quota="disconnected"|data-quota="coral"|<h3>Coral<\/h3>|끊긴 계정/);
state.quota='disconnected';draw();assert.match(summary.innerHTML,/Codex · a\*\*\*@example.invalid/);assert.equal(state.quota,'disconnected');
assert.equal(JSON.stringify(state.quotas),originalRows);
state.quotas=state.quotas.map(row=>({...row,connected:false}));const disconnectedRows=JSON.stringify(state.quotas);draw();
assert.match(list().innerHTML,/연결된 계정 없음/);assert.match(list().innerHTML,/href="\/settings\/accounts"/);assert.equal(summary.innerHTML,'연결된 계정 없음');
assert.doesNotMatch(list().innerHTML,/data-quota=/);assert.equal(JSON.stringify(state.quotas),disconnectedRows);
state.quotas=structuredClone(rows);state.quota='codex';draw();
for(const [percent,used,tone,severity='normal'] of [[74,74,''],[75,75,'warning'],[89,89,'warning'],[90,90,'critical'],[100,100,'critical'],[120,100,'critical'],[-5,0,''],[74.6,75,'warning'],[50,50,'warning','warning']]){
 const window={label:'한도',used_percent:percent,severity,resets_at:nextReset},root=new Node('quota-list');root.innerHTML=V.quotaWindows({windows:[window]},now);
 const node=root.querySelectorAll('[data-used]')[0];assert.ok(node);assert.equal(node.dataset.used,String(used));assert.equal(node.className.trim(),('quota-bar '+tone).trim());
 assert.match(root.innerHTML,new RegExp(`<strong class="quota-percent">${Math.round(percent)}%<\\/strong>`));
 state.quotas[2].windows=[window];draw();const drawn=list().querySelectorAll('[data-used]');assert.ok(drawn.length);
 assert.equal(drawn[0].dataset.used,String(used));for(const item of drawn)assert.equal(item.style.getPropertyValue('--used'),item.dataset.used);
}
state.quotas=structuredClone(rows);draw();
console.log('PASS connected panel: disconnected observations/empty Coral hidden, saved disconnected selection retained, empty connected list/settings link, raw rows unchanged; rounded/clamped usage and tone boundaries, rendered CSSOM fill');
const originalMenu=menu();await toggle(true);assert.equal(posts.length,1);assert.equal(posts[0].path,'/quota/refresh');assert.match(list().innerHTML,/조회 중…/);
draw();draw();assert.equal(menu(),originalMenu);assert.ok(menu().open);assert.equal(posts.length,1);
list().scrollTop=47;const second=list().children.find(n=>n.dataset.quota==='codex-2');document.activeElement=second;
key(second,'Enter');assert.equal(state.quota,'codex-2');assert.equal(document.activeElement.dataset.quota,'codex-2');assert.equal(list().scrollTop,47);
key(document.activeElement,' ');assert.equal(posts.length,1);assert.ok(menu().open);
await toggle(false);await toggle(true);assert.equal(posts.length,1);
apiRows[0].observed_at=new Date(++tick).toISOString();await receive();assert.equal(state.quotaPending,0);assert.equal(timers.size,1);assert.ok(timers.has(state.quotaResetTimer));
await toggle(false);timers.get(state.quotaResetTimer)();assert.equal(posts.length,2);assert.ok(state.quotaPending);
apiRows[0].observed_at=new Date(++tick).toISOString();await receive();assert.equal(state.quotaPending,0);assert.equal(timers.size,1);
await toggle(false);await toggle(true);assert.equal(posts.length,3);
apiRows[0].windows[0].resets_at='2000-01-01T00:00:00Z';apiRows[0].observed_at=new Date(++tick).toISOString();await receive();assert.match(list().innerHTML,/갱신 대기/);
apiRows[0].windows[0].resets_at=new Date(tick+3600000).toISOString();apiRows[0].observed_at=new Date(++tick).toISOString();await receive();assert.doesNotMatch(list().innerHTML,/갱신 대기/);
assert.equal(reads.filter(path=>path==='/api/snapshot').length,0);assert.ok(reads.filter(path=>path==='/api/quotas').length>0);
console.log('PASS events: grouping/rank, masked summary, Enter/Space, stable details, scroll/focus, one POST/open, pending dedup, completion/reopen, new reset');
nextPost=()=>Promise.reject(new Error('test failure'));await toggle(false);await toggle(true);assert.equal(posts.length,4);assert.equal(state.quotaPending,0);assert.match(list().innerHTML,/조회 실패/);assert.deepEqual(notices,['test failure']);
nextPost=()=>Promise.resolve({});await toggle(false);await toggle(true);assert.equal(posts.length,5);
const expire=timers.get(state.quotaTimer);expire();assert.equal(state.quotaPending,0);assert.match(list().innerHTML,/조회 시간 초과/);
await toggle(false);await toggle(true);assert.equal(posts.length,6);
apiRows[0].observed_at=new Date(++tick).toISOString();await receive();
let rejectOld;nextPost=()=>new Promise((_,reject)=>{rejectOld=reject;});await toggle(false);await toggle(true);assert.equal(posts.length,7);
tick+=30000;timers.get(state.quotaTimer)();
nextPost=()=>Promise.resolve({});await toggle(false);await toggle(true);assert.equal(posts.length,8);
const latest=state.quotaPending;rejectOld(new Error('late failure'));await flush();assert.equal(state.quotaPending,latest);assert.ok(latest);assert.match(list().innerHTML,/조회 중…/);
apiSnapshot.engine.state='stopped';await receive();await toggle(false);await toggle(true);assert.equal(posts.length,8);assert.match(list().innerHTML,/엔진 정지/);
state.quotas[0].state='rejected';state.quotas[0].reason='denied';state.quotas[0].error='failed';draw();
assert.match(list().innerHTML,/거부됨/);assert.match(list().innerHTML,/마지막 확인/);assert.match(list().innerHTML,/data-tip="failed"/);
state.quotas[0].state='exhausted';draw();assert.match(list().innerHTML,/한도 소진/);
const selected=state.quotas.find(q=>q.key===state.quota), never=selected.observed_at;
selected.observed_at='0001-01-01T00:00:00Z';selected.error='first read failed';draw();
const account=list().innerHTML.split('data-quota="'+selected.key+'"')[1];
assert.match(account,/관측 없음/);assert.doesNotMatch(account,/마지막 확인/);
assert.match(menu().querySelector('summary').innerHTML,/관측 없음/);assert.doesNotMatch(menu().querySelector('summary').innerHTML,/마지막 확인/);
assert.match(V.quotaCells(selected),/관측 없음/);assert.doesNotMatch(V.quotaCells(selected),/마지막 확인/);
selected.observed_at=never;selected.error='';
document.activeElement=list().children.find(n=>n.dataset.quota==='codex-2');state.quotas[0].plan='Other';draw();assert.equal(document.activeElement.dataset.quota,'codex-2');assert.equal(list().scrollTop,47);
assert.equal(JSON.stringify(rows),originalRows);
console.log('PASS errors: failure/timeout retry, stopped POST=0, connected account focus, rejected/exhausted/error, server fixture unmodified');
for(const connected of [false,true])for(const name of [apiRows[0].key,'',null]) {
 apiRows[0].connected=connected;apiRows[0].name=name;await receive();
 if(!connected){assert.doesNotMatch(list().innerHTML,/data-quota="codex-2"/);continue;}
 key(list().children.find(n=>n.dataset.quota==='codex-2'),'Enter');
 const row=list().innerHTML.split('<div class="quota-account').find(part=>part.split('>')[0].includes('data-quota="codex-2"')).split('</section>')[0].replace('data-quota="codex-2"','');
 assert.match(row,/<strong class="quota-name">2\. 계정 2<\/strong>/);
 assert.ok(!row.includes('codex-2'),'key must not appear in displayed text or accessibility/title attributes');
 assert.match(summary.innerHTML,/Codex · 계정 2/);assert.ok(!summary.innerHTML.includes('codex-2'));
 assert.equal(state.quotas[0].key,'codex-2');assert.equal(state.quotas[0].name,name);
}
for(const name of ['팀 별칭','codex-3']) {
 apiRows[0].name=name;await receive();
 assert.ok(list().innerHTML.includes(`<strong class="quota-name">2. ${name}</strong>`));
 assert.ok(summary.innerHTML.includes(`Codex · ${name}`));assert.equal(apiRows[0].name,name);
}
assert.equal(posts.length,8);assert.equal(JSON.stringify(rows),originalRows);
console.log('PASS unnamed accounts: connected/disconnected API key-name, empty/null name, neutral row/summary/accessibility text, aliases and server identifiers unchanged');
assert.match(V.quotaCells({connected:true,windows:[]}),/한도 정보 없음/);
const choices=[{key:'codex-2',provider:'codex',connected:false},{key:'codex-3',provider:'codex',connected:true,state:'active'},{key:'claude',provider:'claude'}];
assert.equal(V.quotaChoice(choices,'codex-2'),choices[0]);assert.equal(V.quotaChoice(choices,'codex'),choices[1]);choices[1].connected=false;
assert.equal(V.quotaChoice(choices,'codex'),choices[0]);assert.equal(V.quotaChoice(choices,'missing'),choices[0]);assert.equal(V.quotaChoice([],'codex'),undefined);
const badgeRows=[{provider:'codex',connected:true,state:'rejected'},{provider:'codex',connected:true,state:'rejected'}];
assert.match(V.roleEntryBadge(badgeRows,'codex',now),/거부됨/);
badgeRows.forEach((a,i)=>Object.assign(a,{state:'exhausted',until:new Date(now+(i+1)*3600000).toISOString()}));
const badge=V.roleEntryBadge(badgeRows,'codex',now);assert.ok(badge.includes(V.timeTag(badgeRows[0].until,now)));assert.ok(!badge.includes(V.timeTag(badgeRows[1].until,now)));
for(const change of [{state:'active'},{until:new Date(now-1).toISOString()}]){const mixed=structuredClone(badgeRows);Object.assign(mixed[1],change);assert.equal(V.roleEntryBadge(mixed,'codex',now),'');}
assert.equal(V.roleEntryBadge([],'codex',now),'');
state.quotas=[{provider:'claude',connected:true,kind:'api_key',tracked:false},{provider:'codex',connected:true,observed_at:'0001-01-01'}];state.quotaPending=tick;vm.runInContext('quotaProgress()',context);assert.equal(state.quotaPending,tick);
state.quotas.pop();vm.runInContext('quotaProgress()',context);assert.equal(state.quotaPending,0);
console.log('PASS settings quota behavior: no windows, exact/active/first choice, all-rejected/earliest-exhausted/mixed badges, API key does not end an unobserved account wait');
console.log(`Environment: ${process.version} ${process.platform}/${process.arch}; shipped console.js/views.js; browser layout NOT tested`);

{
 const raw='<script>alert(1)</script> <img src=x onerror="bad">';
 const html=V.md(raw+' [bad](javascript:alert) [mail](mailto:a@b) [data](data:text/html,bad)');
 assert.ok(html.includes('&lt;script&gt;'));assert.doesNotMatch(html,/<script|<img|<a /);
 for(const c of [...Array.from({length:32},(_,i)=>String.fromCharCode(i)),String.fromCharCode(127),'\\',' '])for(const url of ['javascript:bad','mailto:a@b','data:text/html,bad','https://ok.invalid'])assert.doesNotMatch(V.md('[bad]('+c+url+')'),/<a /);
 for(const url of ['http://example.invalid','https://example.invalid','/doc','./doc','../doc','doc.md'])assert.ok(V.md('[open]('+url+')').includes('<a href="'+url+'"'+(url.startsWith('http')?' target="_blank"':'')+' rel="noopener noreferrer">open</a>'));
 assert.doesNotMatch(V.md('[quoted](https://example.invalid/"onclick="bad)'),/href="[^>]*"onclick=/);
 const syntax=V.md('# Head\n\n**bold** and \x60code\x60\n\n- [x] done\n- [ ] next\n\n1. ordered\n\n> quoted\n\n| A | B |\n| --- | --- |\n| one | two |\n\n\x60\x60\x60\n<raw>\n\x60\x60\x60');
 for(const tag of ['<h1>','<strong>','<code>','<ul>','<ol>','<blockquote>','<thead>','<pre>',' checked'])assert.ok(syntax.includes(tag),tag);
 assert.ok(syntax.includes('&lt;raw&gt;'));assert.doesNotMatch(syntax,/<raw>/);
 for(const [row,want] of [[String.raw`| a \| b | c |`,['a | b','c']],[String.raw`a | b\|`,['a','b|']]]) {
  const table=V.md('| A | B |\n| --- | --- |\n'+row);
  const cells=[...table.matchAll(/<td[^>]*>(.*?)<\/td>/g)].map(match=>match[1]);
  assert.deepEqual(cells,want,row);
 }
}
state.snapshot.judge={status:'정상',month:{cost:'$1'},url:'https://typesafe.invalid'};draw();
assert.ok(list().innerHTML.indexOf('id="judge-line"')>list().innerHTML.lastIndexOf('quota-account'));
console.log('PASS Markdown syntax and hostile HTML/URLs/controls; sidebar Jev follows accounts');

apiSnapshot.engine.state='running';state.quotaPending=0;state.quotaError='';
apiRows.splice(0,apiRows.length,{provider:'coral',key:'coral',name:'API 키 …1234',rank:1,connected:true,kind:'api_key',state:'active'});
state.quota='coral';await receive();await toggle(false);
const priorPosts=posts.length;await toggle(true);
assert.equal(posts.length,priorPosts+1);assert.ok(state.quotaPending);assert.match(list().innerHTML,/조회 중…/);
await receive();assert.ok(state.quotaPending,'Coral-only wait ended without observation');
await toggle(false);await toggle(true);assert.equal(posts.length,priorPosts+1);
for(const render of [V.quotaCells,q=>V.quotaDetails(q,'coral')])assert.match(render(apiRows[0]),/API 크레딧/);
apiRows[0].observed_at=new Date(++tick).toISOString();apiRows[0].credits='$34.14';await receive();
assert.equal(state.quotaPending,0);assert.match(list().innerHTML,/잔액 \$34\.14/);assert.match(menu().querySelector('summary').innerHTML,/잔액 \$34\.14/);
for(const render of [V.quotaCells,q=>V.quotaDetails(q,'coral')])assert.match(render(apiRows[0]),/잔액 \$34\.14/);
await toggle(false);await toggle(true);assert.ok(state.quotaPending);
apiRows[0].error='quota unavailable';apiRows[0].error_at=new Date(++tick).toISOString();await receive();
assert.equal(state.quotaPending,0);
for(const html of [list().innerHTML,V.quotaCells(apiRows[0])]){
 assert.match(html,/잔액 \$34\.14/);assert.match(html,/quota unavailable/);assert.match(html,/마지막 확인/);
}
assert.match(V.quotaCells(apiRows[0]),/관측/);assert.ok(V.quotaCells(apiRows[0]).includes(apiRows[0].observed_at));
for(const provider of ['claude','hive']) {
 apiRows[0]={...apiRows[0],provider,key:provider,tracked:false,credits:''};
 await receive();await toggle(false);await toggle(true);
 assert.equal(V.quotaQueryable(apiRows[0]),false);
 assert.equal(state.quotaPending,0,provider+' key-only wait must finish immediately');
 assert.doesNotMatch(list().innerHTML,/조회 중…/);
 assert.doesNotMatch(menu().querySelector('summary').innerHTML,/관측|마지막 확인|quota unavailable/);
 for(const html of [list().innerHTML,V.quotaCells(apiRows[0]),V.quotaDetails(apiRows[0],provider)]){
  assert.match(html,/API 크레딧/);assert.doesNotMatch(html,/관측|마지막 확인|quota unavailable/);
 }
}
state.quotaReadError='panel read failed';draw();
for(const html of [list().innerHTML,menu().querySelector('summary').innerHTML])assert.ok(html.includes('panel read failed'));
state.quotaReadError='';draw();
console.log('PASS key quotas: Coral-only wait/reopen dedup, balances unchanged in both views, last good balance plus query error/time, tracked:false Claude/Hive key-only immediate completion without observation/error in panel and summary, panel read failure still shown');
nodes.set('inbox',Object.assign(new Node('inbox'),{hidden:true}));
vm.runInContext(section("document.addEventListener('click',event=>{\n if(!$('inbox')",'const phoneWidth').replace("('click'","('outside'"),context);
await toggle(true);document.dispatch('outside',{target:list().children[0]});assert.ok(menu().open);
document.dispatch('outside',{target:new Node('elsewhere')});assert.ok(!menu().open);
console.log('PASS outside click closes the quota panel, inside click keeps it open');

// Exercise the rendered quota-account badges through the full shipped event dispatcher.
{
 const dom=await import('./console_dom_fixture.mjs');
 const root=dom.document.createElement('div');dom.document.body.append(root);
 for(const phone of [false,true])for(const [status,reason,until,label] of [
  ['rejected','denied <safe>\nfull reason','','거부됨'],['rejected','','','거부됨'],
  ['exhausted','credit: low','2099-01-01T00:00:00Z','크레딧 소진'],['exhausted','','2099-01-01T00:00:00Z','한도 소진'],
  ['exhausted','credit: low','','크레딧 소진'],['exhausted','','','한도 소진']
 ]){
  dom.mediaChange('(width < 689px)',phone);
  root.innerHTML=dom.V.quotaDetails({key:'badge-panel',provider:'claude',rank:1,name:'Panel account',kind:'api_key',state:status,reason,until},'');
  const card=root.querySelector('.quota-account'),badge=card.querySelector('.badge'),detail=badge.querySelector('.account-status-detail');
  assert.equal(badge.querySelector('.account-status-name').textContent,label);
  if(!detail){assert.equal(badge.textContent,label);assert.equal(badge.getAttribute('aria-expanded'),null);continue;}
  assert.deepEqual(badge.children.map(n=>n.className),['account-status-name','account-status-detail']);
  assert.equal(badge.getAttribute('role'),'button');assert.equal(badge.getAttribute('tabindex'),'0');assert.equal(badge.getAttribute('aria-expanded'),'false');
  const before=dom.run('state.quota');badge.querySelector('.account-status-name').click();assert.equal(badge.getAttribute('aria-expanded'),'true');
  if(status==='rejected')assert.equal(detail.textContent,'다시 로그인 필요'+(reason?'\n'+reason:''));
  else {assert.equal(detail.querySelector('time').getAttribute('datetime'),new Date(until).toISOString());assert.match(detail.textContent,/까지/);}
  assert.equal(detail.querySelector('safe'),null);
  for(const [key,expanded] of [[' ','false'],['Enter','true']]){
   const event={target:badge,key};dom.dispatch('keydown',event);assert.equal(event.defaultPrevented,true);assert.equal(badge.getAttribute('aria-expanded'),expanded);
  }
  badge.click();assert.equal(badge.getAttribute('aria-expanded'),'false');assert.equal(dom.run('state.quota'),before,'reading a badge must not select the surrounding quota account');
 }
 root.remove();
 console.log('PASS quota-account short status badges: rejected with/without reason, credit/limit with/without time; click/Enter/Space and aria-expanded in wide/phone without account selection');
}
