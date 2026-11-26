import { t } from '../../app/language';
import type { SettingsController } from '../settings/SettingsController';
import type { Entry, RoleSettings, Roles } from './model';
import { applyRole, optional } from './model';

const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b);
function roleError(name: string, entries: readonly Entry[]) {
  return entries.every(entry => !!entry.model) && (entries.length > 0 || optional.includes(name)) ? '' : t('모델 선택');
}
function roleBefore(previous: { phase: string; payload: Record<string, unknown> } | undefined, raw: RoleSettings, name: string) {
  const reuse = previous && previous.phase !== 'error' && previous.phase !== 'conflict';
  return (reuse ? previous.payload.before : undefined) ?? raw.roles?.[name] ?? [];
}
export function saveRole(controller: SettingsController, name: string, entries: readonly Entry[]) {
  const id = `role:${name}`, previous = controller.getSnapshot().saves.get(id);
  const raw = controller.savedData() as RoleSettings;
  const error = roleError(name, entries);
  if (!error && !controller.isSending(id) && !raw.roles_inherited?.[name] && same(entries, raw.roles?.[name] ?? [])) {
    if (controller.isProjected(id)) controller.cancelPending(id);
    return;
  }
  const payload = { role: name, before: roleBefore(previous, raw, name), entries };
  let baseline: RoleSettings = raw;
  controller.schedule(id, { path: '/settings/roles', payload, apply: applyRole, revertOnError: !error,
    confirm: () => { baseline = controller.savedData() as RoleSettings; return Promise.resolve(true); },
    onAccepted: result => linkRoleBaselines(controller, payload, baseline, result),
  }, error);
}
function linkRoleBaselines(controller: SettingsController, sent: { role: string; before: unknown; entries: readonly Entry[] }, baseline: RoleSettings, result: Record<string, unknown>) {
  const current = !result.snapshot_revision || result.snapshot_revision === result.revision;
  const linkedSnapshot = current && result.previous_revision === baseline.revision;
  for (const [id, draft] of controller.getSnapshot().saves) {
    if (!id.startsWith('role:')) continue;
    const name = draft.payload.role as string;
    if (name === sent.role) {
      if (draft.payload !== sent && same(draft.payload.before, sent.before)) draft.payload.before = sent.entries;
    } else if (linkedSnapshot && same(draft.payload.before, baseline.roles?.[name])) {
      const roles = result.roles as Roles | undefined;
      if (roles?.[name]) draft.payload.before = roles[name];
    }
  }
}
