// Shipped controller/views/chat with real settings HTTP handlers; canvas is a recording fixture, not a layout engine.
import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
import {join} from 'node:path';
import {deflateSync} from 'node:zlib';
import {document,boot,run,flush,move,apiOverrides,requests} from './console_project_route_test.mjs';
const initialOff=process.argv[4]==='true';
if(initialOff){
 const reply=await fetch(new URL('/settings/accounts',process.argv[2]));assert.equal(reply.status,200);
 boot('http://fixture.invalid/settings/accounts',await reply.text());
 assert.equal(document.querySelectorAll('a[href="/assistant"]').length,0);
}
globalThis.document=document;
const $=id=>document.getElementById(id),section=()=>$('assistant-settings'),navs=['#sidebar nav','#bottom-menu'];
function nav(enabled,name='비서',photo=false){
 for(const selector of navs){
  const links=document.querySelectorAll(selector+' a[href="/assistant"]');assert.equal(links.length,enabled?1:0);
  if(!enabled)continue;
  assert.equal(links[0].hidden,false);assert.equal(links[0].textContent,name);
  assert.equal(links[0].nextElementSibling.getAttribute('href'),selector==='#sidebar nav'?'/design':'/usage');
  assert.equal(!!links[0].querySelector('img'),photo);
  if(photo)assert.equal(links[0].querySelector('img').getAttribute('alt'),name);
 }
}
const settingsFile=()=>readFile(join(process.argv[3],'.theora','config','theora.json'),'utf8');
const proto=Object.getPrototypeOf(document.createElement('div')),matches=proto.matches;
proto.matches=function(selector){return selector.includes(':checked')?this.checked&&matches.call(this,selector.replace(':checked','')):matches.call(this,selector);};
Object.defineProperty(proto,'checked',{get(){return this.hasAttribute('checked');},set(on){on?this.setAttribute('checked',''):this.removeAttribute('checked');}});
proto.replaceWith=function(node){this.before(node);this.remove();};
proto.removeEventListener=function(type,fn){this.handlers[type]=(this.handlers[type]||[]).filter(f=>f!==fn);};
proto.showModal=function(){this.open=true;};
proto.close=function(value=''){this.open=false;this.returnValue=value;for(const fn of this.handlers.close||[])fn();};
Object.defineProperty(proto,'disabled',{get(){return this.hasAttribute('disabled');},set(on){on?this.setAttribute('disabled',''):this.removeAttribute('disabled');}});
Object.defineProperty(proto,'value',{configurable:true,get(){return this._value??(this.tag==='select'?(this.querySelector('[selected]')||this.querySelector('option'))?.getAttribute('value')||'':'');},set(value){this._value=value;}});
function nativeSelects(){for(const s of section()?.querySelectorAll('select')||[]){if(Object.hasOwn(s,'value'))delete s.value;if(!s.value)s.value=(s.querySelector('[selected]')||s.querySelector('option'))?.getAttribute('value')||'';}}
// Encode the dimensions requested from canvas into a valid PNG so the real API gets image bytes.
function png(width,height){
 const chunk=(kind,data)=>{const bytes=Buffer.concat([Buffer.from(kind),data]);let crc=0xffffffff;for(const byte of bytes){crc^=byte;for(let i=0;i<8;i++)crc=(crc>>>1)^((crc&1)?0xedb88320:0);}const n=Buffer.alloc(4),tail=Buffer.alloc(4);n.writeUInt32BE(data.length);tail.writeUInt32BE((crc^0xffffffff)>>>0);return Buffer.concat([n,bytes,tail]);};
 const head=Buffer.alloc(13);head.writeUInt32BE(width);head.writeUInt32BE(height,4);head[8]=8;head[9]=6;
 return Buffer.concat([Buffer.from('89504e470d0a1a0a','hex'),chunk('IHDR',head),chunk('IDAT',deflateSync(Buffer.alloc((width*4+1)*height))),chunk('IEND',Buffer.alloc(0))]);
}
const draws=[],bitmaps=[];let canvasFailure=false;
proto.getContext=function(){assert.equal(this.tag,'canvas');return {drawImage:(...args)=>draws.push(args)};};
proto.toBlob=function(callback,type){assert.equal(type,'image/png');callback(canvasFailure?null:new Blob([png(this.width,this.height)],{type}));};
run('globalThis').createImageBitmap=async file=>{if(file.broken)throw new Error('사진 읽기 실패');const image={width:file.width,height:file.height,closed:false,close(){this.closed=true;}};bitmaps.push(image);return image;};
const calls=[];let uploadFailure=false;
run('globalThis').assistantSettingsNetwork=async(path,options={})=>{
 const url=new URL(path,process.argv[2]),binary=options.body instanceof Blob;
 calls.push({path:url.pathname,method:options.method||'GET',...(options.body?{body:binary?Buffer.from(await options.body.arrayBuffer()):JSON.parse(options.body)}:{})});
 if(url.pathname==='/settings/assistant/avatar'&&uploadFailure)return {ok:false,status:400,json:async()=>({error:'사진 저장 거부'})};
 const reply=await fetch(url,{...options,headers:{...options.headers,Origin:'http://localhost:1234'}}),text=await reply.text();
 const data=()=>{const value=JSON.parse(text);if(url.pathname==='/api/assistant'&&reply.ok)value.turns=[{id:999,text:'인사',answer:'안녕하세요',delivery:'done',answered_model:'codex:first'}];return value;};
 return {ok:reply.ok,status:reply.status,text:async()=>text,json:async()=>data()};
};
run(`
 ResizeObserver.prototype.disconnect=function(){};MutationObserver.prototype.disconnect=function(){};
 const settingsBaseFetch=fetch;
 fetch=async(path,options={})=>{
  const url=new URL(path,location);
  if(url.pathname==='/api/mcp')return {ok:true,status:200,json:async()=>({servers:[{name:'github',tools:['create_issue','get_issue']}]})};
  if(url.pathname.startsWith('/api/settings')||url.pathname==='/api/assistant'||url.pathname.startsWith('/settings/assistant'))return assistantSettingsNetwork(url.pathname,options);
  return settingsBaseFetch(path,options);
 };
`);
async function waitFor(check){const until=Date.now()+5000;while(!check()&&Date.now()<until){await flush();await new Promise(r=>setTimeout(r,10));}assert.ok(check(),'assistant interaction did not complete');nativeSelects();}
const button=action=>section().querySelector(`[data-action="assistant-${action}"]`);
async function click(action){button(action).click();await waitFor(()=>!run('state.writeBusy'));}
const posts=()=>calls.filter(c=>c.method==='POST');
await flush();
run('state.snapshot.providers='+JSON.stringify([{id:'codex',name:'Codex',login:true,key:false},{id:'claude',name:'Claude',login:true,key:true},{id:'xai',name:'xAI',login:true,key:false},{id:'coral',name:'Coral',login:false,key:true}]));
const designCode=(await readFile(new URL('./console/design.js',import.meta.url),'utf8')).replace(/^import .*;\r?\n/gm,'').replace('export function create','function create');
run(`Object.assign(design,(()=>{${designCode}\nreturn create(get,post,navigate,fail,()=>view(++state.serial),drawLogRun);})());`);
await move('/settings/accounts');assert.equal(section(),null);assert.equal($('mcp-section'),null);
const originalBody=document.body;document.querySelector('.settings-nav a[href="/settings/assistant"]').click();await waitFor(()=>!!section());assert.equal(run('location.pathname'),'/settings/assistant');assert.equal(document.body,originalBody);
assert.equal(section().querySelector('h2').textContent,'비서 사용');assert.equal(button('toggle').getAttribute('aria-pressed'),'false');
assert.equal($('assistant-name'),null);assert.match(section().textContent,/켜면 콘솔 비서 화면과 Telegram에서 PC 작업을 부탁할 수 있습니다\./);
await click('toggle');
assert.deepEqual(posts().at(-1).body,{enabled:true,mode:'sandbox',folders:[],detect_threshold:0.65});
assert.equal(button('toggle').getAttribute('aria-pressed'),'true');assert.equal(section().querySelector('.toggle-state'),null);nav(true);
assert.deepEqual(section().querySelectorAll('h3').map(n=>n.textContent),['프로필','작업 범위','작업 폴더','외부 글 경계','허락 규칙']);
assert.equal(/sandbox|unrestricted|detect_threshold|JSON/.test(section().textContent),false);
assert.equal(document.querySelector('.settings-heading .mono'),null);
assert.equal($('assistant-name').getAttribute('maxlength'),'20');assert.equal($('assistant-avatar').getAttribute('accept'),'image/png,image/jpeg,image/webp');
assert.match(section().textContent,/안전 모드 \(권장\).*자유 모드/);assert.equal($('assistant-threshold-note').textContent,'보통');
assert.deepEqual($('assistant-rules').querySelector('tr').children.slice(0,3).map(n=>n.textContent),['「theora status」로 시작하는 명령','보호 상자 밖 실행 요청','바로 허락']);
const mode=value=>{for(const input of section().querySelectorAll('input[name="assistant-mode"]'))input.checked=input.value===value;};
const threshold=index=>{$('assistant-threshold').value=String(index);$('assistant-threshold').oninput();};
for(const [index,value] of [0.5,0.65,0.95].entries()){threshold(index);await click('save');assert.equal(posts().at(-1).body.detect_threshold,value);}
// Seed a valid non-step saved setting through the same HTTP API and return to this document.
const seeded=await fetch(new URL('/settings/assistant',process.argv[2]),{method:'POST',headers:{'Content-Type':'application/json',Origin:'http://localhost:1234'},body:JSON.stringify({enabled:true,name:'',mode:'sandbox',folders:[],detect_threshold:0.7})});assert.equal(seeded.status,200);
for(const target of ['mcp__github__create__issue','mcp____<send>']){
 const seededRule=await fetch(new URL('/settings/assistant/rule',process.argv[2]),{method:'POST',headers:{'Content-Type':'application/json',Origin:'http://localhost:1234'},body:JSON.stringify({op:'add',rule:{kind:'send',target:[target],outside:false,action:'ask'}})});assert.equal(seededRule.status,200);
}
await move('/tasks');await move('/settings/assistant');await waitFor(()=>!!$('assistant-threshold'));
for(const [row,label] of $('assistant-rules').querySelectorAll('tr').slice(-2).map((row,i)=>[row,['MCP 서버 「github」의 도구 「create__issue」 사용','mcp____<send>'][i]])){assert.deepEqual(row.children.slice(0,3).map(n=>n.textContent),[label,'—','매번 묻기']);assert.equal(row.querySelector('send'),null);}
assert.equal($('assistant-threshold-note').textContent,'직접 지정 (0.7)');
const folder=process.argv[3];$('assistant-folder-new').value=folder;await click('folder-add');$('assistant-name').value='나래 <&';mode('unrestricted');
await click('save');assert.deepEqual(posts().at(-1).body,{enabled:true,name:'나래 <&',mode:'unrestricted',folders:[folder],detect_threshold:0.7});nav(true,'나래 <&');
// Rule writes keep uncommitted profile/mode/threshold edits.
$('assistant-name').value='초안';mode('sandbox');threshold(0);
$('assistant-rule-target').value='git "my file" status';$('assistant-rule-outside').value='true';await click('rule-add');
const command={kind:'run',target:['git','my file','status'],outside:true,action:'allow'};
assert.deepEqual(posts().at(-1),{path:'/settings/assistant/rule',method:'POST',body:{op:'add',rule:command}});
assert.deepEqual($('assistant-rules').querySelectorAll('tr').at(-1).children.slice(0,3).map(n=>n.textContent),['「git "my file" status」로 시작하는 명령','보호 상자 밖 실행 요청','바로 허락']);
$('assistant-rule-kind').value='send';$('assistant-rule-kind').onchange();assert.equal($('assistant-outside-field').hidden,true);assert.equal($('assistant-server-field').hidden,false);
$('assistant-rule-server').value='github';$('assistant-rule-server').onchange();assert.equal($('assistant-tool-list').querySelector('option').getAttribute('value'),'create_issue');
$('assistant-rule-tool').value='create_issue';$('assistant-rule-action').value='deny';await click('rule-add');
const rule={kind:'send',target:['mcp__github__create_issue'],outside:false,action:'deny'};
assert.deepEqual(posts().at(-1),{path:'/settings/assistant/rule',method:'POST',body:{op:'add',rule}});
assert.deepEqual($('assistant-rules').querySelectorAll('tr').at(-1).children.slice(0,3).map(n=>n.textContent),['MCP 서버 「github」의 도구 「create_issue」 사용','—','항상 막기']);
assert.equal($('assistant-name').value,'초안');assert.equal($('assistant-threshold').dataset.current,0.5);
$('assistant-rules').querySelectorAll('tr').at(-1).querySelector('button').click();await waitFor(()=>!run('state.writeBusy'));
assert.deepEqual(posts().at(-1).body,{op:'delete',rule});
// Empty MCP fields and unmatched command quotes refuse locally without a write.
let count=posts().length;$('assistant-rule-tool').value='';await click('rule-add');assert.equal(posts().length,count);assert.match($('assistant-settings-error').textContent,/MCP 서버와 도구/);
$('assistant-rule-kind').value='run';$('assistant-rule-kind').onchange();$('assistant-rule-target').value='git "open';await click('rule-add');assert.equal(posts().length,count);assert.match($('assistant-settings-error').textContent,/큰따옴표/);
$('assistant-rule-target').value='   ';await click('rule-add');assert.equal(posts().length,count);assert.match($('assistant-settings-error').textContent,/명령을 입력/);
// Immediate photo writes crop both orientations, release bitmaps, and keep unsaved text.
async function photo(file){const input=$('assistant-avatar');input.files=[file];input.onchange({target:input});await waitFor(()=>!run('state.writeBusy'));assert.equal(input.value,'');}
for(const [width,height,coords] of [[640,320,[160,0,320,320]],[240,480,[0,120,240,240]]]){
 count=posts().length;await photo({type:'image/jpeg',width,height});
 assert.equal(posts().length,count+1);const upload=posts().at(-1);assert.equal(upload.path,'/settings/assistant/avatar');assert.equal(upload.body.subarray(0,8).toString('hex'),'89504e470d0a1a0a');assert.equal(upload.body.readUInt32BE(16),256);assert.equal(upload.body.readUInt32BE(20),256);
 assert.deepEqual(draws.at(-1).slice(1),[...coords,0,0,256,256]);assert.equal(bitmaps.at(-1).closed,true);assert.equal($('assistant-name').value,'초안');nav(true,'나래 <&',true);
}
const savedPhoto=JSON.stringify(run('state.settings.assistant'));uploadFailure=true;await photo({type:'image/png',width:24,height:24});uploadFailure=false;assert.equal(JSON.stringify(run('state.settings.assistant')),savedPhoto);assert.equal($('assistant-name').value,'초안');assert.equal($('assistant-settings-error').textContent,'사진 저장 거부');
count=posts().length;canvasFailure=true;await photo({type:'image/webp',width:12,height:20});canvasFailure=false;assert.equal(posts().length,count);assert.match($('assistant-settings-error').textContent,/사진을 줄이지/);assert.equal(bitmaps.at(-1).closed,true);
await photo({type:'image/png',broken:true});assert.equal(posts().length,count);assert.match($('assistant-settings-error').textContent,/사진 읽기 실패/);
await photo({type:'image/svg+xml'});assert.equal(posts().length,count);assert.match($('assistant-settings-error').textContent,/PNG·JPEG·WebP/);
await click('avatar-delete');assert.deepEqual(posts().at(-1),{path:'/settings/assistant/avatar/delete',method:'POST',body:{}});nav(true,'나래 <&');assert.equal($('assistant-name').value,'초안');assert.equal(button('avatar-delete').disabled,true);
await photo({type:'image/png',width:300,height:300});$('assistant-name').value='새 이름';await click('save');assert.deepEqual(posts().at(-1).body,{enabled:true,name:'새 이름',mode:'sandbox',folders:[folder],detect_threshold:0.5});nav(true,'새 이름',true);
const sameBody=document.body;
for(const selector of navs){
 if(selector==='#bottom-menu')$('bottom-menu').showPopover();document.querySelector(selector+' a[href="/assistant"]').click();await waitFor(()=>!!$('design-text'));
 assert.equal($('bottom-menu').matches(':popover-open'),false);assert.equal(run('location.pathname'),'/assistant');assert.equal(document.body,sameBody);assert.equal($('title').textContent,'새 이름');
 for(const heading of [$('title'),document.querySelector('.assistant-answer-heading')]){assert.equal(heading.textContent,'새 이름');assert.equal(heading.querySelector('img').getAttribute('alt'),'새 이름');assert.match(heading.querySelector('img').getAttribute('src'),/^\/api\/assistant\/avatar\?v=.+/);}
 const designHeading=document.querySelector('.design-heading');
 assert.equal(designHeading.querySelector('h2'),null);assert.equal(designHeading.querySelector('img'),null);assert.equal(designHeading.querySelector('.design-chat-stats'),null);
 assert.equal($('page-summary').hidden,false);assert.match($('page-summary').textContent,/^누적 사용량 · 입력 /);assert.match($('page-summary').querySelector('#design-context').textContent,/측정값 없음|컨텍스트/);
 await move('/settings/assistant');await waitFor(()=>!!section());nav(true,'새 이름',true);
 assert.equal($('page-summary').hidden,true);assert.equal($('page-summary').textContent,'');
}
// Server rejections leave the configuration and current draft visible.
const saved=await settingsFile(),savedAssistant=JSON.stringify(run('state.settings.assistant'));
$('assistant-name').value='x'.repeat(21);await click('save');assert.equal(await settingsFile(),saved);assert.ok($('assistant-settings-error').textContent);$('assistant-name').value='새 이름';
$('assistant-folder-new').value='missing-folder';await click('folder-add');await click('save');assert.equal(await settingsFile(),saved);assert.equal(JSON.stringify(run('state.settings.assistant')),savedAssistant);assert.equal($('assistant-settings-error').textContent,'이 폴더를 찾을 수 없습니다: missing-folder');
$('assistant-folders').querySelectorAll('button').at(-1).click();await flush();$('assistant-folders').querySelector('button').click();await flush();await click('save');assert.deepEqual(posts().at(-1).body.folders,[]);
const startupSettings=await (await fetch(new URL('/api/settings',process.argv[2]))).json();
const startupShell=initialOff?await (await fetch(new URL('/settings/accounts',process.argv[2]))).text():null;
// Cancellation does not write; disabling explicitly removes the entire profile and rules.
const beforeCancel=await settingsFile(),stateBeforeCancel=JSON.stringify(run('state.settings.assistant'));
count=posts().length;button('toggle').click();await flush();assert.equal($('settings-confirm').open,true);assert.match($('settings-confirm').textContent,/비서를 끌까요\? 이름·사진·작업 폴더·허락 규칙이 모두 삭제됩니다\./);
$('settings-confirm').querySelector('[data-action="settings-confirm-cancel"]').click();await flush();assert.equal(posts().length,count);nav(true,'새 이름',true);assert.equal(await settingsFile(),beforeCancel);assert.equal(JSON.stringify(run('state.settings.assistant')),stateBeforeCancel);
button('toggle').click();await flush();$('settings-confirm').querySelector('[data-action="settings-confirm-ok"]').click();await waitFor(()=>!run('state.writeBusy')&&!$('settings-confirm')&&button('toggle').getAttribute('aria-pressed')==='false');
assert.deepEqual(posts().at(-1).body,{enabled:false,mode:'sandbox',folders:[],detect_threshold:0.65});nav(false);assert.equal($('assistant-name'),null);assert.equal($('assistant-rules'),null);assert.equal(run('state.settings.assistant'),null);
assert.equal((await fetch(new URL('/api/assistant',process.argv[2]))).status,409);assert.equal((await fetch(new URL('/api/assistant/avatar',process.argv[2]))).status,404);
await click('toggle');nav(true);await click('save');nav(true);button('toggle').click();await flush();$('settings-confirm').querySelector('[data-action="settings-confirm-ok"]').click();await waitFor(()=>!run('state.writeBusy')&&!$('settings-confirm')&&button('toggle').getAttribute('aria-pressed')==='false');nav(false);
if(startupShell){
 apiOverrides.set('/api/settings',startupSettings);const before=requests.filter(p=>p==='/api/settings').length;
 boot('http://fixture.invalid/tasks',startupShell);await waitFor(()=>!!document.querySelector('#sidebar a[data-assistant] img'));nav(true,'새 이름',true);
 assert.equal(requests.filter(p=>p==='/api/settings').length,before+1,'non-settings startup did not hydrate the saved profile once');apiOverrides.delete('/api/settings');
}
console.log('PASS assistant settings DOM/API: separate tabs, plain-language sections/rules, quoted argv and MCP requests, three thresholds/custom value, profile saves, immediate centered 256x256 PNG upload/delete, failed images/drafts, same-document named/photo nav/title/answer, assistant usage in the header summary refilled after settings, and startup nav hydration, cancellation/disable and duplicate-free re-enable');
console.log(`Environment: ${process.version} ${process.platform}/${process.arch}; shipped console.js/views.js/design.js; loopback HTTP handlers, isolated HOME/project/DB/config, fake Low labels/MCP choices/saved chat answer and recording canvas. Browser/layout/PC/Telegram/live accounts NOT tested.`);
