import { act, screen, within } from '@testing-library/react';
import { expect, it } from 'vitest';
import { mount, providerRows } from './test-helpers';

it.each(['agy', 'claudecode'])('shows %s as one standard CLI provider with terminal login instructions', async id => {
  const providers = providerRows.map(provider => ({ ...provider, connected: provider.id === id ? true : provider.connected }));
  const f = await mount(undefined, undefined, false, providers);
  const provider = providers.find(item => item.id === id)!;
  const row = screen.getByText(provider.name!).closest<HTMLElement>('[role="row"]')!;
  expect(within(row).getByText('연결됨')).toBeTruthy();
  expect(within(row).getByText(`터미널에서 ${provider.command}를 실행해 로그인할 수 있습니다.`)).toBeTruthy();
  expect(within(row).queryByRole('button', { name: '추가' })).toBeNull();
  expect(within(row).queryByRole('button', { name: '연결 해제' })).toBeNull();
  act(() => f.store.rows({ source: 'A', providers: providers.map(item => ({ ...item, connected: item.id === id ? false : item.connected })) }));
  expect(within(row).getByText('연결 안 됨')).toBeTruthy();
  expect(within(row).getByText(`CLI를 설치하고 PATH에 추가한 뒤 터미널에서 ${provider.command}를 실행해 로그인하세요.`)).toBeTruthy();
  expect(f.posts()).toEqual([]);
});
