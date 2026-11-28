import { act, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { useState } from 'react';
import { deferred } from '../../data/test-helpers';
import { RolePicker } from './RolePicker';
import type { ModelCatalog, ModelChoice } from './types';
import { mountCompare } from './test-helpers';

async function pick(scope: HTMLElement, role: string, model: string) {
  const user = userEvent.setup();
  const [provider, name] = model.split('/');
  const groupName = provider === 'claude' ? 'Claude' : 'Codex';
  await user.click(within(scope).getByRole('button', { name: new RegExp(role), expanded: false }));
  const group = await screen.findByRole('group', { name: groupName });
  await user.click(within(group).getByRole('option', { name }));
}
async function fillPlan() {
  const user = userEvent.setup();
  await user.click(await screen.findByRole('button', { name: '비교 만들기' }));
  const dialog = screen.getByRole('dialog', { name: '비교 만들기' });
  const arms = within(dialog).getAllByRole('region', { name: /^arm / });
  await user.clear(within(dialog).getByLabelText('제목')); await user.type(within(dialog).getByLabelText('제목'), '샘플 비교');
  await pick(dialog, '심판', 'claude/grade');
  for (const arm of arms) await pick(arm, '구현자', 'codex/impl');
  await user.click(await within(dialog).findByRole('checkbox', { name: /Original task/ }));
  return { dialog, arms, user };
}

it('registers grader, implementers, optional reviewer, Fast, tools and contract path in one source-scoped request', async () => {
  const { state, calls } = mountCompare(); const { dialog, arms, user } = await fillPlan();
  await pick(arms[0], '리뷰어', 'claude/review');
  await user.click(within(arms[0]).getByRole('checkbox', { name: 'delegate' }));
  await user.type(within(arms[0]).getByRole('textbox', { name: '계약 폴더 (선택)' }), 'experiments/contracts');
  await user.click(within(arms[0]).getByRole('button', { name: '빠른 모드' }));
  const response = deferred<Response>(); state.post = response.promise;
  await user.click(within(dialog).getByRole('button', { name: '등록' }));
  await user.keyboard('{Escape}'); expect(screen.getByRole('dialog')).toBe(dialog);
  expect(within(dialog).getByRole('button', { name: '취소' }).hasAttribute('disabled')).toBe(true);
  expect(calls.filter(call => call.method === 'POST')).toEqual([{ path: '/compare/add?project=B', method: 'POST', body: {
    title: '샘플 비교', grader: [{ provider: 'claude', model: 'grade', effort: 'high', service_tier: 'default' }],
    arms: { a: { implementer: [{ provider: 'codex', model: 'impl', effort: 'high', service_tier: 'priority' }],
      reviewer: [{ provider: 'claude', model: 'review', effort: 'high', service_tier: 'default' }], without: ['delegate'], contracts: 'experiments/contracts' },
    b: { implementer: [{ provider: 'codex', model: 'impl', effort: 'high', service_tier: '' }] } }, tasks: ['G-9/T-2'],
  } }]);
  await act(async () => response.resolve(Response.json({ goal: 'G-12' })));
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  expect(window.location.pathname + window.location.search).toBe('/compare/report/G-12?project=B');
});

it('validates required choices, duplicate arms and Task selection without posting; optional reviewer can be cleared', async () => {
  const { calls } = mountCompare(), user = userEvent.setup();
  await user.click(await screen.findByRole('button', { name: '비교 만들기' }));
  const dialog = screen.getByRole('dialog'), arms = within(dialog).getAllByRole('region', { name: /^arm / });
  const submit = () => user.click(within(dialog).getByRole('button', { name: '등록' }));
  await submit(); expect((await screen.findByRole('alert')).textContent).toContain('각 arm의 모델을 선택하세요.');
  for (const arm of arms) await pick(arm, '구현자', 'codex/impl');
  await submit(); expect(screen.getByRole('alert').textContent).toContain('심판 모델을 선택하세요.');
  await pick(dialog, '심판', 'claude/grade');
  await submit(); expect(screen.getByRole('alert').textContent).toContain('Task를 선택하세요.');
  await user.click(within(dialog).getByRole('checkbox', { name: /Original task/ }));
  const name = within(arms[1]).getByRole('textbox', { name: '이름' }); await user.clear(name); await user.type(name, 'a');
  await submit(); expect(screen.getByRole('alert').textContent).toContain('arm 이름이 중복됩니다.');
  expect(calls.filter(call => call.method === 'POST')).toHaveLength(0);
  await user.clear(name); await user.type(name, 'b');
  const title = within(dialog).getByRole('textbox', { name: '제목' }) as HTMLInputElement;
  const original = title.value;
  await user.clear(title); await user.type(title, '   '); await submit();
  expect(screen.getByRole('alert').textContent).toContain('제목은 줄바꿈 없이 1~40자로 입력하세요.');
  expect(calls.filter(call => call.method === 'POST')).toHaveLength(0);
  await user.clear(title); await user.type(title, original);
  await pick(arms[0], '리뷰어', 'claude/review');
  await user.click(within(arms[0]).getByRole('button', { name: '실행 설정 리뷰어 사용' }));
  await submit();
  const write = calls.find(call => call.method === 'POST')!;
  expect((write.body as { arms: { a: object } }).arms.a).not.toHaveProperty('reviewer');
});

it('keeps the full draft and focus through SSE and failed writes, then retries once', async () => {
  const { state, calls, store } = mountCompare(); const { dialog, arms, user } = await fillPlan();
  const field = within(arms[0]).getByRole('textbox', { name: '계약 폴더 (선택)' });
  await user.type(field, 'my/contracts');
  act(() => { store.rows({ source: 'B', tasks: [{ goal: 'g', id: 't', status: 'running' }] }); store.tables({ project: 'B', tables: ['tasks'] }); });
  expect(document.activeElement).toBe(field); expect((field as HTMLInputElement).value).toBe('my/contracts');
  state.status = 409;
  await user.click(within(dialog).getByRole('button', { name: '등록' }));
  expect((await screen.findByRole('alert')).textContent).toContain('write refused');
  expect((field as HTMLInputElement).value).toBe('my/contracts');
  state.status = 200;
  await user.click(within(dialog).getByRole('button', { name: '등록' }));
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  expect(calls.filter(call => call.method === 'POST')).toHaveLength(2);
});

it('retains cross-search selections, ignores stale candidates, and appends pages without losing tool selections', async () => {
  const { state, calls } = mountCompare(), user = userEvent.setup();
  state.candidates.total = 51;
  await user.click(await screen.findByRole('button', { name: '비교 만들기' }));
  const dialog = screen.getByRole('dialog');
  await user.click(await within(dialog).findByRole('checkbox', { name: /Original task/ }));
  const delayed = deferred<Response>();
  state.candidateReply = async url => {
    if (url.searchParams.get('q') === 'x') return delayed.promise;
    return Response.json({ rows: [{ goal: 'other', id: 'two', title: 'New match', touches: 2 }], total: 51, without_tools: ['delegate', 'run'] });
  };
  const search = within(dialog).getByRole('textbox', { name: '완료 Task 검색' });
  await user.type(search, 'xy');
  await within(dialog).findByRole('checkbox', { name: /New match/ });
  await act(async () => delayed.resolve(Response.json({ rows: [{ goal: 'stale', id: 'no', title: 'Stale match', touches: 1 }], total: 1, without_tools: [] })));
  expect(within(dialog).queryByRole('checkbox', { name: /Stale match/ })).toBeNull();
  await user.click(within(dialog).getByRole('checkbox', { name: /New match/ }));
  expect(within(dialog).getByText('선택 2개')).toBeTruthy();
  await user.click(within(dialog).getAllByRole('checkbox', { name: 'delegate' })[0]);
  state.candidateReply = async () => Response.json({ rows: [{ goal: 'third', id: 'three', title: 'Next page', touches: 1 }], total: 51, without_tools: ['delegate', 'run'] });
  await user.click(within(dialog).getByRole('button', { name: '더 보기' }));
  await within(dialog).findByRole('checkbox', { name: /Next page/ });
  expect((within(dialog).getByRole('checkbox', { name: /New match/ }) as HTMLInputElement).checked).toBe(true);
  expect((within(dialog).getAllByRole('checkbox', { name: 'delegate' })[0] as HTMLInputElement).checked).toBe(true);
  expect(calls.at(-1)?.path).toBe('/api/compare/candidates?q=xy&page=2&project=B');
});

it.each([2, 3])('retries only the failed candidate page %s and preserves successful pages and selections', async failedPage => {
  const { state, calls, show } = mountCompare(), user = userEvent.setup();
  const reads = new Map<number, number>(), retry = deferred<Response>();
  state.candidateReply = async url => {
    const page = Number(url.searchParams.get('page'));
    reads.set(page, (reads.get(page) ?? 0) + 1);
    if (page === failedPage) return reads.get(page) === 1
      ? Response.json({ error: 'page unavailable' }, { status: 500 }) : retry.promise;
    if (reads.get(page)! > 1) return Response.json({ error: 'successful page was reloaded' }, { status: 500 });
    return Response.json({ rows: [{ goal: 'source', id: String(page), title: `Page ${page}`, touches: 1 }],
      page, total: failedPage * 50, without_tools: ['delegate', 'run'] });
  };
  await user.click(await screen.findByRole('button', { name: '비교 만들기' }));
  const first = await screen.findByRole('checkbox', { name: /Page 1/ });
  await user.click(first);
  await user.click(screen.getAllByRole('checkbox', { name: 'delegate' })[0]);
  for (let page = 2; page <= failedPage; page++) {
    await user.click(screen.getByRole('button', { name: '더 보기' }));
    if (page < failedPage) await screen.findByRole('checkbox', { name: new RegExp(`Page ${page}`) });
  }
  expect((await screen.findByRole('alert')).textContent).toContain('page unavailable');
  const before = calls.length;
  await user.click(screen.getByRole('button', { name: '다시 시도' }));
  expect(calls.slice(before)).toEqual([{ path: `/api/compare/candidates?q=&page=${failedPage}&project=B`, method: 'GET', body: undefined }]);
  expect((first as HTMLInputElement).checked).toBe(true);
  await act(async () => retry.resolve(Response.json({ rows: [{ goal: 'source', id: String(failedPage), title: `Page ${failedPage}`, touches: 1 }],
    page: failedPage, total: failedPage * 50, without_tools: ['delegate', 'run'] })));
  await screen.findByRole('checkbox', { name: new RegExp(`Page ${failedPage}`) });
  expect(screen.getByRole('checkbox', { name: /Page 1/ })).toBe(first);
  expect((first as HTMLInputElement).checked).toBe(true);
  expect((screen.getAllByRole('checkbox', { name: 'delegate' })[0] as HTMLInputElement).checked).toBe(true);
  expect(screen.queryByRole('alert')).toBeNull();
  const beforeReturn = calls.length;
  show(false);
  show(true);
  // Already-succeeded candidate pages are not reloaded on a clean Activity return.
  expect(calls).toHaveLength(beforeReturn);
  expect(screen.getByRole('button', { name: /심판/, expanded: false })).toBeTruthy();
  expect(screen.getByRole('textbox', { name: '제목' })).toBeTruthy();
  expect((screen.getByRole('checkbox', { name: /Page 1/ }) as HTMLInputElement).checked).toBe(true);
});

it('recovers a failed candidate read in place without showing a false empty result', async () => {
  const { state } = mountCompare(), user = userEvent.setup();
  state.candidateReply = async () => Response.json({ error: 'candidates unavailable' }, { status: 500 });
  await user.click(await screen.findByRole('button', { name: '비교 만들기' }));
  expect((await screen.findByRole('alert')).textContent).toContain('candidates unavailable');
  expect(screen.queryByText('비교 가능한 완료 Task가 없습니다')).toBeNull();
  state.candidateReply = null;
  await user.click(screen.getByRole('button', { name: '다시 시도' }));
  await screen.findByRole('checkbox', { name: /Original task/ });
  expect(screen.queryByRole('alert')).toBeNull();
});

it('adds and removes arms with a minimum of two and cancels without a write', async () => {
  const { calls } = mountCompare(), user = userEvent.setup();
  const opener = await screen.findByRole('button', { name: '비교 만들기' }); await user.click(opener);
  const dialog = screen.getByRole('dialog');
  expect(within(dialog).getAllByRole('button', { name: '삭제' }).every(button => button.hasAttribute('disabled'))).toBe(true);
  await user.click(within(dialog).getByRole('button', { name: 'arm 추가' }));
  expect(within(dialog).getAllByRole('region', { name: /^arm / })).toHaveLength(3);
  await user.click(within(dialog).getAllByRole('button', { name: '삭제' })[2]);
  expect(within(dialog).getAllByRole('region', { name: /^arm / })).toHaveLength(2);
  await user.keyboard('{Escape}'); await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  await waitFor(() => expect(document.activeElement).toBe(opener));
  expect(calls.filter(call => call.method === 'POST')).toHaveLength(0);
});

it('uses the project prefix from /api/projects (HeaderServices) for candidate Goal labels when creating a comparison', async () => {
  mountCompare('/compare?project=B', undefined, [{ id: 'A', name: 'Alpha', prefix: 'AL' }, { id: 'B', name: 'Beta', prefix: 'AW' }]);
  const user = userEvent.setup();
  await user.click(await screen.findByRole('button', { name: '비교 만들기' }));
  const dialog = screen.getByRole('dialog');
  expect(await within(dialog).findByRole('checkbox', { name: /AW-9\/T-2 \| Original task/ })).toBeTruthy();
  expect(within(dialog).queryByRole('checkbox', { name: /G-9\/T-2/ })).toBeNull();
});

it('groups model options by connected provider and omits disconnected providers', async () => {
  mountCompare();
  const user = userEvent.setup();
  await user.click(await screen.findByRole('button', { name: '비교 만들기' }));
  const dialog = screen.getByRole('dialog', { name: '비교 만들기' });
  await user.click(within(dialog).getByRole('button', { name: /심판/, expanded: false }));
  const codex = await screen.findByRole('group', { name: 'Codex' });
  const claude = screen.getByRole('group', { name: 'Claude' });
  expect(within(codex).getByRole('option', { name: 'impl' })).toBeTruthy();
  expect(within(claude).getByRole('option', { name: 'grade' })).toBeTruthy();
  expect(screen.queryByRole('group', { name: 'xAI' })).toBeNull();
  expect(screen.queryByRole('option', { name: 'disconnected-model' })).toBeNull();
});

it('reads only saved /api/settings, scopes efforts and confirmed Fast per model, preserves unlisted effort, and keeps dialog open on inner menu Escape', async () => {
  const { calls } = mountCompare(), user = userEvent.setup();
  await user.click(await screen.findByRole('button', { name: '비교 만들기' }));
  const dialog = screen.getByRole('dialog', { name: '비교 만들기' });
  await within(dialog).findByRole('checkbox', { name: /Original task/ });
  expect(calls.some(call => call.path === '/api/settings')).toBe(true);
  expect(calls.some(call => call.path === '/api/settings/models')).toBe(false);

  // Pressing Escape inside an inner model selection listbox closes only the menu, not the outer dialog.
  const graderBtn = within(dialog).getByRole('button', { name: /심판/, expanded: false });
  await user.click(graderBtn);
  expect(await screen.findByRole('listbox')).toBeTruthy();
  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('listbox')).toBeNull());
  expect(screen.getByRole('dialog', { name: '비교 만들기' })).toBe(dialog);

  // RolePicker shows per-model effort levels, confirmed Fast only, and keeps out-of-list effort across model switch.
  const catalog: ModelCatalog = {
    codex: [
      { id: 'wide', reasoning_efforts: ['low', 'high', 'xhigh'], service_tiers: [{ id: 'priority', name: 'Fast' }] },
      { id: 'narrow', reasoning_efforts: ['low', 'medium'], service_tiers: [{ id: 'priority', name: 'Fast' }], capability_lookup_failed: true },
    ],
    claude: [{ id: 'limited', reasoning_efforts: ['low', 'high'] }],
  };
  const providers = [
    { id: 'codex', name: 'Codex', connected: true },
    { id: 'claude', name: 'Claude', connected: true },
  ];
  function PickerHost() {
    const [value, setValue] = useState<ModelChoice | null>(null);
    return <><RolePicker label="구현자" models={catalog} providers={providers} value={value} onChange={setValue} />
      <output data-testid="choice">{JSON.stringify(value)}</output></>;
  }
  const view = render(<PickerHost />);
  const host = within(view.container);
  await pick(view.container, '구현자', 'codex/wide');
  expect(host.getByRole('button', { name: '빠른 모드' })).toBeTruthy();

  await user.click(host.getByRole('button', { name: /추론/, expanded: false }));
  expect(screen.getAllByRole('option').map(opt => opt.textContent)).toEqual(['low', 'high', 'xhigh']);
  await user.click(screen.getByRole('option', { name: 'xhigh' }));
  expect(JSON.parse(view.getByTestId('choice').textContent || '{}').effort).toBe('xhigh');

  // Switching to claude/limited (no Fast, no xhigh) hides Fast and preserves unlisted xhigh effort with note.
  await pick(view.container, '구현자', 'claude/limited');
  expect(host.queryByRole('button', { name: '빠른 모드' })).toBeNull();
  expect(JSON.parse(view.getByTestId('choice').textContent || '{}').effort).toBe('xhigh');
  expect(view.container.textContent).toContain('xhigh · 지원 목록에 없음');

  // Switching to codex/narrow (capability_lookup_failed) hides unconfirmed Fast and keeps xhigh.
  await pick(view.container, '구현자', 'codex/narrow');
  expect(host.queryByRole('button', { name: '빠른 모드' })).toBeNull();
  expect(JSON.parse(view.getByTestId('choice').textContent || '{}').effort).toBe('xhigh');
});
