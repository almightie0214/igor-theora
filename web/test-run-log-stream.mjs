import assert from 'node:assert/strict';
import { openRunLogStream, readRunLogStream, validateRunLogBatch } from './run-log-stream.js';
import { createAPI } from './tasks-model.js';

const cursor = position => `${position}.${'a'.repeat(43)}`;
const encode = value => new TextEncoder().encode(value);
const chunks = values => new ReadableStream({
  start(controller) { values.forEach(value => controller.enqueue(value)); controller.close(); },
});

const euro = encode('event: batch\rdata: {"Cursor":"1.' + 'a'.repeat(43) + '","Batch":{"Sequence":"1","RecordedAt":"2026-09-27T08:05:52.236Z","Run":"run","Dispatch":"dispatch","Target":"item","TargetID":"item","Constituents":["part"],"Observations":[{"constituent":"part","invocation":"invocation","sequence":1,"target":"item","target_id":"item","kind":"text_append","text":"€"}]}}\r\r');
const ready = encode(`: heartbeat\r\n\r\nevent: ready\ndata: {"Cursor":"${cursor(1)}","Through":"1"}\n\n`);
const bytes = new Uint8Array(3 + euro.length + ready.length);
bytes.set([0xef, 0xbb, 0xbf]); bytes.set(euro, 3); bytes.set(ready, 3 + euro.length);
const seen = [];
const result = await readRunLogStream(chunks([bytes.slice(0, 9), bytes.slice(9, 71), bytes.slice(71)]), event => seen.push(event));
assert.deepEqual(seen.map(event => event.type), ['batch', 'ready']);
assert.equal(seen[0].data.Batch.Observations[0].text, '€');
assert.equal(result.state, 'reconnecting');
assert.equal(result.cursor, cursor(1));

const initialDecimal = await readRunLogStream(chunks([ready]), () => {}, { initialCursor: '0' });
assert.equal(initialDecimal.cursor, cursor(1), 'first stream accepts the decimal snapshot position before receiving a sealed cursor');

