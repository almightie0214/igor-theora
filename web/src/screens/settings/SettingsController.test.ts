import { expect, it } from 'vitest';
import { ApiClient } from '../../data';
import { deferred } from '../../data/test-helpers';
import { SettingsController } from './SettingsController';
import type { SaveSpec } from './types';

const compaction = (value: number): SaveSpec => ({ path: '/settings/limits', revision: true, payload: { compaction_percent: value },
  apply: (data, payload) => ({ ...data, limits: { compaction_percent: Number(payload.compaction_percent) } }) });
function fixture() {
  const state = { revision: 'r0', status: 200, heldPost: null as Promise<Response> | null, heldGet: null as Promise<Response> | null };
  const posts: Record<string, unknown>[] = [];
  let reads = 0;
  const controller = new SettingsController(new ApiClient(async (_path, init) => {
    if (init.method !== 'POST') { reads++; return state.heldGet ?? Response.json({ revision: state.revision, limits: { compaction_percent: 10 } }); }
    const body = JSON.parse(String(init.body)) as Record<string, unknown>; posts.push(body);
    if (state.heldPost) return state.heldPost;
    if (state.status !== 200) return Response.json({ error: 'refusal' }, { status: state.status });
    const before = state.revision; state.revision += 'x';
    return Response.json({ previous_revision: before, revision: state.revision });
  }));
  return { state, posts, controller, reads: () => reads };
}
it('serializes writes, preserves newer drafts through older success, and advances only self-linked baselines', async () => {
  const f = fixture(), c = f.controller;
  await c.refresh();
  c.edit('explicit', { model: 'draft' });
  const post = deferred<Response>(); f.state.heldPost = post.promise;
  c.schedule('compaction', compaction(12));
  const flushing = c.flush();
  expect(f.posts).toHaveLength(1);
  c.schedule('compaction', compaction(14));
  f.state.heldPost = null; f.state.revision = 'r1';
  post.resolve(Response.json({ previous_revision: 'r0', revision: 'r1' }));
  await flushing; await c.flush();
  expect(f.posts.map(body => body.revision)).toEqual(['r0', 'r1']);
  expect(c.getSnapshot().data?.limits?.compaction_percent).toBe(14);
  expect(c.form('explicit')?.base).toBe('r1x');
  f.state.revision = 'external'; await c.refresh();
  expect(c.form('explicit')?.base).toBe('r1x');
  expect(c.getSnapshot().data?.revision).toBe('external');
});
it('notifies every accepted writer before dispatching its successor, but completes only the latest draft', async () => {
  const f = fixture(), c = f.controller, events: string[] = [];
  await c.refresh();
  const held = deferred<Response>(); f.state.heldPost = held.promise;
  c.schedule('compaction', { ...compaction(12), onAccepted: () => events.push('old accepted'), onSuccess: () => events.push('old complete') });
  const flushing = c.flush();
  c.schedule('compaction', { ...compaction(14), confirm: async () => { events.push('next dispatch'); return true; },
    onAccepted: () => events.push('new accepted'), onSuccess: () => events.push('new complete') });
  f.state.heldPost = null;
  held.resolve(Response.json({ previous_revision: 'r0', revision: 'r1' }));
  await flushing; await c.flush();
  expect(events).toEqual(['old accepted', 'next dispatch', 'new accepted', 'new complete']);
  f.state.status = 500;
  c.schedule('compaction', { ...compaction(15), onAccepted: () => events.push('failed accepted') }); await c.flush();
  expect(events).not.toContain('failed accepted');
});
it('ignores old failures after invalid edits, cancels queued input, and consumes a deferred refresh', async () => {
  const f = fixture(), c = f.controller;
  await c.refresh();
  const held = deferred<Response>(); f.state.heldPost = held.promise;
  c.schedule('compaction', compaction(12)); const flushing = c.flush();
  c.schedule('compaction', compaction(0), 'invalid input');
  await c.refresh(); expect(f.reads()).toBe(1);
  held.resolve(Response.json({ error: 'old failure' }, { status: 500 }));
  await flushing;
  expect(c.getSnapshot().saves.get('compaction')?.phase).toBe('invalid');
  c.retry('compaction'); await c.flush();
  expect(f.posts).toHaveLength(1); expect(f.reads()).toBe(2);
  await c.refresh();
  const beforeClear = f.reads(); f.state.revision = 'after-clear';
  c.setPaused(true);
  c.schedule('compaction', compaction(15)); await c.refresh(); c.clear('compaction');
  c.setPaused(false);
  await c.refresh(); await c.flush();
  expect(f.posts).toHaveLength(1); expect(f.reads()).toBe(beforeClear + 1);
  expect(c.getSnapshot().data?.revision).toBe('after-clear');
});
it('retries failed saves with successful writer links without clearing unsent explicit form generations', async () => {
  const f = fixture(), c = f.controller;
  await c.refresh(); c.edit('explicit', { model: 'm1' });
  f.state.status = 500;
  c.schedule('explicit', { path: '/judge/settings', payload: { mode: 'chat' }, revision: true }); await c.flush();
  expect(c.getSnapshot().saves.get('explicit')?.phase).toBe('error');
  f.state.status = 200; c.schedule('compaction', compaction(14)); await c.flush();
  expect(c.form('explicit')?.base).toBe('r0x');
  c.retry('explicit'); await c.flush();
  expect(f.posts.at(-1)?.revision).toBe('r0x');
  expect(c.form('explicit')?.value).toEqual({ model: 'm1' });
});
it('withholds stale GET results that began before an edit and refreshes a mismatched response snapshot', async () => {
  const f = fixture(), c = f.controller;
  await c.refresh();
  const held = deferred<Response>(); f.state.heldGet = held.promise;
  const post = deferred<Response>(); f.state.heldPost = post.promise;
  const reading = c.refresh(); c.schedule('compaction', compaction(14));
  held.resolve(Response.json({ revision: 'old', limits: { compaction_percent: 1 } }));
  await reading; expect(c.getSnapshot().data?.limits?.compaction_percent).toBe(14);
  f.state.heldGet = null;
  post.resolve(Response.json({ previous_revision: 'r0', revision: 'r1', snapshot_revision: 'r2' }));
  f.state.heldPost = null;
  f.state.revision = 'r2'; await c.flush(); await c.refresh();
  expect(c.getSnapshot().data?.revision).toBe('r2');
});
it('keeps unrelated drafts and failed recovery input while stopping stale queued config writes', async () => {
  const f = fixture(), c = f.controller;
  await c.refresh(); c.edit('explicit', { model: 'm1' }); c.edit('key:google', 'secret');
  f.state.status = 409;
  f.state.heldGet = Promise.resolve(Response.json({ error: 'read failure' }, { status: 500 }));
  c.schedule('compaction', compaction(14)); c.schedule('other', compaction(15)); await c.flush();
  expect(f.posts).toHaveLength(1);
  expect(c.getSnapshot().conflict).toBe(0);
  expect(c.getSnapshot().error).toBe('read failure');
  expect(c.getSnapshot().saves.size).toBe(2); expect(c.getSnapshot().forms.size).toBe(2);
  expect(c.getSnapshot().data?.limits?.compaction_percent).toBe(15);
  f.state.heldGet = null; f.state.revision = 'r9';
  await c.reloadConflict('compaction');
  expect(c.getSnapshot().saves.has('compaction')).toBe(false);
  expect(c.getSnapshot().saves.get('other')?.phase).toBe('conflict');
  expect(c.form('explicit')?.value).toEqual({ model: 'm1' });
  expect(c.form('key:google')?.value).toBe('secret');
});
it('does not send or refresh while dragging and keeps cancelled confirmation unsaved', async () => {
  const f = fixture(), c = f.controller;
  await c.refresh(); c.setPaused(true); c.schedule('compaction', compaction(14));
  await c.flush(); await c.refresh(); expect(f.posts).toHaveLength(0); expect(f.reads()).toBe(1);
  c.setPaused(false); await c.flush(); expect(f.posts).toHaveLength(1);
  c.schedule('cap', { ...compaction(20), confirm: async () => false }); await c.flush();
  expect(f.posts).toHaveLength(1); expect(c.dirty()).toBe(true);
});
it('joins concurrent identical settings GETs and does not send hidden refreshes', async () => {
  const f = fixture(), c = f.controller;
  await c.refresh();
  const held = deferred<Response>(); f.state.heldGet = held.promise;
  const first = c.refresh(), second = c.refresh();
  expect(f.reads()).toBe(2);
  held.resolve(Response.json({ revision: 'r1' })); await Promise.all([first, second]);
  expect(f.reads()).toBe(2); expect(c.getSnapshot().data?.revision).toBe('r1');
  c.setVisible(false); await c.refresh(true);
  expect(f.reads()).toBe(2);
  c.setVisible(true); await c.refresh();
  expect(f.reads()).toBe(3);
});
it.each([1, 3])('recover shares its GET with refresh and commits before draining %s signals', async signals => {
  const f = fixture(), c = f.controller;
  await c.refresh(); c.edit('explicit', 'discard'); c.edit('unrelated', 'keep');
  f.state.status = 409;
  c.schedule('explicit', { ...compaction(12), path: '/settings/retro' });
  await c.flush(); f.state.status = 200;
  const first = deferred<Response>(), trailing = deferred<Response>(); f.state.heldGet = first.promise;
  const field = c.reloadConflict('explicit');
  const joined = c.refresh();
  for (let i = 0; i < signals; i++) c.invalidate();
  expect(f.reads()).toBe(2);
  f.state.heldGet = trailing.promise;
  first.resolve(Response.json({ revision: 'r0', limits: { compaction_percent: 10 } }));
  await Promise.all([field, joined]);
  expect(c.form('explicit')).toBeUndefined(); expect(c.form('unrelated')?.value).toBe('keep');
  expect(c.getSnapshot().saves.has('explicit')).toBe(false);
  expect(f.reads()).toBe(3);
  trailing.resolve(Response.json({ revision: 'r9', limits: { compaction_percent: 10 } }));
  await c.refresh();
  expect(c.getSnapshot().data?.revision).toBe('r9'); expect(f.reads()).toBe(3);
});
it('does not erase edits made while a recovery read is in flight', async () => {
  const f = fixture(), c = f.controller;
  await c.refresh(); c.edit('explicit', 'first');
  const held = deferred<Response>(); f.state.heldGet = held.promise;
  const recover = c.reloadConflict('explicit'); c.edit('explicit', 'newer');
  held.resolve(Response.json({ revision: 'r9' })); await recover;
  expect(c.form('explicit')?.value).toBe('newer');
  expect(c.getSnapshot().data?.revision).toBe('r0');
});

