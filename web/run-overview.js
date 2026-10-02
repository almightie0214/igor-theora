import { validateRunLogBatch, validPublicText, validRunLogPosition } from './run-log-stream.js';

const targetKey = batch => JSON.stringify([batch.Run, batch.Dispatch, batch.Target, batch.TargetID]);
const dispatchKey = batch => JSON.stringify([batch.Run, batch.Dispatch]);
const identityError = () => Object.assign(Error('작업 로그 identity 불일치'), { code: 'run_log_identity_invalid' });
const issueMessages = new Map([
  ['manifest_identity_mismatch', 'Studio Run identity 불일치 · 검증할 수 없는 로그 후보를 격리했습니다.'],
]);

export class RunOverview {
  constructor(owner) {
    this.owner = owner;
    this.targets = new Map();
    this.byDispatch = new Map();
    this.runs = new Map();
    this.generation = 0;
    this.connection = 'idle';
    this.loading = false;
    this.verifiedEmpty = false;
    this.notice = '';
    this.announcement = 0;
    this.announced = new Set();
    this.issues = new Map();
    this.warning = '';
    this.order = 0;
    this.targetOrder = 0;
  }
  get dispatches() { return [...this.byDispatch.values()].sort((a, b) => a.sortSequence === b.sortSequence ? a.order - b.order : a.sortSequence < b.sortSequence ? -1 : 1); }
  get activities() { return this.reduceActivities(); }
  dispose() { this.generation++; this.abort?.abort(); clearTimeout(this.retry); if (typeof cancelAnimationFrame === 'function') cancelAnimationFrame(this.frame); this.frame = 0; this.connection = 'closed'; }
  announce(message, key = `${this.generation}:${message}`) {
    if (!message) return;
    this.notice = message;
    if (key !== null && this.announced.has(key)) return;
    if (key !== null) this.announced.add(key);
    this.announcement++;
  }
  changed(frame = false) {
    if (!frame || typeof requestAnimationFrame !== 'function') { this.owner.changed(); return; }
    if (!this.frame) this.frame = requestAnimationFrame(() => { this.frame = 0; this.owner.changed(); });
  }
  reset() {
    this.targets.clear(); this.byDispatch.clear(); this.runs.clear();
    this.cursor = ''; this.scope = ''; this.order = 0; this.targetOrder = 0; this.verifiedEmpty = false; this.issues.clear(); this.warning = '';
  }
  adopt(snapshot) {
    this.targets = snapshot.targets; this.byDispatch = snapshot.byDispatch; this.runs = snapshot.runs;
    this.cursor = snapshot.cursor; this.scope = snapshot.scope; this.order = snapshot.order; this.targetOrder = snapshot.targetOrder; this.verifiedEmpty = snapshot.verifiedEmpty;
    this.issues = snapshot.issues; this.warning = snapshot.warning;
  }
  async load(fingerprint, replace = false, retryScope = true) {
    const generation = ++this.generation;
    this.abort?.abort(); clearTimeout(this.retry); this.abort = new AbortController();
    const snapshot = new RunOverview(this.owner);
    this.fingerprint = fingerprint; this.loading = true; this.retryable = false; this.error = ''; this.connection = 'loading';
    this.announce('작업 로그를 불러오는 중입니다.'); this.changed();
    let query = { Project: this.owner.project, Goal: this.owner.goal, Task: this.owner.task };
    try {
      for (;;) {
        const result = await this.owner.api('/api/run/logs/query', query);
        if (generation !== this.generation) return;
        if (typeof result.Scope !== 'string' || !result.Scope || !validRunLogPosition(result.CoveredThrough) || !Array.isArray(result.Pages) || !Array.isArray(result.Replay?.Batches) || (snapshot.scope && result.Scope !== snapshot.scope)) throw Error('로그 snapshot scope 불일치');
        snapshot.applyIssues(result.Issues);
        snapshot.applyInputs(result.TaskInputs || [], false);
        snapshot.applyInputs(result.Replay?.TaskInputs || [], false);
        snapshot.scope = result.Scope;
        for (const page of result.Pages || []) snapshot.applyPage(page, false);
        for (const batch of result.Replay?.Batches || []) snapshot.applyBatch(batch, false);
        if (result.Snapshot) {
          query = { Project: this.owner.project, Goal: this.owner.goal, Task: this.owner.task, Scope: snapshot.scope, Snapshot: result.Snapshot };
          continue;
        }
        if (!validRunLogPosition(result.ReadyThrough)) throw Error('로그 snapshot 완료 cursor 누락');
        snapshot.cursor = result.ReadyThrough; break;
      }
      this.adopt(snapshot);
      this.loading = false; this.connection = 'connecting'; this.verifiedEmpty = false;
      this.announce('작업 로그 실시간 연결 중입니다.'); this.changed();
      void this.connect(generation);
    } catch (error) {
      if (generation !== this.generation) return;
      if (error.code === 'run_log_scope_changed' && retryScope) {
        this.loading = false;
        return this.load(fingerprint, true, false);
      }
      this.loading = false; this.retryable = true; this.error = error.code === 'run_log_identity_invalid' ? '작업 로그 identity 불일치' : error.message; this.connection = 'error';
      this.announce('작업 로그를 불러오지 못했습니다. 다시 시도하세요.'); this.changed();
    }
  }
  applyIssues(issues) {
    if (issues === undefined) return;
    if (!Array.isArray(issues)) throw identityError();
    for (const issue of issues) {
      if (!issue || Object.keys(issue).sort().join(',') !== 'Cause,Owner' || issue.Owner !== 'studio' || !issueMessages.has(issue.Cause)) throw identityError();
      this.issues.set(JSON.stringify([issue.Owner, issue.Cause]), issue);
    }
    this.warning = [...new Set([...this.issues.values()].map(issue => issueMessages.get(issue.Cause)))].join('\n');
  }
  applyInputs(inputs, notify = true) {
    for (const input of inputs) {
      if (input.Project !== this.owner.project || input.Goal !== this.owner.goal || input.Task !== this.owner.task || (typeof input.Body !== 'string' || new TextEncoder().encode(input.Body).length > 16384) || !validRunLogPosition(input.TimelineSequence) || !input.Command || !['waiting', 'invocation_received'].includes(input.State)) throw identityError();
      const key = `input:${input.Command}`, old = this.targets.get(key);
      if (old && (old.input.Body !== input.Body || old.input.RequirementsRevision !== input.RequirementsRevision || old.input.TimelineSequence !== input.TimelineSequence)) throw identityError();
      if (old?.input.State === 'invocation_received') continue;
      this.targets.set(key, { key, type: 'input', id: input.Command, worker: '사용자', input,
        firstSequence: BigInt(input.TimelineSequence), order: old?.order || ++this.targetOrder, time: input.RecordedAt || '' });
    }
    if (notify) this.changed();
  }
  applyPage(page, notify = true) {
    const manifest = page?.Manifest;
    const worker = manifest?.Lane?.Agent;
    if (!manifest?.ID || manifest.Goal !== this.owner.goal || manifest.Task !== this.owner.task || !validPublicText(worker) || !Array.isArray(page.Batches)) throw identityError();
    const existing = this.runs.get(manifest.ID);
    if (existing && existing.worker !== worker) throw identityError();
    for (const batch of page.Batches) if (batch?.Run !== manifest.ID) throw identityError(); else validateRunLogBatch(batch);
    this.runs.set(manifest.ID, { manifest, worker });
    for (const batch of page.Batches) this.applyBatch(batch, notify);
  }
  applyBatch(batch, notify = true) {
    validateRunLogBatch(batch);
    const sequence = BigInt(batch.Sequence), key = targetKey(batch);
    let target = this.targets.get(key);
    if (target && sequence < target.latestSequence) return false;
    const dispatch = this.dispatch(batch);
    if (!target) {
      target = { key, Run: batch.Run, Dispatch: batch.Dispatch, type: batch.Target, id: batch.TargetID, worker: dispatch.worker, time: batch.RecordedAt, firstSequence: sequence, latestSequence: -1n, order: ++this.targetOrder, constituents: new Set() };
      this.targets.set(key, target);
      if (batch.Target === 'dispatch') dispatch.target = target;
      else dispatch[`${batch.Target}s`].push(target);
    }
    let changed = false;
    for (const observation of batch.Observations) {
      if (target.constituents.has(observation.constituent)) continue;
      target.constituents.add(observation.constituent);
      changed = this.applyObservation(dispatch, target, observation, sequence) || changed;
    }
    target.latestSequence = sequence > target.latestSequence ? sequence : target.latestSequence;
    if (sequence > 0n && (dispatch.sortSequence === 0n || sequence < dispatch.sortSequence)) dispatch.sortSequence = sequence;
    if (changed && notify) this.changed(true);
    return changed;
  }
  dispatch(batch) {
    const key = dispatchKey(batch);
    let dispatch = this.byDispatch.get(key);
    if (dispatch) return dispatch;
    const source = this.runs.get(batch.Run);
    if (!source) throw identityError();
    dispatch = { key, Run: batch.Run, Dispatch: batch.Dispatch, worker: source.worker,
      order: ++this.order, sortSequence: 0n, items: [], calls: [], records: [] };
    this.byDispatch.set(key, dispatch);
    return dispatch;
  }
  applyObservation(dispatch, target, observation, sequence) {
    switch (target.type) {
    case 'item':
      target.text ||= '';
      if (observation.kind === 'text_append') { if (target.complete) return false; target.text += observation.text || ''; return true; }
      if (observation.kind === 'submission') {
        target.text = observation.text || ''; target.status = observation.status || ''; target.complete = true; target.interrupted = false;
        this.announce('Role 제출을 완료했습니다.', null); return true;
      }
      if (observation.kind === 'item_complete') {
        if (!target.complete) { target.complete = true; target.interrupted = false; this.announce('응답 수신을 완료했습니다.', null); return true; }
        return false;
      }
      target.kind = observation.kind; target.status = observation.status || target.status; return true;
    case 'call':
      if (target.invocation && target.invocation !== observation.invocation) throw identityError();
      target.invocation = observation.invocation;
      target.name = observation.name || target.name || 'tool';
      if (observation.kind === 'call') {
        target.category = observation.category || target.category || 'other'; target.action = observation.action || target.action || 'run';
        target.subject = observation.subject || target.subject || ''; target.summary = observation.summary || target.summary || '';
      }
      target.status = observation.kind === 'call' ? target.status || 'pending' : observation.status || target.status;
      if (observation.kind === 'call_receipt' && ['failed', 'effect_unknown'].includes(observation.status)) target.failureSequence ??= sequence;
      return true;
    case 'record':
      target.kind = observation.kind; target.name = observation.name || ''; target.status = observation.status || '';
      return true;
    case 'dispatch': {
      const status = observation.status || target.status || 'recorded';
      target.kind = observation.kind; target.status = status;
      if (['interrupted', 'failed', 'cancelled', 'effect_unknown'].includes(status)) target.failureSequence ??= sequence;
      if (['interrupted', 'failed', 'cancelled'].includes(status)) {
        let interrupted = false;
        for (const item of dispatch.items) if (!item.complete && item.text && !item.interrupted) { item.interrupted = true; item.markdown = false; interrupted = true; }
        if (interrupted) this.announce('응답 수신이 중단되었습니다. 표시된 내용은 미완성입니다.', null);
      }
      return true;
    }
    default: return false;
    }
  }
  reduceActivities() {
    const entries = [];
    for (const target of this.targets.values()) {
      entries.push({ sequence: target.firstSequence, order: target.order, target });
      if (target.failureSequence !== undefined) entries.push({ sequence: target.failureSequence, order: target.order, failure: true, target });
    }
    entries.sort(compareEvidence);
    const activities = [];
    let open, worker;
    for (const entry of entries) {
      const target = entry.target;
      if (entry.failure) { open = undefined; continue; }
      if (target.worker !== worker) open = undefined;
      worker = target.worker;
      if (target.type === 'dispatch') continue;
      if (target.type === 'call' && target.category === 'investigation') {
        if (!open) { open = activityFrom(target, 'investigation'); activities.push(open); }
        else open.members.push(target);
        continue;
      }
      open = undefined;
      activities.push(activityFrom(target, target.type === 'call' ? target.category : target.type === 'item' ? 'message' : target.type));
    }
    for (const activity of activities) summarizeActivity(activity);
    return activities;
  }
  async connect(generation) {
    if (generation !== this.generation || !this.owner.api.openRunLogStream) return;
    const payload = { Project: this.owner.project, Goal: this.owner.goal, Task: this.owner.task, Scope: this.scope,
      ...(this.cursor.includes('.') ? { Cursor: this.cursor } : { After: this.cursor }) };
    let result;
    try {
      result = await this.owner.api.openRunLogStream(payload, { signal: this.abort.signal, initialCursor: this.cursor, onEvent: event => this.onStreamEvent(generation, event) });
    } catch {
      result = { state: this.abort.signal.aborted ? 'closed' : 'reconnecting', cursor: this.cursor };
    }
    if (generation !== this.generation) return;
    if (result.cursor) this.cursor = result.cursor;
    if (result.state === 'auth_required') {
      this.connection = 'auth_required'; this.announce('인증이 만료되었습니다. 새로 신뢰할 수 있는 LocalAPI 화면을 여세요.'); this.changed(); return;
    }
    if (result.state === 'scope_reset') { this.announce('작업 범위가 바뀌어 로그를 다시 불러옵니다.'); return this.load(this.fingerprint, true); }
    if (result.state === 'closed') { this.connection = 'closed'; this.announce('실시간 로그 연결이 종료되었습니다.'); this.changed(); return; }
    this.connection = 'reconnecting'; this.announce('실시간 로그 연결이 끊겨 다시 연결합니다. 표시된 기록은 유지됩니다.'); this.changed();
    this.retry = setTimeout(() => this.connect(generation), 500);
  }
  onStreamEvent(generation, event) {
    if (generation !== this.generation) return;
    if (event.type === 'batch') { this.cursor = event.data.Cursor; this.applyBatch(event.data.Batch); }
    else if (event.type === 'input') { this.cursor = event.data.Cursor; this.applyInputs([event.data.Input]); }
    else if (event.type === 'ready') {
      this.cursor = event.data.Cursor; this.connection = 'live'; this.verifiedEmpty = this.targets.size === 0;
      this.announce(this.verifiedEmpty ? '확인된 작업 로그가 없습니다.' : '실시간 작업 로그에 연결되었습니다.'); this.changed();
    } else if (event.type === 'scope_reset') this.connection = 'scope_reset';
    else if (event.type === 'catch_up_required') this.connection = 'reconnecting';
    else if (event.type === 'server_closing') this.connection = 'closed';
  }
}

function compareEvidence(left, right) {
  if (left.sequence === 0n || right.sequence === 0n) {
    if (left.sequence === 0n && right.sequence !== 0n) return -1;
    if (right.sequence === 0n && left.sequence !== 0n) return 1;
  }
  return left.sequence === right.sequence ? left.order - right.order : left.sequence < right.sequence ? -1 : 1;
}

function activityFrom(target, kind) {
  return { id: target.key, worker: target.worker, kind, firstSequence: target.firstSequence, order: target.order, time: target.time, members: [target], status: '', subjects: [] };
}

function summarizeActivity(activity) {
  const statuses = activity.members.map(member => member.status || 'pending');
  activity.subjects = [...new Set(activity.members.map(member => member.subject).filter(Boolean))];
  if (statuses.includes('effect_unknown')) activity.status = 'effect_unknown';
  else if (statuses.includes('failed')) activity.status = activity.members.length > 1 ? 'partial_failure' : 'failed';
  else if (statuses.includes('pending')) activity.status = 'pending';
  else if (statuses.every(status => status === 'completed')) activity.status = 'completed';
  else activity.status = statuses.at(-1);
}
