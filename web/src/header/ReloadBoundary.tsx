import { Activity, createContext, useCallback, useContext, useEffect, useLayoutEffect, useMemo, useRef, useState, useSyncExternalStore } from 'react';
import type { ReactNode } from 'react';
import { t } from '../app/language';
import { ConsoleDataContext, homeEngine, useApi } from '../data';
import type { ConsoleStore } from '../data';
import { Button } from '../parts/controls';
import { ModalDialog, ToastProvider, useToasts } from '../parts/surfaces';
import { performReload, rememberFocus } from './leave';
import type { ReloadOutcome } from './leave';
import { UiAssetTracker } from './ui-assets';

export type ReloadWork = { settle: () => Promise<void>; dirty: () => boolean };
export type ReloadRequest = { language?: string; signal?: AbortSignal };
type Confirmation = { language: boolean; answer: (yes: boolean) => void };
type ReloadService = {
  busy: boolean;
  leave: (request?: ReloadRequest) => Promise<void>;
  settle: () => Promise<boolean>;
  register: (work: ReloadWork) => () => void;
  reportChunkError: () => void;
};
type ActivityBoundary = {
  isHidden: () => boolean;
  onUnmount: (cleanup: () => void) => () => void;
  registerDirty: (dirty: () => boolean) => () => void;
};
const ReloadContext = createContext<ReloadService | null>(null);
const ReloadActivityContext = createContext<ActivityBoundary | null>(null);
const noopSettle = () => Promise.resolve();
export function useOptionalReload() {
  return useContext(ReloadContext);
}
export function useReload() {
  const service = useContext(ReloadContext);
  if (!service) throw new Error('ReloadBoundary is required');
  return service;
}
/** Composes nested Activity boundaries so hidden retained drafts keep reload protection
 * while true unmounts still release their registration. */
export function ReloadActivity({ mode, children, onDirtyProbe }: {
  mode: 'visible' | 'hidden';
  children: ReactNode;
  onDirtyProbe?: (probe: (() => boolean) | null) => void;
}) {
  const parent = useContext(ReloadActivityContext);
  const hidden = mode === 'hidden';
  const hiddenRef = useRef(hidden);
  const probeRef = useRef(onDirtyProbe);
  const [cleanups] = useState(() => new Set<() => void>());
  const [dirtyChecks] = useState(() => new Set<() => boolean>());
  const parentDeferred = useRef<(() => void) | null>(null);
  const parentDirty = useRef<{ parent: ActivityBoundary; remove: () => void } | null>(null);
  useLayoutEffect(() => {
    hiddenRef.current = hidden;
    probeRef.current = onDirtyProbe;
  }, [hidden, onDirtyProbe]);
  const hasDirty = useCallback(() => {
    for (const check of dirtyChecks) {
      if (check()) return true;
    }
    return false;
  }, [dirtyChecks]);
  useEffect(() => {
    parentDeferred.current?.();
    parentDeferred.current = null;
    if (parentDirty.current && parentDirty.current.parent !== parent) {
      parentDirty.current.remove();
      parentDirty.current = null;
    }
    if (parent && !parentDirty.current) {
      parentDirty.current = { parent, remove: parent.registerDirty(hasDirty) };
    }
    probeRef.current?.(hasDirty);
    return () => {
      const release = () => {
        probeRef.current?.(null);
        parentDirty.current?.remove();
        parentDirty.current = null;
        for (const fn of [...cleanups]) fn();
        cleanups.clear();
        dirtyChecks.clear();
      };
      if (parent?.isHidden()) {
        parentDeferred.current = parent.onUnmount(release);
        return;
      }
      release();
    };
  }, [parent, cleanups, dirtyChecks, hasDirty]);
  const isHidden = useCallback(() => Boolean(parent?.isHidden() || hiddenRef.current), [parent]);
  const onUnmount = useCallback((cleanup: () => void) => {
    cleanups.add(cleanup);
    return () => { cleanups.delete(cleanup); };
  }, [cleanups]);
  const registerDirty = useCallback((dirty: () => boolean) => {
    dirtyChecks.add(dirty);
    return () => { dirtyChecks.delete(dirty); };
  }, [dirtyChecks]);
  const boundary = useMemo<ActivityBoundary>(() => ({ isHidden, onUnmount, registerDirty }), [isHidden, onUnmount, registerDirty]);
  return <ReloadActivityContext value={boundary}><Activity mode={mode}>{children}</Activity></ReloadActivityContext>;
}
/** Registers a screen-local dirty check with the enclosing ReloadActivity,
 * staying active while hidden and releasing on true unmount. */
