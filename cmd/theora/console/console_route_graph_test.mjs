import assert from 'node:assert/strict';
import {move,document,rows,push,run,flush,$} from './console_dom_fixture.mjs';

async function checkGraphState() {
 await move('/tasks?view=graph');
 const scrolls=()=>document.querySelectorAll('[data-graph-scroll]');
 assert.deepEqual(scrolls().map(n=>n.dataset.graphScroll),['A/g','B/g']);
 scrolls()[0].scrollLeft=41;scrolls()[1].scrollLeft=87;
 const node=document.querySelector('[data-task="B/g/t"]');node.focus();
 const old=document.querySelector('#board-graph').firstChild;await push();assert.equal(document.querySelector('#board-graph').firstChild,old,'unchanged HTML retains DOM');
 rows[1].title='Changed foreign Task';await push();
 assert.deepEqual(scrolls().map(n=>n.scrollLeft),[41,87]);assert.equal(document.activeElement.dataset.task,'B/g/t');assert.equal(document.activeElement.closest('[data-graph-goal]').dataset.graphGoal,'B/g');assert.equal(document.activeElement.focusOptions.preventScroll,true);
 const markers=document.querySelectorAll('marker').map(n=>n.id);assert.equal(markers.length,8);assert.equal(new Set(markers).size,8);
 rows[1].title='Beta Task';
 console.log('PASS graph: project-unique markers, groups and focus keys; independent scroll and exact foreign focus retained after change; unchanged DOM retained');
}
await checkGraphState();
{
 const saved=structuredClone(rows);
 rows[0].spec='graph body needle';rows[0].before=['outside/dep'];rows[0].links=['outside/dep'];
 rows.push({...rows[0],goal:'outside',goal_seq:2,id:'dep',seq:2,title:'Required predecessor',status:'done',spec:'unrelated body',before:[],links:[]});
 await move('/tasks?view=graph');
 run('for(const view of sourceViews.values())for(const name of ["tasks","goal_tasks","graph_tasks"])for(const t of view[name]||[])t.spec=t.id==="dep"?"graph body needle":"";');
 $('search').value='graph body needle';$('search').oninput();await flush();
 const nodes=document.querySelectorAll('#board-graph .graph-node[data-task]');
 assert.deepEqual(new Set(nodes.map(n=>n.dataset.task)),new Set(['A/g/t','A/outside/dep']));
 assert.deepEqual(nodes.filter(n=>n.classList.contains('match')).map(n=>n.dataset.task),['A/g/t'],'a nonmatching predecessor was highlighted from its stale local body');
 assert.ok(document.querySelector('[data-edge-source="A/outside/dep"][data-edge-target="A/g/t"]'),'search lost the predecessor connection');
 $('search').value='';$('search').oninput();await flush();rows.splice(0,rows.length,...saved);await move('/tasks?view=graph');
 console.log('PASS server-only spec search retains the nonmatching external predecessor and its edge without marking it as a search match');
}
