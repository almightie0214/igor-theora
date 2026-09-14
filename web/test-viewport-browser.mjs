import assert from 'node:assert/strict';

async function testDetailVisibility(evaluate, command, wait) {
  // Several owner Goal projections put the chosen Task below the detail panel
  // even on desktop. Narrow layouts move detail above the entire Task area.
  await evaluate(`window.fetch = async route => {
    graphCalls.push(route);
    return { ok: true, json: async () => ({ Project: 'p', Goals: Array.from({ length: 4 }, (_, i) => ({
      Bundle: { ...graphBundle, ID: 'g' + i }, State: 'active', Tasks: {}
    })) }) };
    };
    document.querySelector('#task-bearer').value = 'fixture';
    document.querySelector('[data-connect]').requestSubmit();`);
  await wait('document.querySelectorAll(".task-graph-scroll").length === 4');
  for (const width of [320, 1440]) for (const fullscreen of [false, true]) {
    await command('Emulation.setDeviceMetricsOverride', { width, height: 740, deviceScaleFactor: 1, mobile: false });
    await evaluate(`document.querySelector('.app-shell').requestFullscreen = undefined;
      document.querySelector('[data-close-detail]').click();`);
    if (fullscreen) await evaluate('document.querySelector("[data-fullscreen]").click()');
    await evaluate('new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)))');
    const before = await evaluate(`(() => {
      const v = document.querySelectorAll('.task-graph-scroll')[3];
      v.scrollTo(140, 260);
      v.scrollIntoView({ block: 'center' });
      const task = v.querySelector('[data-task=t17] [data-task-detail]');
      task.focus({ preventScroll: true });
      return [v.scrollLeft, v.scrollTop, v.querySelector('svg').getAttribute('width')];
    })()`);
    await command('Input.dispatchKeyEvent', { type: 'keyDown', key: 'Enter', code: 'Enter', windowsVirtualKeyCode: 13 });
    await command('Input.dispatchKeyEvent', { type: 'keyUp', key: 'Enter', code: 'Enter', windowsVirtualKeyCode: 13 });
    const after = await evaluate(`(() => {
      const h = document.querySelector('#selected-task-heading'), b = h.getBoundingClientRect();
      const v = document.querySelectorAll('.task-graph-scroll')[3];
      return { visible: b.top >= -1 && b.bottom <= innerHeight + 1 && b.left >= -1 && b.right <= innerWidth + 1,
        bounds: [b.top, b.bottom, b.left, b.right], focused: document.activeElement === h,
        graph: [v.scrollLeft, v.scrollTop, v.querySelector('svg').getAttribute('width')] };
    })()`);
    assert.equal(after.visible, true, `detail heading visible after keyboard selection: width=${width}, fullscreen=${fullscreen}, bounds=${after.bounds}`);
    assert.equal(after.focused, true);
    assert.deepEqual(after.graph, before, 'revealing detail only scrolls outer page/fullscreen, not the Graph');
    if (fullscreen) await evaluate('document.querySelector("[data-fullscreen]").click()');
  }
  console.log('PASS: narrow/desktop lower Goal keyboard detail visibility and Graph coordinate retention, page/fullscreen');
}

