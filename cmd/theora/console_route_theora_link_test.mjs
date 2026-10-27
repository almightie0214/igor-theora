import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
import * as F from './console_dom_fixture.mjs';
import './rows_dom.mjs';
const {boot,run,flush,move,$,document,apiOverrides,requests,V,Element,body}=F;
globalThis.document=document;
globalThis.designViews=V;
Object.defineProperty(globalThis,'location',{configurable:true,get:()=>F.location});
globalThis.window={matchMedia:()=>({matches:false}),addEventListener(){}};
globalThis.localStorage={getItem:()=>null,setItem(){}};
globalThis.ResizeObserver=class {observe(){}disconnect(){}};
globalThis.MutationObserver=class {observe(){}disconnect(){}};
const code=(await readFile(new URL('./console/design.js',import.meta.url),'utf8')).replace("import * as V from '/static/views.js';",'const V=globalThis.designViews;');
const D=await import('data:text/javascript;base64,'+Buffer.from(code).toString('base64'));
const model={provider:'codex',model:'fixture',effort:'high',context_tokens:200000};
apiOverrides.set('/api/settings',{revision:'r0',accounts:[],roles:{reviewer:[model]},models:{codex:[{id:'fixture',reasoning_efforts:['high']}]},models_shown:[],limits:{},cache:{},telegram:{},assistant:{name:''}});
const same='theora://design/3';
const answer=[
 `${same} theora://design/2?project=alpha theora://design/3?project=Beta theora://design/2?project=Gamma theora://tasks theora://done`,
 '# '+same,
 '- '+same+'\n  - '+same,
 '> '+same,
 '**'+same+'**',
 '| '+same+' | other |\n| --- | --- |\n| '+same+' | cell |'
].join('\n\n');
const chats=[['B',1],['B',3],['A',2]].map(([project,id])=>({id,project,project_name:project==='B'?'Beta':'Alpha',title:project+' chat '+id}));
apiOverrides.set('/api/design',{chats});
for(const chat of chats)apiOverrides.set(`/api/design/${chat.id}?project=${chat.project}`,{chat:{...chat,model},turns:[{id:10,text:'question',delivery:'done',answer:chat.id===1?answer:chat.project+' unique answer '+chat.id}],drafts:chat.id===1?[{id:'g',revision:1,body:{design:same,tasks:[]}}]:[]});
boot('http://fixture.invalid/design/1?source=B',undefined,false,D);
await flush();
function link(root,href,text) {
 const node=root.querySelectorAll('a').find(a=>a.getAttribute('href')===href&&a.textContent===text);
 assert.ok(node,`missing ${text} → ${href}`);return node;
}
async function click(node,prevented=true) {
 assert.ok(node?.isConnected,'click must target a rendered link');
 let event;node.addEventListener('click',e=>event=e);
 const context=F.context,snapshotReads=requests.filter(p=>p==='/api/snapshot').length;
 node.click();await flush();
 assert.ok(event,'the link did not dispatch its click');
 assert.equal(!!event.defaultPrevented,prevented);
 assert.equal(F.context,context,'navigation rebooted the console');
 assert.equal(requests.filter(p=>p==='/api/snapshot').length,snapshotReads,'navigation reloaded the snapshot');
}
const messages=()=>document.querySelector('.design-messages');
for(const selector of ['p','h1','li','li li','blockquote','strong','thead','td']) {
 const root=messages().querySelector('.design-answer').querySelector(selector);assert.ok(root,selector);
 assert.ok(root.querySelectorAll('a').some(a=>a.getAttribute('href')==='/design/3?source=B'&&a.textContent==='대화 3'),selector+' lost the B link: '+root.innerHTML);
}
assert.equal(messages().querySelectorAll('a[href="/design/3?source=B"]').length,9);
link(messages(),'/design/2?source=A','Alpha 대화 2');
link(messages(),'/tasks?project=B','Task 보드');link(messages(),'/done?project=B','작업 이력');
assert.match(messages().textContent,/theora:\/\/design\/2\?project=Gamma/);
assert.equal(messages().querySelectorAll('a').some(a=>a.getAttribute('href').includes('Gamma')),false);
link(document.querySelector('.design-draft-body'),'/design/3?source=B','대화 3');
await click(link(messages().querySelector('.design-answer p'),'/design/3?source=B','대화 3'));
assert.equal(F.location.pathname,'/design/3');assert.equal(F.location.searchParams.get('source'),'B');
assert.ok(requests.includes('/api/design/3?project=B'));assert.match(messages().textContent,/B unique answer 3/);
assert.equal(document.querySelector('.design-chat.active').getAttribute('href'),'/design/3?source=B');
await move('/design/1?source=B');
await click(link(messages(),'/design/2?source=A','Alpha 대화 2'));
assert.equal(F.location.pathname,'/design/2');assert.equal(F.location.searchParams.get('source'),'A');
assert.ok(requests.includes('/api/design/2?project=A'));assert.match(messages().textContent,/A unique answer 2/);
assert.equal(document.querySelector('.design-chat.active').getAttribute('href'),'/design/2?source=A');
await move('/design/1?source=B');await click(link(messages(),'/tasks?project=B','Task 보드'));
assert.equal(F.location.pathname,'/tasks');assert.equal(F.location.searchParams.get('project'),'B');assert.equal(run('screen'),'tasks');
console.log('PASS place links: real B conversation/draft and all inline contexts retain source, named project lookup, unknown project text; SPA chat request/content/active row and scoped board');

