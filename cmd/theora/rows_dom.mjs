import assert from 'node:assert/strict';
const decode=s=>s.replace(/&(?:amp|lt|gt|quot|#39);/g,c=>({'&amp;':'&','&lt;':'<','&gt;':'>','&quot;':'"','&#39;':"'"}[c]));
class Element {
 constructor(tag='div'){this.tagName=tag;this.children=[];this.attrs={};this.style={setProperty(k,v){this[k]=v;},getPropertyValue(k){return this[k]||'';}};this.listeners={};this.dataset={};this.value='';this.selectionStart=0;this.selectionEnd=0;this.selectionDirection='none';this.scrollTop=0;this._hidden=false;this.disabled=false;this._html='';}
 // A hidden box keeps no reliable scroll offset, as in a real browser.
 get hidden(){return this._hidden;}set hidden(v){this._hidden=!!v;if(this._hidden)this.clearScroll();}
 // display:none has no scroll box, so descendants keep no offset while an ancestor is hidden.
 clearScroll(){this.scrollTop=0;this.scrollLeft=0;for(const child of this.children)child.clearScroll?.();}
 get inHidden(){for(let node=this;node;node=node.parent)if(node.hidden)return true;return false;}
 insertBefore(n,next){if(!next){this.append(n);return n;}n.remove();this.children.splice(this.children.indexOf(next),0,n);n.parent=this;return n;}get firstChild(){return this.children[0];}get id(){return this.attrs.id;}get parentElement(){return this.parent;}
 get value(){return this._value??'';}
 set value(value){
  if(this.tagName==='textarea'){value=String(value);if(value!==this._value){this.selectionStart=this.selectionEnd=value.length;this.selectionDirection='none';}}
  this._value=value;
 }
 get nodeType(){return this.tagName==='#text'?3:1;}
 get nodeName(){return this.tagName.toUpperCase();}
 get childNodes(){return this.children;}
 get data(){return this._text||'';}set data(value){this._text=String(value);}
 get inert(){return this.attrs.inert!==undefined;}set inert(value){this.toggleAttribute('inert',value);}
 setSelectionRange(start,end,direction='none'){this.selectionStart=start;this.selectionEnd=end;this.selectionDirection=direction;}
 get nextElementSibling(){const siblings=this.parentElement?.children.filter(n=>n.tagName!=='#text')||[];return siblings[siblings.indexOf(this)+1]||null;}
 get isConnected(){return this===root||!!this.parent?.isConnected;}
 get ownerDocument(){return document;}
 showPopover(){this.open=true;this.ontoggle?.({newState:'open'});this.fire('toggle',{target:this,newState:'open'});}
 hidePopover(){this.open=false;this.ontoggle?.({newState:'closed'});this.fire('toggle',{target:this,newState:'closed'});}
 click(){if(this.disabled)return;const event={target:this,preventDefault(){this.defaultPrevented=true;},stopPropagation(){this.stopped=true;}};for(let node=this;node;node=node.parentElement){node.onclick?.(event);node.fire('click',event);if(event.stopped)break;}}
 checkVisibility(){for(let node=this;node;node=node.parentElement)if(node.hidden||node.inert||node.attrs.popover!==undefined&&!node.open||node.tagName==='dialog'&&!node.open)return false;return this.isConnected;}
 get className(){return this.attrs.class||'';}set className(v){this.attrs.class=v;}
 get classList(){return {contains:name=>this.className.split(' ').includes(name),add:(...names)=>{for(const name of names)this.classList.toggle(name,true);},remove:(...names)=>{for(const name of names)this.classList.toggle(name,false);},toggle:(name,on)=>{const names=new Set(this.className.split(' '));if(on??!names.has(name))names.add(name);else names.delete(name);this.className=[...names].join(' ');}};}
 setAttribute(k,v){this.attrs[k]=String(v);if(k==='hidden')this.hidden=true;if(k.startsWith('data-'))this.dataset[k.slice(5).replace(/-([a-z])/g,(_,c)=>c.toUpperCase())]=v;}
 getAttribute(k){return this.attrs[k];}removeAttribute(k){delete this.attrs[k];}toggleAttribute(k,on){if(on)this.setAttribute(k,'');else this.removeAttribute(k);}
 append(...nodes){for(const n of nodes){n.remove();n.parent=this;this.children.push(n);}}
 prepend(n){n.remove();n.parent=this;this.children.unshift(n);}
 before(n){this.parent.insertBefore(n,this);}
 remove(){if(this.parent){if(this.contains(document.activeElement))document.activeElement=null;this.parent.children=this.parent.children.filter(n=>n!==this);this.parent=null;}}
 replaceChildren(...nodes){for(const n of [...this.children])n.remove();this.append(...nodes);this._html='';}
 replaceWith(n){const p=this.parent;if(!p)return;const i=p.children.indexOf(this);n.remove();if(this.contains(document.activeElement))document.activeElement=null;p.children[i]=n;n.parent=p;this.parent=null;}
 set innerHTML(html){this.replaceChildren();this._text='';this._html=html;const stack=[this];
  for(const token of html.match(/<[^>]*>|[^<]+/g)||[]){
   if(token.startsWith('</')){if(stack.length>1)stack.pop();continue;}
   if(token.startsWith('<')){const tag=token.match(/^<([\w-]+)/)?.[1];if(!tag)continue;const n=new Element(tag);
    for(const a of token.matchAll(/([\w-]+)(?:="([^"]*)")?/g)){if(a[1]!==tag)n.setAttribute(a[1],decode(a[2]||''));}
    stack.at(-1).append(n);if(!/\/>$/.test(token)&&!['input','img','br','hr'].includes(tag))stack.push(n);
   }else {const n=new Element('#text');n._text=decode(token);stack.at(-1).append(n);}
  }
 }
 get innerHTML(){return this._html;}
 set textContent(v){this.replaceChildren();this._text='';const text=String(v??'');if(this.nodeType===3)this._text=text;else if(text){const node=new Element('#text');node.data=text;this.append(node);}}
 get textContent(){return (this._text||'')+this.children.map(n=>n.textContent).join('');}
 matches(s){if(s.includes(','))return s.split(',').some(part=>this.matches(part.trim()));if(s===':popover-open')return !!this.open;if(s==='dialog:modal')return this.tagName==='dialog'&&!!this.open;const attr=s.match(/\[([\w-]+)(?:=["']?([^\]"']+)["']?)?\]/);if(attr&&(this.attrs[attr[1]]===undefined||(attr[2]!==undefined&&this.attrs[attr[1]]!==attr[2])))return false;
  const id=s.match(/#([\w-]+)/);if(id&&this.id!==id[1])return false;const cls=s.match(/\.([\w-]+)/);if(cls&&!this.className.split(' ').includes(cls[1]))return false;
  const tag=s.match(/^[\w-]+/);return !tag||this.tagName===tag[0];
 }
 querySelectorAll(query){const parts=query.split(',');const result=[];const walk=n=>{for(const c of n.children){if(parts.some(s=>{const p=s.trim().split(/\s+/);return c.matches(p.at(-1))&&(p.length===1||c.parent?.matches(p[0]));}))result.push(c);walk(c);}};walk(this);return result;}
 querySelector(q){return this.querySelectorAll(q)[0]||null;}
 closest(q){return this.matches(q)?this:this.parentElement?.closest(q)||null;}
 addEventListener(k,fn){(this.listeners[k]??=[]).push(fn);}removeEventListener(k,fn){this.listeners[k]=(this.listeners[k]||[]).filter(f=>f!==fn);}
 fire(k,e={}){for(const f of this.listeners[k]||[])f(e);}
 dispatchEvent(event){event.target??=this;event.currentTarget=this;this['on'+event.type]?.(event);this.fire(event.type,event);if(event.bubbles&&!event.stopped)this.parentElement?.dispatchEvent(event);return !event.defaultPrevented;}
 focus(options){if(this.disabled||!this.checkVisibility())return;
  if(document.activeElement!==this)document.activeElement?.dispatchEvent({type:'focusout',relatedTarget:this});
  document.activeElement=this;document.dispatchEvent({type:'selectionchange'});
  // A browser scrolls a scrollable ancestor unless preventScroll is given, so a screen that keeps the design list's place must prevent or restore it.
  if(options?.preventScroll)return;
  const list=this.parent;if(!list?.className?.split(' ').includes('design-list'))return;
  const box=this.getBoundingClientRect();
  if(box.top<0)list.scrollTop=Math.max(0,list.scrollTop+Math.ceil(box.top));
  else if(box.bottom>list.clientHeight)list.scrollTop+=Math.ceil(box.bottom-list.clientHeight);
 }
 contains(n){return n===this||this.children.some(c=>c.contains(n));}scrollIntoView(){}
 getContext(){assert.equal(this.tagName,'canvas');return {drawImage:(image,...args)=>{this.drawn=image;this.drawArgs=args;},clearRect:()=>{this.drawn=null;}};}
 setPointerCapture(id){(this.pointers??=new Set()).add(id);}
 hasPointerCapture(id){return this.pointers?.has(id)||false;}
 releasePointerCapture(id){this.pointers?.delete(id);}
 showModal(){this.open=true;}
 close(){this.open=false;this.fire('close',{target:this});}
 set height(value){assert.equal(this.tagName,'canvas');this.canvasHeight=value;}
 get height(){if(this.tagName==='canvas')return this.canvasHeight||0;if(this.hidden)return 0;if(this.tagName==='#text')return 20*Math.max(1,Math.ceil((this._text||'').length/40));return Math.max(20,this.children.reduce((n,c)=>n+c.height,0));}
 get clientWidth(){return 180;}get clientHeight(){return this.id==='design-thread'?160:28;}get scrollHeight(){return this.id==='design-thread'?this.children.reduce((n,c)=>n+c.height,0):this.height;}
 getBoundingClientRect(){if(this.inHidden)return {top:0,bottom:0};let top=0;if(this.id!=='design-thread'&&this.parent){top=this.parent.getBoundingClientRect().top-this.parent.scrollTop;for(const c of this.parent.children){if(c===this)break;top+=c.height;}}return {top,bottom:top+this.height};}
}
const root=new Element('main');
globalThis.window??={innerWidth:1024,innerHeight:768};
const documentListeners={};
// Inline plain-text ranges use DOM order, not browser line geometry.
function textRange(anchor,anchorOffset,focus,focusOffset){
 const nodes=[];let length=0;const starts=new Map();
 const visit=node=>{starts.set(node,length);if(node.nodeType===3){nodes.push({node,start:length});length+=node.data.length;}else for(const child of node.childNodes)visit(child);};visit(root);
 const offset=(node,index)=>starts.get(node)+(node.nodeType===3?index:node.childNodes.slice(0,index).reduce((sum,child)=>sum+child.textContent.length,0));
 const a=offset(anchor,anchorOffset),b=offset(focus,focusOffset);return {nodes,start:Math.min(a,b),end:Math.max(a,b)};
}
const selection={anchorNode:null,anchorOffset:0,focusNode:null,focusOffset:0,
 toString(){if(!this.anchorNode)return '';const range=textRange(this.anchorNode,this.anchorOffset,this.focusNode,this.focusOffset);return range.nodes.map(({node})=>node.data).join('').slice(range.start,range.end);},
 deleteFromDocument(){
  const range=textRange(this.anchorNode,this.anchorOffset,this.focusNode,this.focusOffset);let point;
  for(const {node,start} of range.nodes)if(start<=range.end&&start+node.data.length>=range.start){const from=Math.max(0,range.start-start),to=Math.min(node.data.length,range.end-start);point??=[node,from];node.data=node.data.slice(0,from)+node.data.slice(to);}
  if(point)this.setBaseAndExtent(...point,...point);
 },
 setBaseAndExtent(anchorNode,anchorOffset,focusNode,focusOffset){
 for(const [node,offset] of [[anchorNode,anchorOffset],[focusNode,focusOffset]])assert.ok(offset>=0&&offset<=(node.nodeType===3?node.data.length:node.childNodes.length),'selection boundary outside DOM');
 Object.assign(this,{anchorNode,anchorOffset,focusNode,focusOffset});document.dispatchEvent({type:'selectionchange'});
}};
globalThis.document={getSelection:()=>selection,createTextNode:text=>{const node=new Element('#text');node.data=text;return node;},createElement:tag=>new Element(tag),getElementById:id=>root.querySelector('#'+id),querySelector:q=>root.querySelector(q),querySelectorAll:q=>root.querySelectorAll(q),activeElement:null,documentElement:new Element('html'),get defaultView(){return globalThis.window;},addEventListener(type,fn){(documentListeners[type]??=[]).push(fn);},removeEventListener(type,fn){documentListeners[type]=(documentListeners[type]||[]).filter(f=>f!==fn);},dispatchEvent(event){for(const fn of documentListeners[event.type]||[])fn(event);}};
globalThis.createImageBitmap=async blob=>{assert.ok(blob instanceof Blob);return {width:1,height:1,close(){}};};
const storage=new Map();globalThis.location={pathname:'/design/7'};globalThis.localStorage={getItem:key=>storage.get(key)??null,setItem:(key,value)=>storage.set(key,value)};
globalThis.ResizeObserver=class{static all=[];constructor(fn){this.fn=fn;this.nodes=[];this.active=true;ResizeObserver.all.push(this);}observe(node){this.nodes.push(node);}disconnect(){this.active=false;}check(node){if(this.active&&this.nodes.includes(node))this.fn();}};
globalThis.MutationObserver=class{static all=[];constructor(fn){this.fn=fn;this.active=true;MutationObserver.all.push(this);}observe(){}disconnect(){this.active=false;}check(){if(this.active)this.fn();}};
const timers=new Map();let timerID=0;globalThis.setInterval=(fn,ms)=>{timers.set(++timerID,{fn,ms});return timerID;};globalThis.clearInterval=id=>timers.delete(id);
// Composer drafts persist in IndexedDB; memory keeps them so a test can see which saves happened.
const composeRecords=new Map(),composeWrites=[];
const database={createObjectStore(){},transaction(_store,mode){
 const tx={objectStore(){return {get:key=>operation('get',key),put:(value,key)=>operation('put',key,value),delete:key=>operation('delete',key)};}};
 const operation=(kind,key,value)=>{
  const request={};
  setImmediate(()=>{
   if(kind==='get')request.result=composeRecords.get(key);
   if(kind==='put'){composeRecords.set(key,value);composeWrites.push(key);}
   if(kind==='delete'){composeRecords.delete(key);composeWrites.push(key);}
   tx.oncomplete?.();
  });
  return request;
 };return tx;
}};
globalThis.indexedDB={open(name,version){const req={result:database};setImmediate(()=>req.onsuccess?.());return req;}};
globalThis.EventSource=class{static all=[];constructor(url){this.url=url;this.listeners={};this.readyState=0;this.closed=false;EventSource.all.push(this);}addEventListener(k,fn){this.listeners[k]=fn;}close(){this.closed=true;this.readyState=2;}emit(kind,seq,value){this.listeners[kind]?.({lastEventId:String(seq),data:JSON.stringify({chat:7,turn:70,run:700,...value})});}};

export {root,timers,composeRecords,composeWrites};
