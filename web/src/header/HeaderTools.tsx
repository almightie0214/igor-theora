import { createContext, useCallback, useContext, useLayoutEffect, useMemo, useState } from 'react';
import type { ReactNode } from 'react';
import { createPortal } from 'react-dom';

type Slot = 'create' | 'tools';
type ClaimSlot = Slot | 'bar' | 'notice';
type Hosts = Record<Slot, HTMLSpanElement | null> & { bar: HTMLDivElement | null; notice: HTMLDivElement | null };
type Counts = Record<ClaimSlot, number>;
const ToolsContext = createContext<{
  hosts: Hosts; counts: Counts;
  setHost: (slot: Slot, node: HTMLSpanElement | null) => void;
  setBarHost: (node: HTMLDivElement | null) => void;
  setNoticeHost: (node: HTMLDivElement | null) => void;
  claim: (slot: ClaimSlot) => () => void;
} | null>(null);
export function HeaderToolsProvider({ children }: { children: ReactNode }) {
  const [hosts, setHosts] = useState<Hosts>({ create: null, tools: null, bar: null, notice: null });
  const [counts, setCounts] = useState<Counts>({ create: 0, tools: 0, bar: 0, notice: 0 });
  const setHost = useCallback((slot: Slot, node: HTMLSpanElement | null) => {
    setHosts(current => current[slot] === node ? current : { ...current, [slot]: node });
  }, []);
  const setBarHost = useCallback((node: HTMLDivElement | null) => {
    setHosts(current => current.bar === node ? current : { ...current, bar: node });
  }, []);
  const setNoticeHost = useCallback((node: HTMLDivElement | null) => {
    setHosts(current => current.notice === node ? current : { ...current, notice: node });
  }, []);
  const claim = useCallback((slot: ClaimSlot) => {
    setCounts(current => ({ ...current, [slot]: current[slot] + 1 }));
    return () => setCounts(current => ({ ...current, [slot]: Math.max(0, current[slot] - 1) }));
  }, []);
  const value = useMemo(
    () => ({ hosts, counts, setHost, setBarHost, setNoticeHost, claim }),
    [hosts, counts, setHost, setBarHost, setNoticeHost, claim],
  );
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
/** Hosts screen-owned full-bar heading and actions (Goal / unlinked design chat). */
export function HeaderBarSlot() {
  const { setBarHost, counts } = useTools();
  const ref = useCallback((node: HTMLDivElement | null) => setBarHost(node), [setBarHost]);
  return <div className="header-bar-custom" ref={ref} data-empty={counts.bar === 0 || undefined} />;
}
export function useHeaderBarClaimed(): boolean {
  return useTools().counts.bar > 0;
}
export function useOptionalHeaderBarHost(): HTMLDivElement | null {
  return useContext(ToolsContext)?.hosts.bar ?? null;
}
/** Activity hides this portal together with its owning screen/pane. */
export function HeaderBarPortal({ children }: { children: ReactNode }) {
  const tools = useContext(ToolsContext);
  const host = tools?.hosts.bar ?? null;
  const claim = tools?.claim;
  useLayoutEffect(() => (host && claim ? claim('bar') : undefined), [host, claim]);
  return host ? createPortal(children, host) : null;
}
/** Hosts feedback for actions promoted into the header bar so errors/results stay visible when lower panes hide. */
export function HeaderNoticeSlot() {
  const tools = useContext(ToolsContext);
  const setNoticeHost = tools?.setNoticeHost;
  const ref = useCallback((node: HTMLDivElement | null) => setNoticeHost?.(node), [setNoticeHost]);
  if (!tools) return null;
  return <div className="header-notice-slot" ref={ref} data-empty={tools.counts.notice === 0 || undefined} />;
}
/** Activity hides this portal together with its owning screen/pane; falls back inline without a notice slot. */
export function HeaderNoticePortal({ children }: { children: ReactNode }) {
  const tools = useContext(ToolsContext);
  const host = tools?.hosts.notice ?? null;
  const claim = tools?.claim;
  useLayoutEffect(() => (host && claim ? claim('notice') : undefined), [host, claim]);
  return host ? createPortal(children, host) : <>{children}</>;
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
