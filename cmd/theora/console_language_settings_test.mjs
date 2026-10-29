import assert from 'node:assert/strict';
import {V,run,boot,move,flush,document,Element,apiOverrides,projects,rows,goals,$,snapshot,writes,context} from './console_dom_fixture.mjs';
Object.defineProperties(Element.prototype,{
 previousElementSibling:{get(){return this.parentElement?.children[this.parentElement.children.indexOf(this)-1]||null;}},
 validity:{get(){const n=Number(this.value),min=Number(this.getAttribute('min')??-Infinity),max=Number(this.getAttribute('max')??Infinity);return {valid:(!this.hasAttribute('required')||this.value!=='')&&Number.isFinite(n)&&n>=min&&n<=max&&Number.isInteger(n)};}}
});
const code=process.argv[2],english=code==='en';
const hangul=/[\u1100-\u11ff\u3130-\u318f\uac00-\ud7af]/;
const untranslated=[];
function translated(root) {
 assert.ok(root,'missing rendered surface');
 if(!english)return root;
 const copy=root.cloneNode(true);
 for(const node of copy.querySelectorAll('[data-user]'))node.remove();
 for(const button of root.querySelectorAll('[data-app-label]'))if(hangul.test(button.dataset.appLabel))untranslated.push('application label: '+button.dataset.appLabel);
 if(hangul.test(copy.textContent))untranslated.push(copy.textContent);
 for(const node of [copy,...copy.querySelectorAll('*')])for(const key of ['aria-label','aria-roledescription','aria-valuetext','title','placeholder','data-tip','data-app-label'])if(hangul.test(node.getAttribute(key)||''))untranslated.push(key+': '+node.getAttribute(key));
 return root;
}
function render(html) {const root=new Element();root.innerHTML=html;document.body.append(root);return translated(root);}
const provider={id:'codex',name:'Codex',login:true,key:true,connected:true};
const model={id:'m',listed:true,context_tokens:100000,reasoning_efforts:['high'],service_tiers:[]};
const target={provider:'codex',model:'m',effort:'high'};
const account={provider:'codex',key:'a',kind:'oauth',rank:1,name:'account',connected:true,state:'active',plan:'Pro',expires_at:'2030-01-01T00:00:00Z',subscription_until:'2020-01-01T00:00:00Z'};
const quota={...account,observed_at:'2026-01-01T00:00:00Z',windows:[{label:'1주 · 모델',label_text:english?'1 week · Model':'1주 · 모델',used_percent:95,resets_at:'2030-01-01T00:00:00Z'}]};
const judge={name:'Jev',key:true,enabled:true,status:'정상',cap:'$10',percent:5,url:'https://typesafe.invalid',month:{requests:1,input:200,output:5,cost:'$0.50'},today:{requests:1,input:200,output:5,cost:'$0.50'},all:{requests:1,input:200,output:5,cost:'$0.50'}};
const data={accounts:[account],credits:{},models:{codex:[model]},models_shown:['codex:m'],roles:{implementer:[target],reviewer:[target],maestro:[target],curator:[],retro:[],checker:[],librarian:[]},roles_inherited:{maestro:'implementer'},judge,telegram:{configured:true,chat_title:'chat',pending:{chat_title:'pending'}},retro:{configured:true,every:'1d',at:'12:00',running:true,next:'2030-01-01T00:00:00Z',last:{id:1,finished_at:'2026-01-01T00:00:00Z',trigger:'manual',status:'done',cards:2}},limits:{max_parallel_tasks:2,compaction_percent:50},cache:{keep_alive:{codex:true}}};
V.setProviderSource(()=>[provider]);
data.assistant={mode:'sandbox',detect_threshold:0.65,rules:[],folders:[]};
for(const tab of ['accounts','roles','execution','notify','mcp','chat','theme'])render(V.settings(data,tab));
render(V.accountDialog());render(V.retroStartDialog(12));render(V.retroStartModels(data,target));
const folderForm=render(V.folderForm());
assert.equal(folderForm.querySelector('#folder-path').textContent,english?'Choose a folder':'폴더를 고르세요');
render(V.retroStatus({configured:false,every:'off'}));
render(V.judgeKeyCard({key:false,enabled:false}));
for(const state of ['active','exhausted','rejected','idle'])render(V.accountBadge({...account,state,until:'2030-01-01T00:00:00Z'}));
render(V.accountBadge({...account,state:'exhausted',reason:'credit: empty'}));
for(const kind of ['oauth','api_key'])render('<table>'+V.accountRow({...account,kind,portal:false},{},{a:{pending:true}})+'</table>');
const details=render(V.quotaDetails(quota,'a'));
assert.equal(details.querySelector('.quota-label').textContent,quota.windows[0].label_text);
assert.equal(details.querySelector('.quota-label').dataset.tip,quota.windows[0].label_text);
const cells=render(V.quotaCells(quota,{}));assert.equal(cells.querySelector('.quota-label').textContent,quota.windows[0].label_text);
assert.equal(cells.querySelector('.quota-bar').classList.contains('critical'),true);
render(V.quotaWindows({...quota,windows:[]}));render(V.quotaDetails({...quota,kind:'api_key',credits:'$12.34'},'a'));
for(const status of ['정상','disabled']){
 const root=render(V.judgeLine({...judge,status}));
 assert.equal(root.querySelector('.badge').classList.contains('warning'),status!=='정상');
 assert.equal(root.querySelector('.badge').textContent,status==='정상'?(english?'Normal':'정상'):status);
}
render(V.judgeUsage(judge));
const totals={uncached:100,input:200,cache:100,output:10,runs:2,failed:1,jev:'$0.50'};
for(const by of ['goal','stage','model']){
 const total=by==='model'?{...totals,responses:3}:totals;
 render(V.usage({total,rows:[{...total,id:by==='stage'?'implement':'g'}]},[],by));
 const summary=new Element();summary.textContent=V.usageSummary(total);translated(summary);
}
render(V.usage({total:totals,rows:[]}));
for(const report of [null,{rows:[],since:null},{error:'offline'}, {since:'2026-01-01T00:00:00Z',rows:[{provider:'codex',model:'m',effect:-12.3,counts:{compaction:2,prefix:1,target:1,gap_5_60:1,gap_60:1,unknown:1,reinput:100}},{provider:'codex',model:'n',effect:2,counts:{}}]}])render(V.cacheCard(data.cache,report));
render(V.modelMenu('curator','codex:missing',data.models,[],new Set(),1,3));
render(V.shownModelsCard({codex:[{id:'unknown',listed:false}],status:{codex:{ok:false}}},['codex:unknown'],{}));
render(V.modelEditPanel({key:'codex:m',provider:'codex',model:'m',windowPart:true,effortPart:true,windowValue:0,placeholder:100000,effortList:['high'],errors:['offline'],busy:'window'}));
render(V.roleEntryBadge([{...account,state:'rejected'}],'codex'));
render(V.roleEntryBadge([{...account,state:'exhausted',until:'2030-01-01T00:00:00Z'}],'codex',Date.parse('2026-01-01')));

