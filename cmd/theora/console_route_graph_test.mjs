import assert from 'node:assert/strict';
import {move,document,rows,push} from './console_dom_fixture.mjs';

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
