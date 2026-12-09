import { expect, it, vi } from 'vitest'
import type { Item } from './conversation'
import { button, conversation, element, open, reply, sendEvent, setWidth, stamp, task, taskDetails, usage } from './console_fixture'

it('behavior K4: the inbox offers all, intervention, landing, stop and unread filters', async () => {
  reply('/api/inbox', [])
  await open('/inbox')
  const filters = await element('[role="group"][aria-label="알림 거르기"]')
  expect(Array.from(filters.querySelectorAll('button'), b => b.textContent?.trim())).toEqual(
    ['전체0', '개입0', '착륙0', '멈춤0', '안 읽음0'])
})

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
    '[Field notes](https://example.org/notes)', markup, '',
    '1. Prepare the soil', '', '2. Sow the seeds', '    - Basil', '\t- Mint', '',
    '   Cover lightly.', '', '   ```', '   water gently', '   ```', '3. Label each bed', '',
    'Next week', '3. Check the leaves'].join('\n')
  await open(conversation({items: [{id: 1, kind: 'assistant', text, recorded_at: stamp}]}))
  await element('main table th', 'Yield')
  await element('main table td', '14')
  await element('main pre code', 'seed basil')
  const link = await element('main a', 'Field notes')
  expect(link.getAttribute('href')).toBe('https://example.org/notes')
  await element('main p', markup)
  expect(document.querySelector('main script')).toBeNull()
  const lists = document.querySelectorAll('main .markdown ol')
  expect(lists).toHaveLength(2)
  const steps = lists[0].children
  expect(steps).toHaveLength(3)
  expect(Array.from(steps[1].querySelectorAll('ul > li'), li => li.textContent)).toEqual(['Basil', 'Mint'])
  expect(steps[1].lastElementChild?.querySelector('code')?.textContent).toBe('water gently')
  expect(steps[1].querySelector('ul + p')?.textContent).toBe('Cover lightly.')
  expect(steps[2].textContent).toBe('Label each bed')
  expect(lists[0].hasAttribute('start')).toBe(false)
  expect(lists[1].getAttribute('start')).toBe('3')
})

const seedCommand = 'sort seeds.txt'
const seedRequest = {id: 'sort-seeds', kind: 'permission' as const, tool: 'shell', action: 'shell', target: seedCommand, summary: '', rule: null}
const seedAsk: Item = {id: 3, kind: 'permission', data: seedRequest, recorded_at: stamp}

it('거부된 명령이 있는 턴에서 첫 명령과 거부 횟수를 보고 해당 호출을 펼친다', async () => {
  await open(conversation({items: [
    {id: 1, kind: 'assistant', text: 'Checking the seed list.', recorded_at: stamp},
    {id: 2, kind: 'tools', recorded_at: stamp, calls: [{name: 'shell', summary: 'shell echo basil (종료 0)', exit_code: 0, paths: []}]},
    seedAsk, {id: 4, kind: 'permission', data: {id: seedRequest.id, decision: 'deny'}, recorded_at: stamp},
    {id: 5, kind: 'tools', recorded_at: stamp, calls: [{name: 'shell', summary: 'shell ' + seedCommand + ' · error: 사람이 거부함', exit_code: null, paths: []}]},
    {id: 6, kind: 'assistant', text: 'Kept the original order.', recorded_at: stamp},
  ]}))
  await element('main p', 'Kept the original order.')
  expect(document.querySelectorAll('.toolgroup')).toHaveLength(1)
  expect(document.querySelector('.toolgroup[open]')).toBeNull()
  expect(document.querySelector('.permission-line')).toBeNull()
  const summary = await element('#item-2 summary', 'echo basil')
  expect(summary.textContent).toMatch(/셸 echo basil.*외 1.*거부 1/)
  expect(summary.textContent).not.toMatch(/종료|오류/)
  summary.click()
  const calls = (await element('details[open]', seedCommand)).querySelectorAll('.tool-call')
  expect(calls[0].textContent?.trim()).toBe('셸 echo basil')
  expect(calls[1].textContent?.trim()).toBe('셸 ' + seedCommand + ' · 거부됨')
})