const user='사용자 글';
const task={...rows[0],title:user,brief:{why:user,what:user,how:user},before:[],after:[],runs:[],touches:['source'],spec:user};
const overview=render(V.taskOverviewData(task));
const userCells=overview.querySelectorAll('td[data-user]');
assert.equal(userCells.length,4);
assert.deepEqual(userCells.map(cell=>cell.parentElement.querySelector('th').textContent),english?['Why','What','How','Where']:['왜','무엇을','어떻게','어디서']);
for(const cell of userCells.slice(0,3))assert.equal(cell.textContent,user);
const fallback=render(V.taskOverviewData({...task,brief:null,execution:{},execution_before:[],runs:[{id:1,stage:'implement',status:'failed',failure:user,attempt:1,round:1,uncached:100,output:10}]}));
assert.equal(fallback.querySelectorAll('td[data-user]')[2].textContent,english?'See the original spec':'spec 원문 참고');
const goal={...goals[0],title:user,summary:user,spec:user,tasks:[task]};
render(V.goalOverview(goal,''));
const project={...projects[0],name:'project',engine:snapshot.engine};
render(V.projects({projects:[project],goals:[{...goal,total:1,done:0}]}));
for(const tab of ['goals','overview'])render(V.projectPanel({project,goals:[{...goal,total:1,done:0}],tasks:[task],engine:snapshot.engine},tab));
render(V.projectPanel({project,goals:[],tasks:[],engine:snapshot.engine}));
render(V.goalIssueCard({id:'g',project:'A',seq:1,issue_close_failed:7}));
render(V.doneTable({view:'goals',groups:[{...rows[0],count:2,attempts:2,completed_at:'2026-01-01T00:00:00Z',rows:[]}],page:1,total:1}));
render(V.doneTable({view:'tasks',rows:[],page:1,total:0},new Set(),undefined,true));

