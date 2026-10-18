package main

import (
	"strconv"
	"strings"
	"testing"
)

// The fixture executes the shipped module, including draw, connected input
// handlers and SSE listeners. Geometry is deterministic, not browser layout.
func designStreamScript(t *testing.T) string {
	d := mustConsoleAsset(t, "design.js")
	views := mustConsoleAsset(t, "views.js")
	views = views[strings.Index(views, "export const esc"):]
	views = strings.ReplaceAll(views, "export ", "")
	d = strings.Replace(d, "import * as V from '/static/views.js';", "const V=(()=>{"+views+";return {esc,md,empty,relative,stamp,timeTag,icons,sourceBox};})();", 1)
	return designStreamDOM + d + designStreamSetup + "\n{"
}

func TestConsoleDesignStreamView(t *testing.T) {
	runDesignJS(t, designStreamScript(t)+`
await draw();const source=EventSource.all.at(-1);
assert.equal(source.url,'/api/design/stream/7?turn=70&run=700');
source.emit('snapshot',0,{items:[]});source.onopen();
assert.match(status(),/실시간 응답/);
source.emit('update',1,{events:[fragment(1,'begin')]});
source.emit('update',2,{events:[fragment(2,'append','첫 조각 **<img src=x onerror=bad()>')]});
assert.equal(text(),'첫 조각 **<img src=x onerror=bad()>');
assert.equal(root.querySelector('.design-stream-text').children.length,0,'partial text never parses HTML');
assert.equal(detail.turns.at(-1).answer,undefined,'preview cannot become a saved answer');
source.emit('update',3,{events:[fragment(3,'append',' 두 번째'),fragment(3,'append',' 두 번째')]});
assert.match(text(),/첫 조각.*두 번째/);
source.emit('update',3,{events:[fragment(3,'append',' 두 번째')]});
source.emit('update',2,{events:[fragment(2,'append','old')]});
assert.equal(text(),'첫 조각 **<img src=x onerror=bad()> 두 번째','duplicate and stale seq ignored');
source.emit('update',4,{events:[fragment(4,'end')]});
assert.match(text(),/두 번째/);assert.equal(source.closed,false,'provider end is not final');
source.readyState=0;source.onerror();assert.match(status(),/재접속 중/);assert.match(text(),/두 번째/);
source.onopen();
source.emit('snapshot',4,{items:[{...fragment(4,'end','첫 조각 **<img src=x onerror=bad()> 두 번째')}]});
assert.equal(root.querySelectorAll('.design-stream-text').length,1,'reconnect snapshot replaces');
assert.match(text(),/두 번째/);
source.emit('update',5,{events:[fragment(5,'reset')]});assert.equal(text(),'');
source.emit('update',6,{events:[{...fragment(6,'begin'),attempt:2}]});
source.emit('update',7,{events:[{...fragment(7,'append','retry'),attempt:2}]});
source.emit('update',8,{events:[fragment(8,'append','stale attempt')]});assert.equal(text(),'retry');
source.emit('update',9,{events:[{...fragment(9,'append','commentary'),attempt:2,item:1,kind:'commentary'}]});
assert.equal(root.querySelectorAll('.design-stream-text').length,2);
source.emit('update',10,{events:[{...fragment(10,'begin'),request:2,attempt:1}]});assert.equal(text(),'','new request clears previous preview');
source.emit('update',11,{events:[{...fragment(11,'append','next'),request:2,attempt:1}]});
source.emit('update',12,{events:[{...fragment(12,'append','old request'),request:1,attempt:9}]});assert.equal(text(),'next');
source.emit('update',13,{events:[{seq:13,kind:'tool',op:'tool_call',call_id:'c',name:'read_file'}]});
const tool=root.querySelector('.design-stream-item summary').parentElement;tool.open=true;
assert.match(tool.textContent,/read_file · 실행 중/);
source.emit('update',14,{events:[{seq:14,kind:'tool',op:'tool_result',call_id:'c'}]});
assert.equal(root.querySelectorAll('details.design-stream-item').length,1);assert.equal(tool.open,true);assert.match(tool.textContent,/read_file · 완료/);
source.emit('update',15,{events:[{...fragment(15,'truncated'),request:2,attempt:1}]});assert.match(root.querySelector('.design-stream-items').textContent,/한도 도달/);
source.emit('update',16,{chat:8,events:[{...fragment(16,'append','other chat'),request:2}]});assert.equal(text(),'next');
source.emit('update',17,{run:701,events:[fragment(17,'append','old run')]});assert.equal(text(),'next');
// Stored final answer and real metadata replace, not concatenate with, preview.
const terminal=structuredClone(detail);terminal.turns.at(-1).answer='**저장된 답** <script>bad()</script>';
Object.assign(terminal.turns.at(-1),{answered_at:'2026-10-16T10:01:00Z',answered_model:'claude/actual',uncached:120,cached:30,output:9,context_used:150,context_window:1000});
terminal.chat.pending=false;detail=terminal;
source.emit('terminal',17,terminal);await tick();
assert.equal(source.closed,true);assert.equal(root.querySelectorAll('.design-stream').length,0);
assert.equal(root.querySelector('[data-message="70:answer"]').querySelector('strong').textContent,'저장된 답');
assert.equal(root.querySelectorAll('script').length,0);
assert.match(root.querySelector('[data-message="70:answer"]').textContent,/claude\/actual/);
assert.match(root.querySelector('[data-message="70:answer"]').textContent,/150 \/ 1.0k \(15%\)/);
assert.equal(reloads,1,'terminal refreshes full authoritative detail including input state');
source.emit('terminal',17,terminal);source.onerror();assert.equal(reloads,1,'final snapshot applied once');
const finalHTML=root.querySelector('.design-messages').innerHTML;
source.emit('update',99,{events:[fragment(99,'append','late')]});assert.equal(root.querySelector('.design-messages').innerHTML,finalHTML);
await draw();assert.equal(EventSource.all.length,1,'finished turn does not reconnect');
console.log('stream view: two live fragments, safe partial Markdown, seq/identity filtering, reconnect replacement, retry/request reset, tool lifecycle, truncation, stored final/metadata OK',process.version,process.platform,process.arch);
}`)
}