export function useActivityDirty(dirty: () => boolean) {
  const boundary = useContext(ReloadActivityContext);
  const latest = useRef(dirty);
  const registered = useRef<{ boundary: ActivityBoundary; remove: () => void } | null>(null);
  const deferred = useRef<(() => void) | null>(null);
  useLayoutEffect(() => { latest.current = dirty; });
  useEffect(() => {
    deferred.current?.();
    deferred.current = null;
    if (registered.current && registered.current.boundary !== boundary) {
      registered.current.remove();
      registered.current = null;
    }
    if (!boundary) return;
    if (!registered.current) {
      registered.current = { boundary, remove: boundary.registerDirty(() => latest.current()) };
    }
    return () => {
      const release = () => {
        registered.current?.remove();
        registered.current = null;
        deferred.current = null;
      };
      if (boundary.isHidden()) {
        deferred.current = boundary.onUnmount(release);
        return;
      }
      release();
    };
  }, [boundary]);
}
/** Registers React-owned draft/form state with ReloadBoundary when present (safe in isolated tests). */
export function useReloadDraft(dirty: () => boolean, settle: () => Promise<void> = noopSettle) {
  useActivityDirty(dirty);
  const service = useContext(ReloadContext);
  const boundary = useContext(ReloadActivityContext);
  const latest = useRef({ dirty, settle });
  const registered = useRef<{ service: ReloadService; remove: () => void } | null>(null);
  const deferred = useRef<(() => void) | null>(null);
  useLayoutEffect(() => { latest.current = { dirty, settle }; });
  useEffect(() => {
    deferred.current?.();
    deferred.current = null;
    if (registered.current && registered.current.service !== service) {
      registered.current.remove();
      registered.current = null;
    }
    if (!service) return;
    if (!registered.current) {
      registered.current = {
        service,
        remove: service.register({
          dirty: () => latest.current.dirty(),
          settle: () => latest.current.settle(),
        }),
      };
    }
    return () => {
      const release = () => {
        registered.current?.remove();
        registered.current = null;
        deferred.current = null;
      };
      if (boundary?.isHidden()) {
        deferred.current = boundary.onUnmount(release);
        return;
      }
      release();
    };
  }, [service, boundary]);
}
export function hasEdits(root: HTMLElement) {
  return [...root.querySelectorAll<HTMLInputElement | HTMLTextAreaElement | HTMLSelectElement>('input,textarea,select,[contenteditable]')].some(field => {
    if (field.closest('[data-reload-clean]')) return false;
    if (field instanceof HTMLSelectElement) {
      const options = [...field.options], explicit = options.some(option => option.defaultSelected);
      return options.some((option, i) => option.selected !== (option.defaultSelected || !explicit && i === 0));
    }
    if (field.hasAttribute('contenteditable')) return Boolean(field.textContent);
    if (field instanceof HTMLInputElement && ['checkbox', 'radio'].includes(field.type)) return field.checked !== field.defaultChecked;
    return field.value !== field.defaultValue;
  });
}
function serverUiPage(data: { engines?: Record<string, { ui_page?: unknown }> } | undefined, currentProject: string): string | undefined {
  const engines = data?.engines;
  if (!engines) return undefined;
  const preferred = currentProject ? engines[currentProject]?.ui_page : undefined;
  if (typeof preferred === 'string' && preferred) return preferred;
  for (const engine of Object.values(engines)) {
    if (typeof engine?.ui_page === 'string' && engine.ui_page) return engine.ui_page;
  }
  return undefined;
}
function UiLifecycleObserver({ store, busy, requestLeave, chunkReporterRef }: {
  store: ConsoleStore; busy: boolean; requestLeave: () => Promise<ReloadOutcome>;
  chunkReporterRef: { current: (() => void) | null };
}) {
  const toasts = useToasts();
  const select = useMemo(() => store.select(state => {
    const engine = homeEngine(state);
    return {
      uiRestart: state.uiRestart,
      base: state.signals[state.currentProject]?.base ?? 0,
      page: typeof engine?.ui_page === 'string' && engine.ui_page ? engine.ui_page : undefined,
      style: typeof engine?.ui_style === 'string' && engine.ui_style ? engine.ui_style : undefined,
    };
  }), [store]);
  const observed = useSyncExternalStore(store.subscribe, select, select);
  const [wake, setWake] = useState(0);
  const [doneTick, setDoneTick] = useState(0);
  const [probedPage, setProbedPage] = useState<string | undefined>(undefined);
  const seen = useRef({ restart: observed.uiRestart, base: observed.base });
  const [tracker] = useState(() => new UiAssetTracker({ page: observed.page, style: observed.style }));
  const leaveRef = useRef(requestLeave);
  const observedPageRef = useRef(observed.page);
  const probeRef = useRef<AbortController | null>(null);
  useEffect(() => { leaveRef.current = requestLeave; observedPageRef.current = observed.page; });
  useEffect(() => {
    const resume = () => { tracker.allowRetry(); setWake(n => n + 1); };
    const visibility = () => { if (!document.hidden) resume(); };
    const events = ['theora:navigate', 'popstate', 'hashchange'];
    const onNavigate = () => queueMicrotask(resume);
    events.forEach(name => window.addEventListener(name, onNavigate));
    document.addEventListener('visibilitychange', visibility);
    return () => {
      events.forEach(name => window.removeEventListener(name, onNavigate));
      document.removeEventListener('visibilitychange', visibility);
    };
  }, [tracker]);
  useEffect(() => {
    chunkReporterRef.current = () => {
      if (tracker.hasPageChanged(observedPageRef.current)) {
        tracker.allowRetry();
        setWake(n => n + 1);
        return;
      }
      if (!tracker.hasBaselinePage() || probeRef.current) return;
      const controller = new AbortController();
      probeRef.current = controller;
      void store.api.get<{ engines?: Record<string, { ui_page?: unknown }> }>('/api/projects', { signal: controller.signal })
        .then(data => {
          if (controller.signal.aborted) return;
          const nextPage = serverUiPage(data, store.getSnapshot().currentProject);
          if (!tracker.hasPageChanged(nextPage)) return;
          tracker.allowRetry();
          setProbedPage(nextPage);
          setWake(n => n + 1);
        }, () => undefined)
        .finally(() => {
          if (probeRef.current === controller) probeRef.current = null;
        });
    };
    return () => {
      chunkReporterRef.current = null;
      probeRef.current?.abort();
      probeRef.current = null;
    };
  }, [chunkReporterRef, store, tracker]);
  useEffect(() => {
    if (observed.uiRestart > seen.current.restart) {
      seen.current.restart = observed.uiRestart;
      toasts.show({ title: t('UI 재시작 중'), key: 'ui', kind: 'info', stay: true });
    }
    if (observed.base > seen.current.base) {
      seen.current.base = observed.base;
      toasts.closeKey('ui');
      tracker.allowRetry();
    }
  }, [observed.uiRestart, observed.base, toasts, tracker]);
  const effectivePage = tracker.hasPageChanged(observed.page) ? observed.page : (probedPage ?? observed.page);
  useEffect(() => {
    if (busy) return;
    tracker.observe({ page: effectivePage, style: observed.style }, document.hidden, () => leaveRef.current(), undefined, () => setDoneTick(n => n + 1));
  }, [effectivePage, observed.style, observed.base, busy, wake, doneTick, tracker]);
  return null;
}

