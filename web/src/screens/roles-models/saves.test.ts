import { expect, it } from 'vitest';
import { entry, fixture, initial } from './test-helpers';
import { saveRole } from './saves';

it('links an older same-role acceptance to a newer draft without dropping entries or making extra reads', async () => {
  const f = await fixture(), c = f.controller, held = f.deferred<Response>();
  f.state.post = held.promise; saveRole(c, 'implementer', [entry('first')]);
  const flushing = c.flush(); await f.started.promise;
  saveRole(c, 'implementer', [entry('second')]); f.state.post = null;
  f.state.data = { ...f.state.data, revision: 'r1', roles: { ...f.state.data.roles, implementer: [entry('first')] } };
  held.resolve(Response.json({ previous_revision: 'r0', revision: 'r1', roles: f.state.data.roles, snapshot_revision: 'r1' }));
  await flushing; await c.flush();
  expect(f.posts().map(call => [call.body.before, call.body.entries])).toEqual([[[entry()], [entry('first')]], [[entry('first')], [entry('second')]]]);
  expect(c.getSnapshot().saves.size).toBe(0); expect(f.calls.filter(call => call.method === 'GET')).toHaveLength(1);
});
it.each(['linked', 'snapshot-mismatch', 'external-before-write'])('preserves inherited child drafts with %s snapshot boundaries', async mode => {
  const data = initial(); data.roles = { ...data.roles, librarian: [entry('retired')] }; data.roles_inherited = { librarian: 'reviewer' };
  const f = await fixture(data), c = f.controller, held = f.deferred<Response>();
  f.state.post = held.promise; saveRole(c, 'reviewer', [entry('parent-new')]);
  const flushing = c.flush(); await f.started.promise;
  saveRole(c, 'librarian', [entry('child-own', 'max')]);
  const child = c.getSnapshot().saves.get('role:librarian')!;
  // Keep dispatch paused after the acceptance so the pending CAS is directly observable.
  c.setPaused(true);
  held.resolve(Response.json({ previous_revision: mode === 'external-before-write' ? 'external' : 'r0', revision: 'r1',
    snapshot_revision: mode === 'snapshot-mismatch' ? 'r2' : 'r1', roles: { ...data.roles, reviewer: [entry('parent-new')], librarian: [entry('parent-new')] } }));
  await flushing;
  expect(child.payload.entries).toEqual([entry('child-own', 'max')]);
  expect(child.payload.before).toEqual([entry(mode === 'linked' ? 'parent-new' : 'retired')]);
  c.clear('role:librarian');
});
it('does not write unfinished required rows, writes valid changes immediately, and reverts failed input while keeping retry and CAS conflict recovery', async () => {
  const f = await fixture(), c = f.controller;
  saveRole(c, 'reviewer', [entry('')]); await c.flush(); expect(f.posts()).toHaveLength(0);
  f.state.status = 400; saveRole(c, 'reviewer', [entry('new')]);
  await f.started.promise; await c.flush();
  expect(f.posts()).toHaveLength(1);
  expect(c.getSnapshot().saves.get('role:reviewer')?.phase).toBe('error');
  expect((c.getSnapshot().data?.roles as typeof f.state.data.roles)?.reviewer[0].model).toBe('retired');
  f.state.status = 200; c.retry('role:reviewer'); await c.flush();
  expect(c.getSnapshot().saves.has('role:reviewer')).toBe(false);
  expect((c.getSnapshot().data?.roles as typeof f.state.data.roles)?.reviewer[0].model).toBe('new');
  f.state.data.roles = { ...f.state.data.roles, reviewer: [entry('external')] };
  saveRole(c, 'reviewer', [entry('conflicting')]); await c.flush();
  expect(c.getSnapshot().conflict).toBe(1);
  expect((c.getSnapshot().data?.roles as typeof f.state.data.roles)?.reviewer[0].model).toBe('external');
});

it('cancels conflicted or invalid non-inherited role reverts without posting while still posting inherited overrides', async () => {
  const data = initial();
  data.roles = { ...data.roles, librarian: [entry('retired')] };
  data.roles_inherited = { librarian: 'reviewer' };
  const f = await fixture(data), c = f.controller;

  // Reverting an invalid unsent empty row cancels without POST.
  saveRole(c, 'implementer', [entry(), entry('')]);
  expect(c.getSnapshot().saves.get('role:implementer')?.phase).toBe('invalid');
  saveRole(c, 'implementer', [entry()]);
  await c.flush();
  expect(c.getSnapshot().saves.get('role:implementer')).toBeUndefined();
  expect(f.posts()).toHaveLength(0);

  // Reverting a 409 conflicted non-inherited role cancels without POST.
  f.state.status = 409;
  f.state.settingsRead = Promise.resolve(Response.json({ error: 'read failed' }, { status: 500 }));
  saveRole(c, 'implementer', [entry('other')]);
  await c.flush();
  expect(c.getSnapshot().saves.get('role:implementer')?.phase).toBe('conflict');
  const postsBeforeRevert = f.posts().length;
  saveRole(c, 'implementer', [entry()]);
  await c.flush();
  expect(c.getSnapshot().saves.get('role:implementer')).toBeUndefined();
  expect(f.posts()).toHaveLength(postsBeforeRevert);

  // Choosing the same entries for an inherited role still posts to break inheritance.
  f.state.status = 200;
  f.state.settingsRead = null;
  saveRole(c, 'librarian', [entry('retired')]);
  await c.flush();
  expect(f.posts()).toHaveLength(postsBeforeRevert + 1);
  expect(f.posts().at(-1)?.body.role).toBe('librarian');

  // Explicitly turning off an already-empty unprojected optional role still posts, while reverting a projected invalid row cancels without posting.
  const emptyData = initial();
  emptyData.roles = { ...emptyData.roles, librarian: [] };
  const f2 = await fixture(emptyData), c2 = f2.controller;
  saveRole(c2, 'librarian', []);
  await c2.flush();
  expect(f2.posts()).toHaveLength(1);
  expect(f2.posts()[0].body).toEqual({ role: 'librarian', before: [], entries: [] });
  saveRole(c2, 'librarian', [entry('')]);
  expect(c2.getSnapshot().saves.get('role:librarian')?.phase).toBe('invalid');
  saveRole(c2, 'librarian', []);
  await c2.flush();
  expect(c2.getSnapshot().saves.get('role:librarian')).toBeUndefined();
  expect(f2.posts()).toHaveLength(1);
});
