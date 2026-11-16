import assert from 'node:assert/strict';
import {document,run,flush,dispatch,move} from './console_dom_fixture.mjs';
const $=id=>document.getElementById(id);
const providerRows=[{id:'codex',name:'Codex',login:true,key:false,connected:true},{id:'claude',name:'Claude',login:true,key:true,connected:true},{id:'xai',name:'xAI',login:true,key:false,connected:true},{id:'coral',name:'Coral',login:false,key:true,connected:true}];
await flush();
run('state.snapshot.providers='+JSON.stringify(providerRows));
const T=await import('./console/table.js');
// table.js runs in this process; point it at the fixture's own storage so both sides read one value.
globalThis.localStorage={getItem:key=>run(`localStorage.getItem(${JSON.stringify(key)})`),setItem:(key,value)=>run(`localStorage.setItem(${JSON.stringify(key)},${JSON.stringify(value)})`)};
const proto=Object.getPrototypeOf(document.createElement('div'));
Object.defineProperties(proto,{
 parentElement:{get(){return this.parent;}},tagName:{get(){return this.tag.toUpperCase();}},
 nextElementSibling:{get(){return this.parent?.children[this.parent.children.indexOf(this)+1]||null;}},
 previousElementSibling:{get(){return this.parent?.children[this.parent.children.indexOf(this)-1]||null;}}
});
// Supply browser primitives needed by settings; keep this local to this fixture.
const htmlProperty=Object.getOwnPropertyDescriptor(proto,'innerHTML'), baseMatch=proto.matches;
const unquote=text=>String(text).replace(/&(?:amp|lt|gt|quot|#39);/g,s=>({'&amp;':'&','&lt;':'<','&gt;':'>','&quot;':'"','&#39;':"'"}[s]));
const decodeTree=node=>{node._text=unquote(node._text);for(const [k,v] of Object.entries(node.attrs)){node.attrs[k]=unquote(v);if(k.startsWith('data-'))node.dataset[k.slice(5).replace(/-([a-z])/g,(_,c)=>c.toUpperCase())]=unquote(v);}for(const c of node.children)decodeTree(c);};
Object.defineProperties(proto,{
 innerHTML:{get:htmlProperty.get,set(text){htmlProperty.set.call(this,text);decodeTree(this);}},
 outerHTML:{set(text){const box=document.createElement('div');box.innerHTML=text;for(const n of [...box.children])this.before(n);this.remove();}},
 disabled:{get(){return this.hasAttribute('disabled');},set(on){on?this.setAttribute('disabled',''):this.removeAttribute('disabled');}},
 checked:{get(){return this.hasAttribute('checked');},set(on){on?this.setAttribute('checked',''):this.removeAttribute('checked');}},
 validity:{get(){const n=Number(this.value),min=Number(this.getAttribute('min')??-Infinity),max=Number(this.getAttribute('max')??Infinity);return {badInput:this.badInput===true,valid:this.badInput!==true&&(!this.hasAttribute('required')||this.value!=='')&&Number.isFinite(n)&&n>=min&&n<=max&&(this.getAttribute('step')==='any'||Number.isInteger(n))};}},
 // A browser keeps a caret inside a text field; the shown list must not lose it across a repaint.
 selectionStart:{get(){return this.caretStart??0;},set(v){this.caretStart=v;this.caretEnd=v;}},
 selectionEnd:{get(){return this.caretEnd??0;},set(v){this.caretEnd=v;}},
 selectionDirection:{get(){return this.caretDirection??'none';}},
 setSelectionRange:{value(start,end=start,direction='none'){this.caretStart=start;this.caretEnd=end;this.caretDirection=direction;}}
});
proto.matches=function(selector){return selector.split(',').some(part=>{
 const s=part.trim(),chain=s.split(/\s+/);if(chain.length>1){const last=chain.pop();return this.matches(last)&&!!this.parent?.closest(chain.join(' '));}
 const last=s.endsWith(':last-child');if(last&&this.parent?.children.at(-1)!==this)return false;
 if(s.includes(':not(:disabled)')&&this.disabled)return false;
 if(s.includes(':not([hidden])')&&this.hidden)return false;
 if(s.includes(':checked')&&!this.checked)return false;
 return baseMatch.call(this,s.replace(/:last-child|:not\(:disabled\)|:not\(\[hidden\]\)|:checked/g,'').replace(/\[([\w-]+)=([^"\]]+)\]/g,'[$1="$2"]'));
});};
// Browsers drop capture held by a moved node or anything inside it; lostpointercapture follows at the next pointer event.
proto.insertBefore=function(node,next){for(const [id,owner] of pendingCapture)if(node.contains(owner))pendingCapture.delete(id);node.remove();node.parent=this;this.children.splice(next?this.children.indexOf(next):this.children.length,0,node);};
proto.showModal=function(){this.open=true;};proto.close=function(value=''){this.open=false;this.returnValue=value;this.onclose?.();for(const fn of this.handlers.close||[])fn();};
const pointerCapture=new Map(), pendingCapture=new Map();
proto.setPointerCapture=function(id){pendingCapture.set(id,this);};
proto.hasPointerCapture=function(id){return pendingCapture.get(id)===this;};
proto.releasePointerCapture=function(id){if(this.hasPointerCapture(id))pendingCapture.delete(id);};
// Browsers apply capture changes before the next pointer event; hasPointerCapture already sees the pending owner.
function applyCapture(id){
 const before=pointerCapture.get(id),after=pendingCapture.get(id);
 if(before===after)return;
 pointerCapture.delete(id);
 if(before)dispatch('lostpointercapture',{target:before,pointerId:id});
 if(after){pointerCapture.set(id,after);dispatch('gotpointercapture',{target:after,pointerId:id});}
}
const oldBounds=proto.getBoundingClientRect;
proto.getBoundingClientRect=function(){
 const body=this.matches('tbody[data-provider]')?this:this.closest('tbody[data-provider]');
 if(!body){
  const list=this.matches('tbody[data-role]')?this:this.closest('tbody[data-role]');
  if(!list)return oldBounds.call(this);
  // The group head row is not draggable, so the rows' own order sets their positions.
  const rows=list.children.filter(n=>n.matches('tr[data-role-row]')), top=100, index=rows.indexOf(this);
  if(this===list)return {left:0,right:900,top,bottom:top+rows.length*50,width:900,height:rows.length*50};
  return {left:0,right:900,top:top+index*50,bottom:top+(index+1)*50,width:900,height:50};
 }
 const top={codex:100,claude:300,xai:700}[body.dataset.provider];
 const y=top+(this===body?0:body.children.indexOf(this)*50);
 return {left:0,right:900,top:y,bottom:y+(this===body?body.children.length*50:50),width:900,height:this===body?body.children.length*50:50};
};
run(`
 globalThis.CSS={escape:value=>value};globalThis.requestAnimationFrame=fn=>fn();window.innerWidth=1440;window.innerHeight=900;
 window.open=()=>({close(){}});
 const accountPosts=[];let accountPostError=false;
 const accountRows=[
  {provider:'codex',key:'codex',rank:1,name:'Codex user',plan:'Pro',account_id:'codex-id'},
  {provider:'claude',key:'claude',rank:1,name:'Claude first',plan:'Max',account_id:'claude-id'},
  {provider:'claude',key:'claude-2',rank:2,name:'Claude second',plan:'Pro'},
  {provider:'claude',key:'claude-3',rank:3,name:'API key',plan:'',kind:'api_key'},
  {provider:'coral',key:'coral',rank:1,name:'API 키 …1234',kind:'api_key'}
 ].map(a=>({...a,connected:true,expires_at:'2030-01-01T00:00:00Z',subscription_until:'2020-01-01T00:00:00Z'}));
 const accountLimits=accountRows.map(a=>({...a,credits:a.key==='codex'?'12.34':'',credit_state:['codex','claude'].includes(a.key)?'usable':a.key==='claude-2'?'':'none',windows:[{label:'5h',used_percent:100,resets_at:'2030-02-01T00:00:00Z'},{label:'1주',used_percent:10,resets_at:'2030-02-02T00:00:00Z'}]}));
 const accountSettings={login:{seq:0,active:false},accounts:accountRows,credits:{codex:true},roles:{},models:{},login_error:{provider:'claude',message:'login failed',at:'2026-01-01T00:00:00Z'},assistant:{mode:'sandbox',detect_threshold:0.65,rules:[{kind:'run',target:['last'],outside:false,action:'deny'},{kind:'run',target:['first'],outside:true,action:'ask'},{kind:'run',target:['middle'],outside:false,action:'allow'}]}};
 const accountFetch=fetch;
 fetch=async(path,options={})=>{
  const url=new URL(path,location),reply=data=>({ok:true,status:200,json:async()=>data,text:async()=>JSON.stringify(data)});
  if(options.method==='POST'){
   accountPosts.push({path:url.pathname,body:JSON.parse(options.body)});
   if(accountPostError)return {ok:false,status:400,text:async()=>JSON.stringify({error:'test failure'})};
   if(url.pathname==='/provider/connect'){accountSettings.login.seq++;return reply({seq:accountSettings.login.seq});}
   return reply({});
  }
  if(url.pathname==='/api/quotas')return reply(accountLimits);
  if(url.pathname==='/api/settings')return reply(accountSettings);
  return accountFetch(path,options);
 };
`);
const table=()=>document.querySelector('table.provider-table');
const row=key=>table().querySelectorAll('tr[data-account]').find(r=>r.dataset.account===key);
const band=()=>table().querySelector('tbody[data-provider="claude"]');
const keys=()=>band().querySelectorAll('tr[data-account]').map(r=>r.dataset.account);
const posts=()=>JSON.parse(run('JSON.stringify(accountPosts)'));
const clear=()=>run('accountPosts.length=0');
function point(type,target,x,y,pointerType='mouse'){
 const id=1;
 applyCapture(id);
 if(type==='pointerdown'&&pointerType==='touch')pendingCapture.set(id,target);
 const captured=pointerCapture.get(id);
 if(captured&&['pointermove','pointerup','pointercancel'].includes(type))target=captured;
 dispatch(type,{target,button:0,pointerId:id,clientX:x,clientY:y,pointerType});
 if(type==='pointerup'||type==='pointercancel'){pendingCapture.delete(id);applyCapture(id);}
}
async function dragTo(target,cancel=false){
 clear();const source=row('claude'),r=source.getBoundingClientRect(),to=target.getBoundingClientRect();
 point('pointerdown',source,20,r.top+10);point('pointermove',source,20,to.top+35);
 if(cancel)dispatch('keydown',{target:source,key:'Escape'});else point('pointerup',source,20,to.top+35);
 await flush();assert.equal(run('state.dragging'),null);assert.equal(run('dragPointer'),null);
}
const hostile=`<img src=x onerror="bad()"> ' javascript:bad()`, box=document.createElement('div');
function safe(root,text){
 assert.ok(root.textContent.includes(text),root.textContent);
 assert.equal(root.querySelectorAll('img,script,[onerror],[onclick]').length,0);
 assert.equal(root.querySelectorAll('a').filter(a=>/^(javascript|data):/.test(a.getAttribute('href')||'')).length,0);
}
async function openAccounts(){await move('/settings/accounts');await run('refresh(true)');await flush();}
async function installSettings(){run(`
 const settingsFetch=fetch, settingsPosts=[], settingsReplies=[], settingsReads=[], settingsTimers=new Map();let settingsTimerID=0,settingsTick=0;
 setTimeout=(fn,ms)=>{const id=++settingsTimerID;settingsTimers.set(id,{fn,at:settingsTick+ms});return id;};clearTimeout=id=>settingsTimers.delete(id);
 let settingsHold=false,settingsRelease,settingsJudgeReplyHold=false,settingsJudgeReplyRelease,settingsStatus=200,settingsRoleError='roles.implementer[0]: invalid model',settingsRevision=0,modelsHold=true,modelsRelease,modelsReads=0,modelsFail=false,settingsReadHold=false,settingsReadRelease,cacheReads=[],cacheHold=false,cachePending=[],cacheFail=false,cacheEmpty=false,cacheSince='2026-10-20T00:00:00Z',cacheTag=0;
 let measureHold=false,measureRelease,measureReply={},settingsAfterWrite=null;
 const measure={reply:value=>measureReply=value,hold:on=>{measureHold=on;}};
 // Each read carries the tag from when it started, so a test can tell which reply painted.
 const cacheServer=tag=>({days:7,since:cacheSince,rows:cacheEmpty?[]:[
  {provider:'claude',model:'m',effect:-12.3-tag,counts:{input:100000,compaction:5,prefix:6,target:4,gap_5_60:3,gap_60:2,unknown:1,reinput:25935}},
  {provider:'claude',model:'n',effect:4.2,counts:{input:100000,reinput:0}},
  {provider:'codex',model:'c',effect:null,counts:{input:10000}},
   {provider:'xai',model:'x',effect:null,counts:{input:20000,gap_5_60:1,reinput:12346}}
 ]});
 const target=(provider,model)=>({provider,model,effort:'high',service_tier:'default'});
 const settingsObjects={};
 const settingsServer={...accountSettings,revision:'r0',retrieval:{method:'decision'},limits:{max_parallel_tasks:2,compaction_percent:50,max_fix_rounds:2},cache:{chat_minutes:10},judge:{key:false,google_key:false,enabled:true,monthly_usd_cap:5,mode:'jev',provider:'typesafe',model:'jev-preview',url:'',console_url:'https://typesafe.invalid/',google_console_url:'https://google-keys.invalid/',ready:false,unused:['lessons','relevant_files','memory','assistant_review','assistant_detect','uicheck']},models_shown:['codex:sol','claude:a','xai:x'],roles:{implementer:[target('codex','sol')],reviewer:[{...target('codex','retired'),service_tier:'priority'}],curator:[],retro:[],checker:[],librarian:[]},roles_inherited:{}};
 const modelCatalog={codex:[{id:'sol',provider_tokens:100,context_tokens:100,listed:true,reasoning_efforts:['low','medium','high','xhigh','max'],service_tiers:[{id:'priority',name:'Fast'}]},{id:'extra',provider_tokens:100,context_tokens:100,listed:true,reasoning_efforts:['high','max'],service_tiers:[{id:'priority',name:'Fast',description:'extra'}]},{id:'unknown',provider_tokens:0,context_tokens:0,listed:true},{id:'tabled',provider_tokens:0,context_tokens:1000000,listed:true},{id:'retired',provider_tokens:0,context_tokens:0,listed:false}],claude:[{id:'a',provider_tokens:100,context_tokens:100,listed:true,reasoning_efforts:['low','medium','high','xhigh','max'],service_tiers:[]}],xai:[{id:'x',provider_tokens:100,context_tokens:100,listed:true,reasoning_efforts:['low','high']}],status:{codex:{ok:true},claude:{ok:false,error:'lookup failed'},xai:{ok:true}}};
 // /api/settings carries the saved selection and its stored capabilities, not the live lookup.
 settingsServer.models={codex:[{id:'sol',context_tokens:100,listed:true,reasoning_efforts:['low','medium','high','xhigh','max'],service_tiers:[{id:'priority',name:'Fast'}]},{id:'extra',context_tokens:100,listed:true,reasoning_efforts:['high','max'],service_tiers:[{id:'priority',name:'Fast',description:'extra'}]},{id:'tabled',context_tokens:0,listed:true}],claude:[{id:'a',context_tokens:100,listed:true,reasoning_efforts:['low','medium','high','xhigh','max'],service_tiers:[]},{id:'retained',context_tokens:234567,listed:true,reasoning_efforts:['high','max'],service_tiers:[]}],xai:[{id:'x',context_tokens:100,listed:true,reasoning_efforts:['low','high']}]};
 settingsServer.models_shown.push('claude:retained');
 modelCatalog.claude.push({id:'retained',provider_tokens:0,context_tokens:0,listed:true,capability_lookup_failed:true});
 const settingsJudgeState=()=>{
  const j=settingsServer.judge;
  j.ready=j.enabled&&(j.mode==='jev'?j.key:j.mode==='google'?j.google_key:j.mode==='local'||settingsServer.accounts.some(a=>a.provider===j.provider&&a.connected));
  j.unused=['lessons','relevant_files','memory','assistant_review','assistant_detect','uicheck'].filter(p=>!j.ready||(['lessons','relevant_files','memory'].includes(p)?settingsServer.retrieval.method==='embedding':j.mode!=='jev'));
  return j;
 };
 fetch=async(path,options={})=>{
  const url=new URL(path,location),reply=data=>({ok:true,status:200,json:async()=>JSON.parse(JSON.stringify(data)),text:async()=>JSON.stringify(data)});
  if(options.method==='POST'){
   settingsPosts.push({path:url.pathname,body:JSON.parse(options.body),keepalive:options.keepalive});
   if(url.pathname==='/settings/models/measure'){
    if(measureHold)await new Promise(resolve=>measureRelease=resolve);
    return {ok:true,status:200,text:async()=>JSON.stringify(measureReply)};
   }
   if(settingsHold)await new Promise(resolve=>settingsRelease=resolve);
   const body=JSON.parse(options.body),previous=settingsServer.revision;
   const writesFile=['/settings/roles','/settings/models','/settings/retro','/settings/limits','/settings/cache','/settings/assistant','/settings/assistant/rule','/judge/settings','/judge/cap','/retrieval/save'].includes(url.pathname);
   let status=settingsStatus;
   if(writesFile&&url.pathname!=='/settings/roles'&&body.revision!==undefined&&body.revision!==previous)status=409;
   if(status===200&&url.pathname==='/settings/cache'){settingsServer.cache={chat_minutes:body.chat_minutes};}
   if(status===200&&url.pathname==='/settings/roles'){
    if(JSON.stringify(body.before)!==JSON.stringify(settingsServer.roles[body.role]))status=409;
    else {
     delete settingsObjects[body.role];settingsServer.roles[body.role]=body.entries;
     for(const name of ['curator','retro','checker','librarian']){
      if(settingsObjects[name])settingsServer.roles[name]=[{service_tier:settingsServer.roles.reviewer[0]?.service_tier||'',...settingsObjects[name]}];
     }
    }
   }
   if(status===200&&url.pathname==='/settings/limits'){const {revision,...limits}=body;settingsServer.limits={...settingsServer.limits,...limits};settingsServer.tools={...settingsServer.tools,run_idle_timeout:body.run_idle_timeout};}
   if(status===200&&url.pathname==='/settings/assistant'){const {revision,...assistant}=body;settingsServer.assistant={...settingsServer.assistant,...assistant};}
   if(status===200&&url.pathname==='/settings/assistant/rule'){const rules=settingsServer.assistant.rules;settingsServer.assistant.rules=body.op==='delete'?rules.filter(rule=>JSON.stringify(rule)!==JSON.stringify(body.rule)):[...rules,body.rule];}
   if(status===200&&url.pathname==='/retrieval/save'){
    if(body.revision!==previous)status=409;
    else {const {revision,...retrieval}=body;settingsServer.retrieval={...retrieval,...(retrieval.provider==='gemini'&&!retrieval.model?{model:'gemini-embedding-001'}:{})};}
   }
   if(status===200&&url.pathname==='/judge/cap'){
    if(body.revision!==settingsServer.revision)status=409;
    else settingsServer.judge.monthly_usd_cap=body.monthly_usd_cap;
   }
   if(status===200&&url.pathname==='/judge/settings'){
    if(body.revision!==settingsServer.revision)status=409;
    else settingsServer.judge={...settingsServer.judge,mode:body.mode,provider:body.mode==='google'?'google':body.provider||'typesafe',model:body.mode==='google'?'gemini-decision-1':body.model||'jev-preview',url:body.url||''};
   }
   if(status===200&&['/judge/key','/judge/delete'].includes(url.pathname))settingsServer.judge[body.service==='google'?'google_key':'key']=url.pathname==='/judge/key';
   if(status===200&&url.pathname==='/judge/enabled')settingsServer.judge.enabled=body.enabled;
   settingsReplies.push(status);if(status===200&&writesFile)settingsServer.revision='r'+(++settingsRevision);
   const revision=settingsServer.revision;
   if(status===200&&writesFile)settingsAfterWrite?.(url.pathname);
   const j=settingsJudgeState(),pair=writesFile&&(body.revision!==undefined||url.pathname==='/settings/roles')?{previous_revision:previous,revision}:{};
   const value=url.pathname==='/settings/roles'?{...pair,snapshot_revision:settingsServer.revision,roles:settingsServer.roles,roles_inherited:settingsServer.roles_inherited}:['/judge/settings','/judge/cap','/retrieval/save'].includes(url.pathname)?{...pair,snapshot_revision:settingsServer.revision,judge:j,retrieval:settingsServer.retrieval}:url.pathname==='/judge/enabled'?{enabled:body.enabled}:url.pathname.startsWith('/settings/assistant')?{...pair,saved:true,warnings:[]}:['/settings/limits','/settings/cache'].includes(url.pathname)?{...body,...pair}:pair;
   const result=JSON.stringify(status===200?value:{error:url.pathname==='/settings/roles'?settingsRoleError:'test refusal'});
   if(['/judge/settings','/judge/cap','/retrieval/save'].includes(url.pathname)&&status===200&&settingsJudgeReplyHold)await new Promise(resolve=>settingsJudgeReplyRelease=resolve);
   return {ok:status===200,status,text:async()=>result};
  }
  if(url.pathname==='/api/settings'){settingsReads.push(url.pathname+url.search);settingsJudgeState();const snapshot=JSON.parse(JSON.stringify(settingsServer));if(settingsReadHold)await new Promise(resolve=>settingsReadRelease=resolve);return reply(snapshot);}
  if(url.pathname==='/api/settings/models'){const fail=modelsFail;modelsReads++;if(modelsHold)await new Promise(resolve=>modelsRelease=resolve);if(fail)throw new Error('model list unavailable');return reply(modelCatalog);}
  if(url.pathname==='/api/settings/cache'){
   const request={tag:cacheTag,fail:cacheFail,body:cacheServer(cacheTag)};cacheReads.push(url.search);
   if(cacheHold){cachePending.push(request);await new Promise(resolve=>request.release=resolve);}
   if(request.fail)throw new Error('cache rows unavailable');
   return reply(request.body);
  }
  return settingsFetch(path,options);
 };
 state.settings=null;state.models=null;state.modelsRequested=false;
`);}
const sent=()=>JSON.parse(run('JSON.stringify(settingsPosts)'));
const clearSent=()=>run('settingsPosts.length=0;settingsReplies.length=0');
const save=async()=>{await run('leaveSettings()');await flush();};
const advance=async(ms=500)=>{run(`settingsTick+=${ms}`);for(const [id,timer] of [...run('settingsTimers')])if(timer.at<=run('settingsTick')){run('settingsTimers').delete(id);timer.fn();}await flush();};
const role=name=>document.querySelector(`tbody[data-role="${name}"]`), entries=name=>role(name).querySelectorAll('tr[data-role-row]');
const first=()=>entries('implementer')[0], picks=entry=>entry.querySelectorAll('[data-pick]');
const pick=(entry,key)=>{const option=picks(entry).find(n=>n.dataset.pick===key);assert.ok(option,'missing '+key);option.click();};
export {$,T,providerRows,table,row,band,keys,posts,clear,point,dragTo,hostile,box,safe,sent,clearSent,save,advance,role,entries,first,picks,pick,openAccounts,installSettings};
