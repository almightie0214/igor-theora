import assert from 'node:assert/strict';
import {move,$,projects,designDraws,location,back} from './console_dom_fixture.mjs';

// Only design → design keeps #content children before the module draws.
await move('/tasks');await move('/design/7');assert.deepEqual(designDraws.at(-1),[]);
const designChild=$('content').firstChild;
for(const path of ['/design/8','/design']) {
 await move(path);assert.equal(designDraws.at(-1).length,1);assert.equal(designDraws.at(-1)[0],designChild);assert.equal($('content').firstChild,designChild);
}
await back(-1);assert.equal(location.pathname,'/design/8');assert.equal(designDraws.at(-1)[0],designChild);
await back(1);assert.equal(location.pathname,'/design');assert.equal(designDraws.at(-1)[0],designChild);
await move('/projects');assert.equal(designChild.isConnected,false);
const projectsChild=$('content').firstChild;
await move('/design');assert.deepEqual(designDraws.at(-1),[]);assert.equal(projectsChild.isConnected,false);
const returningChild=$('content').firstChild;
await move('/tasks?view=status');assert.equal(returningChild.isConnected,false);assert.ok($('board'));
console.log('PASS design 7 → 8 → new and popstate back/forward pass identical content children to draw; tasks → design and design ↔ projects/design → tasks clear content');
