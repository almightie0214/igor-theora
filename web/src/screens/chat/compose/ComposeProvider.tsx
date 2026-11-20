import { useContext, useEffect, useMemo } from 'react';
import type { ReactNode } from 'react';
import { useReload } from '../../../header/ReloadBoundary';
import { ComposeOwner, ComposeOwnerContext } from './owner';
import { BrowserComposeStorage, ComposeStorageContext } from './storage';

/** Draft work outlives Activity's screen effects; mounting this owner starts no network work. */
export function ComposeProvider({ children }: { children: ReactNode }) {
  const storage = useContext(ComposeStorageContext), { register } = useReload();
  const owner = useMemo(() => new ComposeOwner(storage ?? new BrowserComposeStorage()), [storage]);
  useEffect(() => register({ settle: () => owner.settle(), dirty: () => owner.dirty() }), [owner, register]);
  return <ComposeOwnerContext value={owner}>{children}</ComposeOwnerContext>;
}