function mixedReads() {
  const plain = deferred<Response>(), profiles = deferred<Response>(), calls: string[] = [];
  const controller = new SettingsController(new ApiClient(async path => {
    calls.push(path); return path.includes('profiles=1') ? profiles.promise : plain.promise;
  }));
  return { plain, profiles, calls, controller };
}
it.each([true, false])('starts a stronger profiles read immediately and retains it with old-first=%s', async oldFirst => {
  const f = mixedReads(), c = f.controller;
  const first = c.refresh(), joinedPlain = c.refresh();
  const stronger = c.refresh(true, true), joinedProfiles = c.refresh(true, true), generic = c.refresh(true);
  expect(f.calls).toEqual(['/api/settings', '/api/settings?profiles=1']);
  const old = async () => { f.plain.resolve(Response.json({ revision: 'old' })); await Promise.all([first, joinedPlain]); };
  const fresh = async () => { f.profiles.resolve(Response.json({ revision: 'profiles' })); await Promise.all([stronger, joinedProfiles, generic]); };
  if (oldFirst) { await old(); expect(c.getSnapshot().loading).toBe(true); await fresh(); }
  else { await fresh(); const state = c.getSnapshot(); await old(); expect(c.getSnapshot()).toBe(state); }
  expect(c.getSnapshot().data?.revision).toBe('profiles'); expect(c.getSnapshot().loading).toBe(false);
  expect(f.calls).toHaveLength(2);
});
it.each([true, false])('never replaces current profiles errors or success with an old failure (fresh failed=%s)', async failed => {
  const f = mixedReads(), c = f.controller;
  const old = c.refresh(), current = c.refresh(true, true);
  f.profiles.resolve(Response.json(failed ? { error: 'current failure' } : { revision: 'current' }, { status: failed ? 500 : 200 }));
  await current; const snapshot = c.getSnapshot();
  f.plain.resolve(Response.json({ error: 'old failure' }, { status: 500 })); await old;
  expect(c.getSnapshot()).toBe(snapshot); expect(f.calls).toHaveLength(2);
  expect(snapshot.error).toBe(failed ? 'current failure' : ''); expect(snapshot.loading).toBe(false);
});
it('does not clear a current error with a late ordinary success', async () => {
  const f = mixedReads(), c = f.controller, old = c.refresh(), current = c.refresh(true, true);
  f.profiles.resolve(Response.json({ error: 'profiles unavailable' }, { status: 500 })); await current;
  const snapshot = c.getSnapshot(); f.plain.resolve(Response.json({ revision: 'old' })); await old;
  expect(c.getSnapshot()).toBe(snapshot); expect(snapshot.error).toBe('profiles unavailable');
});
it.each([true, false])('recover follows the newer read without dropping the action or erasing a newer draft (edit=%s)', async edit => {
  const f = mixedReads(), c = f.controller;
  c.edit('target', 'first'); c.edit('other', 'keep');
  const reset = c.reloadConflict('target');
  const current = c.refresh(true, true);
  if (edit) c.edit('target', 'newer');
  f.plain.resolve(Response.json({ revision: 'old' }));
  f.profiles.resolve(Response.json({ revision: 'current' }));
  await Promise.all([reset, current]);
  expect(c.form('target')?.value).toBe(edit ? 'newer' : undefined);
  expect(c.form('other')?.value).toBe('keep'); expect(f.calls).toHaveLength(2);
  expect(c.getSnapshot().data?.revision).toBe('current');
});

