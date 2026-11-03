import assert from 'node:assert/strict';
import {boot,flush,document,rows,goals,push} from './console_dom_fixture.mjs';

rows[0].status='done';rows[0].execution={active:false};
rows.push({...rows[0],id:'waiting',seq:2,status:'pending',before:['other/end'],links:['other/end']});
rows.push({...rows[0],goal:'other',goal_seq:2,id:'end',links:[]});
goals.push({...goals[0],id:'other',seq:2,status:'done'});
boot('http://fixture.invalid/tasks?view=graph');await flush();
const cards=()=>document.querySelectorAll('#board-graph .graph-node[data-task]');
const task=()=>cards().find(node=>node.dataset.task==='A/g/t');
assert.deepEqual(cards().map(node=>[node.dataset.task,node.dataset.status]).sort(),[
 ['A/g/t','done'],['A/g/waiting','pending'],['A/other/end','done'],['B/g/t','blocked']
]);
for(const node of cards()) {
 const stamps=node.querySelectorAll('.graph-stamp');
 assert.equal(stamps.length,node.dataset.status==='done'?1:0,node.dataset.task);
 if(node.dataset.status!=='done')continue;
 assert.equal(stamps[0].textContent,'DONE');
 assert.equal(stamps[0].getAttribute('aria-hidden'),'true');
 assert.equal(node.querySelector('.graph-node-status').textContent,'완료');
}
assert.equal(cards().find(node=>node.dataset.task==='A/other/end').classList.contains('outside'),true);
rows[0].execution={active:true};await push();
assert.equal(task().dataset.status,'running');
assert.equal(task().querySelectorAll('.graph-stamp').length,0);
rows[0].execution={active:false};await push();
assert.equal(task().dataset.status,'done');
assert.equal(task().querySelectorAll('.graph-stamp').length,1);
assert.equal(task().querySelector('.graph-stamp').textContent,'DONE');
assert.equal(task().querySelector('.graph-stamp').getAttribute('aria-hidden'),'true');
assert.equal(task().querySelector('.graph-node-status').textContent,'완료');
for(const [view,selector] of [['status','#board tr[data-task]'],['goals','#goal-board tr[data-task]']]) {
 boot('http://fixture.invalid/tasks?view='+view);await flush();
 assert.ok(document.querySelectorAll(selector).length,view);
 if(view==='goals')assert.ok(document.querySelectorAll(selector).some(node=>node.dataset.status==='done'));
 assert.equal(document.querySelectorAll('.graph-stamp').length,0,view);
}
console.log('PASS DONE stamp is unique and hidden from assistive reading only on done graph cards, follows displayed status pushes and stays out of tables');
