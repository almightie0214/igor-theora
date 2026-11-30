import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { applyLanguage } from '../../app/language';
import { ChatContextText } from './index';

const initLang = () => applyLanguage({
  langCode: 'ko', languages: [],
  t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, n: string) => String(args[Number(n)])),
});

it('입력창 아래 줄의 문맥 표시는 키보드로 출처까지 읽고 옆 보내기를 대신 실행하지 않는다', async () => {
  initLang();
  let sends = 0;
  render(<>
    <ChatContextText model={{ provider: 'codex', model: 'Beta', effort: 'high' }} models={{}}
      context={{ context_model: 'codex/Beta', context_used: 6000, context_window: 12000, context_turn: 3 }} />
    <button onClick={() => { sends++; }}>보내기</button>
  </>);
  expect(screen.getByText('문맥 50%')).toBeTruthy();
  expect(screen.queryByRole('img')).toBeNull();
  const user = userEvent.setup();
  await user.tab();
  expect(document.activeElement).toBe(screen.getByRole('note', { name: '컨텍스트 · 6.0k / 12.0k · 50% · 마지막 완료 요청 · 턴 3 · codex/Beta' }));
  expect(await screen.findByRole('tooltip')).toBeTruthy();
  await user.keyboard('{Enter}');
  expect(sends).toBe(0);
  await user.tab();
  expect(document.activeElement).toBe(screen.getByRole('button', { name: '보내기' }));
  await user.keyboard('{Enter}');
  expect(sends).toBe(1);
});

it.each([
  { name: '미측정', context: null, text: '문맥 —', dot: null },
  { name: '75% 경고', context: { context_model: 'codex/Beta', context_used: 9000, context_window: 12000, context_turn: 4 }, text: '문맥 75%', dot: { label: '경고', variant: 'warning' } },
  { name: '90% 위험', context: { context_model: 'codex/Beta', context_used: 10800, context_window: 12000, context_turn: 5 }, text: '문맥 90%', dot: { label: '위험', variant: 'error' } },
])('문맥 표시 상태: $name', ({ context, text, dot }) => {
  initLang();
  render(<ChatContextText model={{ provider: 'codex', model: 'Beta', effort: 'high' }} models={{}} context={context} />);
  expect(screen.getByText(text)).toBeTruthy();
  if (!dot) {
    expect(screen.queryByRole('img')).toBeNull();
    return;
  }
  const indicator = screen.getByRole('img', { name: dot.label });
  expect(indicator.getAttribute('data-variant')).toBe(dot.variant);
});