it('shares one models read, reloads only on connected provider changes, defers when hidden, and coalesces in-flight changes', async () => {
  let accounts: { provider: string; connected: boolean }[] = [{ provider: 'codex', connected: true }];
  let modelsRead: Promise<Response> | null = null;
  const modelsBody: Record<string, unknown> = { codex: [{ id: 'm1' }] };
  let modelCalls = 0;
  const controller = new SettingsController(new ApiClient(async path => {
    if (path === '/api/settings/models') {
      modelCalls++;
      return modelsRead ?? Response.json(modelsBody);
    }
    return Response.json({ revision: 'r0', accounts });
  }));
  await controller.refresh();
  expect(modelCalls).toBe(0);

  // Concurrent ensureModels callers share one GET.
  const first = deferred<Response>(); modelsRead = first.promise;
  const a = controller.ensureModels(), b = controller.ensureModels();
  expect(modelCalls).toBe(1);
  first.resolve(Response.json(modelsBody));
  await Promise.all([a, b]);
  expect(controller.getSnapshot().models.data?.codex?.[0].id).toBe('m1');

  // Additional account of an already-connected provider or a disconnected provider does not reload models.
  modelsRead = null;
  accounts = [{ provider: 'codex', connected: true }, { provider: 'codex', connected: true }, { provider: 'claude', connected: false }];
  await controller.refresh();
  expect(modelCalls).toBe(1);

  // Connecting a new provider while a models read is in flight coalesces multiple changes into one trailing GET.
  const inflight = deferred<Response>(), trailing = deferred<Response>();
  modelsRead = inflight.promise;
  const manual = controller.refreshModels(true);
  expect(modelCalls).toBe(2);
  accounts = [{ provider: 'codex', connected: true }, { provider: 'claude', connected: true }];
  await controller.refresh();
  accounts = [{ provider: 'codex', connected: true }, { provider: 'claude', connected: true }, { provider: 'xai', connected: true }];
  await controller.refresh();
  expect(modelCalls).toBe(2);
  modelsRead = trailing.promise;
  inflight.resolve(Response.json({ codex: [{ id: 'm1' }, { id: 'm2' }] }));
  await manual;
  expect(modelCalls).toBe(3);
  expect(controller.getSnapshot().models.newKeys.has('codex:m2')).toBe(true);
  trailing.resolve(Response.json({ codex: [{ id: 'm1' }, { id: 'm2' }], claude: [{ id: 'c1' }], xai: [{ id: 'x1' }] }));
  await controller.ensureModels();
  expect(controller.getSnapshot().models.data?.xai?.[0].id).toBe('x1');

  // Disconnecting a provider whose /api/settings read settles while hidden defers the reload until visible.
  modelsRead = null;
  let settingsRead: Promise<Response> | null = null;
  const hiddenController = new SettingsController(new ApiClient(async path => {
    if (path === '/api/settings/models') { modelCalls++; return Response.json({ codex: [{ id: 'after-disconnect' }] }); }
    return settingsRead ?? Response.json({ revision: 'r0', accounts: [{ provider: 'codex', connected: true }, { provider: 'claude', connected: true }] });
  }));
  await hiddenController.refresh();
  await hiddenController.ensureModels();
  const beforeHidden = modelCalls;
  const disconnectRead = deferred<Response>();
  settingsRead = disconnectRead.promise;
  const pendingSettings = hiddenController.refresh();
  hiddenController.setVisible(false);
  disconnectRead.resolve(Response.json({ revision: 'r1', accounts: [{ provider: 'codex', connected: true }] }));
  await pendingSettings;
  expect(modelCalls).toBe(beforeHidden);
  hiddenController.setVisible(true);
  await hiddenController.ensureModels();
  expect(modelCalls).toBe(beforeHidden + 1);
  expect(hiddenController.getSnapshot().models.data?.codex?.[0].id).toBe('after-disconnect');
});

