import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { applyLanguage, t } from '../../app/language';
import { QuotaAccounts } from './QuotaAccounts';
import { quotaRows } from './test-helpers';
import './charts/testData';

const localeTables = import.meta.glob<Record<string, string>>('../../../../core/lang/*/*.json', { eager: true, import: 'default' });

it.each(['en', 'zh-Hans', 'zh-Hant'])('places the exhausted-account time inside the %s translation and keeps its keyboard read', async locale => {
  const prefix = `../../../../core/lang/${locale}/`;
  const entries = Object.entries(localeTables).filter(([path]) => path.startsWith(prefix));
  if (entries.length === 0) throw new Error(`missing language tables for ${locale}`);
  const messages = Object.assign({}, ...entries.map(([, table]) => table)) as Record<string, string>;
  applyLanguage({ langCode: locale, languages: [], t: (id, ...args) => (messages[id] || id)
    .replace(/\{(\d+)\}/g, (_, index: string) => String(args[Number(index)])) });
  const until = '2026-01-01T01:00:00Z', now = Date.parse('2026-01-01T00:00:00Z');
  const selected: string[] = [], user = userEvent.setup();
  const { container, rerender } = render(<QuotaAccounts rows={[{ ...quotaRows()[0], state: 'exhausted', until }]}
    now={now} providers={[]} choose={key => selected.push(key)} />);
  await user.click(screen.getByRole('button', { name: t('한도 소진') }));
  const time = container.querySelector('time')!, sentence = time.closest('div')!;
  expect(sentence.textContent?.startsWith(locale === 'en' ? 'Until ' : '截至 ')).toBe(true);
  expect(time.dateTime).toBe(new Date(until).toISOString());
  time.closest('button')!.focus(); await user.keyboard('{Enter}');
  expect(time.textContent).toContain('KST'); expect(sentence.textContent?.startsWith(locale === 'en' ? 'Until ' : '截至 ')).toBe(true);
  rerender(<QuotaAccounts rows={[{ ...quotaRows()[0], state: 'exhausted', reason: 'credit: low', until }]}
    now={now} providers={[]} choose={key => selected.push(key)} />);
  expect(screen.getByRole('button', { name: t('크레딧 소진') }).getAttribute('aria-expanded')).toBe('true');
  expect(selected).toEqual([]);
});
