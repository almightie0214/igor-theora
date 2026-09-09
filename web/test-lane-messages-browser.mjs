import assert from 'node:assert/strict';

export async function testLaneMessagesBrowser(evaluate) {
  const result = await evaluate(`(async () => {
    const { LaneMessageController } = await import('/lane-messages-model.js');
    const { createLaneMessages } = await import('/lane-messages.js');
    const { createAPI } = await import('/tasks-model.js');
    const panel = document.createElement('section'); document.querySelector('#app').append(panel);
    const calls = [];
    let response = 403, ids = 0;
    const transport = async (route, options) => {
      const q = JSON.parse(options.body);
      if (route.endsWith('/query')) return Response.json({ Run: q.Agent, Entries: [], Next: 0, More: false });
      calls.push(q);
      if (response === 'network') throw Error('connection lost');
      if (typeof response === 'number') return new Response('authority denied\\n', { status: response });
      return Response.json({ Sequence: calls.length, Run: q.Agent, Command: q.Command, Kind: q.Kind, Body: q.Body, State: response });
    };
    const model = new LaneMessageController({ Project: 'p', Goal: 'g', Run: 'node', Agent: 'agent' }, createAPI('original', transport), () => {}, () => 'command-'+(++ids));
    const view = createLaneMessages(model); view.mount(panel);
    const snapshot = () => ({ status: model.status, locked: panel.querySelector('textarea').disabled, kindLocked: panel.querySelector('select').disabled, text: panel.querySelector('[role=status]').textContent, button: panel.querySelector('[type=submit]').textContent, calls: calls.length, ids });
    const edit = body => { const input = panel.querySelector('textarea'); input.value = body; input.dispatchEvent(new Event('input')); };
    edit('<img src=x onerror=alert(1)>');
    await model.submit(); const first = snapshot();
    await model.refresh(); const refreshed = snapshot();
    edit('edited'); response = 'waiting'; await model.submit(); const accepted = snapshot();
    await model.submit(); const duplicate = snapshot();
    edit('uncertain'); response = 'network'; await model.submit(); const uncertain = snapshot();
    const retries = [];
    for (const status of [401, 403, 409]) { response = status; await model.submit(); retries.push(snapshot()); }
    model.api = createAPI('renewed', transport); response = 'invocation_received'; await model.submit(); const resolved = snapshot();
    edit('delivery rejected'); response = 'rejected'; await model.submit(); const delivery = snapshot();
    edit('new denied'); response = 403; await model.submit(); await model.refresh(); const subsequent = snapshot();
    const safe = panel.querySelector('img') === null;
    view.dispose(); panel.remove();
    return { first, refreshed, accepted, duplicate, uncertain, retries, resolved, delivery, subsequent, calls, safe };
  })()`);
  for (const state of [result.first, result.refreshed, result.subsequent]) {
    assert.equal(state.status, 'rejected');
    assert.equal(state.locked, false);
    assert.equal(state.kindLocked, false);
    assert.match(state.text, /요청 거부/);
    assert.doesNotMatch(state.text, /전달 거부|전달 대기/);
    assert.equal(state.button, 'journal에 접수');
  }
  assert.equal(result.first.calls, 1);
  assert.equal(result.first.ids, 1);
  assert.equal(result.refreshed.calls, 1);
  assert.equal(result.accepted.status, 'accepted');
  assert.equal(result.duplicate.calls, 2);
  assert.notEqual(result.calls[0].Command, result.calls[1].Command);
  assert.equal(result.calls[1].Body, 'edited');
  for (const state of [result.uncertain, ...result.retries]) {
    assert.equal(state.status, 'pending');
    assert.equal(state.locked, true);
    assert.equal(state.kindLocked, true);
    assert.match(state.text, /접수 미확정/);
    assert.equal(state.button, '동일 command 재확인');
  }
  for (const call of result.calls.slice(3, 7)) assert.deepEqual(call, result.calls[2]);
  assert.equal(result.resolved.locked, false);
  assert.match(result.resolved.text, /로컬 invocation 수신/);
  assert.equal(result.delivery.status, 'accepted');
  assert.match(result.delivery.text, /전달 거부/);
  assert.equal(result.safe, true);

  const reconciliation = await evaluate(`(async () => {
    const { LaneMessageController } = await import('/lane-messages-model.js');
    const { createLaneMessages } = await import('/lane-messages.js');
    const results = [];
    for (const state of ['invocation_received', 'rejected']) {
      const panel = document.createElement('section'); document.querySelector('#app').append(panel);
      let current, lost = false, mutations = 0;
      const model = new LaneMessageController({ Agent: 'agent' }, async (route, q) => {
        if (route.endsWith('/query')) return { Run: 'agent', Entries: [current], Next: current.Sequence, More: false };
        mutations++; current = { Sequence: mutations + 6, Run: 'agent', Command: q.Command, Kind: q.Kind, Body: q.Body, State: 'waiting' };
        if (lost) throw Error('lost response');
        return structuredClone(current);
      });
      let view = createLaneMessages(model); view.mount(panel);
      model.body = 'note'; await model.submit();
      current = { ...current, State: state, Invocation: state === 'invocation_received' ? 'turn-2' : '', Reason: state === 'rejected' ? 'run_closed' : '' };
      await model.refresh();
      const snapshot = () => ({ status: model.status, locked: panel.querySelector('textarea').disabled, text: panel.querySelector('[role=status]').textContent, entries: [...panel.querySelectorAll('details summary')].slice(1).map(e => e.textContent), mutations });
      const updated = snapshot();
      current = { ...current, State: 'waiting', Invocation: '', Reason: '' }; await model.refresh();
      const stale = snapshot();
      // Detaching a Task/Run view preserves the uncertain command in its session controller.
      lost = true; model.body = 'next note'; await model.submit();
      view.dispose(); panel.replaceChildren(); view = createLaneMessages(model); view.mount(panel);
      const pending = snapshot(); await model.refresh(); const recovered = snapshot();
      view.dispose(); panel.remove(); results.push({ state, updated, stale, pending, recovered });
    }
    return results;
  })()`);
  for (const { state, updated, stale, pending, recovered } of reconciliation) {
    const label = state === 'invocation_received' ? /로컬 invocation 수신.*원격 전달\/실행 성공은 미확정/ : /전달 거부.*run_closed/;
    for (const snapshot of [updated, stale]) {
      assert.equal(snapshot.status, 'accepted');
      assert.match(snapshot.text, label);
      assert.match(snapshot.entries[0], label);
    }
    assert.equal(pending.locked, true);
    assert.equal(recovered.status, 'accepted');
    assert.equal(recovered.locked, false);
    assert.match(recovered.text, /journal 접수 · 전달 대기/);
    assert.equal(recovered.mutations, 2, 'refresh recovery does not submit again');
  }
}