it('keeps a pending autosave pinned to its original revision across a read returning external changes', async () => {
  const f = fixture(), c = f.controller;
  await c.refresh();
  // Schedule an autosave based on revision r0 while paused so it stays pending before flush.
  c.setPaused(true);
  c.schedule('limits', {
    path: '/settings/limits', revision: true, payload: { max_parallel_tasks: 4 },
    apply: (data, payload) => ({ ...data, limits: { ...data.limits, max_parallel_tasks: Number(payload.max_parallel_tasks) } }),
  });

  // A forced read started while the autosave is pending returns an external edit at revision r9.
  f.state.revision = 'r9';
  await c.refresh(true);
  expect(c.getSnapshot().data?.revision).toBe('r9');

  // Flushing the pending autosave must still send revision r0 (not r9) so external edits cannot be silently overwritten.
  c.setPaused(false);
  await c.flush();
  expect(f.posts).toHaveLength(1);
  expect(f.posts[0]).toMatchObject({ max_parallel_tasks: 4, revision: 'r0' });
});

it('reverts snapshot data and matching form drafts on revertOnError failures, builds from authoritative raw, and retries cleanly', async () => {
  const f = fixture(), c = f.controller;
  await c.refresh();
  f.state.status = 500;
  c.edit('compaction', '18');
  c.schedule('compaction', {
    path: '/settings/limits', revision: true, revertOnError: true, payload: { compaction_percent: 18 },
    build: raw => ({ compaction_percent: 18, prior: raw.limits?.compaction_percent }),
    apply: (data, payload) => ({ ...data, limits: { compaction_percent: Number(payload.compaction_percent) } }),
  });
  await c.flush();
  expect(c.getSnapshot().saves.get('compaction')?.phase).toBe('error');
  expect(c.getSnapshot().data?.limits?.compaction_percent).toBe(10);
  expect(c.form('compaction')).toBeUndefined();
  expect(f.posts[0]).toMatchObject({ compaction_percent: 18, prior: 10, revision: 'r0' });

  f.state.status = 200;
  c.retry('compaction');
  await c.flush();
  expect(c.getSnapshot().saves.has('compaction')).toBe(false);
  expect(c.getSnapshot().data?.limits?.compaction_percent).toBe(18);
});

