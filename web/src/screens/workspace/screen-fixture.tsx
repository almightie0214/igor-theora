import { act, render } from '@testing-library/react';
import type { ReactNode } from 'react';
import styles from './layout.css?raw';
import { readFixture } from './test-harness';
import { WorkspaceScreen } from './WorkspaceScreen';
import { Shell } from '../../shell/Shell';
import type { DesignDetail } from './details';
import type { TaskRow } from '../detail/useTaskDetail';
import type { Row } from '../../data';
import { deferred, Requests } from '../../data/test-helpers';
import { applyLanguage } from '../../app/language';

export const task = (id = 't', goal = 'g', project = 'A'): TaskRow => ({ id, goal, project, title: `${project} ${goal} ${id}`,
  seq: id === 't' ? 1 : 2, status: 'running', stage: 'implement', execution: { generation: 1, selected: true, active: true },
  human_questions: [], pending_inputs: [] });
export const head = (id = 'g', project = 'A'): Row => ({ id, seq: id === 'g' ? 1 : 2, title: `${project} ${id}`, status: 'running', done: 0, total: 2 });
export function screenFixture(settings: Record<string, unknown> = { roles: {}, models: {} }) {
  applyLanguage({ langCode: 'ko', languages: [], t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, index: string) => String(args[Number(index)])) });
  const writes = new Requests(), logs = new Requests(), calls: { path: string; init: RequestInit }[] = [];
  const detailGates: ReturnType<typeof deferred<Response>>[] = [];
  const chatDetails: Record<string, DesignDetail | null> = {};
  const details: Record<string, DesignDetail> = {
    A: { chat: { id: 8, project: 'A', title: 'A conversation', goal: 'g' }, drafts: [], turns: [] },
    B: { chat: { id: 8, project: 'B', title: 'B conversation', goal: 'g' }, drafts: [], turns: [] },
  };
  let chats = Object.values(details).map(detail => detail.chat);
  const goals: Record<string, Row> = { 'A/g': head(), 'A/h': head('h'), 'B/g': head('g', 'B') };
  const tasks: Record<string, TaskRow[]> = { 'A/g': [task(), task('u')], 'A/h': [task('v', 'h')], 'B/g': [task('t', 'g', 'B')] };
  const f = readFixture(async (path, init) => {
    calls.push({ path, init });
    if (init.method === 'POST') return writes.fetch(path, init);
    if (path === '/api/settings') return Response.json(settings);
    const url = new URL(path, 'http://fixture'), project = url.searchParams.get('project') || 'A';
    if (url.pathname.startsWith('/api/log/') || url.pathname === '/api/design/log') return logs.fetch(path, init);
    if (path === '/api/design') return Response.json({ chats, projects: [{ id: 'A' }, { id: 'B' }] });
    if (url.pathname.startsWith('/api/design/')) {
      const gate = detailGates.shift();
      if (gate) return gate.promise;
      const key = `${project}/${url.pathname.slice('/api/design/'.length)}`;
      if (Object.prototype.hasOwnProperty.call(chatDetails, key)) {
        const entry = chatDetails[key];
        return entry ? Response.json(entry) : Response.json({ error: 'chat not found' }, { status: 404 });
      }
      return Response.json(details[project]);
    }
    const goal = url.pathname.replace('/api/goal/', ''), key = `${project}/${goal}`;
    if (url.pathname.startsWith('/api/goal/')) return Response.json({ ...goals[key], project, tasks: tasks[key], design: 'Goal design', spec: '' });
    throw new Error(`unexpected read: ${path}`);
  });
  f.seed('A', { goals: [goals['A/g'], goals['A/h']], tasks: [...tasks['A/g'], ...tasks['A/h']], execution: { available: true, generation: 1 } });
  f.seed('B', { goals: [goals['B/g']], tasks: tasks['B/g'], execution: { available: true, generation: 1 } });
  function mount(children: ReactNode = <Shell><WorkspaceScreen /></Shell>) {
    const mounted = render(<f.SummaryWrapper><style>{styles}</style>{children}</f.SummaryWrapper>);
    act(() => window.dispatchEvent(new Event('resize')));
    return mounted;
  }
  const holdDetail = () => { const gate = deferred<Response>(); detailGates.push(gate); return gate; };
  return { ...f, mount, calls, writes, logs, details, chatDetails, goals, tasks, holdDetail, setChats: (next: typeof chats) => { chats = next; } };
}
