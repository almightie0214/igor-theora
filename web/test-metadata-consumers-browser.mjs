import assert from 'node:assert/strict';

export async function testMetadataConsumersBrowser({evaluate,act,count}) {
  const accounts='/api/studio/accounts/query';
  await act(`poll.calls=[];poll.emit('changed',['accounts']);await poll.tick(0)`);
  assert.equal(await count(accounts),1,'settings and sidebar share one read');
  await act(`poll.calls=[];poll.accounts[0].Usage={ObservedAt:'2026-10-02T00:00:00Z',Windows:[{Name:'short',UsedPercent:73}]};
    poll.emit('changed',['accounts']);await poll.tick(0)`);
  assert.equal(await count(accounts),1,'quota observation with unchanged account revision still reloads');
  assert.match(await evaluate(`document.querySelector('[data-summary-accounts]').textContent`),/73%/);

  await act(`poll.calls=[];poll.maximum={};poll.holds.set('${accounts}',new Promise(resolve=>poll.release=resolve));
    poll.emit('changed',['accounts']);await poll.tick(0);poll.accounts[0].Name='Changed during account read';
    poll.emit('changed',['accounts']);poll.emit('changed',['session']);await poll.tick(0)`);
  assert.equal(await count(accounts),1,'second invalidation waits for shared read');
  await act(`poll.holds.delete('${accounts}');poll.release();await poll.tick(0)`);
  assert.equal(await count(accounts),2,'one follow-up fetches the changed snapshot');
  assert.equal(await evaluate(`poll.maximum['${accounts}']`),1);
  for (const selector of ['#account-choice','[data-summary-accounts]']) {
    assert.match(await evaluate(`document.querySelector('${selector}').textContent`),/Changed during account read/);
  }

  await act(`poll.calls=[];poll.failOnce='${accounts}';poll.emit('changed',['accounts']);await poll.tick(0)`);
  assert.equal(await count(accounts),1,'both consumers receive the same failed query');
  assert.match(await evaluate(`document.querySelector('[data-account-error]').textContent`),/계정을 불러오지 못했습니다/);
  assert.match(await evaluate(`document.querySelector('[data-summary-status]').textContent`),/확인하지 못했습니다/);
  await act(`await poll.tick(500);poll.emit('changed',['session']);await poll.tick(500)`);
  assert.equal(await count(accounts),2,'unrelated session event preserves one shared recovery read');
  assert.equal(await evaluate(`document.querySelector('[data-account-error]').textContent`),'');
  assert.match(await evaluate(`document.querySelector('[data-summary-accounts]').textContent`),/Changed during account read/);

  // Late old-generation data may not populate either consumer after reconnect.
  await act(`poll.calls=[];poll.holds.set('${accounts}',new Promise(resolve=>poll.release=resolve));
    poll.accounts[0].Name='Old authorization snapshot';poll.emit('changed',['accounts']);await poll.tick(0);
    poll.autoReady=false;document.querySelector('#task-bearer').value='accounts-renewed';document.querySelector('[data-connect]').requestSubmit();
    poll.accounts[0].Name='Renewed account snapshot';poll.holds.delete('${accounts}');poll.release();await poll.tick(0)`);
  assert.equal(await count(accounts),1,'replacement authorization waits for ready');
  for (const selector of ['#account-choice','[data-summary-accounts]']) {
    assert.doesNotMatch(await evaluate(`document.querySelector('${selector}').textContent`),/Old authorization snapshot/);
  }
  await act(`poll.autoReady=true;poll.emit('ready');await poll.tick(0)`);
  assert.equal(await count(accounts),2,'ready obtains one new-generation snapshot');
  assert.equal(await evaluate(`poll.calls.filter(c=>c.route==='${accounts}').at(-1).auth`),'Bearer accounts-renewed');
  for (const selector of ['#account-choice','[data-summary-accounts]']) {
    assert.match(await evaluate(`document.querySelector('${selector}').textContent`),/Renewed account snapshot/);
  }
}
