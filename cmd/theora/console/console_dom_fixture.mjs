// Interactions only; this fixture does not check browser layout.
import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
import vm from 'node:vm';
import {createRequire} from 'node:module';
const require=createRequire(import.meta.url);
let automaticELK=true;
const elkScripts=[];
function completeELK(script,success=true) {
 if(success)globalThis.ELK=require('./console/elk.bundled.js');
 script.dispatchEvent({type:success?'load':'error'});
}
function setAutomaticELK(value){automaticELK=value;}
const read=name=>readFile(new URL(name,import.meta.url),'utf8');
const dataURL=text=>'data:text/javascript;base64,'+Buffer.from(text).toString('base64');
const {t:consoleText}=await import(dataURL(await read('console/lang.js')));
// Data URLs cannot carry a query: supply the browser module URL at this transport boundary.
const graph=dataURL((await read('console/graph.js')).replace('import.meta.url',JSON.stringify('http://fixture.invalid/static/graph.js?v=fixture-page')));
const table=dataURL(await read('console/table.js')),T=await import(table);
const views=dataURL((await read('console/views.js')).replace("'./graph.js'",JSON.stringify(graph)).replace("'./table.js'",JSON.stringify(table)));
const E=await import(dataURL(await read('console/execution.js')));
const G=await import(dataURL(await read('console/gestures.js')));
const shipped=await import(views), graphWork=new Set();
const V={...shipped,boardGraph:(...args)=>{
 globalThis.document=document;
 const promise=shipped.boardGraph(...args);graphWork.add(promise);
 promise.then(()=>graphWork.delete(promise),()=>graphWork.delete(promise));return promise;
}};
const {goalLink}=await import(dataURL((await read('console/design.js')).replace("'/static/views.js'",JSON.stringify(views))+'\nexport {goalLink};'));
const code=(await read('console/console.js')).replace(/^import .*;\r?\n/gm,'');
const themeCode=(await read('console/theme.js')).replace(/^import .*;\r?\n/gm,'').replace(/export /g,'');
const html=(await read('console/index.html')).replace(/\{\{\.Language\}\}/g,'ko').replace(/\{\{t "([^"]*)"\}\}/g,(_,id)=>id);
const attrName=name=>name.replace(/-([a-z])/g,(_,c)=>c.toUpperCase());
// A browser drops focus from a node it removes; hold that document before the const below exists.
let focusedDocument=null;
const mutationWatches=new Set();
class MutationObserver {
 constructor(callback){this.callback=callback;this.records=[];this.targets=[];}
 observe(target,options){this.targets.push({target,options});mutationWatches.add(this);}
 disconnect(){mutationWatches.delete(this);this.targets=[];this.records=[];}
 takeRecords(){const records=this.records;this.records=[];return records;}
}
function childMutation(target,addedNodes=[],removedNodes=[]) {
 for(const watch of mutationWatches) {
  if(!watch.targets.some(item=>item.options.childList&&(item.target===target||(item.options.subtree&&item.target.contains(target)))))continue;
  if(!watch.records.length)queueMicrotask(()=>{const records=watch.takeRecords();if(records.length)watch.callback(records,watch);});
  watch.records.push({type:'childList',target,addedNodes,removedNodes});
 }
}
function attributeMutation(target,name) {
 for(const watch of mutationWatches) {
  if(!watch.targets.some(item=>item.options.attributes && (!item.options.attributeFilter || item.options.attributeFilter.includes(name)) && (item.target===target || item.options.subtree && item.target.contains(target))))continue;
  if(!watch.records.length)queueMicrotask(()=>{const records=watch.takeRecords();if(records.length)watch.callback(records,watch);});
  watch.records.push({type:'attributes',target,attributeName:name,addedNodes:[],removedNodes:[]});
 }
}
const pointerOwners=new Map();
class Element {
 constructor(tag='div'){this.tag=tag;this.style={setProperty(k,v){this[k]=v;},getPropertyValue(k){return this[k]||'';},removeProperty(k){delete this[k];}};this.attrs={};this.dataset={};this.children=[];this.hidden=false;this.selectionStart=0;this.selectionEnd=0;this._scrollTop=0;this._scrollLeft=0;this.scrollHeight=0;this.clientHeight=100;this.clientWidth=1168;this._text='';this._html='';this.handlers={};}
 get id(){return this.attrs.id||'';} set id(x){this.attrs.id=x;}
 get disabled(){return this.hasAttribute('disabled');} set disabled(value){this.toggleAttribute('disabled',!!value);}
 get inert(){return this.hasAttribute('inert');} set inert(value){this.toggleAttribute('inert',!!value);}
 get open(){return this.hasAttribute('open');} set open(value){this.toggleAttribute('open',!!value);}
 get active(){return this.tag==='wa-tab-group'?this.getAttribute('active')||'':this.hasAttribute('active');}
  set active(value){
   if(this.tag!=='wa-tab-group'){this.toggleAttribute('active',!!value);return;}
   const changed=this.active!==value;this.setAttribute('active',value);
   for(const tab of this.querySelectorAll('wa-tab')){const on=tab.getAttribute('panel')===value;tab.active=on;tab.tabIndex=on?0:-1;tab.setAttribute('aria-selected',String(on));}
   for(const panel of this.querySelectorAll('wa-tab-panel')){panel.active=panel.getAttribute('name')===value;panel.setAttribute('aria-hidden',String(!panel.active));}
   if(changed)this.dispatchEvent({type:'wa-tab-show',bubbles:true,detail:{name:value}});
  }
  get size(){return this.getAttribute('size')||'';} set size(value){this.setAttribute('size',value);}
 get variant(){return this.getAttribute('variant')||'';} set variant(value){this.setAttribute('variant',value);}
 // Only the public lifecycle is modeled; no custom-element registration or shadow tree.
 waOpenEvents(open){
   if(!this.tag.startsWith('wa-'))return;
   const phase=open?'show':'hide',event={type:'wa-'+phase,bubbles:true,preventDefault(){this.defaultPrevented=true;}};
   this.dispatchEvent(event);
   if(event.defaultPrevented){if(open)delete this.attrs.open;else this.attrs.open='';return;}
   if(open&&this.tag==='wa-popover')for(const menu of document.querySelectorAll('wa-popover[open]'))if(menu!==this)menu.open=false;
   queueMicrotask(()=>{if(this.open===open)this.dispatchEvent({type:'wa-after-'+phase,bubbles:true});});
  }
 show(){this.open=true;return Promise.resolve();}
 hide(){this.open=false;return Promise.resolve();}
 get hidden(){return this.hasAttribute('hidden');} set hidden(value){this.toggleAttribute('hidden',!!value);}
 // Detached browser elements have no scrolling box, even if they were scrolled before removal.
 get scrollLeft(){return this.isConnected?this._scrollLeft:0;}
 set scrollLeft(value){if(this.isConnected)this._scrollLeft=Number(value);}
 get scrollTop(){return this._scrollTop;}
 set scrollTop(value){if(this._scrollTop===Number(value))return;this._scrollTop=Number(value);queueMicrotask(()=>{if(this.isConnected)this.dispatchEvent({type:'scroll'});});}
 get tagName(){return this.tag.toUpperCase();}
 get type(){return this.getAttribute('type')||'text';} set type(value){this.setAttribute('type',value);}
 get value(){return this._value??(this.tag==='select'?(this.options.find(o=>o.defaultSelected)||this.options[0])?.getAttribute('value')||'':'');} set value(value){this._value=String(value);}
 get defaultValue(){return this.tag==='textarea'?this._text:this.getAttribute('value')||'';}
 get defaultChecked(){return this.hasAttribute('checked');}
 get checked(){return this._checked??this.defaultChecked;} set checked(value){this._checked=!!value;}
 get defaultSelected(){return this.hasAttribute('selected');}
 get options(){return this.querySelectorAll(this.tag==='wa-select'?'wa-option':'option');}
 get selected(){return this.parentElement?.value?this.getAttribute('value')===this.parentElement.value:this.defaultSelected||this.parentElement?.options[0]===this;}
 get nodeType(){return this.tag==='text'?3:1;}
 setSelectionRange(start,end,direction='none'){this.selectionStart=start;this.selectionEnd=end;this.selectionDirection=direction;}
 get className(){return this.attrs.class||'';} set className(x){this.attrs.class=x;}
 get classList(){return {contains:c=>this.className.split(' ').includes(c),add:c=>this.classList.toggle(c,true),remove:c=>this.classList.toggle(c,false),toggle:(c,on)=>{const set=new Set(this.className.split(' ').filter(Boolean));on??=!set.has(c);on?set.add(c):set.delete(c);this.className=[...set].join(' ');return on;}};}
 setAttribute(k,v){const existed=this.hasAttribute(k),changed=this.getAttribute(k)!==String(v);this.attrs[k]=String(v);if(k.startsWith('data-'))this.dataset[attrName(k.slice(5))]=String(v);if(k==='value')this.value=v;if(changed)attributeMutation(this,k);if(k==='open'&&!existed)this.waOpenEvents(true);}
 getAttribute(k){return k.startsWith('data-')?this.dataset[attrName(k.slice(5))]??null:this.attrs[k]??null;} hasAttribute(k){return this.getAttribute(k)!==null;}
 removeAttribute(k){const changed=this.hasAttribute(k);delete this.attrs[k];if(k.startsWith('data-'))delete this.dataset[attrName(k.slice(5))];if(changed)attributeMutation(this,k);if(k==='open'&&changed)this.waOpenEvents(false);}
 getAttributeNames(){return [...new Set([...Object.keys(this.attrs).filter(k=>!k.startsWith('data-')), ...Object.keys(this.dataset).map(k=>'data-'+k.replace(/[A-Z]/g,c=>'-'+c.toLowerCase()))])];}
 cloneNode(deep=false){const n=new Element(this.tag);for(const [k,v] of Object.entries(this.attrs))n.setAttribute(k,v);n._text=this._text;if(deep)n.append(...this.children.map(c=>c.cloneNode(true)));return n;}
 append(...nodes){for(const n of nodes){n.remove();n.parent=this;this.children.push(n);childMutation(this,[n]);}}
 insertBefore(n,next){if(!next){this.append(n);return n;}n.remove();this.children.splice(this.children.indexOf(next),0,n);n.parent=this;childMutation(this,[n]);return n;}
 before(n){n.remove();const p=this.parent;p.children.splice(p.children.indexOf(this),0,n);n.parent=p;childMutation(p,[n]);}
 remove(){if(focusedDocument?.activeElement&&this.contains(focusedDocument.activeElement)){focusedDocument.activeElement=focusedDocument.body;focusedDocument.drops=(focusedDocument.drops||0)+1;}if(this.parent){const parent=this.parent;parent.children=parent.children.filter(n=>n!==this);this.parent=null;childMutation(parent,[],[this]);}}
 replaceChildren(...nodes){const removed=[...this.children];for(const n of removed)n.remove();this._html='';this._text='';this.append(...nodes);}
 prepend(n){n.remove();n.parent=this;this.children.unshift(n);childMutation(this,[n]);}
 replaceWith(n){const p=this.parent;if(!p)return;const i=p.children.indexOf(this);n.remove();this.remove();p.children.splice(i,0,n);n.parent=p;childMutation(p,[n]);}
 toggleAttribute(k,on){if(on)this.setAttribute(k,'');else this.removeAttribute(k);}
 set innerHTML(text){this.replaceChildren();this._html=text;parse(text,this);}
 get innerHTML(){return this._html||this._text.replaceAll('&','&amp;').replaceAll('<','&lt;').replaceAll('>','&gt;')+this.children.map(n=>'<'+n.tag+Object.entries(n.attrs).map(([k,v])=>' '+k+'="'+v.replaceAll('&','&amp;').replaceAll('"','&quot;')+'"').join('')+'>'+n.innerHTML+'</'+n.tag+'>').join('');}
 set textContent(text){this.replaceChildren();this._text=String(text);}
 get textContent(){return this._text+this.children.map(n=>n.textContent).join('');}
 get href(){return new URL(this.attrs.href||'',location.href).href;} set href(x){this.attrs.href=x;}
 get src(){return new URL(this.attrs.src||'',location.href).href;} set src(x){this.attrs.src=x;}
 getBoundingClientRect(){return this.bounds||{bottom:60};}
  setPointerCapture(id){pointerOwners.set(id,this);}
  hasPointerCapture(id){return pointerOwners.get(id)===this;}
  releasePointerCapture(id){if(this.hasPointerCapture(id)){pointerOwners.delete(id);this.dispatchEvent({type:'lostpointercapture',pointerId:id,bubbles:true});}}
 get firstChild(){return this.children[0];}
  get firstElementChild(){return this.children.find(node=>node.nodeType===1)||null;}
  get parentElement(){return this.parent;}
  get ownerDocument(){return document;}
  get isConnected(){return this===body||!!this.parent?.isConnected;}
  get nextElementSibling(){return this.parent?.children[this.parent.children.indexOf(this)+1];}
 contains(el){return el===this||this.children.some(n=>n.contains(el));}
 dispatchEvent(event){event.target??=this;captureEvent(event.type,event);if(event.stopped)return !event.defaultPrevented;if(event.type==='toggle')dispatch('toggle',event,true);for(let node=this;node;node=event.bubbles?node.parentElement:null){node['on'+event.type]?.(event);for(const fn of node.handlers[event.type]||[])fn(event);if(event.stopped)break;}if(event.bubbles&&!event.stopped)dispatch(event.type,event,true);return !event.defaultPrevented;}
 showModal(){this.modal=true;this.open=true;this.setAttribute('open','');for(const fn of this.handlers.toggle||[])fn({newState:'open'});}
 close(value=''){this.open=false;this.returnValue=value;this.removeAttribute('open');this.dispatchEvent({type:'close'});}
 matches(selector){if(selector===':popover-open')return !!this.popoverOpen;if(selector===':focus')return document.activeElement===this;return selector.split(',').some(s=>match(this,s.trim()));}
 showPopover({source=null}={}){
  if(this.popoverOpen)return;
  if(this.getAttribute('popover')!=='manual')for(const menu of document.querySelectorAll('[popover]')){
   if(menu===this||!menu.popoverOpen||menu.getAttribute('popover')==='manual')continue;
   if(!popoverWithin(menu,this.parentElement)&&!popoverWithin(menu,source))menu.hidePopover();
  }
  this.popoverSource=source;this.popoverOpen=true;this.dispatchEvent({type:'toggle',target:this,newState:'open'});
 }
 hidePopover(){
  if(!this.popoverOpen)return;
  this.popoverOpen=false;this.popoverSource=null;this.dispatchEvent({type:'toggle',target:this,newState:'closed'});
 }
 togglePopover(options){if(this.popoverOpen)this.hidePopover();else this.showPopover(options);}
 closest(selector){return this.matches(selector)?this:this.parent?.closest(selector)||null;}
 querySelectorAll(selector){if(selector.startsWith(':scope>'))return this.children.filter(n=>n.matches(selector.slice(7)));const all=[];const walk=n=>{for(const c of n.children){if(c.matches(selector))all.push(c);walk(c);}};walk(this);return all;}
 querySelector(selector){return this.querySelectorAll(selector)[0]||null;}
 addEventListener(type,fn){(this.handlers[type]??=[]).push(fn);}
 removeEventListener(type,fn){this.handlers[type]=(this.handlers[type]||[]).filter(f=>f!==fn);}
 checkVisibility(){if(getComputedStyle(this).display==='contents')return false;for(let node=this;node;node=node.parentElement){if(node.hidden||getComputedStyle(node).display==='none'||node.hasAttribute('popover')&&!node.popoverOpen||['dialog','wa-dialog','wa-popover'].includes(node.tag)&&!node.open)return false;}return this.isConnected;}
 focus(options){if(this.disabled||this.hasAttribute('disabled')||!this.checkVisibility())return;for(let node=this;node;node=node.parentElement)if(node.inert&&!this.closest('dialog')?.modal||node.tag==='fieldset'&&node.hasAttribute('disabled')&&['button','input','select','textarea'].includes(this.tag))return;document.activeElement=this;this.focusOptions=options;} scrollIntoView(options){this.scrollOptions=options;}
 blur(){if(document.activeElement!==this)return;document.activeElement=document.body;this.dispatchEvent({type:'blur'});this.dispatchEvent({type:'focusout',bubbles:true,relatedTarget:null});}
 click(){if(this.disabled||this.hasAttribute('disabled'))return;for(let node=this.parentElement;node;node=node.parentElement)if(node.inert&&!this.closest('dialog')?.modal||node.tag==='fieldset'&&node.hasAttribute('disabled')&&['button','input','select','textarea'].includes(this.tag))return;const event={target:this,button:0,preventDefault(){this.defaultPrevented=true;},stopPropagation(){this.stopped=true;}};for(let n=this;n;n=n.parentElement){n.onclick?.(event);for(const fn of n.handlers.click||[])fn(event);if(event.stopped)return;}dispatch('click',event);if(!event.defaultPrevented){const tab=this.closest('wa-tab');if(tab&&!tab.disabled)tab.closest('wa-tab-group').active=tab.getAttribute('panel');const pop=document.querySelectorAll('wa-popover[for]').find(menu=>document.getElementById(menu.getAttribute('for'))?.contains(this));if(pop)pop.open=!pop.open;const invoker=this.closest('[popovertarget]');if(invoker)document.getElementById(invoker.getAttribute('popovertarget'))?.togglePopover({source:invoker});}}
 get innerText(){return this.textContent;}
}
function popoverWithin(menu,node){
 const pending=[node],seen=new Set();
 while(pending.length){const next=pending.pop();if(!next||seen.has(next))continue;if(next===menu)return true;seen.add(next);pending.push(next.parentElement,next.popoverSource);}
 return false;
}
function match(node,s){
 const negations=[...s.matchAll(/:not\(([^()]*)\)/g)];
 if(negations.some(([,selector])=>match(node,selector)))return false;
 s=s.replace(/:not\([^()]*\)/g,'');
 if(s.includes(':disabled')&&(!['button','input','select','textarea','fieldset','option'].includes(node.tag)||!node.disabled))return false;
 if(s.includes(':popover-open')&&!node.popoverOpen)return false;
 if(s.includes(':modal')&&(!node.open||!node.modal))return false;
 const parts=s.match(/(?:\[[^\]]*\]|[^\s\[])+/g)||[];if(parts.length>1){const last=parts.pop();return match(node,last)&&!!node.parent?.closest(parts.join(' '));}
 const tag=s.match(/^[a-z][a-z0-9-]*/i);if(tag&&node.tag!==tag[0].toLowerCase())return false;
 for(const [,id] of s.matchAll(/#([\w-]+)/g))if(node.id!==id)return false;
 for(const [,cls] of s.matchAll(/\.([\w-]+)/g))if(!node.classList.contains(cls))return false;
 for(const [,key,quoted,bare] of s.matchAll(/\[([\w-]+)(?:=(?:"([^"]*)"|([^\]\s]+)))?\]/g)){const value=quoted??bare;if(!node.hasAttribute(key)||(value!==undefined&&node.getAttribute(key)!==value))return false;}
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
const handlers={},captureHandlers={},windowHandlers={},overlayHandlers={};
function captureEvent(type,event){for(const fn of captureHandlers[type]||[])fn(event);}
function documentListener(type,fn,options) {
 const list=options===true||options?.capture?captureHandlers:handlers;
 const passive=options?.passive??['touchstart','touchmove'].includes(type);
 const call=event=>{const before=event.inPassive;event.inPassive=passive;try{fn(event);}finally{event.inPassive=before;}};
 call.listener=fn;(list[type]??=[]).push(call);
}
function windowListener(type,fn){const before=windowHandlers[type];windowHandlers[type]=event=>Promise.all([before?.(event),fn(event)]);}
const windowControlsOverlay={addEventListener:(type,fn)=>overlayHandlers[type]=fn};
const getComputedStyle=node=>({paddingLeft:'12px',paddingRight:'12px',backgroundColor:'rgb(255, 255, 255)',getPropertyValue(key){return this[key]||'';},...document.computedStyle?.(node),...node.computedStyle});
// Media queries and the visible viewport are inputs a test can change between boots.
const mediaDefaults=new Map(),queries=new Map(),viewport={width:390,height:844,offsetTop:0,offsetLeft:0,scale:1},viewportHandlers={};
// A media query object keeps its identity so a test can flip it after boot and fire change.
function mediaQuery(pattern) {
 if(queries.has(pattern))return queries.get(pattern);
 const query={matches:mediaDefaults.get(pattern)??false,listeners:[],addEventListener(type,fn){if(type==='change')this.listeners.push(fn);}};
 queries.set(pattern,query);return query;
}
function mediaChange(pattern,matches) {
 const query=mediaQuery(pattern);query.matches=matches;for(const fn of query.listeners)fn();
}
const visualViewport={addEventListener:(type,fn)=>{(viewportHandlers[type]??=[]).push(fn);},get width(){return viewport.width;},get height(){return viewport.height;},get offsetTop(){return viewport.offsetTop;},get offsetLeft(){return viewport.offsetLeft;},get scale(){return viewport.scale;}};
function viewportEvent(type) {for(const fn of viewportHandlers[type]||[])fn();}
const document={head,body,documentElement:new Element('html'),activeElement:null,getElementById:id=>body.querySelector('#'+id),querySelector:s=>head.querySelector(s)||body.querySelector(s),querySelectorAll:s=>[...head.querySelectorAll(s),...body.querySelectorAll(s)],createElement:tag=>new Element(tag),createTextNode:text=>{const n=new Element('text');n.textContent=text;return n;},addEventListener:documentListener,removeEventListener(type,fn,options){const list=options===true||options?.capture?captureHandlers:handlers;list[type]=(list[type]||[]).filter(listener=>(listener.listener||listener)!==fn);}};
document.defaultView={MutationObserver,ResizeObserver:class{constructor(fn){this.fn=fn;this.nodes=new Set();}observe(node){this.nodes.add(node);node.resize=()=>this.fn();}unobserve(node){this.nodes.delete(node);delete node.resize;}disconnect(){for(const node of this.nodes)this.unobserve(node);}},addEventListener:windowListener,setTimeout:(fn,ms)=>setTimeout(fn,ms).unref(),innerWidth:1200,innerHeight:900};
const appendHead=head.append.bind(head);
head.append=(...nodes)=>{
 appendHead(...nodes);
 for(const script of nodes)if(script.tag==='script'&&new URL(script.src).pathname==='/static/elk.bundled.js'){
  elkScripts.push(script);
  if(automaticELK)queueMicrotask(()=>completeELK(script));
 }
};
focusedDocument=document;
const $=document.getElementById;
let location=new URL('http://fixture.invalid/tasks');
const entries=[location.href];let position=0;
const history={back:()=>back(-1),forward:()=>back(1),pushState(_a,_b,path){entries.splice(++position);entries.push(new URL(path,location).href);location=new URL(entries[position]);context.location=location;},replaceState(_a,_b,path){entries[position]=new URL(path,location).href;location=new URL(entries[position]);context.location=location;}};
const counts=(ready=0,blocked=0,pending=0,running=0)=>({ready,blocked,pending,running,done:1});
const projects=[{id:'A',name:'Alpha',prefix:'AL',path:'/isolated/A',current:true,counts:counts(1)},{id:'B',name:'Beta',prefix:'BE',path:'/isolated/B',current:false,counts:counts(0,1)}];
const row=p=>({depth:0,project:p.id,project_name:p.name,goal:'g',id:'t',seq:1,goal_seq:1,goal_title:p.name+' Goal',title:p.name+' Task',status:p.current?'ready':'blocked',blocked_reason:p.current?'':'budget_exhausted: fixture',questions:['fixture question'],attempt:0,spec:'spec',before:[],after:[],touches:[],deps:[],links:[],runs:[],related:[],merged_commit:'',updated_at:'2026-10-15T12:00:00Z'});
const rows=projects.map(row);
const goals=projects.map(p=>({project:p.id,project_name:p.name,id:'g',seq:1,title:p.name+' Goal',status:'open',first_task:'t',stopped:false,done:0,total:1,summary:'summary',tasks:[{...row(p),project:undefined}]}));
const snapshot={project:{name:'Alpha',branch:'main',path:'/isolated/A',repo:''},engine:{state:'stopped',revision:'x',ui_revision:'x',ui_page:'page-a',ui_style:'style-a',restarts:0,last_exit:0},control:{mode:'stopped',scope:[],target:''},design_choices:[],counts:counts(1),tasks:[{...rows[0],project:undefined}],graph_tasks:[],goals:[{...goals[0],project:undefined}],inbox:[]};
const engines={B:{...snapshot.engine}};
const apiOverrides=new Map(),sourceInboxes=new Map();
let requests=[],writes=[],slow=null,partial=false,doneRows=null,doneGoals=[],executionControls={};
const designDraws=[];
function donePage(url) {
 const q=url.searchParams.get('q')?.toLowerCase()||'',project=url.searchParams.get('project'),view=url.searchParams.get('view')||'goals',sort=url.searchParams.get('sort')||'completed',dir=url.searchParams.get('dir')||(['goal','task'].includes(sort)?'asc':'desc');
 const stable=(a,b)=>a.project.localeCompare(b.project)||a.goal_seq-b.goal_seq||(a.seq||0)-(b.seq||0);
 const compare=(a,b,grouped=false)=>{
  let n=0;
  if(sort==='goal')n=grouped?a.goal_seq-b.goal_seq:view==='tasks'?a.goal_seq-b.goal_seq||a.project.localeCompare(b.project)||a.seq-b.seq:a.seq-b.seq;
  if(sort==='task')n=(grouped?a.goal_title:a.title).toLowerCase().localeCompare((grouped?b.goal_title:b.title).toLowerCase());
  if(sort==='attempt')n=(grouped?a.attempts:a.attempt)-(grouped?b.attempts:b.attempt);
  if(sort==='completed')n=Date.parse(grouped?a.activity_at:a.updated_at)-Date.parse(grouped?b.activity_at:b.updated_at);
  return (dir==='asc'?n:-n)||stable(a,b);
 };
 const searched=doneRows.filter(t=>(!project||t.project===project)&&[t.project_name,t.goal,t.goal_title,t.id,t.title,t.spec].join(' ').toLowerCase().includes(q));
 const goal_options=[];
 for(const t of searched){const value=V.goalKey(t);let option=goal_options.find(o=>o.value===value);if(!option){option={value,label:t.project_name+' · '+V.goalLabel({seq:t.goal_seq,id:t.goal,title:t.goal_title},true),count:0};goal_options.push(option);}option.count++;}
 const selected=url.searchParams.getAll('goal'),matched=searched.filter(t=>!selected.length||selected.includes(V.goalKey(t))).sort(view==='goals'?(a,b)=>Date.parse(b.updated_at)-Date.parse(a.updated_at)||stable(a,b):compare);
 const groups=[];
 if(view==='goals')for(const t of matched){let g=groups.find(g=>g.project===t.project&&g.goal===t.goal);if(!g){const summary=doneGoals.find(g=>g.project===t.project&&g.goal===t.goal);assert.ok(summary,'history fixture needs a whole Goal summary: '+V.goalKey(t));g={project:t.project,project_name:t.project_name,goal:t.goal,goal_seq:t.goal_seq,goal_title:t.goal_title,closed:t.closed,...summary,count:0,attempts:0,rows:[]};groups.push(g);}g.rows.push(t);g.count++;g.attempts+=t.attempt;}
 groups.sort((a,b)=>compare(a,b,true));
 const page=Number(url.searchParams.get('page')||1),items=view==='goals'?groups:matched;
 return {projects,counts:counts(),view,rows:view==='tasks'?items.slice((page-1)*50,page*50):[],groups:view==='goals'?items.slice((page-1)*50,page*50):[],total:items.length,page,goal_options};
}
const response=data=>({ok:true,status:200,json:async()=>structuredClone(data),text:async()=>typeof data==='string'?data:JSON.stringify(data)});
async function fetch(path,options={}){
 const url=new URL(path,location);requests.push(url.pathname+url.search);
 if(options.method==='POST')writes.push({url,options});
 const override=apiOverrides.has(url.pathname+url.search)?url.pathname+url.search:url.pathname;
 if(apiOverrides.has(override))return response(await apiOverrides.get(override));
 if(options.method==='POST')return response({});
 if(url.pathname==='/api/snapshot')return response(snapshot);
 if(url.pathname==='/api/quotas')return response([{key:'codex',provider:'codex',connected:false,rank:1,name:'fixture',windows:[]}]);
 if(url.pathname==='/api/projects')return response({projects,engines:{A:snapshot.engine,...engines},execution:executionControls,partial,registry_error:partial?'fixture registry offline':''});
 if(url.pathname==='/api/project-search') {
  const q=url.searchParams.get('q'),project=url.searchParams.get('project');
  const matches=rows.filter(t=>(!project||t.project===project)&&[t.project_name,t.goal,t.goal_title,V.taskLabel(t),t.id,t.spec].join(' ').toLowerCase().includes(q.toLowerCase())).map(({spec,touches,...t})=>t);
  const heads=goals.filter(g=>matches.some(t=>t.project===g.project&&t.goal===g.id)).map(({summary,tasks,spec,design,...g})=>g);
  return response({q,matches,goals:heads,projects,partial,registry_error:partial?'fixture registry offline':''});
 }
 if(url.pathname==='/api/project-board'){
  const project=url.searchParams.get('project'),finished=url.searchParams.get('finished')==='1',summary=url.searchParams.get('summary')==='1';
  const heads=goals.filter(g=>g.project===project && ['done','closed'].includes(g.status)===finished).map(({tasks,spec,design,...g})=>{if(finished && !summary)delete g.summary;return g;});
  const data=finished?{goals:heads}:{goals:heads,execution:{[project]:executionControls[project]}};
  const captured=structuredClone(data);
  if(slow&&project===slow.project){const slot=slow;slow=null;await new Promise(resolve=>slot.release=resolve);}
  return response(captured);
 }
 if(url.pathname==='/api/project-done'&&doneRows){const data=donePage(url);if(slow?.sort===url.searchParams.get('sort')){const slot=slow;slow=null;await new Promise(resolve=>slot.release=resolve);}return response(data);}
 if(url.pathname==='/api/project-done')return response({projects,partial,registry_error:partial?'fixture registry offline':'',counts:counts(1,1),view:'tasks',groups:[],rows:rows.map(t=>({...t,status:'done'})),total:120,page:Number(url.searchParams.get('page')||1)});
 if(url.pathname.startsWith('/api/task/')){
  const task=(doneRows||rows).find(t=>t.project===url.searchParams.get('project')&&url.pathname.endsWith('/'+t.goal+'/'+t.id));
  return response({...task,goal_summary:goals.find(g=>g.project===task?.project && g.id===task?.goal)?.summary||''});
 }
 if(url.pathname.startsWith('/api/goal-tasks/')) {
  const project=url.searchParams.get('project'),g=goals.find(g=>g.project===project&&g.id===decodeURIComponent(url.pathname.slice('/api/goal-tasks/'.length)));
  return response({id:g.id,status:g.status,execution:executionControls[project],tasks:g.tasks});
 }
 if(url.pathname.startsWith('/api/goal/'))return response(goals.find(g=>g.project===url.searchParams.get('project')&&g.id===decodeURIComponent(url.pathname.slice('/api/goal/'.length))));
 if(url.pathname.startsWith('/api/log/'))return response([]);
 if(url.pathname.startsWith('/log/'))return response('raw '+url.searchParams.get('project'));
 throw new Error('unexpected request '+url);
}
const storage=new Map();
globalThis.localStorage={getItem:k=>storage.get(k),setItem:(k,v)=>storage.set(k,v)};
let context, eventStream;
const timers=new Map();let timerID=0;
function sourceRows(id) {
 const heads=goals.filter(g=>g.project===id), ended=new Set(heads.filter(g=>['done','closed'].includes(g.status)).map(g=>g.id));
 const open=rows.filter(t=>t.project===id&&!ended.has(t.goal));
 const tasks=open.filter(t=>t.status!=='done'), refs=new Set(tasks.flatMap(t=>(t.before||[]).map(key=>key.includes('/')?key:t.goal+'/'+key)));
 const graph_tasks=rows.filter(t=>t.project===id&&(open.includes(t)&&t.status==='done'||refs.has(t.goal+'/'+t.id)));
 const finishedHeads=heads.filter(g=>ended.has(g.id)).map(({tasks,spec,design,project,project_name,...g})=>g);
 const finished={goals:finishedHeads.length,done:finishedHeads.reduce((n,g)=>n+g.done,0),total:finishedHeads.reduce((n,g)=>n+g.total,0),rev:JSON.stringify(finishedHeads)};
 return {tasks,graph_tasks,finished,goals:heads.filter(g=>!ended.has(g.id)).map(({tasks,spec,design,...g})=>g)};
}
function baseFor(id){
 const p=projects.find(p=>p.id===id),open=rows.filter(t=>t.project===id&&!t.closed);
 return {project:id,current:p.current,snapshot:{...snapshot,project:{id,name:p.name,path:p.path,prefix:p.prefix,branch:p.branch||(p.current?snapshot.project.branch:undefined),repo:p.repo??snapshot.project.repo},engine:p.current?snapshot.engine:(engines[id]??={...snapshot.engine}),inbox:p.current?snapshot.inbox:sourceInboxes.get(id)||[],...sourceRows(id),execution:executionControls[id],counts:{...counts(open.filter(t=>t.status==='ready'&&!t.execution?.active).length,open.filter(t=>t.status==='blocked').length,open.filter(t=>t.status==='pending'&&!t.execution?.active).length,open.filter(t=>t.execution?.active||t.status==='running').length),done:id==='A'?1:0}}};
}
async function push(){
 for(const p of projects)if(run('sourceViews.has('+JSON.stringify(p.id)+')')){
  const next=baseFor(p.id).snapshot,old=JSON.parse(run('JSON.stringify(sourceViews.get('+JSON.stringify(p.id)+'))')),delta={source:p.id},removed={};
  const key=t=>(t.goal||'')+'/'+t.id;
  for(const [name,value] of Object.entries(next)){
   if(['tasks','goals','graph_tasks'].includes(name)){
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
function boot(path,initialHTML=html,hidden=false,designModule=null,webview=null,streamBase=true,serviceWorker=undefined) {
 timers.clear();body.inert=false;for(const watch of mutationWatches)watch.disconnect();document.hidden=hidden;
 head.innerHTML=initialHTML.slice(initialHTML.indexOf('<head>')+6,initialHTML.indexOf('</head>'));
 body.innerHTML=initialHTML.slice(initialHTML.indexOf('<body>')+6,initialHTML.indexOf('</body>'));
 pointerOwners.clear();for(const key of Object.keys(captureHandlers))delete captureHandlers[key];for(const key of Object.keys(handlers))delete handlers[key];for(const key of Object.keys(windowHandlers))delete windowHandlers[key];for(const key of Object.keys(overlayHandlers))delete overlayHandlers[key];
 // Each boot reads the media defaults afresh, so a test can set the phone width before it runs.
 queries.clear();for(const type of Object.keys(viewportHandlers))delete viewportHandlers[type];
 document.activeElement=body;document.selection='';
 location=new URL(path);entries.splice(0,entries.length,location.href);position=0;
 context=vm.createContext({customElements:{whenDefined:()=>Promise.resolve()},AbortController,requestAnimationFrame:fn=>setImmediate(()=>fn(0)),cancelAnimationFrame:clearImmediate,queueMicrotask,getComputedStyle,Event:class{constructor(type,init={}){this.type=type;this.bubbles=!!init.bubbles;this.cancelable=!!init.cancelable;this.defaultPrevented=false;}preventDefault(){if(this.cancelable&&!this.inPassive)this.defaultPrevented=true;}stopPropagation(){this.stopped=true;}},MutationObserver,ResizeObserver:class{constructor(fn){this.fn=fn;this.nodes=new Set();}observe(node){this.nodes.add(node);node.resize=()=>this.fn();node.resize();}unobserve(node){this.nodes.delete(node);delete node.resize;}disconnect(){for(const node of this.nodes)this.unobserve(node);}},setTimeout:(fn,ms)=>setTimeout(fn,ms).unref(),consoleText,t:id=>id,langCode:'ko',V,T,E,G,D:designModule||{create:()=>({chatIdle:async()=>false,draw:async root=>{requests.push('/api/design');designDraws.push([...root.children]);if(!root.firstChild)root.innerHTML=goalLink('g');}})},document,location,history,URL,URLSearchParams,fetch,console,navigator:{serviceWorker,windowControlsOverlay,clipboard:{writeText:async text=>{context.copied=text;}}},localStorage:globalThis.localStorage,window:{chrome:webview?{webview}:undefined,getSelection:()=>document.selection||'',addEventListener:windowListener,matchMedia:mediaQuery,visualViewport},EventSource:class{constructor(path){this.path=path;this.handlers={};if(path==="/events")eventStream=this;if(!streamBase)return;queueMicrotask(()=>queueMicrotask(()=>{if(!this.closed)this.handlers.base?.({data:JSON.stringify({sources:path==='/events'?[baseFor('A')]:new URL(path,location).searchParams.get('project').split(',').map(baseFor)})});}));}addEventListener(type,fn){this.handlers[type]=fn;}close(){this.closed=true;}},clearTimeout,setInterval:interval,clearInterval:id=>timers.delete(id),prompt:()=> 'reason'});
 document.documentElement=new Element('html');
 context.Th=vm.runInContext('(function(){'+themeCode+';return {apply,customThemes,themeRules,settingsTheme,bind,parts};})()',context);
 vm.runInContext(code,context);
}
boot(location.href);
const run=text=>vm.runInContext(text,context);
const flush=async(waitGraph=true)=>{for(let i=0;i<8;i++){await new Promise(resolve=>setImmediate(resolve));if(waitGraph)await Promise.allSettled([...graphWork]);}};
function dispatch(type,event,captured=false){
 event.preventDefault??=()=>{event.defaultPrevented=true;};event.stopPropagation??=()=>{event.stopped=true;};
 if(!captured)captureEvent(type,event);
 if(event.stopped)return;
 for(const fn of handlers[type]||[])fn(event);
 if(type!=='click')return;
 for(const menu of document.querySelectorAll('wa-popover[open]')){
  const anchor=document.getElementById(menu.getAttribute('for'));
  if(menu.contains(event.target)||anchor?.contains(event.target)||document.querySelectorAll('wa-popover[open]').some(child=>child.contains(event.target)&&menu.contains(document.getElementById(child.getAttribute('for')))))continue;
  menu.hide();
 }
 const open=document.querySelectorAll('[popover]').filter(menu=>menu.popoverOpen&&menu.getAttribute('popover')!=='manual');
 for(const menu of open.reverse()){
  const anchor=menu.surfaceAnchor;
  if(menu.contains(event.target)||anchor?.contains(event.target)||open.some(child=>child.contains(event.target)&&menu.contains(child.surfaceAnchor)))continue;
  menu.hidePopover();
 }
}
async function move(path){await push();await run('navigate('+JSON.stringify(path)+')');await flush();}
async function back(delta){if(position+delta<0||position+delta>=entries.length)return;position+=delta;location=new URL(entries[position]);context.location=location;await windowHandlers.popstate();}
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
// No scenario runs on import: only the first boot, so an importer starts from a drawn board.
await flush();
const visibleKeys=()=>document.querySelectorAll('#content [data-task]').map(n=>n.dataset.task);
function setDoneRows(value,summaries=doneGoals){doneRows=value;doneGoals=summaries;}
function getDoneRows(){return doneRows;}
function setSlow(value){slow=value;}
function setPartial(value){partial=value;}
function setExecutionControls(value){for(const key of Object.keys(executionControls))delete executionControls[key];Object.assign(executionControls,value);}
export {elkScripts,completeELK,setAutomaticELK,boot,run,flush,move,dispatch,$,document,body,html,Element,response,counts,requests,rows,goals,projects,row,executionControls,setExecutionControls,baseFor,push,timers,V,apiOverrides,writes,storage,context,eventStream,snapshot,sourceInboxes,engines,E,tick,designDraws,location,windowHandlers,overlayHandlers,mediaDefaults,mediaChange,viewport,viewportEvent,back,boardRows,filterBar,check,visibleKeys,setDoneRows,getDoneRows,setSlow,setPartial};