export function ReloadBoundary(props: { children: ReactNode; reload?: () => void }) {
  return <ToastProvider><ReloadGuard {...props} /></ToastProvider>;
}
function ReloadGuard({ children, reload = () => window.location.reload() }: { children: ReactNode; reload?: () => void }) {
  const api = useApi(), toasts = useToasts(), store = useContext(ConsoleDataContext);
  const root = useRef<HTMLDivElement>(null), active = useRef<AbortController | null>(null);
  const pendingRestore = useRef<(() => void) | null>(null);
  const chunkReporter = useRef<(() => void) | null>(null);
  const [busy, setBusy] = useState(false), [confirmation, setConfirmation] = useState<Confirmation | null>(null);
  const [restoreTick, setRestoreTick] = useState(0);
  const [works] = useState(() => new Set<ReloadWork>());
  useEffect(() => {
    const cancel = () => active.current?.abort();
    const visibility = () => { if (document.hidden) cancel(); };
    const events = ['theora:navigate', 'popstate', 'hashchange'];
    events.forEach(name => window.addEventListener(name, cancel));
    document.addEventListener('visibilitychange', visibility);
    return () => { cancel(); events.forEach(name => window.removeEventListener(name, cancel)); document.removeEventListener('visibilitychange', visibility); };
  }, []);
  // ModalDialog clears inert on sibling portals in child useEffect cleanup;
  // run restore in the passive effect pass so portal inputs accept focus immediately.
  useEffect(() => {
    if (busy || confirmation || !pendingRestore.current) return;
    const restore = pendingRestore.current;
    pendingRestore.current = null;
    restore();
  }, [busy, confirmation, restoreTick]);
  const requestLeave = useCallback(async ({ language, signal }: ReloadRequest = {}): Promise<ReloadOutcome> => {
    if (signal?.aborted) return 'aborted';
    if (active.current) return 'busy';
    const controller = new AbortController(); active.current = controller;
    const abort = () => controller.abort(); signal?.addEventListener('abort', abort, { once: true });
    const restore = rememberFocus();
    pendingRestore.current = null;
    setBusy(true); toasts.closeKey('reload');
    try {
      return await performReload({ works, signal: controller.signal, language, api, reload,
        dirty: () => root.current ? hasEdits(root.current) : false,
        confirm: () => new Promise<boolean>(answer => setConfirmation({ language: !!language, answer })),
      });
    } catch (failure) {
      if (controller.signal.aborted) return 'aborted';
      toasts.show({ title: failure instanceof Error ? failure.message : String(failure), key: 'reload', kind: 'error' });
      return 'failed';
    } finally {
      signal?.removeEventListener('abort', abort);
      if (active.current === controller) active.current = null;
      if (!controller.signal.aborted) { pendingRestore.current = restore; setRestoreTick(n => n + 1); }
      setBusy(false); setConfirmation(null);
      if (root.current) root.current.inert = false;
    }
  }, [api, reload, toasts, works]);
  const leave = useCallback(async (request?: ReloadRequest) => { await requestLeave(request); }, [requestLeave]);
  const register = useCallback((work: ReloadWork) => { works.add(work); return () => { works.delete(work); }; }, [works]);
  const settle = useCallback(async () => {
    await Promise.all([...works].map(work => work.settle()));
    return ![...works].some(work => work.dirty());
  }, [works]);
  const reportChunkError = useCallback(() => { chunkReporter.current?.(); }, []);
  const service = useMemo(() => ({ busy, leave, settle, register, reportChunkError }), [busy, leave, settle, register, reportChunkError]);
  return <ReloadContext value={service}>
    {store && <UiLifecycleObserver store={store} busy={busy} requestLeave={requestLeave} chunkReporterRef={chunkReporter} />}
    <div ref={root} className="header-reload-boundary" inert={busy || undefined}>{children}</div>
    <ModalDialog isOpen={!!confirmation} onOpenChange={open => { if (!open) confirmation?.answer(false); }}
      title={confirmation?.language ? t('언어 변경') : t('새로고침')}
      description={confirmation?.language ? t('언어를 바꾸면 작성 중인 내용이 사라질 수 있습니다. 계속할까요?') : t('새로고침하면 작성 중인 내용이 사라질 수 있습니다. 계속할까요?')}
      footer={<><Button autoFocus onPress={() => confirmation?.answer(false)}>{t('취소')}</Button>
        <Button variant="primary" onPress={() => confirmation?.answer(true)}>{confirmation?.language ? t('변경') : t('새로고침')}</Button></>}>{null}</ModalDialog>
  </ReloadContext>;
}
