import assert from 'node:assert/strict';
const F=await import('./console_dom_fixture.mjs');
const {run,flush,document,boot,apiOverrides}=F;
const emit=async(project,event,value)=>{
 await run(`${project==='A'?'events':'projectStreams.get("B")'}.handlers.${event}({data:${JSON.stringify(JSON.stringify(value))}})`);
 await flush();
};
function navigation(unread,choices) {
 const marks=document.querySelectorAll('[data-design-choice]');
 const badges=document.querySelectorAll('[data-design-unread]');
 assert.equal(marks.length,2,'both navigation links must expose the mark');
 assert.equal(badges.length,2);
 const label=(unread?`대화 · 읽지 않은 답 ${unread}개`:'대화')+(choices?` · 답할 결정 카드 ${choices}개`:'');
 for(const mark of marks) {
  assert.equal(mark.hidden,choices===0);
  assert.equal(mark.getAttribute('aria-hidden'),'true');
  assert.equal(mark.closest('a').getAttribute('aria-label'),unread||choices?label:null);
 }
 for(const badge of badges) {
  assert.equal(badge.hidden,unread===0);
  assert.equal(badge.textContent,String(unread));
 }
}
apiOverrides.set('/api/settings',{roles:{reviewer:[{provider:'codex',model:'fixture'}]},models:{}});
boot('http://fixture.invalid/tasks');await flush();navigation(0,0);
const external=F.baseFor('B');external.snapshot.design_choices=[7,9];
await emit('B','base',{sources:[external]});navigation(0,2);
await emit('A','rows',{project:'A',design_choices:[7],design_unread:{7:2}});navigation(2,3);
await emit('B','rows',{project:'B',design_choices:[7]});navigation(2,2);
// Following a real navigation link must retain pending cards on a different screen.
document.querySelector('#sidebar nav a[href="/settings"]').click();await flush();
assert.equal(run('screen'),'settings');navigation(2,2);
await emit('B','rows',{project:'B',design_choices:[]});navigation(2,1);
await emit('A','rows',{project:'A',design_choices:[]});navigation(2,0);
await emit('A','rows',{project:'A',design_unread:{}});navigation(0,0);
// The card count includes the currently open chat, unlike its unread answer count.
boot('http://fixture.invalid/design/7?source=B');await flush();
const open=F.baseFor('B');open.snapshot.design_choices=[7];open.snapshot.design_unread={7:5};
await emit('B','base',{sources:[open]});navigation(0,1);
document.querySelector('#sidebar nav a[href="/settings"]').click();await flush();navigation(5,1);
// A failed source must not contribute cached cards or unread answers.
apiOverrides.set('/api/projects',{projects:F.projects.map(p=>p.id==='B'?{...p,error:'database unreadable'}:p)});
await emit('A','tables',{project:'A',tables:['projects']});navigation(0,0);
apiOverrides.delete('/api/projects');
await emit('A','tables',{project:'A',tables:['projects']});
await emit('B','base',{sources:[open]});navigation(5,1);
await emit('B','rows',{project:'B',design_choices:[],design_unread:{}});navigation(0,0);
assert.equal(run('screen'),'settings','a card push must not navigate');
console.log('PASS choice navigation: both links, all-source base/rows totals, combined accessible names, open-chat cards, other-screen pushes, failed-source exclusion and final empty reset');
console.log(`Environment ${process.version} ${process.platform}/${process.arch}; shipped console shell on isolated fixture DOM; no appearance assertions`);
