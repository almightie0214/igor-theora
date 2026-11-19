import { createContext, useContext } from 'react';
import type { ComponentType } from 'react';
import type { SettingsController } from './SettingsController';
import type { SettingsSnapshot, SettingsTab } from './types';

export type SettingsSection = {
  id: string;
  tab: SettingsTab;
  order: number;
  needsServerSettings?: boolean;
  Component: ComponentType;
};
// A later screen owns its settings.tsx default export; no shared registration edits.
const modules = import.meta.glob<SettingsSection | readonly SettingsSection[]>('../*/settings.tsx', { eager: true, import: 'default' });
export function externalSections(): SettingsSection[] { return Object.values(modules).flat(); }
export const SettingsContext = createContext<{ controller: SettingsController; snapshot: SettingsSnapshot } | null>(null);
export function useSettings() {
  const value = useContext(SettingsContext);
  if (!value) throw new Error('SettingsProvider required');
  return value;
}
export function useSettingsForm<T>(id: string, initial: T) {
  const { controller } = useSettings();
  const draft = controller.form<T>(id);
  return {
    value: draft ? draft.value : initial,
    change: (next: T) => controller.edit(id, next),
    cancel: () => { controller.clear(id); controller.clearForm(id); },
    generation: draft?.generation,
  };
}
