import type { ComponentType } from 'react';
import type { Address } from '../../app/address';
import type { OverviewTask, OpenTask } from './OverviewTab';

export type DetailTabSlot = 'log' | 'decision';

/** Canonical Task identity shared across detail frame and tab slots. */
export type DetailTaskRef = {
  project: string;
  goal: string;
  task: string;
};

/**
 * Contract passed from TaskDetail to glob-registered tab slots.
 * The three lifecycle flags are intentionally separate and never conflated:
 * - selected: this tab is currently chosen in the TaskDetail tablist.
 * - hostActive: the enclosing TaskDetail host itself is active (TaskDetail's `active` prop).
 * - documentVisible: browser document visibility from ConsoleStore (!document.hidden, DESIGN §16).
 */
export type DetailTabSlotProps = {
  taskRef: DetailTaskRef;
  task?: OverviewTask;
  selected: boolean;
  hostActive: boolean;
  documentVisible: boolean;
  address: Address;
  raw: boolean;
  onRawChange: (raw: boolean) => void;
  onNavigate: (href: string, options?: { replace?: boolean }) => void;
  onOpenTask: OpenTask;
};

export type DetailTabRegistration = {
  id: DetailTabSlot;
  Component: ComponentType<DetailTabSlotProps>;
};

export type DetailTabSlots = Partial<Record<DetailTabSlot, ComponentType<DetailTabSlotProps>>>;

// Screen folders export their own detailTab.tsx default; no shared registration edits.
const modules = import.meta.glob<DetailTabRegistration | readonly DetailTabRegistration[]>(
  '../*/detailTab.tsx',
  { eager: true, import: 'default' },
);

export function externalDetailTabs(): DetailTabRegistration[] {
  return Object.values(modules).flat();
}

export function resolveDetailTabs(
  registrations: readonly DetailTabRegistration[] = externalDetailTabs(),
  overrides?: DetailTabSlots,
): DetailTabSlots {
  const slots: DetailTabSlots = {};
  for (const entry of registrations) {
    if (slots[entry.id]) throw new Error(`Detail tab already registered: ${entry.id}`);
    slots[entry.id] = entry.Component;
  }
  if (overrides?.log) slots.log = overrides.log;
  if (overrides?.decision) slots.decision = overrides.decision;
  return slots;
}