it('preserves in-flight saving entries on cancelPending and treats non-revision 409 as a normal error', async () => {
  const f = fixture(), c = f.controller;
  await c.refresh();
  const held = deferred<Response>(); f.state.heldPost = held.promise;
  c.schedule('compaction', { ...compaction(16), revertOnError: true });
  c.cancelPending('compaction');
  expect(c.getSnapshot().saves.get('compaction')?.phase).toBe('saving');
  held.resolve(Response.json({ error: 'write failed' }, { status: 500 }));
  await c.flush();
  expect(c.getSnapshot().saves.get('compaction')?.phase).toBe('error');
  expect(c.getSnapshot().saves.get('compaction')?.error).toBe('write failed');
  c.cancelPending('compaction');
  expect(c.getSnapshot().saves.has('compaction')).toBe(false);

  // A 409 from a non-revision, non-CAS endpoint must surface as a normal error without reloadConflict,
  // while a CAS (before) endpoint still triggers conflict recovery.
  f.state.heldPost = null;
  f.state.status = 409;
  const beforeReads = f.reads();
  c.schedule('mcp-form', { path: '/mcp/add', payload: { name: 'dup' }, revertOnError: true });
  await c.flush();
  expect(c.getSnapshot().saves.get('mcp-form')?.phase).toBe('error');
  expect(c.getSnapshot().conflict).toBe(0);
  expect(f.reads()).toBe(beforeReads);

  c.schedule('role:reviewer', { path: '/settings/roles', payload: { role: 'reviewer', before: [], entries: [] } });
  await c.flush();
  expect(c.getSnapshot().conflict).toBe(1);
  expect(f.reads()).toBe(beforeReads + 1);
});