it('이번만 허용한 명령은 실행 중에 권한 답이 보이고 결과가 오면 호출 줄에 결정이 붙는다', async () => {
  const items: Item[] = [
    {id: 1, kind: 'tools', recorded_at: stamp, calls: [{name: 'read', summary: 'read seeds.txt', exit_code: null, paths: []}]},
    {id: 2, kind: 'assistant', text: 'Sorting the seed list.', recorded_at: stamp},
    seedAsk, {id: 4, kind: 'permission', recorded_at: stamp, data: {id: seedRequest.id, decision: 'allow_once'}},
  ]
  await open(conversation({items, status: 'working'}))
  const answer = await element('.permission-line', '이번만 허용됨')
  expect(answer.textContent).toContain(seedCommand)
  expect(document.querySelectorAll('.permission-line')).toHaveLength(1)
  conversation({items: [...items, {id: 5, kind: 'tools', recorded_at: stamp, calls: [
    {name: 'shell', summary: 'shell ' + seedCommand + ' (종료 2)', exit_code: 2, paths: []},
    {name: 'read', summary: 'read labels.txt', exit_code: null, paths: []},
  ]}]})
  sendEvent('turn', {conversation: 'spring', role: 'tool'})
  const summary = await element('#item-3 summary', seedCommand)
  expect(document.querySelectorAll('.toolgroup')).toHaveLength(2)
  expect(summary.textContent).toContain('오류 1')
  expect(document.querySelector('.permission-line')).toBeNull()
  summary.click()
  const call = await element('details[open] .tool-call', seedCommand)
  expect(call.textContent?.trim()).toBe('셸 ' + seedCommand + ' · 종료 2 · 이번만 허용됨')
  expect((await element('details[open] .tool-call', 'labels.txt')).textContent?.trim()).toBe('읽기 labels.txt')
})

it('behavior 84: the shell permission card shows the working directory and supplied environment', async () => {
  await open(conversation({status: 'asking', pending: {id: 'ask', kind: 'permission', tool: 'shell', action: 'shell', target: 'go test',
    reason: '샌드박스 밖: 네트워크·쓰기 제한 없음', dir: '/orchard/src', env: {LANG: 'ko_KR'}, summary: '', rule: null}}))
  const card = await element('section[aria-labelledby]', 'go test')
  expect(card.textContent).toContain('/orchard/src')
  expect(card.textContent).toContain('LANG=ko_KR')
  expect(card.textContent).toContain('샌드박스 밖')
  expect(card.textContent).not.toContain('규칙으로 허용')
  expect(card.textContent).toContain('이번만 허용')
})

it('behavior 85: the registration card expands the project contract before approval', async () => {
  const contract = 'Keep the seed catalog sorted.'
  await open(conversation({pending: {id: 'register', kind: 'permission', tool: 'task_add', action: 'register', target: 'seed catalog', summary: '',
    rule: null, spec: {title: 'Seed catalog', outcome: 'sort the catalog', criteria: [{text: 'sorted', verify: 'review'}], base: 'main', out_of_scope: [], constraints: []},
    contract_name: 'AGENTS.md', contract_text: contract}}))
  ;(await element('summary', 'AGENTS.md')).click()
  await element('details[open]', contract)
  const card = (await element('td', 'Seed catalog')).closest('table')!
  expect([...card.querySelectorAll('th')].map(th => th.textContent)).toEqual(['제목','바라는 결과','완료 기준','base','프로젝트 계약'])
})

const worker = {id: 4, role: 'implementer', piece: 'sorting', started_at: stamp, ended_at: stamp,
  usage}
const sessionAPI = '/api/tasks/' + task.id + '/sessions/'

