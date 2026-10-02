const EVENTS = new Set(['batch', 'input', 'ready', 'scope_reset', 'catch_up_required', 'server_closing']);
const DEFAULT_MAX_EVENT_BYTES = 2 << 20;

export async function openRunLogStream(bearer, payload, options = {}) {
  const transport = options.transport || fetch;
  let response;
  try {
    response = await transport('/api/run/logs/stream', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', ...(bearer ? { Authorization: `Bearer ${bearer}` } : {}) },
      body: JSON.stringify(payload),
      cache: 'no-store', credentials: 'omit', redirect: 'error', signal: options.signal,
    });
  } catch (error) {
    if (options.signal?.aborted) return { state: 'closed', cursor: options.initialCursor || '' };
    return { state: 'reconnecting', cursor: options.initialCursor || '' };
  }
  if (response.status === 401 || response.status === 403) return { state: 'auth_required', cursor: options.initialCursor || '' };
  if (!response.ok) return { state: 'reconnecting', cursor: options.initialCursor || '', status: response.status };
  if (response.headers.get('Content-Type') !== 'text/event-stream' || !response.body) throw Error('invalid_stream_response');
  return readRunLogStream(response.body, options.onEvent, options);
}

export async function readRunLogStream(stream, onEvent = () => {}, options = {}) {
  const maxEventBytes = options.maxEventBytes || DEFAULT_MAX_EVENT_BYTES;
  if (!Number.isSafeInteger(maxEventBytes) || maxEventBytes < 1) throw Error('invalid_stream_limit');
  const reader = stream.getReader();
  let buffer = new Uint8Array(), lines = [], eventBytes = 0, firstLine = true;
  let cursor = options.initialCursor || '';
  let position = cursor ? validRunLogPosition(cursor) ? BigInt(cursor) : cursorPosition(cursor) : -1n;
  let state = 'connecting';
  try {
    for (;;) {
      const { value, done } = await reader.read();
      if (done) break;
      if (!(value instanceof Uint8Array)) throw Error('invalid_stream_chunk');
      buffer = concatBytes(buffer, value);
      for (;;) {
        const ending = lineEnding(buffer);
        if (!ending) break;
        let line = buffer.slice(0, ending.index);
        buffer = buffer.slice(ending.index + ending.length);
        eventBytes += line.byteLength + ending.length;
        if (eventBytes > maxEventBytes) throw Error('event_too_large');
        if (firstLine) {
          firstLine = false;
          if (line.length >= 3 && line[0] === 0xef && line[1] === 0xbb && line[2] === 0xbf) line = line.slice(3);
        }
        if (line.byteLength) {
          lines.push(decodeUTF8(line));
          continue;
        }
        if (!lines.length) { eventBytes = 0; continue; }
        if (lines.every(line => line.startsWith(':'))) { lines = []; eventBytes = 0; continue; }
        const event = parseEvent(lines);
        lines = []; eventBytes = 0;
        const next = validateEvent(event, position);
        onEvent(next.event);
        if (next.position !== null) { position = next.position; cursor = next.event.data.Cursor; }
        state = next.state || state;
        if (state === 'scope_reset' || state === 'catch_up_required' || state === 'closed') {
          await reader.cancel();
          return { state, cursor };
        }
      }
      if (eventBytes + buffer.byteLength > maxEventBytes) throw Error('event_too_large');
    }
  } finally {
    reader.releaseLock();
  }
  return { state: state === 'connecting' ? 'reconnecting' : state === 'live' ? 'reconnecting' : state, cursor };
}

function concatBytes(left, right) {
  if (!left.length) return right;
  const joined = new Uint8Array(left.length + right.length);
  joined.set(left); joined.set(right, left.length);
  return joined;
}

function lineEnding(bytes) {
  for (let index = 0; index < bytes.length; index++) {
    if (bytes[index] === 0x0a) return { index, length: 1 };
    if (bytes[index] === 0x0d) {
      if (index + 1 === bytes.length) return null;
      return { index, length: bytes[index + 1] === 0x0a ? 2 : 1 };
    }
  }
  return null;
}

