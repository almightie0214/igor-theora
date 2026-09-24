import assert from 'node:assert/strict';

export async function testGraphResize(evaluate, command) {
  const frame = () => evaluate('new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(r)))');
  // All other cards remain unchanged: content-box observation must not rely on
  // a shorter sibling accidentally triggering a shared resize callback.
  await evaluate(`document.querySelector('[data-task=b]').dataset.scopeMembership='자동 선행'`);
  await frame();
  assert.equal(await evaluate(`(() => {
    const card=document.querySelector('[data-task=b]');
    return card.offsetHeight<=card.parentElement.getBBox().height+1;
  })()`), true, 'padding-only scope changes update the routed border box');
  await evaluate(`document.querySelector('[data-zoom-in]').click();document.querySelector('[data-task=b]').dataset.scopeMembership=''`);
  await frame();
  assert.equal(await evaluate(`(() => {const card=document.querySelector('[data-task=b]');return Math.abs(card.offsetHeight-card.parentElement.getBBox().height)<=1;})()`), true, 'clearing scope padding remeasures at 125%');
  await evaluate(`document.querySelector('[data-zoom-reset]').click()`);

  await command('Input.dispatchKeyEvent', {type:'keyDown',key:'Tab',code:'Tab',windowsVirtualKeyCode:9});
  await command('Input.dispatchKeyEvent', {type:'keyUp',key:'Tab',code:'Tab',windowsVirtualKeyCode:9});
  await evaluate(`const parallel=document.querySelector('[data-task=b]');parallel.dataset.relation='parallel';parallel.querySelector('[data-task-detail]').focus()`);
  assert.deepEqual(await evaluate(`(() => {const n=document.querySelector('[data-task=b]');return [n.matches(':focus-within'),getComputedStyle(n).outlineStyle];})()`), [true,'solid'], 'keyboard focus remains distinct from the dashed parallel relation');
  await command('Emulation.setEmulatedMedia',{features:[{name:'forced-colors',value:'active'}]});
  assert.equal(await evaluate(`getComputedStyle(document.querySelector('[data-task=b]')).outlineStyle`), 'solid');
  await command('Emulation.setEmulatedMedia',{features:[]});

  await evaluate(`document.querySelector('#task-search').value='Task c';document.querySelector('#task-search').dispatchEvent(new Event('input'))`);
  await frame();
  assert.equal(await evaluate(`(() => {const svg=document.querySelector('[data-task-canvas]');return svg.viewBox.baseVal.x>=svg.querySelector('foreignObject').x.baseVal.value-12;})()`), true, 'search bounds exclude hidden leading columns');
  await evaluate(`document.querySelector('#task-search').value='';document.querySelector('#task-search').dispatchEvent(new Event('input'))`);

  // Reproduce a delayed owner status temporarily shortening the rendered graph.
  await evaluate(`(async()=>{
    const {graphViewport}=await import('/graph-viewport.js');
    const svg=document.createElementNS('http://www.w3.org/2000/svg','svg');
    const rect=document.createElementNS(svg.namespaceURI,'rect');rect.setAttribute('width',2000);rect.setAttribute('height',1800);svg.append(rect);
    window.resizeState={zoom:1.25,left:100,top:600};window.resizeRect=rect;
    window.resizeViewport=graphViewport(svg,resizeState,()=>{});document.body.append(resizeViewport.root);resizeViewport.restore();
  })()`);
  await frame();
  await evaluate(`resizeRect.setAttribute('height',200);resizeViewport.remeasure()`);
  await frame();
  await evaluate(`resizeRect.setAttribute('height',1800);resizeViewport.remeasure()`);
  await frame();
  assert.deepEqual(await evaluate(`[resizeState.left,resizeState.top]`), [100, 600], 'temporary bounds changes do not overwrite pan');
  await evaluate(`resizeRect.setAttribute('height',200);resizeViewport.remeasure()`);
  await frame();
  const zoomed = await evaluate(`resizeViewport.root.querySelector('[data-zoom-in]').click();[resizeState.left,resizeState.top,resizeState.zoom]`);
  await evaluate(`resizeRect.setAttribute('height',1800);resizeViewport.remeasure()`);
  await frame();
  assert.deepEqual(await evaluate(`[resizeState.left,resizeState.top,resizeState.zoom]`), zoomed, 'remeasure preserves explicit pan and zoom');
  await evaluate(`resizeViewport.dispose();resizeViewport.root.remove();delete window.resizeState;delete window.resizeRect;delete window.resizeViewport`);
  console.log('PASS: isolated scope border resize, parallel keyboard focus, filtered bounds, delayed-height pan restoration');
}
