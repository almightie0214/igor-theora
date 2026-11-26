import { useEffect, useRef, useState } from 'react';
import { t } from '../../app/language';
import type { ToastStore } from '../../parts/surfaces';
import { installedWindowHost } from '../../shell/window-host';
import type { SettingsController } from '../settings/SettingsController';
import type { AccountsData, AccountView, LoginState, PortalLogin } from './accountsModel';
import { loginDone } from './accountsModel';

type LoginResult = { seq?: number; url?: string; code?: string };
type PortalRequest = { base: AccountsData; accepted: boolean };

/** POST identities and saved server observations own completion, never effect cleanup. */
export function useAccountLogins(controller: SettingsController, data: AccountsData, toasts: ToastStore) {
  const [login, setLogin] = useState<LoginState | null>(null);
  const [portalPending, setPortalPending] = useState<ReadonlySet<string>>(new Set());
  const active = useRef(false), seq = useRef<number | null>(null);
  const portals = useRef(new Map<string, PortalRequest>());
  const complete = () => {
    const saved = (controller.savedData() ?? {}) as AccountsData;
    if (active.current && loginDone(saved.login, seq.current)) {
      active.current = false; seq.current = null; setLogin(null);
      toasts.closeKey('login'); toasts.closeKey('login-pending');
    }
    for (const [key, request] of portals.current) {
      if (!request.accepted || saved === request.base || !saved.portal_logins?.[key] || saved.portal_logins[key].pending) continue;
      portals.current.delete(key);
      setPortalPending(current => new Set([...current].filter(item => item !== key)));
    }
  };
  useEffect(complete, [data, controller, toasts]);
  const connect = async (provider: string, account?: string) => {
    if (active.current) { toasts.show({ title: t('로그인이 진행 중이다'), key: 'login-pending', kind: 'info' }); return; }
    active.current = true; seq.current = null; setLogin({ seq: -1, active: true });
    const popup = openLogin();
    try {
      const result = await controller.track(controller.api.post<LoginResult>('/provider/connect', { provider, ...(account ? { account } : {}) }));
      seq.current = typeof result.seq === 'number' ? result.seq : null;
      announce(result, popup, toasts); complete();
    } catch (failure) {
      popup?.close(); active.current = false; seq.current = null; setLogin(null);
      toasts.closeKey('login'); toasts.closeKey('login-pending'); throw failure;
    }
  };
  const portal = async (view: AccountView) => {
    if (portals.current.has(view.key) || data.portal_logins?.[view.key]?.pending) return;
    const request = { base: (controller.savedData() ?? {}) as AccountsData, accepted: false };
    portals.current.set(view.key, request);
    setPortalPending(current => new Set(current).add(view.key));
    try {
      await controller.track(controller.api.post('/provider/portal', { provider: view.provider, key: view.key }));
      request.accepted = true; complete();
    } catch (failure) {
      portals.current.delete(view.key);
      setPortalPending(current => new Set([...current].filter(key => key !== view.key))); throw failure;
    }
  };
  const portalLogins: Readonly<Record<string, PortalLogin>> = {
    ...data.portal_logins, ...Object.fromEntries([...portalPending].map(key => [key, { pending: true }])),
  };
  return { login, connect, portal, portalLogins };
}

function openLogin(): Window | null {
  if (installedWindowHost()) return null;
  try { const popup = window.open('about:blank', '_blank'); if (popup) popup.opener = null; return popup; }
  catch { return null; }
}
function announce(result: LoginResult, popup: Window | null, toasts: ToastStore) {
  const url = result.url ?? '', code = result.code ?? '';
  if (url && popup) popup.location.href = url;
  else popup?.close();
  if ((!url || popup) && !code) return;
  const description = <>
    {url && !popup && <a href={url} target="_blank" rel="noopener noreferrer">{t('로그인 페이지 열기')}</a>}
    {code && <span>{t(' 인증 코드: {0}', code)}</span>}
  </>;
  toasts.show({ title: t('로그인'), key: 'login', kind: 'info', stay: true, description });
}
