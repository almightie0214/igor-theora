import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { applyLanguage } from '../../app/language';
import { ChatContextGauge } from './index';

it('PC 공통 자리의 컨텍스트는 키보드로 출처까지 읽고 안쪽 보내기를 대신 실행하지 않는다', async () => {
  applyLanguage({ langCode: 'ko', languages: [], t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, n: string) => String(args[Number(n)])) });
  let sends = 0;
  render(<ChatContextGauge model={{ provider: 'codex', model: 'Beta', effort: 'high' }} models={{}}
    context={{ context_model: 'codex/Beta', context_used: 6000, context_window: 12000, context_turn: 3 }}>
    <button onClick={() => { sends++; }}>보내기</button>
  </ChatContextGauge>);
  const user = userEvent.setup();
  await user.tab();
  expect(document.activeElement).toBe(screen.getByRole('img', { name: '컨텍스트 · 6.0k / 12.0k · 50% · 마지막 완료 요청 · 턴 3 · codex/Beta' }));
  expect(await screen.findByRole('tooltip')).toBeTruthy();
  await user.keyboard('{Enter}');
  expect(sends).toBe(0);
  await user.tab();
  expect(document.activeElement).toBe(screen.getByRole('button', { name: '보내기' }));
  await user.keyboard('{Enter}');
  expect(sends).toBe(1);
});
