import assert from 'node:assert/strict';
import { writeFile } from 'node:fs/promises';
import path from 'node:path';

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
  await wait('document.querySelectorAll(".task-graph-scroll").length === 1');
  for (const width of [320, 1440]) {
    await command('Emulation.setDeviceMetricsOverride', { width, height: 740, deviceScaleFactor: 1, mobile: false });
    await evaluate(`document.querySelector('[data-close-detail]').click();`);
    await evaluate('new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)))');
    const before = await evaluate(`(() => {
      const v = document.querySelector('.task-graph-scroll');
      v.scrollIntoView({ block: 'center' });
      const task = v.querySelector('[data-task=t17] [data-task-detail]');
      task.focus({ preventScroll: true });
      return [v.querySelector('svg').style.transform, v.querySelector('svg').getAttribute('width')];
    })()`);
    await command('Input.dispatchKeyEvent', { type: 'keyDown', key: 'Enter', code: 'Enter', windowsVirtualKeyCode: 13 });
    await command('Input.dispatchKeyEvent', { type: 'keyUp', key: 'Enter', code: 'Enter', windowsVirtualKeyCode: 13 });
    const after = await evaluate(`(() => {
      const h = document.querySelector('#selected-task-heading'), b = h.getBoundingClientRect();
      const v = document.querySelector('.task-graph-scroll');
      return { visible: b.top >= -1 && b.bottom <= innerHeight + 1 && b.left >= -1 && b.right <= innerWidth + 1,
        bounds: [b.top, b.bottom, b.left, b.right], focused: document.activeElement === h,
        graph: [v.querySelector('svg').style.transform, v.querySelector('svg').getAttribute('width')] };
    })()`);
    assert.equal(after.visible, true, `detail heading visible after keyboard selection: width=${width}, bounds=${after.bounds}`);
    assert.equal(after.focused, true);
    assert.deepEqual(after.graph, before, 'revealing detail does not move or zoom the Graph');
  }
  console.log('PASS: narrow/desktop lower Goal keyboard detail visibility and Graph coordinate retention');
}

