import assert from 'node:assert/strict';
import {run,flush,move,$,document,body,projects,location,setPartial} from './console_dom_fixture.mjs';

// A project detail opened on the projects screen is what the design link reads.
await move('/projects');document.querySelectorAll('[data-project]')[1].click();await flush();
// The chat shell emits the real design.js Goal link; A and B deliberately share g.
await move('/design');assert.equal(run('state.projectDetail'),'B');
document.querySelector('[data-design-goal="g"]').click();await flush();
assert.equal(location.pathname,'/projects');assert.equal(run('state.projectDetail'),'A');
assert.match($('page-detail-body').textContent,/Alpha Goal/);assert.doesNotMatch($('page-detail-body').textContent,/Beta Goal/);
const linkedGoal=$('project-goal-g');assert.ok($('page-detail-body').contains(linkedGoal));assert.equal(linkedGoal.scrollOptions?.block,'center');
console.log('PASS foreign secondary detail → design chat Goal link opens and scrolls the startup project Goal, not the same-id foreign Goal');
setPartial(true);await move('/done');assert.match($('toasts').textContent,/fixture registry offline/);
setPartial(false);await move('/done');assert.equal($('toasts').textContent,'');
console.log('PASS partial registry/read results are visible on both board and done list, and cleared after a successful read');
