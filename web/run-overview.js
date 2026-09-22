// Read-only aggregation keeps each Studio cursor and request bound to its Run.
import { loadLogBatch } from './run-log-batch.js';
import { stageLabel } from './task-graph-model.js';
export const ALL_RUNS = '@all';

export class RunOverview {
  constructor(owner) {
    this.owner = owner;
    this.pages = new Map();
    this.logs = new Map();
    this.agentID = ALL_RUNS;
  }
  get selected() { return this.owner.selected; }
  get agent() {
    const runs = new Map(this.owner.runs.map(run => [run.Run, run]));
    const pages = [...this.pages.values()].filter(page => {
      const run = runs.get(page.Manifest.NodeRun);
      return run && this.owner.matches(run);
    });
    const events = pages.flatMap(page => page.Events.map(event => ({ ...event, Executor: page.Executor,
      Section: `${this.owner.label(runs.get(page.Manifest.NodeRun))} · ${stageLabel(runs.get(page.Manifest.NodeRun).Stage)} · 노드 재시도 ${runs.get(page.Manifest.NodeRun).Ordinal}` })));
    events.sort((a, b) => (a.RecordedAt || '').localeCompare(b.RecordedAt || '') || a.Run.localeCompare(b.Run) || a.Sequence - b.Sequence);
    return { Events: events, More: pages.some(page => page.More) };
  }
  async moreEvents() {
    const owner = this.owner, generation = owner.generation;
    if (this.loading || owner.loading || !owner.projection || Date.now() - (this.loadedAt || 0) < 800) return;
    this.loading = true; this.error = '';
    try {
      if (owner.projection?.Studio?.Status !== 'ok') throw Error('에이전트 기록 조회 실패');
      const agents = (owner.projection.Studio.Data.Runs || []).filter(agent =>
        agent.Goal === owner.goal && agent.Task === owner.task && owner.runs.some(run => run.Run === agent.NodeRun && run.Node === agent.Node));
      await loadLogBatch(owner, agents, this.pages, this.logs, () => generation === owner.generation, () => owner.changed());
      if (generation === owner.generation) this.loadedAt = Date.now();
    } catch (error) { if (generation === owner.generation) this.error = error.message; }
    finally {
      this.loading = false;
      if (generation === owner.generation) { owner.error = this.error; owner.changed(); }
    }
  }
}