// Uses the same read-only transport fixture as the Task Graph browser tests.
export async function testViewportBrowser(evaluate, command, scratch) {
  await command('Emulation.setDeviceMetricsOverride', { width: 1440, height: 1000, deviceScaleFactor: 1, mobile: false });
  await evaluate(`(() => {
    document.querySelector('[data-close-detail]').click();
    graphBundle = { ...graphBundle,
      Tasks: Array.from({ length: 40 }, (_, i) => ({ ID: 't' + i, Key: 't' + i, Objective: 'Task ' + i, Workflow: { WorkflowRun: 'workflow-' + i, Units: [] } })),
      Edges: Array.from({ length: 32 }, (_, i) => ({ From: 't' + i, To: 't' + (i + 8), Kind: 'requires_success' }))
    };
    window.dispatchEvent(new Event('theora-owner-change'));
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
  const position = () => evaluate(`(() => { const svg = document.querySelector('.task-graph-scroll svg'); return [svg.style.transform, svg.getAttribute('width')]; })()`);
  assert.equal(await evaluate('!!document.querySelector("[data-zoom-in]")'), true, 'Graph must offer explicit zoom controls');
  assert.equal(await evaluate(`getComputedStyle(document.querySelector('.task-graph-scroll')).overflow`), 'hidden', 'Graph has no internal scrollbars');
  assert.equal(await evaluate('document.querySelectorAll(".graph-toolbar button").length'), 5);
  assert.equal(await evaluate('document.querySelector("[data-zoom-selection]")'), null);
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
  assert.equal(await evaluate(`(() => { const v=document.querySelector('.task-graph-scroll').getBoundingClientRect(),s=document.querySelector('.task-graph-scroll svg').getBoundingClientRect();return s.width<=v.width+1&&s.height<=v.height+1; })()`), true, 'fit is explicit and covers both axes');
  await click('[data-zoom-reset]');
  const dragPoint = await evaluate(`(() => {const r=document.querySelector('.task-graph-scroll').getBoundingClientRect();return {x:r.right-16,y:r.bottom-16};})()`);
  await command('Input.dispatchMouseEvent', { type: 'mousePressed', ...dragPoint, button: 'left', clickCount: 1 });
  await command('Input.dispatchMouseEvent', { type: 'mouseMoved', x: dragPoint.x - 90, y: dragPoint.y - 70, button: 'left', buttons: 1 });
  await command('Input.dispatchMouseEvent', { type: 'mouseReleased', x: dragPoint.x - 90, y: dragPoint.y - 70, button: 'left', clickCount: 1 });
  const dragged = await position();
  assert.notEqual(dragged[0], 'translate(0px, 0px)', 'empty-background drag pans the Graph');
  assert.equal(await evaluate(`(() => {const button=document.querySelector('[data-task=t0] [data-task-detail]'),svg=document.querySelector('.task-graph-scroll svg'),before=svg.style.transform;for(const type of ['pointerdown','pointermove','pointerup'])button.dispatchEvent(new PointerEvent(type,{bubbles:true,pointerId:9,button:0,clientX:type==='pointerdown'?20:80,clientY:type==='pointerdown'?20:80}));return svg.style.transform===before;})()`), true, 'dragging a Task control does not pan the Graph');
  assert.equal(await evaluate(`(() => {
    const v=document.querySelector('.task-graph-scroll'), svg=v.querySelector('svg'), before=svg.style.transform, captured=new Set();
    v.setPointerCapture=id=>captured.add(id);v.hasPointerCapture=id=>captured.has(id);v.releasePointerCapture=id=>captured.delete(id);
    const fire=(type,id,x,y)=>v.dispatchEvent(new PointerEvent(type,{bubbles:true,pointerId:id,button:0,clientX:x,clientY:y}));
    fire('pointerdown',1,20,20);fire('pointerdown',2,200,200);fire('pointermove',2,260,260);
    const secondIgnored=svg.style.transform===before;fire('pointermove',1,40,45);const firstMoved=svg.style.transform!==before;
    fire('pointerup',2,260,260);const continued=svg.style.transform;fire('pointermove',1,50,55);const secondReleaseIgnored=svg.style.transform!==continued;
    fire('pointerup',1,50,55);delete v.setPointerCapture;delete v.hasPointerCapture;delete v.releasePointerCapture;
    return secondIgnored&&firstMoved&&secondReleaseIgnored;
  })()`), true, 'one pointer owns each pan gesture');
  const before = await position();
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
  assert.deepEqual(await position(), zoomed, 'list round trip restores pan and zoom');
  assert.equal(await evaluate('document.querySelector("[data-zoom-level]").textContent'), '125%');
  await evaluate('window.dispatchEvent(new Event("theora-owner-change"))');
  await wait('document.querySelector("[data-list-status]").textContent.includes("목표")');
  assert.deepEqual(await position(), zoomed, 'owner refresh retains viewport');
  await wait(`document.querySelector('.task-graph-scroll svg').style.transform === ${JSON.stringify(zoomed[0])}`);
  const wheelPoint = await evaluate(`(() => {const r=document.querySelector('.task-graph-scroll').getBoundingClientRect();return {x:r.x+r.width*.3,y:r.y+r.height*.4};})()`);
  const graphPoint = () => evaluate(`(() => {const v=document.querySelector('.task-graph-scroll'),svg=v.querySelector('svg'),p=svg.createSVGPoint(),r=v.getBoundingClientRect();p.x=${wheelPoint.x};p.y=${wheelPoint.y};const q=p.matrixTransform(svg.getScreenCTM().inverse());return [q.x,q.y];})()`);
  const horizontalWheelZoom = await evaluate('document.querySelector("[data-zoom-level]").textContent');
  await command('Input.dispatchMouseEvent', { type: 'mouseWheel', ...wheelPoint, deltaX: 120, deltaY: 0 });
  assert.equal(await evaluate('document.querySelector("[data-zoom-level]").textContent'), horizontalWheelZoom, 'horizontal wheel input does not zoom');
  const pointedBefore = await graphPoint();
  await command('Input.dispatchMouseEvent', { type: 'mouseWheel', ...wheelPoint, deltaX: 0, deltaY: -120 });
  const pointedAfter = await graphPoint();
  assert.ok(Math.abs(pointedBefore[0] - pointedAfter[0]) < 1 && Math.abs(pointedBefore[1] - pointedAfter[1]) < 1, 'wheel zoom keeps the pointed Graph coordinate stable');

  await click('[data-task=t39] [data-task-detail]');
  await click('[data-close-detail]');
  const selectionState = () => evaluate(`(() => ({selected:[...document.querySelectorAll('[data-selected-task=true]')].map(n=>n.dataset.task),predecessors:document.querySelectorAll('[data-task-predecessor=true]').length,paths:document.querySelectorAll('.task-edge[data-selected-path=true]').length}))()`);
  const selectedBefore = await selectionState();
  await evaluate(`window.fullscreenRequests=0;document.querySelector('.app-shell').requestFullscreen=()=>{fullscreenRequests++;}`);
  await click('[data-graph-expand]');
  await wait('!document.querySelector(".graph-overlay").hidden');
  await evaluate('new Promise(resolve=>requestAnimationFrame(()=>requestAnimationFrame(resolve)))');
  assert.equal(await evaluate('!!document.querySelector(".graph-overlay .task-graph-scroll")'), true);
  assert.equal(await evaluate('document.querySelector(".graph-overlay .sidebar")'), null, 'overlay contains only Graph presentation');
  assert.equal(await evaluate('[...document.querySelectorAll(".graph-overlay .graph-toolbar button")].filter(button=>button.getClientRects().length).length'), 4);
  assert.equal(await evaluate(`(() => {const viewport=document.querySelector('.graph-overlay .task-graph-scroll').getBoundingClientRect(),canvas=document.querySelector('.graph-overlay .task-graph-scroll svg').getBoundingClientRect();return canvas.width<=viewport.width+1&&canvas.height<=viewport.height+1&&Math.abs((canvas.top+canvas.bottom-viewport.top-viewport.bottom)/2)<2;})()`), true, 'expanded Graph fits and centers in the available viewport');
  const overlayShot = await command('Page.captureScreenshot', { captureBeyondViewport: false });
  await writeFile(path.join(scratch, 'graph-overlay.png'), Buffer.from(overlayShot.data, 'base64'));
  for (const control of ['zoom-out', 'zoom-in', 'zoom-reset', 'zoom-fit']) await click(`.graph-overlay [data-${control}]`);
  const overlayState = await position();
  await evaluate(`graphBundle.Tasks[0].Objective += ' refreshed'`);
  await evaluate('window.dispatchEvent(new Event("theora-owner-change"))');
  await wait('document.querySelector(".graph-overlay").textContent.includes("Task 0 refreshed")');
  assert.equal(await evaluate('document.querySelector(".graph-overlay").hidden'), false, 'owner refresh keeps the overlay open');
  assert.deepEqual(await position(), overlayState, 'owner refresh preserves overlay pan and zoom');
  assert.deepEqual(await selectionState(), selectedBefore, 'owner refresh preserves selected Task and predecessor emphasis');
  await click('.graph-overlay [data-task=t31] [data-task-detail]');
  const selectedInOverlay = await selectionState();
  assert.deepEqual(selectedInOverlay.selected, ['t31'], 'selection repaints inside the reparented Graph');
  assert.ok(selectedInOverlay.predecessors > 0, 'detail predecessors repaint inside the overlay');
  assert.equal(selectedInOverlay.paths, selectedBefore.paths, 'detail selection never changes accepted execution paths');
  const escape = async () => {
    await command('Input.dispatchKeyEvent', { type: 'keyDown', key: 'Escape', code: 'Escape', windowsVirtualKeyCode: 27 });
    await command('Input.dispatchKeyEvent', { type: 'keyUp', key: 'Escape', code: 'Escape', windowsVirtualKeyCode: 27 });
  };
  await evaluate(`const dialog = document.createElement('dialog'); dialog.id = 'viewport-modal-fixture'; dialog.innerHTML = '<button>Modal fixture</button>'; document.querySelector('.graph-overlay').append(dialog); dialog.showModal();`);
  await escape();
  assert.equal(await evaluate('document.querySelector("#viewport-modal-fixture").open'), false, 'modal closes first');
  assert.equal(await evaluate('document.querySelector(".graph-overlay").hidden'), false);
  await escape();
  assert.equal(await evaluate('document.querySelector(".graph-overlay").hidden'), true);
  assert.equal(await evaluate('document.activeElement.matches("[data-graph-expand]")'), true);
  assert.deepEqual(await position(), overlayState, 'overlay round trip preserves Graph state');
  assert.deepEqual(await selectionState(), selectedInOverlay, 'overlay round trip preserves dependency context');
  await evaluate('document.querySelector("#viewport-modal-fixture").remove()');
  await click('[data-graph-expand]');
  await click('[data-graph-close]');
  assert.equal(await evaluate('fullscreenRequests'), 0, 'native fullscreen is never requested');
  assert.equal(await evaluate('graphCalls.every(r => ["/api/flow/tasks/query", "/api/flow/scope/query", "/api/flow/control/query", "/api/flow/scope/progress", "/api/flow/runtime/query", "/api/execution/query", "/api/execution/control/query", "/api/development/query", "/api/studio/accounts/query", "/api/run/logs/query", "/api/run/logs/stream"].includes(r))'), true);
  await command('Emulation.setDeviceMetricsOverride', { width: 320, height: 740, deviceScaleFactor: 1, mobile: false });
  assert.equal(await evaluate('document.documentElement.scrollWidth <= innerWidth'), true);
  await testDetailVisibility(evaluate, command, wait);
  console.log('PASS: 40 Task bounds, single-pointer drag/wheel viewport, five normal controls, four overlay controls, retained live state, no native fullscreen or mutation');
}