func TestConsoleDesignStreamReading(t *testing.T) {
	runDesignJS(t, designStreamScript(t)+`
await draw();let source=EventSource.all.at(-1);source.emit('snapshot',0,{items:[]});
const input=document.getElementById('design-text'),files=document.getElementById('design-files'),thread=document.getElementById('design-thread');
input.value='작성 중 한글';input.focus();input.selectionStart=3;input.selectionEnd=5;input.fire('compositionstart');
// Attach through the connected upload handler, rather than injecting state.
const file={name:'note.txt',type:'text/plain',size:3,arrayBuffer:async()=>new Uint8Array([97,98,99]).buffer};
document.getElementById('design-file-input').onchange({target:{files:[file],value:'x'}});await tick();await tick();
assert.equal(files.querySelectorAll('[data-remove-file]').length,1);const chip=files.children[0];
thread.scrollTop=80;thread.fire('scroll');const anchor=root.querySelector('[data-message="1:user"]');const before=anchor.getBoundingClientRect().top;
source.emit('update',1,{events:[fragment(1,'append','stream\n'.repeat(50))]});
assert.equal(thread.scrollTop,80);assert.equal(anchor.getBoundingClientRect().top,before);
assert.equal(document.getElementById('design-text'),input);assert.equal(document.activeElement,input);
assert.equal(input.value,'작성 중 한글');assert.equal(input.selectionStart,3);assert.equal(input.selectionEnd,5);assert.equal(files.children[0],chip);
// All connected size-changing controls use the same reading boundary.
 document.getElementById('design-draft-toggle').onclick();input.oninput();
 for(const observer of ResizeObserver.all)observer.check(root.querySelector('.design-input'));thread.fire('load');
 assert.equal(thread.scrollTop,80);assert.equal(anchor.getBoundingClientRect().top,before);
 files.querySelector('[data-remove-file]').onclick();assert.equal(thread.scrollTop,80);assert.equal(anchor.getBoundingClientRect().top,before);
 document.getElementById('design-file-input').onchange({target:{files:[file],value:''}});await tick();await tick();const nextChip=files.children[0];
 assert.equal(thread.scrollTop,80);assert.equal(anchor.getBoundingClientRect().top,before);
 assert.equal(root.querySelector('.design-stream-jump').hidden,false,'jump is reachable in fixed heading, not below unread response');
assert.equal(root.querySelector('.design-stream-jump').parentElement,root.querySelector('.design-heading'));
input.onkeydown({key:'Enter',ctrlKey:true,isComposing:true,preventDefault(){throw Error('IME submitted');}});
assert.equal(posts.length,0);
await draw();assert.equal(EventSource.all.length,1);assert.equal(document.activeElement,input);assert.equal(files.children[0],nextChip);assert.equal(thread.scrollTop,80);
root.querySelector('.design-stream-jump').onclick();assert.equal(thread.scrollTop,thread.scrollHeight-thread.clientHeight);
source.emit('update',2,{events:[fragment(2,'append','more\n'.repeat(30))]});assert.equal(thread.scrollTop,thread.scrollHeight-thread.clientHeight,'bottom follows growing response');
assert.equal(root.querySelector('.design-stream-jump').hidden,true);
const messages=root.querySelector('.design-messages'),expanded=document.createElement('p');expanded.textContent='loaded content\n'.repeat(40);messages.append(expanded);
for(const observer of ResizeObserver.all)observer.check(messages);assert.equal(thread.scrollTop,thread.scrollHeight-thread.clientHeight,'observed external growth follows bottom');
const loaded=document.createElement('p');loaded.textContent='image load\n'.repeat(40);messages.append(loaded);thread.fire('load');assert.equal(thread.scrollTop,thread.scrollHeight-thread.clientHeight,'load event follows bottom');
source.readyState=2;source.onerror();assert.match(status(),/연결 실패/);assert.match(text(),/more/);
// Run replacement closes the old source, clears its identity and ignores late events.
detail.turns.at(-1).run_id=701;await draw();const next=EventSource.all.at(-1);assert.notEqual(next,source);assert.equal(source.closed,true);
source.emit('update',999,{events:[fragment(999,'append','old source')]});assert.equal(text(),'');
next.emit('snapshot',0,{run:701,items:[]});next.emit('update',1,{run:701,events:[fragment(1,'append','new run')]});assert.equal(text(),'new run');
// Another conversation has independent content and a different source.
location.pathname='/design/8';detail={chat:{id:8,pending:true},turns:[{id:80,text:'other',delivery:'running',run_id:800,created_at:'2026-10-16T10:00:00Z'}]};await draw(8);
assert.equal(document.getElementById('design-thread').scrollTop,document.getElementById('design-thread').scrollHeight-document.getElementById('design-thread').clientHeight,'new conversation starts at bottom');
 const other=EventSource.all.at(-1);assert.equal(next.closed,true);other.emit('snapshot',1,{chat:8,turn:80,run:800,items:[fragment(1,'append','chat eight')]});
next.emit('update',2,{run:701,events:[fragment(2,'append','leak')]});assert.equal(text(),'chat eight');
// Stop success closes streaming immediately, even before the full detail read.
document.getElementById('design-send').onclick();await tick();assert.equal(other.closed,true);assert.match(status(),/생성 정지/);assert.equal(text(),'');assert.equal(posts.at(-1).path,'/design/stop');
// Screen departure closes sources and all view timers; callbacks cannot mutate the next screen.
detail.turns.at(-1).run_id=801;await draw(8);const leaving=EventSource.all.at(-1);
location.pathname='/projects';root.innerHTML='<p>projects</p>';for(const observer of MutationObserver.all)observer.check();
assert.equal(leaving.closed,true);assert.equal(timers.size,0);leaving.emit('update',5,{chat:8,turn:80,run:801,events:[fragment(5,'append','late')]});assert.equal(root.textContent,'projects');
console.log('stream reading: anchor/bottom/jump, connected composer/focus/selection/composition/attachment, same-chat redraw, run/chat separation, Stop and departure/timer cleanup OK',process.version,process.platform,process.arch);
}`)
	// Two simultaneous tabs have independent module instances, documents and URLs.
	script := strings.TrimSuffix(designStreamScript(t), "\n{")
	script = strings.Replace(script, "import assert from 'node:assert/strict';", "const assert=globalThis.assert;", 1)
	script = strings.Replace(script, "export function create(", "function create(", 1)
	runDesignJS(t, `import assert from 'node:assert/strict';
import vm from 'node:vm';
const script=`+strconv.Quote(script)+`;
async function open(chat) {
 const context=vm.createContext({assert,console,TextEncoder,TextDecoder,btoa,setImmediate,structuredClone,chat});
 await vm.runInContext('(async()=>{'+script+`+strconv.Quote(`
 location.pathname='/design/'+chat;detail.chat.id=chat;
 const turn=detail.turns.at(-1);turn.id=chat*10;turn.run_id=chat*100;
 await draw(chat);const source=EventSource.all.at(-1);
 globalThis.tab={source,text,
  emit(seq,value){source.emit('update',seq,{chat,turn:turn.id,run:turn.run_id,...value});},
  close(){location.pathname='/projects';root.replaceChildren();for(const o of MutationObserver.all)o.check();},
  timers(){return timers.size;}};
})()`)+`,context);
 return context.tab;
}
const [a,b]=await Promise.all([open(7),open(8)]);
const part=(seq,text)=>({seq,request:1,attempt:1,item:0,kind:'reply',op:'append',text});
a.emit(1,{events:[part(1,'seven')]});b.emit(1,{events:[part(1,'eight')]});
a.emit(2,{chat:8,turn:80,run:800,events:[part(2,'wrong')]});
b.emit(2,{chat:7,turn:70,run:700,events:[part(2,'wrong')]});
assert.equal(a.text(),'seven');assert.equal(b.text(),'eight');
a.close();assert.equal(a.source.closed,true);assert.equal(a.timers(),0);assert.equal(b.source.closed,false);assert.ok(b.timers()>0);
b.emit(2,{events:[part(2,' continues')]});assert.equal(b.text(),'eight continues');b.close();assert.equal(b.timers(),0);
console.log('simultaneous independent tab documents: chat/run isolation, one departure leaves the other streaming OK',process.version,process.platform,process.arch);
`)
}

