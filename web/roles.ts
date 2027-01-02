import type { Target } from './models'

/** The kinds of work that the settings have a list of models for. */
export const roles = ['orchestrator', 'implementer', 'reviewer', 'reader', 'judge'] as const
export type Role = typeof roles[number]
export type Targets = Record<Role, Target[]>
/** A model in the lists that its company has a later version of. */
export interface Newer { provider: string; model: string; to: string; roles: Role[] }
export interface RoleSettings {
  roles: Targets
  /** The roles whose list is still as Theora wrote it, and why it could not write them. */
  auto?: Role[]; unsettled?: string
  newer?: Newer[]
  judge_problems?: Record<string, string>
  /** Per role, the models that a call skips for their effort, by provider/model. */
  target_problems?: Partial<Record<Role, Record<string, string>>>
}
export const rolesPath = '/api/settings/roles'
