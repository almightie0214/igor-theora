import assert from 'node:assert/strict';
import {move,$,requests,rows,goals,projects,push,timers} from './console_dom_fixture.mjs';

async function checkPolling() {
 await move('/tasks?project=B&view=goals');assert.equal(timers.size,0);
 const before=requests.length;rows[1].title='External push update';await push();assert.match($('content').textContent,/External push update/);assert.equal(requests.length,before);
 for(const path of ['/projects','/done?project=B&view=tasks','/design','/tasks?project=A']){await move(path);assert.equal(timers.size,0,'no polling on '+path);}
 rows[1].title='Beta Task';console.log('PASS external push and no minute/disconnected polling');
}
await checkPolling();
