import assert from 'node:assert/strict';
import {run,flush,move,dispatch,$,document,body,html,counts,requests,rows,push,apiOverrides,writes,eventStream,snapshot,sourceInboxes,location,back,boardRows,designDraws} from './console_dom_fixture.mjs';

async function checkInbox() {
 const hostile='<img src=x onerror="bad"> "';
 const argv=JSON.stringify(['curl','a  b','a\nb',hostile]),reason='first\n'+hostile+'\nthird\nfourth';
 snapshot.inbox=[{kind:'run_request',key:'run-key',goal:'g',task:'t',seq:7,title:'🔧 명령 승인 T-1 | Alpha Task',argv,text:reason},{kind:'decision',key:'decision-key',goal:'g',task:'t',seq:1,task_title:'Alpha Task',title:'🧭 Maestro 결정',text:'설계대로 경로 추가\nsecond\ndecision third omitted'},{kind:'retro',key:'retro-key',id:'retro-id',text:hostile}];
 await move('/tasks');await push();$('bell').click();
 assert.equal($('inbox-count').textContent,'3');assert.equal($('inbox-count').hidden,false);
 assert.equal($('inbox').hidden,false);assert.equal($('bell').getAttribute('aria-expanded'),'true');assert.match($('inbox').textContent,/T-1 \| Alpha Task/);
 document.querySelector('.inbox-head').click();assert.equal($('inbox').hidden,false);
 assert.deepEqual(document.querySelectorAll('#inbox .source-text').map(n=>n.textContent),[argv,reason]);assert.equal(document.querySelector('#inbox img'),null);
 assert.match($('inbox').textContent,/조율자 결정/);assert.match($('inbox').textContent,/설계대로 경로 추가/);assert.match($('inbox').textContent,/자가개선/);assert.doesNotMatch($('inbox').textContent,/🧭 Maestro 결정/);assert.doesNotMatch($('inbox').textContent,/decision third omitted/);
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
 assert.deepEqual(keys(),[]);assert.equal($('inbox-count').textContent,'0');assert.equal($('inbox-count').hidden,true);assert.equal(document.activeElement,$('bell'));
 await flush();assert.deepEqual(JSON.parse(writes.at(-1).options.body),{keys:['decision-key','retro-key']});
 assert.equal(requests.length,before+3);
 snapshot.inbox=[];await push(); // A reflected snapshot forgets the local hidden keys.
 snapshot.inbox=inboxRows.slice(0,2);await push();assert.deepEqual(keys(),['run-key','decision-key']);
 assert.equal($('inbox-count').textContent,'2');assert.equal($('inbox-count').hidden,false);
 buttons()[1].focus();buttons()[1].click();assert.equal(focused(),'run-key');
 buttons()[0].click();assert.equal(document.activeElement,$('bell'));await flush();
 console.log('PASS inbox dismiss: immediate rows/counts before replies, independent writes, same-snapshot SSE focus, failure rollback/toast, visible-only all, next/previous/bell focus and hidden-key cleanup without refresh');
 for(const url of ['https://example.invalid/?q=" onclick="bad','http://example.invalid/','javascript:alert(1)','data:text/html,bad']) {
  snapshot.inbox=[{key:'url',kind:'push_failed',title:hostile,text:hostile,url}];await push();
  const link=document.querySelector('#inbox a');assert.equal(!!link,/^https?:/.test(url));
  if(link){assert.equal(link.getAttribute('href'),url);assert.equal(link.getAttribute('rel'),'noopener noreferrer');assert.equal(link.hasAttribute('onclick'),false);}
  assert.equal(document.querySelector('#inbox img'),null);assert.ok($('inbox').textContent.includes(hostile));
 }
 snapshot.inbox=[{key:'auth',kind:'auth_paused'}];await push();assert.equal(document.querySelector('#inbox a').getAttribute('href'),'/settings/accounts');
 snapshot.inbox=[];await push();assert.match($('inbox').textContent,/볼 것이 없습니다/);
 assert.equal($('inbox-count').textContent,'0');assert.equal($('inbox-count').hidden,true);
 console.log('PASS inbox count: positive counts visible, dismiss-all and empty snapshot hide zero, new items show the count again');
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
await checkInbox();

async function checkFirstSetup() {
 const providers=[{id:'codex',name:'Codex',login:true,key:false,connected:true}];
 run(`t=(id,...args)=>id.replace(/\\{(\\d+)\\}/g,(_,n)=>args[n]??'')`);
 snapshot.providers=providers.map(provider=>({...provider,connected:false}));
 snapshot.engine.setup_needed=['implementer','reviewer','maestro','briefer'];
 snapshot.inbox=[{key:'existing',kind:'push_failed',title:'existing notice'}];
 await move('/tasks');await push();if($('inbox').hidden)$('bell').click();
 const setup=()=>document.querySelector('#inbox [data-setup]');
 assert.equal(document.querySelector('#inbox .inbox-item'),setup(),'setup must be first');
 assert.match(setup().textContent,/처음 설정/);
 assert.deepEqual(setup().querySelectorAll('a').map(a=>a.getAttribute('href')),['/settings/accounts','/settings/roles']);
 assert.match(setup().textContent,/구현자 · 검토자 · 조율자 · 보고자/);
 assert.equal($('inbox-count').textContent,'2');
 snapshot.providers=providers;await push();
 assert.deepEqual(setup().querySelectorAll('a').map(a=>a.getAttribute('href')),['/settings/roles']);
 apiOverrides.set('/api/settings',{roles:{},models:{},accounts:[],telegram:{}});
 apiOverrides.set('/api/settings/models',{});
 setup().querySelector('a').click();await flush();
 assert.equal(location.pathname,'/settings/roles');
 await move('/tasks');apiOverrides.delete('/api/settings');apiOverrides.delete('/api/settings/models');
 snapshot.engine.setup_needed=['reviewer'];await push();
 assert.match(setup().textContent,/검토자/);assert.doesNotMatch(setup().textContent,/구현자|조율자|보고자/);
 snapshot.engine.setup_needed=[];await push();
 assert.equal(setup(),null);assert.equal($('inbox-count').textContent,'1');
 snapshot.providers=[];await push();
 assert.deepEqual(setup().querySelectorAll('a').map(a=>a.getAttribute('href')),['/settings/accounts']);
 snapshot.providers=providers;snapshot.inbox=[];await push();run('t=id=>id');
 assert.equal(setup(),null);assert.equal($('inbox-count').hidden,true);
 console.log('PASS first setup: first inbox item, only missing account/role steps and links, role names and count, completion removes item');
}
await checkFirstSetup();

async function checkTaskInboxNavigation() {
 snapshot.inbox=[{kind:'blocked',key:'task-open',goal:'g',task:'t',text:'needs attention'}];
 await move('/design/1?source=B');$('bell').click();
 assert.equal(body.dataset.screen,'design');assert.equal($('title').textContent,'대화');
 const chatContent=$('content').firstChild,draws=designDraws.length;
 document.querySelector('#inbox [data-task="g/t"][data-source="A"]').click();await flush();
 assert.equal(location.pathname,'/task/g/t');assert.equal(location.searchParams.get('from'),'tasks');
 assert.equal(location.searchParams.get('source'),'A');assert.equal(run('state.source'),'A');
 assert.equal(body.dataset.screen,'tasks');assert.equal($('title').textContent,'Task 보드');
 assert.ok(boardRows().includes('A/g/t'));assert.match($('board').textContent,/Alpha Task/);
 assert.equal($('detail').hidden,false);assert.match($('detail-heading').textContent,/Alpha Task/);
 await back(-1);await flush();
 assert.equal(location.pathname,'/design/1');assert.equal(location.searchParams.get('source'),'B');
 assert.equal(body.dataset.screen,'design');assert.equal($('title').textContent,'대화');
 assert.equal($('detail').hidden,true);assert.ok(designDraws.length>draws);
 assert.notEqual($('content').firstChild,chatContent);assert.ok($('content').firstChild);
 await move('/tasks?view=status');
 const board=$('board');
 if($('inbox').hidden)$('bell').click();
 document.querySelector('#inbox [data-task="g/t"][data-source="A"]').click();await flush();
 assert.equal(location.pathname,'/task/g/t');assert.equal(body.dataset.screen,'tasks');
 assert.equal($('board'),board);assert.equal($('detail').hidden,false);assert.match($('detail-heading').textContent,/Alpha Task/);
 await back(-1);await flush();
 assert.equal(location.pathname,'/tasks');assert.equal($('detail').hidden,true);assert.ok(boardRows().includes('A/g/t'));
 snapshot.inbox=[];await push();
 console.log('PASS inbox Task navigation: chat moves to Task board with matching source and detail, browser back redraws chat; board notification keeps the list and back closes detail');
}
await checkTaskInboxNavigation();

snapshot.inbox=[{kind:'handover',key:'handover:g/t:42',chat:1,goal:'g',task:'t',title:'T-1 | Alpha Task',text:'원인 분석\n지시 답안'}];
await move('/tasks');await push();$('bell').click();
assert.match($('inbox').textContent,/비서 분석/);assert.match($('inbox').textContent,/T-1 \| Alpha Task/);
document.querySelector('#inbox [data-action="design-open"][data-source="A"]').click();await flush();
assert.equal(location.pathname,'/design/1');assert.equal(location.searchParams.get('source'),'A');
assert.equal(body.dataset.screen,'design');assert.equal($('inbox').hidden,true);
snapshot.inbox=[];await push();
console.log('PASS handover inbox navigation: assistant analysis opens its chat with matching source and closes inbox');

async function checkLandingInbox() {
 const manual='직접 볼 것: 화면\n모바일\n확인, two, three(외 1개)';
 const key='landing-check:original:42',text=`실패 1개 · 수정 Goal 5를 등록했습니다 · ${manual} · .theora/evidence/original/check-42/`;
 snapshot.inbox=[{kind:'landing_check',key,goal:'g',task:'t',title:'Original Goal',text}];
 await move('/design/1?source=B');await push();if($('inbox').hidden)$('bell').click();
 assert.match($('inbox').textContent,/착륙 확인/);assert.match($('inbox').textContent,/Original Goal/);
 assert.match($('inbox').textContent,/\.theora\/evidence\/original\/check-42\//);
 assert.equal(document.querySelector('#inbox .inbox-body').textContent,text);
 document.querySelector('#inbox [data-task="g/t"][data-source="A"]').click();await flush();
 assert.equal(location.pathname,'/task/g/t');assert.equal(location.searchParams.get('source'),'A');assert.match($('detail-heading').textContent,/Alpha Task/);
 const dismiss=document.querySelector('#inbox [data-action="inbox-dismiss"]');dismiss.click();await flush();
 assert.deepEqual(JSON.parse(writes.at(-1).options.body),{keys:[key]});assert.equal($('inbox-count').hidden,true);
 await push();assert.equal(document.querySelector('#inbox [data-action="inbox-dismiss"]'),null,'same check returned after dismiss');
 snapshot.inbox=[];await push();
 const manualText=`다시 실패 1개 · 직접 확인이 필요합니다 · ${manual} · .theora/evidence/original/check-43/`;
 snapshot.inbox=[{kind:'landing_check',key:'landing-check:original:43',title:'Original Goal',text:manualText}];await push();
 assert.match($('inbox').textContent,/직접 확인이 필요합니다/);assert.equal(document.querySelector('#inbox [data-task]'),null);
 assert.equal(document.querySelector('#inbox .inbox-body').textContent,manualText);
 const address=location.href,written=writes.length;
 document.querySelector('#inbox .inbox-item').click();await flush();
 assert.equal(location.href,address);assert.equal(writes.length,written);
 snapshot.inbox=[];await push();
 console.log('PASS landing check inbox: translated kind, complete multiline manual names/following items/count/evidence folder, original Goal title, fix Task/source navigation, same-key dismiss and non-navigable manual notice');
}
await checkLandingInbox();

async function checkProjectInbox() {
 const task={kind:'blocked',key:'same-task',goal:'g',task:'t',text:'needs attention'};
 const retro={kind:'retro',key:'same-retro',id:'same-card',title:'retro'};
 const ready={kind:'design_ready',key:'same-ready',chat:1,goal:'new-goal',revision:3,title:'ready'};
 snapshot.inbox=[task,{...retro,source:'Alpha card'},ready];
 sourceInboxes.set('B',[{...task},{...retro,source:'Beta card'},{...ready}]);
 await move('/design?project=A');await push();$('bell').click();
 assert.equal(run('projectStreams.get("B")?.path'),'/events?project=B','inbox source disconnected outside the board');
 assert.match($('inbox').textContent,/Alpha/);assert.match($('inbox').textContent,/Beta/);
 assert.equal($('inbox-count').textContent,'6');
 assert.equal(run('state.snapshot.project.name'),'Alpha','foreign base replaced startup state');
 const buttons=()=>document.querySelectorAll('#inbox [data-action="inbox-dismiss"]');
 const visible=()=>buttons().map(b=>b.dataset.source+'/'+b.dataset.key);
 const bAction=action=>document.querySelector(`#inbox [data-action="${action}"][data-source="B"]`);
 assert.equal(document.querySelector('#inbox [data-action="grant"][data-source="A"]'),null);
 assert.ok(bAction('grant'),'foreign task lookup must use its own blocked state');
 document.querySelector('#inbox [data-task="g/t"][data-source="B"]').click();await flush();
 assert.equal(run('state.source'),'B');assert.match($('detail-heading').textContent,/Beta Task/);
 bAction('design-open').click();await flush();
 assert.equal(location.pathname,'/design/1');assert.equal(location.searchParams.get('source'),'B');assert.equal($('inbox').hidden,true);
 $('bell').click();bAction('design-register').click();await flush();
 assert.equal(writes.at(-1).url.pathname,'/design/register');assert.equal(writes.at(-1).url.searchParams.get('project'),'B');
 assert.deepEqual(JSON.parse(writes.at(-1).options.body),{chat:1,goal:'new-goal',revision:3});
 apiOverrides.set('/api/settings',{roles:{reviewer:[{provider:'codex',model:'fixture',effort:'high'}]},models:{},models_shown:[]});
 apiOverrides.set('/design/send',{chat:9});bAction('design-chat').click();await flush();
 document.querySelector('[data-action="retro-start-submit"]').click();await flush();apiOverrides.delete('/api/settings');
 const chatWrite=writes.at(-1);assert.equal(chatWrite.url.pathname,'/design/send');assert.equal(chatWrite.url.searchParams.get('project'),'B');
 assert.deepEqual(JSON.parse(chatWrite.options.body).attachments,[{name:'same-card.md',mime:'text/plain',data:'Beta card'}]);
 assert.equal(location.pathname,'/design/9');assert.equal(location.searchParams.get('source'),'B');apiOverrides.delete('/design/send');
 $('bell').click();
 const bDismiss=buttons().find(b=>b.dataset.source==='B'&&b.dataset.key==='same-task');bDismiss.focus();bDismiss.click();
 assert.ok(visible().includes('A/same-task'));assert.ok(!visible().includes('B/same-task'));
 assert.equal(document.activeElement.dataset.source,'B');assert.equal(document.activeElement.dataset.key,'same-retro');
 await push();assert.ok(!visible().includes('B/same-task'));assert.equal(document.activeElement.dataset.source,'B');
 await flush();assert.equal(writes.at(-1).url.searchParams.get('project'),'B');assert.deepEqual(JSON.parse(writes.at(-1).options.body),{keys:['same-task']});
 let release,reject;
 apiOverrides.set('/inbox/dismiss?project=A',new Promise(resolve=>release=resolve));
 apiOverrides.set('/inbox/dismiss?project=B',new Promise((_resolve,no)=>reject=no));
 const before=writes.length;document.querySelector('[data-action="inbox-dismiss-all"]').click();
 assert.deepEqual(visible(),[]);assert.equal(document.activeElement,$('bell'));
 assert.deepEqual(writes.slice(before).map(w=>[w.url.searchParams.get('project'),JSON.parse(w.options.body).keys]),[['A',['same-task','same-retro','same-ready']],['B',['same-retro','same-ready']]]);
 release({});reject(new Error('Beta dismiss failed'));await flush();
 assert.deepEqual(visible(),['B/same-retro','B/same-ready']);assert.match($('toasts').textContent,/Beta dismiss failed/);
 apiOverrides.delete('/inbox/dismiss?project=A');apiOverrides.delete('/inbox/dismiss?project=B');
 snapshot.inbox=[];sourceInboxes.set('B',[]);await push();
 sourceInboxes.set('B',[task]);await push();assert.deepEqual(visible(),['B/same-task']);
 console.log('PASS project inbox: all-source live rows on design, source labels and task state, foreign task/design/register/retro writes, colliding-key isolation and focus, per-source dismiss-all rollback and hidden-key cleanup');
}
await checkProjectInbox();
