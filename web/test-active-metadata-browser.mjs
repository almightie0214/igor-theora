import assert from 'node:assert/strict';

export async function testActiveMetadataBrowser(input, {evaluate, wait}) {
  await evaluate(`(() => {
    const original=window.fetch.bind(window);
    window.activityReads=[];window.pendingReads=0;
    window.fetch=async (...args)=> {
      const route=String(args[0]);
      if(!route.endsWith('/query'))return original(...args);
      pendingReads++;
      try {
        const response=await original(...args), body=await response.clone().text();
        const revision=route==='/api/execution/query'&&response.ok?JSON.stringify(JSON.parse(body)?.Cursor?.Revisions):'';
        activityReads.push({route,status:response.status,bytes:new TextEncoder().encode(body).length,body,revision});
        return response;
      } finally {pendingReads--;}
    };
  })()`);
  await evaluate(`document.querySelector('#task-bearer').value=${JSON.stringify(input.token)};document.querySelector('[data-connect]').requestSubmit()`);
  await wait('activityReads.some(r=>r.route==="/api/studio/accounts/query") && pendingReads===0');
  await evaluate(`document.querySelector('[data-task=A] [data-task-detail]').click();document.querySelector('#run-tab-1').click()`);
  await wait('pendingReads===0 && !!document.querySelector("[data-run-status]")');
  const pause=ms=>new Promise(r=>setTimeout(r,ms));
  await pause(500); await wait('pendingReads===0');
  assert.equal(await evaluate('activityReads.every(r=>r.status===200)'),true,'all configured projections succeed');
  const result={};
  for(const kind of ['idle','lease','tool','read_error','session','settle','account']) {
    if(kind==='account') {
      await evaluate(`document.querySelector('[data-page=settings]').click();document.querySelector('[data-settings-tab=accounts]').click()`);
      await wait('document.querySelector("#account-choice").textContent.includes("initial") && pendingReads===0');
      await pause(250);
    }
    await evaluate('activityReads=[]');
    const iterations=['read_error','settle'].includes(kind)?1:12;
    for(let index=0;index<iterations;index++) {
      if(kind!=='idle') {
        const outcome=await evaluate(`(async()=>{
          const r=await fetch('/api/test/activity',{method:'POST',headers:{'Content-Type':'application/json',Authorization:'Bearer '+${JSON.stringify(input.token)}},body:JSON.stringify({Project:'project',Kind:${JSON.stringify(kind)},Index:${index}})});
          const body=await r.json();return {status:r.status,tool:body.Status,error:body.Error};
        })()`);
        assert.equal(outcome.status,200,kind+JSON.stringify(outcome));
        if(kind==='tool'||kind==='read_error')assert.equal(outcome.tool,kind==='tool'?'succeeded':'failed');
      }
      // Separate real commits: this measures sustained activity, not a single burst.
      await pause(250); await wait('pendingReads===0');
      if(kind==='account')await wait(`document.querySelector('#account-choice').textContent.includes('account-${index}')`);
      if(kind==='session')await wait(`activityReads.some(r=>r.route==='/api/development/query'&&JSON.parse(r.body).Reason==='active-phase-${index}')`);
    }
    await pause(250);
    assert.equal(await evaluate('activityReads.every(r=>r.status===200)'),true,kind+' queries must succeed');
    if(kind==='settle') await wait(`document.querySelector('[data-task=A]').dataset.state==='completed'`);
    result[kind]=await evaluate(`Object.fromEntries([...new Set(activityReads.map(r=>r.route))].sort().map(route=>{
      const rows=activityReads.filter(r=>r.route===route);
      return [route,{count:rows.length,bytes:rows.reduce((n,r)=>n+r.bytes,0),distinct:new Set(rows.map(r=>r.body)).size,revisions:new Set(rows.map(r=>r.revision)).size}];
    }))`);
  }
  assert.deepEqual(result.idle,{},'reads cannot sustain themselves without owner writes');
  if(!input.baseline) {
    assert.deepEqual(result.lease,{},'private claim renewals must not requery UI metadata');
    assert.deepEqual(result.tool,{},'successful workspace reads must not requery unchanged metadata');
    assert.equal(result.session['/api/flow/tasks/query'],undefined,'session observation does not change task definitions');
    assert.equal(result.session['/api/studio/accounts/query'],undefined,'session observation does not change accounts');
    assert.deepEqual(Object.keys(result.account),['/api/studio/accounts/query']);
    assert.deepEqual(Object.keys(result.session),['/api/development/query'],'session-only changes have no execution projection dependencies');
  }
  for(const phase of ['read_error','settle']) assert.ok(result[phase]['/api/execution/control/query']?.count>0,phase+' refreshes controls');
  assert.equal(result.session['/api/development/query'].count,12,'configured session endpoint follows every observation');
  assert.ok(result.settle['/api/flow/tasks/query']?.count>0,'settlement refreshes task lifecycle');
  assert.equal(result.account['/api/studio/accounts/query'].count,input.baseline?24:12,'visible account settings and summary share each rename snapshot');
  return result;
}