const designStreamSetup = `
let detail={chat:{id:7,pending:true},turns:[
 ...Array.from({length:6},(_,i)=>({id:i+1,text:'old question '+i,answer:'old answer\n'.repeat(10),created_at:'2026-10-16T09:00:00Z'})),
 {id:70,text:'question',delivery:'running',run_id:700,created_at:'2026-10-16T10:00:00Z'}]};
const config={roles:{designer:[{provider:'codex',model:'actual',effort:'high'}]},models:{codex:[],claude:[],xai:[]}};
let reloads=0;const posts=[];
const api=create(async path=>{
 if(path==='/api/design')return {chats:[detail.chat]};
 if(path==='/api/settings')return config;
 if(path==='/api/settings/models')return config.models;
 if(path.startsWith('/api/log/'))return [];
 return structuredClone(detail);
},async(path,payload)=>{posts.push({path,payload});return {status:200};},()=>{},e=>{throw e;},async()=>{reloads++;await draw();},()=>0);
const draw=(id=detail.chat.id)=>api.draw(root,id,'running',()=>location.pathname==='/design/'+id);
const fragment=(seq,op,text='')=>({seq,request:1,attempt:1,item:0,kind:'reply',op,text});
const text=()=>root.querySelectorAll('.design-stream-text').map(n=>n.textContent).join('');
const status=()=>root.querySelector('.design-stream-status')?.textContent||'';
const tick=()=>new Promise(resolve=>setImmediate(resolve));
`