const submissionBatch = {
  Sequence: '2', RecordedAt: '', Run: 'run', Dispatch: 'submission', Target: 'item', TargetID: 'submission', Constituents: ['submission'],
  Observations: [{ constituent: 'submission', invocation: 'invocation', sequence: 1, target: 'item', target_id: 'submission', kind: 'submission', status: 'completed' }],
};
assert.doesNotThrow(() => validateRunLogBatch(submissionBatch));
for (const extra of [{ text: 'private submission' }, { text: '' }, { text_source: 'assistant_commentary' }, { name: 'private tool' }, { arguments: {} }, { status: undefined }]) {
  const invalid = structuredClone(submissionBatch); Object.assign(invalid.Observations[0], extra);
  assert.throws(() => validateRunLogBatch(invalid), /invalid_run_log_batch/, 'submission accepts only its public status shape');
}
const submissionEvents = [];
await readRunLogStream(chunks([encode(`event: batch\ndata: ${JSON.stringify({Cursor:cursor(2),Batch:submissionBatch})}\n\nevent: ready\ndata: ${JSON.stringify({Cursor:cursor(2),Through:'2'})}\n\n`)]), event => submissionEvents.push(event), {initialCursor:cursor(1)});
assert.deepEqual(submissionEvents.map(event=>event.type), ['batch','ready']);
const reconnectSubmission = await readRunLogStream(chunks([encode(`event: ready\ndata: ${JSON.stringify({Cursor:cursor(2),Through:'2'})}\n\n`)]), () => {}, {initialCursor:cursor(2)});
assert.equal(reconnectSubmission.cursor,cursor(2));
assert.doesNotThrow(() => validateRunLogBatch({
  Sequence: '3', RecordedAt: '', Run: 'run', Dispatch: 'tool', Target: 'call', TargetID: 'call', Constituents: ['call'],
  Observations: [{ constituent: 'call', invocation: 'invocation', sequence: 1, target: 'call', target_id: 'call', kind: 'call', name: 'workspace.read', category: 'investigation', action: 'read', subject: 'web/run-overview.js', summary: '파일 읽기' }],
}), 'safe public Tool semantics are accepted on calls');
assert.doesNotThrow(() => validateRunLogBatch({
  Sequence: '3', RecordedAt: '', Run: 'run', Dispatch: 'tool', Target: 'call', TargetID: 'legacy', Constituents: ['legacy'],
  Observations: [{ constituent: 'legacy', invocation: 'invocation', sequence: 1, target: 'call', target_id: 'legacy', kind: 'call', name: 'workspace.read' }],
}), 'legacy calls without public semantics remain readable');
assert.throws(() => validateRunLogBatch({
  Sequence: '4', RecordedAt: '', Run: 'run', Dispatch: 'tool', Target: 'call', TargetID: 'call', Constituents: ['receipt'],
  Observations: [{ constituent: 'receipt', invocation: 'invocation', sequence: 2, target: 'call', target_id: 'call', kind: 'call_receipt', name: 'workspace.read', status: 'completed', category: 'investigation', action: 'read', summary: '파일 읽기' }],
}), /invalid_run_log_batch/, 'receipt observations cannot add call-only semantics');
assert.throws(() => validateRunLogBatch({
  Sequence: '4', RecordedAt: '', Run: 'run', Dispatch: 'tool', Target: 'call', TargetID: 'call', Constituents: ['call'],
  Observations: [{ constituent: 'call', invocation: 'invocation', sequence: 1, target: 'call', target_id: 'call', kind: 'call', name: 'workspace.read', category: 'investigation' }],
}), /invalid_run_log_batch/, 'partial semantic shapes are rejected');
for (const subject of ['bad\nsubject', 'x'.repeat(257)]) assert.throws(() => validateRunLogBatch({
  Sequence: '4', RecordedAt: '', Run: 'run', Dispatch: 'tool', Target: 'call', TargetID: 'call', Constituents: ['call'],
  Observations: [{ constituent: 'call', invocation: 'invocation', sequence: 1, target: 'call', target_id: 'call', kind: 'call', name: 'workspace.read', category: 'investigation', action: 'read', subject, summary: '파일 읽기' }],
}), /invalid_run_log_batch/, 'public semantic strings stay bounded and single-line');

const exact = '9007199254740993';
const large = [];
await readRunLogStream(chunks([encode(`event: batch\ndata: {"Cursor":"${cursor(exact)}","Batch":{"Sequence":"${exact}","RecordedAt":"","Run":"run","Dispatch":"dispatch","Target":"item","TargetID":"item","Constituents":["part"],"Observations":[{"constituent":"part","invocation":"invocation","sequence":1,"target":"item","target_id":"item","kind":"item_complete"}]}}\n\nevent: ready\ndata: {"Cursor":"${cursor(exact)}","Through":"${exact}"}\n\n`)]), event => large.push(event));
assert.equal(large[0].data.Batch.Sequence, exact);

const incomplete = [];
await readRunLogStream(chunks([encode(`event: ready\ndata: {"Cursor":"${cursor(2)}","Through":"2"}`)]), event => incomplete.push(event));
assert.deepEqual(incomplete, []);

