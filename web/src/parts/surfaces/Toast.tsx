import { createContext, useContext, useEffect, useLayoutEffect, useRef, useState, useSyncExternalStore } from 'react';
import type { ReactNode } from 'react';
import { createPortal } from 'react-dom';
import { Button, Icon, IconButton } from '../controls';
import { t } from '../../app/language';
import { ToastStore } from './toast-store';
import type { ToastNotice } from './toast-store';
import './surfaces.css';

const ToastContext = createContext<{
  store: ToastStore; register: (host: HTMLElement) => () => void;
} | null>(null);
export function useOptionalToasts() {
  return useContext(ToastContext)?.store ?? null;
}
export function useToasts() {
  const value = useContext(ToastContext);
  if (!value) throw new Error('ToastProvider is required');
  return value.store;
}
export function ToastProvider({ children, store: supplied }: { children?: ReactNode; store?: ToastStore }) {
  const [store] = useState(() => supplied ?? new ToastStore());
  const [element] = useState(() => document.createElement('div'));
  const root = useRef<HTMLDivElement>(null);
  const hosts = useRef<HTMLElement[]>([]);
  const [registration] = useState(() => ({
    store,
    register(host: HTMLElement) {
      hosts.current.push(host); host.append(element);
      return () => {
        hosts.current = hosts.current.filter(item => item !== host);
        (hosts.current.at(-1) ?? root.current)?.append(element);
      };
    },
  }));
  useLayoutEffect(() => { (hosts.current.at(-1) ?? root.current)?.append(element); return () => element.remove(); }, [element]);
  useEffect(() => {
    const visibility = () => document.hidden ? store.pauseAll('hidden') : store.resumeAll('hidden');
    store.resumeAll('unmounted'); visibility();
    document.addEventListener('visibilitychange', visibility);
    return () => { document.removeEventListener('visibilitychange', visibility); store.pauseAll('unmounted'); };
  }, [store]);
  return <ToastContext value={registration}>{children}<div ref={root} className="surface-toast-root" />
    {createPortal(<ToastViewport store={store} />, element)}
  </ToastContext>;
}
/** A modal registers a destination, not a second provider or second list. */
export function ToastDestination() {
  const value = useContext(ToastContext), ref = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    if (ref.current && value) return value.register(ref.current);
  }, [value]);
  return <div ref={ref} className="surface-toast-destination" />;
}
function ToastViewport({ store }: { store: ToastStore }) {
  const notices = useSyncExternalStore(store.subscribe, store.getSnapshot, store.getSnapshot);
  return <section className="surface-toasts" aria-label={t('알림')}>
    {notices.map(notice => <Toast key={notice.id} notice={notice} store={store} />)}
  </section>;
}
function Toast({ notice, store }: { notice: ToastNotice; store: ToastStore }) {
  const [expanded, setExpanded] = useState(false);
  const toggle = () => {
    if (!window.matchMedia('(width < 689px)').matches) return;
    if (expanded) store.resume(notice.id, 'expanded'); else store.pause(notice.id, 'expanded');
    setExpanded(!expanded);
  };
  return <div className="surface-toast" role={notice.kind === 'error' ? 'alert' : 'status'}
    data-kind={notice.kind} data-expanded={expanded}
    onPointerEnter={() => store.pause(notice.id, 'pointer')} onPointerLeave={() => store.resume(notice.id, 'pointer')}
    onFocusCapture={() => store.pause(notice.id, 'focus')}
    onBlurCapture={event => { if (!event.currentTarget.contains(event.relatedTarget)) store.resume(notice.id, 'focus'); }}>
    <Icon name={notice.kind === 'success' ? 'check' : notice.kind === 'error' ? 'x' : 'alert'} />
    <div className="surface-toast-copy">
      <Button className="surface-toast-title" aria-expanded={expanded} onPress={toggle}>{notice.title}</Button>
      {notice.description && <div className="surface-toast-description" onClick={event => {
        if (!(event.target as HTMLElement).closest('a,button,input,select,textarea,[role=button]')) toggle();
      }}>{notice.description}</div>}
    </div>
    {notice.dismissible !== false && <IconButton size="small" label={t('알림 닫기')} icon="x" onPress={() => store.close(notice.id)} />}
  </div>;
}
