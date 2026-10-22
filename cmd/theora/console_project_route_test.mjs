// Run the shipped controller and views with isolated API data and a small DOM.
// This fixture checks interactions, not browser layout.
import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
import vm from 'node:vm';
import {createRequire} from 'node:module';
globalThis.ELK=createRequire(import.meta.url)('./console/elk.bundled.js');
const read=name=>readFile(new URL(name,import.meta.url),'utf8');
const dataURL=text=>'data:text/javascript;base64,'+Buffer.from(text).toString('base64');
const graph=dataURL(await read('console/graph.js'));
const table=dataURL(await read('console/table.js')),T=await import(table);
const views=dataURL((await read('console/views.js')).replace("'./graph.js'",JSON.stringify(graph)).replace("'./table.js'",JSON.stringify(table)));
const E=await import(dataURL(await read('console/execution.js')));
// Commands consume their replies; the row that draws a request decides when it stops waiting.
{
 const original=globalThis.fetch, calls=[], applied=[], replies=[];
 const control={contract:1,available:true,generation:1};
 const row=generation=>({generation});
 const task=(id,generation=1)=>({project:'A',goal:'g',id,execution_control:{...control,generation}});
 const ui=E.create({get:()=>assert.fail('command re-read its target'),refresh:()=>assert.fail('command refreshed the whole screen'),paint(){},apply:view=>applied.push(view)});
 globalThis.fetch=async(path,options)=>{calls.push(JSON.parse(options.body));return new Promise(resolve=>replies.push(resolve));};
 try {
  const first=ui.command(task('a'),'stop');
  assert.equal(ui.decorate(task('b')).execution_busy,false,'one command blocks another Task');
  const second=ui.command(task('b'),'start');
  await new Promise(resolve=>setImmediate(resolve));
  assert.equal(calls.length,1,'project commands race with the same generation');
  const reply=(n,generation,state='stopping',ok=true)=>replies[n]({ok,status:ok?200:409,json:async()=>({project:'A',generation,accepted:ok,control:{...control,generation},...(!ok?{error:'generation changed'}:{})})});
  reply(0,2);await first;
  assert.equal(applied.length,0,'reply must acknowledge only; rows belong to SSE');
  assert.equal(ui.decorate(task('a')).execution_busy,true,'a row older than the reply still waits');
  const older={project:'A',goal:'g',id:'a',execution:row(1)}, same={project:'A',goal:'g',id:'a',execution:row(2)}, newer={project:'A',goal:'g',id:'a',execution:row(3)};
  assert.equal(ui.decorate(same).execution_busy,false,'the row that reached the reply is done');
  assert.equal(ui.decorate(newer).execution_busy,false);
  assert.equal(ui.decorate(older).execution_busy,true,'a later stale row reused another row judgement');
  assert.equal(ui.decorate(same).execution_busy,false);
  assert.equal(ui.decorate(task('a')).execution_busy,true,'the control generation is the row generation when the row has none');
  await new Promise(resolve=>setImmediate(resolve));
  assert.equal(calls.length,2);assert.equal(calls[1].expected_generation,2,'queued click used an obsolete generation');
  reply(1,3,'waiting');await second;
  assert.equal(applied.length,0);assert.equal(ui.decorate(task('b')).execution_error,'');
  const third=ui.command(task('a',2),'start');
  await new Promise(resolve=>setImmediate(resolve));reply(2,4,'waiting',false);await third;
  assert.equal(applied.length,0,'conflict reply changed rows');
  assert.equal(ui.decorate(task('a')).execution_error,'generation changed');
  assert.equal(ui.decorate(task('a',2)).execution_busy,false,'an error reply releases the request immediately');
  const late=ui.command(task('a',4),'stop');
  await new Promise(resolve=>setImmediate(resolve));ui.accept('A',{...control,generation:6});reply(3,5);await late;
  assert.equal(applied.length,0,'late command overwrote a newer server observation');
  assert.equal(ui.decorate(task('a',4)).execution_busy,true,'late reply kept the older row waiting');
  const stopping=ui.command(task('a',6),'stop');
  await new Promise(resolve=>setImmediate(resolve));
  ui.observe({project:'A',execution:{...control,generation:7},tasks:[{...task('a',6),status:'paused',execution:{state:'paused',stopping:false}}]});reply(4,7);await stopping;
  assert.equal(applied.length,0,'delayed stop reply overwrote streamed completion');
  const partial=ui.command(task('a',7),'stop');
  await new Promise(resolve=>setImmediate(resolve));
  ui.observe({project:'A',execution:{...control,generation:8},tasks:[{...task('b'),status:'paused',execution:{state:'paused',stopping:false}}]});reply(5,8);await partial;
  assert.equal(applied.length,0,'reply must not apply Task rows');
  assert.equal(ui.decorate(task('a',7)).execution_error,'','accepted command was reported as an error');
  const next=ui.command(task('b',7),'start');
  await new Promise(resolve=>setImmediate(resolve));
  assert.equal(calls.length,7,'an enabled target with an older cached control dropped its click');
  assert.equal(calls[6].expected_generation,8);reply(6,9,'waiting');await next;
 } finally {globalThis.fetch=original;}
 console.log('PASS execution commands: independent targets, ordered generations, per-row waiting until the reply generation, immediate error release, conflicts and stale replies without follow-up reads or stop polling');
}
// A confirmed list reserves all its fixed keys before the first send and reports each outcome apart.
{
 const original=globalThis.fetch, calls=[], replies=[];
 const control=generation=>({contract:1,available:true,generation});
 const seq={a:1,b:2,c:3,d:4};
 const row=(id,generation=1,extra={})=>({project:'B',goal:'g',id,seq:seq[id],execution_control:{...control(1),generation},execution:{generation},...extra});
 const rows=new Map(['a','b','c','d'].map(id=>[id,row(id)]));
 const latest=ref=>rows.get(ref.id)||null;
 const ui=E.create({paint(){}});
 const reply=(n,body,ok=true)=>replies[n]({ok,status:ok?200:409,json:async()=>body});
 const sends=project=>calls.filter(call=>call.body.project===project);
 globalThis.fetch=async(path,options)=>{calls.push({path,body:JSON.parse(options.body)});return new Promise(resolve=>replies.push(resolve));};
 try {
  // A target that cannot be controlled is unsent, and it stops the list before any request.
  const blocked=await ui.commandGroup([{project:'B',goal:'g',id:'x',seq:9},{project:'B',goal:'g',id:'a',seq:1}],'start',()=>null);
  assert.deepEqual([blocked.total,blocked.sent,blocked.unsent,blocked.failed.reason,blocked.failed.accepted],[2,0,2,'대상을 찾을 수 없습니다.',null],'a blocked target was sent or reported as accepted');
  assert.equal(calls.length,0,'a blocked group sent a request');
  assert.equal((await ui.command({...rows.get('a'),execution_control:{contract:1,available:false,generation:1}},'start')).sent,false,'an unavailable control sent a request');
  const group=ui.commandGroup(['c','a','b'].map(id=>({project:'B',goal:'g',id,seq:seq[id]})),'start',latest);
  await new Promise(resolve=>setImmediate(resolve));
  assert.equal(sends('B').length,1,'the group sent more than one request before the first reply');
  assert.equal(sends('B')[0].body.target,'g/a','the group did not send targets in stable order');
  assert.equal(sends('B')[0].body.expected_generation,1,'the first target sent a missing or stale generation instead of its row control');
  // Every fixed key is reserved, so neither an individual click nor another group sends it.
  const single=ui.command(rows.get('b'),'stop');
  await new Promise(resolve=>setImmediate(resolve));
  assert.deepEqual([ui.decorate(rows.get('b')).execution_busy,ui.decorate(rows.get('b')).execution_pending],[true,'start'],'the reserved row did not keep the group request visible');
  const twice=await ui.commandGroup([{project:'B',goal:'g',id:'b',seq:2}],'start',latest);
  assert.deepEqual([twice.sent,twice.unsent,twice.failed.reason],[0,1,'이미 진행 중인 일괄 요청이 있습니다.'],'a second group sent a reserved target');
  assert.equal(sends('B').length,1,'a reserved target was sent twice');
  reply(0,{project:'B',generation:5,accepted:true,control:control(5)});
  await new Promise(resolve=>setImmediate(resolve));
  assert.equal(sends('B').length,2);assert.equal(sends('B')[1].body.target,'g/b');
  assert.equal(sends('B')[1].body.expected_generation,5,'the next target reused an obsolete generation');
  reply(1,{project:'B',generation:6,accepted:false,error:'generation changed'},false);
  const outcome=await group;
  assert.deepEqual([outcome.total,outcome.sent,outcome.accepted,outcome.refused,outcome.unsent],[3,2,1,1,1],'the group counted a refusal as acceptance');
  // The accepted target still waits for its row generation; a reply never changes the row itself.
  assert.equal(ui.decorate(rows.get('a')).execution_busy,true,'an accepted group target stopped waiting at the reply');
  assert.equal(ui.decorate(row('a',5)).execution_busy,false,'the row that reached the group reply kept waiting');
  assert.deepEqual(outcome.failed,{project:'B',target:'g/b',reason:'generation changed',accepted:false},'the first failure lost its project or target');
  assert.equal(sends('B').length,2,'a refused target did not stop the remaining targets');
  assert.deepEqual([(await single).sent,(await single).accepted],[false,null],'a reserved target took an individual click');
  assert.equal(sends('B').length,2,'the reservation itself sent a request');
  // The unreached target was only reserved, so it becomes clickable again.
  const released=ui.command(rows.get('c'),'start');
  await new Promise(resolve=>setImmediate(resolve));
  assert.equal(sends('B').length,3,'the unsent target kept its group reservation');
  assert.equal(sends('B')[2].body.expected_generation,6,'the released target reused an obsolete generation');
  reply(2,{project:'B',generation:7,accepted:true,control:control(7)});await released;
  assert.equal(ui.decorate(rows.get('c')).execution_busy,true,'a normal reply released the row before its generation');
  rows.set('c',row('c',7));
  assert.equal(ui.decorate(rows.get('c')).execution_busy,false,'the row that reached the reply kept waiting');
  // An accepted request whose follow-up failed is accepted, and its row still waits.
  rows.set('a',row('a',5));
  const partial=ui.command(rows.get('a'),'stop');
  await new Promise(resolve=>setImmediate(resolve));
  reply(3,{project:'B',generation:8,accepted:true,error:'wake failed',control:control(8)});
  const partialResult=await partial;
  assert.deepEqual([partialResult.accepted,partialResult.error.message,ui.decorate(rows.get('a')).execution_error],[true,'wake failed','wake failed'],'an accepted request with an error was read as a refusal');
  assert.equal(ui.decorate(rows.get('a')).execution_busy,true,'an accepted request with an error dropped its wait');
  // A reply that cannot be read is unknown: not a refusal, not a success, and it releases the click.
  const lost=ui.command(rows.get('d'),'start');
  await new Promise(resolve=>setImmediate(resolve));
  replies[4]({ok:true,status:200,json:async()=>{throw new Error('broken body');}});
  const lostResult=await lost;
  assert.deepEqual([lostResult.sent,lostResult.accepted],[true,null],'an unreadable reply became a refusal or a success');
  assert.equal(ui.decorate(rows.get('d')).execution_busy,false,'an unreadable reply kept the row waiting');
  assert.equal(ui.decorate(rows.get('d')).execution_error,'broken body');
  // Sources keep their own latest generation and never share a queue.
  const foreign={project:'A',goal:'g',id:'a',seq:1,execution_control:control(2),execution:{generation:2}};
  const other=ui.command(foreign,'stop');
  await new Promise(resolve=>setImmediate(resolve));
  assert.equal(sends('A').length,1,'the other source waited on this source queue');
  assert.equal(sends('A')[0].body.expected_generation,2,'the other source used this source generation');
  reply(5,{project:'A',generation:3,accepted:true,control:control(3)});await other;
  assert.equal(ui.decorate(rows.get('a')).execution_busy,true,'another source reply released this source row');
  // A reply without an acceptance marker is unconfirmed: it stops the list and is never counted as either.
  const silent=ui.commandGroup([{project:'B',goal:'g',id:'d',seq:4},{project:'B',goal:'g',id:'b',seq:2}],'start',latest);
  await new Promise(resolve=>setImmediate(resolve));
  const beforeSilent=sends('B').length;
  reply(6,{project:'B',generation:9,control:control(9)});
  const silentOutcome=await silent;
  assert.deepEqual([silentOutcome.sent,silentOutcome.accepted,silentOutcome.refused,silentOutcome.unconfirmed,silentOutcome.unsent],[1,0,0,1,1],'an unmarked reply was counted as acceptance or refusal');
  assert.equal(silentOutcome.failed.target,'g/b','an unconfirmed reply lost the target it stopped at');
  assert.equal(sends('B').length,beforeSilent,'an unconfirmed reply did not stop the remaining targets');
  // A newer row control is what the next group send expects, not a remembered older value.
  rows.set('a',row('a',12,{execution_control:control(11)}));
  const fresh=ui.commandGroup([{project:'B',goal:'g',id:'a',seq:1}],'start',latest);
  await new Promise(resolve=>setImmediate(resolve));
  assert.equal(sends('B').at(-1).body.expected_generation,11,'a group send ignored the row control generation');
  reply(7,{project:'B',generation:12,accepted:true,control:control(12)});await fresh;
  // A source-less error body is a plain server refusal of the request: its message is kept.
  const plain=ui.command({...rows.get('d'),execution_control:control(9)},'start');
  await new Promise(resolve=>setImmediate(resolve));
  replies[8]({ok:false,status:400,json:async()=>({error:'expected one JSON object'})});
  const plainResult=await plain;
  assert.deepEqual([plainResult.accepted,plainResult.error.message],[null,'expected one JSON object'],'a source-less error became a source mismatch or lost its cause');
 } finally {globalThis.fetch=original;}
 console.log('PASS group requests: pre-send block, all fixed keys reserved before the first send, individual click and second group refused, row-control generation sent, stable order, per-source latest generation, refusal/unconfirmed mid-way stop with unsent release, accepted-with-error kept, unreadable and source-less replies kept unconfirmed');
}
const shipped=await import(views), graphWork=new Set();
const V={...shipped,boardGraph:(...args)=>{
 const promise=shipped.boardGraph(...args);graphWork.add(promise);
 promise.then(()=>graphWork.delete(promise),()=>graphWork.delete(promise));return promise;
}};
const {goalLink}=await import(dataURL((await read('console/design.js')).replace("'/static/views.js'",JSON.stringify(views))+'\nexport {goalLink};'));
const code=(await read('console/console.js')).replace(/^import .*;\r?\n/gm,'');
const themeCode=(await read('console/theme.js')).replace(/^import .*;\r?\n/gm,'').replace(/export /g,'');
const html=await read('console/index.html');
const attrName=name=>name.replace(/-([a-z])/g,(_,c)=>c.toUpperCase());
// A browser drops the focus of a node it takes out of the document; this holds that document
// before the const below exists.
let focusedDocument=null;
class Element {
 constructor(tag='div'){this.tag=tag;this.style={setProperty(k,v){this[k]=v;},getPropertyValue(k){return this[k]||'';},removeProperty(k){delete this[k];}};this.attrs={};this.dataset={};this.children=[];this.hidden=false;this.value='';this.selectionStart=0;this.selectionEnd=0;this.scrollTop=0;this.scrollHeight=0;this.clientHeight=100;this.clientWidth=1168;this._text='';this._html='';this.handlers={};}
 get id(){return this.attrs.id||'';} set id(x){this.attrs.id=x;}
 get tagName(){return this.tag.toUpperCase();}
 get className(){return this.attrs.class||'';} set className(x){this.attrs.class=x;}
 get classList(){return {contains:c=>this.className.split(' ').includes(c),add:c=>this.classList.toggle(c,true),remove:c=>this.classList.toggle(c,false),toggle:(c,on)=>{const set=new Set(this.className.split(' ').filter(Boolean));on??=!set.has(c);on?set.add(c):set.delete(c);this.className=[...set].join(' ');return on;}};}
 setAttribute(k,v){this.attrs[k]=String(v);if(k.startsWith('data-'))this.dataset[attrName(k.slice(5))]=String(v);if(k==='hidden')this.hidden=true;if(k==='value')this.value=v;}
 getAttribute(k){return k.startsWith('data-')?this.dataset[attrName(k.slice(5))]??null:this.attrs[k]??null;} hasAttribute(k){return this.getAttribute(k)!==null;}
 removeAttribute(k){delete this.attrs[k];if(k.startsWith('data-'))delete this.dataset[attrName(k.slice(5))];}
 cloneNode(deep=false){const n=new Element(this.tag);for(const [k,v] of Object.entries(this.attrs))n.setAttribute(k,v);n._text=this._text;if(deep)n.append(...this.children.map(c=>c.cloneNode(true)));return n;}
 append(...nodes){for(const n of nodes){n.remove();n.parent=this;this.children.push(n);}}
 insertBefore(n,next){if(!next){this.append(n);return n;}n.remove();this.children.splice(this.children.indexOf(next),0,n);n.parent=this;return n;}
 before(n){n.remove();const p=this.parent;p.children.splice(p.children.indexOf(this),0,n);n.parent=p;}
 remove(){if(focusedDocument?.activeElement&&this.contains(focusedDocument.activeElement)){focusedDocument.activeElement=focusedDocument.body;focusedDocument.drops=(focusedDocument.drops||0)+1;}if(this.parent)this.parent.children=this.parent.children.filter(n=>n!==this);this.parent=null;}
 replaceChildren(...nodes){for(const n of this.children)n.parent=null;this.children=[];this._html='';this._text='';this.append(...nodes);}
 set innerHTML(text){this.replaceChildren();this._html=text;parse(text,this);}
 get innerHTML(){return this._html||this._text.replaceAll('&','&amp;').replaceAll('<','&lt;').replaceAll('>','&gt;')+this.children.map(n=>'<'+n.tag+Object.entries(n.attrs).map(([k,v])=>' '+k+'="'+v.replaceAll('&','&amp;').replaceAll('"','&quot;')+'"').join('')+'>'+n.innerHTML+'</'+n.tag+'>').join('');}
 set textContent(text){this.replaceChildren();this._text=String(text);}
 get textContent(){return this._text+this.children.map(n=>n.textContent).join('');}
 get href(){return new URL(this.attrs.href||'',location.href).href;} set href(x){this.attrs.href=x;}
 getBoundingClientRect(){return this.bounds||{bottom:60};}
 get firstChild(){return this.children[0];}
  get parentElement(){return this.parent;}
  get ownerDocument(){return document;}
  get isConnected(){return this===body||!!this.parent?.isConnected;}
  get nextElementSibling(){return this.parent?.children[this.parent.children.indexOf(this)+1];}
 contains(el){return el===this||this.children.some(n=>n.contains(el));}
 dispatchEvent(event){for(const fn of this.handlers[event.type]||[])fn(event);return !event.defaultPrevented;}
 showModal(){this.open=true;this.setAttribute('open','');for(const fn of this.handlers.toggle||[])fn({newState:'open'});}
 close(value=''){this.open=false;this.returnValue=value;this.removeAttribute('open');for(const fn of this.handlers.close||[])fn();}
 matches(selector){if(selector===':popover-open')return !!this.popoverOpen;return selector.split(',').some(s=>match(this,s.trim()));}
 showPopover(){this.popoverOpen=true;for(const fn of this.handlers.toggle||[])fn({newState:'open'});}
 hidePopover(){this.popoverOpen=false;for(const fn of this.handlers.toggle||[])fn({newState:'closed'});}
 togglePopover(){if(this.popoverOpen)this.hidePopover();else this.showPopover();}
 closest(selector){return this.matches(selector)?this:this.parent?.closest(selector)||null;}
 querySelectorAll(selector){if(selector.startsWith(':scope>'))return this.children.filter(n=>n.matches(selector.slice(7)));const all=[];const walk=n=>{for(const c of n.children){if(c.matches(selector))all.push(c);walk(c);}};walk(this);return all;}
 querySelector(selector){return this.querySelectorAll(selector)[0]||null;}
 addEventListener(type,fn){(this.handlers[type]??=[]).push(fn);}
 focus(options){document.activeElement=this;this.focusOptions=options;} scrollIntoView(options){this.scrollOptions=options;}
 click(){const event={target:this,button:0,preventDefault(){}};this.onclick?.(event);for(let n=this;n;n=n.parent)for(const fn of n.handlers.click||[])fn(event);dispatch('click',event);}
 get innerText(){return this.textContent;}
}
function match(node,s){
 const parts=s.match(/(?:\[[^\]]*\]|[^\s\[])+/g)||[];if(parts.length>1){const last=parts.pop();return match(node,last)&&!!node.parent?.closest(parts.join(' '));}
 const tag=s.match(/^[a-z][a-z0-9-]*/);if(tag&&node.tag!==tag[0])return false;
 for(const [,id] of s.matchAll(/#([\w-]+)/g))if(node.id!==id)return false;
 for(const [,cls] of s.matchAll(/\.([\w-]+)/g))if(!node.classList.contains(cls))return false;
 for(const [,key,value] of s.matchAll(/\[([\w-]+)(?:="([^"]*)")?\]/g))if(!node.hasAttribute(key)||(value!==undefined&&node.getAttribute(key)!==value))return false;
 return true;
}
const decode=text=>text.replace(/&(amp|lt|gt|quot|#39);/g,(_,key)=>({amp:'&',lt:'<',gt:'>',quot:'"','#39':"'"}[key]));
function parse(text,root){
 const stack=[root];for(const token of text.matchAll(/<\/?([\w-]+)([^>]*)>|([^<]+)/g)){
  if(token[3]){stack.at(-1)._text+=decode(token[3]);continue;}
  if(token[0].startsWith('</')){if(stack.length>1)stack.pop();continue;}
  const n=new Element(token[1]);for(const a of token[2].matchAll(/([\w-]+)(?:="([^"]*)")?/g))n.setAttribute(a[1],decode(a[2]??''));
  stack.at(-1).append(n);if(!['input','img','meta','link','br','hr','col'].includes(n.tag)&&!token[0].endsWith('/>'))stack.push(n);
 }
}
const head=new Element('head'),body=new Element('body');body.innerHTML=html.slice(html.indexOf('<body>')+6,html.indexOf('</body>'));
const handlers={},windowHandlers={};
// Media queries and the visible viewport are inputs a test can change between boots.
const mediaDefaults=new Map(),queries=new Map(),viewport={width:390,height:844,offsetTop:0,scale:1},viewportHandlers={};
// A media query object keeps its identity so a test can flip it after boot and fire change.
function mediaQuery(pattern) {
 if(queries.has(pattern))return queries.get(pattern);
 const query={matches:mediaDefaults.get(pattern)??false,listeners:[],addEventListener(type,fn){if(type==='change')this.listeners.push(fn);}};
 queries.set(pattern,query);return query;
}
function mediaChange(pattern,matches) {
 const query=mediaQuery(pattern);query.matches=matches;for(const fn of query.listeners)fn();
}
const visualViewport={addEventListener:(type,fn)=>viewportHandlers[type]=fn,get width(){return viewport.width;},get height(){return viewport.height;},get offsetTop(){return viewport.offsetTop;},get scale(){return viewport.scale;}};
function viewportEvent(type) {viewportHandlers[type]?.();}
const document={body,documentElement:new Element('html'),activeElement:null,getElementById:id=>body.querySelector('#'+id),querySelector:s=>head.querySelector(s)||body.querySelector(s),querySelectorAll:s=>[...head.querySelectorAll(s),...body.querySelectorAll(s)],createElement:tag=>new Element(tag),createTextNode:text=>{const n=new Element('text');n.textContent=text;return n;},addEventListener:(type,fn)=>(handlers[type]??=[]).push(fn)};
document.defaultView={ResizeObserver:class{constructor(fn){this.fn=fn;}observe(node){node.resize=()=>this.fn();}unobserve(node){delete node.resize;}}};
focusedDocument=document;
const $=document.getElementById;
let location=new URL('http://fixture.invalid/tasks');
const entries=[location.href];let position=0;
const history={pushState(_a,_b,path){entries.splice(++position);entries.push(new URL(path,location).href);location=new URL(entries[position]);context.location=location;},replaceState(_a,_b,path){entries[position]=new URL(path,location).href;location=new URL(entries[position]);context.location=location;}};
const counts=(ready=0,blocked=0,pending=0,running=0)=>({ready,blocked,pending,running,done:1});
const projects=[{id:'A',name:'Alpha',path:'/isolated/A',current:true,counts:counts(1)},{id:'B',name:'Beta',path:'/isolated/B',current:false,counts:counts(0,1)}];
const row=p=>({depth:0,project:p.id,project_name:p.name,goal:'g',id:'t',seq:1,goal_seq:1,goal_title:p.name+' Goal',title:p.name+' Task',status:p.current?'ready':'blocked',blocked_reason:p.current?'':'budget_exhausted: fixture',questions:['fixture question'],attempt:0,spec:'spec',before:[],after:[],touches:[],deps:[],links:[],runs:[],related:[],merged_commit:'',updated_at:'2026-10-15T12:00:00Z'});
const rows=projects.map(row);
const goals=projects.map(p=>({project:p.id,project_name:p.name,id:'g',seq:1,title:p.name+' Goal',status:'open',stopped:false,done:0,total:1,summary:'summary',tasks:[{...row(p),project:undefined}]}));
const snapshot={project:{name:'Alpha',branch:'main',path:'/isolated/A'},engine:{state:'stopped',revision:'x',ui_revision:'x',ui_page:'page-a',ui_style:'style-a',restarts:0,last_exit:0},control:{mode:'stopped',scope:[],target:''},counts:counts(1),tasks:[{...rows[0],project:undefined}],graph_tasks:[],goals:[{...goals[0],project:undefined}],inbox:[]};
const apiOverrides=new Map();
let requests=[],writes=[],slow=null,partial=false,doneRows=null,executionControls={};
const designDraws=[];
function donePage(url) {
 const q=url.searchParams.get('q')?.toLowerCase()||'',project=url.searchParams.get('project'),view=url.searchParams.get('view')||'goals',sort=url.searchParams.get('sort')||'completed',dir=url.searchParams.get('dir')||(['goal','task'].includes(sort)?'asc':'desc');
 const stable=(a,b)=>a.project.localeCompare(b.project)||a.goal_seq-b.goal_seq||(a.seq||0)-(b.seq||0);
 const compare=(a,b,grouped=false)=>{
  let n=0;
  if(sort==='goal')n=grouped?a.goal_seq-b.goal_seq:view==='tasks'?a.goal_seq-b.goal_seq||a.project.localeCompare(b.project)||a.seq-b.seq:a.seq-b.seq;
  if(sort==='task')n=(grouped?a.goal_title:a.title).toLowerCase().localeCompare((grouped?b.goal_title:b.title).toLowerCase());
  if(sort==='attempt')n=(grouped?a.attempts:a.attempt)-(grouped?b.attempts:b.attempt);
  if(sort==='completed')n=Date.parse(grouped?a.completed_at:a.updated_at)-Date.parse(grouped?b.completed_at:b.updated_at);
  return (dir==='asc'?n:-n)||stable(a,b);
 };
 const searched=doneRows.filter(t=>(!project||t.project===project)&&[t.project_name,t.goal,t.goal_title,t.id,t.title,t.spec].join(' ').toLowerCase().includes(q));
 const goal_options=[];
 for(const t of searched){const value=V.goalKey(t);let option=goal_options.find(o=>o.value===value);if(!option){option={value,label:t.project_name+' · '+V.goalLabel({seq:t.goal_seq,id:t.goal,title:t.goal_title},true),count:0};goal_options.push(option);}option.count++;}
 const selected=url.searchParams.getAll('goal'),matched=searched.filter(t=>!selected.length||selected.includes(V.goalKey(t))).sort(compare);
 const groups=[];
 if(view==='goals')for(const t of matched){let g=groups.find(g=>g.project===t.project&&g.goal===t.goal);if(!g){g={project:t.project,project_name:t.project_name,goal:t.goal,goal_seq:t.goal_seq,goal_title:t.goal_title,closed:t.closed,count:0,attempts:0,completed_at:t.updated_at,rows:[]};groups.push(g);}g.rows.push(t);g.count++;g.attempts+=t.attempt;if(Date.parse(t.updated_at)>Date.parse(g.completed_at))g.completed_at=t.updated_at;}
 groups.sort((a,b)=>compare(a,b,true));
 const page=Number(url.searchParams.get('page')||1),items=view==='goals'?groups:matched;
 return {projects,counts:counts(),view,rows:view==='tasks'?items.slice((page-1)*50,page*50):[],groups:view==='goals'?items.slice((page-1)*50,page*50):[],total:items.length,page,goal_options};
}
const response=data=>({ok:true,status:200,json:async()=>structuredClone(data),text:async()=>typeof data==='string'?data:JSON.stringify(data)});
async function fetch(path,options={}){
 const url=new URL(path,location);requests.push(url.pathname+url.search);
 if(apiOverrides.has(url.pathname))return response(await apiOverrides.get(url.pathname));
 if(options.method==='POST'){writes.push({url,options});return response({});}
 if(url.pathname==='/api/snapshot')return response(snapshot);
 if(url.pathname==='/api/quotas')return response([{key:'codex',provider:'codex',connected:false,rank:1,name:'fixture',windows:[]}]);
 if(url.pathname==='/api/projects')return response({projects,execution:executionControls,partial,registry_error:partial?'fixture registry offline':''});
 if(url.pathname==='/api/project-board'){
  const project=url.searchParams.get('project'),q=url.searchParams.get('q')?.toLowerCase()||'';
  const matched=rows.filter(t=>(!project||t.project===project)&&`${t.project_name} ${t.goal} ${t.goal_title} ${t.id} ${t.title} ${t.spec}`.toLowerCase().includes(q));
  const tasks=matched.filter(t=>t.status!=='done');
  const data={projects,execution:executionControls,counts:counts(tasks.filter(t=>t.status==='ready'&&!t.execution?.active).length,tasks.filter(t=>t.status==='blocked').length,tasks.filter(t=>t.status==='pending'&&!t.execution?.active).length,tasks.filter(t=>t.execution?.active||t.status==='running').length),tasks,goals:goals.filter(g=>(!project||g.project===project)&&(!q||matched.some(t=>V.goalKey(t)===V.goalKey(g)))),graph_sources:projects.filter(p=>!project||p.id===project).map(p=>({project:p.id,tasks:tasks.filter(t=>t.project===p.id),graph_tasks:matched.filter(t=>t.project===p.id&&t.status==='done')})),goal_tasks:matched,partial,registry_error:partial?'fixture registry offline':''};
  const captured=structuredClone(data);
  if(slow&&project===slow.project){const slot=slow;slow=null;await new Promise(resolve=>slot.release=resolve);}
  return response(captured);
 }
 if(url.pathname==='/api/project-done'&&doneRows){const data=donePage(url);if(slow?.sort===url.searchParams.get('sort')){const slot=slow;slow=null;await new Promise(resolve=>slot.release=resolve);}return response(data);}
 if(url.pathname==='/api/project-done')return response({projects,partial,registry_error:partial?'fixture registry offline':'',counts:counts(1,1),view:'tasks',groups:[],rows:rows.map(t=>({...t,status:'done'})),total:120,page:Number(url.searchParams.get('page')||1)});
 if(url.pathname.startsWith('/api/task/'))return response((doneRows||rows).find(t=>t.project===url.searchParams.get('project')&&url.pathname.endsWith('/'+t.goal+'/'+t.id)));
 if(url.pathname.startsWith('/api/goal/'))return response(goals.find(g=>g.project===url.searchParams.get('project')));
 if(url.pathname.startsWith('/api/log/'))return response([]);
 if(url.pathname.startsWith('/log/'))return response('raw '+url.searchParams.get('project'));
 throw new Error('unexpected request '+url);
}
const storage=new Map();
let context, eventStream;
const timers=new Map();let timerID=0;
function baseFor(id){const p=projects.find(p=>p.id===id);return {project:id,snapshot:{...(p.current?snapshot:{}),...(p.current?{project:{...snapshot.project,id}}:{}),tasks:rows.filter(t=>t.project===id),goal_tasks:rows.filter(t=>t.project===id),graph_tasks:[],goals:goals.filter(g=>g.project===id),execution:executionControls[id],counts:{...counts(rows.filter(t=>t.project===id&&t.status==='ready'&&!t.execution?.active).length,rows.filter(t=>t.project===id&&t.status==='blocked').length,rows.filter(t=>t.project===id&&t.status==='pending'&&!t.execution?.active).length,rows.filter(t=>t.project===id&&(t.execution?.active||t.status==='running')).length),done:id==='A'?1:0}}};}
async function push(){
 for(const p of projects)if(run('sourceViews.has('+JSON.stringify(p.id)+')')){
  const next=baseFor(p.id).snapshot,old=JSON.parse(run('JSON.stringify(sourceViews.get('+JSON.stringify(p.id)+'))')),delta={project:p.id},removed={};
  const key=t=>(t.goal||'')+'/'+t.id;
  for(const [name,value] of Object.entries(next)){
   if(name==='project')continue;
   if(['tasks','goal_tasks','goals','graph_tasks'].includes(name)){
    const changes=value.filter(t=>JSON.stringify(t)!==JSON.stringify((old[name]||[]).find(n=>key(n)===key(t))));
    const gone=(old[name]||[]).filter(t=>!value.some(n=>key(n)===key(t)));
    if(changes.length)delta[name]=changes;if(gone.length)removed[name]=gone;
   }else if(JSON.stringify(value)!==JSON.stringify(old[name]))delta[name]=value;
  }
  if(Object.keys(removed).length)delta.removed=removed;
  if(Object.keys(delta).length>1)await run('screenRows('+JSON.stringify(delta)+')');
  if(run('screen')==='done')await run('readPanels({project:'+JSON.stringify(p.id)+',tables:["tasks"]})');
 }await flush();
}

const interval=(fn,ms)=>{const id=++timerID;timers.set(id,{fn,ms});return id;};
async function tick(){await push();if(run('screen')==='done')await run('readPanels({project:currentProject(),tables:["tasks"]})');await flush();}
function boot(path,initialHTML=html,hidden=false) {
 timers.clear();document.hidden=hidden;
 head.innerHTML=initialHTML.slice(initialHTML.indexOf('<head>')+6,initialHTML.indexOf('</head>'));
 body.innerHTML=initialHTML.slice(initialHTML.indexOf('<body>')+6,initialHTML.indexOf('</body>'));
 for(const key of Object.keys(handlers))delete handlers[key];for(const key of Object.keys(windowHandlers))delete windowHandlers[key];
 // Each boot reads the media defaults afresh, so a test can set the phone width before it runs.
 queries.clear();
 location=new URL(path);entries.splice(0,entries.length,location.href);position=0;
 context=vm.createContext({AbortController,queueMicrotask,Event:class{constructor(type,init={}){this.type=type;this.cancelable=!!init.cancelable;this.defaultPrevented=false;}preventDefault(){if(this.cancelable)this.defaultPrevented=true;}},MutationObserver:class{observe(){}},ResizeObserver:class{constructor(fn){this.fn=fn;}observe(node){node.resize=()=>this.fn();node.resize();}unobserve(node){delete node.resize;}},setTimeout:(fn,ms)=>setTimeout(fn,ms).unref(),V,T,E,D:{create:()=>({draw:async root=>{requests.push('/api/design');designDraws.push([...root.children]);if(!root.firstChild)root.innerHTML=goalLink('g');}})},document,location,history,URL,URLSearchParams,fetch,console,navigator:{clipboard:{writeText:async text=>{context.copied=text;}}},localStorage:{getItem:k=>storage.get(k),setItem:(k,v)=>storage.set(k,v)},window:{addEventListener:(type,fn)=>windowHandlers[type]=fn,matchMedia:mediaQuery,visualViewport},EventSource:class{constructor(path){this.path=path;this.handlers={};if(path==="/events")eventStream=this;queueMicrotask(()=>queueMicrotask(()=>{if(!this.closed)this.handlers.base?.({data:JSON.stringify({sources:path==='/events'?[baseFor('A')]:new URL(path,location).searchParams.get('project').split(',').map(baseFor)})});}));}addEventListener(type,fn){this.handlers[type]=fn;}close(){this.closed=true;}},clearTimeout,setInterval:interval,clearInterval:id=>timers.delete(id),prompt:()=> 'reason'});
 document.documentElement=new Element('html');
 context.Th=vm.runInContext('(function(){'+themeCode+';return {apply,customThemes,themeRules,settingsTheme,bind};})()',context);
 vm.runInContext(code,context);
}
boot(location.href);
const run=text=>vm.runInContext(text,context);
const flush=async(waitGraph=true)=>{for(let i=0;i<8;i++){await new Promise(resolve=>setImmediate(resolve));if(waitGraph)await Promise.allSettled([...graphWork]);}};
function dispatch(type,event){event.preventDefault??=()=>{};for(const fn of handlers[type]||[])fn(event);}
async function move(path){await push();await run('navigate('+JSON.stringify(path)+')');await flush();}
async function back(delta){position+=delta;location=new URL(entries[position]);context.location=location;await windowHandlers.popstate();}
const boardRows=()=>document.querySelectorAll('#board tr[data-task]').map(row=>row.dataset.task);
function filterBar(){
 assert.equal($('goal-filter'),null);
 const filters=$('filters'),wrap=$('content-wrap');
 assert.equal(filters.hidden,false);assert.equal(filters,document.querySelector('header'));assert.equal(filters.parent,$('workspace'));
 assert.equal(wrap.children[0],$('content'));assert.equal(document.querySelector('header').contains(filters),true);
 assert.deepEqual(filters.children.map(n=>n.id),['toolbar-left','toolbar-right']);
 assert.deepEqual($('toolbar-left').children.map(n=>n.id),['title','page-create','project-filter','page-tools','search','search-toggle']);
}
function check(project,ready,blocked){
 assert.equal($('project-filter').value,project);assert.equal($('done-count').textContent,project==='B'?'0':'1');
 assert.equal(document.querySelector('[data-count="pending"] strong').textContent,String(ready));assert.equal(document.querySelector('[data-count="blocked"] strong').textContent,String(blocked));
 assert.deepEqual(document.querySelectorAll('#project-list a.active').map(a=>new URL(a.href).searchParams.get('project')),project?[project]:[]);
 assert.equal($('title').textContent,'Task 보드');
 const taskRows=document.querySelectorAll('#board tr[data-task]');assert.equal(taskRows.length,ready+blocked);
}
if(process.argv[2]!=='rows') {
await flush();check('',1,1);
// A view-less entry must keep its original view even after the saved preference changes.
assert.equal(location.pathname,'/tasks');assert.ok($('board'));
document.querySelector('[data-board-view="goals"]').click();await flush();assert.ok($('goal-board'));
await back(-1);assert.ok($('board'));assert.equal($('goal-board'),null);check('',1,1);
assert.equal(document.querySelector('[data-board-view="status"]').getAttribute('aria-pressed'),'true');
assert.equal(location.searchParams.get('view'),'status');
await back(1);assert.ok($('goal-board'));assert.equal($('board'),null);assert.equal(location.searchParams.get('view'),'goals');
await back(-1);
const memoryURL=location.href,memoryStorage=JSON.stringify([...storage]);
document.querySelector('#board [data-sort="id"]').click();document.querySelector('#board [data-column-filter]').click();
document.querySelector('.column-menu [data-column-value="A/g"]').click();
assert.equal(boardRows().length,1);assert.equal(location.href,memoryURL);assert.equal(JSON.stringify([...storage]),memoryStorage);
boot(location.href);await flush();assert.ok($('board'));assert.equal($('goal-board'),null);check('',1,1);
assert.equal(document.querySelector('#board th[data-col="id"]').getAttribute('aria-sort'),'ascending');assert.equal(document.querySelector('#board [data-column-filter]').getAttribute('aria-pressed'),'false');
console.log('PASS initial view-less entry → Goal view → back/forward and fresh controller restore actual status/Goal boards');
// Use the real filter change handler, then the delegated sidebar link handler.
$('project-filter').value='A';$('project-filter').onchange();await flush();check('A',1,0);
document.querySelectorAll('#project-list a')[1].click();await flush();check('B',0,1);
await move('/tasks');check('',1,1);
await back(-1);check('B',0,1);await back(1);check('',1,1);
// Old Goal queries do not constrain any board view or enter generated URLs.
storage.delete('boardView');boot('http://fixture.invalid/tasks?goal=B/g');await flush();check('',1,1);filterBar();
assert.deepEqual(boardRows(),['B/g/t','A/g/t']);
document.querySelector('#board tr[data-task]').click();await flush();assert.equal(location.searchParams.has('goal'),false);
$('close-detail').onclick();await flush();assert.equal(location.searchParams.has('goal'),false);
for(const view of ['status','goals']) {
 await move('/tasks?view='+view);
 const table=view==='status'?'#board':'#goal-board', [first,other]=document.querySelectorAll(table+' tr[data-task]');
 first.click();await flush();assert.equal(run('state.selected'),first.dataset.task);assert.equal($('detail').hidden,false);
 first.click();await flush();assert.equal(run('state.selected'),'');assert.equal($('detail').hidden,true);
 assert.equal(first.classList.contains('selected'),false);assert.equal(location.pathname,'/tasks');
 dispatch('keydown',{target:first,key:'Enter'});await flush();assert.equal(run('state.selected'),first.dataset.task);assert.equal($('detail').hidden,false);
 dispatch('keydown',{target:first,key:'Enter'});await flush();assert.equal(run('state.selected'),'');assert.equal($('detail').hidden,true);
 assert.equal(first.classList.contains('selected'),false);assert.equal(location.pathname,'/tasks');
 first.click();await flush();other.click();await flush();assert.equal(run('state.selected'),other.dataset.task);assert.equal($('detail').hidden,false);
 assert.equal(first.classList.contains('selected'),false);assert.equal(other.classList.contains('selected'),true);
}
console.log('PASS status/Goal board row re-click and repeated Enter close detail, clear selected rows and return to the list; another row switches the open detail');
for(const view of ['goals','graph']) {
 await move('/tasks?goal=B/g&view='+view);await flush();filterBar();
 const selector=view==='goals'?'#goal-board tr[data-task]':'#board-graph .graph-node[data-task]';
 assert.deepEqual(new Set(document.querySelectorAll(selector).map(n=>n.dataset.task)),new Set(['A/g/t','B/g/t']));
}
await move('/tasks?goal=B/g&view=status&page=3');
$('project-filter').value='A';$('project-filter').onchange();await flush();check('A',1,0);
assert.equal(location.searchParams.has('goal'),false);assert.equal(location.searchParams.get('page'),'1');
await move('/done?goal=B/g&view=tasks');filterBar();
assert.deepEqual(new Set(document.querySelectorAll('#content tr[data-task]').map(n=>n.dataset.task)),new Set(['A/g/t','B/g/t']));
document.querySelector('#content tr[data-task]').click();await flush();assert.equal(location.searchParams.has('goal'),false);
await move('/projects');assert.equal($('filters').hidden,false);assert.equal($('page-create').parent,$('toolbar-left'));
await move('/tasks?view=status');check('',1,1);filterBar();
console.log('PASS tasks/done filter parent, sibling and child order; projects toolbar tools; old goal query ignored across all views and absent from generated list/detail URLs');
// The board head cycles default → first direction → the opposite → default, and its default order is the ID order.
{
 const saved=rows.map(t=>({seq:t.seq,title:t.title,status:t.status}));
 rows[0].seq=1;rows[0].title='Zeta Task';rows[0].status='ready';
 rows[1].seq=5;rows[1].title='Alpha Task';rows[1].status='ready';
 run("state.tableOrders.board={sort:'',dir:'',filters:{goal:new Map()}}");await move('/tasks?view=status');
 const sort=name=>document.querySelector('#board [data-sort="'+name+'"]');
 const mark=name=>document.querySelector('#board th[data-col="'+name+'"]').getAttribute('aria-sort');
 assert.deepEqual(boardRows(),['A/g/t','B/g/t'],'the default board order is the ID order');
 assert.equal(mark('id'),'ascending','the default state marks the ID column');assert.equal(mark('task'),'none');
 sort('task').click();
 assert.equal(mark('task'),'ascending');assert.equal(mark('id'),'none');assert.deepEqual(boardRows(),['B/g/t','A/g/t'],'the first title press sorts by title');
 sort('task').click();
 assert.equal(mark('task'),'descending');assert.deepEqual(boardRows(),['A/g/t','B/g/t']);
 sort('task').click();
 assert.equal(mark('task'),'none','the third press returns the title column to its default state');
 assert.equal(mark('id'),'ascending','the default state marks the ID column again');
 assert.deepEqual(boardRows(),['A/g/t','B/g/t'],'the third press shows the ID order');
 for(const [press,direction,expected] of [[1,'ascending',['A/g/t','B/g/t']],[2,'descending',['B/g/t','A/g/t']],[3,'ascending',['A/g/t','B/g/t']],[4,'ascending',['A/g/t','B/g/t']],[5,'descending',['B/g/t','A/g/t']]]) {
  sort('id').click();
  assert.equal(mark('id'),direction,'ID press '+press);assert.equal(mark('task'),'none','ID press '+press+' title mark');
  assert.deepEqual(boardRows(),expected,'ID press '+press+' row order');
 }
 rows.forEach((t,i)=>Object.assign(t,saved[i]));
 run("state.tableOrders.board={sort:'',dir:'',filters:{goal:new Map()}}");await move('/tasks?view=status');
}
console.log('PASS board head: three presses of the title column go ascending → descending → the default ID order with its mark, and five presses of the ID column alternate ascending/descending from the default state');
// New read projection, not the earlier operational snapshot, owns durable row status.
rows[0].status='blocked';goals[0].stopped=true;await move('/tasks?project=A');check('A',0,1);
assert.equal($('group-blocked').hidden,false);assert.equal($('group-pending').hidden,true);
await move('/tasks?project=A&view=goals');assert.ok(document.querySelector('#goal-board [data-action="goal-start"]'));
rows[0].status='ready';goals[0].stopped=false;await move('/tasks?view=status');check('',1,1);
console.log('PASS all → A → B → all: filter, sidebar, title, counts and actual state-board rows; back/forward');
// Search and board view are URL-owned; reload and direct entry consume them.
await move('/tasks?project=B&q=Beta&view=status&page=3');
boot(location.href);await flush();check('B',0,1);assert.equal($('search').value,'Beta');assert.equal(run('state.page'),3);
document.querySelector('[data-board-view="goals"]').click();await flush();assert.equal(location.searchParams.get('view'),'goals');assert.equal(run('state.project'),'B');assert.equal($('search').value,'Beta');assert.ok($('goal-board'));
boot(location.href);await flush();assert.equal(run('state.boardView'),'goals');assert.ok($('goal-board'));
await move('/tasks?project=B&view=status');
const beforeScope=requests.length;await move('/tasks?project=A');await move('/tasks?project=B');check('B',0,1);assert.equal(requests.length,beforeScope,'board scope change must use pushed data');
console.log('PASS URL refresh/direct entry restores query/view/page; slow A cannot overwrite B');
await move('/done?project=A&q=keep&view=tasks&page=2');
const foreign=document.querySelectorAll('tr[data-task]').find(n=>n.dataset.task==='B/g/t');foreign.click();await flush();
assert.equal(run('state.selected'),'B/g/t');assert.equal(new URL(location).searchParams.get('project'),'A');assert.equal(new URL(location).searchParams.get('source'),'B');
assert.equal($('task-compose')!==null,true);assert.ok(document.querySelector('#detail [data-action="retry"]'));
assert.match($('detail-heading').textContent,/Beta Task/);assert.match($('detail-heading').textContent,/Beta ·/);assert.doesNotMatch($('detail-heading').textContent,/읽기 전용/);assert.ok(requests.includes('/api/task/g/t?project=B'));assert.ok(requests.some(p=>p.startsWith('/api/log/g/t?project=B&after=')));
await run("detailTab('goal')");await flush();assert.ok(document.querySelector('#detail [data-action="goal-close"]'));assert.equal(document.querySelector('#detail [data-action="run-until"]'),null,'another project Goal offered the startup project run scope');
const goalTask=document.querySelector('#detail-goal button[data-task]');assert.equal(goalTask.dataset.task,'B/g/t');
goalTask.click();await flush();assert.equal(run('state.selected'),'B/g/t');assert.equal($('detail').hidden,false);
foreign.click();await flush();assert.equal(run('state.selected'),'');assert.equal($('detail').hidden,true);assert.equal(foreign.classList.contains('selected'),false);
assert.equal(location.pathname,'/done');assert.equal(location.searchParams.get('page'),'2');assert.equal(location.searchParams.get('q'),'keep');assert.equal(location.searchParams.get('project'),'A');
foreign.click();await flush();assert.equal(run('state.selected'),'B/g/t');assert.equal($('detail').hidden,false);
console.log('PASS done-row re-click closes to the same page/search/project; the same Task button inside the Goal tab only opens');
// History and a fresh controller both retain the separate list and detail sources.
await back(-1);assert.equal($('detail').hidden,true);await back(1);assert.equal(run('state.selected'),'B/g/t');assert.equal(location.searchParams.get('page'),'2');
// Reload the detail URL, then close back to the independent done-list context.
boot(location.href);await flush();assert.equal(run('state.selected'),'B/g/t');assert.equal(run('state.doneView'),'tasks');assert.equal(run('state.project'),'A');assert.equal($('search').value,'keep');
$('close-detail').onclick();assert.equal(location.pathname,'/done');assert.equal(location.searchParams.get('page'),'2');assert.equal(location.searchParams.get('q'),'keep');assert.equal(location.searchParams.get('project'),'A');
await run('view(++state.serial)');assert.equal($('detail').hidden,true);
console.log('PASS done list scope/query/view/page is independent of foreign detail source; direct detail reload/close; foreign Task/Goal actions offered');
// Default old links still read the startup source, not the external list scope.
await move('/task/g/t?project=B');assert.equal(run('state.selected'),'A/g/t');assert.ok($('task-compose'));assert.match($('detail-heading').textContent,/Alpha Task/);
await run("detailTab('goal')");await flush();assert.ok(document.querySelector('#detail [data-action="run-until"]'));
$('task-message').value='current message';
for(const action of ['retry','answer','tell','grant']) {
 await run(`sendAction('${action}',{dataset:{}})`);const write=writes.at(-1);
 assert.equal(write.url.pathname,'/task/'+action);assert.equal(write.url.searchParams.get('project'),'A');assert.equal(new URLSearchParams(write.options.body).get('task'),'g/t');
}
for(const [source,expected] of [['A','A'],['B','B']]) {
 for(const action of ['goal-start','goal-stop']) {
  await run(`sendAction('${action}',{dataset:{goal:'g',source:'${source}'}})`);const write=writes.at(-1);
  assert.equal(write.url.pathname,'/run/goal');assert.equal(write.url.searchParams.get('project'),expected);assert.equal(JSON.parse(write.options.body).goal,'g');
 }
}
// A Goal action without a source changes the console's own project.
await run("sendAction('goal-start',{dataset:{goal:'g'}})");assert.equal(writes.at(-1).url.searchParams.has('project'),false);
// A foreign board row keeps its own source. Its row is in the state where the
// startup project's stopped run scope draws a run-until button on its own rows, so a
// foreign row that received that control would show one here; its retry still sends
// to its own project.
await move('/tasks?project=&view=status');await flush();
rows[1].status='ready';rows[1].blocked_reason='';await push();
const foreignRow=document.querySelector('#board tr[data-task="B/g/t"]');
assert.ok(foreignRow,'the foreign board row is missing');
assert.ok(document.querySelector('#board tr[data-task="A/g/t"] [data-action="run-until"]'),'the startup project row lost its own run scope');
assert.equal(foreignRow.querySelector('[data-action="run-until"]'),null,'the startup project run scope was offered on another project row');
assert.equal(foreignRow.getAttribute('aria-label').includes('Beta'),true,'a whole-project row did not name its project');
rows[1].status='blocked';rows[1].blocked_reason='budget_exhausted: fixture';await push();
const rowRetry=document.querySelector('#board tr[data-task="B/g/t"] [data-action="retry"]');assert.ok(rowRetry,'the foreign row lost its retry');
rowRetry.click();await flush();
{const write=writes.at(-1);assert.equal(write.url.pathname,'/task/retry');assert.equal(write.url.searchParams.get('project'),'B');assert.equal(new URLSearchParams(write.options.body).get('task'),'g/t');}
// A single-project board does not repeat its project on each row.
await move('/tasks?project=A');await flush();
assert.equal(document.querySelector('#board tr[data-task="A/g/t"] .row-project'),null,'a one-project row repeated its project');
// A foreign detail's own visible actions carry that row's source.
await move('/task/g/t?source=B');const before=writes.length;
assert.equal(document.querySelector('#detail [data-action="run-until"]'),null,'the startup project run scope was offered for another project');
assert.ok(document.querySelector('#detail [data-action="retry"]'));
// The budget-exhausted detail shows the budget approval action, and it goes to that row's project.
$('task-message').value='';rows[1].status='running';rows[1].stage='implement';rows[1].blocked_reason='';await push();
const tell=$('task-compose').querySelector('[data-action="tell"]');assert.equal(tell.hidden,false,'the running foreign detail hid its instruction action');
$('task-message').value='please instruct';tell.click();await flush();
{const write=writes.at(-1);assert.equal(write.url.pathname,'/task/tell');assert.equal(write.url.searchParams.get('project'),'B');assert.equal(new URLSearchParams(write.options.body).get('task'),'g/t');assert.equal(new URLSearchParams(write.options.body).get('text'),'please instruct');}
// A needs-input block offers the answer action for the same source.
rows[1].status='blocked';rows[1].stage='';rows[1].blocked_reason='needs_input: fixture';await push();
const answer=$('task-compose').querySelector('[data-action="answer"]');assert.equal(answer.hidden,false,'the needs-input foreign detail hid its answer action');
$('task-message').value='the answer';answer.click();await flush();
{const write=writes.at(-1);assert.equal(write.url.pathname,'/task/answer');assert.equal(write.url.searchParams.get('project'),'B');assert.equal(new URLSearchParams(write.options.body).get('text'),'the answer');}
// A budget block offers the approval action with the typed reason.
rows[1].blocked_reason='budget_exhausted: fixture';await push();
const grant=$('task-compose').querySelector('[data-action="grant"]');assert.equal(grant.hidden,false,'the budget-blocked foreign detail hid its approval action');
$('task-message').value='need budget';grant.click();await flush();
{const write=writes.at(-1);assert.equal(write.url.pathname,'/task/grant');assert.equal(write.url.searchParams.get('project'),'B');assert.equal(new URLSearchParams(write.options.body).get('reason'),'need budget');}
// The retry button in the same detail also names its own source.
$('task-message').value='';
document.querySelector('#detail [data-action="retry"]').click();await flush();
{const write=writes.at(-1);assert.equal(write.url.pathname,'/task/retry');assert.equal(write.url.searchParams.get('project'),'B');}
await run("detailTab('goal')");await flush();
$('close-reason').value='done here';
document.querySelector('#detail [data-action="goal-close"]').click();await flush();
{const write=writes.at(-1);assert.equal(write.url.pathname,'/goal/close');assert.equal(write.url.searchParams.get('project'),'B');assert.equal(new URLSearchParams(write.options.body).get('reason'),'done here');}
assert.equal(writes.length,before+5);
// Global engine controls belong to Alpha, not the open detail, when they name no source.
await run("sendAction('run-start',{dataset:{}})");assert.equal(writes.at(-1).url.searchParams.has('project'),false);
$('raw').onclick();await flush();assert.equal($('detail-log').textContent,'raw B');
await move('/projects');assert.equal(document.querySelectorAll('.project-table a').length,2);assert.equal(document.querySelectorAll('[data-project]').length,2);
assert.doesNotMatch($('content').textContent,/운영 대상|읽기 전용/);
await run("post('/settings/cache',{claude_ttl:'1h'})");assert.equal(writes.at(-1).url.pathname,'/settings/cache');assert.equal(writes.at(-1).url.searchParams.has('project'),false);
assert.ok(document.querySelector('.project-table a').href.includes('/tasks?project=A'));
document.querySelectorAll('[data-project]')[0].click();document.querySelector('[data-project-tab="overview"]').click();assert.match($('page-detail-body').textContent,/main/);document.querySelector('[data-project-tab="goals"]').click();
document.querySelectorAll('[data-project]')[1].click();assert.match($('page-detail-body').textContent,/Beta/);
const designLink=document.querySelector('[data-goal-open]');assert.equal(designLink.dataset.goalOpen,'B/g/t');designLink.click();await flush();
assert.equal(run('state.selected'),'B/g/t');assert.equal(run('state.detailTab'),'goal');assert.ok(document.querySelector('#detail [data-action="goal-close"]'));
assert.match($('engine-actions').getAttribute('aria-label'),/Alpha/);assert.match($('run-mode').textContent,/Alpha/);assert.match($('quota-card').title,/Alpha/);
console.log('PASS old detail links → startup project, current Goal controls and explicit-source writes retain engine IDs; foreign detail writes carry its source; raw logs; project board/secondary links; project names without operation labels');
// Only design → design keeps #content children before the module draws.
await move('/tasks');await move('/design/7');assert.deepEqual(designDraws.at(-1),[]);
const designChild=$('content').firstChild;
for(const path of ['/design/8','/design']) {
 await move(path);assert.equal(designDraws.at(-1).length,1);assert.equal(designDraws.at(-1)[0],designChild);assert.equal($('content').firstChild,designChild);
}
await back(-1);assert.equal(location.pathname,'/design/8');assert.equal(designDraws.at(-1)[0],designChild);
await back(1);assert.equal(location.pathname,'/design');assert.equal(designDraws.at(-1)[0],designChild);
await move('/projects');assert.equal(designChild.isConnected,false);
const projectsChild=$('content').firstChild;
await move('/design');assert.deepEqual(designDraws.at(-1),[]);assert.equal(projectsChild.isConnected,false);
const returningChild=$('content').firstChild;
await move('/tasks?view=status');assert.equal(returningChild.isConnected,false);assert.ok($('board'));
console.log('PASS design 7 → 8 → new and popstate back/forward pass identical content children to draw; tasks → design and design ↔ projects/design → tasks clear content');
// The chat shell emits the real design.js Goal link; A and B deliberately share g.
await move('/design');assert.equal(run('state.projectDetail'),'B');
document.querySelector('[data-design-goal="g"]').click();await flush();
assert.equal(location.pathname,'/projects');assert.equal(run('state.projectDetail'),'A');
assert.match($('page-detail-body').textContent,/Alpha Goal/);assert.doesNotMatch($('page-detail-body').textContent,/Beta Goal/);
const linkedGoal=$('project-goal-g');assert.ok($('page-detail-body').contains(linkedGoal));assert.equal(linkedGoal.scrollOptions?.block,'center');
console.log('PASS foreign secondary detail → design chat Goal link opens and scrolls the startup project Goal, not the same-id foreign Goal');
partial=true;await move('/done');assert.match($('toasts').textContent,/fixture registry offline/);
partial=false;await move('/done');assert.equal($('toasts').textContent,'');
console.log('PASS partial registry/read results are visible on both board and done list, and cleared after a successful read');
assert.notEqual(V.taskKey(rows[0]),V.taskKey(rows[1]));assert.notEqual(V.goalKey(goals[0]),V.goalKey(goals[1]));
// A narrow content area covers the list; leaving the detail returns the list it covered.
{
 await move('/tasks?view=status&project=B&q=Beta&page=2');
 const stage=$('stage');stage.bounds={width:600,height:800,bottom:0};
 run('sizePanels()');
 const boardRow=()=>document.querySelector('#board tr[data-task="B/g/t"]');
 const row=boardRow();assert.ok(row,'the narrow board lost its row');
 row.click();await flush();
 assert.equal($('detail').hidden,false);assert.equal($('content-wrap').inert,true,'a covering detail left the hidden list operable');
 assert.equal(run('state.selected'),'B/g/t');
 assert.equal(location.searchParams.get('project'),'B');assert.equal(location.searchParams.get('q'),'Beta');assert.equal(location.searchParams.get('page'),'2');
 $('detail-back').onclick();await flush();
 assert.equal($('detail').hidden,true);assert.equal($('content-wrap').inert,false);
 assert.equal(run('state.selected'),'');
 assert.equal(location.pathname,'/tasks');assert.equal(location.searchParams.get('project'),'B');assert.equal(location.searchParams.get('q'),'Beta');assert.equal(location.searchParams.get('view'),'status');assert.equal(location.searchParams.get('page'),'2');
 assert.equal($('project-filter').value,'B');assert.equal($('search').value,'Beta');
 assert.equal(document.activeElement,boardRow(),'the returned list did not take the opener back');
 boardRow().click();await flush();await back(-1);await flush();
 assert.equal($('detail').hidden,true);assert.equal(location.searchParams.get('q'),'Beta');
 assert.equal(document.activeElement.dataset.task,'B/g/t','browser back lost the list opener');
 // The narrow contact holds while the covered list is not redrawn.
 boardRow().click();await flush();assert.equal($('content-wrap').inert,true);
 run('board()');await flush();assert.equal($('content-wrap').inert,true,'a list repaint under a covering detail made it operable');
 $('close-detail').onclick();await flush();assert.equal($('content-wrap').inert,false);assert.equal(run('state.selected'),'');
 assert.equal(document.activeElement.dataset.task,'B/g/t');
 delete stage.bounds;run('sizePanels()');
 console.log('PASS narrow detail: the covered list is inert to the repaint, the back button and browser back return the same scope/search/view/page with selection cleared and focus on the opener');
}
// A comparison report returns to the list row that opened it, with its filters and page intact.
{
 const compare=(id,arms)=>({id,created_at:'2026-10-15T12:00:00Z',arms:arms.map(name=>({name,provider:'codex',model:'fixture'})),pairs:2,tasks:{total:2,done:1,running:0},summary:arms.map(name=>({arm:name,passed:1,n:2}))});
 apiOverrides.set('/api/compare',{compares:[compare('one',['a','b']),compare('two',['a','b'])]});
 apiOverrides.set('/api/compare/report/two',{id:'two',goal:'g',goal_seq:1,stopped:false,tasks:{total:2,done:1,running:0},arms:[{name:'a',provider:'codex',model:'fixture'},{name:'b',provider:'codex',model:'fixture'}],pairs_total:2,pairs:[],summary:[{arm:'a',n:0,passed:0,r1_pass_rate:null,rounds_mean:null,implement_uncached:null,implement_output:null,wall_mean_min:null,findings:null},{arm:'b',n:0,passed:0,r1_pass_rate:null,rounds_mean:null,implement_uncached:null,implement_output:null,wall_mean_min:null,findings:null}],created_at:'2026-10-15T12:00:00Z'});
 await move('/compare');
 const listed=document.querySelectorAll('tr[data-compare]');assert.equal(listed.length,2);
 const opener=listed[1];opener.click();await flush();
 assert.equal(location.pathname,'/compare/report/two');assert.match($('content').textContent,/arm 요약/);
 await back(-1);await flush();
 assert.equal(location.pathname,'/compare');assert.equal(document.querySelectorAll('tr[data-compare]').length,2);
 assert.equal(document.activeElement.dataset.compare,'two','the returned comparison list lost its opener');
 apiOverrides.delete('/api/compare');apiOverrides.delete('/api/compare/report/one');
 console.log('PASS compare detail: the report returns to its list through browser back and focus lands on the row that opened it');
}
const visibleKeys=()=>document.querySelectorAll('#content [data-task]').map(n=>n.dataset.task);
await checkViews();await checkGraphState();await checkPolling();await checkHiddenRounds();await checkDetail();await checkInbox();await checkLog();await checkSettingsMenu();

// One action name has one handler; a second registration is a programming error, not a silent override.
assert.throws(()=>run("onAction('fixture-action',()=>{});onAction('fixture-action',()=>{})"),/already registered/);
await move('/tasks');
assert.equal(run("actions.has('fixture-action')"),true);
{
 // A screen is one registration: its title, header tools, draw and intercepted addresses.
 run(`onScreen('fixture',{title:'시험 화면',pageTools:true,summary:false,counts:false,search:false,
  match:path=>path==='/fixture',paths:['/fixture'],draw(){$('content').textContent='등록 화면 그리기';}})`);
 assert.throws(()=>run("onScreen('fixture',{title:'다른 화면'})"),/already registered/);
 const link=document.createElement('a');link.setAttribute('href','/fixture');link.textContent='등록 화면';$('content').append(link);
 link.click();await flush();
 assert.equal(location.pathname,'/fixture');
 assert.equal($('title').textContent,'시험 화면');
 assert.equal($('page-tools').hidden,false);
 assert.equal($('page-summary').hidden,true);
 assert.equal($('search').hidden,true);
 assert.match($('content').textContent,/등록 화면 그리기/);
 assert.equal(run('screen'),'fixture');
 run("screens.splice(screens.findIndex(item=>item.name==='fixture'),1)");
 await move('/tasks');
 assert.equal($('title').textContent,'Task 보드');
}
// A stored quota choice survives boot: the module default cannot overwrite the restored value.
storage.set('quota','claude');boot('http://fixture.invalid/tasks');await flush();
assert.equal(run('state.quota'),'claude');
storage.delete('quota');storage.set('quota','codex');boot('http://fixture.invalid/tasks');await flush();
assert.equal(run('state.quota'),'codex');
// A screen registration draws only its own data: the done screen's browse state stays the
// done response (view/rows), never a board rebuild with tasks/graph_sources.
await move('/done?view=tasks');await flush();
const doneFetch=context.fetch;let releaseDone=null;
context.fetch=async(path,options)=>new URL(path,location).pathname==='/api/project-done'
 ?new Promise(resolve=>{releaseDone=()=>resolve(doneFetch(path,options));}):doneFetch(path,options);
run('state.browse=null');
const doneRepaint=run('view(state.serial)');
await flush();
assert.equal(typeof releaseDone,'function');
assert.equal(run('state.browse'),null,'the done draw rebuilt the board before its own read');
releaseDone();await doneRepaint;await flush();
context.fetch=doneFetch;
assert.equal(run('state.browse.view'),'tasks');
assert.equal(run('state.browse.tasks'),undefined,'the done screen rebuilt the board into its browse state');
console.log('PASS registry: one action name per handler, one registration per screen (title/tools/draw/intercepted link), done draw keeps its own data, stored quota survives boot defaults');
console.log(`Environment: ${process.version} ${process.platform}/${process.arch}; shipped console.js/views.js/graph.js/index.html; isolated API fixture, no operational DB/config/accounts or port; layout NOT tested`);

async function checkSettingsMenu() {
 // The settings menu is a disclosure over one form: its own operations never rebuild the body or write,
 // a picked tab is the existing address navigation, and back returns to the tab that was left (§4.2).
 const settings=(extra={})=>({revision:'r0',accounts:[],roles:{},models:{},models_shown:[],limits:{max_parallel_tasks:2},cache:{claude_ttl:'1h'},telegram:{},assistant:{name:'',mode:'sandbox',folders:[],detect_threshold:0.65,rules:[]},...extra});
 apiOverrides.set('/api/settings',settings());
 await move('/settings/execution');await flush();
 const toggle=()=>document.querySelector('[data-settings-nav]'),links=()=>document.querySelector('.settings-links');
 const marks=()=>document.querySelectorAll('[data-settings-nav]');
 assert.equal(marks().length,1,'the settings screen must offer one menu disclosure');
 assert.equal(toggle().getAttribute('aria-expanded'),'false');
 assert.deepEqual(links().querySelectorAll('a').map(a=>a.getAttribute('href')),['/settings/accounts','/settings/roles','/settings/execution','/settings/mcp','/settings/chat','/settings/notify','/settings/theme']);
 assert.equal(toggle().textContent,V.esc('실행 설정'));
 const writesBefore=writes.length;
 const radios=()=>document.querySelectorAll('#cache-section [data-cache]');
 const checked=()=>radios().filter(input=>input.hasAttribute('checked')).map(input=>input.value);
 const form=$('cache-section'),node=$('cache-section').querySelector('[data-cache][value="1h"]');
 toggle().click();assert.equal(toggle().getAttribute('aria-expanded'),'true');
 toggle().click();assert.equal(toggle().getAttribute('aria-expanded'),'false');
 assert.equal($('cache-section'),form,'the menu rebuilt the settings body');
 assert.equal($('cache-section').querySelector('[data-cache][value="1h"]'),node,'the menu replaced the control being edited');
 assert.deepEqual(checked(),['1h'],'the saved choice left its control');
 // A choice is the only thing here that queues a write, and the menu leaves its draft alone.
 for(const input of radios())input.checked=input.value==='5m';
 dispatch('change',{target:radios().find(input=>input.value==='5m')});
 assert.equal(run('state.saveDrafts.get("cache").claude_ttl'),'5m');
 toggle().click();toggle().click();
 assert.equal(run('state.saveDrafts.get("cache").claude_ttl'),'5m','the menu dropped the unsaved choice');
 assert.equal($('cache-section'),form,'opening the menu rebuilt the settings body');
 // Only that choice writes, and only when the queue flushes.
 assert.equal(writes.length,writesBefore,'menu operations wrote to the server');
 const sentJson=()=>writes.slice(writesBefore).map(write=>({path:write.url.pathname,body:JSON.parse(write.options.body)}));
 await run('leaveSettings()');await flush();
 assert.deepEqual(sentJson(),[{path:'/settings/cache',body:{claude_ttl:'5m'}}]);
 apiOverrides.set('/api/settings',settings({cache:{claude_ttl:'5m'}}));
 await run('refresh(true)');await flush();
 // A held settings read really starts and really applies: the request is counted, and its reply is
 // what draws the tab. Nothing is being edited here, so the reply replaces the body (§18.9).
 {
  const readsBefore=requests.filter(path=>path.startsWith('/api/settings')).length;
  let release=null;
  apiOverrides.set('/api/settings',new Promise(resolve=>{release=()=>resolve(settings({cache:{claude_ttl:'5m'},telegram:{token_set:true}}));}));
  const held=run('refresh(true)');await flush();
  assert.equal(release!==null,true,'the held settings reply was never armed');
  assert.equal(requests.filter(path=>path.startsWith('/api/settings')).length,readsBefore+1,'the held settings GET never reached the API');
  release();await held;await flush();
  assert.equal(run('state.settings.telegram.token_set'),true,'the released settings reply never applied');
 }
 // An explicit-save form keeps the input and the focus a person is writing in: a settings reply that
 // arrives from an SSE base must not replace it (§4.2, §18.9).
 apiOverrides.set('/api/settings',settings({cache:{claude_ttl:'5m'},assistant:{name:'saved name',mode:'sandbox',folders:[],detect_threshold:0.65,rules:[]}}));
 await run('clearTimeout(state.saveTimer);state.saveTimer=null;state.saveQueue.clear();state.saveDrafts.clear();state.saveMarks.clear();state.settingsSerial++;');
 await move('/settings/chat');await run('refresh(true)');await flush();
 {
  const field=$('assistant-name');assert.ok(field,'the chat tab lost its name field');
  assert.equal(field.value,'saved name');
  field.value='unsaved name';field.focus();
  dispatch('input',{target:field});
  const body=$('assistant-settings'),readsBefore=requests.filter(path=>path.startsWith('/api/settings')).length;
  let release=null;
  apiOverrides.set('/api/settings',new Promise(resolve=>{release=()=>resolve(settings({cache:{claude_ttl:'5m'},assistant:{name:'other name',mode:'unrestricted',folders:[],detect_threshold:0.95,rules:[]}}));}));
  // An SSE base is one production entry that re-reads the settings tab.
  const reading=run('readPanelsOnce({project:currentProject(),tables:[]},true)');
  await flush();
  assert.equal(release!==null,true,'the base read never asked for settings');
  assert.equal(requests.filter(path=>path.startsWith('/api/settings')).length,readsBefore+1,'the base read never reached the settings API');
  release();await reading;await flush();
  assert.equal(run('location.pathname'),'/settings/chat','a late settings reply moved the tab');
  assert.equal(run('state.settings.assistant.name'),'other name','the reply never landed in the settings state');
  assert.equal($('assistant-settings'),body,'a late settings reply rebuilt the form being edited');
  assert.equal($('assistant-name'),field,'a late settings reply replaced the input being edited');
  assert.equal(field.value,'unsaved name','a late settings reply erased the unsaved input');
  assert.equal(document.activeElement,field,'a late settings reply dropped the editing focus');
  assert.equal(document.querySelector('[name="assistant-mode"]:checked').getAttribute('value'),'sandbox','a late settings reply changed the edited mode underneath');
  // The menu still opens and closes without losing it.
  toggle().click();toggle().click();
  assert.equal(field.value,'unsaved name','the menu erased the unsaved input');
  assert.equal(document.activeElement,field,'the menu dropped the editing focus');
  // A folder row removed by a button is a change too, and it too survives the reply.
  // The name edit above ends first, so this block starts from a form whose only pending change is the row.
  field.value='saved name';dispatch('input',{target:field});
  apiOverrides.set('/api/settings',settings({cache:{claude_ttl:'5m'},assistant:{name:'saved name',mode:'sandbox',folders:['/w/keep','/w/drop'],detect_threshold:0.65,rules:[]}}));
  await run('refresh(true)');await flush();
  const rowOf=path=>[...document.querySelectorAll('#assistant-folders [data-assistant-folder]')].find(n=>n.value===path)?.closest('.assistant-folder');
  assert.equal(rowOf('/w/drop')!==undefined,true,'the folder row was not drawn');
  rowOf('/w/drop').querySelector('[data-action="assistant-folder-delete"]').click();
  assert.equal(rowOf('/w/drop'),undefined,'the remove button left its row');
  {
   let release=null;
   apiOverrides.set('/api/settings',new Promise(resolve=>{release=()=>resolve(settings({cache:{claude_ttl:'5m'},assistant:{name:'saved name',mode:'sandbox',folders:['/w/keep','/w/drop'],detect_threshold:0.65,rules:[]}}));}));
   const reading=run('readPanelsOnce({project:currentProject(),tables:[]},true)');await flush();
   assert.equal(release!==null,true,'the base read never asked for settings');
   release();await reading;await flush();
   assert.equal(rowOf('/w/drop'),undefined,'a late settings reply resurrected a removed folder row');
   assert.equal(rowOf('/w/keep')!==undefined,true);
  }
  // The form's own save ends that protection, so the accepted folder list is drawn again.
  apiOverrides.set('/api/settings',settings({cache:{claude_ttl:'5m'},assistant:{name:'saved name',mode:'sandbox',folders:['/w/keep'],detect_threshold:0.65,rules:[]}}));
  document.querySelector('#assistant-settings [data-action="assistant-save"]').click();await flush();
  assert.deepEqual([...document.querySelectorAll('#assistant-folders [data-assistant-folder]')].map(n=>n.value),['/w/keep'],'the folder save did not draw the accepted list');
  // An immediately-saved rule keeps a name pending a separate save, and its own reply lands in the rows.
  apiOverrides.set('/api/settings',settings({cache:{claude_ttl:'5m'},assistant:{name:'saved name',mode:'sandbox',folders:['/w/keep'],detect_threshold:0.65,rules:[]}}));
  await run('refresh(true)');await flush();
  {
   const name=$('assistant-name');name.value='pending name';name.focus();dispatch('input',{target:name});
   $('assistant-rule-target').value='rm';
   apiOverrides.set('/api/settings',settings({cache:{claude_ttl:'5m'},assistant:{name:'saved name',mode:'sandbox',folders:['/w/keep'],detect_threshold:0.65,rules:[{kind:'run',target:['rm'],outside:false,action:'allow'}]}}));
   document.querySelector('#assistant-settings [data-action="assistant-rule-add"]').click();await flush();
   // The rule save redraws only the rule rows, so the form and its pending name stay as they were.
   assert.equal($('assistant-name'),name,'the rule save replaced the form holding the pending name');
   assert.equal(name.value,'pending name','an immediate rule save erased the pending name');
   assert.equal(document.activeElement,name,'an immediate rule save dropped the editing focus');
   assert.match($('assistant-rules').textContent,/rm/,'the rule save did not land in its rows');
   let release=null;
   apiOverrides.set('/api/settings',new Promise(resolve=>{release=()=>resolve(settings({cache:{claude_ttl:'5m'},assistant:{name:'saved name',mode:'sandbox',folders:['/w/keep'],detect_threshold:0.65,rules:[{kind:'run',target:['rm'],outside:false,action:'allow'}]}}));}));
   const reading=run('readPanelsOnce({project:currentProject(),tables:[]},true)');await flush();
   assert.equal(release!==null,true,'the reply was never armed');
   release();await reading;await flush();
   assert.equal($('assistant-name').value,'pending name','a later reply erased the name pending a separate save');
   assert.equal(document.activeElement,$('assistant-name'),'a later reply dropped the editing focus');
  }
  // A real key typed into the Jev field and saved is drawn as present: the key input's own value is the
  // baseline, so emptying it after the save is not a pending edit (§18.9).
  // The name edit above ends with the form's own save so this block starts from a drawn form.
  field.value='saved name';dispatch('input',{target:field});
  apiOverrides.set('/api/settings',settings({cache:{claude_ttl:'5m'},assistant:{name:'saved name',mode:'sandbox',folders:['/w/keep'],detect_threshold:0.65,rules:[{kind:'run',target:['rm'],outside:false,action:'allow'}]}}));
  document.querySelector('#assistant-settings [data-action="assistant-save"]').click();await flush();
  await move('/settings/accounts');await flush();
  {
   apiOverrides.set('/api/settings',settings({cache:{claude_ttl:'5m'},judge:{key:false,enabled:true,url:'https://typesafe.invalid/'}}));
   await run('refresh(true)');await flush();
   assert.match($('judge-key').textContent,/키 없음/);
   const input=$('judge-key-input');input.value='typed-key';input.focus();dispatch('input',{target:input});
   apiOverrides.set('/api/settings',settings({cache:{claude_ttl:'5m'},judge:{key:true,enabled:true,url:'https://typesafe.invalid/'}}));
   document.querySelector('#judge-key [data-action="judge-key"]').click();await flush();
   assert.equal(input.value,'','the accepted key stayed in its field');
   assert.match($('judge-key').textContent,/키 있음/,'a saved key was not drawn as present');
   assert.equal(document.querySelector('#judge-key [data-action="judge-delete"]').hasAttribute('disabled'),false,'a saved key left its delete action disabled');
  }
  // Cancelling the key field puts the drawn value back, so a reply is no longer withheld.
  {
   apiOverrides.set('/api/settings',settings({cache:{claude_ttl:'5m'},judge:{key:false,enabled:true,url:'https://typesafe.invalid/'}}));
   await run('refresh(true)');await flush();
   const input=$('judge-key-input');input.value='typed-key';dispatch('input',{target:input});
   document.querySelector('#judge-key [data-action="key-cancel"]').click();
   assert.equal(input.value,'','the cancel left the typed key');
   apiOverrides.set('/api/settings',settings({cache:{claude_ttl:'5m'},judge:{key:true,enabled:true,url:'https://typesafe.invalid/'}}));
   await run('refresh(true)');await flush();
   assert.match($('judge-key').textContent,/키 있음/,'cancelling the key field still withheld the reply');
  }
 }
 // Only the save inside the form wrote; moving between tabs through the menu and browser back writes nothing.
 const writesAfterForms=writes.length;
 apiOverrides.set('/api/settings',settings({cache:{claude_ttl:'5m'},assistant:{name:'accepted name',mode:'sandbox',folders:[],detect_threshold:0.65,rules:[]}}));
 await move('/settings/chat');await run('refresh(true)');await flush();
 // Picking another tab from the open menu is the existing navigation and closes the menu.
 toggle().click();assert.equal(toggle().getAttribute('aria-expanded'),'true');
 document.querySelector('.settings-links a[href="/settings/roles"]').click();await flush();
 assert.equal(run('location.pathname'),'/settings/roles');
 assert.equal(toggle().getAttribute('aria-expanded'),'false','the picked tab left the menu open');
 assert.equal(toggle().textContent.includes('Role·모델'),true,'the closed menu did not name the picked tab');
 assert.equal(document.activeElement,toggle(),'the picked tab did not restore the menu trigger');
 // Browser back returns to the tab that was left, with the menu closed and the tab named.
 await back(-1);await flush();
 assert.equal(run('location.pathname'),'/settings/chat','browser back did not return to the previous tab');
 assert.equal(toggle().getAttribute('aria-expanded'),'false');
 assert.equal(toggle().textContent.includes('대화'),true);
 assert.equal(links().querySelector('a.active').getAttribute('href'),'/settings/chat');
 assert.equal(writes.length,writesAfterForms,'settings menu navigation wrote to the server');
 apiOverrides.delete('/api/settings');
 console.log('PASS settings menu: one disclosure naming the current tab over all seven links, open/close and Escape keep the body and its unsaved value without a write, a late settings reply stays on its tab, a picked tab and browser back move between tabs and restore the trigger');
}
async function checkViews() {
 const labels=rows.map((t,i)=>[t.title,t.goal_title,goals[i].title]);
 for(const [i,t] of rows.entries()){t.title='Identical Task';t.goal_title='Identical Goal';goals[i].title='Identical Goal';}
 for(const [scope,q,expected] of [['','',['A/g/t','B/g/t']],['A','',['A/g/t']],['B','',['B/g/t']],['','Beta',['B/g/t']],['','absent',[]]]) {
  await move('/tasks?'+new URLSearchParams({project:scope,q,view:'status'}));
  for(const view of ['status','goals','graph']) {
   document.querySelector(`[data-board-view="${view}"]`).click();await flush();
   assert.deepEqual(visibleKeys().sort(),[...expected].sort(),`${view} scope=${scope} q=${q}`);
   assert.equal(location.searchParams.get('project'),scope);assert.equal(location.searchParams.get('q'),q);
   assert.equal($('project-filter').value,scope);assert.equal($('search').value,q);
   assert.equal(run('state.snapshot.engine.state'),'stopped');assert.equal(run('state.snapshot.project.name'),'Alpha');assert.equal(run('state.snapshot.counts.ready'),1);assert.match($('run-mode').textContent,/Alpha/);assert.match($('quota-card').title,/Alpha/);
   for(const status of ['pending','blocked'])assert.equal(document.querySelector(`[data-count="${status}"] strong`).textContent,String(expected.filter(k=>V.taskStatus(rows.find(t=>V.taskKey(t)===k))===status).length));
   // A board spanning every project names each row's project; one project's board does not repeat it.
   for(const key of expected){
    const name=projects.find(p=>p.id===key.split('/')[0]).name, row=document.querySelector('#content tr[data-task="'+key+'"], #board-graph [data-task="'+key+'"]');
    if(view==='status')assert.equal(row.textContent.includes(name),!scope,`${view} scope=${scope} row ${key} project name`);
    else assert.equal($('content').textContent.includes(name),true,`${view} names the project in its heading`);
   }
  }
 }
 for(const [i,t] of rows.entries())[t.title,t.goal_title,goals[i].title]=labels[i];
 rows[1].goal_title='Unique Goalword';rows[1].project_name='OutsideName';
 for(const q of ['Goalword','OutsideName'])for(const view of ['status','goals','graph']) {
  await move('/tasks?'+new URLSearchParams({q,view}));assert.deepEqual(visibleKeys(),['B/g/t'],`${view} must use server Goal/project search semantics`);
 }
 rows[1].goal_title='Beta Goal';rows[1].project_name='Beta';
 rows.push({...rows[1],id:'finished',title:'Completed in open Goal',status:'done',seq:2});
 for(const view of ['goals','graph']) {
  await move('/tasks?project=B&view='+view);assert.ok(visibleKeys().includes('B/g/finished'),'done row in open Goal comes from read projection');
 }
 rows.pop();
 goals[1].status='closed';rows[1].status='done';await move('/tasks?project=B&view=goals');
 document.querySelector('[data-goal-group="@finished"]').click();await flush();document.querySelector('[data-goal-group="B/g"]').click();await flush();
 assert.deepEqual(visibleKeys(),['B/g/t']);rows[1].title='Fresh closed Goal Task';await push();assert.match($('content').textContent,/Fresh closed Goal Task/);
 goals[1].status='open';rows[1].status='blocked';rows[1].title='Beta Task';
 await move('/tasks?view=status&goal=B/g');
 for(const view of ['status','goals','graph']) {
  document.querySelector(`[data-board-view="${view}"]`).click();await flush();assert.deepEqual(visibleKeys().sort(),['A/g/t','B/g/t']);assert.equal(location.searchParams.has('goal'),false);
 }
 console.log('PASS project views: same A/B Goal+Task IDs, project/Goal origin, filters, Goal/project search, counts, done rows and scope across view switches');
}
async function checkGraphState() {
 await move('/tasks?view=graph');
 const scrolls=()=>document.querySelectorAll('[data-graph-scroll]');
 assert.deepEqual(scrolls().map(n=>n.dataset.graphScroll),['A/g','B/g']);
 scrolls()[0].scrollLeft=41;scrolls()[1].scrollLeft=87;
 const node=document.querySelector('[data-task="B/g/t"]');node.focus();
 const old=document.querySelector('#board-graph').firstChild;await push();assert.equal(document.querySelector('#board-graph').firstChild,old,'unchanged HTML retains DOM');
 rows[1].title='Changed foreign Task';await push();
 assert.deepEqual(scrolls().map(n=>n.scrollLeft),[41,87]);assert.equal(document.activeElement.dataset.task,'B/g/t');assert.equal(document.activeElement.closest('[data-graph-goal]').dataset.graphGoal,'B/g');assert.equal(document.activeElement.focusOptions.preventScroll,true);
 const markers=document.querySelectorAll('marker').map(n=>n.id);assert.equal(markers.length,8);assert.equal(new Set(markers).size,8);
 rows[1].title='Beta Task';
 console.log('PASS graph: project-unique markers, groups and focus keys; independent scroll and exact foreign focus retained after change; unchanged DOM retained');
}
async function checkHiddenRounds() {
 await move('/task/g/t?view=goals');
 if($('raw').getAttribute('aria-pressed')==='true'){$('raw').onclick();await flush();}
 const current=run('events'),external=run('projectStreams.get("B")'),before=requests.length,dom=body.innerHTML;
 const frame=(type,data)=>current.handlers[type]({data:JSON.stringify(data)});
 document.hidden=true;dispatch('visibilitychange',{});
 assert.notEqual(current.closed,true,'current stream must stay open');assert.equal(external.closed,true);
 rows[0].title='Latest current change';rows[1].title='Latest foreign change';
 await frame('rows',{project:'A',tasks:[rows[0]],goal_tasks:[rows[0]]});
 const log={run:12,header:'run 12 g/t/a1/implement-r1 [running]',open:true,events:[{seq:7,at:'2026-10-17T00:00:00Z',kind:'note',label:'note',text:'hidden log gap'}]};
 await frame('log',{project:'A',goal:'g',task:'t',runs:[log]});
 await frame('tables',{project:'A',tables:['tasks','events']});await flush();
 assert.equal(requests.length,before);assert.equal(body.innerHTML,dom,'hidden rows/log must not change DOM');assert.equal(run('state.after'),0);
 assert.equal(run('state.snapshot.tasks[0].title'),'Latest current change','hidden rows must merge into the snapshot');
 apiOverrides.set('/api/log/g/t',[log]);
 document.hidden=false;dispatch('visibilitychange',{});await flush();
 assert.equal(run('events'),current);assert.notEqual(run('projectStreams.get("B")'),external);
 assert.match($('content').textContent,/Latest foreign change/);assert.match($('content').textContent,/Latest current change/);
 assert.match($('detail-heading').textContent,/Latest current change/);
 assert.match($('detail-log').textContent,/hidden log gap/);assert.equal(run('state.after'),7);
 assert.equal(requests.slice(before).filter(p=>p.startsWith('/api/log/')).length,1);
 assert.ok(requests.slice(before).some(p=>p.includes('&after=0')));apiOverrides.delete('/api/log/g/t');
 document.hidden=true;dispatch('visibilitychange',{});run('let hiddenReloads=0;location.reload=()=>hiddenReloads++');
 const engine=JSON.parse(run('JSON.stringify(state.snapshot.engine)'));
 await frame('rows',{project:'A',engine:{...engine,ui_page:'page-hidden'}});
 await frame('rows',{project:'A',engine:{...engine,ui_page:'page-hidden'}});
 assert.equal(run('hiddenReloads'),1,'hidden page change reloads immediately, exactly once');
 rows[0].title='Alpha Task';rows[1].title='Beta Task';
 boot('http://fixture.invalid/tasks?project=A&view=status',html,true);await flush();
 assert.ok($('board'),'hidden startup must draw its first base');assert.match($('content').textContent,/Alpha Task/);
 assert.equal($('title').textContent,'Task 보드');assert.notEqual(run('events.closed'),true);assert.equal(run('projectStreams.size'),0);
 boot('http://fixture.invalid/tasks');await flush();assert.equal(timers.size,0);
 console.log('PASS hidden: current stream retained, external stream closed; rows/log/tables cause no DOM changes or GETs; return paints rows and reads cursor gap once; hidden page reloads once and first base draws board');
}
async function checkPolling() {
 await move('/tasks?project=B&view=goals');assert.equal(timers.size,0);
 const before=requests.length;rows[1].title='External push update';await push();assert.match($('content').textContent,/External push update/);assert.equal(requests.length,before);
 for(const path of ['/projects','/done?project=B&view=tasks','/design','/tasks?project=A']){await move(path);assert.equal(timers.size,0,'no polling on '+path);}
 rows[1].title='Beta Task';console.log('PASS external push and no minute/disconnected polling');
}
if(process.argv[2]==='done-time')checkDoneTime();
if(process.argv[2]==='done-views')await checkDoneViews();
function checkDoneTime() {
 const now=Date.parse('2026-01-01T00:00:00Z');
 const morning=new Date(now-86400000),evening=new Date(now-3600000);
 for(const [offset,want]of [[0,'방금'],[-180000,'3분 전'],[-7500000,'2시간 5분 전'],[-259200000,'3일 전'],[30000,'1분 이내 후'],[180000,'3분 후']]){
  const at=new Date(now+offset).toISOString();assert.equal(V.relative(at,now),want);assert.equal(V.doneTime(at,new Date(now)),want);
 }
 for(const [value,want]of Object.entries({pending:'대기',ready:'대기',running:'실행 중',blocked:'막힘',done:'완료',paused:'일시정지',closed:'닫힘'})){assert.equal(V.statusName(value),want);assert.ok(V.badge(value).includes('>'+want+'</span>'));}
 for(const [value,want]of Object.entries({implement:'구현',review:'검토',merge:'병합',goal_review:'Goal 리뷰',gate:'Gate',design_review:'설계 검토',prepare:'준비',capture:'후보 기록'}))assert.equal(V.stageName(value),want);
 assert.equal(V.stamp('2025-12-31T18:30:00-05:00'),'2026-01-01 08:30 KST');
 assert.equal(V.stamp('2025-12-31T16:00:00Z'),'2026-01-01 01:00 KST');
 assert.equal(V.runHeading('run 3 g/t/a2/implement-r4 [running] · go test ./active'),'run 3 g/t · 구현 · 시도 2 · 검토 4회차 [실행 중] · go test ./active');
 assert.equal(V.runHeading('병합 tree gate · run 9 [succeeded]'),'병합 tree gate · run 9 [완료]');
 for(const [value,want]of Object.entries({unselected:'미선택',waiting:'실행 대기',paused:'일시정지',active:'실행 중',stopping:'일시정지 중'}))assert.equal(V.executionName(value),want);
 for(const at of ['',null,undefined,'invalid','0001-01-01T00:00:00Z']){assert.equal(V.doneTime(at),'—');assert.equal(V.timeTag(at),'—');assert.equal(V.resetText(at),'—');}
 assert.equal(V.resetText(new Date(now-1).toISOString(),now),'리셋 지남');assert.equal(V.resetText(new Date(now+30000).toISOString(),now),'1분 이내 후');
 const tag=V.timeTag('2025-12-31T16:00:00Z',now);assert.match(tag,/<time datetime="2025-12-31T16:00:00.000Z" tabindex="0" data-tip="2026-01-01 01:00 KST">/);
 const base={...rows[0],status:'done',attempt:0,merged_commit:'',updated_at:'invalid'};
 const root=new Element();root.innerHTML=V.doneTable({view:'tasks',groups:[],rows:[base],page:1,total:1});
 assert.equal(root.querySelector('td[data-col="attempt"]').textContent,'0');
 assert.equal(root.querySelector('td[data-col="commit"]').textContent,'—');
 assert.equal(root.querySelector('td[data-col="completed"]').textContent,'—');
 assert.match(V.detailFacts(base),/시도 0 · 검토 0회차/);assert.match(V.detailFacts(base),/Commit —/);assert.match(V.detailFacts(base),/완료 —/);
 assert.match(V.detailFacts({...base,attempt:null}),/시도 — · 검토 0회차/);
 root.innerHTML=V.doneTable({view:'tasks',groups:[],rows:[{...base,attempt:null}],page:1,total:1});assert.equal(root.querySelector('td[data-col="attempt"]').textContent,'—');
 for(const at of [morning,evening]) {
  const task={...base,updated_at:at.toISOString()};root.innerHTML=V.doneTable({view:'tasks',groups:[],rows:[task],page:1,total:1});
  assert.equal(root.querySelector('td[data-col="completed"]').textContent,V.doneTime(task.updated_at));
  assert.ok(V.detailFacts(task).includes('완료 '+V.timeTag(task.updated_at)));
 }
 const full={...base,merged_commit:'0123456789abcdef',updated_at:evening.toISOString()};
 assert.match(V.detailFacts(full),/Commit 0123456789ab/);assert.match(V.detailFacts(full),/title="0123456789abcdef"/);assert.ok(V.detailFacts(full).includes(V.timeTag(full.updated_at)));
 console.log('PASS done-time: Korean relative durations; KST offset and year boundary; generated run heading; focusable time markup; invalid/empty/zero dates → —; empty Commit → —; attempt 0 retained, absent → —; done detail full commit title and completion');
}
async function checkDoneViews() {
 doneRows=projects.flatMap(p=>[
  ...Array.from({length:60},(_,i)=>({...row(p),id:'t'+String(i).padStart(2,'0'),seq:i+1,goal:i<55?'g':'z',goal_seq:i<55?2:10,status:'done',title:p.name+' finished '+i,spec:'needle keep',attempt:i%4,merged_commit:'0123456789abcdef',updated_at:new Date(2026,0,1,0,i+(p.id==='B'?100:0)).toISOString()})),
  ...Array.from({length:53},(_,i)=>({...row(p),goal:'extra'+i,goal_seq:20+i,id:'x',seq:100+i,status:'done',title:'extra '+i,spec:'needle',updated_at:'2025-01-01T00:00:00Z'}))
 ]);
 const keys=()=>document.querySelectorAll('.done-table tr[data-task]').map(t=>t.dataset.task);
 const groups=()=>document.querySelectorAll('[data-done-goal]');
 const goal=key=>groups().find(g=>g.dataset.doneGoal===key);
 const sort=col=>document.querySelector('[data-sort="'+col+'"]');
 const keypress=(key,target)=>{let prevented=false;dispatch('keydown',{target,key,preventDefault(){prevented=true;}});return prevented;};
 await move('/done');assert.equal(run('state.doneView'),'goals');assert.equal(keys().length,0);assert.equal(groups().length,50);
 assert.ok(groups().every(g=>g.getAttribute('aria-expanded')==='false'));
 assert.deepEqual(document.querySelectorAll('[data-done-view]').map(b=>b.textContent),['Goal별','Task별']);
 assert.equal(document.querySelector('[data-done-view="goals"]').getAttribute('aria-pressed'),'true');
 assert.ok($('content').textContent.includes('1–50 / 110 Goal'));
 goal('B/z').click();goal('B/g').click();assert.equal(keys().length,60);assert.equal($('detail').hidden,true);
 const body=goal('B/z').parent;
 for(const key of ['B/z','B/g']){const n=body.children.indexOf(goal(key));assert.equal(body.children[n+1].dataset.task.split('/').slice(0,2).join('/'),key);}
 assert.ok(document.querySelector('.done-table tr[data-task] td[data-col="goal"]').textContent==='');
 goal('B/z').click();assert.equal(keys().length,55);assert.equal(goal('B/g').getAttribute('aria-expanded'),'true');
 const title=()=>goal('B/z').querySelector('.full-title');
 assert.equal(title().getAttribute('tabindex'),'0');assert.ok(title().getAttribute('title'));
 title().focus();assert.equal(keypress('Enter',title()),true);assert.equal(keys().length,60);assert.equal(document.activeElement,goal('B/z'));
 title().focus();assert.equal(keypress(' ',title()),true);assert.equal(keys().length,55);assert.equal(document.activeElement,goal('B/z'));
 title().focus();title().click();assert.equal(keys().length,60);assert.equal(document.activeElement,goal('B/z'));
 keypress('Enter',document.activeElement);assert.equal(keys().length,55);assert.equal(document.activeElement,goal('B/z'));
 keypress(' ',document.activeElement);assert.equal(keys().length,60);keypress('Enter',document.activeElement);assert.equal(keys().length,55);
 goal('B/z').focus();assert.equal(keypress('Enter',goal('B/z')),true);assert.equal(document.activeElement,goal('B/z'));assert.equal(keys().length,60);
 keypress('Enter',goal('B/z'));assert.equal(document.activeElement,goal('B/z'));assert.equal(keys().length,55);
 assert.equal(keypress(' ',goal('B/z')),true);assert.equal(keys().length,60);
 // Three-state head order on every column, including the completed default column.
 {
  const query=()=>new URL(requests.at(-1),location).searchParams;
  const mark=column=>sort(column).closest('th').getAttribute('aria-sort');
  sort('attempt').click();await flush();assert.equal(query().get('sort'),'attempt');assert.equal(query().get('dir'),'desc');assert.equal(mark('attempt'),'descending');
  sort('attempt').click();await flush();assert.equal(query().get('dir'),'asc');assert.equal(mark('attempt'),'ascending');
  sort('attempt').click();await flush();assert.equal(query().get('sort'),'completed');assert.equal(query().get('dir'),'desc','the third attempt press must return to the default order');
  assert.equal(mark('attempt'),'none');assert.equal(mark('completed'),'descending','the default order marks its default column');
  sort('completed').click();await flush();assert.equal(query().get('sort'),'completed');assert.equal(query().get('dir'),'desc');assert.equal(mark('completed'),'descending');
  sort('completed').click();await flush();assert.equal(query().get('dir'),'asc');assert.equal(mark('completed'),'ascending');
  sort('completed').click();await flush();assert.equal(query().get('dir'),'desc');assert.equal(mark('completed'),'descending');
  sort('completed').click();await flush();assert.equal(query().get('dir'),'desc','the fourth completed press starts descending again');
  sort('completed').click();await flush();assert.equal(query().get('dir'),'asc','the fifth completed press reverses');
 }
 sort('goal').focus();sort('goal').click();await flush();assert.equal(location.searchParams.get('sort'),null);assert.equal(location.searchParams.get('dir'),null);assert.match(requests.at(-1),/sort=goal&dir=asc/);
 assert.equal(sort('goal').closest('th').getAttribute('aria-sort'),'ascending');assert.equal(document.activeElement,sort('goal'));
 assert.deepEqual(groups().slice(0,4).map(g=>g.dataset.doneGoal),['A/g','B/g','A/z','B/z']);
 assert.deepEqual(keys().slice(0,3),['B/g/t00','B/g/t01','B/g/t02']);
 sort('goal').click();await flush();assert.equal(run('state.tableOrders.done.dir'),'desc');assert.equal(location.searchParams.get('dir'),null);assert.equal(sort('goal').closest('th').getAttribute('aria-sort'),'descending');assert.equal(document.activeElement,sort('goal'));
 sort('attempt').click();await flush();assert.equal(run('state.tableOrders.done.dir'),'desc');assert.equal(location.searchParams.get('dir'),null);
 sort('task').click();await flush();assert.equal(run('state.tableOrders.done.dir'),'asc');assert.equal(location.searchParams.get('dir'),null);
 sort('completed').click();await flush();assert.equal(run('state.tableOrders.done.dir'),'desc');assert.equal(location.searchParams.get('dir'),null);
 const before=location.href;const handle=document.querySelector('[data-size="goal"]');handle.getBoundingClientRect=()=>({width:240});
 keypress('ArrowRight',handle);dispatch('keyup',{target:handle,key:'ArrowRight'});assert.equal(location.href,before);
 document.querySelector('[data-done-view="tasks"]').click();await flush();assert.equal(groups().length,0);assert.equal(keys().length,50);assert.equal(keys()[0],'B/z/t59');
 assert.equal(location.searchParams.get('view'),'tasks');assert.equal(location.searchParams.get('page'),'1');assert.equal(location.searchParams.get('sort'),null);assert.equal(run('state.tableOrders.done.sort'),'completed');
 sort('goal').click();await flush();assert.equal(keys()[0],'A/g/t00');
 document.querySelector('[data-done-view="goals"]').click();await flush();assert.equal(goal('B/g').getAttribute('aria-expanded'),'true');
 // Page, search, scope and signal reads retain the in-memory set, even off-page.
 $('next').onclick();await flush();$('prev').onclick();await flush();assert.equal(goal('B/g').getAttribute('aria-expanded'),'true');assert.equal(run('state.tableOrders.done.sort'),'goal');assert.match(requests.at(-1),/sort=goal&dir=asc/);
 $('search').value='keep';$('search').oninput();await flush();assert.equal(goal('B/g').getAttribute('aria-expanded'),'true');
 $('project-filter').value='B';$('project-filter').onchange();await flush();assert.equal(goal('B/g').getAttribute('aria-expanded'),'true');assert.equal(run('state.tableOrders.done.sort'),'');assert.equal(run('state.tableOrders.done.dir'),'','a scope change returns the table to its default order');
 doneRows.find(t=>t.project==='B'&&t.id==='t00').title='Changed during refresh';goal('B/g').querySelector('.full-title').focus();await tick();assert.equal(goal('B/g').getAttribute('aria-expanded'),'true');assert.equal(document.activeElement,goal('B/g'));
 // A slow earlier sort cannot repaint the newer header or rows.
 const old={sort:'task'};slow=old;sort('task').click();await flush();assert.equal(typeof old.release,'function');sort('attempt').click();await flush();old.release();await flush();assert.equal(location.searchParams.get('sort'),null);assert.equal(run('state.tableOrders.done.sort'),'attempt');assert.equal(sort('attempt').closest('th').getAttribute('aria-sort'),'descending');
 // Size deferral consumes the latest view, open keys and order after the drop.
 const el=document.querySelector('[data-size="goal"]');el.getBoundingClientRect=()=>({width:240});el.setPointerCapture=()=>{};el.hasPointerCapture=()=>false;
 dispatch('pointerdown',{target:el,button:0,pointerId:1,clientX:0});await push();assert.equal(run('state.tablePending'),true);
 dispatch('pointerup',{target:el,pointerId:1,clientX:0});await flush();assert.equal(goal('B/g').getAttribute('aria-expanded'),'true');assert.equal(sort('attempt').closest('th').getAttribute('aria-sort'),'descending');
 // Goal options come from the entire searched set, independent of the page and this filter.
 await move('/done?q=keep&view=tasks&page=2');
 assert.equal(document.querySelectorAll('[data-column-filter]').length,1);
 dispatch('pointerdown',{target:document.querySelector('[data-column-filter="goal"]'),button:0});
 document.querySelector('[data-column-filter="goal"]').click();
 let input=document.querySelector('.column-menu input');assert.equal(document.activeElement,input);
 assert.equal(input.getAttribute('role'),'combobox');assert.equal(input.getAttribute('aria-autocomplete'),'list');
 assert.equal(document.querySelector('.column-menu [role="listbox"]').getAttribute('aria-multiselectable'),'true');
 assert.equal(run('state.columnMenu.options.length'),4);
 assert.equal(document.querySelector('[data-column-value="B/g"] small').textContent,'55');
 input.value='bEtA';dispatch('input',{target:input});assert.equal(run('state.columnMenu.options.length'),2);
 keypress('ArrowDown',input);keypress('Enter',input);await flush();
 assert.equal(run('state.page'),1);assert.equal(run('state.browse.total'),55);assert.equal(keys().length,50);
 assert.ok(keys().every(k=>k.startsWith('B/g/')));assert.equal(document.activeElement,input);
 assert.equal(document.querySelector('[data-column-filter]').getAttribute('aria-expanded'),'true');
 assert.match(document.querySelector('[data-column-filter]').getAttribute('aria-label'),/1개 선택/);
 assert.equal(document.querySelector('[data-column-filter]').getAttribute('aria-pressed'),'true');
 assert.deepEqual(new URL(requests.at(-1),location).searchParams.getAll('goal'),['B/g']);assert.equal(location.searchParams.has('goal'),false);
 input.value='Alpha';dispatch('input',{target:input});keypress('ArrowDown',input);keypress(' ',input);await flush();
 assert.equal(run('state.browse.total'),110);assert.match(document.querySelector('[data-column-filter]').getAttribute('aria-label'),/2개 선택/);
 assert.deepEqual(new URL(requests.at(-1),location).searchParams.getAll('goal'),['B/g','A/g']);
 keypress('Escape',input);assert.equal(document.querySelector('.column-menu'),null);assert.equal(document.activeElement,document.querySelector('[data-column-filter]'));
 $('next').onclick();await flush();assert.equal(run('state.page'),2);assert.equal(run('state.browse.total'),110);
 sort('goal').click();await flush();assert.equal(run('state.page'),1);assert.equal(keys()[0],'A/g/t00');
 document.querySelector('.done-table tr[data-task]').click();await flush();$('close-detail').onclick();await flush();assert.equal(run('state.tableOrders.done.filters.goal.size'),2);
 document.querySelector('[data-done-view="goals"]').click();await flush();assert.equal(groups().length,2);assert.equal(run('state.browse.total'),2);
 document.querySelector('[data-column-filter]').click();input=document.querySelector('.column-menu input');
 assert.equal(document.querySelector('[data-column-value="A/g"] small').textContent,'55');
 const removed=doneRows.filter(t=>t.project==='B'&&t.goal==='g');doneRows=doneRows.filter(t=>!removed.includes(t));
 await tick();assert.equal(document.activeElement,input);assert.equal(groups().length,1);
 assert.equal(document.querySelector('[data-column-value="B/g"]').getAttribute('aria-selected'),'true');
 assert.equal(document.querySelector('[data-column-value="B/g"] small').textContent,'0');
 assert.equal(document.querySelector('[data-column-value="B/g"]').classList.contains('zero'),true);
 document.querySelector('[data-column-clear]').click();await flush();assert.equal(run('state.tableOrders.done.filters.goal.size'),0);assert.equal(groups().length,3);
 assert.equal(document.querySelector('[data-column-filter]').getAttribute('aria-pressed'),'false');
 document.body.click();assert.equal(document.querySelector('.column-menu'),null);assert.equal(document.activeElement,document.querySelector('[data-column-filter]'));
 doneRows.push(...removed);
 document.querySelector('[data-column-filter]').click();document.querySelector('[data-column-value="A/g"]').click();await flush();
 document.querySelector('[data-done-view="tasks"]').click();await flush();assert.equal(run('state.browse.total'),55);
 $('search').value='no match';$('search').oninput();await flush();assert.ok($('content').textContent.includes('일치하는 Task가 없습니다.'));
 document.querySelector('[data-column-filter]').click();assert.equal(document.querySelector('[data-column-value="A/g"] small').textContent,'0');
 keypress('Escape',document.activeElement);assert.equal(document.activeElement,document.querySelector('[data-column-filter]'));
 document.querySelector('[data-clear-filter]').click();await flush();assert.equal(run('state.query'),'');assert.equal(run('state.tableOrders.done.filters.goal.size'),0);assert.equal(run('state.browse.total'),226);
 document.querySelector('[data-column-filter]').click();document.querySelector('[data-column-value="B/g"]').click();await flush();
 $('project-filter').value='B';$('project-filter').onchange();await flush();assert.equal(run('state.tableOrders.done.filters.goal.size'),0);
 assert.equal(run('state.tableOrders.done.sort'),'');assert.equal(run('state.tableOrders.done.dir'),'');
 document.querySelector('[data-column-filter]').click();document.querySelector('[data-column-value="B/g"]').click();await flush();
 boot(location.href+'&goal=B%2Fg&sort=goal&dir=asc');await flush();assert.equal(run('state.tableOrders.done.filters.goal.size'),0);assert.equal(run('state.tableOrders.done.sort'),'');assert.equal(run('state.tableOrders.done.dir'),'');assert.equal(location.searchParams.has('goal'),false);
 assert.ok([...storage.keys()].every(key=>!/(sort|filter)/i.test(key)));
 console.log('PASS done Goal filter: whole-set counts, case-insensitive narrowing, multiple source/Goal keys, keyboard/mouse/clear/Esc/outside, empty results, page reset, memory across page/sort/view/detail/SSE, missing selected values and reset on scope/reload; API only, no URL/storage');
 // Direct detail URLs restore list fields but never read obsolete sort/dir; selected off-page Goals are not injected.
 for(const view of ['tasks','goals']) {
  const path='/done?project=A&q=keep&view='+view+'&page=2';
  await move(path);const address=run('taskAddress("B/g/t00")');boot('http://fixture.invalid'+address+'&sort=attempt&dir=asc');await flush();assert.equal(run('state.tableOrders.done.sort'),'');assert.equal(run('state.tableOrders.done.dir'),'');assert.equal(location.searchParams.get('sort'),null);assert.equal(location.searchParams.get('dir'),null);
  assert.equal(run('state.selected'),'B/g/t00');assert.equal(location.searchParams.get('source'),'B');assert.equal(run('state.doneView'),view);
  assert.match($('detail-facts').textContent,/완료.*시도 0.*Commit 0123456789ab.*완료/);
  if(view==='goals'){assert.equal(goal('B/g'),undefined);assert.equal(run('state.doneOpen.has("B/g")'),true);}
  $('expand').onclick();assert.match($('detail-facts').textContent,/Commit 0123456789ab/);
  $('close-detail').onclick();for(const [key,value] of new URL('http://fixture.invalid'+path).searchParams)assert.equal(location.searchParams.get(key),value);
 }
 const direct='/task/g/t00?source=B&from=done&project=B&q=keep&view=goals&sort=goal&dir=asc&page=1';
 boot('http://fixture.invalid'+direct);await flush();assert.equal(goal('B/g').getAttribute('aria-expanded'),'true');
 goal('B/g').click();assert.equal($('detail').hidden,false);assert.equal(goal('B/g').getAttribute('aria-expanded'),'false');await tick();assert.equal(goal('B/g').getAttribute('aria-expanded'),'false');
 $('close-detail').onclick();await move('/done?view=tasks');await back(-1);assert.equal(run('state.doneView'),'goals');await back(1);assert.equal(run('state.doneView'),'tasks');
 await move('/done?view=done');assert.equal(run('state.doneView'),'tasks');assert.equal(location.searchParams.get('view'),'tasks');
 await move('/tasks?view=graph');await move('/done');assert.equal(run('state.doneView'),'goals');assert.equal(keys().length,0);
 await move('/done?view=unknown');assert.equal(run('state.doneView'),'goals');
 doneRows=null;
 console.log('PASS done-views: collapsed Goal pages, multiple independent folds and child adjacency, row/title Enter/Space, title click then consecutive keys and changed-refresh Goal focus; all header directions/aria/numeric order; Task view; page/search/scope/poll persistence; stale sort and sizing deferral; direct/off-page detail, source and full list URL through reload/close/history; old view alias; board preference independence');
}
{
 await move('/tasks?view=status');await flush();
 run('sourceViews.get("B").counts.running=1;sourceViews.get("B").tasks[0].status="running"');
 const before=requests.length, control={contract:1,available:true,generation:2,auto_start:false};
 const view={project:'A',execution:control,goals:[{...goals[0],stopped:true}],tasks:[{...rows[0],execution:{selected:true,active:false,stopping:false,state:'waiting',generation:2}}]};
 run('screenRows('+JSON.stringify({...view,goal_tasks:view.tasks})+')');await flush();
 assert.equal(requests.length,before,'applying a command reply triggered another API read');
 assert.equal(run('state.browse.tasks.find(t=>t.project==="A").execution.selected'),true);
 assert.equal(run('state.browse.tasks.find(t=>t.project==="B").title'),'Beta Task');
 assert.equal(run('state.snapshot.execution.generation'),2);
 assert.equal(run('state.browse.execution.A.generation'),2);
 assert.equal(run('state.browse.counts.running'),1,'contract-0 running Task was counted as waiting');
 assert.equal(document.querySelector('tr[data-task="A/g/t"] [data-action="task-execution"]').dataset.executionAction,'stop');
 await move('/tasks?project=B&view=status');await flush();
 const otherReads=requests.length;
 view.execution.generation=3;view.tasks[0].execution.selected=false;
 run('screenRows('+JSON.stringify({...view,goal_tasks:view.tasks})+')');await flush();
 assert.equal(requests.length,otherReads);assert.equal($('project-filter').value,'B');assert.deepEqual(boardRows(),['B/g/t']);
 assert.equal(run('state.snapshot.execution.generation'),3);
 view.execution.generation=2;view.tasks[0].execution.selected=true;
 run('executionUI().accept("A",'+JSON.stringify(view.execution)+')');
 assert.equal(run('state.snapshot.execution.generation'),3,'late reply regressed the stored state');
 console.log('PASS execution reply application: no re-fetch, updated controls/prerequisites and source isolation after navigation, stale generation rejected');
 const foreign=rows[1], prior={...foreign};
 executionControls={B:{...control,generation:3}};
 foreign.status='running';foreign.execution_control=executionControls.B;
 foreign.execution={selected:false,active:true,stopping:true,state:'stopping',generation:3};
 await move('/tasks?project=B&view=status');await flush();
 let stream=run('projectStreams.get("B")');
 assert.equal(stream.path,'/events?project=B','foreign board has no engine event subscription');
 run('state.projects.push({id:"C",name:"third"});state.browse.execution.C={contract:1,generation:0};state.project="";syncPolling()');
 assert.equal(run('projectStreams.get("B")'),run('projectStreams.get("C")'),'visible sources consumed separate permanent browser connections');
 assert.equal(run('projectStreams.get("B").path'),'/events?project=B%2CC');
 run('state.projects=state.projects.filter(p=>p.id!=="C");delete state.browse.execution.C;state.project="B";syncPolling()');
 stream=run('projectStreams.get("B")');
 foreign.status='paused';foreign.execution={...foreign.execution,active:false,stopping:false,state:'paused'};
 await stream.handlers.rows({data:JSON.stringify({project:'B',tasks:[foreign],goal_tasks:[foreign],counts:counts()})});await flush();
 assert.match($('content').textContent,/일시정지/);
 assert.equal(document.querySelector('tr[data-task="B/g/t"] [data-action="task-execution"]').hasAttribute('disabled'),false);
 document.hidden=true;dispatch('visibilitychange',{});assert.equal(stream.closed,true);
 document.hidden=false;dispatch('visibilitychange',{});await flush();
 const visible=run('projectStreams.get("B")');assert.notEqual(visible,stream);
 await move('/tasks?project=A&view=status');await flush();assert.equal(visible.closed,true);
 await move('/task/g/t?source=B&from=tasks&project=A&view=status');await flush();
 const detail=run('projectStreams.get("B")');assert.ok(detail,'foreign detail under an own-project filter lost its stream');
 $('close-detail').onclick();assert.equal(detail.closed,true,'closed detail retained its engine connection');
 for(const key of Object.keys(foreign))delete foreign[key];Object.assign(foreign,prior);executionControls={};
 console.log('PASS foreign execution SSE: completion from engine event; only visible sources/detail subscribed; hidden, source navigation and detail close release connections');
 // A clicked Task button keeps its place and label until the row that draws it reaches the reply.
 rows[0].execution={selected:false,active:false,stopping:false,state:'unselected',generation:2};
 executionControls.A={contract:1,available:true,generation:2,auto_start:false};
 await move('/tasks?project=A&view=status');await flush();
 const originalFetch=globalThis.fetch;let releaseReply,replyBody=null,sentPath='';
 globalThis.fetch=async(path)=>{sentPath=path;await new Promise(resolve=>{releaseReply=resolve;});return {ok:true,status:200,json:async()=>structuredClone(replyBody)};};
 const waitingTask=()=>{
  const cell=$('#board tr[data-task="A/g/t"] .task-execution');
  assert.ok(cell,'missing Task button cell');assert.equal(cell.querySelector('small'),null,'a waiting button pushed its neighbours');
  const b=cell.querySelector('[data-action="task-execution"]');
  assert.equal(b.dataset.executionAction,'start','the button left its clicked action while waiting');
  assert.equal(b.dataset.icon,'spinner');assert.ok(b.querySelector('svg[data-icon="spinner"]'));
  assert.ok(b.hasAttribute('disabled'));assert.equal(b.getAttribute('aria-busy'),'true');
  assert.equal(b.getAttribute('aria-label').split(' · ').at(-1),'시작 요청 중…');
 };
 try {
  assert.equal($('#board tr[data-task="A/g/t"] [data-action="task-execution"]').dataset.executionAction,'start');
  $('#board tr[data-task="A/g/t"] [data-action="task-execution"]').click();await flush();
  assert.equal(new URL(sentPath,'http://fixture.invalid').pathname,'/execution');
  waitingTask();
  replyBody={project:'A',generation:3,accepted:true,control:{contract:1,generation:3,available:true}};
  releaseReply();await flush();
  waitingTask();
  const stale=[{...rows[0],execution:{selected:false,active:false,stopping:false,state:'unselected',generation:2}}];
  run('screenRows('+JSON.stringify({project:'A',execution:{contract:1,available:true,generation:3,auto_start:false},counts:counts(),tasks:stale,goal_tasks:stale})+')');await flush();
  waitingTask();
  const reached=[{...rows[0],execution:{selected:true,active:false,stopping:false,state:'waiting',generation:3}}];
  run('screenRows('+JSON.stringify({project:'A',execution:{contract:1,available:true,generation:3,auto_start:false},counts:counts(),tasks:reached,goal_tasks:reached})+')');await flush();
  const selected=$('#board tr[data-task="A/g/t"] [data-action="task-execution"]');
  assert.equal(selected.dataset.executionAction,'stop');assert.equal(selected.hasAttribute('disabled'),false);assert.equal(selected.getAttribute('aria-busy'),null);
 } finally {globalThis.fetch=originalFetch;}
 // The labelled form keeps the clicked label; the accessible name says the request is in flight.
 const labelRoot=document.createElement('div');
 labelRoot.innerHTML=V.taskExecution({...rows[0],execution_control:{...executionControls.A},execution_busy:true,execution_pending:'stop'});
 const labelled=labelRoot.querySelector('[data-action="task-execution"]');
 assert.equal(labelled.textContent,'일시정지');assert.equal(labelled.getAttribute('data-app-label'),'일시정지');
 assert.equal(labelled.getAttribute('aria-label').split(' · ').at(-1),'일시정지 요청 중…');
 assert.equal(labelRoot.querySelector('small'),null);
 // Goal/project pairs keep their original text too, and only the clicked action is busy.
 const bulk={execution_control:{contract:1,available:true,generation:3,auto_start:false},execution_scope:'goal',execution_key:'A/g/@goal',execution_name:'Alpha · G-1',execution_busy:true,execution_pending:'stop'};
 for(const [auto,compact] of [[false,false],[false,true]]) {
  labelRoot.innerHTML=V.bulkExecution(bulk,auto,compact);
  for(const [action,text] of [['start','전체 시작'],['stop','전체 일시정지']]) {
   const b=labelRoot.querySelector(`[data-execution-action="${action}"]`);
   assert.equal(b.getAttribute('data-app-label'),text,'a bulk request replaced its label');
   if(compact){assert.equal(b.textContent,'');assert.equal(b.dataset.icon,action==='stop'?'spinner':'playall');}
   else assert.equal(b.textContent,text);
   if(action==='stop'){assert.equal(b.getAttribute('aria-busy'),'true');assert.equal(b.getAttribute('aria-label').split(' · ').at(-1),'전체 일시정지 요청 중…');}
   else assert.equal(b.getAttribute('aria-busy'),null);
  }
 }
 delete rows[0].execution;executionControls={};
 console.log('PASS Task button waiting: clicked action, disabled, aria-busy and spinner with no side note before and after the reply, stop once the row reaches it; the label form keeps its text and names the request');
 boot('http://fixture.invalid/tasks');await flush();
}
// Reuse only the isolated DOM/API setup for the graph contract scenarios.


}
if(process.argv[2]!=='rows')await checkNavigationAndDetail();
async function checkNavigationAndDetail() {
 boot('http://fixture.invalid/tasks');
 const link=document.createElement('a');link.href='/projects';document.body.append(link);
 let prevented=false;
 dispatch('click',{target:link,button:0,preventDefault(){prevented=true;}});
 assert.equal(prevented,false,'first snapshot must precede link interception');
 const serial=run('state.serial');
 run("history.pushState(null,'','/projects')");await windowHandlers.popstate();
 assert.equal(run('state.serial'),serial);await flush();assert.equal(document.body.dataset.screen,'projects');
 for(const extra of [{ctrlKey:true},{shiftKey:true},{metaKey:true},{altKey:true},{button:1},{target:'_blank'},{origin:'https://other.invalid'}]) {
  link.href=(extra.origin||location.origin)+'/tasks';if(extra.target)link.setAttribute('target',extra.target);
  prevented=false;const before=location.href;
  dispatch('click',{button:0,...extra,target:link,preventDefault(){prevented=true;}});
  await flush();assert.equal(prevented,false);assert.equal(location.href,before);
  link.removeAttribute('target');
 }
 link.href='/tasks?view=status';prevented=false;
 const before=requests.length;
 dispatch('click',{target:link,button:0,preventDefault(){prevented=true;}});await flush();
 assert.equal(prevented,true);assert.equal(location.pathname,'/tasks');assert.ok($('board'));
 await move('/projects');await move('/done');await move('/tasks');
 assert.ok(!requests.slice(before).some(p=>/^\/api\/(snapshot|quotas)(\?|$)/.test(p)),'navigation re-read snapshot/quotas');link.remove();
 // Replies from an abandoned screen cannot replace the new board.
 for(const [path,api,data] of [
  ['/done?view=tasks','/api/project-done',{projects,view:'tasks',rows:[],groups:[],page:1,total:0,counts:counts()}],
  ['/usage','/api/usage',{rows:[],total:{uncached:1,input:2,output:3,runs:1}}]]) {
  let release;apiOverrides.set(api,new Promise(r=>release=r));
  const reading=run('navigate('+JSON.stringify(path)+')');await flush();
  await run("navigate('/tasks?view=status')");await flush();const board=$('board');release(data);await reading;await flush();
  assert.equal($('board'),board,'abandoned '+path+' painted a late reply');apiOverrides.delete(api);
 }
 // Same done-row output path as the removed markup assertion, with hostile title/id.
 const done=document.createElement('div');
 const hostile='"<img src=x onerror=bad()> javascript:bad() &';
 const task={...rows[0],title:hostile,id:hostile,status:'done'};
 done.innerHTML=V.doneTable({view:'tasks',rows:[task],groups:[],page:1,total:1});
 const doneRow=done.querySelector('tr[data-task]');
 assert.equal(doneRow.getAttribute('role'),'button');assert.equal(doneRow.getAttribute('tabindex'),'0');
 assert.equal(doneRow.dataset.task,'A/g/'+hostile);assert.ok(doneRow.textContent.includes(hostile));
 assert.equal(doneRow.querySelector('img,a,[onerror]'),null);
 // Real detail opening, persistent compose setting, and streamed updates.
 await move('/task/g/t');
 const compose=$('task-compose');compose.open=true;
 for(const fn of compose.handlers.toggle||[])fn();assert.equal(storage.get('compose'),'true');
 $('close-detail').onclick();await move('/task/g/t');assert.equal($('task-compose').open,true,'compose setting was not remembered');
 $('close-detail').onclick();storage.set('compose','false');
 const prior={...rows[0]};Object.assign(rows[0],{status:'blocked',blocked_reason:'needs_input: answer'});
 await move('/task/g/t');assert.equal($('task-compose').open,true,'answerable task opens compose');
 const kept=$('task-compose'),message=$('task-message');message.value='unsent text';kept.open=false;
 rows[0].title='Streamed title';await push();
 assert.equal($('task-compose'),kept);assert.equal($('task-message'),message);assert.equal(message.value,'unsent text');assert.equal(kept.open,false);
 Object.assign(rows[0],prior);
 // Structured log updates keep expanded event nodes, rather than only their text.
 const log=[{run:901,header:'run 901 g/t/a1/implement-r1 [succeeded]',events:[{seq:1,kind:'note',label:'메모',at:'2026-01-02T03:04:05Z',text:'expand me',more:true}]}];
 apiOverrides.set('/api/log/g/t',log);await run('loadLog()');
 const section=$('log-run-901'),line=section.querySelector('.event'),time=line.querySelector('time');
 assert.match(time.textContent,/^\d{2}:\d{2}:\d{2}$/);assert.equal(time.getAttribute('title'),V.stamp(log[0].events[0].at));
 apiOverrides.set('/api/log/g/t',{kind:'note',text:'expanded body'});
 run('toggleEventDetail(document.querySelector("#log-run-901 .event"))');await flush();
 apiOverrides.set('/api/log/g/t',log);
 const expanded=line.querySelector('.event-detail');assert.match(expanded.textContent,/expanded body/);
 log[0].events.push({seq:2,kind:'note',label:'메모',at:hostile,text:'new event'});
 await run('loadLog()');
 const invalidTime=section.querySelectorAll('time')[1];assert.equal(invalidTime.getAttribute('title'),'—');assert.equal(invalidTime.textContent,'—');assert.equal(invalidTime.querySelector('img,a,[onerror]'),null);
 assert.equal($('log-run-901'),section);assert.equal(section.querySelector('.event'),line);assert.equal(line.querySelector('.event-detail'),expanded);assert.equal(line.getAttribute('aria-expanded'),'true');assert.equal(expanded.hidden,false);
 apiOverrides.delete('/api/log/g/t');boot('http://fixture.invalid/tasks');await flush();
 console.log('PASS navigation guards, pre-base popstate, no snapshot/quota reads; done-row role/escaping; compose storage/answer/SSE identity; expanded log identity and clock/title');
}
export {boot,run,flush,move,dispatch,$,document,requests,rows,goals,projects,executionControls,baseFor,push,timers,V,apiOverrides,writes,mediaDefaults,mediaChange,viewport,viewportEvent,back};

// Board/detail/log checks use the complete controller, not extracted functions.
async function checkDetail() {
 const prior=structuredClone(rows[0]),g=structuredClone(goals[0]);
 const hostile='<script>bad</script> " onmouseover="bad';
 Object.assign(rows[0],{brief:{why:hostile,what:hostile,how:hostile},before:['before'],after:['after'],related:[{...rows[0],id:'before',seq:8},{...rows[0],id:'after',seq:9}]});
 run("detailTab('log');$('raw').setAttribute('aria-pressed','false')");goals[0].design='';goals[0].spec='**Goal spec fallback**';goals[0].tasks=[{...rows[0],status:'done'},{...rows[0],id:'later',seq:2,status:'ready'}];
 await move('/task/g/t');
 const input=$('task-message');input.value='draft untouched';input.selectionStart=2;input.selectionEnd=7;input.focus();
 rows[0].status='running';rows[0].stage='goal_review';
 await run('refreshTask(state.serial)');
 assert.equal($('task-message'),input);assert.equal(input.value,'draft untouched');assert.equal(input.selectionStart,2);assert.equal(input.selectionEnd,7);
 assert.equal(document.querySelector('#task-compose [data-action="tell"]').hidden,true);
 // The stage is represented in the run table (detailFacts deliberately shows status only).
 rows[0].runs=[{id:99,stage:'goal_review',status:'running',round:1}];await run('refreshTask(state.serial)');
 const taskTab=document.querySelector('[data-detail-tab="task"]');taskTab.click();await flush();
 assert.equal(storage.get('detailTab'),'task');assert.equal(taskTab.getAttribute('aria-selected'),'true');assert.equal($('raw').hidden,true);
 const overview=$('overview-data');assert.deepEqual(overview.querySelectorAll('.task-brief tbody th').map(n=>n.textContent),['왜','무엇을','어떻게','누가','언제','어디서']);
 for(const cell of overview.querySelectorAll('.task-brief td').slice(0,3)){assert.equal(cell.textContent,hostile);assert.equal(cell.querySelector('script'),null);assert.equal(cell.querySelector('[onmouseover]'),null);}
 assert.match(overview.textContent,/theora\/g\/t\/a0/);assert.match(overview.textContent,/Goal 리뷰/);
 assert.deepEqual(overview.querySelectorAll('[data-task]').map(n=>n.dataset.task),['A/g/before','A/g/after']);
 assert.equal(overview.querySelector('[data-action="goal-close"]'),null);
 for(const goal of [{summary:'Summary fallback'},{title:'Title fallback'},{}]) {
  const root=new Element();root.innerHTML=V.taskOverviewData({...rows[0],brief:null},goal);
  assert.equal(root.querySelectorAll('.task-brief td')[0].textContent,goal.summary||goal.title||rows[0].goal_title);
  assert.equal(root.querySelectorAll('.task-brief td')[1].textContent,rows[0].title);
  assert.equal(root.querySelectorAll('.task-brief td')[2].textContent,'spec 원문 참고');
 }
 // Escaping on detail slugs, related links, Goal checklist/issue URL and done rows.
 const escaped=new Element(),odd={...rows[0],id:hostile,goal:hostile,title:hostile,goal_title:hostile,spec:hostile,touches:[hostile],merged_commit:hostile,before:[hostile],after:[],related:[]};
 for(const markup of [V.taskOverviewData(odd,{}),V.detailFacts(odd),V.taskRow(odd,[odd]),V.goalTaskRow(odd,[odd]),V.doneTable({view:'tasks',rows:[odd],groups:[],page:1,total:1})]) {
  escaped.innerHTML=markup;assert.equal(escaped.querySelector('script'),null);assert.equal(escaped.querySelector('[onmouseover]'),null);assert.ok(escaped.textContent.includes(hostile));
 }
 for(const url of ['https://example.invalid/?q=" onmouseover="bad','javascript:bad','data:text/html,bad']) {
  escaped.innerHTML=V.goalOverview({...goals[0],title:hostile,summary:hostile,issue:1,tasks:[odd]},'',url);
  assert.equal(escaped.querySelector('script'),null);assert.equal(escaped.querySelector('[onmouseover]'),null);
  const link=escaped.querySelector('a');assert.equal(!!link,url.startsWith('https:'));if(link){assert.equal(link.getAttribute('href'),url);assert.equal(link.getAttribute('rel'),'noopener noreferrer');}
 }
 escaped.innerHTML=V.doneTable({view:'tasks',rows:[odd],groups:[],page:1,total:1});assert.equal(escaped.querySelector('tr[data-task]').getAttribute('role'),'button');
 escaped.innerHTML=V.taskOverviewData({...rows[0],brief:Object.fromEntries(['why','what','how'].map(key=>[key,hostile+' [unsafe](javascript:bad)']))},{});
 for(const cell of escaped.querySelectorAll('.task-brief td').slice(0,3)){assert.equal(cell.querySelector('a'),null);assert.equal(cell.querySelector('script'),null);assert.ok(cell.textContent.includes(hostile));}
 const start=requests.filter(p=>p.startsWith('/api/goal/g?')).length;
 document.querySelector('[data-detail-tab="goal"]').click();await flush();
 const goalTab=$('detail-goal');assert.ok(goalTab.querySelector('[data-action="goal-close"]'));assert.match(goalTab.textContent,/\[x\].*\[ \]/);assert.match(goalTab.textContent,/Goal spec fallback/);
 assert.equal(goalTab.querySelector('li.selected').dataset.task,'A/g/t');
 document.querySelector('[data-detail-tab="task"]').click();document.querySelector('[data-detail-tab="goal"]').click();await flush();
 assert.equal(requests.filter(p=>p.startsWith('/api/goal/g?')).length,start+1);
 await $('log-copy').onclick();assert.equal(context.copied,goalTab.textContent);
 document.querySelector('[data-detail-tab="log"]').click();assert.equal($('raw').hidden,false);assert.equal($('raw').getAttribute('aria-label'),'원본 보기');
 $('raw').click();await flush();assert.equal($('raw').getAttribute('aria-pressed'),'true');$('raw').click();await flush();assert.equal($('raw').getAttribute('aria-pressed'),'false');
 boot(location.href);await flush();assert.equal(run('state.detailTab'),'log');
 // Contract 0 stopped Goal controls, chips and pending labels remain observable.
 goals[0].stopped=true;rows[0].status='ready';rows[0].goal_stopped=true;
 await move('/tasks?project=A&view=goals');assert.match($('goal-board').textContent,/종료됨/);
 const fold=document.querySelector('[data-goal-group="A/g"]');assert.equal(fold.getAttribute('aria-expanded'),'true');fold.click();assert.equal(document.querySelector('[data-goal-group="A/g"]').getAttribute('aria-expanded'),'false');
 const group=document.querySelector('[data-goal-group="A/g"]');group.click();
 assert.equal(document.querySelector('[aria-label="보드 보기"]').getAttribute('aria-label'),'보드 보기');
 const original=context.fetch;let release;
 context.fetch=async(path,options)=>new URL(path,location).pathname==='/run/goal'?new Promise(resolve=>{release=()=>resolve(response({}));}):original(path,options);
 for(const [action,label,stopped] of [['goal-start','시작 중…',true],['goal-stop','종료 중…',false]]) {
  goals[0].stopped=stopped;await push();document.querySelector('[data-action="'+action+'"]').click();await flush();
  let pending=document.querySelector('[data-action="'+action+'"]');assert.equal(pending.getAttribute('aria-busy'),'true');assert.ok(pending.hasAttribute('disabled'));assert.equal(pending.dataset.appLabel,label);
  await run('goalBoard()');assert.equal(document.querySelector('[data-action="'+action+'"]').getAttribute('aria-busy'),'true');release();await flush();assert.equal(run('state.goalPending'),null);
 }
 context.fetch=original;goals[0].stopped=true;await push();
 const root=new Element();root.innerHTML=V.taskRow(rows[0],rows);assert.match(root.textContent,/Goal 종료됨 · Goal을 시작하면 진행/);
 await move('/tasks?project=A&view=graph');assert.match(document.querySelector('.graph-label').textContent,/종료됨/);
 const node=document.querySelector('.graph-node');assert.equal(node.getAttribute('role'),'button');assert.equal(node.getAttribute('aria-pressed'),'false');
 node.click();await flush();assert.equal(node.getAttribute('aria-pressed'),'true');
 for(const key of Object.keys(rows[0]))delete rows[0][key];Object.assign(rows[0],prior);for(const key of Object.keys(goals[0]))delete goals[0][key];Object.assign(goals[0],g);storage.set('detailTab','log');
 console.log('PASS detail: tab storage/ARIA, Goal single read/checklist/spec, brief escaping/fallback/order/links, copy/raw toggle, stable draft, review tell hidden; contract 0 stopped/pending/fold/graph states');
}
async function checkInbox() {
 const hostile='<img src=x onerror="bad"> "';
 const argv=JSON.stringify(['curl','a  b','a\nb',hostile]),reason='first\n'+hostile+'\nthird\nfourth';
 snapshot.inbox=[{kind:'run_request',key:'run-key',goal:'g',task:'t',seq:7,title:'🔧 명령 승인 T-1 | Alpha Task',argv,text:reason},{kind:'decision',key:'decision-key',goal:'g',task:'t',seq:1,task_title:'Alpha Task',title:'🧭 Maestro 결정',text:'설계대로 경로 추가\nsecond'},{kind:'retro',key:'retro-key',id:'retro-id',text:hostile}];
 await move('/tasks');await push();$('bell').click();
 assert.equal($('inbox').hidden,false);assert.equal($('bell').getAttribute('aria-expanded'),'true');assert.match($('inbox').textContent,/T-1 \| Alpha Task/);
 document.querySelector('.inbox-head').click();assert.equal($('inbox').hidden,false);
 assert.deepEqual(document.querySelectorAll('#inbox .source-text').map(n=>n.textContent),[argv,reason]);assert.equal(document.querySelector('#inbox img'),null);
 assert.match($('inbox').textContent,/조율자 결정/);assert.match($('inbox').textContent,/설계대로 경로 추가/);assert.match($('inbox').textContent,/자가개선/);assert.doesNotMatch($('inbox').textContent,/🧭 Maestro 결정/);
 for(const approve of document.querySelectorAll('[data-action="approve-command"]').keys()) {
  const button=document.querySelectorAll('[data-action="approve-command"]')[approve];
  button.click();await flush();assert.equal(writes.at(-1).url.pathname,'/task/approve_run');assert.deepEqual(JSON.parse(writes.at(-1).options.body),{goal:'g',task:'t',seq:7,approve:!!approve});
 }
 const inboxRows=[...snapshot.inbox],buttons=()=>document.querySelectorAll('#inbox [data-action="inbox-dismiss"]');
 const keys=()=>buttons().map(b=>b.dataset.key),focused=()=>document.activeElement?.isConnected?document.activeElement.dataset.key:null;
 let release,reject;
 apiOverrides.set('/inbox/dismiss',new Promise(resolve=>release=resolve));
 const before=requests.length;
 run('state.writeBusy=true'); // Dismiss must also work during an unrelated write.
 const dismiss=buttons()[0];assert.equal(dismiss.getAttribute('aria-label'),'알림 지우기');dismiss.focus();dismiss.click();
 assert.deepEqual(keys(),['decision-key','retro-key']);assert.equal($('inbox-count').textContent,'2');assert.equal(focused(),'decision-key');
 assert.equal($('inbox').hidden,false);assert.equal(requests.length,before+1);
 // Force a same-snapshot SSE paint while the request is still waiting.
 await eventStream.handlers.rows({data:JSON.stringify({project:'A',inbox:snapshot.inbox})});await flush();
 assert.deepEqual(keys(),['decision-key','retro-key']);assert.equal(focused(),'decision-key');
 apiOverrides.set('/inbox/dismiss',new Promise((_resolve,no)=>reject=no));
 buttons()[0].click();
 assert.deepEqual(keys(),['retro-key']);assert.equal($('inbox-count').textContent,'1');assert.equal(focused(),'retro-key');
 assert.equal(requests.length,before+2,'second dismiss must start before the first reply');
 assert.ok(requests.slice(before).every(p=>new URL(p,location).pathname==='/inbox/dismiss'));
 release({});await flush();
 assert.deepEqual(keys(),['retro-key']);assert.equal(run('state.writeBusy'),true,'dismiss changed another write lock');
 reject(new Error('dismiss unavailable'));await flush();
 assert.deepEqual(keys(),['decision-key','retro-key']);assert.equal($('inbox-count').textContent,'2');assert.equal(focused(),'retro-key');
 assert.match($('toasts').textContent,/dismiss unavailable/);
 assert.equal(requests.length,before+2,'dismiss must not refresh the screen');
 apiOverrides.delete('/inbox/dismiss');run('state.writeBusy=false');
 document.querySelector('[data-action="inbox-dismiss-all"]').click();
 assert.deepEqual(keys(),[]);assert.equal($('inbox-count').textContent,'0');assert.equal(document.activeElement,$('bell'));
 await flush();assert.deepEqual(JSON.parse(writes.at(-1).options.body),{keys:['decision-key','retro-key']});
 assert.equal(requests.length,before+3);
 snapshot.inbox=[];await push(); // A reflected snapshot forgets the local hidden keys.
 snapshot.inbox=inboxRows.slice(0,2);await push();assert.deepEqual(keys(),['run-key','decision-key']);
 buttons()[1].focus();buttons()[1].click();assert.equal(focused(),'run-key');
 buttons()[0].click();assert.equal(document.activeElement,$('bell'));await flush();
 console.log('PASS inbox dismiss: immediate rows/counts before replies, independent writes, same-snapshot SSE focus, failure rollback/toast, visible-only all, next/previous/bell focus and hidden-key cleanup without refresh');
 // Link filtering and escaping on exactly the inbox URL output path.
 for(const url of ['https://example.invalid/?q=" onclick="bad','http://example.invalid/','javascript:alert(1)','data:text/html,bad']) {
  snapshot.inbox=[{key:'url',kind:'push_failed',title:hostile,text:hostile,url}];await push();
  const link=document.querySelector('#inbox a');assert.equal(!!link,/^https?:/.test(url));
  if(link){assert.equal(link.getAttribute('href'),url);assert.equal(link.getAttribute('rel'),'noopener noreferrer');assert.equal(link.hasAttribute('onclick'),false);}
  assert.equal(document.querySelector('#inbox img'),null);assert.ok($('inbox').textContent.includes(hostile));
 }
 snapshot.inbox=[{key:'auth',kind:'auth_paused'}];await push();assert.equal(document.querySelector('#inbox a').getAttribute('href'),'/settings/accounts');
 snapshot.inbox=[];await push();assert.match($('inbox').textContent,/볼 것이 없습니다/);
 $('content').click();assert.equal($('inbox').hidden,true);assert.equal($('bell').getAttribute('aria-expanded'),'false');
 $('bell').click();assert.equal($('inbox').hidden,false);assert.equal($('bell').getAttribute('aria-expanded'),'true');
 $('bell').click();assert.equal($('inbox').hidden,true);assert.equal($('bell').getAttribute('aria-expanded'),'false');
 $('bell').click();$('content').focus();let prevented=false;
 dispatch('keydown',{target:$('content'),key:'Escape',preventDefault(){prevented=true;}});
 assert.equal($('inbox').hidden,true);assert.equal($('bell').getAttribute('aria-expanded'),'false');assert.equal(document.activeElement,$('bell'));assert.equal(prevented,true);
 $('content').focus();prevented=false;
 dispatch('keydown',{target:$('content'),key:'Escape',preventDefault(){prevented=true;}});
 assert.equal(prevented,false);assert.equal(document.activeElement,$('content'));
 console.log('PASS inbox: labels, literal argv/reason, decision/retro, approve/deny payloads, single/all dismiss, empty state, auth route and hostile URL/body filtering; inside stays open, outside/bell/Escape close with ARIA, Escape focus/default only while open');
}
async function checkLog() {
 const event=(seq,kind,extra={})=>({seq,kind,at:'2026-01-01T00:00:02Z',text:'event '+seq,...extra});
 const section=(id,events=[],extra={})=>({run:id,header:'run '+id+' g/t/a1/implement-r1 [running]',open:true,model:'',events,gates:[],...extra});
 let batch=[section(11,[event(1,'model_request',{model:'m',effort:'high',at:'2026-01-01T00:00:00Z'})],{gates:[section(12,[],{model:'server/only'})]})];
 let slowBody=null;
 const bodies=new Map([[3,{kind:'tool_call',text:'literal',diff:{path:'a<"',old:'old<script>\n',new:'new"\n'}}],[2,{kind:'model_response',text:'response body'}],[4,{kind:'tool_result',format:'text',text:'result body'}],[8,{kind:'tool_result',format:'text',text:'8: file contents'}],[23,{kind:'model_response',format:'markdown',text:'**x**'}]]);
 // Extend the API boundary by query, keeping all controller code unmodified.
 const original=context.fetch;context.fetch=async(path,options)=>{
  const url=new URL(path,location);
  if(url.pathname==='/api/log/g/t'){
   requests.push(url.pathname+url.search);
   const seq=Number(url.searchParams.get('event'));
   if(slowBody?.seq===seq){const slot=slowBody;slowBody=null;await new Promise(resolve=>slot.release=resolve);return response({format:'text',text:'late old body'});}
   return response(url.searchParams.has('event')?bodies.get(seq)||{kind:'note',format:'text',text:'body'}:batch);
  }
  return original(path,options);
 };
 await move('/task/g/t');const parent=$('log-run-11'),nested=$('log-run-12');
 assert.ok(parent.classList.contains('run-open'));assert.equal(parent.querySelectorAll('.event').length,0);assert.equal(nested.parent,parent);assert.ok(nested.querySelector('.run-nested-heading'));assert.equal(nested.querySelector('.run-model').textContent,' · server/only');assert.equal(parent.firstChild.querySelector('.run-model'),null);
 assert.ok(parent.children.indexOf(parent.querySelector('.event-waiting'))<parent.children.indexOf(nested));
 batch=[section(11,[event(2,'model_response',{model:'m',calls:1,usage:'10 tokens',usage_title:'ten'})],{model:'provider/m',gates:[section(12)]})];
 await run('loadLog()');assert.equal(parent.querySelectorAll(':scope>.event').length,0);
 batch=[section(11,[event(3,'tool_call',{label:'edit_file',call:'c',path:'<script>bad</script> \"',removed:1,added:1,more:true})],{gates:[section(12)]})];
 await run('loadLog()');const line=parent.querySelector('.event');assert.equal(line.querySelector('.event-line').parent,line);assert.equal(line.querySelector('.event-line').children.length,4);
 assert.equal(line.getAttribute('role'),'button');assert.equal(line.getAttribute('aria-expanded'),'false');assert.equal(parent.children.indexOf(line)<parent.children.indexOf(nested),true);
 assert.equal(line.querySelector('.event-usage').textContent,'10 tokens · 2초');assert.equal(line.querySelector('.event-usage').title,'ten');
 assert.equal(line.querySelector('.diff-del').textContent,'−1');assert.equal(line.querySelector('.diff-add').textContent,'+1');assert.equal(line.querySelector('script'),null);assert.ok(line.textContent.includes('<script>bad</script> \"'));
 line.onkeydown({target:line,key:'Enter',preventDefault(){}});await flush();assert.equal(line.getAttribute('aria-expanded'),'true');
 assert.equal(line.querySelector('.diff-del-line').textContent,'- old<script>\n');assert.equal(line.querySelector('.diff-add-line').textContent,'+ new"\n');assert.equal(line.querySelector('script'),null);
 assert.ok(requests.some(p=>p.endsWith('&event=3')));assert.ok(!requests.some(p=>p.endsWith('&event=2')));assert.ok(!requests.some(p=>p.endsWith('&event=1')));
 const body=line.querySelector('[data-seq="3"]'),before=requests.length;
 batch=[section(11,[event(4,'tool_result',{call:'c',tone:'error',result:'exit 1',more:true})],{gates:[section(12)]})];await run('loadLog()');await flush();
 assert.equal(parent.querySelector('.event'),line);assert.equal(line.querySelector('.kind-chip').className,'kind-chip kind-error');assert.equal(line.querySelector('.event-result').dataset.tone,'error');
 assert.equal(line.querySelector('[data-seq="4"]'),body);assert.equal(requests.slice(before).filter(p=>p.includes('&event=')).length,1);assert.equal(line.querySelector('.event-detail').children.length,1);assert.equal(line.querySelector('.event-detail').textContent,'result body');
 line.onkeydown({target:line,key:' ',preventDefault(){}});assert.equal(line.getAttribute('aria-expanded'),'false');line.onclick({target:line});await flush();assert.equal(line.getAttribute('aria-expanded'),'true');
 assert.equal(requests.slice(before).filter(p=>p.includes('&event=')).length,1,'reopened seq bodies must be reused');
 // Parent notes and waiting stay ahead of one nested section on duplicate reads.
 batch=[section(11,[event(5,'note'),event(6,'note',{design_stream:true}),event(7,'tool_call',{label:'read_file',more:true}),event(8,'tool_result',{result:'ok',tone:'ok'})],{gates:[section(12)]})];
 await run('loadLog()');await run('loadLog()');assert.equal($('log-run-11'),parent);assert.equal($('log-run-12'),nested);assert.equal(parent.querySelectorAll('.run-nested').length,1);
 assert.equal(run('state.after'),8);assert.equal(parent.querySelectorAll(':scope>.event').length,3);assert.equal(parent.querySelectorAll(':scope>.event')[2].querySelector('.event-result').textContent,'ok');
 const readLine=parent.querySelectorAll(':scope>.event')[2],readStart=requests.length;
 readLine.click();await flush();assert.equal(readLine.querySelector('.event-detail pre').textContent,'8: file contents');
 assert.deepEqual(requests.slice(readStart).filter(p=>p.includes('&event=')).map(p=>new URL(p,location).searchParams.get('event')),['8']);
 const shown=readLine.querySelector('pre');await move('/task/g/t?source=A&q=log');await flush();
 assert.equal(readLine.querySelector('pre'),shown,'same chosen body is not redrawn after address changes');
 assert.equal(line.querySelector('.event-detail').textContent,'result body');
 assert.deepEqual(requests.slice(readStart).filter(p=>p.includes('&event=')).map(p=>new URL(p,location).searchParams.get('event')),['8']);
 batch=[section(13,[event(9,'note')]),section(11,[event(10,'model_request',{model:'m',effort:'high'}),event(11,'model_response',{model:'new-model',calls:1,usage:'pending'}),event(12,'tool_call',{label:'run',text:'call',more:true})],{model:'provider/new-model',open:false,gates:[section(12,[event(13,'note',{more:true})],{open:false})]})];
 await run('loadLog()');assert.equal($('detail-log').children[0],parent);assert.equal(parent.classList.contains('run-open'),false);assert.equal(parent.querySelector('.event-waiting'),null);
 assert.match(parent.querySelector('.run-model').textContent,/new-model · high/);assert.match(parent.textContent,/전환m · new-model/);assert.equal(parent.querySelectorAll('.event-usage').length,2,'closed run must attach pending usage after events');
 await run('loadLog()');assert.match(parent.querySelector('.run-model').textContent,/new-model/);
 // A run-address entry overrides stored Task/raw tabs and expands the nested run.
 storage.set('detailTab','task');await move('/task/g/t?source=A&run=12');assert.equal(run('state.detailTab'),'log');assert.equal($('raw').getAttribute('aria-pressed'),'false');assert.equal($('log-run-12').scrollOptions.block,'center');assert.equal($('log-run-12').querySelector('.event').getAttribute('aria-expanded'),'true');await flush();assert.ok(requests.some(p=>p.endsWith('&event=13')));
 const focused=$('log-run-12');
 batch=[section(21,[event(20,'model_request',{at:'2026-01-01T00:00:00Z',model:'a'}),event(21,'model_response',{calls:2,model:'a',usage:'first'}),event(22,'model_request',{model:'b'}),event(23,'model_response',{calls:0,model:'b',usage:'second',message:'said'}),event(24,'model_request',{model:'b'}),event(25,'model_response',{calls:0,model:'b'})],{open:false})];
 await run('loadLog()');const pending=$('log-run-21');assert.match(pending.textContent,/\(호출 2개\)/);assert.match(pending.textContent,/said/);assert.match(pending.textContent,/\(빈 응답\)/);assert.equal(pending.querySelectorAll('.event-usage').length,3);assert.equal(pending.querySelector('.event-waiting'),null);
 // A flushed model row opens only its response, not either request.
 const first=pending.querySelector('.event');first.onclick({target:first});await flush();assert.ok(!requests.some(p=>p.endsWith('&event=20')));assert.ok(requests.some(p=>p.endsWith('&event=21')));assert.equal($('log-run-12'),focused);
 const modelLine=pending.querySelectorAll('.event').find(n=>n.querySelector('.event-text').textContent==='said');
 const delay={seq:23};slowBody=delay;const modelStart=requests.length;
 modelLine.click();await flush();assert.equal(typeof delay.release,'function');
 await move('/task/g/t?source=A&q=changed');await flush();
 assert.equal(modelLine.querySelector('.event-detail').children.length,1);
 assert.equal(modelLine.querySelector('.markdown strong').textContent,'x');
 assert.deepEqual(requests.slice(modelStart).filter(p=>p.includes('&event=')).map(p=>new URL(p,location).searchParams.get('event')),['23','23'],'address change retries only the selected response');
 delay.release();await flush();assert.equal(modelLine.querySelector('.markdown strong').textContent,'x','late cancelled body cannot replace current Markdown');
 modelLine.onclick({target:modelLine.querySelector('strong')});assert.equal(modelLine.getAttribute('aria-expanded'),'true','body clicks must not collapse');
 batch=[section(31,[event(30,'tool_call',{call:'a'}),event(31,'tool_call',{call:'b'}),event(32,'tool_result',{call:'a',result:'older ID'}),event(33,'tool_result',{call:'missing',result:'standalone'}),event(34,'note'),event(35,'tool_result',{result:'no immediate call'})],{open:false})];
 await run('loadLog()');const paired=$('log-run-31').querySelectorAll('.event');assert.equal(paired.length,5);assert.equal(paired[0].querySelector('.event-result').textContent,'older ID');assert.equal(paired[1].querySelector('.event-result').textContent,'—');
 batch=[section(41,[event(40,'tool_call',{label:'read_output',text:'gate-1-2',call:'output',more:true}),event(41,'tool_call',{label:'write_file',call:'write',more:true})])];
 await run('loadLog()');const output=$('log-run-41').querySelector('.event-text');assert.equal(output.textContent,'출력 · gate-1-2');assert.equal(output.querySelector('.mono').textContent,'gate-1-2');
 bodies.set(40,{format:'text',text:'call before output'});bodies.set(41,{format:'text',text:'write content'});bodies.set(42,{format:'text',text:'arrived output'});
 const [outputLine,writeLine]=$('log-run-41').querySelectorAll('.event');
 outputLine.click();writeLine.click();await flush();assert.equal(outputLine.querySelector('pre').textContent,'call before output');
 const writeBody=writeLine.querySelector('pre'),arrival=requests.length;
 batch=[section(41,[event(42,'tool_result',{call:'output',result:'ok',tone:'ok'}),event(43,'tool_result',{call:'write',result:'ok',tone:'ok'})])];
 await run('loadLog()');await flush();
 assert.equal(outputLine.querySelector('.event-detail').children.length,1);assert.equal(outputLine.querySelector('pre').textContent,'arrived output');
 assert.equal(writeLine.querySelector('pre'),writeBody,'successful writes keep the call body');
 assert.deepEqual(requests.slice(arrival).filter(p=>p.includes('&event=')).map(p=>new URL(p,location).searchParams.get('event')),['42']);
 context.fetch=original;
 for(const [kind,label,tone,shown] of [['stage_start','', 'start'],['model_response','','model'],['note','','note'],['needs_input','','error'],...['read_file','list_dir','search'].map(x=>['tool_call',x,'read']),...['edit_file','write_file','delete_file'].map(x=>['tool_call',x,'write']),['tool_call','run','run'],['tool_call','submit','submit'],['tool_call','ask_user','submit'],['tool_call','read_output','read','출력'],['tool_call','diff','read','비교'],['tool_call','skill','read','스킬'],['tool_call','submit_review','submit','판정']]) {
  const root=new Element();root.innerHTML=V.eventChip({kind,label});assert.ok(root.querySelector('.kind-'+tone),kind+label);if(shown)assert.equal(root.querySelector('.kind-chip').textContent,shown);
  if(kind==='tool_call'){root.innerHTML=V.eventChip({kind,label,tone:'error'});assert.ok(root.querySelector('.kind-error'));}
 }
 console.log('PASS log: nested headings/order/waiting/dedup, model metadata/duration/pending, call-ID and immediate pairing, error tone, ARIA Enter/Space, one selected body/diff/Markdown, address-change retry and cache, server heading model without model events, stream cursor only, stable sections/closed finishing and run-address focus');
}
