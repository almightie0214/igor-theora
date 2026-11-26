import { useCallback, useContext, useEffect, useMemo, useState } from 'react';
import type { ReactNode } from 'react';
import { CurrentProjectContext, useAddress, useNavigate } from '../app/navigation';
import { MarkdownLinksContext } from '../parts/surfaces';
import type { MarkdownProject } from '../parts/surfaces';
import { ExecutionProvider } from '../screens/detail/ExecutionControls';
import { href } from '../screens/workspace/navigation';
import { ConsoleDataContext, ConsoleDataProvider, ConsoleEvents, ConsoleStore, useDataSelector } from '../data';

function mergeMarkdownProjects(
  registered: readonly { id: string; name: string }[] | undefined,
  sources: Readonly<Record<string, { project?: { name?: unknown } }>>,
  currentProject: string,
): MarkdownProject[] {
  const merged = new Map<string, MarkdownProject>();
  for (const project of registered ?? []) {
    merged.set(project.id, { id: project.id, name: project.name || project.id, current: project.id === currentProject });
  }
  for (const [id, snapshot] of Object.entries(sources)) {
    const name = typeof snapshot.project?.name === 'string' && snapshot.project.name ? snapshot.project.name : id;
    const existing = merged.get(id);
    if (!existing || existing.name === id && name !== id) {
      merged.set(id, { id, name, current: id === currentProject });
    }
  }
  return [...merged.values()];
}

export function ShellMarkdownLinks({ projects: registered, children }: {
  projects?: readonly { id: string; name: string }[];
  children: ReactNode;
}) {
  const navigate = useNavigate(), address = useAddress();
  const currentProject = useContext(CurrentProjectContext);
  const projects = useDataSelector(useCallback(
    state => mergeMarkdownProjects(registered, state.sources, state.currentProject || currentProject),
    [registered, currentProject],
  ));
  const onGoal = useCallback((goal: string, source: string) => {
    const project = source || currentProject;
    navigate(href({ kind: 'goal', project, goal }, address.project));
  }, [currentProject, navigate, address.project]);
  const value = useMemo(() => ({ projects, onGoal }), [projects, onGoal]);
  return <MarkdownLinksContext value={value}>{children}</MarkdownLinksContext>;
}

export function ShellServices({ children }: { children: ReactNode }) {
  const supplied = useContext(ConsoleDataContext);
  return supplied ? <StartingProject>{children}</StartingProject> : <OwnedServices>{children}</OwnedServices>;
}
function OwnedServices({ children }: { children: ReactNode }) {
  const [services] = useState(() => {
    const store = new ConsoleStore();
    return { store, events: new ConsoleEvents(store) };
  });
  useEffect(() => services.events.start(), [services]);
  return <ConsoleDataProvider {...services}><StartingProject>{children}</StartingProject></ConsoleDataProvider>;
}
function StartingProject({ children }: { children: ReactNode }) {
  const current = useDataSelector(state => state.currentProject);
  return <CurrentProjectContext value={current}><ShellMarkdownLinks><ExecutionProvider>{children}</ExecutionProvider></ShellMarkdownLinks></CurrentProjectContext>;
}
