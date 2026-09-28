// Test-only setup for existing backend acceptance journeys. The product no
// longer presents a policy editor or a separate admission-pause button.
// These helpers call the real owner API; they never intercept its transport.
export async function queryPolicyFixture(evaluate, input) {
  return evaluate(`(async()=>{
    const {createAPI}=await import('/tasks-model.js');
    const api=createAPI(${JSON.stringify(input.token)}), Project=${JSON.stringify(input.project || 'project')};
    return api('/api/flow/policy/query',{Project});
  })()`);
}
export async function preparePolicyFixture(evaluate, input) {
  return evaluate(`(async()=>{
    const {createAPI}=await import('/tasks-model.js');
    const api=createAPI(${JSON.stringify(input.token)}), Project=${JSON.stringify(input.project || 'project')};
    const current=await api('/api/flow/policy/query',{Project});
    const context=await api('/api/settings/query',{Project});
    const payload={Project,CommandID:crypto.randomUUID(),ExpectedRevision:current.Revision,Limits:current.Revision?current.Limits:context.Defaults,Reason:'explicit backend acceptance fixture policy'};
    const receipt=await api('/api/flow/policy',payload);
    return {payload,receipt};
  })()`);
}
export async function pauseAdmissionFixture(evaluate, input) {
  return evaluate(`(async()=>{
    const {createAPI}=await import('/tasks-model.js');
    const api=createAPI(${JSON.stringify(input.token)}), Project=${JSON.stringify(input.project || 'project')};
    const snapshot=await api('/api/execution/control/query',{Project});
    const Command={Project,CommandID:crypto.randomUUID(),ExpectedRevision:snapshot.Pause.Revision,ExpectedScopeRevision:snapshot.ScopeRevision,Paused:true,Reason:'explicit host-pause acceptance fixture'};
    const Receipt=await api('/api/flow/control',Command);
    window.dispatchEvent(new Event('theora-owner-change'));
    return {Command,Receipt};
  })()`);
}