it('tracks in-flight sending across overwritten invalid entries and excludes clean drafts from dirty()', async () => {
  const f = fixture(), c = f.controller;
  await c.refresh();
  c.edit('trim-only', 'saved ', true);
  expect(c.form('trim-only')?.value).toBe('saved ');
  expect(c.dirty()).toBe(false);

  const held = deferred<Response>(); f.state.heldPost = held.promise;
  c.schedule('compaction', compaction(14));
  expect(c.isSending('compaction')).toBe(true);
  // Overwriting the save entry with an invalid draft must keep isSending true until the network POST settles.
  c.schedule('compaction', compaction(0), 'invalid');
  expect(c.getSnapshot().saves.get('compaction')?.phase).toBe('invalid');
  expect(c.isSending('compaction')).toBe(true);
  f.state.heldPost = null;
  held.resolve(Response.json({ previous_revision: 'r0', revision: 'r1' }));
  await c.flush();
  expect(c.isSending('compaction')).toBe(false);
});

it('allocates monotonic form generations across clearForm and revertOnError so late clears never wipe newer drafts', async () => {
  const f = fixture(), c = f.controller;
  await c.refresh();
  c.edit('field', 'first');
  const firstGen = c.form('field')!.generation;
  c.clearForm('field');
  c.edit('field', 'second');
  const secondGen = c.form('field')!.generation;
  expect(secondGen).toBeGreaterThan(firstGen);
  c.clearForm('field', firstGen);
  expect(c.form('field')?.value).toBe('second');

  // After revertOnError deletes a form, editing during an in-flight retry gets a strictly higher generation.
  f.state.status = 500;
  c.schedule('field', { ...compaction(14), revertOnError: true, onSuccess: () => c.clearForm('field', secondGen) });
  await c.flush();
  expect(c.form('field')).toBeUndefined();
  const held = deferred<Response>(); f.state.heldPost = held.promise; f.state.status = 200;
  c.retry('field');
  c.edit('field', 'third');
  expect(c.form('field')!.generation).toBeGreaterThan(secondGen);
  f.state.heldPost = null;
  held.resolve(Response.json({ previous_revision: 'r0', revision: 'r1' }));
  await c.flush();
  expect(c.form('field')?.value).toBe('third');
});

