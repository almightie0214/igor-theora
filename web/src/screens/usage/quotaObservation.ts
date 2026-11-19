import type { QuotaAccount } from './QuotaAccounts';
import { dateAt, quotaName } from './charts/time';

/** A transport/refresh failure applies even to untracked accounts. Provider row
 * errors only describe tracked observations; neither failure discards old values. */
export function quotaObservation(row: QuotaAccount | undefined, readError?: string) {
  const issue = readError || (row?.tracked !== false ? row?.error : undefined);
  if (!issue) return null;
  const at = dateAt(row?.observed_at) ? row!.observed_at : undefined;
  return { error: quotaName(issue), at };
}
