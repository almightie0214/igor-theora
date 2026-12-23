import { expect, it, vi } from 'vitest'
import { button, ConsoleSocket, conversation, element, open, reply, sendEvent, stamp, visible } from './console_fixture'

const human = (id: number, seq: number, text: string) => ({id, seq, text, recorded_at:stamp, kind:'human'})
const answer = (id: number, text: string) => ({id, text, recorded_at:stamp, kind:'assistant'})

it('이력에서 아직 읽지 않은 원문까지 이전 페이지를 거슬러 올라가고, 같은 원문으로 다시 이동한다', async () => {
  const scroll = vi.spyOn(HTMLElement.prototype, 'scrollIntoView')
  const words = ['작년 계획', '올봄 계획', '여름 계획'].map((summary,i) => ({summary, answer:'**'+summary+'**입니다', seq:i+1, recorded_at:stamp}))
  reply('/api/conversations/spring?before=101', {items:[human(51,2,'올봄 계획을 적어 줘'), ...Array.from({length:49},(_,i) => answer(52+i, '봄'))]})
  reply('/api/conversations/spring?before=51', {items:[human(1,1,'작년 계획을 보여 줘')]})
  await open(conversation({words, items:[human(101,3,'여름 계획을 적어 줘')]}))
  expect(document.getElementById('word-1')).toBeNull()
  const rail = await button('채팅 이력 바로가기')
  rail.firstElementChild!.dispatchEvent(new PointerEvent('pointerover', {bubbles:true, pointerType:'mouse'}))
  expect((await element('[role=tooltip]')).textContent).toBe('작년 계획작년 계획입니다')
  for (let count = 1; count <= 2; count++) {
    rail.click()
    ;(await visible('nav[aria-label="채팅 이력 바로가기"] button','작년 계획')).click()
    const target = await element('#word-1.jump','작년 계획을 보여 줘')
    await vi.waitFor(() => expect(scroll.mock.contexts.filter(node => node === target)).toHaveLength(count))
    expect(scroll).toHaveBeenCalledWith({block:'center',behavior:'smooth'})
    expect(location.hash).toBe('#word-1')
  }
  await element('#word-2','올봄 계획을 적어 줘')
})

it('한 턴의 진행 글은 한 덩어리로 보이고 한 번에 복사하며, 더 보일 것이 없는 알림은 펼치지 않는다', async () => {
  const copy = vi.spyOn(navigator.clipboard, 'writeText').mockResolvedValue()
  const tools = (id: number) => ({id, kind:'tools', recorded_at:stamp, calls:[{id, kind:'read' as const, name:'read', target:'원고.txt'}]})
  const notice = '사람이 대화 모델을 바꿈'
  await open(conversation({items:[human(1,1,'원고를 고쳐 줘'), answer(2,'먼저 원고를 읽습니다.'), tools(3), answer(4,'두 곳을 고쳤습니다.'), tools(5), answer(6,'끝났습니다.'),
    {id:7, kind:'notice', text:notice, recorded_at:stamp}]}))
  await element('.chat .msg','끝났습니다.')
  const copies = document.querySelectorAll('.chat button[aria-label="답변 복사"]')
  expect(copies).toHaveLength(1)
  ;(copies[0] as HTMLButtonElement).click()
  await vi.waitFor(() => expect(copy).toHaveBeenCalledWith('먼저 원고를 읽습니다.\n\n두 곳을 고쳤습니다.\n\n끝났습니다.'))
  const line = await element('.chat .notice',notice)
  expect([line.tagName, line.textContent!.split(notice).length - 1]).toEqual(['DIV', 1])
  // Unfolding the turn's calls splits the passage where they show.
  ;(await element('.chat button.toolsum')).click()
  await vi.waitFor(() => expect(document.querySelectorAll('.chat button[aria-label="답변 복사"]')).toHaveLength(3))
  copy.mockRestore()
})