function decodeUTF8(bytes) {
  try { return new TextDecoder('utf-8', { fatal: true }).decode(bytes); }
  catch { throw Error('invalid_stream_utf8'); }
}

function parseEvent(lines) {
  let type = '', data = '';
  for (const line of lines) {
    if (line.startsWith(':')) continue;
    const split = line.indexOf(':'), field = split < 0 ? line : line.slice(0, split);
    let value = split < 0 ? '' : line.slice(split + 1);
    if (value.startsWith(' ')) value = value.slice(1);
    if (field === 'event' && !type) type = value;
    else if (field === 'data' && !data) data = value;
    else throw Error('invalid_stream_event');
  }
  if (!EVENTS.has(type) || !data) throw Error('invalid_stream_event');
  try {
    const parsed = JSON.parse(data);
    if (duplicateJSONKey(data)) throw Error();
    return { type, data: parsed };
  }
  catch { throw Error('invalid_stream_event'); }
}

function duplicateJSONKey(source) {
  let offset = 0, duplicate = false;
  const whitespace = () => { while (/\s/.test(source[offset] || '')) offset++; };
  const string = () => {
    const start = offset++;
    while (offset < source.length) {
      if (source[offset] === '\\') { offset += 2; continue; }
      if (source[offset++] === '"') return JSON.parse(source.slice(start, offset));
    }
    throw Error();
  };
  const value = () => {
    whitespace();
    if (source[offset] === '{') object();
    else if (source[offset] === '[') array();
    else if (source[offset] === '"') string();
    else { while (offset < source.length && !/[\s,}\]]/.test(source[offset])) offset++; }
    whitespace();
  };
  const object = () => {
    offset++; whitespace();
    const keys = new Set();
    if (source[offset] === '}') { offset++; return; }
    for (;;) {
      if (source[offset] !== '"') throw Error();
      const key = string();
      if (keys.has(key)) duplicate = true;
      keys.add(key); whitespace();
      if (source[offset++] !== ':') throw Error();
      value();
      if (source[offset] === '}') { offset++; return; }
      if (source[offset++] !== ',') throw Error();
      whitespace();
    }
  };
  const array = () => {
    offset++; whitespace();
    if (source[offset] === ']') { offset++; return; }
    for (;;) {
      value();
      if (source[offset] === ']') { offset++; return; }
      if (source[offset++] !== ',') throw Error();
      whitespace();
    }
  };
  value(); whitespace();
  if (offset !== source.length) throw Error();
  return duplicate;
}

function validateEvent(event, current) {
  const data = event.data;
  if (!plainObject(data)) throw Error('invalid_stream_event');
  switch (event.type) {
  case 'batch': {
    exactKeys(data, ['Batch', 'Cursor']);
    const next = cursorPosition(data.Cursor);
    if (next <= current || !validBatch(data.Batch) || BigInt(data.Batch.Sequence) !== next) throw Error('invalid_stream_event');
    return { event, position: next, state: null };
  }
  case 'input': {
    exactKeys(data, ['Cursor', 'Input']);
    const next = cursorPosition(data.Cursor);
    if (next <= current || !plainObject(data.Input) || !validRunLogPosition(data.Input.TimelineSequence) || BigInt(data.Input.TimelineSequence) !== next) throw Error('invalid_stream_event');
    return { event, position: next, state: null };
  }
  case 'ready': {
    exactKeys(data, ['Cursor', 'Through']);
    const next = cursorPosition(data.Cursor);
    if (!validRunLogPosition(data.Through) || BigInt(data.Through) !== next || next < current) throw Error('invalid_stream_event');
    return { event, position: next, state: 'live' };
  }
  case 'catch_up_required':
    exactKeys(data, ['Cursor']);
    if (cursorPosition(data.Cursor) !== current) throw Error('invalid_stream_event');
    return { event, position: null, state: 'catch_up_required' };
  case 'scope_reset':
    exactKeys(data, []);
    return { event, position: null, state: 'scope_reset' };
  case 'server_closing':
    exactKeys(data, []);
    return { event, position: null, state: 'closed' };
  default:
    throw Error('invalid_stream_event');
  }
}