it('pins revertOnError and 409 conflict checks to schedule-time formGeneration across queued writes and retries', async () => {
  const f = fixture(), c = f.controller;
  await c.refresh();

  // Hold an external tracked write so the scheduled save sits in queue as pending before send() starts.
  const blocker = deferred<void>();
  const tracking = c.track(blocker.promise);
  c.edit('name', 'A');
  c.schedule('name', { path: '/settings/assistant', revision: true, revertOnError: true, payload: { name: 'A' } });
  // Edit to unsent B while A is still pending in queue (send has not started yet).
  c.edit('name', 'B');
  f.state.status = 500;
  blocker.resolve();
  await tracking;
  await c.flush();
  expect(c.getSnapshot().saves.get('name')?.phase).toBe('error');
  expect(c.form('name')?.value).toBe('B');

  // Queue a retry behind another external write and edit to unsent C before retry send() starts; 409 must not wipe C.
  const blocker2 = deferred<void>();
  const tracking2 = c.track(blocker2.promise);
  c.retry('name');
  c.edit('name', 'C');
  f.state.status = 409;
  blocker2.resolve();
  await tracking2;
  await c.flush();
  expect(c.getSnapshot().saves.get('name')?.phase).toBe('conflict');
  expect(c.form('name')?.value).toBe('C');
  expect(c.getSnapshot().conflict).toBe(0);

  // attachForm updates an in-flight entry's formGeneration so success clears and markCleanForm keeps value clean.
  f.state.status = 200;
  c.clear('name'); c.clearForm('name');
  const held = deferred<Response>(); f.state.heldPost = held.promise;
  c.edit('name', 'same');
  let clearedGen: number | undefined;
  c.schedule('name', {
    path: '/settings/assistant', revision: true, revertOnError: true, payload: { name: 'same' },
    onSuccess: (_res, gen) => { clearedGen = gen; if (gen !== undefined) c.clearForm('name', gen); },
  });
  c.clearForm('name');
  c.edit('name', 'same');
  const reattachedGen = c.form('name')!.generation;
  c.attachForm('name', reattachedGen);
  f.state.heldPost = null;
  held.resolve(Response.json({ previous_revision: 'r0', revision: 'r1' }));
  await c.flush();
  expect(clearedGen).toBe(reattachedGen);
  expect(c.form('name')).toBeUndefined();
  expect(c.dirty()).toBe(false);
});

it('tracks per-key boundForms independently across error revert, success clear, and 409 conflict recovery', async () => {
  const f = fixture(), c = f.controller;
  await c.refresh();
  c.edit('model-window:a', '555');
  const genA = c.form('model-window:a')!.generation;
  c.edit('model-window:b', '888');
  f.state.status = 500;
  c.schedule('models', {
    path: '/settings/models', revision: true, revertOnError: true, payload: { a: 555 },
    boundForms: { 'model-window:a': genA },
  });
  await c.flush();
  expect(c.getSnapshot().saves.get('models')?.phase).toBe('error');
  expect(c.form('model-window:a')).toBeUndefined();
  expect(c.form('model-window:b')?.value).toBe('888');

  c.edit('model-window:b', '889');
  expect(c.getSnapshot().saves.get('models')?.phase).toBe('error');

  c.edit('model-window:a', '777');
  const genA2 = c.form('model-window:a')!.generation;
  f.state.status = 409;
  c.schedule('models', {
    path: '/settings/models', revision: true, revertOnError: true, payload: { a: 777 },
    boundForms: { 'model-window:a': genA2 },
  });
  await c.flush();
  expect(c.getSnapshot().conflict).toBe(1);
  expect(c.form('model-window:a')).toBeUndefined();
  expect(c.form('model-window:b')?.value).toBe('889');
});

