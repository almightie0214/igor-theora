import { recoveryStore } from './recovery-store.js';
import { stageLabel, nodeStage } from './task-graph-model.js';
import { runStatus, runDiagnostics } from './task-graph-model.js';
import { ALL_RUNS, RunOverview } from './run-overview.js';

export function runLabel(run, projection) {
  const current = projection?.Flow?.Status === 'ok' && projection.Flow.Data?.Runtime?.Nodes?.[run.Node]?.LatestRun === run.Run;
  const tasks = projection?.Flow?.Data?.Runtime?.Snapshot?.Bundle?.Tasks || [];
  const task = tasks.find(t => t.ID === run.Task);
  const stage = task?.Graph?.Nodes?.find(n => n.ID === run.Node);
  return `${current ? (run.State === 'running' ? '현재 실행' : '이 단계의 최신 시도') : '과거 시도'} · ${stageLabel(nodeStage(task?.Graph, stage))} · ${run.Ordinal}번째 시도 · ${runStatus(run, run.Result, runDiagnostics(run, projection?.Studio, projection?.Flow?.Data?.Runtime?.Snapshot?.Bundle?.ID))}`;
}

// Every asynchronous detail response is fenced by selection generation. Historical
// selection is stable across refresh; no response can silently select a new Run.
export class RunDetailController {
  constructor(project, goal, task, graph, api, changed = () => {}) {
    Object.assign(this, { project, goal, task, graph, api, changed, runs: [], agents: [], selected: '', agentID: '', error: '', generation: 0 });
    this.overview = new RunOverview(this);
    this.recovery = recoveryStore('run-selection', JSON.stringify([project,goal,task]));
    try { const saved = this.recovery.read(); if (saved) { this.selected = saved.selected || ''; this.agentID = saved.agentID || ''; } } catch {}
  }
  persistSelection() { try { this.recovery.write({ selected:this.selected, agentID:this.agentID }); } catch {} }
  dispose() { this.generation++; }
  query(route, extra = {}) { return this.api(route, { Project: this.project, Goal: this.goal, Run: this.selected, Agent: this.agentID, Limit: 100, ...extra }); }
  async refresh(background = false) {
    const version = ++this.generation;
    this.loading = true; this.backgroundLoading = background; this.error = '';
    if (!background) this.detail = this.agent = this.log = this.checkpoints = null;
    this.changed();
    try {
      const next = await this.api('/api/execution/query', { Project: this.project, Goal: this.goal, Limit: 100, Cursor: this.projection?.Cursor });
      if (version !== this.generation) return;
      const bundle = next.Flow?.Data?.Runtime?.Snapshot?.Bundle;
      if (next.Flow?.Status !== 'ok' || bundle?.Project !== this.project || bundle.ID !== this.goal || bundle.Graph.ID !== this.graph.ID || bundle.Graph.Revision !== this.graph.Revision) throw Error('Flow 조회 실패 또는 Graph revision 불일치 · 목록을 새로고침하세요.');
      this.projection = next;
      this.runs = (next.Flow.Data.Runs || []).filter(run => run.Task === this.task);
      this.loading = false;
      if (!this.selected) {
        const latest = this.runs.filter(run => next.Flow.Data.Runtime.Nodes?.[run.Node]?.LatestRun === run.Run);
        const waiting = latest.find(run => ['parked', 'retry_wait', 'active'].includes(next.Flow.Data.Runtime.Frontier?.Nodes?.[run.Node]?.State));
        this.selected = (latest.find(run => run.State === 'running') || waiting || latest.find(run => run.State === 'suspended') || latest.at(-1) || this.runs.at(-1))?.Run || '';
      }
      const selected = this.runs.find(run => run.Run === this.selected);
      if (this.selected === ALL_RUNS) { this.agents = []; this.changed(); return; }
      if (background && selected && this.detail && this.agent && next.Studio?.Status === 'ok') {
        this.agents = (next.Studio.Data.Runs || []).filter(a => a.NodeRun === selected.Run && a.Goal === this.goal && a.Task === this.task && a.Node === selected.Node);
        if (!this.agents.some(a => a.ID === this.agentID)) await this.select(this.selected);
      }
      else if (selected) await this.select(this.selected);
      else { this.agents = []; this.error = this.selected ? '선택한 실행이 이번 조회에 없습니다. 이력을 새로고침하거나 다른 시도를 선택하세요.' : ''; }
    } catch (error) { if (version === this.generation) { this.error = error.message; if (!background) this.agents = []; } }
    finally { if (version === this.generation) { this.loading = false; this.changed(); } }
  }
  async select(id) {
    if (id === ALL_RUNS) {
      this.generation++; this.selected = id; this.agentID = ''; this.agents = [];
      this.detail = this.agent = this.log = null; this.loading = false; this.error = '';
      this.persistSelection(); this.changed(); return;
    }
    const run = this.runs.find(run => run.Run === id);
    if (!run) return;
    const version = ++this.generation;
    const priorAgent = this.selected === id ? this.agentID : '';
    this.selected = id; this.agentID = priorAgent; this.persistSelection(); this.detail = this.agent = this.log = this.checkpoints = null;
    this.error = ''; this.loading = true; this.backgroundLoading = false;
    const studio = this.projection.Studio;
    this.agents = studio?.Status === 'ok' ? (studio.Data.Runs || []).filter(a => a.NodeRun === id && a.Goal === this.goal && a.Task === this.task && a.Node === run.Node) : [];
    this.changed();
    try {
      const detail = await this.query('/api/run/query');
      if (version !== this.generation) return;
      if (detail.Project !== this.project || detail.Goal !== this.goal || detail.Run?.Run !== id || ['Task', 'Node', 'Graph', 'Revision', 'Ordinal'].some(key => detail.Run[key] !== run[key])) throw Error('Run evidence identity 불일치');
      this.detail = detail;
    } catch (error) { if (version === this.generation) this.error = error.message; }
    finally { if (version === this.generation) { this.loading = false; this.changed(); } }
    if (version === this.generation && this.detail) {
      const agent = priorAgent || this.agents.at(-1)?.ID;
      if (agent) await this.selectAgent(agent);
    }
  }
  async selectAgent(id) {
    if (!this.agents.some(a => a.ID === id)) return;
    this.generation++; this.agentID = id; this.agent = this.log = this.checkpoints = null; this.loading = false;
    this.persistSelection();
    await this.moreEvents();
  }
  async load(kind, route, extra, accept, background = false) {
    if (this.loading || !this.agentID) return;
    const version = this.generation;
    this.loading = true; this.backgroundLoading = background; this.error = ''; this.changed();
    try {
      const data = await this.query(route, extra);
      if (version !== this.generation) return;
      this[kind] = accept(data);
    } catch (error) { if (version === this.generation) this.error = `상세 조회 실패 · ${error.message} · 다시 조회하세요.`; }
    finally { if (version === this.generation) { this.loading = false; this.changed(); } }
  }
  moreEvents(background = false) {
    return this.load('agent', '/api/run/agent/query', { After: this.agent?.Next || 0 }, data => {
      const m = data.Manifest;
      if (m?.ID !== this.agentID || m.NodeRun !== this.selected || m.Goal !== this.goal || m.Task !== this.task || m.Node !== this.detail.Run.Node || (data.Events || []).some(e => e.Run !== this.agentID)) throw Error('AgentRun identity 불일치');
      const events = new Map((this.agent?.Events || []).map(e => [e.Sequence, e]));
      for (const e of data.Events || []) events.set(e.Sequence, e);
      return { ...data, Events: [...events.values()] };
    }, background);
  }
  checkpointsPage(reset = false) {
    if (reset) this.checkpoints = null;
    return this.load('checkpoints', '/api/run/checkpoints/query', { Step: this.checkpoints?.Next ?? null }, data => {
      if (data.Run !== this.agentID) throw Error('checkpoint Run identity 불일치');
      const entries = new Map((this.checkpoints?.Entries || []).map(e => [e.Step, e]));
      for (const e of data.Entries || []) entries.set(e.Step, e);
      return { ...data, Entries: [...entries.values()] };
    });
  }
  openLog(dispatch, background = false) {
    this.log = null;
    return this.load('log', '/api/run/log/query', { Dispatch: dispatch }, data => {
      if (data.Run !== this.agentID || data.Dispatch !== dispatch) throw Error('log Run identity 불일치');
      return data;
    }, background);
  }
}
