import { createContext, useCallback, useContext, useEffect, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import { t } from '../app/language';
import { useApi } from '../data';
import { Button } from '../parts/controls';
import { ModalDialog, ToastProvider, useToasts } from '../parts/surfaces';
import { performReload, rememberFocus } from './leave';

export type ReloadWork = { settle: () => Promise<void>; dirty: () => boolean };
export type ReloadRequest = { language?: string; signal?: AbortSignal };
type Confirmation = { language: boolean; answer: (yes: boolean) => void };
type ReloadService = { busy: boolean; leave: (request?: ReloadRequest) => Promise<void>; settle: () => Promise<boolean>; register: (work: ReloadWork) => () => void };
const ReloadContext = createContext<ReloadService | null>(null);
export function useReload() {
  const service = useContext(ReloadContext);
  if (!service) throw new Error('ReloadBoundary is required');
  return service;
}
function hasEdits(root: HTMLElement) {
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
export function ReloadBoundary(props: { children: ReactNode; reload?: () => void }) {
  return <ToastProvider><ReloadGuard {...props} /></ToastProvider>;
}
function ReloadGuard({ children, reload = () => window.location.reload() }: { children: ReactNode; reload?: () => void }) {
  const api = useApi(), toasts = useToasts();
  const root = useRef<HTMLDivElement>(null), active = useRef<AbortController | null>(null);
  const [busy, setBusy] = useState(false), [confirmation, setConfirmation] = useState<Confirmation | null>(null);
  const [works] = useState(() => new Set<ReloadWork>());
  useEffect(() => {
    const cancel = () => active.current?.abort();
    const visibility = () => { if (document.hidden) cancel(); };
    const events = ['theora:navigate', 'popstate', 'hashchange'];
    events.forEach(name => window.addEventListener(name, cancel));
    document.addEventListener('visibilitychange', visibility);
    return () => { cancel(); events.forEach(name => window.removeEventListener(name, cancel)); document.removeEventListener('visibilitychange', visibility); };
  }, []);
  const leave = async ({ language, signal }: ReloadRequest = {}) => {
    if (active.current || signal?.aborted) return;
    const controller = new AbortController(); active.current = controller;
    const abort = () => controller.abort(); signal?.addEventListener('abort', abort, { once: true });
    const restore = rememberFocus();
    setBusy(true); toasts.closeKey('reload');
    try {
      await performReload({ works, signal: controller.signal, language, api, reload,
        dirty: () => root.current ? hasEdits(root.current) : false,
        confirm: () => new Promise<boolean>(answer => setConfirmation({ language: !!language, answer })),
      });
    } catch (failure) {
      if (!controller.signal.aborted) toasts.show({ title: failure instanceof Error ? failure.message : String(failure), key: 'reload', kind: 'error' });
    } finally {
      signal?.removeEventListener('abort', abort);
      if (active.current === controller) active.current = null;
      setBusy(false); setConfirmation(null);
      if (root.current) root.current.inert = false;
      if (!controller.signal.aborted) restore();
    }
  };
  const register = useCallback((work: ReloadWork) => { works.add(work); return () => { works.delete(work); }; }, [works]);
  const settle = async () => {
    await Promise.all([...works].map(work => work.settle()));
    return ![...works].some(work => work.dirty());
  };
  return <ReloadContext value={{ busy, leave, settle, register }}>
    <div ref={root} className="header-reload-boundary" inert={busy || undefined}>{children}</div>
    <ModalDialog isOpen={!!confirmation} onOpenChange={open => { if (!open) confirmation?.answer(false); }}
      title={confirmation?.language ? t('언어 변경') : t('새로고침')}
      description={confirmation?.language ? t('언어를 바꾸면 작성 중인 내용이 사라질 수 있습니다. 계속할까요?') : t('새로고침하면 작성 중인 내용이 사라질 수 있습니다. 계속할까요?')}
      footer={<><Button autoFocus onPress={() => confirmation?.answer(false)}>{t('취소')}</Button>
        <Button variant="primary" onPress={() => confirmation?.answer(true)}>{confirmation?.language ? t('변경') : t('새로고침')}</Button></>}>{null}</ModalDialog>
  </ReloadContext>;
}