it('명령 결과 한 칸에 상태를 표시하고 실패한 호출의 이유를 펼친다', async () => {
  const path = taskDetails({sessions: [worker, {...worker, id: 5, ended_at: null}]})
  const reason = '작업 폴더에 접근할 수 없음'
  const today = new Date()
  today.setHours(9, 8, 7, 0)
  const commands = [
    {command: 'go build', exit_code: 0}, {command: 'go test', exit_code: 7},
    {command: 'list source', not_run: reason, output_tail: [reason]},
    {command: 'get version', cut: true}, {command: 'count files', stopped: 'timeout', stop_text: '명령 시간 한도'},
    {command: 'print date', at: '', exit_code: 0},
  ].map((c, id) => ({id: id + 1, at: stamp, stopped: '', exit_code: null, output_tail: [], ...c}))
  reply(sessionAPI + '4/transcript', {commands})
  reply(sessionAPI + '5/transcript', {commands: [{id: 1, command: 'serve files', at: today.toISOString(), exit_code: null, stopped: '', output_tail: []}]})
  await open(path + '/log')
  for (const [command, result] of [['go build',''], ['go test','7'], ['list source','안 돌림'],
    ['get version','결과 없음'], ['count files','시간 초과']]) {
    const row = await element('.command-table tr', command)
    const cells = row.querySelectorAll('td')
    expect(cells).toHaveLength(3)
    expect(cells[0].querySelector('time')?.dateTime).toBe(stamp)
    expect(cells[0].textContent).toMatch(/^\d{1,2}\/\d{1,2} \d{2}:\d{2}$/)
    expect(cells[2].textContent?.trim()).toBe(result)
  }
  const live = await element('.command-table tr', 'serve files')
  expect(live.querySelector('time')?.textContent).toBe('09:08:07')
  expect(live.lastElementChild?.textContent).toBe('도는 중')
  expect((await element('.command-table tr', 'print date')).querySelector('td')?.textContent).toBe('')
  ;(await element('.command-table button', 'list source')).click()
  await element('.command-table td.expand', reason)
  ;(await element('.command-table button', 'get version')).click()
  await element('.command-table td.expand', '명령 결과가 기록되지 않았습니다')
  ;(await element('.command-table button', 'count files')).click()
  await element('.command-table td.expand', '명령 시간 한도')
  ;(await element('[role="tabpanel"] button', '실패')).click()
  await element('button[aria-pressed="true"]', '실패')
  const log = document.querySelector('.command-table')?.textContent
  expect(log).not.toContain('go build')
  for (const name of ['get version', 'list source', 'go test', 'count files']) expect(log).toContain(name)
})

