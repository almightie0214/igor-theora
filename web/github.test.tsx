import { expect, it } from 'vitest'
import { button, conversation, open, reply, visible } from './console_fixture'

it('새 탭에서 GitHub를 열면 다른 브랜치의 열린 PR과 실행 중인 Actions를 보이고 현재 PR로 다루지 않는다', async () => {
  reply('/api/projects/github', {
    repository: 'almond-lab/demo-kit', place: 'github.com/almond-lab/demo-kit',
    pulls: [{number: 128, title: '세션을 만료 전에 새로 받기', url: 'https://github.com/almond-lab/demo-kit/pull/128', state: 'open', by: 'haneul-p',
      branch: 'fix/session', base: 'main', commit: 'abc', commits: 3, added: 64, removed: 18, checks: [], reviews: [], threads: []}],
    runs: [
      {id: 501, name: 'CI', number: 7, status: 'in_progress', branch: 'fix/session', url: 'https://github.com/almond-lab/demo-kit/actions/runs/501'},
      {id: 502, name: 'Lint', number: 8, status: 'queued', branch: 'feature/other', url: 'https://github.com/almond-lab/demo-kit/actions/runs/502'},
    ],
    pulls_at: '2026-12-01T12:00:00Z', runs_at: '2026-12-01T12:00:00Z',
  })
  await open(conversation())
  ;(await button('패널 열기')).click()
  ;(await visible('aside .nrow', 'GitHub')).click()
  await visible('aside .gh h3', 'almond-lab/demo-kit')
  const rows = () => Array.from(document.querySelectorAll<HTMLElement>('aside .gh .ck'))
  await visible('aside .gh .ck', '#128')
  expect(rows().some(row => row.textContent?.includes('세션을 만료 전에 새로 받기') && row.textContent?.includes('fix/session') && row.title === 'https://github.com/almond-lab/demo-kit/pull/128')).toBe(true)
  expect(rows().some(row => row.textContent?.includes('CI') && row.textContent?.includes('fix/session') && row.textContent?.includes('진행 중') && row.title === 'https://github.com/almond-lab/demo-kit/actions/runs/501')).toBe(true)
  expect(rows().some(row => row.textContent?.includes('Lint') && row.textContent?.includes('feature/other') && row.textContent?.includes('대기 중') && row.title === 'https://github.com/almond-lab/demo-kit/actions/runs/502')).toBe(true)
  // The pull request of another branch does not appear as the one of this conversation's branch.
  expect(document.querySelector('aside .pr .go')).toBeNull()
})
