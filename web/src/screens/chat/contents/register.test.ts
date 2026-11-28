import { act, renderHook, waitFor } from '@testing-library/react';
import { createElement, type ReactNode } from 'react';
import { afterEach, beforeEach, expect, it } from 'vitest';
import { applyLanguage } from '../../../app/language';
import { readFixture } from '../../workspace/test-harness';
import { useDraftRegister } from './register';

beforeEach(() => {
  applyLanguage({
    langCode: 'ko',
    languages: [],
    t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, index: string) => String(args[Number(index)])),
  });
});

afterEach(() => {
  applyLanguage({ langCode: 'ko', languages: [], t: id => id });
});

it('posts draft D-<k> payload to /design/register, displays returned Goal id, and handles retry on failure', async () => {
  const calls: { path: string; body: unknown }[] = [];
  let failOnce = true;
  const f = readFixture(async (path, init) => {
    calls.push({ path: String(path), body: init.body ? JSON.parse(String(init.body)) : null });
    if (failOnce) {
      failOnce = false;
      return Response.json({ error: '등록 준비가 된 판본이 아닙니다.' }, { status: 409 });
    }
    return Response.json({ goal: 'G-12' });
  });
  const wrapper = ({ children }: { children: ReactNode }) => createElement(f.Wrapper, null, children);

  const { result, rerender } = renderHook(
    ({ fresh, revision }: { fresh: boolean; revision: number }) =>
      useDraftRegister({
        project: 'B',
        chatId: 8,
        draft: { id: 'D-2', revision, ready: true },
        fresh,
      }),
    { wrapper, initialProps: { fresh: false, revision: 3 } },
  );

  expect(result.current.disabled).toBe(true);
  rerender({ fresh: true, revision: 3 });
  expect(result.current.disabled).toBe(false);

  await act(async () => {
    result.current.submit();
  });
  await waitFor(() => expect(result.current.error).toBe('등록 준비가 된 판본이 아닙니다.'));
  expect(calls).toEqual([{ path: '/design/register?project=B', body: { chat: 8, draft: 'D-2', revision: 3 } }]);
  expect(result.current.disabled).toBe(false);

  await act(async () => {
    result.current.submit();
  });
  await waitFor(() => expect(result.current.result).toBe('Goal G-12를 등록했습니다.'));
  expect(calls[1]).toEqual({ path: '/design/register?project=B', body: { chat: 8, draft: 'D-2', revision: 3 } });
  expect(result.current.disabled).toBe(true);
});
