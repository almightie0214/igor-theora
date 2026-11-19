import { createContext, useCallback, useContext, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import { PhotoViewerDialog } from './PhotoViewer';
import type { PhotoItem, PhotoOpenRequest, PhotoScope, PhotoViewerApi } from './types';

type OpenSession = {
  id: number;
  items: readonly PhotoItem[];
  initialIndex: number;
  scope?: PhotoScope;
  trigger: HTMLElement | null;
  resolveTrigger?: () => HTMLElement | null;
};

type RestoreTarget = {
  trigger: HTMLElement | null;
  resolveTrigger?: () => HTMLElement | null;
};

type ViewerState = {
  sequence: number;
  session: OpenSession | null;
};

function sameScope(a: PhotoScope, b: PhotoScope): boolean {
  return a.source === b.source && a.chatId === b.chatId;
}

function sameOptionalScope(a?: PhotoScope, b?: PhotoScope): boolean {
  if (!a && !b) return true;
  if (!a || !b) return false;
  return sameScope(a, b);
}

const PhotoViewerContext = createContext<PhotoViewerApi | null>(null);

export function PhotoViewerProvider({ scope, children }: { scope?: PhotoScope; children: ReactNode }) {
  const [state, setState] = useState<ViewerState>({ sequence: 0, session: null });
  const [prevScope, setPrevScope] = useState(scope);
  const pendingRestoreRef = useRef<RestoreTarget | null>(null);
  const sessionRef = useRef<OpenSession | null>(null);

  if (!sameOptionalScope(prevScope, scope)) {
    setPrevScope(scope);
    if (state.session?.scope && scope && !sameScope(state.session.scope, scope)) {
      setState(current => ({ sequence: current.sequence, session: null }));
    }
  }

  useLayoutEffect(() => {
    sessionRef.current = state.session;
  }, [state.session]);

  useEffect(() => {
    if (state.session) return;
    const restore = pendingRestoreRef.current;
    if (!restore) return;
    pendingRestoreRef.current = null;
    const target = restore.trigger?.isConnected ? restore.trigger : restore.resolveTrigger?.() ?? null;
    if (target?.isConnected && document.activeElement !== target) {
      target.focus({ preventScroll: true });
    }
  }, [state.session]);

  const open = useCallback((request: PhotoOpenRequest) => {
    if (request.items.length === 0 || request.index < 0 || request.index >= request.items.length) return;
    pendingRestoreRef.current = null;
    setState(current => {
      const sequence = current.sequence + 1;
      return {
        sequence,
        session: {
          id: sequence,
          items: request.items,
          initialIndex: request.index,
          scope: request.scope ?? scope,
          trigger: request.trigger ?? null,
          resolveTrigger: request.resolveTrigger,
        },
      };
    });
  }, [scope]);

  const close = useCallback((restoreFocus = true) => {
    const active = sessionRef.current;
    pendingRestoreRef.current = restoreFocus && active
      ? { trigger: active.trigger, resolveTrigger: active.resolveTrigger }
      : null;
    setState(current => current.session ? { sequence: current.sequence, session: null } : current);
  }, []);

  const syncScope = useCallback((nextScope: PhotoScope) => {
    if (!sessionRef.current?.scope || sameScope(sessionRef.current.scope, nextScope)) return;
    pendingRestoreRef.current = null;
    setState(current => (!current.session?.scope || sameScope(current.session.scope, nextScope))
      ? current
      : { sequence: current.sequence, session: null });
  }, []);

  const adoptScope = useCallback((from: PhotoScope, to: PhotoScope, resolveTrigger?: () => HTMLElement | null) => {
    setState(current => {
      if (!current.session?.scope || !sameScope(current.session.scope, from)) return current;
      return {
        ...current,
        session: {
          ...current.session,
          scope: to,
          resolveTrigger: resolveTrigger ?? current.session.resolveTrigger,
        },
      };
    });
  }, []);

  useEffect(() => () => {
    pendingRestoreRef.current = null;
    setState(current => current.session ? { sequence: current.sequence, session: null } : current);
  }, []);

  const api = useMemo<PhotoViewerApi>(() => ({
    isOpen: Boolean(state.session),
    open,
    close,
    syncScope,
    adoptScope,
  }), [state.session, open, close, syncScope, adoptScope]);

  return <PhotoViewerContext value={api}>
    {children}
    <PhotoViewerDialog
      isOpen={Boolean(state.session)}
      sessionKey={state.session?.id ?? 0}
      items={state.session?.items ?? []}
      initialIndex={state.session?.initialIndex ?? 0}
      onClose={close}
    />
  </PhotoViewerContext>;
}

export function usePhotoViewer(): PhotoViewerApi {
  const viewer = useContext(PhotoViewerContext);
  if (!viewer) throw new Error('PhotoViewerProvider is required');
  return viewer;
}

export function useOptionalPhotoViewer(): PhotoViewerApi | null {
  return useContext(PhotoViewerContext);
}