Object.assign(F.rows[1],{spec:same,brief:{why:same,what:'what',how:'how'}});
apiOverrides.set('/api/log/g/t?project=B&after=0',[{run:2,header:'run 2 g/t/a1/implement-r1',open:false,events:[{seq:1,kind:'note',text:'expand body',more:true}]}]);
apiOverrides.set('/api/log/g/t?project=B&event=1',{seq:1,kind:'note',format:'markdown',text:same});
await move('/task/g/t?source=B');
document.querySelector('[data-detail-tab="task"]').click();await flush();
link($('overview-data').querySelector('details'),'/design/3?source=B','대화 3');
link($('overview-data').querySelector('.task-brief td'),'/design/3?source=B','대화 3');
document.querySelector('[data-detail-tab="log"]').click();await flush();
const log=$('detail-log').querySelector('.event');assert.ok(log);log.click();await flush();
link(log.querySelector('.event-detail'),'/design/3?source=B','대화 3');
assert.ok(requests.includes('/api/log/g/t?project=B&event=1'));
const overview=new Element();overview.innerHTML=V.goalOverview({...F.goals[1],summary:same+' theora://goal/g',design:same},'');body.append(overview);
link(overview,'/design/3?source=B','대화 3');
link(overview.querySelector('section'),'/design/3?source=B','대화 3');
const goal=link(overview,'/projects','Goal g');assert.equal(goal.dataset.source,'B');assert.equal(goal.dataset.designGoal,'g');
await click(goal);assert.equal(F.location.pathname,'/projects');assert.equal(run('state.projectDetail'),'B');overview.remove();
console.log('PASS place links: actual foreign Task spec, brief, expanded Markdown log and Goal summary/design retain B; Goal attributes open the B project');

