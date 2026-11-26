import { useCallback, useMemo, useRef, useState, useSyncExternalStore } from 'react';
import { t } from '../../app/language';
import { useDataSelector, useHomeEngine } from '../../data';
import type { ConsoleState, EngineState } from '../../data';
import { useHeaderProjects } from '../../header/HeaderServices';
import { HeaderTools } from '../../header/HeaderTools';
import { IconButton, SmallLabelButton, StatusIndicator } from '../../parts/controls';
import { Callout, Menu, SourceBox } from '../../parts/surfaces';
import { DataTable } from '../../parts/table';
import type { TableColumn } from '../../parts/table';
import { PanelLayout } from '../../shell/PanelLayout';
import { progress } from '../../shell/names';
import { BulkExecutionControls, useExecution } from '../detail/ExecutionControls';
import type { ExecutionControl, Task } from '../detail/types';
import { ProjectDialog } from './ProjectDialog';
import { ProjectPanel, ReadText } from './ProjectPanel';
import { editTitle, projectEngine, projectExecutionNext, projectProgress, projectSummary } from './model';
import type { Edit, EditKind, Project, ProjectView } from './model';
import './projects.css';

function subscribePanel(listener: () => void) {
  window.addEventListener('popstate', listener);
  return () => window.removeEventListener('popstate', listener);
}
const readPanel = (): string => window.location.pathname === '/projects' ? window.history.state?.theoraProjectPanel ?? '' : '';
function showPanel(id: string) {
  const state = { ...window.history.state, theoraProjectPanel: id };
  if (id && !readPanel()) window.history.pushState(state, '', window.location.href);
  else window.history.replaceState(state, '', window.location.href);
  window.dispatchEvent(new PopStateEvent('popstate'));
}
function ProjectMenu({ project, edit }: { project: ProjectView; edit: (kind: EditKind) => void }) {
  return <Menu label={t('프로젝트 메뉴')} trigger={<IconButton size="small" icon="more" label={t('프로젝트 메뉴')} />}
    items={(['rename', 'prefix', 'move', 'remove'] as const).map(kind => ({ id: kind, label: editTitle(kind),
      isDisabled: (kind === 'move' || kind === 'remove') && !!project.busy,
      description: (kind === 'move' || kind === 'remove') && project.busy ? t(project.busy) : undefined,
      danger: kind === 'remove' }))} onAction={key => edit(String(key) as EditKind)} />;
}
function ProjectExecution({ project }: { project: ProjectView }) {
  const owner = useExecution(), control = project.snapshot?.execution as ExecutionControl | undefined;
  const tasks = project.snapshot?.tasks as readonly Task[] | undefined ?? [];
  const next = projectExecutionNext(tasks.map(task => owner.decorate({ ...task, project: project.id, execution_control: control })));
  return <BulkExecutionControls name={project.name} compact auto next={next}
    target={{ project: project.id, execution_scope: 'project', execution_control: control }} />;
}
function columns(open: (project: ProjectView) => void, edit: (edit: Edit) => void, engine?: EngineState): TableColumn<ProjectView>[] {
  return [
    { id: 'project', label: t('프로젝트'), minWidth: 160, rowHeader: true, kind: 'title', sortValue: p => p.name,
      render: p => <a href={`/tasks?project=${encodeURIComponent(p.id)}`} title={p.name}>{p.name}</a> },
    { id: 'path', label: t('경로'), minWidth: 180, kind: 'meta', sortValue: p => p.path,
      render: p => <><ReadText text={p.path || '—'} />{p.error && <small role="alert">{p.error}</small>}</> },
    { id: 'progress', label: t('진행'), minWidth: 196, kind: 'number', sortValue: p => {
      const n = projectProgress(p.snapshot); return p.error ? null : n.total ? n.done / n.total : 0;
    }, render: p => { const n = projectProgress(p.snapshot); return p.error || !p.snapshot ? '—' : `${progress(n.total, n.done)} · ${n.total ? Math.round(n.done / n.total * 100) : 0}%`; } },
    { id: 'engine', label: t('엔진'), minWidth: 150, sortValue: p => projectEngine(p, engine).label,
      render: p => {
        const info = projectEngine(p, engine);
        return <span className="project-engine"><ReadText text={info.label} />{info.reason && <ReadText text={info.reason} />}</span>;
      } },
    { id: 'running', label: t('실행 중'), minWidth: 76, kind: 'number', sortValue: p => counts(p)?.running,
      render: p => counts(p)?.running ?? '—' },
    { id: 'pending', label: t('대기'), minWidth: 76, kind: 'number', sortValue: pending,
      render: p => pending(p) ?? '—' },
    { id: 'detail', label: t('동작'), minWidth: 260, kind: 'actions', render: p => <span className="project-actions">
      <SmallLabelButton data-project-detail={p.id} onPress={() => open(p)}>{t('Goal · 개요')}</SmallLabelButton>
      <ProjectExecution project={p} /><ProjectMenu project={p} edit={kind => edit({ kind, project: p })} /></span> },
  ];
}
const counts = (project: ProjectView) => project.error ? undefined : project.snapshot?.counts as Record<string, number> | undefined;
const pending = (project: ProjectView) => { const n = counts(project); return n ? n.pending + n.ready : undefined; };
export function ProjectsScreen() {
  const registry = useHeaderProjects(), registryKey = JSON.stringify(registry.projects);
  const select = useMemo(() => {
    const entries = JSON.parse(registryKey) as Project[];
    return (state: ConsoleState) => entries.map(item => {
      const snapshot = state.sources[item.id];
      const value: ProjectView = { ...item, ...snapshot?.project, id: item.id,
        name: item.name, snapshot };
      return { id: item.id, value, textValue: value.name };
    });
  }, [registryKey]);
  const items = useDataSelector(select), home = useHomeEngine();
  const selected = useSyncExternalStore(subscribePanel, readPanel), project = items.find(item => item.id === selected)?.value;
  const [opener, setOpener] = useState<HTMLElement | null>(null), root = useRef<HTMLDivElement>(null);
  const [edit, setEdit] = useState<Edit | null>(null), [result, setResult] = useState<{ output?: string; warn?: boolean } | null>(null);
  const open = useCallback((project: ProjectView) => { setOpener(document.activeElement as HTMLElement); showPanel(project.id); }, []);
  const tableColumns = useMemo(() => columns(open, setEdit, home), [open, setEdit, home]);
  const returnFocus = () => opener?.isConnected ? opener :
    root.current?.querySelector<HTMLElement>(`[data-project-detail="${selected}"]`) ?? root.current?.querySelector<HTMLElement>('.table-scroll') ?? null;
  const detailEngine = project && projectEngine(project, home), n = projectProgress(project?.snapshot);
  const summary = projectSummary(items.map(item => item.value));
  return <div className="projects-screen" ref={root}>
    <HeaderTools create={<IconButton icon="plus" label={t('프로젝트 추가')} onPress={() => setEdit({ kind: 'add' })} />} />
    {result?.output && <div className="project-result"><Callout kind={result.warn ? 'warning' : 'info'}><SourceBox text={result.output} /></Callout></div>}
    <PanelLayout memoryKey="projects" onClose={() => showPanel('')} returnFocus={returnFocus}
      detail={project ? { id: project.id, title: project.name, context: <>
        <StatusIndicator status={detailEngine!.status} label={detailEngine!.label} />
        <span>{project.snapshot ? progress(n.total, n.done) : '—'}</span></>, children: <ProjectPanel project={project} /> } : undefined}>
      {registry.error && <Callout kind="error">{registry.error}</Callout>}
      <p className="projects-summary">{t('프로젝트 {0} · Goal {1} · 실행 {2} · 대기 {3}', summary.projects, summary.goals, summary.running, summary.pending)}</p>
      <DataTable label={t('프로젝트')} widthKey="projects" room="project" saved={['path', 'progress', 'engine', 'running', 'pending', 'detail']}
        selectionMode="single" selectedKeys={project ? new Set([project.id]) : new Set()}
        columns={tableColumns} items={items}
        emptyState={t('불러오는 중…')} />
    </PanelLayout>
    {edit && <ProjectDialog edit={edit} onClose={() => setEdit(null)} onSuccess={setResult} />}
  </div>;
}
