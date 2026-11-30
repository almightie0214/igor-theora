import { readPreference, writePreference } from '../../shell/environment';
import type { ProjectPrefix } from '../board/model';
import type { WorkspaceModel } from './types';

export const PROJECT_EXPANDED_KEY = 'workspace:project-expanded';

export type ProjectExpandedMap = Readonly<Record<string, boolean>>;

export function readExpandedProjects(): ProjectExpandedMap {
  const raw = readPreference(PROJECT_EXPANDED_KEY);
  if (!raw) return {};
  try {
    const parsed: unknown = JSON.parse(raw);
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) return {};
    const result: Record<string, boolean> = {};
    for (const [key, value] of Object.entries(parsed)) {
      if (typeof value === 'boolean') result[key] = value;
    }
    return result;
  } catch {
    return {};
  }
}

export function writeExpandedProjects(next: ProjectExpandedMap) {
  writePreference(PROJECT_EXPANDED_KEY, JSON.stringify(next));
}

export function readableProjects(model: WorkspaceModel) {
  return model.coverage.filter(entry => entry.snapshot || entry.chats || !entry.error);
}

export function projectDisplayName(projectId: string, projects: readonly ProjectPrefix[]): string {
  const found = projects.find(project => project.id === projectId);
  return found?.name || projectId;
}

export function projectHasRunningGoal(model: WorkspaceModel, projectId: string): boolean {
  return model.items.some(
    item => item.target.project === projectId
      && item.target.kind === 'goal'
      && item.goal?.stopped !== true
      && (item.status === 'running' || item.status === 'open'),
  );
}

export function isProjectExpanded(
  model: WorkspaceModel,
  projectId: string,
  overrides: ProjectExpandedMap,
): boolean {
  if (Object.prototype.hasOwnProperty.call(overrides, projectId)) {
    return Boolean(overrides[projectId]);
  }
  return projectHasRunningGoal(model, projectId);
}

export function expandedProjectIds(model: WorkspaceModel, overrides: ProjectExpandedMap): string[] {
  return readableProjects(model)
    .map(entry => entry.project)
    .filter(id => isProjectExpanded(model, id, overrides))
    .sort();
}
