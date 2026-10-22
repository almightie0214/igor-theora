import assert from 'node:assert/strict';
import {run,flush,move,dispatch,$,document,body,html,counts,requests,rows,push,apiOverrides,writes,eventStream,snapshot,location} from './console_dom_fixture.mjs';

async function checkInbox() {
 const hostile='<img src=x onerror="bad"> "';
 const argv=JSON.stringify(['curl','a  b','a\nb',hostile]),reason='first\n'+hostile+'\nthird\nfourth';
 snapshot.inbox=[{kind:'run_request',key:'run-key',goal:'g',task:'t',seq:7,title:'🔧 명령 승인 T-1 | Alpha Task',argv,text:reason},{kind:'decision',key:'decision-key',goal:'g',task:'t',seq:1,task_title:'Alpha Task',title:'🧭 Maestro 결정',text:'설계대로 경로 추가\nsecond'},{kind:'retro',key:'retro-key',id:'retro-id',text:hostile}];
 await move('/tasks');await push();$('bell').click();
 assert.equal($('inbox').hidden,false);assert.equal($('bell').getAttribute('aria-expanded'),'true');assert.match($('inbox').textContent,/T-1 \| Alpha Task/);
 document.querySelector('.inbox-head').click();assert.equal($('inbox').hidden,false);
 assert.deepEqual(document.querySelectorAll('#inbox .source-text').map(n=>n.textContent),[argv,reason]);assert.equal(document.querySelector('#inbox img'),null);
 assert.match($('inbox').textContent,/조율자 결정/);assert.match($('inbox').textContent,/설계대로 경로 추가/);assert.match($('inbox').textContent,/자가개선/);assert.doesNotMatch($('inbox').textContent,/🧭 Maestro 결정/);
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
 // Force a same-snapshot SSE paint while the request is still waiting.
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
 assert.deepEqual(keys(),[]);assert.equal($('inbox-count').textContent,'0');assert.equal(document.activeElement,$('bell'));
 await flush();assert.deepEqual(JSON.parse(writes.at(-1).options.body),{keys:['decision-key','retro-key']});
 assert.equal(requests.length,before+3);
 snapshot.inbox=[];await push(); // A reflected snapshot forgets the local hidden keys.
 snapshot.inbox=inboxRows.slice(0,2);await push();assert.deepEqual(keys(),['run-key','decision-key']);
 buttons()[1].focus();buttons()[1].click();assert.equal(focused(),'run-key');
 buttons()[0].click();assert.equal(document.activeElement,$('bell'));await flush();
 console.log('PASS inbox dismiss: immediate rows/counts before replies, independent writes, same-snapshot SSE focus, failure rollback/toast, visible-only all, next/previous/bell focus and hidden-key cleanup without refresh');
 // Link filtering and escaping on exactly the inbox URL output path.
 for(const url of ['https://example.invalid/?q=" onclick="bad','http://example.invalid/','javascript:alert(1)','data:text/html,bad']) {
  snapshot.inbox=[{key:'url',kind:'push_failed',title:hostile,text:hostile,url}];await push();
  const link=document.querySelector('#inbox a');assert.equal(!!link,/^https?:/.test(url));
  if(link){assert.equal(link.getAttribute('href'),url);assert.equal(link.getAttribute('rel'),'noopener noreferrer');assert.equal(link.hasAttribute('onclick'),false);}
  assert.equal(document.querySelector('#inbox img'),null);assert.ok($('inbox').textContent.includes(hostile));
 }
 snapshot.inbox=[{key:'auth',kind:'auth_paused'}];await push();assert.equal(document.querySelector('#inbox a').getAttribute('href'),'/settings/accounts');
 snapshot.inbox=[];await push();assert.match($('inbox').textContent,/볼 것이 없습니다/);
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