it('behavior 87: opening and reopening a piece URL selects that piece and its requested tab', async () => {
  const round = {usage, started_at: stamp, ended_at: null, candidate_snapshot: null, intervention_stage: null, verdict: null}
  const path = taskDetails({summary: {...task, round: 2, status: 'running', display_status: 'running'},
    rounds: [{...round, number: 1, ended_at: stamp}, {...round, number: 2}],
    pieces: [{id: 'labels', description: 'Garden labels', usage, rounds: [1, 2],
    usage_by_round: {1: {...usage, new_input: 80}, 2: {...usage, new_input: 180}}, acceptance: false, status: 'running',
    start_snapshot: null, end_snapshot: null, report: null, commands: null, started_at: stamp, ended_at: stamp,
    context_usage: null, last_command: null}]})
  const address = path + '/piece/labels/changes'
  reply('/api/tasks/' + task.id + '/diff?piece=labels', {base: 'aaa', end: 'bbb', files: [{path: 'basil.txt', at: stamp, added: 1, deleted: 0}]})
  async function check(url: string) {
    await open(url)
    await element('aside', 'Garden labels')
    await element('.phead', '회차 1–2')
    expect((await element('[role="tab"][aria-selected="true"]')).getAttribute('aria-label')).toBe('변경')
    await element('[role="tabpanel"]', 'basil.txt')
    expect((await element('[role="tabpanel"] time')).getAttribute('datetime')).toBe(stamp)
  }
  await open(path)
  await element('.active-round summary', '조각 1 · 도는 것 1')
  await element('.active-round .piece-context', '180')
  ;(await element('.round:not(.active-round) summary', '회차 1')).click()
  const prior = await element('.round:not(.active-round) .piece-row', '다음 회차로 이어짐')
  expect(prior.querySelector('.piece-context')?.textContent).toContain('80')
  expect(prior.querySelector('.num')?.textContent).toBe('')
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

it('Behavior H6: 세션을 역할과 조각으로 골라 보고와 컨텍스트를 읽는다', async () => {
  const path = taskDetails({sessions: [worker, {...worker, id: 5, role: 'reviewer', piece: null},
    {...worker, id: 6, role: 'gate-init', piece: null}, {...worker, id: 7, role: 'reviewer', piece: 'A2'},
    {...worker, id: 8, role: 'gate-init', piece: null}, {...worker, id: 9, role: 'orchestrator', piece: null}]})
  reply(sessionAPI + '4/reports', [{at: stamp, text: 'Sorting pages', final: false},
    {at: '2026-12-01T12:01:00Z', text: 'Index complete', final: true}])
  reply(sessionAPI + '5/reports', [{at: '', text: 'Binding edition', final: false}])
  await open(path + '/report?session=4')
  const panel = await element('[role="tabpanel"]', 'Index complete')
  expect(panel.textContent!.indexOf('Sorting pages')).toBeLessThan(panel.textContent!.indexOf('Index complete'))
  expect(Array.from(panel.querySelectorAll('time'), t => t.dateTime)).toEqual([stamp, '2026-12-01T12:01:00Z'])
  await element('[role="tabpanel"] strong, [role="tabpanel"] b', 'Index complete')
  ;(await button('세션 고르기')).click()
  const picker = await element('dialog', '최종 리뷰')
  for (const label of ['검사 정의 · 세션 6', '검사 정의 · 세션 8', '리뷰 · 조각 A2', '조율자', worker.piece]) {
    expect(picker.textContent).toContain(label)
  }
  ;(await button('최종 리뷰')).click()
  await element('[role="tabpanel"]', 'Binding edition')
  expect(panel.textContent).not.toContain('Sorting pages')
  ;(await button('컨텍스트')).click()
  await element('[role="tabpanel"] button', '최종 리뷰')
  ;(await button('보고')).click()
  await element('[role="tabpanel"]', 'Binding edition')
})

it('Behavior H4: 지금 단계를 누르면 그 세션의 컨텍스트가 열린다', async () => {
  const definition = {...worker, id: 11, role: 'gate-init', piece: null}
  const summary = {...task, status: 'running', display_status: 'running'}
  const path = taskDetails({summary, sessions: [definition, worker],
    stage: {name: '검사 정의 생성', started_at: new Date(Date.now()-3000).toISOString(), session_id: definition.id,
      check_name: null, last_tool: {name: 'read', recorded_at: stamp}, context_usage: 0.25}})
  reply(sessionAPI + '11/transcript', {head: {contract_bytes: 1, tool_bytes: 0, input_bytes: 1},
    context_tokens: 250, context_window: 1000, memo_bytes: 0, tail_bytes: 0, compact_limit: 800, compacted_at: null, commands: []})
  for (const width of [1440, 390]) {
    setWidth(width)
    await open(path)
    const stage = await element('.now button', '검사 정의 생성')
    expect(stage.textContent).toMatch(/검사 정의 생성\s*·\s*\d+초/)
    expect(stage.textContent).toContain('read')
    expect(stage.textContent).toContain('25%')
    stage.click()
    await element('[role="tabpanel"]', '250 / 1,000')
    expect(location.pathname + location.search).toBe(path + '/context?session=11')
    await open(path + '/context')
    await element('[role="tabpanel"]', '250 / 1,000')
  }
  await open(path)
  await element('.now button', '검사 정의 생성')
  taskDetails({summary, sessions: [definition, worker], stage: {name: '검사', started_at: new Date().toISOString(),
    session_id: null, check_name: 'go test ./...', last_tool: null, context_usage: null}})
  sendEvent('task_stage', {task: task.id})
  await element('.now', 'go test ./...')
  expect(document.querySelector('.now button')).toBeNull()
})

it('컨텍스트에서 사용량과 항목별 토큰 추정치를 읽는다', async () => {
  const path = taskDetails({sessions: [worker]})
  reply(sessionAPI + '4/transcript', {head: {contract_bytes: 20, tool_bytes: 10, input_bytes: 30},
    context_tokens: 400, context_window: 1000, memo_bytes: 20, tail_bytes: 20, compact_limit: 800, compacted_at: stamp, commands: []})
  await open(path + '/context')
  const panel = await element('[role="tabpanel"]', '남은 공간')
  for (const text of ['계약', '도구 정의', '첫 입력', '압축 메모', '대화 원문', '자동 압축 여유분', '40%', '압축됨']) {
    expect(panel.textContent).toContain(text)
  }
  expect(panel.textContent).toMatch(/약\s*120/)
  expect(panel.querySelector('[role="progressbar"], progress, .bar')).toBeTruthy()
  expect(panel.textContent).not.toMatch(/고정 머리|압축 구간|원문 꼬리/)
  expect(panel.querySelector('details')).toBeNull()
})

it('사이드바 Task마다 번호와 제목, 오른쪽 글, 상태 점 하나를 보인다', async () => {
  const running = {...task, id: 'T-8', display_status: 'running', round: 2, intervention_stage: 'feedback'}
  const stopped = {...task, id: 'T-9', display_status: 'stopped', end_reason: 'error', ended_at: stamp}
  reply('/api/tasks', [running, stopped])
  conversation()
  await open('/')
  const row = await element('nav button', running.id)
  expect(Array.from(row.children, node => node.textContent)).toEqual([running.id, running.title, '회차 2', ''])
  expect(row.querySelectorAll('.dot')).toHaveLength(1)
  expect(row.lastElementChild?.matches('.dot.warn')).toBe(true)
  const ended = await element('nav button', stopped.id)
  expect(ended.children).toHaveLength(4)
  expect(ended.children[2].textContent).toMatch(/방금|분|시간|일/)
  expect((await element('nav button', 'Spring planting')).lastElementChild?.matches('.dot')).toBe(true)
})

it('사용자 멈춤과 계정 전환을 진행 화면에서 오류 띠 없이 읽는다', async () => {
  const switched = '계정 A → 계정 B · 계정 한도에 도달함'
  const path = taskDetails({summary: {...task, status: 'running', display_status: 'running'},
    provider_switches: [{id: 21, recorded_at: stamp, summary: switched}]})
  await open(path)
  await element('[role="tabpanel"]', switched)
  expect(document.querySelector('aside [role="alert"]')).toBeNull()
  taskDetails({summary: {...task, status: 'stopped', display_status: 'stopped', end_reason: 'canceled'},
    decisions: [{id: 22, task: task.id, round: 1, kind: 'stop', actor: 'person', choice: 'canceled',
      reason: '사람이 멈춤', recorded_at: stamp, situation: '콘솔 멈춤 단추', read: false}]})
  await open(path)
  await element('.now', '사람 · 콘솔 멈춤 단추 — 사람이 멈춤')
  expect(document.querySelector('aside [role="alert"]')).toBeNull()
})

it('provider 때문에 멈추면 멈춤 기록에서 뜻과 할 일을 읽고 원문을 펼친다', async () => {
  const raw = 'HTTP 401: expired token from the provider'
  const reason = '인증 만료 · 다시 로그인 필요'
  const path = taskDetails({summary: {...task, status: 'stopped', display_status: 'stopped', end_reason: 'error'},
    decisions: [{id: 1, task: task.id, round: 1, kind: 'stop', actor: 'provider', choice: 'error',
      reason: reason + '\n로그인 후 이어서 실행하세요.', provider_detail: raw, recorded_at: stamp, situation: '', read: false}]})
  await open(path)
  const now = await element('.now summary', reason)
  expect(now.textContent).toBe(reason)
  expect(now.closest('details')?.open).toBe(false)
  now.click()
  await element('.now details[open] pre', '로그인 후 이어서 실행하세요.')
  await open(path + '/record')
  const summary = await element('summary', reason)
  expect(summary.closest('details')?.open).toBe(false)
  summary.click()
  await element('details[open] pre', raw)
})

it('Task 머리에서 대기와 멈춤은 바로 시작하고 실행 중에는 확인 후 멈춘다', async () => {
  const path = taskDetails()
  const api = '/api/tasks/' + task.id
  const run = vi.fn(() => {
    taskDetails({summary: {...task, status: 'running', display_status: 'running'}})
    sendEvent('task_status', {task: task.id})
    return Response.json({ok: true})
  })
  const stop = vi.fn(() => {
    taskDetails({summary: {...task, status: 'stopped', display_status: 'stopped', end_reason: 'canceled'}})
    sendEvent('task_status', {task: task.id})
    return Response.json({ok: true})
  })
  reply(api + '/run', run)
  reply(api + '/stop', stop)
  await open(path)
  for (let attempt = 1; attempt <= 2; attempt++) {
    ;(await button('시작')).click()
    const control = await button('멈춤…')
    expect(run).toHaveBeenCalledTimes(attempt)
    expect(run).toHaveBeenCalledWith(expect.objectContaining({method: 'POST'}))
    expect(document.querySelector('aside [aria-label="시작"]')).toBeNull()
    control.click()
    await element('[role="alertdialog"], [role="dialog"]', task.id)
    expect(stop).toHaveBeenCalledTimes(attempt - 1)
    ;(await button('멈춤')).click()
    await button('시작')
    expect(stop).toHaveBeenCalledTimes(attempt)
  }
  taskDetails({summary: {...task, status: 'stopped', display_status: 'stopped', end_reason: 'passed'}})
  await open(path)
  await element('aside [role="tablist"]')
  expect(document.querySelector('aside [aria-label="시작"], aside [aria-label="멈춤…"]')).toBeNull()
})

it('프로젝트 전체 시작과 정지는 확인한 Task만 처리하고 실패 이유를 해당 줄에 남긴다', async () => {
  const other = {...task, id: 'T-18', title: '다른 프로젝트', repo: '/elsewhere'}
  const retry = {...task, id: 'T-13', title: '멈춘 Task', status: 'stopped', display_status: 'stopped', end_reason: 'canceled'}
  const active = {...task, id: 'T-14', title: '실행 중 Task', status: 'running', display_status: 'running'}
  const passed = {...retry, id: 'T-15', title: '착륙한 Task', end_reason: 'passed'}
  const rows = [task, retry, active, passed, other].map(row => ({...row}))
  const update = () => reply('/api/tasks', rows)
  update()
  const requests: string[] = []
  for (const row of rows) for (const action of ['run', 'stop']) {
    const path = '/api/tasks/' + row.id + '/' + action
    reply(path, (options: RequestInit) => {
      requests.push(options.method + ' ' + path)
      if (row.id === retry.id) return Response.json({error: '저장소를 열 수 없음'}, {status: 409})
      row.display_status = row.status = action === 'run' ? 'running' : 'stopped'
      update()
      sendEvent('task_status', {task: row.id})
      return Response.json({ok: true})
    })
  }
  await open('/')
  await element('nav button', task.title)
  expect(document.querySelector('nav [aria-label="전체 시작"], nav [aria-label="전체 정지"]')).toBeNull()
  const project = await element('select[aria-label="프로젝트 고르기"]') as HTMLSelectElement
  project.value = task.repo
  project.dispatchEvent(new Event('change', {bubbles: true}))
  ;(await button('전체 시작')).click()
  let dialog = await element('dialog', retry.id)
  expect(dialog.textContent).toContain(task.title)
  expect(dialog.textContent).not.toMatch(/실행 중 Task|다른 프로젝트|착륙한 Task/)
  expect(requests).toHaveLength(0)
  ;(await element('dialog button', '전체 시작')).click()
  const error = await element('dialog li [role="alert"]', '저장소를 열 수 없음')
  expect(error.closest('li')?.textContent).toContain(retry.id)
  expect(requests.toSorted()).toEqual([task.id, retry.id].map(id => 'POST /api/tasks/' + id + '/run').toSorted())
  ;(await button('닫기')).click()
  await element('nav button[title="' + task.id + ' ' + task.title + '"]', '회차')
  ;(await button('전체 정지')).click()
  dialog = await element('dialog', active.id)
  expect(dialog.textContent).toContain(task.id)
  expect(dialog.textContent).not.toContain(retry.id)
  ;(await element('dialog button', '전체 정지')).click()
  await vi.waitFor(() => expect(requests.slice(2).toSorted()).toEqual([task.id, active.id].map(id => 'POST /api/tasks/' + id + '/stop').toSorted()))
})

it('대화와 Task를 바로 보관하고 세션이나 Task가 실행 중이면 보관 단추를 숨긴다', async () => {
  const chat = conversation()
  reply('/api/conversations/spring/archive', () => {
    reply('/api/conversations', [{id: 'spring', title: 'Spring planting', repo: task.repo, archived: true}])
    return Response.json({ok: true})
  })
  await open(chat)
  ;(await button('대화 보관')).click()
  await element('nav button', 'Spring planting보관됨')
  expect(location.pathname).toBe('/')
  await open(conversation({session_active: true}))
  await element('main h1', 'Spring planting')
  expect(document.querySelector('[aria-label="대화 보관"]')).toBeNull()

  const path = taskDetails()
  reply('/api/tasks/' + task.id + '/archive', () => {
    reply('/api/tasks', [{...task, archived: true}])
    return Response.json({ok: true})
  })
  await open(path)
  ;(await button('Task 보관')).click()
  await element('nav button', task.title+'보관됨')
  expect(location.pathname).toBe('/')
  await open(taskDetails({summary: {...task, status: 'running', display_status: 'running'}}))
  await button('멈춤…')
  expect(document.querySelector('[aria-label="Task 보관"]')).toBeNull()
})

it('설정에서 보관본을 골라 지우거나 모두 지우기 전에 확인한다', async () => {
  const items = [task.id, 'spring'].map((id, index) => ({
    id, kind: index ? 'conversation' : 'task', title: index ? 'Spring planting' : task.title,
    project: task.repo, size: 512, archived_at: stamp,
  }))
  let stored = items
  let days = 0
  const deletes: unknown[] = []
  reply('/api/archives', () => Response.json({items: stored, days}))
  reply('/api/tasks', () => Response.json(stored.some(i => i.id === task.id) ? [{...task, archived:true}] : []))
  reply('/api/conversations', () => Response.json(stored.filter(i => i.kind === 'conversation').map(i => ({...i, repo:i.project, archived:true}))))
  reply('/api/archives/settings', (options: RequestInit) => {
    days = JSON.parse(String(options.body)).days
    return Response.json({ok:true})
  })
  reply('/api/archives/delete', (options: RequestInit) => {
    const body = JSON.parse(String(options.body))
    deletes.push(body)
    stored = body.all ? [] : stored.filter(row => !body.ids.includes(row.id))
    return Response.json({ok: true})
  })
  await open('/')
  ;(await button('설정')).click()
  ;(await button('보관 정리')).click()
  await element('main', '2건 · 1KB')
  ;(await button('골라 지우기')).click()
  ;(await element('dialog label', task.title)).click()
  ;(await button('선택한 1건 지우기')).click()
  expect(deletes).toEqual([{ids: [task.id]}])
  await element('main', '1건 · 512B')
  expect(document.querySelector('nav')?.textContent).not.toContain(task.title)
  ;(await button('모두 지우기')).click()
  ;(await button('취소')).click()
  expect(deletes).toHaveLength(1)
  ;(await button('모두 지우기')).click()
  ;(await button('1건 모두 지우기')).click()
  await vi.waitFor(() => expect(document.querySelector('main')?.textContent).not.toContain('모두 지우기'))
  expect(deletes).toEqual([{ids: [task.id]}, {all: true}])
  expect(document.querySelector('nav')?.textContent).not.toContain('Spring planting')
  const toggle = await element('input[aria-label="자동 정리"]') as HTMLInputElement
  expect(toggle.checked).toBe(false)
  toggle.click()
  ;(await button('저장')).click()
  await vi.waitFor(() => expect(days).toBe(30))
  await open('/settings/archives')
  expect((await element('input[aria-label="보관 일수"]') as HTMLInputElement).value).toBe('30')
})

it('Behavior D2: choosing options and writing an answer posts the card, then its answer event folds it to one line', async () => {
  const questions = [
    {header:'표지', question:'어떤 표지?', options:[{label:'파랑', description:'푸른색'}, {label:'초록', description:'초록색'}]},
    {header:'인쇄', question:'무엇을 인쇄?', multiSelect:true, options:[{label:'지도', description:'지도 한 장'}, {label:'목차', description:'목차 한 장'}]},
  ]
  const pending = {id:'print', kind:'question' as const, tool:'ask_human', summary:'표지 · 인쇄', questions, rule:null, action:'', target:''}
  const ask: Item = {id:1, kind:'question', recorded_at:stamp, data:pending}
  const post = vi.fn((_options: RequestInit) => Response.json({ok:true}))
  reply('/api/conversations/spring/asks/print', post)
  await open(conversation({items:[ask], status:'asking', ask_kind:'question', pending}))
  const card = await element('.question-card')
  await element('nav button', '답 기다림')
  await vi.waitFor(() => expect(document.title).toContain('!'))
  const send = card.querySelector<HTMLButtonElement>('.question-actions button')!
  expect(send.disabled).toBe(true)
  ;(await element('.question-choice','파랑')).click()
  ;(await element('.question-choice','지도')).click()
  ;(await element('.question-choice','목차')).click()
  card.querySelectorAll('.question-block')[1].querySelector<HTMLButtonElement>('.question-row:last-child button')!.click()
  const input = await element('dialog textarea') as HTMLTextAreaElement
  Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, 'value')!.set!.call(input, '색인')
  input.dispatchEvent(new Event('input', {bubbles:true}))
  ;(await element('dialog button:not(:disabled)', '확인')).click()
  await element('.question-choice','색인')
  send.click()
  const answers = {'어떤 표지?':['파랑'], '무엇을 인쇄?':['지도','목차','색인']}
  await vi.waitFor(() => expect(post).toHaveBeenCalledOnce())
  const [options] = post.mock.calls[0]
  expect(options.method).toBe('POST')
  expect(JSON.parse(String(options.body))).toEqual({decision:'answer',answers})
  conversation({items:[ask, {id:2, kind:'question', recorded_at:stamp, data:{id:'print',decision:'answer',answers}}]})
  sendEvent('question', {conversation:'spring',role:'answer'})
  const summary = await element('.question-line summary', '표지 파랑 · 인쇄 지도, 목차, 색인 ·')
  expect(document.querySelector('.question-card, .question-line[open]')).toBeNull()
  summary.click()
  await element('.question-line[open]', '어떤 표지? — 파랑')
  expect(summary.parentElement?.textContent).not.toContain('초록')
})

it('Behavior F9: the MCP card allows one call and permission settings explain rejected file entries', async () => {
  await open(conversation({status:'asking', pending:{id:'lookup',kind:'permission',action:'mcp',tool:'mcp__desk__lookup',target:'desk/lookup',rule:null,summary:'{}'}}))
  const card = await element('section[aria-labelledby]', 'desk/lookup')
  expect(card.textContent).toContain('이번만 허용')
  expect(card.textContent).not.toContain('규칙으로 허용')
  reply('/api/permissions', {mode:'default', rules:[], invalid:[
    {entry:1,raw:{action:'mcp',target:'desk',effect:'allow'},reason:'MCP는 거부 규칙만 저장할 수 있습니다'},
    {entry:2,raw:{action:'write',target:'**',effect:'allow'},reason:'쓰기 허용은 저장할 수 없습니다'},
  ]})
  ;(await button('설정')).click()
  ;(await button('권한')).click()
  await element('li','MCP는 거부 규칙만')
  await element('li','쓰기 허용은')
  const action = document.querySelector<HTMLSelectElement>('select[aria-label="동작"]')!
  expect(Array.from(action.options, row => row.value)).not.toContain('shell')
  action.value='mcp'; action.dispatchEvent(new Event('change',{bubbles:true}))
  await vi.waitFor(() => expect(Array.from(document.querySelectorAll<HTMLOptionElement>('select[aria-label="결과"] option'), row => row.value)).toEqual(['deny']))
})