const designStreamDOM = `import assert from 'node:assert/strict';
const decode=s=>s.replace(/&(?:amp|lt|gt|quot|#39);/g,c=>({'&amp;':'&','&lt;':'<','&gt;':'>','&quot;':'"','&#39;':"'"}[c]));
class Element {
 constructor(tag='div'){this.tagName=tag;this.children=[];this.attrs={};this.style={setProperty(k,v){this[k]=v;}};this.listeners={};this.dataset={};this.value='';this.scrollTop=0;this.hidden=false;this.disabled=false;this._html='';}
 get id(){return this.attrs.id;}get parentElement(){return this.parent;}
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
 set innerHTML(html){this.replaceChildren();this._html=html;const stack=[this];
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
  const id=s.match(/#([\w-]+)/);if(id&&this.id!==id[1])return false;const cls=s.match(/\.([\w-]+)/);if(cls&&!this.className.split(' ').includes(cls[1]))return false;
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
globalThis.document={createElement:tag=>new Element(tag),getElementById:id=>root.querySelector('#'+id),querySelector:q=>root.querySelector(q),querySelectorAll:q=>root.querySelectorAll(q),activeElement:null};
const storage=new Map();globalThis.location={pathname:'/design/7'};globalThis.localStorage={getItem:key=>storage.get(key)??null,setItem:(key,value)=>storage.set(key,value)};
globalThis.ResizeObserver=class{static all=[];constructor(fn){this.fn=fn;this.nodes=[];this.active=true;ResizeObserver.all.push(this);}observe(node){this.nodes.push(node);}disconnect(){this.active=false;}check(node){if(this.active&&this.nodes.includes(node))this.fn();}};
globalThis.MutationObserver=class{static all=[];constructor(fn){this.fn=fn;this.active=true;MutationObserver.all.push(this);}observe(){}disconnect(){this.active=false;}check(){if(this.active)this.fn();}};
const timers=new Map();let timerID=0;globalThis.setInterval=fn=>{timers.set(++timerID,fn);return timerID;};globalThis.clearInterval=id=>timers.delete(id);
globalThis.EventSource=class{static all=[];constructor(url){this.url=url;this.listeners={};this.readyState=0;this.closed=false;EventSource.all.push(this);}addEventListener(k,fn){this.listeners[k]=fn;}close(){this.closed=true;this.readyState=2;}emit(kind,seq,value){this.listeners[kind]?.({lastEventId:String(seq),data:JSON.stringify({chat:7,turn:70,run:700,...value})});}};
`