function validBatch(batch) {
  if (!plainObject(batch)) return false;
  exactKeys(batch, ['Constituents', 'Dispatch', 'Observations', 'RecordedAt', 'Run', 'Sequence', 'Target', 'TargetID']);
  if (!validRunLogPosition(batch.Sequence) || typeof batch.RecordedAt !== 'string' || !text(batch.Run) || !text(batch.Dispatch) || !['dispatch', 'item', 'call', 'record'].includes(batch.Target) || !text(batch.TargetID)) return false;
  if (!Array.isArray(batch.Constituents) || !batch.Constituents.every(text) || !Array.isArray(batch.Observations) || batch.Constituents.length !== batch.Observations.length || !batch.Observations.length) return false;
  return batch.Observations.every((observation, index) => validObservation(observation, batch, batch.Constituents[index]));
}

export function validateRunLogBatch(batch) {
  if (!validBatch(batch)) throw Error('invalid_run_log_batch');
  return batch;
}

function validObservation(value, batch, constituent) {
  if (!plainObject(value)) return false;
  const required = ['constituent', 'invocation', 'kind', 'sequence', 'target', 'target_id'];
  const semantic = ['category', 'action', 'subject', 'summary'];
  const optional = ['name', 'status', 'text', 'text_source', ...semantic];
  const keys = Object.keys(value);
  if (keys.some(key => !required.includes(key) && !optional.includes(key)) || required.some(key => !keys.includes(key))) return false;
  if (value.constituent !== constituent || !text(value.invocation) || !Number.isSafeInteger(value.sequence) || value.sequence < 0 || value.target !== batch.Target || value.target_id !== batch.TargetID || !text(value.kind) || !optional.every(key => value[key] === undefined || text(value[key]))) return false;
  if (value.text_source !== undefined && (value.text_source !== 'assistant_commentary' || value.kind !== 'text_append')) return false;
  const semanticCount = semantic.filter(key => value[key] !== undefined).length;
  if (semantic.some(key => value[key] !== undefined && !validPublicText(value[key]))) return false;
  if (semanticCount && (batch.Target !== 'call' || value.kind !== 'call' || !text(value.category) || !text(value.action) || !text(value.summary))) return false;
  const actions = { investigation: ['read', 'search'], modification: ['modify'], check: ['check'], other: ['request', 'update', 'run'] };
  if (semanticCount && !actions[value.category]?.includes(value.action)) return false;
  const fields = [value.text !== undefined, value.name !== undefined, value.status !== undefined].join('');
  const shapes = {
    item: { text_append: 'truefalsefalse', item_complete: 'falsefalsefalse', submission: 'falsefalsetrue' },
    call: { call: 'falsetruefalse', call_receipt: 'falsetruetrue' },
    dispatch: { terminal: 'falsefalsetrue', dispatch_update: 'falsefalsetrue' },
    record: { call_confirmation: 'falsefalsetrue', recovery_decision: 'falsefalsetrue', submission_processing: 'falsefalsetrue', call_processing: 'falsefalsetrue' },
  };
  return shapes[batch.Target]?.[value.kind] === fields;
}

function cursorPosition(cursor) {
  if (typeof cursor !== 'string' || !/^(0|[1-9]\d*)\.[A-Za-z0-9_-]{43}$/.test(cursor)) throw Error('invalid_stream_event');
  const position = cursor.slice(0, cursor.indexOf('.'));
  if (!validRunLogPosition(position)) throw Error('invalid_stream_event');
  return BigInt(position);
}

export const validRunLogPosition = value => typeof value === 'string' && /^(0|[1-9]\d*)$/.test(value) && BigInt(value) <= 9223372036854775807n;
const text = value => typeof value === 'string' && value.length > 0;
export const validPublicText = value => text(value) && value.length <= 256 && value.trim() === value && !/[\0\r\n]/.test(value);
const plainObject = value => value !== null && typeof value === 'object' && !Array.isArray(value) && Object.getPrototypeOf(value) === Object.prototype;
function exactKeys(value, expected) {
  const actual = Object.keys(value).sort();
  const wanted = [...expected].sort();
  if (actual.length !== wanted.length || actual.some((key, index) => key !== wanted[index])) throw Error('invalid_stream_event');
}