await assert.rejects(
  readRunLogStream(chunks([encode(`event: ready\ndata: {"Cursor":"${cursor(2)}","Through":"2"}\n\n`)]), () => {}, { maxEventBytes: 24 }),
  /event_too_large/,
);
await assert.rejects(
  readRunLogStream(chunks([encode(`event: ready\ndata: {"Cursor":"${cursor(2)}","Through":"2","Extra":true}\n\n`)]), () => {}),
  /invalid_stream_event/,
);
await assert.rejects(
  readRunLogStream(chunks([encode(`event: ready\ndata: {"Cursor":"${cursor(2)}","Cursor":"${cursor(3)}","Through":"3"}\n\n`)]), () => {}),
  /invalid_stream_event/,
);
await assert.rejects(
  readRunLogStream(chunks([encode(`event: ready\ndata: {"Cursor":"${cursor(2)}","Through":"2"}\n\nevent: ready\ndata: {"Cursor":"${cursor(1)}","Through":"1"}\n\n`)]), () => {}),
  /invalid_stream_event/,
);
for (const sequence of ['1', '"01"', '"9223372036854775808"']) {
  await assert.rejects(
    readRunLogStream(chunks([encode(`event: batch\ndata: {"Cursor":"${cursor(1)}","Batch":{"Sequence":${sequence},"RecordedAt":"","Run":"run","Dispatch":"dispatch","Target":"item","TargetID":"item","Constituents":["part"],"Observations":[{"constituent":"part","invocation":"invocation","sequence":1,"target":"item","target_id":"item","kind":"item_complete"}]}}\n\n`)]), () => {}),
    /invalid_stream_event/,
  );
}

for (const status of [401, 403]) {
  const state = await openRunLogStream('bearer', { Project: 'project' }, { transport: async () => new Response('', { status }) });
  assert.equal(state.state, 'auth_required');
}

let authenticated;
const api = createAPI('session-token', async (_route, options) => {
  authenticated = options.headers.Authorization;
  return new Response(`event: ready\ndata: {"Cursor":"${cursor(0)}","Through":"0"}\n\nevent: server_closing\ndata: {}\n\n`, { status: 200, headers: { 'Content-Type': 'text/event-stream' } });
});
assert.equal((await api.openRunLogStream({ Project: 'project' })).state, 'closed');
assert.equal(authenticated, 'Bearer session-token');

await assert.rejects(
  readRunLogStream(chunks([encode(`event: batch\ndata: {"Cursor":"${cursor(1)}","Batch":{"Sequence":"1","RecordedAt":"","Run":"run","Dispatch":"dispatch","Target":"call","TargetID":"call","Constituents":["part"],"Observations":[{"constituent":"part","invocation":"invocation","sequence":1,"target":"call","target_id":"call","kind":"call","name":"process.run","text":"private output","arguments":{"secret":true}}]}}\n\n`)]), () => {}),
  /invalid_stream_event/,
  'unlisted Tool/private fields are rejected before reaching the DOM',
);
await assert.rejects(
  readRunLogStream(chunks([encode(`event: batch\ndata: {"Cursor":"${cursor(1)}","Batch":{"Sequence":"1","RecordedAt":"","Run":"run","Dispatch":"dispatch","Target":"call","TargetID":"call","Constituents":["part"],"Observations":[{"constituent":"part","invocation":"invocation","sequence":1,"target":"call","target_id":"call","kind":"call","name":"process.run","text":"PRIVATE_TOOL_OUTPUT"}]}}\n\n`)]), () => {}),
  /invalid_stream_event/,
  'Tool observations cannot smuggle output through a generic text field',
);

console.log('run log stream parser ok');

const commentary = structuredClone(seen[0].data.Batch);
commentary.Observations[0].text_source = 'assistant_commentary';
assert.doesNotThrow(() => validateRunLogBatch(commentary));
commentary.Observations[0].text_source = 'private_reasoning';
assert.throws(() => validateRunLogBatch(commentary), /invalid_run_log_batch/);
const inputEvent = encode(`event: input\ndata: ${JSON.stringify({Cursor:cursor(2),Input:{Project:'p',Goal:'g',Task:'t',Command:'input',Body:'여러 줄\n입력',State:'waiting',TimelineSequence:'2'}})}\n\n`);
const inputEvents=[];
assert.equal((await readRunLogStream(chunks([inputEvent]), event=>inputEvents.push(event), {initialCursor:cursor(1)})).cursor, cursor(2));
assert.equal(inputEvents[0].type,'input');
console.log('PASS: public commentary source allowlist and Task-input cursor event');