it('답변 아래 도구 활동이 갱신되고 진행 중인 할 일을 누르면 할 일 패널이 열린다', async () => {
  const todos = [{body:'자료 모으기', status:'done'}, {body:'보고서 쓰기', status:'todo'}, {body:'원고 확인', status:'doing'}] as const
  const view = {status:'working', working_since:new Date(Date.now()-125000).toISOString(), todos:[...todos], stream:[{text:'먼저 원고를 확인합니다.', at:stamp}]}
  vi.useFakeTimers({toFake:['Date','setInterval','clearInterval']})
  try {
    await open(conversation(view))
    await element('.chat p',view.stream[0].text)
    await element('.working [role=timer]','2분 5초')
    await vi.advanceTimersByTimeAsync(1000)
    await element('.working [role=timer]','2분 6초')
  } finally {vi.useRealTimers()}
  const command = {n:4, line:'node check.cjs', last:'검사 1/3'}
  conversation({...view, tokens:12_400, command})
  sendEvent('sandbox',{conversation:'spring'})
  await element('.working .last','검사 1/3')
  sendEvent('command_output',{conversation:'spring',line:'검사 2/3'})
  await element('.working .last','검사 2/3')
  sendEvent('command_output',{conversation:'other',line:'다른 작업'})
  expect(document.querySelector('.working')?.textContent).toMatch(/^작업 중 · 2분 \d+초 · 토큰 12\.4knode check\.cjs검사 2\/3$/)
  // The command opens to everything it prints, and the terminal shows it at full size.
  const line = await element('.working button.now','node check.cjs')
  line.click()
  await vi.waitFor(() => expect(ConsoleSocket.opened.map(s => new URL(s.url).pathname + new URL(s.url).search)).toEqual(['/api/conversations/spring/background/4/ws?run=r1']))
  const print = (text: string) => ConsoleSocket.opened[0].receive(new TextEncoder().encode(text))
  print('시작\n\x1b[32m검사 1/3\x1b[0m\n')
  print('검사 2/3\n')
  await vi.waitFor(() => expect(document.querySelector('.working .out')?.textContent).toBe('시작\n검사 1/3\n검사 2/3'))
  expect(document.querySelector('.working .out .ok')?.textContent).toBe('검사 1/3')
  expect(document.querySelector('.working .last')).toBeNull()
  reply('/api/conversations/spring/terminals',{tabs:[],background:[],front:{n:4, command:command.line, started_at:stamp, exit_code:0},run:'r1'})
  ;(await button('터미널에서 보기')).click()
  await element('.ttab.ro.sel','node check.cjs')
  expect(location.pathname+location.search).toBe('/c/spring/panel/terminal?job=4')
  line.click()
  await vi.waitFor(() => expect(document.querySelector('.working .out')).toBeNull())
  conversation({...view, retry:{busy:true, at:new Date(Date.now()+8000).toISOString(), try:2, of:5}})
  sendEvent('sandbox',{conversation:'spring'})
  expect((await element('.working .warn','서버가 바쁨')).textContent).toMatch(/^서버가 바쁨 · [78]초 뒤 다시 시도 \(2\/5\)$/)
  conversation({...view, compacting:true})
  sendEvent('sandbox',{conversation:'spring'})
  await element('.working [role=status]','컨텍스트 압축 중')
  conversation({...view, activity:'파일 읽는 중 · 원고.txt', kind:'read', jobs:[{n:7, command:'npm run dev', started_at:new Date(Date.now()-65000).toISOString(), exit_code:0}]})
  sendEvent('sandbox',{conversation:'spring'})
  await element('.chat .msg + .working','파일 읽는 중 · 원고.txt')
  // Commands left running are counted over the box, and one can be ended there.
  const stop = vi.fn((_?: RequestInit) => Response.json({}))
  reply('/api/conversations/spring/background/7/stop?run=r1', stop)
  ;(await element('button.jobs','명령 1개 도는 중')).click()
  expect((await element('.jobrow','npm run dev')).textContent).toMatch(/^npm run dev1분 \d초$/)
  ;(await button('끝내기')).click()
  expect(stop).not.toHaveBeenCalled()
  ;(await element('.jobrow button','정말 끝내기')).click()
  await vi.waitFor(() => expect(stop).toHaveBeenCalledOnce())
  const summary = await element('main button','원고 확인')
  expect(summary.textContent).toContain('완료 1/전체 3')
  summary.click()
  await visible('.panel input[aria-label="원고 확인 완료"]')
  expect(location.pathname).toBe('/c/spring/panel/todos')
  // A reply that ended with items left says so instead of looking still at work.
  conversation({status:'idle', todos:[...todos]})
  sendEvent('todo',{conversation:'spring'})
  await element('main .todo-strip','응답 끝남 · 미완료 2개')
  expect(document.querySelector('.working')).toBeNull()
  conversation({todos:todos.map(t => ({...t,status:'done'}))})
  sendEvent('todo',{conversation:'spring'})
  await vi.waitFor(() => expect(document.querySelector('main .todo-strip')).toBeNull())
})