function render(text) {const root=new Element();root.innerHTML=V.md(text);body.append(root);return root;}
const rules=render('theora://task/g/t?run=2\n\ntheora://settings/accounts\n\ntheora://design/3?project=Beta\n\ntheora://tasks theora://tasks?project=Beta\n\n| theora://design/2 | x |\n| --- | --- |\n| x | y |\n\n[내 글](theora://design/2)');
link(rules,'/design/3?source=B','Beta 대화 3');
link(rules,'/tasks?project=A','Task 보드');link(rules,'/tasks?project=B','Beta Task 보드');
link(rules.querySelector('thead'),'/design/2?source=A','대화 2');link(rules,'/design/2?source=A','내 글');
await click(link(rules,'/task/g/t?source=A&run=2','Task t · 실행 2'));
assert.equal(F.location.pathname,'/task/g/t');assert.equal(F.location.searchParams.get('run'),'2');
await click(link(rules,'/settings/accounts','설정 · Provider 계정'));
assert.equal(F.location.pathname,'/settings/accounts');assert.equal(run('screen'),'settings');assert.equal(run('state.settingsTab'),'accounts');rules.remove();
for(const [prefix,suffix,notation,href,text] of [
 ['"','"','theora://design/2','/design/2?source=A','대화 2'],
 ...["'",'<','>'].map(suffix=>['',suffix,'theora://design/2','/design/2?source=A','대화 2']),
 ['"','"','theora://task/g/t?project=Beta&run=2','/task/g/t?source=B&run=2','Beta Task t · 실행 2']
]) {
 const root=render(prefix+notation+suffix),anchor=link(root,href,text);
 assert.equal(root.querySelectorAll('a').length,1);anchor.remove();assert.equal(root.textContent,prefix+suffix);root.remove();
}
for(const [url,href,internal] of [['theora://design/2','/design/2?source=A',true],['https://example.invalid','https://example.invalid',false]]) {
 for(const decorated of [false,true]) {
  const label=decorated?'**theora://design/3**`code`':'theora://design/3';
  const root=render('['+label+']('+url+')'),anchor=link(root,href,'theora://design/3'+(decorated?'code':''));
  assert.equal(root.querySelectorAll('a').length,1,'an explicit label must not generate another destination');
  if(decorated){assert.equal(anchor.querySelector('strong').textContent,'theora://design/3');assert.equal(anchor.querySelector('code').textContent,'code');}
  assert.equal(anchor.getAttribute('target'),internal?null:'_blank');
  if(!internal)assert.equal(anchor.getAttribute('rel'),'noopener noreferrer');
  const address=F.location.href;await click(anchor,internal);
  if(internal){assert.equal(F.location.pathname,'/design/2');assert.equal(F.location.searchParams.get('source'),'A');assert.match(messages().textContent,/A unique answer 2/);}
  else assert.equal(F.location.href,address);
  root.remove();
 }
}
console.log('PASS place link boundaries: escaped quotes/apostrophe/angles stop URLs, ampersand keeps multi-query links; explicit URL-shaped labels retain text/formatting and internal or external destination');
const outside=render('[x](https://example.invalid)'),external=link(outside,'https://example.invalid','x'),address=F.location.href;
assert.equal(external.getAttribute('target'),'_blank');assert.equal(external.getAttribute('rel'),'noopener noreferrer');
await click(external,false);assert.equal(F.location.href,address);outside.remove();
for(const raw of ['theora://nope','theora://design/0','theora://task/g','theora://settings/x','theora://design/2?foo=1','theora://design/2?source=A','theora://design/2?project=','theora://usage?project=Beta','theora://design/2?project=%ZZ']) {
 const root=render(raw);assert.equal(root.querySelector('a'),null,raw);assert.equal(root.textContent,raw);root.remove();
}
const invalid=render('[x](theora://nope)');assert.equal(invalid.querySelector('a'),null);assert.equal(invalid.textContent,'x');invalid.remove();
const codeText=render('`theora://design/2`\n\n```\ntheora://design/2\n```');
assert.equal(codeText.querySelector('a'),null);assert.deepEqual(codeText.querySelectorAll('code').map(n=>n.textContent),['theora://design/2','theora://design/2']);codeText.remove();
for(const suffix of ['.','로']) {
 const root=render('theora://design/2'+suffix),anchor=link(root,'/design/2?source=A','대화 2');
 // The fixture groups a parent's text before its children, so check the emitted suffix order too.
 assert.ok(root.innerHTML.endsWith('</a>'+suffix+'</p>'));anchor.remove();assert.equal(root.textContent,suffix);root.remove();
}
const hostile='theora://design/2?project=%22%3E%3Cimg%20src%3Dx%3E',escaped=render(hostile);
assert.equal(escaped.querySelector('a'),null);assert.equal(escaped.querySelector('img'),null);assert.equal(escaped.querySelector('[src]'),null);assert.equal(escaped.textContent,hostile);escaped.remove();
console.log('PASS place link rules: startup default, cross-project labels, Task run/settings SPA, explicit label/table head, external default click, invalid/code text, punctuation and escaped hostile project');
console.log('Environment: '+process.version+' '+process.platform+'/'+process.arch+'; shipped console.js/design.js/views.js with isolated DOM/API/IndexedDB');
