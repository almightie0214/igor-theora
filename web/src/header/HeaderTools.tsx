import { createContext, useCallback, useContext, useLayoutEffect, useMemo, useState } from 'react';
import type { ReactNode } from 'react';
import { createPortal } from 'react-dom';

type Slot = 'create' | 'tools';
type Hosts = Record<Slot, HTMLSpanElement | null>;
type Counts = Record<Slot, number>;
const ToolsContext = createContext<{
  hosts: Hosts; counts: Counts;
  setHost: (slot: Slot, node: HTMLSpanElement | null) => void;
  claim: (slot: Slot) => () => void;
} | null>(null);
export function HeaderToolsProvider({ children }: { children: ReactNode }) {
  const [hosts, setHosts] = useState<Hosts>({ create: null, tools: null });
  const [counts, setCounts] = useState<Counts>({ create: 0, tools: 0 });
  const setHost = useCallback((slot: Slot, node: HTMLSpanElement | null) => {
    setHosts(current => current[slot] === node ? current : { ...current, [slot]: node });
  }, []);
  const claim = useCallback((slot: Slot) => {
    setCounts(current => ({ ...current, [slot]: current[slot] + 1 }));
    return () => setCounts(current => ({ ...current, [slot]: Math.max(0, current[slot] - 1) }));
  }, []);
  const value = useMemo(() => ({ hosts, counts, setHost, claim }), [hosts, counts, setHost, claim]);
  return <ToolsContext value={value}>{children}</ToolsContext>;
}
function useTools() {
  const tools = useContext(ToolsContext);
  if (!tools) throw new Error('HeaderServices is required');
  return tools;
}
/** An empty slot keeps no flex gap between the header's title and its controls. */
export function HeaderToolSlot({ name }: { name: Slot }) {
  const { setHost, counts } = useTools();
  const ref = useCallback((node: HTMLSpanElement | null) => setHost(name, node), [setHost, name]);
  return <span className={'header-' + name} ref={ref} data-empty={counts[name] === 0 || undefined} />;
}
/** Activity hides these portals together with their owning screen. */
export function HeaderTools({ create, children }: { create?: ReactNode; children?: ReactNode }) {
  const { hosts, claim } = useTools();
  const hasCreate = create != null && create !== false, hasTools = children != null && children !== false;
  useLayoutEffect(() => hasCreate ? claim('create') : undefined, [claim, hasCreate]);
  useLayoutEffect(() => hasTools ? claim('tools') : undefined, [claim, hasTools]);
  return <>
    {hosts.create && hasCreate && createPortal(create, hosts.create)}
    {hosts.tools && hasTools && createPortal(children, hosts.tools)}
  </>;
}
