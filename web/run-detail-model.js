import { recoveryStore } from './recovery-store.js';
import { ALL_RUNS, RunOverview } from './run-overview.js';
import { ownerProjectionStatus } from './projection-status.js';

export class RunDetailController {
  constructor(project, goal, task, graph, api, changed = () => {}) {
    Object.assign(this, { project, goal, task, graph, api, changed, runs: [], selected: ALL_RUNS, error: '', generation: 0 });
    this.overview = new RunOverview(this);
    this.recovery = recoveryStore('run-selection', JSON.stringify([project, goal, task]));
    try { const saved = this.recovery.read(); if (saved?.selected === ALL_RUNS || /^attempt:[1-9]\d*$/.test(saved?.selected)) this.selected = saved.selected; } catch {}
  }
  dispose() { this.generation++; }
  get attempts() { return [...new Set(this.runs.map(run => run.Ordinal))].sort((a, b) => a - b); }
  select(id) {
    if (id !== ALL_RUNS && !this.attempts.some(attempt => id === `attempt:${attempt}`)) return;
    this.selected = id;
    try { this.recovery.write({ selected: id }); } catch {}
    // This is a local filter. In-flight task-wide reads retain their generation.
    this.changed();
  }
  async refresh(background = false) {
    if (this.loading || this.overview.loading) return;
    const generation = ++this.generation;
    this.loading = true; this.backgroundLoading = background; this.error = ''; this.changed();
    try {
	  const next = await this.api('/api/execution/query', { Project: this.project, Goal: this.goal, Limit: 100, Cursor: this.projection?.Cursor });
	  if (generation !== this.generation) return;
	  this.projection = next;
	  if (next.Flow?.Status !== 'ok') throw Error(ownerProjectionStatus('Flow', next.Flow) || 'Flow 조회 실패');
	  const bundle = next.Flow?.Data?.Runtime?.Snapshot?.Bundle;
	  if (bundle?.Project !== this.project || bundle.ID !== this.goal || bundle.Graph.ID !== this.graph.ID || bundle.Graph.Revision !== this.graph.Revision) throw Error('Flow Graph revision 불일치 · 목록을 새로고침하세요.');
      this.runs = (next.Flow.Data.Runs || []).filter(run => run.Task === this.task);
    } catch (error) { if (generation === this.generation) this.error = error.message; }
    finally { if (generation === this.generation) { this.loading = false; this.changed(); } }
    if (generation === this.generation && !this.error) await this.overview.moreEvents();
  }
}
