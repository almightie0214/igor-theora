// Test-only host pause through the real owner API.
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
