import assert from 'node:assert/strict';
import {boot,flush,document,rows,push} from './console_dom_fixture.mjs';

for(const [view,selector] of [
 ['status','#board tr[data-task]'],
 ['goals','#goal-board tr[data-task]'],
 ['graph','#board-graph .graph-node[data-task]']
]) {
 rows[0].status='ready';rows[0].execution={active:true};
 rows[1].status='blocked';rows[1].execution={active:false};
 boot('http://fixture.invalid/tasks?view='+view);await flush();
 const elements=()=>document.querySelectorAll(selector);
 const task=()=>elements().find(node=>node.dataset.task==='A/g/t');
 const states=()=>elements().map(node=>[node.dataset.task,node.getAttribute('data-status')]).sort();
 assert.deepEqual(states(),[['A/g/t','running'],['B/g/t','blocked']],view);
 const running=task();
 if(view!=='graph') {
  running.click();await flush();
  assert.equal(task().classList.contains('selected'),true,view);
  assert.equal(task().getAttribute('data-status'),'running',view);
 }
 for(const [status,displayed] of [['paused','paused'],['ready','pending']]) {
  rows[0].status=status;rows[0].execution={active:false};await push();
  assert.deepEqual(states(),[['A/g/t',displayed],['B/g/t','blocked']],view+' '+status);
  if(view==='status')assert.equal(task(),running,'status updates reuse the same row');
 }
 console.log('PASS '+view+' Task data-status follows active → paused → pending, keeps blocked distinct and coexists with table selection');
}
