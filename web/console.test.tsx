import { expect, it, vi } from 'vitest'
import { button, conversation, element, open, reply, sendEvent, setWidth, stamp, task, taskDetails, usage } from './console_fixture'

it('behavior 79: the selected theme is visible when the console reopens', async () => {
  await open('/')
  ;(await button('설정')).click()
  ;(await button('다크')).click()
  await element('html.dark')
  await open('/')
  expect(document.documentElement.classList.contains('dark')).toBe(true)
  ;(await button('설정')).click()
  expect((await button('다크')).getAttribute('aria-pressed')).toBe('true')
})

it('behavior 80: the Task panel shares a desktop window and covers a narrow screen', async () => {
  taskDetails()
  for (const width of [1440, 400]) {
    setWidth(width)
    await open('/')
    if (width === 400) (await button('옆 막대 열기')).click()
    ;(await element('nav button', task.title)).click()
    const panel = await element('aside:not([inert]) [role="tablist"]')
    expect(panel.closest('aside')?.classList.contains('sheet')).toBe(width === 400)
    expect(document.querySelector('main')?.hasAttribute('inert')).toBe(width === 400)
  }
})

it('behavior 81: finding an earlier conversation opens the matching conversation', async () => {
  conversation({items: [{id: 1, kind: 'assistant', text: 'The basil is ready.', recorded_at: stamp}]})
  await open('/')
  window.dispatchEvent(new KeyboardEvent('keydown', {key: 'k', ctrlKey: true}))
  const option = await element('[role="option"]', 'Spring planting')
  option.click()
  await element('main h1', 'Spring planting')
  await element('main', 'The basil is ready.')
})

it('behavior 82: only the open conversation streams and a retry replaces its provisional reply', async () => {
  await open(conversation({status: 'working', stream: 'Starting'}))
  await element('main p', 'Starting')
  sendEvent('delta', {conversation: 'winter', text: 'Other conversation'})
  sendEvent('delta', {conversation: 'spring', text: ' the draft'})
  await element('main p', 'Starting the draft')
  expect(document.querySelector('main')?.textContent).not.toContain('Other conversation')
  sendEvent('delta', {conversation: 'spring', restart: true, text: 'Revised reply'})
  await element('main p', 'Revised reply')
  expect(document.querySelector('main')?.textContent).not.toContain('Starting the draft')
})

it('behavior 83: an answer renders tables, code and links while script markup remains text', async () => {
  const markup = '<script>void 0</script>'
  const text = ['| Crop | Yield |','| --- | --- |','| Basil | 14 |','','```','seed basil','```','',
    '[Field notes](https://example.org/notes)',markup].join('\n')
  await open(conversation({items: [{id: 1, kind: 'assistant', text, recorded_at: stamp}]}))
  await element('main table th', 'Yield')
  await element('main table td', '14')
  await element('main pre code', 'seed basil')
  const link = await element('main a', 'Field notes')
  expect(link.getAttribute('href')).toBe('https://example.org/notes')
  await element('main p', markup)
  expect(document.querySelector('main script')).toBeNull()
})

it('behavior 84: the shell permission card shows the working directory and supplied environment', async () => {
  await open(conversation({status: 'permission', pending: {id: 'ask', tool: 'shell', action: 'shell', target: 'go test',
    dir: '/orchard/src', env: {LANG: 'ko_KR'}, summary: '', rule: null}}))
  const card = await element('section[aria-labelledby]', 'go test')
  expect(card.textContent).toContain('/orchard/src')
  expect(card.textContent).toContain('LANG=ko_KR')
  expect(card.textContent).toContain('이번만 허용')
})

it('behavior 85: the registration card expands the project contract before approval', async () => {
  const contract = 'Keep the seed catalog sorted.'
  await open(conversation({pending: {id: 'register', tool: 'task_add', action: 'register', target: 'seed catalog', summary: '',
    rule: null, spec: {outcome: 'sort the catalog', criteria: [{text: 'sorted', verify: 'review'}], base: 'main', out_of_scope: [], constraints: []},
    contract_name: 'AGENTS.md', contract_text: contract}}))
  ;(await element('summary', 'AGENTS.md')).click()
  await element('details[open]', contract)
})

it('behavior 86: filtering the Task log to failures hides successful commands', async () => {
  const path = taskDetails({sessions: [{id: 4, role: 'implementer', piece: 'sorting', started_at: stamp, ended_at: stamp,
    context_tokens: null, context_window: null, context_usage: null, usage}]})
  reply('/api/tasks/' + task.id + '/sessions/4/transcript', {commands:
    ['go build', 'go test'].map((command, index) => ({id: index + 1, command, exit_code: index, stopped: '', output_bytes: 0, output_tail: []}))})
  await open(path + '/log')
  await element('[role="tabpanel"]', 'go build')
  await element('[role="tabpanel"]', 'go test')
  ;(await element('[role="tabpanel"] button', '실패')).click()
  await element('button[aria-pressed="true"]', '실패')
  const log = document.querySelector('[role="tabpanel"]')?.textContent
  expect(log).toContain('go test')
  expect(log).not.toContain('go build')
})

it('behavior 87: opening and reopening a piece URL selects that piece and its requested tab', async () => {
  const path = taskDetails({pieces: [{id: 'labels', description: 'Garden labels', usage, round: 1, acceptance: false, status: 'done',
    start_snapshot: null, end_snapshot: null, report: null, commands: null, started_at: stamp, ended_at: stamp,
    context_usage: null, last_command: null}]})
  const address = path + '/piece/labels/changes'
  reply('/api/tasks/' + task.id + '/diff?piece=labels', {base: 'aaa', end: 'bbb', files: [{path: 'basil.txt', added: 1, deleted: 0}]})
  async function check(url: string) {
    await open(url)
    await element('aside', 'Garden labels')
    expect((await element('[role="tab"][aria-selected="true"]')).getAttribute('aria-label')).toBe('변경')
    await element('[role="tabpanel"]', 'basil.txt')
  }
  await check(address)
  await check(location.pathname)
})

it('behavior 88: a hidden tab pauses updates and shows current work upon return', async () => {
  let hidden = false
  vi.spyOn(document, 'hidden', 'get').mockImplementation(() => hidden)
  await open(conversation({stream: 'Planting seeds'}))
  await element('main p', 'Planting seeds')
  hidden = true
  document.dispatchEvent(new Event('visibilitychange'))
  conversation({stream: 'Harvest ready'})
  sendEvent('delta', {conversation: 'spring', restart: true, text: 'Harvest ready'})
  await new Promise(requestAnimationFrame)
  expect(document.querySelector('main')?.textContent).toContain('Planting seeds')
  hidden = false
  document.dispatchEvent(new Event('visibilitychange'))
  await element('main p', 'Harvest ready')
})
