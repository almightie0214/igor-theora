import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
import vm from 'node:vm';
const read=name=>readFile(new URL(name,import.meta.url),'utf8');
const dataURL=text=>'data:text/javascript;base64,'+Buffer.from(text).toString('base64');
let views=await read('console/views.js');
for(const name of ['graph','table'])views=views.replace(`'./${name}.js'`,JSON.stringify(dataURL(await read(`console/${name}.js`))));
const {md}=await import(dataURL(views));
const block=(language,raw)=>'```'+language+'\n'+raw+'\n```';
function visual(raw,language='html') {
 const html=md(block(language,raw));
 const frame=/^<iframe class="md-visual" sandbox="allow-scripts" src="(\/visual#[^"]*)" title="그림"><\/iframe>$/.exec(html);
 assert.ok(frame,'exactly one sandboxed iframe with a same-origin /visual URL');
 assert.doesNotMatch(html,/allow-same-origin|<script|<svg/);
 const payload=decodeURIComponent(frame[1].slice('/visual#'.length));
 assert.ok(payload.endsWith(raw),'payload must retain the complete original source');
 return payload;
}
async function blocks() {
 const raw='<svg viewBox="0 0 20 20"><text>" < & \' &lt; &amp; &#39; &quot;</text></svg>';
 for(const language of ['svg','html'])visual(raw,language);
 visual('"><script>parent.document.body.innerHTML="bad"</script>');
 for(const language of ['go','','SVG','html ','svg extra']) {
  assert.equal(md(block(language,raw)),`<pre><code>${raw.replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]))}</code></pre>`);
 }
 // Count decoded content, not the longer escaped form, and accept the exact limit.
 visual('&'.repeat(200000),'svg');
 const large=md(block('svg','x'.repeat(200001)));
 assert.ok(large.startsWith('<pre><code>'));assert.doesNotMatch(large,/<iframe/);
 const head=visual('<button onclick="this.textContent++">0</button>');
 assert.match(head,/background:transparent/);assert.match(head,/font:/);
 assert.ok(head.includes(':root{}'),'node rendering must work without a document');
 const names=['--text','--text-sub','--bg-sub','--line','--accent','--done','--warn','--blocked'];
 globalThis.document={documentElement:{}};
 globalThis.getComputedStyle=element=>{
  assert.equal(element,document.documentElement);
  return {colorScheme:scheme,getPropertyValue:name=>{assert.ok(names.includes(name));return '#123456';}};
 };
 let scheme;
 try {
  for(scheme of ['light','dark']) {
   const themed=visual(raw);
   for(const name of names)assert.ok(themed.includes(`${name}:#123456;`));
   assert.ok(themed.includes(`color-scheme:${scheme};`),'iframe must match the console color scheme');
  }
 } finally {delete globalThis.document;delete globalThis.getComputedStyle;}
 // Execute the shipped height notifier and loader, without claiming browser CSP/layout coverage.
 const events={},sent=[],root={scrollHeight:123},writes=[];let resize;
 const context=vm.createContext({
  document:{documentElement:root,open:()=>writes.push('open'),write:value=>writes.push(value),close:()=>writes.push('close')},
  location:{hash:'#'+encodeURIComponent(head)},parent:{postMessage:(data,target)=>sent.push([data.mdVisualHeight,target])},
  addEventListener:(name,fn)=>events[name]=fn,
  ResizeObserver:class {constructor(fn){resize=fn;}observe(element){assert.equal(element,root);}}
 });
 const loader=await read('console/visual.html');
 vm.runInContext(loader.match(/<script>([\s\S]*?)<\/script>/)[1],context);
 assert.deepEqual(writes,['open',head,'close']);
 vm.runInContext(head.match(/<script>([\s\S]*?)<\/script>/)[1],context);
 assert.equal(vm.runInContext('const width=300,height=200;let content="widget";[width,height,content].join(":")',context),'300:200:widget','shipped scripts must not occupy widget global lexical names');
 events.load();root.scrollHeight=456;resize();assert.deepEqual(sent,[[123,'*'],[456,'*']]);
 console.log('PASS light/dark color-scheme and widget height/content declarations in the loader/notifier VM context');
 console.log('PASS svg/html sandbox + encoded original, hostile attributes, exact 200000-character limit/fallbacks, theme variables, loader and load/resize notifier');
}
async function height() {
 const script=await read('console/console.js');
 const start=script.indexOf("window.addEventListener('message',");
 assert.ok(start>=0,'console must register the height handler');
 const end=script.indexOf("window.addEventListener('popstate',",start);
 assert.ok(end>start);
 let listener,frames=[];
 vm.runInNewContext(script.slice(start,end),{
  window:{addEventListener:(name,fn)=>{assert.equal(name,'message');listener=fn;}},
  document:{querySelectorAll:selector=>{assert.equal(selector,'iframe.md-visual');return frames;}}
 });
 const a={contentWindow:{},style:{height:'150px'}},b={contentWindow:{},style:{height:'150px'}};
 frames=[a,b];
 const send=(source,value)=>listener({source,data:{mdVisualHeight:value}});
 send(a.contentWindow,234);assert.equal(a.style.height,'234px');assert.equal(b.style.height,'150px');
 send(b.contentWindow,1000);assert.equal(b.style.height,'800px');assert.equal(a.style.height,'234px');
 for(const value of ['600',null,undefined,{},[],NaN,Infinity,-1])send(a.contentWindow,value);
 listener({source:a.contentWindow,data:null});listener({source:a.contentWindow,data:'other message'});
 send({},700);assert.equal(a.style.height,'234px');assert.equal(b.style.height,'800px');
 frames=[b];send(a.contentWindow,100);assert.equal(a.style.height,'234px');
 frames=[];send(b.contentWindow,100);assert.equal(b.style.height,'800px');
 console.log('PASS real message listener: source identity, per-frame height, 800px cap, invalid values/unrelated/removed frames ignored');
}
function markdown() {
 const raw='<script>alert(1)</script> <img src=x onerror="bad"> & \' "';
 const html=md(raw+' [bad](javascript:alert) [mail](mailto:a@b) [data](data:text/html,bad)');
 assert.ok(html.includes('&lt;script&gt;'));assert.ok(html.includes('&amp; &#39; &quot;'));
 assert.doesNotMatch(html,/<script|<img|<a /);
 for(const c of [...Array.from({length:32},(_,i)=>String.fromCharCode(i)),String.fromCharCode(127),'\\',' '])for(const url of ['javascript:bad','mailto:a@b','data:text/html,bad','https://ok.invalid'])assert.doesNotMatch(md('[bad]('+c+url+')'),/<a /);
 for(const url of ['http://example.invalid','https://example.invalid','/doc','./doc','../doc','doc.md'])assert.ok(md('[open]('+url+')').includes('<a href="'+url+'" rel="noopener noreferrer">open</a>'));
 const syntax=md('# Head\n\n**bold** and `code`\n\n- [x] done\n- [ ] next\n\n1. ordered\n\n> quoted\n\n| A | B |\n| --- | --- |\n| one | two |\n\n'+block('','<raw>'));
 for(const tag of ['<h1>','<strong>','<code>','<ul>','<ol>','<blockquote>','<thead>','<pre>',' checked'])assert.ok(syntax.includes(tag),tag);
 assert.ok(syntax.includes('&lt;raw&gt;'));assert.doesNotMatch(syntax,/<raw>/);
 assert.equal(md('before <svg></svg>\n\n'+block('html','<b>widget</b>')+'\n\nafter <b>text</b>').match(/<iframe /g).length,1);
 console.log('PASS Markdown: raw HTML stays escaped, unsafe URLs/C0 controls rejected, syntax retained around visual blocks');
}
const mode=process.argv[2];
if(!mode || mode==='blocks')await blocks();
if(!mode || mode==='height')await height();
if(!mode || mode==='markdown')markdown();
console.log(`Environment: ${process.version} ${process.platform}/${process.arch}; shipped views.js/console.js/visual.html; browser behavior NOT tested`);