it('recovers 409 conflicts across boundForms and attaches form generations while in conflict phase', async () => {
  const f = fixture(), c = f.controller;
  await c.refresh();

  // (1) 500 error clears boundForms via revertOnError, then retry receives 409 -> auto-recovers.
  c.edit('model-window:a', '555');
  const genA = c.form('model-window:a')!.generation;
  f.state.status = 500;
  c.schedule('models', {
    path: '/settings/models', revision: true, revertOnError: true, payload: { a: 555 },
    boundForms: { 'model-window:a': genA },
  });
  await c.flush();
  expect(c.form('model-window:a')).toBeUndefined();
  f.state.status = 409;
  c.retry('models');
  await c.flush();
  expect(c.getSnapshot().conflict).toBe(1);
  expect(c.getSnapshot().saves.get('models')).toBeUndefined();

  // (2) In-flight save clears boundForms on accept, then follow-up inheriting boundForms receives 409 -> auto-recovers.
  const heldFirst = deferred<Response>();
  f.state.heldPost = heldFirst.promise;
  f.state.status = 200;
  c.edit('model-window:a', '600');
  const genInFlight = c.form('model-window:a')!.generation;
  c.schedule('models', {
    path: '/settings/models', revision: true, revertOnError: true, payload: { a: 600 },
    boundForms: { 'model-window:a': genInFlight },
  });
  const flushing = c.flush();
  c.schedule('models', {
    path: '/settings/models', revision: true, revertOnError: true, payload: { a: 600, extra: true },
    boundForms: { 'model-window:a': genInFlight },
  });
  f.state.heldPost = null;
  f.state.status = 409;
  heldFirst.resolve(Response.json({ previous_revision: 'r0', revision: 'r1' }));
  await flushing;
  await c.flush();
  expect(c.form('model-window:a')).toBeUndefined();
  expect(c.getSnapshot().conflict).toBe(2);
  expect(c.getSnapshot().saves.get('models')).toBeUndefined();

  // (3) attachForm updates generation on a 'conflict' entry and manual reloadConflict clears bound form while keeping sibling.
  c.edit('model-window:a', '700');
  const genConflict = c.form('model-window:a')!.generation;
  c.edit('model-window:b', '900');
  f.state.status = 409;
  f.state.heldGet = Promise.resolve(Response.json({ error: 'read failed' }, { status: 500 }));
  c.schedule('models', {
    path: '/settings/models', revision: true, revertOnError: true, payload: { a: 700 },
    boundForms: { 'model-window:a': genConflict },
  });
  await c.flush();
  expect(c.getSnapshot().saves.get('models')?.phase).toBe('conflict');
  c.edit('model-window:a', '700');
  const reattached = c.form('model-window:a')!.generation;
  c.attachForm('models', reattached, 'model-window:a');
  expect(c.getSnapshot().saves.get('models')?.boundForms?.['model-window:a']).toBe(reattached);
  f.state.heldGet = null;
  expect(await c.reloadConflict('models')).toBe(true);
  expect(c.getSnapshot().conflict).toBe(3);
  expect(c.getSnapshot().saves.get('models')).toBeUndefined();
  expect(c.form('model-window:a')).toBeUndefined();
  expect(c.form('model-window:b')?.value).toBe('900');
});
