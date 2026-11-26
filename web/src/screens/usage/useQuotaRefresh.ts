import { useCallback, useEffect, useRef, useState } from 'react';
import { t } from '../../app/language';
import { useApi } from '../../data';
import type { QuotaAccount } from './QuotaAccounts';

export function useQuotaRefresh(rows: readonly QuotaAccount[] | undefined, visible: boolean, engine?: string) {
  const api = useApi(), pendingAt = useRef(0), refreshSeq = useRef(0), entered = useRef(false), alive = useRef(false);
  const [pending, setPending] = useState(false), [error, setError] = useState('');
  const finish = useCallback(() => { pendingAt.current = 0; refreshSeq.current++; setPending(false); }, []);
  const refresh = useCallback(() => {
    if (!visible || !engine || engine === 'stopped' || pendingAt.current) return;
    const seq = ++refreshSeq.current;
    pendingAt.current = Date.now(); setPending(true); setError('');
    void api.post('/quota/refresh', {}).catch(failure => {
      if (refreshSeq.current !== seq) return;
      pendingAt.current = 0;
      if (alive.current) { setPending(false); setError(`${t('조회 실패')} · ${failure instanceof Error ? failure.message : String(failure)}`); }
    });
  }, [api, engine, visible]);
  useEffect(() => {
    alive.current = true;
    return () => { alive.current = false; entered.current = false; };
  }, []);
  useEffect(() => {
    if (!visible) { entered.current = false; return; }
    if (!engine || !rows || entered.current) return;
    entered.current = true;
    if (pendingAt.current && Date.now() - pendingAt.current >= 30000) finish();
    refresh();
  }, [visible, engine, rows, refresh, finish]);
  useEffect(() => {
    if (!visible || !rows || !pendingAt.current) return;
    const tracked = rows.filter(row => row.connected && row.tracked !== false);
    if (!tracked.length || tracked.some(row => [row.observed_at, row.error_at].some(at => Date.parse(at || '') > pendingAt.current))) finish();
  }, [rows, visible, pending, finish]);
  useEffect(() => {
    if (!visible || !pending || !pendingAt.current || engine === 'stopped') return;
    const timer = setTimeout(() => { finish(); setError(t('조회 시간 초과')); }, Math.max(0, 30000 - (Date.now() - pendingAt.current)));
    return () => clearTimeout(timer);
  }, [pending, visible, engine, finish]);
  useEffect(() => {
    if (!visible || !rows || engine === 'stopped') return;
    const next = Math.min(...rows.filter(row => row.connected && row.tracked !== false).flatMap(row => row.windows ?? [])
      .map(window => Date.parse(window.resets_at)).filter(at => at > Date.now()));
    if (!Number.isFinite(next)) return;
    const timer = setTimeout(refresh, Math.min(next - Date.now() + 1000, 2 ** 31 - 1));
    return () => clearTimeout(timer);
  }, [rows, visible, engine, refresh]);
  return { pending, error, retry: refresh };
}
