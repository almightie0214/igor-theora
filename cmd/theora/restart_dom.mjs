import assert from 'node:assert/strict';
const decode=s=>s.replace(/&(?:amp|lt|gt|quot|#39);/g,c=>({'&amp;':'&','&lt;':'<','&gt;':'>','&quot;':'"','&#39;':"'"}[c]));
class Element {
 constructor(tag='div'){this.tagName=tag;this.children=[];this.attrs={};this.style={setProperty(k,v){this[k]=v;}};this.listeners={};this.dataset={};this.value='';this.selectionStart=0;this.selectionEnd=0;this.selectionDirection='none';this.scrollTop=0;this.scrollLeft=0;this.hidden=false;this.disabled=false;this._html='';}
 get id(){return this.attrs.id;}get parentElement(){return this.parent;}
 get nodeType(){return this.tagName==='#text'?3:1;}
 get nodeName(){return this.tagName.toUpperCase();}
 get data(){return this._text||'';}set data(value){this._text=String(value);}
 get childNodes(){
  if(!this._text||this.nodeType===3)return this.children;
  if(!this.leadingText){const owner=this;this.leadingText={nodeType:3,nodeName:'#text',get data(){return owner._text;},get parentElement(){return owner;}};}
  return [this.leadingText,...this.children];
 }
 setSelectionRange(start,end,direction='none'){this.selectionStart=start;this.selectionEnd=end;this.selectionDirection=direction;}
 get isConnected(){return this===root||!!this.parent?.isConnected;}
 get className(){return this.attrs.class||'';}set className(v){this.attrs.class=v;}
 get classList(){return {toggle:(name,on)=>{const names=new Set(this.className.split(' '));if(on)names.add(name);else names.delete(name);this.className=[...names].join(' ');}};}
 setAttribute(k,v){this.attrs[k]=String(v);if(k==='hidden')this.hidden=true;if(k.startsWith('data-'))this.dataset[k.slice(5).replace(/-([a-z])/g,(_,c)=>c.toUpperCase())]=v;}
 getAttribute(k){return this.attrs[k];}removeAttribute(k){delete this.attrs[k];}toggleAttribute(k,on){if(on)this.setAttribute(k,'');else this.removeAttribute(k);}
 append(...nodes){for(const n of nodes){n.remove();n.parent=this;this.children.push(n);}}
 prepend(n){n.remove();n.parent=this;this.children.unshift(n);}
 remove(){if(this.parent){this.parent.children=this.parent.children.filter(n=>n!==this);this.parent=null;}}
 replaceChildren(...nodes){for(const n of this.children)n.parent=null;this.children=[];this.append(...nodes);this._html='';}
 replaceWith(n){const p=this.parent;if(!p)return;const i=p.children.indexOf(this);n.remove();p.children[i]=n;n.parent=p;this.parent=null;}
 set innerHTML(html){this.replaceChildren();this.scrollTop=0;this.scrollLeft=0;this._html=html;const stack=[this];
  for(const token of html.match(/<[^>]*>|[^<]+/g)||[]){
   if(token.startsWith('</')){if(stack.length>1)stack.pop();continue;}
   if(token.startsWith('<')){const tag=token.match(/^<([\w-]+)/)?.[1];if(!tag)continue;const n=new Element(tag);
    for(const a of token.matchAll(/([\w-]+)(?:="([^"]*)")?/g)){if(a[1]!==tag)n.setAttribute(a[1],decode(a[2]||''));}
    stack.at(-1).append(n);if(!/\/>$/.test(token)&&!['input','img','br','hr'].includes(tag))stack.push(n);
   }else {const n=new Element('#text');n._text=decode(token);stack.at(-1).append(n);}
  }
 }
 get innerHTML(){return this._html;}
 set textContent(v){this.replaceChildren();this._text=String(v??'');}
 get textContent(){return (this._text||'')+this.children.map(n=>n.textContent).join('');}
 matches(s){const attr=s.match(/\[([\w-]+)(?:=["']?([^\]"']+)["']?)?\]/);if(attr&&(this.attrs[attr[1]]===undefined||(attr[2]!==undefined&&this.attrs[attr[1]]!==attr[2])))return false;
  const id=s.match(/#([\w-]+)/);if(id&&this.id!==id[1])return false;for(const [,cls] of s.matchAll(/\.([\w-]+)/g))if(!this.className.split(' ').includes(cls))return false;
  const tag=s.match(/^[\w-]+/);return !tag||this.tagName===tag[0];
 }
 querySelectorAll(query){const parts=query.split(',');const result=[];const walk=n=>{for(const c of n.children){if(parts.some(s=>{const p=s.trim().split(/\s+/);return c.matches(p.at(-1))&&(p.length===1||c.parent?.matches(p[0]));}))result.push(c);walk(c);}};walk(this);return result;}
 querySelector(q){return this.querySelectorAll(q)[0]||null;}
 addEventListener(k,fn){(this.listeners[k]??=[]).push(fn);}removeEventListener(k,fn){this.listeners[k]=(this.listeners[k]||[]).filter(f=>f!==fn);}
 fire(k,e={}){for(const f of this.listeners[k]||[])f(e);}
 focus(){document.activeElement=this;}contains(n){return n===this||this.children.some(c=>c.contains(n));}scrollIntoView(){}
 get height(){if(this.hidden)return 0;if(this.tagName==='#text')return 20*Math.max(1,Math.ceil((this._text||'').length/40));return Math.max(20,this.children.reduce((n,c)=>n+c.height,0));}
 get clientHeight(){return this.id==='design-thread'?160:28;}get scrollHeight(){return this.id==='design-thread'?this.children.reduce((n,c)=>n+c.height,0):this.height;}
 getBoundingClientRect(){let top=0;if(this.id!=='design-thread'&&this.parent){top=this.parent.getBoundingClientRect().top-this.parent.scrollTop;for(const c of this.parent.children){if(c===this)break;top+=c.height;}}return {top,bottom:top+this.height};}
}
const root=new Element('main');
const documentListeners={};
const selection={anchorNode:null,anchorOffset:0,focusNode:null,focusOffset:0,setBaseAndExtent(anchorNode,anchorOffset,focusNode,focusOffset){Object.assign(this,{anchorNode,anchorOffset,focusNode,focusOffset});}};
globalThis.document={addEventListener(type,fn){(documentListeners[type]??=[]).push(fn);},removeEventListener(type,fn){documentListeners[type]=(documentListeners[type]||[]).filter(listener=>listener!==fn);},getSelection:()=>selection,createElement:tag=>new Element(tag),getElementById:id=>root.querySelector('#'+id),querySelector:q=>root.querySelector(q),querySelectorAll:q=>root.querySelectorAll(q),activeElement:null};
const storage=new Map();globalThis.location={pathname:'/design/7'};globalThis.localStorage={getItem:key=>storage.get(key)??null,setItem:(key,value)=>storage.set(key,value)};
globalThis.ResizeObserver=class{static all=[];constructor(fn){this.fn=fn;this.nodes=[];this.active=true;ResizeObserver.all.push(this);}observe(node){this.nodes.push(node);}disconnect(){this.active=false;}check(node){if(this.active&&this.nodes.includes(node))this.fn();}};
globalThis.MutationObserver=class{static all=[];constructor(fn){this.fn=fn;this.active=true;MutationObserver.all.push(this);}observe(){}disconnect(){this.active=false;}check(){if(this.active)this.fn();}};
const timers=new Map();let timerID=0;globalThis.setInterval=fn=>{timers.set(++timerID,fn);return timerID;};globalThis.clearInterval=id=>timers.delete(id);
globalThis.EventSource=class{static all=[];constructor(url){this.url=url;this.listeners={};this.readyState=0;this.closed=false;EventSource.all.push(this);}addEventListener(k,fn){this.listeners[k]=fn;}close(){this.closed=true;this.readyState=2;}emit(kind,seq,value){this.listeners[kind]?.({lastEventId:String(seq),data:JSON.stringify({chat:7,turn:70,run:700,...value})});}};

const document=globalThis.document;export {root,document,Element};
