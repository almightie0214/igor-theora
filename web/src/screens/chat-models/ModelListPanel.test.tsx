import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { applyLanguage } from '../../app/language';
import { ModelListPanel } from './ModelListPanel';
import { modelOptions } from './model-calc';
import type { ModelChoice } from './types';

applyLanguage({ langCode: 'ko', languages: [], t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, n: string) => String(args[Number(n)])) });
const groups = modelOptions([
  { id: 'codex', name: 'OpenAI', connected: true },
  { id: 'claude', name: 'Anthropic', connected: true },
], { codex: [{ id: 'Alpha' }, { id: 'Beta' }], claude: [{ id: 'Alpha' }, { id: 'Zeta' }] }, { provider: 'codex', model: 'Beta' });

function active(input: HTMLElement) {
  return document.getElementById(input.getAttribute('aria-activedescendant') || '');
}

it('names search, provider groups and saved selection; arrows/Home/End only move the active candidate', async () => {
  const user = userEvent.setup();
  const picks: Pick<ModelChoice, 'provider' | 'model'>[] = [];
  render(<ModelListPanel groups={groups} onSelect={value => picks.push(value)} />);
  const input = screen.getByRole('searchbox', { name: '모델 검색' });
  expect(screen.getByRole('listbox', { name: '모델' })).toBeTruthy();
  expect(within(screen.getByRole('group', { name: 'OpenAI' })).getAllByRole('option')).toHaveLength(2);
  expect(within(screen.getByRole('group', { name: 'Anthropic' })).getAllByRole('option')).toHaveLength(2);
  expect(screen.getByRole('option', { selected: true }).getAttribute('aria-label')).toBe('codex / Beta');
  await user.click(input);
  await user.keyboard('{Home}');
  expect(active(input)?.getAttribute('aria-label')).toBe('codex / Alpha');
  await user.keyboard('{ArrowDown}');
  expect(active(input)?.getAttribute('aria-label')).toBe('codex / Beta');
  await user.keyboard('{End}');
  expect(active(input)?.getAttribute('aria-label')).toBe('claude / Zeta');
  await user.keyboard('{ArrowUp}');
  expect(active(input)?.getAttribute('aria-label')).toBe('claude / Alpha');
  expect(screen.getByRole('option', { selected: true }).getAttribute('aria-label')).toBe('codex / Beta');
  expect(picks).toEqual([]);
  await user.keyboard('{Enter}');
  expect(picks).toEqual([{ provider: 'claude', model: 'Alpha' }]);
});

it('reselects the current model by click and Enter once each, not on candidate updates', async () => {
  const user = userEvent.setup();
  const picks: unknown[] = [];
  const onSelect = (value: unknown) => picks.push(value);
  const { rerender } = render(<ModelListPanel groups={groups} onSelect={onSelect} />);
  await user.click(screen.getByRole('option', { name: 'codex / Beta' }));
  expect(picks).toEqual([{ provider: 'codex', model: 'Beta' }]);
  await user.click(screen.getByRole('searchbox'));
  await user.keyboard('{Home}{ArrowDown}{Enter}');
  expect(picks).toEqual([{ provider: 'codex', model: 'Beta' }, { provider: 'codex', model: 'Beta' }]);
  const latestPicks: unknown[] = [];
  const latestOnSelect = (value: unknown) => latestPicks.push(value);
  rerender(<ModelListPanel groups={groups} onSelect={latestOnSelect} />);
  expect(latestPicks).toEqual([]);
  await user.click(screen.getByRole('option', { name: 'codex / Beta' }));
  expect(latestPicks).toEqual([{ provider: 'codex', model: 'Beta' }]);
  expect(picks).toHaveLength(2);
  await user.click(screen.getByRole('searchbox'));
  await user.keyboard('{Home}{ArrowDown}{Enter}');
  expect(latestPicks).toEqual([{ provider: 'codex', model: 'Beta' }, { provider: 'codex', model: 'Beta' }]);
  expect(picks).toHaveLength(2);
  rerender(<ModelListPanel groups={groups.map(group => ({ ...group, options: [...group.options] }))} onSelect={latestOnSelect} pc />);
  expect(latestPicks).toHaveLength(2);
});

it('filters case-insensitively by model or provider, preserves search on updates, and exposes zero results', async () => {
  const user = userEvent.setup();
  const picks: unknown[] = [];
  const onSelect = (value: unknown) => picks.push(value);
  const { rerender } = await act(async () => render(<ModelListPanel groups={groups} onSelect={onSelect} />));
  const input = screen.getByRole('searchbox', { name: '모델 검색' }) as HTMLInputElement;
  await act(async () => { await user.type(input, 'ALpHa'); });
  expect(screen.getAllByRole('option').map(option => option.getAttribute('aria-label'))).toEqual(['codex / Alpha', 'claude / Alpha']);
  expect(screen.getByRole('status').textContent).toBe('2개');
  await act(async () => rerender(<ModelListPanel groups={[groups[1]]} onSelect={onSelect} pc />));
  expect(input.value).toBe('ALpHa');
  expect(document.activeElement).toBe(input);
  expect(screen.getAllByRole('option')).toHaveLength(1);
  await user.keyboard('{Control>}a{/Control}{Backspace}CLAUDE');
  expect(screen.getAllByRole('option')).toHaveLength(2);
  await act(async () => { await user.type(input, ' missing'); });
  expect(screen.queryAllByRole('option').filter(option => option.hasAttribute('aria-selected'))).toHaveLength(0);
  expect(screen.getByRole('status').textContent).toBe('0개');
  expect(screen.getByText('일치하는 모델 없음')).toBeTruthy();
  await act(async () => { await user.keyboard('{ArrowDown}{Enter}'); });
  expect(picks).toEqual([]);
  await act(async () => rerender(<ModelListPanel groups={[]} onSelect={onSelect} />));
  await user.keyboard('{Control>}a{/Control}{Backspace}');
  expect(screen.getByRole('status').textContent).toBe('0개');
  expect(screen.getByText('일치하는 모델 없음')).toBeTruthy();
});

it('does not confirm composing Enter and lets the parent own list Escape without clearing the query', async () => {
  const user = userEvent.setup();
  const picks: unknown[] = [];
  let escapes = 0, outerEscapes = 0;
  render(<div onKeyDown={event => { if (event.key === 'Escape') outerEscapes++; }}>
    <ModelListPanel groups={groups} onSelect={value => picks.push(value)} onEscape={() => escapes++} />
  </div>);
  const input = screen.getByRole('searchbox') as HTMLInputElement;
  await user.type(input, 'Beta');
  await user.keyboard('{Home}');
  await waitFor(() => expect(active(input)?.getAttribute('aria-label')).toBe('codex / Beta'));
  fireEvent.compositionStart(input);
  await user.keyboard('{Enter}{Escape}');
  expect(picks).toEqual([]);
  expect(escapes).toBe(0);
  expect(outerEscapes).toBe(0);
  fireEvent.compositionEnd(input);
  fireEvent.keyDown(input, { key: 'Enter', isComposing: true });
  fireEvent.keyUp(input, { key: 'Enter', isComposing: true });
  expect(picks).toEqual([]);
  await user.keyboard('{Escape}');
  expect(escapes).toBe(1);
  expect(outerEscapes).toBe(0);
  expect(input.value).toBe('Beta');
  await user.keyboard('{Enter}');
  expect(picks).toEqual([{ provider: 'codex', model: 'Beta' }]);
});
