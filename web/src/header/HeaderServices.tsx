import { createContext, useContext, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import { CurrentProjectContext, useAddress } from '../app/navigation';
import { readAddress } from '../app/address';
import type { Address } from '../app/address';
import { useApi, useConsoleEvents, useDataSelector, useRoundRead } from '../data';
import type { RoundState } from '../data';
import { TablePreferences, TablePreferencesProvider } from '../parts/table';
import { WorkspaceSummaryProvider } from '../screens/workspace/summary';
import { Actions, ActionsContext } from './actions';
import { ReloadBoundary } from './ReloadBoundary';
import { HeaderToolsProvider } from './HeaderTools';
import { ThemeServices } from '../screens/theme/ThemeServices';
import { ComposeProvider } from '../screens/chat/compose/ComposeProvider';
import { ShellMarkdownLinks } from '../shell/ShellServices';
import './header.css';

export type Project = { id: string; name: string; prefix?: string; error?: string };
type ProjectRegistry = { projects: Project[]; error: string; pending: boolean; complete: boolean };
type ProjectsResponse = { projects: Project[]; partial?: boolean; registry_error?: string };
const ProjectsContext = createContext<ProjectRegistry>({ projects: [], error: '', pending: true, complete: false });
export const useHeaderProjects = () => useContext(ProjectsContext);
export function useProjectPrefix(projectId: string): string {
  const registered = useHeaderProjects().projects.find(project => project.id === projectId)?.prefix;
  const fallback = useDataSelector(state => state.sources[projectId]?.project?.prefix);
  return registered || (typeof fallback === 'string' ? fallback : '');
}
const ProjectSelectionContext = createContext(0);
export const useProjectSelectionRevision = () => useContext(ProjectSelectionContext);

function selectionScope(address: Address, currentProject: string): string | undefined {
  // Report filters, non-selection screens, and details opened without an explicit project
  // do not change the console selection; only their own address is replaced.
  if (address.path === '/usage') return;
  if (address.taskId && !address.query.has('project')) return;
  if (address.list === 'decisions' && !address.query.has('project')) {
    const saved: unknown = window.history.state?.theoraSelectedProject;
    if (typeof saved !== 'string' && !currentProject) return;
    return readAddress(new URL('/decisions', address.url), {
      selectedProject: typeof saved === 'string' ? saved : '', currentProject,
    }).project;
  }
  if (address.list || address.path === '/' || address.path?.startsWith('/goal/') || address.taskId) return address.project;
}
function ProjectSelection({ children }: { children: ReactNode }) {
  const scope = selectionScope(useAddress(), useContext(CurrentProjectContext));
  const [observed, setObserved] = useState(() => ({ scope, revision: 0 }));
  if (scope !== undefined && scope !== observed.scope) {
    setObserved({ scope, revision: observed.revision + (observed.scope === undefined ? 0 : 1) });
  }
  // One page-lifetime table memory for every screen: the project selection revision
  // resets transient sort orders while column widths and ordinary round trips stay.
  const [tablePreferences] = useState(() => new TablePreferences());
  const resetRevision = useRef(0);
  useLayoutEffect(() => {
    if (resetRevision.current === observed.revision) return;
    resetRevision.current = observed.revision;
    tablePreferences.resetOrders();
  }, [observed.revision, tablePreferences]);
  return <ProjectSelectionContext value={observed.revision}>
    <TablePreferencesProvider preferences={tablePreferences}>{children}</TablePreferencesProvider>
  </ProjectSelectionContext>;
}
export function HeaderServices({ children, reload }: { children: ReactNode; reload?: () => void }) {
  const api = useApi();
  const [actions] = useState(() => {
    const value = new Actions(api);
    ['engine-start', 'engine-stop', 'ui-stop', 'ui-restart'].forEach(name => value.posted(name));
    return value;
  });
  return <ActionsContext value={actions}><ProjectSelection><ProjectSources><HeaderToolsProvider>
    <ReloadBoundary reload={reload}><ComposeProvider><ThemeServices>{children}</ThemeServices></ComposeProvider></ReloadBoundary>
  </HeaderToolsProvider></ProjectSources></ProjectSelection></ActionsContext>;
}
function withCurrentProject(list: readonly Project[], current: string, currentName: unknown) {
  if (!current || list.some(project => project.id === current)) return [...list];
  const fallback = currentName ?? current;
  return [{ id: current, name: String(fallback) }, ...list];
}
function projectRegistry(read: RoundState<ProjectsResponse>, current: string, currentName: unknown): ProjectRegistry {
  const data = read.data;
  const pending = read.running || (!read.fresh && !read.error);
  const error = read.error ? read.error.message : (data?.registry_error ?? '');
  const complete = !pending && read.fresh && !data?.partial && !data?.registry_error;
  return { projects: withCurrentProject(data?.projects ?? [], current, currentName), error, pending, complete };
}
function SourceSubscriptions({ projects }: { projects: readonly Project[] }) {
  const events = useConsoleEvents(), address = useAddress();
  const ids = JSON.stringify([...new Set([...projects.filter(project => !project.error).map(project => project.id), address.source, address.project].filter(Boolean))]);
  useEffect(() => { events?.setSources(JSON.parse(ids) as string[]); }, [events, ids]);
  return null;
}
function ProjectSources({ children }: { children: ReactNode }) {
  const api = useApi();
  const current = useDataSelector(state => state.currentProject), visible = useDataSelector(state => state.visible);
  const currentName = useDataSelector(state => state.sources[state.currentProject]?.project?.name);
  // The startup read counts as the first base's read; later bases and projects notices reread.
  const revision = useDataSelector(state => JSON.stringify([Math.max(0, state.currentBase - 1),
    ...Object.entries(state.signals).filter(([, signal]) => (signal.tables.projects ?? 0) > 0)
      .sort(([a], [b]) => a.localeCompare(b)).map(([id, signal]) => [id, signal.tables.projects])]));
  const read = useRoundRead<ProjectsResponse>({
    target: 'projects', signal: revision, visible,
    run: signal => api.get<ProjectsResponse>('/api/projects', { signal }),
  });
  const value = useMemo(() => projectRegistry(read, current, currentName), [read, current, currentName]);
  const registryPending = !read.confirmed && !read.error;
  const registryPartial = Boolean(read.data?.partial);
  return <ProjectsContext value={value}><SourceSubscriptions projects={value.projects} />
    <ShellMarkdownLinks projects={value.projects}>
      <WorkspaceSummaryProvider projects={value.projects} registryPending={registryPending}
        registryError={value.error} registryPartial={registryPartial}>{children}</WorkspaceSummaryProvider>
    </ShellMarkdownLinks></ProjectsContext>;
}
export function useHeaderUnread() {
  const { projects } = useHeaderProjects();
  return useDataSelector(state => {
    let unread = 0, choices = 0;
    for (const project of projects.filter(project => !project.error)) {
      const source = state.sources[project.id];
      unread += Object.values(source?.design_unread as Record<string, number> ?? {}).reduce((sum, n) => sum + n, 0);
      choices += (source?.design_choices as unknown[] | undefined)?.length ?? 0;
    }
    return { unread, choices };
  });
}
export function useHeaderInboxCount() {
  const { projects } = useHeaderProjects();
  return useDataSelector(state => projects.filter(project => !project.error)
    .reduce((sum, project) => sum + ((state.sources[project.id]?.inbox as unknown[] | undefined)?.length ?? 0), 0));
}
export function useHeaderRunningCount(project = '') {
  const { projects } = useHeaderProjects();
  return useDataSelector(state => projects
    .filter(entry => !entry.error && (!project || entry.id === project))
    .reduce((sum, entry) => {
      const counts = state.sources[entry.id]?.counts as Record<string, number> | undefined;
      return sum + (counts?.running ?? 0);
    }, 0));
}
