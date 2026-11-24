import { createContext, useContext } from 'react';
import type { ReactNode } from 'react';
import { panelRevision, useDataSelector } from '../../data';
import { useWorkspaceFinished } from './finished';
import { workspaceModel } from './model';
import { useRead } from './useRead';
import { unread } from './types';
import type { DesignList, SourceInfo, WorkspaceInput } from './types';

const SummaryContext = createContext<WorkspaceInput | null>(null);
const chatTables = ['design_chats', 'design_turns', 'design_drafts', 'runs', 'events', 'goals', 'tasks', 'projects'];

/** Shell lifetime, not workspace-screen lifetime: auxiliary routes see the same obligations.
 * The shell only reads the chat list; heads/history belong to the visible list. */
export function WorkspaceSummaryProvider({ projects, children }: { projects: readonly SourceInfo[]; children: ReactNode }) {
  const ids = projects.filter(project => !project.error).map(project => project.id);
  const currentProject = useDataSelector(state => state.currentProject);
  const sources = useDataSelector(state => state.sources), visible = useDataSelector(state => state.visible);
  const revision = useDataSelector(state => JSON.stringify(ids.map(id => [id,
    panelRevision(state, id, chatTables), state.sources[id]?.design_choices, state.sources[id]?.inbox])));
  const key = `chats:${currentProject}`;
  // /api/design is a global list; it rejects project/filter parameters.
  const reads = useRead<DesignList>(ids.length ? [{ key, path: '/api/design', revision }] : [], visible, mergeDesignList);
  return <SummaryContext value={{ projects, sources, visible, chats: reads[key] ?? unread(), finished: {} }}>
    {children}</SummaryContext>;
}

/** A failed source keeps its earlier rows; other sources' newer rows stand. */
function mergeDesignList(next: DesignList, previous?: DesignList): DesignList {
  const failed = new Set(next.projects?.filter(source => source.error).map(source => source.id));
  return { ...next, chats: [...next.chats ?? [], ...previous?.chats.filter(chat => failed.has(chat.project)) ?? []] };
}

function useSummaryInput() {
  const input = useContext(SummaryContext);
  if (!input) throw new Error('WorkspaceSummaryProvider is required');
  return input;
}
/** The shell badge and the conversation tab read this; it never activates the list screen. */
export function useWorkspaceSummary(project = '') {
  return workspaceModel({ ...useSummaryInput(), project });
}
/** The visible list requests bounded history/heads; the shell never activates them offscreen. */
export function useWorkspaceList(project = '') {
  const input = useSummaryInput();
  const finished = useWorkspaceFinished(input.projects.filter(source => !project || source.id === project));
  return workspaceModel({ ...input, project, finished });
}