const arm={name:'a',provider:'codex',model:'m'};
const report={id:'comparison',goal:'g',project:'A',goal_seq:1,stopped:true,arms:[arm,{...arm,name:'b'}],pairs_total:1,tasks:{total:2,done:1,running:1},created_at:'2026-01-01T00:00:00Z',summary:[{arm:'a',n:1,passed:1,r1_passed:1,r1_pass_rate:1,rounds_mean:1,implement_uncached:100,implement_output:10,wall_mean_min:1,findings:0}],pairs:[{pair:1,source:'g/t',source_title:'task',arms:{a:{task:'a',finished:true,outcome:'done',attempt:2,rounds:2,execution:2,implement_uncached:100,implement_output:10,wall_min:1,questions:1},b:{task:'b',finished:false,status:'running',attempt:1,rounds:1,execution:1}}}]};
render(V.compareList({compares:[]}));render(V.compareList({compares:[{...report,pairs:1}]}));
render(V.compareReport(report));render(V.compareReport({...report,rule:{pass_gap_points:{b:2},implement_token_ratio:{b:0.5}}}));
render(V.compareDialog('comparison'));render(V.compareArm('a',data.models));render(V.compareCandidates([],new Set()));

apiOverrides.set('/api/settings',data);apiOverrides.set('/api/settings/models',data.models);
apiOverrides.set('/api/settings/cache',{rows:[],since:null});apiOverrides.set('/api/quotas',[quota]);
apiOverrides.set('/api/compare',{compares:[]});apiOverrides.set('/api/compare/candidates',{rows:[],total:0});
apiOverrides.set('/api/compare/report/comparison',report);
for(const by of ['goal','stage','model'])apiOverrides.set('/api/usage?by='+by,{total:by==='model'?{...totals,responses:3}:totals,rows:[{...totals,id:by==='stage'?'implement':'g'}],judge});
apiOverrides.set('/api/project/inspect',{state:'empty',actions:{init:true,files:[],guide:true}});
apiOverrides.set('/api/project/folders',{path:'',folders:[]});
apiOverrides.set('/api/mcp',{servers:[{name:'server',kind:'command',command:['node','server'],state:'connected',tool_count:1,tools:['read']} ]});
boot('http://fixture.invalid/settings/accounts');await flush();
run('state.snapshot.providers='+JSON.stringify([provider]));
await run('refresh(true)');await flush();translated($('content'));
run('quotas()');translated($('quota-card'));
assert.equal($('quota-menu').querySelector('.chip').textContent,quota.windows[0].label_text);
for(const tab of ['roles','execution','notify','chat','mcp','theme','gestures']){
 const link=document.querySelector('.settings-nav a[href="/settings/'+tab+'"]');assert.ok(link);
 link.click();await flush();translated($('content'));
 assert.equal(document.querySelector('.settings-body').dataset.settingsTab,tab);
 if(tab==='execution'){
  const input=$('max-parallel-tasks'),before=writes.length;
  input.value='17';assert.equal(input.validity.valid,false);
  input.dispatchEvent({type:'input',bubbles:true});await flush();
  const error=$('limits-section').querySelector('.model-error');translated(error);
  assert.equal(error.textContent,english?'Parallel Task count must be an integer from 1 to 16.Try again':'병렬 수는 1~16 정수입니다.다시 시도');
  assert.equal(input.value,'17');assert.equal(writes.length,before,'invalid limits must not be saved');
  await run('flushSettings()');assert.equal(writes.length,before,'invalid limits must not enter the save queue');
 }
 if(tab==='chat')assert.ok($('assistant-settings'));
 if(tab==='mcp')assert.ok($('mcp-name'),'MCP must finish loading its real body');
 if(tab==='theme')assert.ok($('theme-editor'),'theme must render its editor, not just navigation');
 if(tab==='gestures'){
  document.querySelector('[data-action="gesture-add"]').click();await flush();translated($('gesture-dialog'));
  assert.equal($('gesture-dialog').getAttribute('aria-label'),english?'Add mapping':'매핑 추가');
  $('gesture-sequence').value='RX';document.querySelector('[data-action="gesture-confirm"]').click();await flush();translated($('gesture-dialog'));
  assert.equal($('gesture-error').textContent,english?'Check the direction sequence and choose an available action.':'방향 조합과 제공 동작을 확인하세요.');
  document.querySelector('[data-action="gesture-cancel"]').click();await flush();
 }
}
await move('/projects');translated($('content'));
for(const kind of ['add','rename','prefix','move']){
 run('projectDialog(null,'+JSON.stringify({kind,name:'project',path:'/isolated/A',prefix:'AL'})+')');await flush();
 translated($('project-dialog'));
 if(kind==='add'){
  run("applyProjectInspect({state:'empty',actions:{init:true,guide:true,files:[]}})");translated($('project-dialog'));
  const browse=$('project-dialog').querySelector('[data-action="folder-browse"]');browse.click();await flush();
  translated($('folder-dialog'));
  assert.equal($('folder-path').textContent,english?'Choose a folder':'폴더를 고르세요');
  $('folder-dialog').close();await flush();
 }
 $('project-dialog').close();await flush();
}
run('accountDialog()');translated($('account-dialog'));$('account-dialog').close();await flush();
const languageUsageFetch=context.fetch;
context.fetch=async(path,options)=>{
 const q=new URL(path,'http://fixture.invalid').searchParams;
 if(new URL(path,'http://fixture.invalid').pathname!=='/api/usage'||q.get('mode')!=='analysis')return languageUsageFetch(path,options);
 const measure={recorded:1,confirmed:1,confirmed_n:1,missing_n:0,unknown_n:0,invalid_n:0};
 const aggregate={tokens:Object.fromEntries(['input','uncached','cached','output','write','write_5m','write_1h','input_output'].map(k=>[k,measure])),hit:1,reuse:1,hit_input:1,hit_cached:1,reuse_sum:1,coverage:{total:1,hit_n:1,hit_m:1,reuse_n:1,reuse_m:1}};
 return {ok:true,status:200,json:async()=>({available:true,home_available:true,history_available:true,as_of:'2026-01-01T00:00:00Z',from:q.get('from'),to:q.get('to'),zone:q.get('zone'),by:q.get('by'),bucket:q.get('bucket'),filters:{},facets:{},rows:[{...aggregate,key:q.get('by')==='stage'?'implement':'model'}],total:aggregate,quotas:[],series:[],relations:[]})};
};
await move('/usage');translated($('content'));translated($('page-tools'));
for(const by of ['stage','model']){
 const select=document.querySelector('[data-usage-query="by"]');select.value=by;select.dispatchEvent({type:'change',bubbles:true});await flush();translated($('content'));translated($('page-tools'));
}
await move('/compare/report/comparison');translated($('content'));
await move('/compare');await run('compareDialog()');await flush();translated($('compare-dialog'));
const form=$('compare-form'),arms=[...$('compare-arms').querySelectorAll('.compare-arm-card')],beforeReject=writes.length;
async function rejectCompare(message) {
 form.dispatchEvent({type:'submit',bubbles:true,preventDefault(){this.defaultPrevented=true;}});await flush();
 translated($('compare-error'));assert.equal($('compare-error').textContent,message);
 assert.equal(writes.length,beforeReject,'rejected comparison must not be posted');
 assert.equal($('compare-form'),form);assert.equal($('compare-dialog').open,true);
 assert.equal(form.querySelector('fieldset').disabled,false);assert.equal(form.querySelector('[type=submit]').disabled,false);
}
await rejectCompare(english?'Choose a model for each arm.':'각 arm의 모델을 선택하세요.');
for(const arm of arms){
 arm.querySelector('.model-name').click();await flush();
 const option=arm.querySelector('[data-pick="codex:m"]');assert.ok(option);option.click();await flush();
 assert.equal(arm.querySelector('[data-compare-role=implementer]').dataset.model,'codex:m');
}
arms[1].querySelector('[name=arm]').value='a';
await rejectCompare(english?'Arm names must be unique.':'arm 이름이 중복됩니다.');
assert.equal(arms[1].querySelector('[name=arm]').value,'a');
arms[1].querySelector('[name=arm]').value='b';
form.querySelector('[data-compare-role=grader] [data-pick="codex:m"]').click();await flush();
await rejectCompare(english?'Select Tasks.':'Task를 선택하세요.');
for(const arm of arms)assert.equal(arm.querySelector('[data-compare-role=implementer]').dataset.model,'codex:m');
$('compare-dialog').close();await flush();
assert.deepEqual(untranslated,[],'platform text must use the selected language');
console.log('PASS '+code+' all settings tab bodies/navigation including gesture dialog validation, projects/folder/dialogs, usage, model/role/account/cache states, compare reports/dialogs; quota label_text and raw Normal/data-user decisions');
console.log('Environment: '+process.version+' '+process.platform+'/'+process.arch+'; shipped console assets with isolated DOM/API, no native layout or operational state');
