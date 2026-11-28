import { createContext } from 'react';
import { t } from '../../app/language';

export type MarkdownProject = { id: string; name: string; current?: boolean };
export type MarkdownLinks = {
  projects?: readonly MarkdownProject[];
  onGoal?: (goal: string, source: string) => void;
};
export type MarkdownContext = MarkdownLinks & {
  project?: string; scope?: string;
};
export const MarkdownLinksContext = createContext<MarkdownLinks>({});
type Place = { href: string; name: string; scoped?: boolean; task?: boolean; goal?: string };
function placeRoute(path: string): Place | undefined {
  const plain: Record<string, string> = {
    design: t('대화'), tasks: t('Task 보드'), done: t('작업 이력'), projects: t('프로젝트'),
    usage: t('사용량'), compare: t('비교'), settings: t('설정'),
  };
  if (Object.hasOwn(plain, path)) return { href: '/' + path, name: plain[path], scoped: ['tasks', 'done'].includes(path) };
  const chat = /^design\/([1-9]\d*)$/.exec(path);
  if (chat) return { href: '/' + path, name: t('대화 {0}', chat[1]), scoped: true };
  const goalId = 'G-[1-9]\\d*', taskId = 'T-[1-9]\\d*';
  const task = new RegExp('^task/(' + goalId + ')/(' + taskId + ')$').exec(path);
  if (task) return { href: '/' + path, name: 'Task ' + task[2], scoped: true, task: true };
  const goal = new RegExp('^goal/(' + goalId + ')$').exec(path);
  if (goal) return { href: '/projects', name: 'Goal ' + goal[1], scoped: true, goal: goal[1] };
  const report = new RegExp('^compare/report/(' + goalId + ')$').exec(path);
  if (report) return { href: '/' + path, name: t('비교 {0}', report[1]) };
  const tabs: Record<string, string> = {
    accounts: t('Provider 계정'), roles: t('Role·모델'), execution: t('실행 설정'), mcp: 'MCP',
    chat: t('대화'), notify: t('알림'), theme: t('테마'), gestures: t('마우스 제스처'),
  };
  const tab = /^settings\/([^/]+)$/.exec(path)?.[1];
  if (tab && Object.hasOwn(tabs, tab)) return { href: '/' + path, name: t('설정 · {0}', tabs[tab]) };
}
function placeQuery(raw: string, place: Place): Map<string, string> | undefined {
  const query = new Map<string, string>();
  try {
    for (const field of raw ? raw.split('&') : []) {
      const pair = /^([^=]+)=([^=]*)$/.exec(field);
      if (!pair) return;
      const key = decodeURIComponent(pair[1]), value = decodeURIComponent(pair[2]);
      if (query.has(key) || !value || !(key === 'project' && place.scoped || key === 'run' && place.task)) return;
      query.set(key, value);
    }
    return query;
  } catch { return; }
}
export function markdownPlace(url: string, context: MarkdownContext = {}) {
  const parsed = /^theora:\/\/([A-Za-z0-9/-]+)(?:\?([A-Za-z0-9/?=&%._~-]+))?$/.exec(url);
  if (!parsed) return;
  const place = placeRoute(parsed[1]);
  if (!place) return;
  const query = placeQuery(parsed[2] ?? '', place);
  if (!query) return;
  return scopedPlace(place, parsed[1], query, context);
}
function scopedPlace(place: Place, path: string, query: Map<string, string>, context: MarkdownContext) {
  const projects = context.projects ?? [], origin = context.project || projects.find(item => item.current)?.id || '';
  const project = query.get('project');
  const target = project ? projects.find(item => item.name.toLowerCase() === project.toLowerCase()) : undefined;
  if (project && !target) return;
  const source = target?.id || origin;
  return placeAddress(place, path, query, source, target && source !== origin ? target.name + ' ' : '');
}
function placeAddress(place: Place, path: string, query: Map<string, string>, source: string, prefix: string) {
  const params = new URLSearchParams();
  if (place.scoped && source && !place.goal) params.set(['tasks', 'done'].includes(path) ? 'project' : 'source', source);
  const run = query.get('run');
  if (run) {
    if (!/^[1-9]\d*$/.test(run)) return;
    params.set('run', run); place.name += t(' · 실행 {0}', run);
  }
  return { ...place, source, name: prefix + place.name,
    href: place.href + (params.size ? '?' + params.toString() : '') };
}