// Uses the same read-only transport fixture as the Task Graph browser tests.
export async function testViewportBrowser(evaluate, command) {
  await command('Emulation.setDeviceMetricsOverride', { width: 1440, height: 1000, deviceScaleFactor: 1, mobile: false });
  await evaluate(`(() => {
    document.querySelector('[data-close-detail]').click();
    graphBundle = { ...graphBundle,
      Tasks: Array.from({ length: 40 }, (_, i) => ({ ID: 't' + i, Key: 't' + i, Objective: 'Task ' + i, Graph: { Nodes: [] } })),
      Edges: Array.from({ length: 32 }, (_, i) => ({ From: 't' + i, To: 't' + (i + 8), Kind: 'requires_success' }))
    };
    document.querySelector('[data-refresh]').click();
  })()`);
  const wait = async expression => {
    for (let i = 0; i < 100; i++) {
      if (await evaluate(expression)) return;
      await new Promise(resolve => setTimeout(resolve, 20));
    }
    assert.fail(expression);
  };
  await wait('document.querySelectorAll("foreignObject").length === 40');
  const click = selector => evaluate(`document.querySelector('${selector}').click()`);
  const position = () => evaluate(`(() => { const v = document.querySelector('.task-graph-scroll'); return [v.scrollLeft, v.scrollTop]; })()`);
  assert.equal(await evaluate('!!document.querySelector("[data-zoom-in]")'), true, 'Graph must offer explicit zoom controls');
  assert.deepEqual(await evaluate(`(() => { const v = document.querySelector('.task-graph-scroll'); return [v.scrollWidth > v.clientWidth, v.scrollHeight > v.clientHeight]; })()`), [true, true]);
  assert.equal(await evaluate('document.querySelector("[data-zoom-level]").textContent'), '100%');
  assert.equal(await evaluate(`(() => {
    const svg = document.querySelector('.task-graph-scroll svg'), b = svg.getBBox(), v = svg.viewBox.baseVal;
    return b.x >= v.x && b.y >= v.y && b.x + b.width <= v.x + v.width && b.y + b.height <= v.y + v.height;
  })()`), true, 'viewBox contains actual node and edge bounds');
  await click('[data-zoom-in]');
  assert.equal(await evaluate('document.querySelector("[data-zoom-level]").textContent'), '125%');
  await click('[data-zoom-out]');
  assert.equal(await evaluate('document.querySelector("[data-zoom-level]").textContent'), '100%');
  await click('[data-zoom-fit]');
  assert.equal(await evaluate(`(() => { const v = document.querySelector('.task-graph-scroll'); return v.scrollWidth <= v.clientWidth + 1 && v.scrollHeight <= v.clientHeight + 1; })()`), true, 'fit is explicit and covers both axes');
  await click('[data-zoom-reset]');
  await evaluate(`document.querySelector('.task-graph-scroll').scrollTo(180, 300)`);
  const before = await position();
  await click('[data-task=t0] [data-endpoint-check]');
  await click('[data-task=t0] [data-task-detail]');
  assert.deepEqual(await position(), before, 'detail opening retains Graph coordinates');
  await click('[data-close-detail]');
  assert.deepEqual(await position(), before, 'focus return must not scroll selected card into view');
  await click('[data-zoom-in]');
  // Page navigation hides the existing Graph rather than replacing its DOM.
  const navigationPosition = await position();
  await click('[data-page=settings]');
  await click('[data-page=work]');
  assert.deepEqual(await position(), navigationPosition);
  const zoomed = await position();
  await click('[data-mode=list]');
  await click('[data-mode=graph]');
  assert.deepEqual(await position(), zoomed, 'list round trip restores both scroll axes');
  assert.equal(await evaluate('document.querySelector("[data-zoom-level]").textContent'), '125%');
  await click('[data-refresh]');
  await wait('!document.querySelector("[data-refresh]").disabled');
  assert.deepEqual(await position(), zoomed, 'owner refresh retains viewport');
  await click('.goal-group summary');
  await click('[data-mode=list]');
  await click('[data-mode=graph]');
  await click('.goal-group summary');
  await wait(`document.querySelector('.task-graph-scroll').scrollTop === ${zoomed[1]}`);
  await click('[data-task=t39] [data-endpoint-check]');
  await click('[data-task=t39] [data-task-detail]');
  await click('[data-close-detail]');
  await click('[data-zoom-selection]');
  assert.equal(await evaluate('document.activeElement.matches("[data-task=t39] [data-endpoint-check]")'), true);
  assert.equal(await evaluate(`(() => {
    const v = document.querySelector('.task-graph-scroll').getBoundingClientRect(), n = document.querySelector('[data-task=t39]').getBoundingClientRect();
    return n.left >= v.left && n.right <= v.right && n.top >= v.top && n.bottom <= v.bottom;
  })()`), true, 'selection movement locates the selected Task without changing zoom');
  const draft = await evaluate('document.querySelector("[data-endpoints]").textContent');
  const scope = await evaluate('document.querySelector("[data-slot=scope]").textContent');
  // Rejected browser fullscreen must leave a usable app-wide fallback.
  await evaluate(`document.querySelector('.app-shell').requestFullscreen = async () => { throw new Error('denied'); }`);
  await click('[data-fullscreen]');
  await wait('document.querySelector(".app-shell").classList.contains("graph-fullscreen")');
  assert.equal(await evaluate('getComputedStyle(document.querySelector(".sidebar")).display'), 'none');
  assert.equal(await evaluate('getComputedStyle(document.querySelector(".page-header")).display'), 'none');
  assert.match(await evaluate('document.querySelector("[data-fullscreen-status]").textContent'), /앱/);
  const escape = async () => {
    await command('Input.dispatchKeyEvent', { type: 'keyDown', key: 'Escape', code: 'Escape', windowsVirtualKeyCode: 27 });
    await command('Input.dispatchKeyEvent', { type: 'keyUp', key: 'Escape', code: 'Escape', windowsVirtualKeyCode: 27 });
  };
  await evaluate(`const dialog = document.createElement('dialog'); dialog.id = 'viewport-modal-fixture'; dialog.innerHTML = '<button>Modal fixture</button>'; document.querySelector('.app-shell').append(dialog); dialog.showModal();`);
  await escape();
  assert.equal(await evaluate('document.querySelector("#viewport-modal-fixture").open'), false, 'modal closes first');
  assert.equal(await evaluate('document.querySelector(".app-shell").classList.contains("graph-fullscreen")'), true);
  await escape();
  assert.equal(await evaluate('document.querySelector(".app-shell").classList.contains("graph-fullscreen")'), false);
  assert.equal(await evaluate('document.activeElement.matches("[data-fullscreen]")'), true);
  await evaluate('document.querySelector("#viewport-modal-fixture").remove(); document.querySelector(".app-shell").requestFullscreen = undefined');
  await click('[data-fullscreen]');
  assert.match(await evaluate('document.querySelector("[data-fullscreen-status]").textContent'), /앱/);

  await click('[data-task=t39] [data-task-detail]');
  await click('[data-close-detail]');
  assert.equal(await evaluate('document.querySelector(".app-shell").classList.contains("graph-fullscreen")'), true, 'detail closes independently');
  await click('[data-fullscreen]');
  // Exercise the real native API with browser user activation, then external exit.
  await evaluate('delete document.querySelector(".app-shell").requestFullscreen');
  await command('Runtime.evaluate', { expression: 'document.querySelector("[data-fullscreen]").click()', userGesture: true });
  await wait('document.fullscreenElement === document.querySelector(".app-shell")');
  await evaluate('document.exitFullscreen()');
  await wait('!document.querySelector(".app-shell").classList.contains("graph-fullscreen")');
  assert.equal(await evaluate('document.querySelector("[data-endpoints]").textContent'), draft);
  assert.equal(await evaluate('document.querySelector("[data-slot=scope]").textContent'), scope);
  assert.equal(await evaluate('graphCalls.every(r => ["/api/flow/tasks/query", "/api/flow/runtime/query", "/api/execution/query", "/api/development/query"].includes(r))'), true);
  await command('Emulation.setDeviceMetricsOverride', { width: 320, height: 740, deviceScaleFactor: 1, mobile: false });
  assert.equal(await evaluate('document.documentElement.scrollWidth <= innerWidth'), true);
  await testDetailVisibility(evaluate, command, wait);
  console.log('PASS: 40 Task bounding box, two-axis scroll, explicit zoom/fit/selection, retained viewport, fullscreen fallback/native exit/modal-first Esc, no mutation');
}
