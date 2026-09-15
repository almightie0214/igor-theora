// Read-only aggregation keeps each Studio cursor and request bound to its Run.
export const ALL_RUNS = '@all';

export class RunOverview {
  constructor(owner) {
    this.owner = owner;
    this.pages = new Map();
    this.agentID = ALL_RUNS;
  }
  get selected() { return this.owner.selected; }
  get agent() {
    const pages = [...this.pages.values()];
    const events = pages.flatMap(page => page.Events.map(event => ({ ...event, Executor: page.Executor })));
    events.sort((a, b) => (a.RecordedAt || '').localeCompare(b.RecordedAt || '') || a.Run.localeCompare(b.Run) || a.Sequence - b.Sequence);
    return { Events: events, More: pages.some(page => page.More) };
  }
  async moreEvents() {
    const owner = this.owner, generation = owner.generation;
    if (this.loading || owner.loading || owner.selected !== ALL_RUNS) return;
    this.loading = true; this.error = '';
    try {
      if (owner.projection?.Studio?.Status !== 'ok') throw Error('에이전트 기록 조회 실패');
      const agents = (owner.projection.Studio.Data.Runs || []).filter(agent =>
        agent.Goal === owner.goal && agent.Task === owner.task && owner.runs.some(run => run.Run === agent.NodeRun && run.Node === agent.Node));
      for (const agent of agents) {
        const prior = this.pages.get(agent.ID);
        const data = await owner.api('/api/run/agent/query', { Project: owner.project, Goal: owner.goal, Run: agent.NodeRun, Agent: agent.ID, Limit: 100, After: prior?.Next || 0 });
        if (generation !== owner.generation) return;
        const manifest = data.Manifest;
        if (!manifest || ['ID', 'NodeRun', 'Goal', 'Task', 'Node'].some(key => manifest[key] !== agent[key]) || (data.Events || []).some(event => event.Run !== agent.ID)) throw Error('AgentRun identity 불일치');
        const events = new Map((prior?.Events || []).map(event => [event.Sequence, event]));
        for (const event of data.Events || []) events.set(event.Sequence, event);
        this.pages.set(agent.ID, { ...data, Events: [...events.values()], binding: agent });
      }
    } catch (error) { if (generation === owner.generation) this.error = error.message; }
    finally {
      this.loading = false;
      if (generation === owner.generation) { owner.error = this.error; owner.changed(); }
    }
  }
  async openLog(dispatch, background, agentID) {
    const owner = this.owner, generation = owner.generation;
    const agent = this.pages.get(agentID)?.binding;
    if (!agent || owner.selected !== ALL_RUNS) return;
    this.log = null; this.loading = true; this.error = '';
    try {
      const data = await owner.api('/api/run/log/query', { Project: owner.project, Goal: owner.goal, Run: agent.NodeRun, Agent: agentID, Dispatch: dispatch });
      if (generation !== owner.generation) return;
      if (data.Run !== agentID || data.Dispatch !== dispatch) throw Error('log Run identity 불일치');
      this.log = data;
    } catch (error) { if (generation === owner.generation) this.error = error.message; }
    finally {
      this.loading = false;
      if (generation === owner.generation) { owner.error = this.error; owner.changed(); }
    }
  }
}
