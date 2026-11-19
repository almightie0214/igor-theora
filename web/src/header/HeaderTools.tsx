import { createContext, useCallback, useContext, useState } from 'react';
import type { ReactNode } from 'react';
import { createPortal } from 'react-dom';

type Slot = 'create' | 'tools';
type Hosts = Record<Slot, HTMLSpanElement | null>;
const ToolsContext = createContext<{ hosts: Hosts; setHost: (slot: Slot, node: HTMLSpanElement | null) => void } | null>(null);
export function HeaderToolsProvider({ children }: { children: ReactNode }) {
  const [hosts, setHosts] = useState<Hosts>({ create: null, tools: null });
  const setHost = useCallback((slot: Slot, node: HTMLSpanElement | null) => {
    setHosts(current => current[slot] === node ? current : { ...current, [slot]: node });
  }, []);
  return <ToolsContext value={{ hosts, setHost }}>{children}</ToolsContext>;
}
function useTools() {
  const tools = useContext(ToolsContext);
  if (!tools) throw new Error('HeaderServices is required');
  return tools;
}
export function HeaderToolSlot({ name }: { name: Slot }) {
  const { setHost } = useTools();
  const ref = useCallback((node: HTMLSpanElement | null) => setHost(name, node), [setHost, name]);
  return <span className={'header-' + name} ref={ref} />;
}
/** Activity hides these portals together with their owning screen. */
export function HeaderTools({ create, children }: { create?: ReactNode; children?: ReactNode }) {
  const { hosts } = useTools();
  return <>{hosts.create && createPortal(create, hosts.create)}{hosts.tools && createPortal(children, hosts.tools)}</>;
}