func TestConsoleDesignDrawState(t *testing.T) {
	runDesignJS(t, designStreamScript(t)+`
 const hostile='<img src=x onerror="bad()"> "javascript:bad()"';
 detail.chat.title=hostile;detail.chat.context_model='claude/old';detail.chat.context_turn=1;detail.chat.context_used=100;detail.chat.context_window=1000;
 Object.assign(detail.turns[0],{text:hostile,answered_model:hostile});
 detail.turns.push({id:90,kind:'review',text:hostile,answer:'reviewed'},{id:91,kind:'revise',text:'# Review findings\n설계 리뷰 r2 (run 42)\n'+hostile,answer:'revised'});
 detail.draft={design:'draft content',tasks:[]};await draw();
 for(const n of [root.querySelector('.design-heading h2'),root.querySelector('.design-chat strong'),root.querySelector('[data-message="1:user"]').querySelector('.design-message'),root.querySelector('[data-message="1:answer"] small'),root.querySelector('[data-message="90:system"] p')])assert.ok(n.textContent.includes(hostile));
 assert.equal(root.querySelectorAll('img').length,0);assert.equal(root.querySelectorAll('[onerror]').length,0);assert.equal(root.querySelectorAll('a').some(n=>(n.getAttribute('href')||'').startsWith('javascript:')),false);
 const system=root.querySelector('[data-message="91:system"]');assert.equal(system.className,'design-system');assert.equal(system.querySelector('details').getAttribute('open'),undefined);assert.equal(system.querySelector('.source-text').textContent,'# Review findings\n설계 리뷰 r2 (run 42)\n'+hostile);assert.equal(root.querySelector('[data-message="90:system"]').querySelector('details'),null);
 assert.match(document.getElementById('design-context').textContent,/다음 요청에서 확인.*마지막 완료 요청.*claude\/old/);
 detail.chat.context_model='codex/actual';await draw();assert.doesNotMatch(document.getElementById('design-context').textContent,/다음 요청에서 확인/);
 config.roles.designer[0].model='changed';await draw();assert.match(document.getElementById('design-model').textContent,/changed/);assert.match(document.getElementById('design-context').textContent,/다음 요청에서 확인/);
 detail.chat.context_model='';await draw();assert.match(document.getElementById('design-context').textContent,/측정값 없음/);detail.chat.context_model='codex/changed';detail.chat.context_window=0;await draw();assert.match(document.getElementById('design-context').textContent,/창 크기 미확인/);
 const input=document.getElementById('design-text');input.value='typing';input.selectionStart=2;input.selectionEnd=4;input.focus();
 let detached=false,writes=[];for(const method of ['remove','replaceChildren','replaceWith']){const original=Element.prototype[method];Element.prototype[method]=function(...args){const result=original.apply(this,args);detached ||= !input.isConnected;return result;};}
 for(const key of ['value','selectionStart','selectionEnd']){let value=input[key];Object.defineProperty(input,key,{get:()=>value,set:v=>{writes.push(key);value=v;}});}
 input.focus=()=>writes.push('focus');detail.turns[0].answer+=' changed';detail.draft.design+=' changed';await draw();
 assert.equal(detached,false);assert.deepEqual(writes,[]);assert.equal(document.activeElement,input);assert.equal(input.value,'typing');assert.equal(input.selectionStart,2);assert.equal(input.selectionEnd,4);
 const toggle=document.getElementById('design-draft-toggle');assert.equal(toggle.getAttribute('aria-expanded'),'true');assert.equal(toggle.getAttribute('aria-label'),'초안 닫기');toggle.onclick();assert.equal(toggle.getAttribute('aria-expanded'),'false');assert.equal(toggle.getAttribute('aria-label'),'초안 열기');
 const tabs=()=>root.querySelectorAll('[data-draft-tab]');assert.equal(root.querySelector('.panel-tabs').getAttribute('aria-label'),'초안 보기');assert.equal(tabs()[0].getAttribute('aria-pressed'),'true');tabs()[2].onclick();await tick();assert.equal(tabs()[2].getAttribute('aria-pressed'),'true');assert.equal(tabs()[0].getAttribute('aria-pressed'),'false');
 let copied;Object.defineProperty(globalThis,'navigator',{value:{clipboard:{writeText:async value=>copied=value}},configurable:true});
 assert.equal(document.getElementById('design-copy').getAttribute('aria-label'),'초안 JSON 복사');await document.getElementById('design-copy').onclick();assert.deepEqual(JSON.parse(copied),detail.draft);
 // Goal identifier is escaped in both its attribute and visible text.
 detail.chat.goal_id=hostile;await draw();const link=root.querySelector('[data-design-goal]');assert.equal(link.dataset.designGoal,hostile);assert.ok(link.textContent.includes(hostile));assert.equal(link.getAttribute('href'),'/projects');assert.equal(link.getAttribute('onerror'),undefined);assert.equal(root.querySelector('img'),null);
 console.log('PASS escaped title/user/model/system/Goal outputs, review/revise details, role context, uninterrupted composer with no setter/focus writes, draft ARIA and JSON copy');
 }`)
}