it('답변 바로 뒤에서 턴의 변경 합계를 보고 턴 전체 또는 파일 하나를 변경 패널로 연다', async () => {
  const diff = '/api/conversations/spring/diff?turn=4'
  const path = '작물/배.txt'
  const query = encodeURIComponent(path)
  const changes = vi.fn(() => Response.json({from:4, to:5, files:[{path,added:3,deleted:1},{path:'콩.txt',added:7,deleted:4}]}))
  reply(diff, changes)
  reply(diff+'&file='+query, {patch:'@@ -1 +1 @@\n-과일\n+배\n'})
  reply('/api/conversations/spring/diff?turn=5', {from:5, to:0, files:[]})
  await open(conversation({turns:[{seq:4,at:stamp},{seq:5,at:stamp}], items:[human(9,4,'작물을 고쳐 줘'),answer(10,'고쳤습니다.'),human(11,5,'확인해 줘')]}))
  const rail = await button('채팅 이력 바로가기')
  rail.focus()
  const entry = await visible('nav[aria-label="채팅 이력 바로가기"] button','작물을 고쳐 줘')
  expect(entry.textContent).toContain('변경')
  entry.focus()
  entry.dispatchEvent(new KeyboardEvent('keydown',{key:'Escape', bubbles:true}))
  await vi.waitFor(() => expect(entry.isConnected).toBe(false))
  expect(document.activeElement).toBe(rail)
  const summary = await element('#item-10 + .turn-changes button','파일 2개')
  expect(summary.textContent).toContain('+10')
  expect(summary.textContent).toContain('−5')
  expect(document.querySelectorAll('.chat .turn-changes')).toHaveLength(1)
  sendEvent('delta',{conversation:'spring', text:'확인 중입니다.'})
  await element('.chat p','확인 중입니다.')
  expect(changes).toHaveBeenCalledOnce()
  summary.click()
  await visible('.panel .dfile button',path)
  expect(location.pathname + location.search).toBe('/c/spring/panel/changes?turn=4')
  ;(await element('.chat button',path)).click()
  await visible('.panel .dfile button[aria-expanded=true]',path)
  await visible('.panel .code .l.a','배')
  expect(location.search).toBe('?turn=4&path='+query)
})

it('위에서 답변을 읽다가 맨 아래로 돌아가면 새 답변도 따라간다', async () => {
  await open(conversation({status:'working',items:[human(1,1,'계획을 보여 줘'),human(3,2,'계절별로 알려 줘')]}))
  const chat = await element('.chat')
  vi.spyOn(chat,'getBoundingClientRect').mockReturnValue(new DOMRect(0,0,1000,400))
  for (const [i,word] of [...chat.querySelectorAll<HTMLElement>('.msg.me')].entries()) {
    vi.spyOn(word,'getBoundingClientRect').mockImplementation(() => new DOMRect(0,400+i*400-chat.scrollTop,760,50))
  }
  const rail = await button('채팅 이력 바로가기')
  rail.click()
  const current = 'nav[aria-label="채팅 이력 바로가기"] button[aria-current]'
  let height = 900
  Object.defineProperties(chat, {scrollHeight:{get:() => height},clientHeight:{value:400}})
  for (const top of [500, 380]) {
    chat.scrollTop = top
    chat.dispatchEvent(new Event('scroll'))
  }
  await visible(current,'계획을 보여 줘')
  const down = await button('맨 아래로')
  expect(down.querySelector('.dot')).not.toBeNull()
  sendEvent('delta',{conversation:'spring', text:'봄에는'})
  await element('.chat p','봄에는')
  expect(chat.scrollTop).toBe(380)
  down.click()
  await vi.waitFor(() => expect(down.isConnected).toBe(false))
  expect(chat.scrollTop).toBeGreaterThanOrEqual(height-chat.clientHeight)
  chat.dispatchEvent(new Event('scroll'))
  await visible(current,'계절별로 알려 줘')
  height = 1600
  sendEvent('delta',{conversation:'spring', text:' 씨앗을 심어요.'})
  await element('.chat p','봄에는 씨앗을 심어요.')
  expect(chat.scrollTop).toBeGreaterThanOrEqual(height-chat.clientHeight)
  // A page that gets shorter pulls the place up, and can be longer again before the browser tells.
  chat.scrollTop = 1000
  height = 1700
  chat.dispatchEvent(new Event('scroll'))
  // Words the agent writes after a tool call are another message: its own paragraph, with when it began.
  const later = '2026-12-01T12:05:00Z'
  sendEvent('delta',{conversation:'spring', text:'여름에는 물을 줘요.', start:later})
  const next = await element('.chat .msg p','여름에는 물을 줘요.')
  expect(next.closest('.msg')!.querySelector('time')!.getAttribute('datetime')).toBe(later)
  expect(chat.scrollTop).toBeGreaterThanOrEqual(height-chat.clientHeight)
  expect(Array.from(document.querySelectorAll('.chat .msg:not(.me) p'),p => p.textContent).slice(-2)).toEqual(['봄에는 씨앗을 심어요.','여름에는 물을 줘요.'])
})
