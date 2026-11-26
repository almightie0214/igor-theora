import { useContext, useEffect, useMemo } from 'react';
import type { ReactNode } from 'react';
import { useReload } from '../../../header/ReloadBoundary';
import { useOptionalWorkspaceSummaryStore } from '../../workspace/summary';
import type { ChatSummary } from '../../workspace/types';
import { ComposeOwner, ComposeOwnerContext } from './owner';
import { BrowserComposeStorage, ComposeStorageContext } from './storage';

/** Draft work outlives Activity's screen effects; mounting this owner starts no network work. */
export function ComposeProvider({ children }: { children: ReactNode }) {
  const storage = useContext(ComposeStorageContext), { register } = useReload();
  const summary = useOptionalWorkspaceSummaryStore();
  const owner = useMemo(() => new ComposeOwner(storage ?? new BrowserComposeStorage()), [storage]);
  useEffect(() => register({ settle: () => owner.settle(), dirty: () => owner.dirty() }), [owner, register]);
  useEffect(() => {
    if (!summary) return;
    let lastChats: readonly ChatSummary[] | undefined;
    const sync = () => {
      const chats = summary.getInput().chats.data?.chats;
      if (chats === lastChats) return;
      lastChats = chats;
      if (chats) owner.observeGoalChats(chats);
    };
    sync();
    return summary.subscribe(sync);
  }, [summary, owner]);
  return <ComposeOwnerContext value={owner}>{children}</ComposeOwnerContext>;
}
