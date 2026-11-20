import { useRef, useState } from 'react';
import type { ToastStore } from '../../parts/surfaces';
import type { SettingsController } from '../settings/SettingsController';
import { message } from '../settings/SettingsController';
import { sameAccounts } from './accountsModel';
import type { AccountRow, AccountsData } from './accountsModel';

type Intent = { keys: readonly string[]; base: readonly AccountRow[]; accepted: boolean };
const providerKeys = (accounts: readonly AccountRow[], provider: string) => accounts.filter(row => row.provider === provider).map(row => row.key);
function omit(current: Readonly<Record<string, Intent>>, provider: string) {
  const next = { ...current }; delete next[provider]; return next;
}

/** Each preview belongs to one queued request and its exact starting account set. */
export function useAccountOrder(controller: SettingsController, accounts: readonly AccountRow[], toasts: ToastStore) {
  const [intents, setIntents] = useState<Readonly<Record<string, Intent>>>({});
  const [seen, setSeen] = useState(accounts);
  const queue = useRef(new Map<string, Intent>()), passing = useRef(false);
  if (seen !== accounts) {
    setSeen(accounts);
    const kept = Object.entries(intents).filter(([provider, intent]) =>
      !intent.accepted && sameAccounts(intent.keys, providerKeys(accounts, provider)));
    if (kept.length !== Object.keys(intents).length) setIntents(Object.fromEntries(kept));
  }
  const saved = () => ((controller.savedData() ?? {}) as AccountsData).accounts ?? [];
  const flush = async () => {
    if (passing.current) return;
    passing.current = true;
    try {
      while (queue.current.size) {
        const [provider, intent] = queue.current.entries().next().value!;
        queue.current.delete(provider);
        if (!sameAccounts(intent.keys, providerKeys(saved(), provider))) {
          setIntents(current => current[provider] === intent ? omit(current, provider) : current); continue;
        }
        await controller.track(controller.api.post('/provider/order', { provider, accounts: intent.keys }));
        setIntents(current => {
          if (current[provider] !== intent) return current;
          return saved() !== intent.base ? omit(current, provider) : { ...current, [provider]: { ...intent, accepted: true } };
        });
      }
    } catch (failure) {
      queue.current.clear(); setIntents({}); toasts.show({ title: message(failure), key: 'provider-order', kind: 'error' });
    } finally { passing.current = false; }
  };
  const reorder = (provider: string, keys: readonly string[]) => {
    const base = saved();
    if (!sameAccounts(keys, providerKeys(base, provider))) return;
    const intent = { keys, base, accepted: false };
    setIntents(current => ({ ...current, [provider]: intent })); queue.current.set(provider, intent); void flush();
  };
  return { orders: Object.fromEntries(Object.entries(intents).map(([provider, intent]) => [provider, intent.keys])), reorder };
}
