import assert from 'node:assert/strict';
import { writeFile } from 'node:fs/promises';
import path from 'node:path';

// Reference simulator data is translated to API fixtures only, never runtime code.
export async function testGraphVisual(evaluate, command, scratch, origin) {
  const wait = async expression => {
    for (let i = 0; i < 100; i++) {
      if (await evaluate(expression)) return;
      await new Promise(resolve => setTimeout(resolve, 30));
    }
    assert.fail(expression);
  };
  const captures = new Map();
  const shot = async (name, selector) => {
    if (selector) await evaluate(`document.querySelector('${selector}').scrollIntoView({block:'start',inline:'nearest'})`);
    await evaluate('new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r)))');
    const clip = selector && await evaluate(`(() => { const b=document.querySelector('${selector}').getBoundingClientRect(); return {x:b.x+scrollX,y:b.y+scrollY,width:${selector === ".listarea" || selector === "[data-goals]" ? "b.width" : "1100"},height:${selector === ".listarea" || selector === "[data-goals]" ? 700 : 420},scale:1}; })()`);
    const result = await command('Page.captureScreenshot', clip ? { clip, captureBeyondViewport: true } : { captureBeyondViewport: false });
    await writeFile(path.join(scratch, name + '.png'), Buffer.from(result.data, 'base64'));
    captures.set(name, result.data);
  };
  await command('Emulation.setDeviceMetricsOverride', { width: 1920, height: 1080, deviceScaleFactor: 1, mobile: false });
  const metrics = [];
  for (const count of [14, 28, 'selfhost']) {
    await command('Emulation.setDeviceMetricsOverride', { width: 1920, height: 1080, deviceScaleFactor: 1, mobile: false });
    await command('Page.navigate', { url: origin + '/reference.html' });
    await wait('!!document.querySelector("#dataset-size")');
    await evaluate(`sessionStorage.clear(); s.view='graph'; s.large=${count === 28}; seedTasks(); s.filterGoal='all'; s.inspectOpen=false; s.selected='D'; s.endpoints=new Set(['D']); s.scopeHighlight=false; render()`);
    if (count === 'selfhost') await evaluate(`
      // Self-hosting Task dependency shape: unequal implementation branches,
      // integration joins and explicit long dependencies. No simulator execution.
      s.tasks.find(t=>t.id==='D').title='실행 범위를 고정하고 승인된 작업과 미정산 외부 효과의 재개 조건을 검증합니다';
      s.tasks.find(t=>t.id==='E').title='호출 자원 예약과 계정별 실행 허용량을 확인하고 병렬 작업의 결과를 안전하게 정산합니다';
      s.tasks.find(t=>t.id==='D').deps.push('A');
      s.tasks.find(t=>t.id==='F').deps.push('B');
      s.tasks.find(t=>t.id==='G').deps.push('A');
      s.tasks.find(t=>t.id==='J').deps=['I']; s.tasks.find(t=>t.id==='K').deps=['H','J'];
      render()`);
    const fixture = await evaluate(`({ Project:'p', Goals:s.goals.map(g=>({
      Bundle:{Project:'p',ID:g.id,Key:g.id,Objective:g.title,Graph:{ID:g.id+'-graph',Revision:1},
        Tasks:s.tasks.filter(t=>t.goal===g.id).map(t=>({ID:t.id,Key:t.id,Objective:t.title,Graph:{Nodes:phases.map((ph,i)=>({ID:t.id+'-'+ph,Key:phaseTitle[ph]})),Edges:phases.slice(1).map((ph,i)=>({From:t.id+'-'+phases[i],To:t.id+'-'+ph}))}})),
        Edges:s.tasks.filter(t=>t.goal===g.id).flatMap(t=>t.deps.map(From=>({From,To:t.id,Kind:'requires_success'})))},
      State:'active',Tasks:Object.fromEntries(s.tasks.filter(t=>t.goal===g.id).map(t=>[t.id,done(t)?'succeeded':'pending']))}))})`);
    await writeFile(path.join(scratch, `fixture-${count}.json`), JSON.stringify(fixture, null, 2));
    await shot(`reference-${count}`);
    await shot(`reference-${count}-canvas`, '.canvasbox');
    await command('Emulation.setDeviceMetricsOverride', { width: 1920, height: 1600, deviceScaleFactor: 1, mobile: false });
    await evaluate("s.view='list'; render()");
    await shot(`reference-${count}-list`, '.listarea');
    await command('Emulation.setDeviceMetricsOverride', { width: 1920, height: 1080, deviceScaleFactor: 1, mobile: false });
    await command('Page.navigate', { url: origin });
    await wait('!!document.querySelector("[data-connect]")');
    await evaluate(`window.visualFixture=${JSON.stringify(fixture)};
      window.fetch=async (route,options)=>{
        const body=JSON.parse(options.body), b=visualFixture.Goals.find(g=>g.Bundle.ID===body.Goal)?.Bundle;
        if(route.endsWith('/scope/preview')) return {ok:true,json:async()=>({
          Decision:{Project:'p',Required:[{Ref:{Goal:'g1',Task:'B'},Automatic:true},{Ref:{Goal:'g1',Task:'D'}}],
            Reused:[{Ref:{Goal:'g1',Task:'A'}}],Endpoints:[{Ref:{Goal:'g1',Task:'D'},Mode:'until'}]},
          Selection:body.Selection,Graphs:[],ScopeRevision:0,CandidateDigest:Array(32).fill(1),Change:{Kind:'add'}})};
        const data=route==='/api/flow/tasks/query'?visualFixture:
          route==='/api/flow/runtime/query'?{Snapshot:{Bundle:b},Frontier:{Nodes:{}},Nodes:{}}:{};
        return {ok:true,json:async()=>data};
      };
      document.querySelector('#task-project').value='p'; document.querySelector('#task-bearer').value='fixture';
      document.querySelector('[data-connect]').requestSubmit()`);
    await wait(`document.querySelectorAll('[data-task]').length===${count === 'selfhost' ? 14 : count}`);
    await evaluate(`document.querySelector('[data-task=D] [data-endpoint-check]').click();document.querySelector('[data-task=D] [data-task-detail]').click();document.querySelector('[data-close-detail]').click()`);
    if (!process.env.GRAPH_BASELINE) {
      await evaluate('new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(r)))');
      metrics.push({ dataset: count, ...await inspectGraph(evaluate) });
    }
    await shot(`actual-${count}`);
    await shot(`actual-${count}-canvas`, '.task-graph-scroll');
    await command('Emulation.setDeviceMetricsOverride', { width: 1920, height: 1600, deviceScaleFactor: 1, mobile: false });
    await evaluate(`document.querySelector('[data-mode=list]').click(); for(const id of ['B','C']) document.querySelector('[data-task='+id+'] [data-task-expand]').click()`);
    assert.equal(await evaluate('document.querySelectorAll(".task-row").length'), count === 28 ? 28 : 14);
    assert.equal(await evaluate('document.querySelectorAll(".task-list-table .graph-card").length'), 0);
    await shot(`actual-${count}-list`, '[data-goals]');
    await evaluate(`document.querySelector('[data-mode=graph]').click()`);
    if (!process.env.GRAPH_BASELINE) {
      await evaluate(`document.querySelector('[data-scope-preview]').click()`);
      await wait(`document.querySelector('[data-task=B]').dataset.scopeMembership==='자동 선행'`);
      await evaluate('new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(r)))');
      metrics.push({dataset:count,scope:'preview',...await inspectGraph(evaluate)});
      assert.ok(await evaluate(`document.querySelectorAll('.task-edge[data-scope=included]').length>0`));
      // Expanded preview evidence occupies vertical space. Capture its graph in
      // a taller viewport, and verify the crop is not hidden by an outer scroller.
      await command('Emulation.setDeviceMetricsOverride', { width: 1920, height: 1600, deviceScaleFactor: 1, mobile: false });
      await evaluate(`document.querySelector('.task-graph-scroll').scrollIntoView({block:'start'})`);
      await evaluate('new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(r)))');
      const visible = await evaluate(`(() => {const c=document.querySelector('.task-graph-scroll').getBoundingClientRect(),p=document.querySelector('[data-goals]').getBoundingClientRect();return [c.top,p.top,c.top+420,p.bottom];})()`);
      assert.ok(visible[0]>=visible[1]-1&&visible[2]<=visible[3]+1, 'scope capture is visible inside its outer scroll area: '+visible);
      await evaluate(`document.querySelector('.task-graph-scroll').scrollTo(0,0)`);
      await shot(`actual-${count}-scope`, '.task-graph-scroll');
    }
  }
  await writeFile(path.join(scratch, 'graph-geometry.json'), JSON.stringify(metrics, null, 2));
  // A single side-by-side image per dataset can be embedded directly in the PR.
  for (const count of [14, 28, 'selfhost']) for (const surface of ['canvas','list']) {
    await evaluate('window.previousComparison=true');
    await command('Page.navigate', { url: 'about:blank' });
    await wait('location.href==="about:blank" && !window.previousComparison');
    await command('Emulation.setDeviceMetricsOverride', { width: 2200, height: surface === 'list' ? 734 : 454, deviceScaleFactor: 1, mobile: false });
    await evaluate(`document.body.style.margin='0';document.body.innerHTML=${JSON.stringify(`<div style="display:flex;font:14px sans-serif;background:#fff">${['reference','actual'].map(kind=>`<div><div style="height:34px;line-height:34px;padding-left:16px">${kind === 'reference' ? 'Mockup reference' : 'Implementation'} · ${count} · 100%</div><img style="object-fit:contain;object-position:top left" width="1100" height="${surface === 'list' ? 700 : 420}" src="data:image/png;base64,${captures.get(`${kind}-${count}-${surface}`)}"></div>`).join('')}</div>`)}; Promise.all([...document.images].map(i=>i.decode()))`);
    await shot(`comparison-${count}-${surface}`);
  }
  console.log('PASS: identical reference/API datasets, long titles and edges, multi-Goal geometry, arrow markers; comparison captures');
}

