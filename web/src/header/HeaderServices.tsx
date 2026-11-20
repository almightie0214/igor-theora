import { createContext, useContext, useEffect, useState } from 'react';
import type { ReactNode } from 'react';
import { CurrentProjectContext, useAddress } from '../app/navigation';
import { readAddress } from '../app/address';
import type { Address } from '../app/address';
import { useApi, useDataSelector } from '../data';
import { ShellEventsContext } from '../shell/ShellServices';
import { WorkspaceSummaryProvider } from '../screens/workspace/summary';
import { Actions, ActionsContext } from './actions';
import { ReloadBoundary } from './ReloadBoundary';
import { HeaderToolsProvider } from './HeaderTools';
import { ThemeServices } from '../screens/theme/ThemeServices';
import './header.css';

export type Project = { id: string; name: string; error?: string };
const ProjectsContext = createContext<{ projects: Project[]; error: string }>({ projects: [], error: '' });
export const useHeaderProjects = () => useContext(ProjectsContext);
const ProjectSelectionContext = createContext(0);
export const useProjectSelectionRevision = () => useContext(ProjectSelectionContext);

function selectionScope(address: Address, currentProject: string): string | undefined {
  // Report filters and non-selection screens do not change console selection.
  if (address.path === '/usage') return;
  if (address.list === 'decisions' && !address.query.has('project')) {
    if (address.taskId) return;
    const saved: unknown = window.history.state?.theoraSelectedProject;
    if (typeof saved !== 'string' && !currentProject) return;
    return readAddress(new URL('/decisions', address.url), {
      selectedProject: typeof saved === 'string' ? saved : '', currentProject,
    }).project;
  }
  if (address.list || address.path === '/' || address.path?.startsWith('/goal/')) return address.project;
}
function ProjectSelection({ children }: { children: ReactNode }) {
  const scope = selectionScope(useAddress(), useContext(CurrentProjectContext));
  const [observed, setObserved] = useState(() => ({ scope, revision: 0 }));
  if (scope !== undefined && scope !== observed.scope) {
    setObserved({ scope, revision: observed.revision + (observed.scope === undefined ? 0 : 1) });
  }
  return <ProjectSelectionContext value={observed.revision}>{children}</ProjectSelectionContext>;
}
export function HeaderServices({ children, reload }: { children: ReactNode; reload?: () => void }) {
  const api = useApi();
  const [actions] = useState(() => {
    const value = new Actions(api);
    ['engine-start', 'engine-stop', 'ui-stop', 'ui-restart'].forEach(name => value.posted(name));
    return value;
  });
  return <ActionsContext value={actions}><ProjectSelection><ProjectSources><HeaderToolsProvider>
    <ReloadBoundary reload={reload}><ThemeServices>{children}</ThemeServices></ReloadBoundary>
  </HeaderToolsProvider></ProjectSources></ProjectSelection></ActionsContext>;
}
function ProjectSources({ children }: { children: ReactNode }) {
  const api = useApi(), events = useContext(ShellEventsContext), address = useAddress();
  const current = useDataSelector(state => state.currentProject), visible = useDataSelector(state => state.visible);
  const revision = useDataSelector(state => JSON.stringify([state.signals[state.currentProject]?.base,
    ...Object.values(state.signals).map(signal => signal.tables.projects ?? 0)]));
  const sources = useDataSelector(state => state.sources);
  const [registry, setRegistry] = useState<Project[]>([]), [error, setError] = useState('');
  useEffect(() => {
    if (!visible || !current) return;
    const controller = new AbortController();
    void api.get<{ projects: Project[]; partial?: boolean; registry_error?: string }>('/api/projects', { signal: controller.signal }).then(result => {
      if (controller.signal.aborted) return;
      setRegistry(result.projects); setError(result.partial ? result.registry_error ?? '' : '');
    }, failure => { if (!controller.signal.aborted) setError(String(failure.message)); });
    return () => controller.abort();
  }, [api, current, visible, revision]);
  const projects = [...registry];
  if (current && !projects.some(project => project.id === current)) projects.unshift({ id: current, name: String(sources[current]?.project?.name ?? current) });
  const ids = JSON.stringify([...new Set([...projects.filter(project => !project.error).map(project => project.id), address.source, address.project].filter(Boolean))]);
  useEffect(() => { events?.setSources(JSON.parse(ids) as string[]); }, [events, ids]);
  return <ProjectsContext value={{ projects, error }}><WorkspaceSummaryProvider projects={projects}>
    {children}</WorkspaceSummaryProvider></ProjectsContext>;
}
export function useHeaderAttention() {
  const { projects } = useHeaderProjects();
  return useDataSelector(state => {
    let unread = 0, choices = 0, inbox = 0;
    for (const project of projects.filter(project => !project.error)) {
      const source = state.sources[project.id];
      unread += Object.values(source?.design_unread as Record<string, number> ?? {}).reduce((sum, n) => sum + n, 0);
      choices += (source?.design_choices as unknown[] | undefined)?.length ?? 0;
      inbox += (source?.inbox as unknown[] | undefined)?.length ?? 0;
    }
    return { unread, choices, inbox };
  });
}
