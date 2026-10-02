import assert from 'node:assert/strict';
import { openProjectChanges, readProjectChanges } from './project-changes.js';
const frame = (type, data = type === 'changed' ? {Scopes:['studio']} : {}) => `event: ${type}\ndata: ${JSON.stringify(data)}\n\n`;
const stream = data => new ReadableStream({ start(c) { for (const byte of new TextEncoder().encode(data)) c.enqueue(new Uint8Array([byte])); c.close(); } });
const seen = [];
await readProjectChanges(stream(': heartbeat\n\n'+frame('ready')+frame('changed')+frame('server_closing')), type => seen.push(type));
assert.deepEqual(seen, ['ready','changed','server_closing']);
for (const data of [frame('changed'),frame('ready')+frame('ready'),frame('batch'),frame('ready')+frame('changed',{}),frame('ready')+frame('changed',{Scopes:['private']}),frame('ready')+frame('changed',{Scopes:['flow','flow']}),frame('ready')+frame('changed',{Scopes:['studio'],Run:'private'}),'event: ready\ndata: {"secret":true}\n\n',':'+ 'a'.repeat(4096)]) {
  await assert.rejects(readProjectChanges(stream(data), () => {}));
}
let request;
const state = await openProjectChanges('secret', 'p', { signal: new AbortController().signal, onEvent() {}, transport: async (route, options) => { request = {route,...options}; return {status:403}; } });
assert.equal(state,'auth_required'); assert.equal(request.route,'/api/project/changes/stream');
assert.deepEqual(JSON.parse(request.body),{Project:'p'});assert.equal(request.headers.Authorization,'Bearer secret');
assert.equal(request.credentials,'omit');assert.equal(request.redirect,'error');
console.log('Project stream: strict event ordering/payload, bounded frames, fragmented input and authenticated POST passed');