func TestConsoleDesignProgressBehavior(t *testing.T) {
	script := strings.Replace(designStreamScript(t), "if(path.startsWith('/api/log/'))return [];", "if(path.startsWith('/api/log/')){logReads++;if(logFault)throw Error('log unavailable');return logs;}", 1)
	runDesignJS(t, "let logReads=0,logFault=false,logs=[];\n"+script+`
 let now=Date.parse('2026-10-16T10:00:01Z');Date.now=()=>now;
 detail.turns=detail.turns.slice(-1);await draw();await tick();
 const p=root.querySelector('.design-progress'),head=p.querySelector('button'),line=()=>p.querySelector('.design-progress-text').textContent;
 assert.equal(head.getAttribute('aria-expanded'),'false');assert.match(line(),/시작하는 중 · 1초/);
 now+=1000;for(const fn of timers.values())fn();assert.match(line(),/2초/);
 await api.log({goal:'theora-designer',task:'designer',runs:[{run:700,events:[{seq:1,kind:'tool_call',call:'a',label:'read_file',text:'path.go'}]}]});
 assert.match(line(),/파일을 읽는 중 · path.go/);
 await api.log({goal:'theora-designer',task:'designer',runs:[{run:700,events:[{seq:2,kind:'tool_result',call:'a'}]}]});assert.match(line(),/모델 응답을 기다리는 중/);
 head.onclick();const log=p.querySelector('.design-progress-log');log.scrollTop=43;detail.turns[0].text+=' changed';await draw();assert.equal(root.querySelector('.design-progress'),p);assert.equal(head.getAttribute('aria-expanded'),'true');assert.equal(log.hidden,false);assert.equal(log.scrollTop,43);
 logFault=true;await api.refreshLogs();assert.match(log.querySelector('.error-text').textContent,/로그를 불러오지 못했습니다: log unavailable/);assert.equal(log.querySelector('.error-text').hidden,false);
 logFault=false;await api.refreshLogs();assert.equal(log.querySelector('.error-text').hidden,true);
 detail.chat.stopping=true;await draw();const sendButton=document.getElementById('design-send');assert.equal(sendButton.disabled,true);assert.equal(sendButton.getAttribute('aria-label'),'생성 정리 중');assert.equal(sendButton.hidden,false);await sendButton.onclick();assert.equal(posts.length,0);detail.chat.stopping=false;
 detail.turns[0].answer='finished';detail.turns[0].answered_at='2026-10-16T10:00:05Z';await draw();assert.match(line(),/5초 동안 작업/);assert.equal(timers.size,0);
 // A completed run first encountered here fetches its log once; redraw reuses it.
 detail.turns[0].run_id=701;const before=logReads;await draw();await tick();await draw();await tick();assert.equal(logReads,before+1);assert.equal(timers.size,0);
 detail.turns=[{id:80,text:'not started',created_at:'2026-10-16T10:00:00Z'}];await api.draw(root,7,'stopped',()=>true);assert.match(root.querySelector('.design-progress-text').textContent,/엔진이 꺼져 있습니다/);
 console.log('PASS progress start/tool/path/wait/elapsed, DOM/open/log scroll retention, log error, completed duration and one initial final read, clock termination, engine off');
 }`)
}
