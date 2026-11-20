import { createContext, useContext, useState } from 'react';
import type { ReactNode } from 'react';
import { CurrentProjectContext } from '../app/navigation';
import { ExecutionProvider } from '../screens/detail/ExecutionControls';
import { ConsoleDataContext, ConsoleDataProvider, ConsoleEvents, ConsoleStore, useDataSelector } from '../data';

/** The header adds readable/explicit sources to this same connection owner. */
export const ShellEventsContext = createContext<ConsoleEvents | null>(null);

export function ShellServices({ children }: { children: ReactNode }) {
  const supplied = useContext(ConsoleDataContext);
  return supplied ? <StartingProject>{children}</StartingProject> : <OwnedServices>{children}</OwnedServices>;
}
function OwnedServices({ children }: { children: ReactNode }) {
  const [services] = useState(() => {
    const store = new ConsoleStore();
    return { store, events: new ConsoleEvents(store) };
  });
  return <ConsoleDataProvider {...services}>
    <ShellEventsContext value={services.events}><StartingProject>{children}</StartingProject></ShellEventsContext>
  </ConsoleDataProvider>;
}
function StartingProject({ children }: { children: ReactNode }) {
  const current = useDataSelector(state => state.currentProject);
  return <CurrentProjectContext value={current}><ExecutionProvider>{children}</ExecutionProvider></CurrentProjectContext>;
}
