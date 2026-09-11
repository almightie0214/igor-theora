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
    window.resizeTarget=null;
    window.resizeViewport=graphViewport(svg,resizeState,()=>resizeTarget);document.body.append(resizeViewport.root);resizeViewport.restore();
  })()`);
  await frame();
  await evaluate(`resizeRect.setAttribute('height',200);resizeViewport.remeasure()`);
  await frame();
  await evaluate(`resizeRect.setAttribute('height',1800);resizeViewport.remeasure()`);
  await frame();
  assert.equal(await evaluate(`resizeViewport.root.querySelector('.task-graph-scroll').scrollTop`), 600, 'temporary bounds clamping does not overwrite the saved user position');
  await evaluate(`resizeRect.setAttribute('height',200);resizeViewport.remeasure()`);
  await frame();
  const clamped = await evaluate(`resizeViewport.root.querySelector('[data-zoom-in]').click();resizeViewport.root.querySelector('.task-graph-scroll').scrollTop`);
  await evaluate(`resizeRect.setAttribute('height',1800);resizeViewport.remeasure()`);
  await frame();
  assert.equal(await evaluate(`resizeViewport.root.querySelector('.task-graph-scroll').scrollTop`), clamped, 'explicit zoom commits its clamped position instead of retaining a provisional target');
  await evaluate(`resizeState.top=600;resizeRect.setAttribute('height',200);resizeViewport.remeasure()`);
  await frame();
  const selectedPosition = await evaluate(`(() => {
    const scroll=resizeViewport.root.querySelector('.task-graph-scroll');
    // Supply a centered selection to exercise a deliberate zero-distance move.
    resizeTarget={getBoundingClientRect(){const b=scroll.getBoundingClientRect();return {left:b.left+scroll.clientWidth/2,top:b.top+scroll.clientHeight/2,width:0,height:0};},querySelector(){return {focus(){}};}};
    resizeViewport.root.querySelector('[data-zoom-selection]').click();return scroll.scrollTop;
  })()`);
  await evaluate(`resizeRect.setAttribute('height',1800);resizeViewport.remeasure()`);
  await frame();
  assert.equal(await evaluate(`resizeViewport.root.querySelector('.task-graph-scroll').scrollTop`), selectedPosition, 'zero-distance selected-task navigation still commits explicit intent');
  await evaluate(`resizeViewport.dispose();resizeViewport.root.remove();delete window.resizeState;delete window.resizeRect;delete window.resizeViewport;delete window.resizeTarget`);
  console.log('PASS: isolated scope border resize, parallel keyboard focus, filtered bounds, delayed-height scroll restoration');
}
