import { expect, it } from 'vitest';
import { ApiClient } from '../../data';
import { deferred } from '../../data/test-helpers';
import { SettingsController } from './SettingsController';
import type { SaveSpec } from './types';

const cache = (value: number): SaveSpec => ({ path: '/settings/cache', revision: true, payload: { chat_minutes: value },
  apply: (data, payload) => ({ ...data, cache: { chat_minutes: Number(payload.chat_minutes) } }) });
function fixture() {
  const state = { revision: 'r0', status: 200, heldPost: null as Promise<Response> | null, heldGet: null as Promise<Response> | null };
  const posts: Record<string, unknown>[] = [];
  let reads = 0;
  const controller = new SettingsController(new ApiClient(async (_path, init) => {
    if (init.method !== 'POST') { reads++; return state.heldGet ?? Response.json({ revision: state.revision, cache: { chat_minutes: 10 } }); }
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
  c.schedule('cache', cache(12));
  const flushing = c.flush();
  expect(f.posts).toHaveLength(1);
  c.schedule('cache', cache(14));
  f.state.heldPost = null; f.state.revision = 'r1';
  post.resolve(Response.json({ previous_revision: 'r0', revision: 'r1' }));
  await flushing; await c.flush();
  expect(f.posts.map(body => body.revision)).toEqual(['r0', 'r1']);
  expect(c.getSnapshot().data?.cache?.chat_minutes).toBe(14);
  expect(c.form('explicit')?.base).toBe('r1x');
  f.state.revision = 'external'; await c.refresh();
  expect(c.form('explicit')?.base).toBe('r1x');
  expect(c.getSnapshot().data?.revision).toBe('external');
});
it('notifies every accepted writer before dispatching its successor, but completes only the latest draft', async () => {
  const f = fixture(), c = f.controller, events: string[] = [];
  await c.refresh();
  const held = deferred<Response>(); f.state.heldPost = held.promise;
  c.schedule('cache', { ...cache(12), onAccepted: () => events.push('old accepted'), onSuccess: () => events.push('old complete') });
  const flushing = c.flush();
  c.schedule('cache', { ...cache(14), confirm: async () => { events.push('next dispatch'); return true; },
    onAccepted: () => events.push('new accepted'), onSuccess: () => events.push('new complete') });
  f.state.heldPost = null;
  held.resolve(Response.json({ previous_revision: 'r0', revision: 'r1' }));
  await flushing; await c.flush();
  expect(events).toEqual(['old accepted', 'next dispatch', 'new accepted', 'new complete']);
  f.state.status = 500;
  c.schedule('cache', { ...cache(15), onAccepted: () => events.push('failed accepted') }); await c.flush();
  expect(events).not.toContain('failed accepted');
});
it('ignores old failures after invalid edits, cancels queued input, and consumes a deferred refresh', async () => {
  const f = fixture(), c = f.controller;
  await c.refresh();
  const held = deferred<Response>(); f.state.heldPost = held.promise;
  c.schedule('cache', cache(12)); const flushing = c.flush();
  c.schedule('cache', cache(0), 'invalid input');
  await c.refresh(); expect(f.reads()).toBe(1);
  held.resolve(Response.json({ error: 'old failure' }, { status: 500 }));
  await flushing;
  expect(c.getSnapshot().saves.get('cache')?.phase).toBe('invalid');
  c.retry('cache'); await c.flush();
  expect(f.posts).toHaveLength(1); expect(f.reads()).toBe(2);
  await c.refresh();
  const beforeClear = f.reads(); f.state.revision = 'after-clear';
  c.schedule('cache', cache(15)); await c.refresh(); c.clear('cache');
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
  f.state.status = 200; c.schedule('cache', cache(14)); await c.flush();
  expect(c.form('explicit')?.base).toBe('r0x');
  c.retry('explicit'); await c.flush();
  expect(f.posts.at(-1)?.revision).toBe('r0x');
  expect(c.form('explicit')?.value).toEqual({ model: 'm1' });
});
it('withholds stale GET results that began before an edit and refreshes a mismatched response snapshot', async () => {
  const f = fixture(), c = f.controller;
  await c.refresh();
  const held = deferred<Response>(); f.state.heldGet = held.promise;
  const reading = c.refresh(); c.schedule('cache', cache(14));
  held.resolve(Response.json({ revision: 'old', cache: { chat_minutes: 1 } }));
  await reading; expect(c.getSnapshot().data?.cache?.chat_minutes).toBe(14);
  f.state.heldGet = null;
  f.state.heldPost = Promise.resolve(Response.json({ previous_revision: 'r0', revision: 'r1', snapshot_revision: 'r2' }));
  f.state.revision = 'r2'; await c.flush(); await c.refresh();
  expect(c.getSnapshot().data?.revision).toBe('r2');
});
it('keeps unrelated drafts and failed recovery input while stopping stale queued config writes', async () => {
  const f = fixture(), c = f.controller;
  await c.refresh(); c.edit('explicit', { model: 'm1' }); c.edit('key:google', 'secret');
  f.state.status = 409;
  f.state.heldGet = Promise.resolve(Response.json({ error: 'read failure' }, { status: 500 }));
  c.schedule('cache', cache(14)); c.schedule('other', cache(15)); await c.flush();
  expect(f.posts).toHaveLength(1);
  expect(c.getSnapshot().conflict).toBe(0);
  expect(c.getSnapshot().error).toBe('read failure');
  expect(c.getSnapshot().saves.size).toBe(2); expect(c.getSnapshot().forms.size).toBe(2);
  expect(c.getSnapshot().data?.cache?.chat_minutes).toBe(15);
  f.state.heldGet = null; f.state.revision = 'r9';
  await c.reloadConflict('cache');
  expect(c.getSnapshot().saves.has('cache')).toBe(false);
  expect(c.getSnapshot().saves.get('other')?.phase).toBe('conflict');
  expect(c.form('explicit')?.value).toEqual({ model: 'm1' });
  expect(c.form('key:google')?.value).toBe('secret');
});
it('does not send or refresh while dragging and keeps cancelled confirmation unsaved', async () => {
  const f = fixture(), c = f.controller;
  await c.refresh(); c.setPaused(true); c.schedule('cache', cache(14));
  await c.flush(); await c.refresh(); expect(f.posts).toHaveLength(0); expect(f.reads()).toBe(1);
  c.setPaused(false); await c.flush(); expect(f.posts).toHaveLength(1);
  c.schedule('cap', { ...cache(20), confirm: async () => false }); await c.flush();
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
it.each(['cancel', 'recover'].flatMap(action => [1, 3].map(signals => ({ action, signals }))))(
  '$action shares its GET with refresh and commits before draining $signals signals', async ({ action, signals }) => {
    const f = fixture(), c = f.controller;
    await c.refresh(); c.edit('explicit', 'discard'); c.edit('unrelated', 'keep');
    if (action === 'recover') {
      f.state.status = 409;
      c.schedule('explicit', { ...cache(12), path: '/settings/retro' });
      await c.flush(); f.state.status = 200;
    }
    const first = deferred<Response>(), trailing = deferred<Response>(); f.state.heldGet = first.promise;
    const field = action === 'cancel' ? c.cancelForm('explicit') : c.reloadConflict('explicit');
    const joined = c.refresh();
    for (let i = 0; i < signals; i++) c.invalidate();
    expect(f.reads()).toBe(2);
    f.state.heldGet = trailing.promise;
    first.resolve(Response.json({ revision: 'r0', cache: { chat_minutes: 10 } }));
    await Promise.all([field, joined]);
    expect(c.form('explicit')).toBeUndefined(); expect(c.form('unrelated')?.value).toBe('keep');
    expect(c.getSnapshot().saves.has('explicit')).toBe(false);
    expect(f.reads()).toBe(3);
    trailing.resolve(Response.json({ revision: 'r9', cache: { chat_minutes: 10 } }));
    await c.refresh();
    expect(c.getSnapshot().data?.revision).toBe('r9'); expect(f.reads()).toBe(3);
  },
);
it('does not erase edits made while a cancel read is in flight', async () => {
  const f = fixture(), c = f.controller;
  await c.refresh(); c.edit('explicit', 'first');
  const held = deferred<Response>(); f.state.heldGet = held.promise;
  const cancel = c.cancelForm('explicit'); c.edit('explicit', 'newer');
  held.resolve(Response.json({ revision: 'r9' })); await cancel;
  expect(c.form('explicit')?.value).toBe('newer');
  expect(c.getSnapshot().data?.revision).toBe('r0');
});