async function inspectGraph(evaluate) {
  const result = await evaluate(`(() => {
    const canvases=[...document.querySelectorAll('[data-task-canvas]')];
    let crossing=0,overlap=0,clipped=0,missingArrow=0,curves=0;
    for(const svg of canvases) {
      const boxes=[...svg.querySelectorAll('foreignObject')].map(n=>n.getBBox());
      for(const [i,a] of boxes.entries()) for(const b of boxes.slice(i+1))
        if(a.x<b.x+b.width&&a.x+a.width>b.x&&a.y<b.y+b.height&&a.y+a.height>b.y) overlap++;
      for(const card of svg.querySelectorAll('.graph-card')) {
        const box=card.parentElement.getBBox();
        if(card.scrollHeight>box.height+1||card.scrollWidth>box.width+1) clipped++;
      }
      for(const line of svg.querySelectorAll('.task-edge')) {
        if(!line.getAttribute('marker-end')||!document.getElementById(line.getAttribute('marker-end').slice(5,-1))) missingArrow++;
        if(/[CQ]/.test(line.getAttribute('d'))) curves++;
        for(let d=1;d<line.getTotalLength();d+=2) {
          const p=line.getPointAtLength(d);
          if(boxes.some(b=>p.x>b.x+1&&p.x<b.x+b.width-1&&p.y>b.y+1&&p.y<b.y+b.height-1)){crossing++;break;}
        }
      }
    }
    return {crossing,overlap,clipped,missingArrow,curves,goals:canvases.length,
      visibleRawEdges:document.querySelector('[data-goals]').innerText.includes('requires_success'),
      zoom:[...document.querySelectorAll('[data-zoom-level]')].map(n=>n.textContent)};
  })()`);
  assert.equal(result.crossing, 0, 'edges avoid card interiors');
  assert.equal(result.overlap, 0, 'cards do not overlap');
  assert.equal(result.clipped, 0, 'full wrapped titles and statuses fit cards');
  assert.equal(result.missingArrow, 0, 'every edge resolves its own Goal marker');
  assert.equal(result.visibleRawEdges, false);
  assert.ok(result.curves > 0);
  assert.ok(result.zoom.every(z=>z==='100%'), 'no automatic shrinking');
  return result;
}
