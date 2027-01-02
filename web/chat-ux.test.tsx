import { expect, it, vi } from 'vitest'
import { button, conversation, element, open, press, reply, sendEvent, stamp, visible, write } from './console_fixture'

const human = (id: number, seq: number, text: string) => ({id, seq, text, recorded_at:stamp, kind:'human'})
const answer = (id: number, text: string) => ({id, text, recorded_at:stamp, kind:'assistant'})

it('이력에서 아직 읽지 않은 원문까지 이전 페이지를 거슬러 올라가고, 같은 원문으로 다시 이동한다', async () => {
  const scroll = vi.spyOn(HTMLElement.prototype, 'scrollIntoView')
  const words = ['작년 계획', '올봄 계획', '여름 계획'].map((summary,i) => ({summary, answer:'', seq:i+1, recorded_at:stamp}))
  reply('/api/conversations/spring?before=101', {items:[human(51,2,'올봄 계획을 적어 줘'), ...Array.from({length:49},(_,i) => answer(52+i, '봄'))]})
  reply('/api/conversations/spring?before=51', {items:[human(1,1,'작년 계획을 보여 줘')]})
  await open(conversation({words, items:[human(101,3,'여름 계획을 적어 줘')]}))
  expect(document.querySelector('[data-at="word-1"]')).toBeNull()
  const rail = await button('채팅 이력 바로가기')
  for (let count = 1; count <= 2; count++) {
    rail.click()
    ;(await visible('nav[aria-label="채팅 이력 바로가기"] button','작년 계획')).click()
    const target = await element('[data-at="word-1"].jump','작년 계획을 보여 줘')
    await vi.waitFor(() => expect(scroll.mock.contexts.filter(node => node === target)).toHaveLength(count))
    expect(scroll).toHaveBeenCalledWith({block:'center',behavior:'smooth'})
    expect(location.hash).toBe('#word-1')
  }
  await element('[data-at="word-2"]','올봄 계획을 적어 줘')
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
  conversation({...view, activity:'파일 읽는 중 · 원고.txt'})
  sendEvent('sandbox',{conversation:'spring'})
  await element('.chat .msg + .working','파일 읽는 중 · 원고.txt')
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
  const diff = '/api/conversations/spring/diff?range=turn%3A4'
  const path = '작물/배.txt'
  const query = encodeURIComponent(path)
  const changes = vi.fn(() => Response.json({files:[{path,added:3,deleted:1,sum:'1'},{path:'콩.txt',added:7,deleted:4,sum:'2'}]}))
  reply(diff, changes)
  reply(diff+'&file='+query, {path, added:3, deleted:1, sum:'1', patch:'@@ -1 +1 @@\n-과일\n+배\n'})
  reply('/api/conversations/spring/diff?range=turn%3A5', {files:[]})
  await open(conversation({turns:[{seq:4,at:stamp},{seq:5,at:stamp}], items:[human(9,4,'작물을 고쳐 줘'),answer(10,'고쳤습니다.'),human(11,5,'확인해 줘')]}))
  const rail = await button('채팅 이력 바로가기')
  rail.focus()
  const entry = await visible('nav[aria-label="채팅 이력 바로가기"] button','작물을 고쳐 줘')
  expect(entry.textContent).toContain('변경')
  entry.focus()
  entry.dispatchEvent(new KeyboardEvent('keydown',{key:'Escape', bubbles:true}))
  await vi.waitFor(() => expect(entry.isConnected).toBe(false))
  expect(document.activeElement).toBe(rail)
  const summary = await element('[data-at="item-10"] + .turn-changes button','파일 2개')
  expect(summary.textContent).toContain('+10')
  expect(summary.textContent).toContain('−5')
  expect(document.querySelectorAll('.chat .turn-changes')).toHaveLength(1)
  sendEvent('delta',{conversation:'spring', text:'확인 중입니다.'})
  await element('.chat p','확인 중입니다.')
  expect(changes).toHaveBeenCalledOnce()
  summary.click()
  await visible('.panel .dn','배.txt')
  expect(location.pathname + location.search).toBe('/c/spring/panel/changes?range=turn%3A4')
  ;(await element('.chat button',path)).click()
  await visible('.panel .dn[aria-expanded=true]','배.txt')
  await visible('.panel .code .l.a','배')
  expect(location.search).toBe('?range=turn%3A4&path='+query)
})

it('본 대화와 곁질문의 답이 함께 들어와도 각 입력창의 초안과 답이 섞이지 않는다', async () => {
  conversation({id:'aside', side:true, status:'working'})
  const path = conversation({status:'working', sides:[{id:'aside', title:'따로 묻기', at:stamp}]})
  await open(path + '/panel/side?chat=aside')
  const main = await element('.cbox textarea') as HTMLTextAreaElement
  const side = await element('.side-box textarea') as HTMLTextAreaElement
  write(main, '본 대화 초안')
  sendEvent('delta', {conversation:'aside', text:'별도'})
  sendEvent('delta', {conversation:'spring', text:'본 대화 답변'})
  write(side, '곁질문 초안')
  sendEvent('delta', {conversation:'aside', text:' 답변'})
  await element('.side-words p', '별도 답변')
  await element('.chat p', '본 대화 답변')
  expect([main.value, side.value]).toEqual(['본 대화 초안', '곁질문 초안'])
  expect(document.activeElement).toBe(side)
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
  chat.dispatchEvent(new Event('scroll'))
  await visible(current,'계절별로 알려 줘')
  height = 1600
  sendEvent('delta',{conversation:'spring', text:' 씨앗을 심어요.'})
  await element('.chat p','봄에는 씨앗을 심어요.')
  expect(chat.scrollTop).toBeGreaterThanOrEqual(height-chat.clientHeight)
  // Words the agent writes after a tool call are another message: its own paragraph, with when it began.
  const later = '2026-12-01T12:05:00Z'
  sendEvent('delta',{conversation:'spring', text:'여름에는 물을 줘요.', start:later})
  const next = await element('.chat .msg p','여름에는 물을 줘요.')
  expect(next.closest('.msg')!.querySelector('time')!.getAttribute('datetime')).toBe(later)
  expect(chat.scrollTop).toBeGreaterThanOrEqual(height-chat.clientHeight)
  expect(Array.from(document.querySelectorAll('.chat .msg:not(.me) p'),p => p.textContent).slice(-2)).toEqual(['봄에는 씨앗을 심어요.','여름에는 물을 줘요.'])
})

it('줄의 첫 단어를 골라도 인용과 댓글이 잘리지 않고, 폰의 메뉴를 치운 뒤와 댓글을 쓰는 동안에도 고른 글이 보인다', async () => {
  // The emulated browser neither lays a page out nor paints a range. The word stands at the left edge of a phone, and what opens for it is wider than the room around it.
  const marks = new Map<string, Set<StaticRange>>(), painted = () => Array.from(marks.get('picked') ?? [], r => r.startContainer.textContent!.slice(r.startOffset, r.endOffset)).join('')
  vi.stubGlobal('CSS', Object.assign(Object.create(CSS), {highlights: marks}))
  vi.stubGlobal('Highlight', Set)
  vi.stubGlobal('StaticRange', class { constructor(range: StaticRangeInit) { Object.assign(this, range) } })
  const word = new DOMRect(12, 200, 28, 20), size = {width: 230, height: 52}, room = {width: 390, height: 600}
  vi.spyOn(Range.prototype, 'getBoundingClientRect').mockReturnValue(word)
  vi.spyOn(HTMLElement.prototype, 'offsetWidth', 'get').mockReturnValue(size.width)
  vi.spyOn(HTMLElement.prototype, 'offsetHeight', 'get').mockReturnValue(size.height)
  await open(conversation({items:[human(1,1,'봄 작물을 알려 줘'),answer(2,'봄에 심을 작물입니다.')]}))
  const chat = await element('.chat'), page = await element('.chat .msg:not(.me) p','봄에 심을'), text = page.firstChild!
  for (const box of [chat, chat.parentElement!]) Object.defineProperties(box, {clientWidth:{value:room.width},clientHeight:{value:room.height}})
  const point = (type: string, pointerType: string) => page.dispatchEvent(new PointerEvent(type,{pointerType,bubbles:true}))
  const pick = (by: string) => {point('pointerdown',by); getSelection()!.setBaseAndExtent(text,0,text,2); point('pointerup',by)}
  const pressElsewhere = (by: string) => {point('pointerdown',by); point('pointerup',by); getSelection()!.removeAllRanges()}
  // Where something stands, once nothing of it is cut off.
  async function whole(selector: string) {
    const {style} = await element(selector), left = parseFloat(style.left), top = parseFloat(style.top)
    expect([left >= 0, left + size.width <= room.width, top >= 0, top + size.height <= room.height]).toEqual([true, true, true, true])
    return {top, bottom: top + size.height}
  }
  pick('touch')
  // The phone has its own menu and handles right by the word.
  expect((await whole('.selbar')).top).toBeGreaterThan(word.bottom + 100)
  expect(painted()).toBe('')
  pressElsewhere('touch')
  await vi.waitFor(() => expect(painted()).toBe('봄에'))
  ;(await button('댓글')).click()
  const field = await element('.cbubble textarea') as HTMLTextAreaElement
  expect((await whole('.cbubble')).top).toBeGreaterThanOrEqual(word.bottom)
  expect([document.activeElement, painted()]).toEqual([field, '봄에'])
  write(field, '몇 월인가요?')
  press(field, 'Enter')
  await element('.cchip', '몇 월인가요?')
  expect([painted(), document.querySelector('.selbar, .cbubble')]).toEqual(['', null])

  const gone = () => vi.waitFor(() => expect([painted(), document.querySelector('.selbar')]).toEqual(['', null]))
  pick('touch')
  await element('.selbar')
  pressElsewhere('touch')
  await vi.waitFor(() => expect(painted()).toBe('봄에'))
  pressElsewhere('touch')
  await gone()
  // A mouse has nothing by the word, and a click elsewhere leaves it.
  pick('mouse')
  expect((await whole('.selbar')).bottom).toBeLessThanOrEqual(word.top)
  pressElsewhere('mouse')
  await gone()
})

it('새 탭 생성과 대화 드래그 분할에 애니메이션을 적용하고 동작 줄이기 설정을 따른다', async () => {
  const animated: HTMLElement[] = []
  const origAnimate = HTMLElement.prototype.animate
  HTMLElement.prototype.animate = vi.fn(function (this: HTMLElement) { animated.push(this); return {} as Animation })
  try {
    const first = conversation({id: 'spring', title: '봄'})
    const second = conversation({id: 'autumn', title: '가을'})
    const third = conversation({id: 'winter', title: '겨울'})
    await open(first)
    window.dispatchEvent(new KeyboardEvent('keydown', {key: 't', code: 'KeyT', altKey: true, bubbles: true, cancelable: true}))
    await element('.tabs')
    const autumnRow = await element('[data-place="' + second + '"]')
    autumnRow.dispatchEvent(new MouseEvent('auxclick', {button: 1, bubbles: true, cancelable: true}))
    await vi.waitFor(() => expect(document.querySelectorAll('.tabs > .tab')).toHaveLength(3))
    expect(animated.some(el => el.classList.contains('tab'))).toBe(true)
    const panes = await element('.panes')
    vi.spyOn(panes, 'getBoundingClientRect').mockReturnValue(new DOMRect(0, 0, 1200, 600))
    // The row can disappear before the browser reports the end. Moving back over the list must not leave it in drag mode.
    const spring = await element('[data-place="' + first + '"]')
    // The DOM emulator only supplies Event for DragEvent.
    vi.stubGlobal('DragEvent', class extends MouseEvent {
      dataTransfer: DataTransfer | null
      constructor(type: string, init: DragEventInit) { super(type, init); this.dataTransfer = init.dataTransfer ?? null }
    })
    const start = new DragEvent('dragstart', {bubbles: true, cancelable: true, dataTransfer: new DataTransfer()})
    spring.dispatchEvent(start)
    await element('.task-scroll.moving')
    autumnRow.dispatchEvent(new PointerEvent('pointermove', {bubbles: true, pointerType: 'mouse'}))
    await vi.waitFor(() => expect(document.querySelector('.task-scroll.moving')).toBeNull())
    // In the app a move stays within the window. Losing capture cancels the preview without opening a side.
    window.theoraDesktop = {quit:false, startup:false, repairing:'', helper:'', hotkey:'', connectionError:''}
    window.dispatchEvent(new Event('theora-desktop'))
    await element('.titlebar .tabs')
    expect(spring.getAttribute('draggable')).toBe('false')
    vi.spyOn(document, 'elementFromPoint').mockReturnValue(panes)
    const point = (type: string, x: number) => spring.dispatchEvent(new PointerEvent(type, {pointerId: 1, pointerType: 'mouse', isPrimary: true,
      bubbles: true, clientX: x, clientY: 300, buttons: type === 'pointerup' ? 0 : 1}))
    point('pointerdown', 120)
    point('pointermove', 900)
    await element('.dropzone', '오른쪽에 열기')
    point('lostpointercapture', 900)
    await vi.waitFor(() => expect(document.querySelector('.dropzone,.panes.two,.moving-item')).toBeNull())
    point('pointerdown', 120)
    point('pointermove', 900)
    await element('.dropzone', '오른쪽에 열기')
    animated.length = 0
    point('pointerup', 900)
    await element('.panes.two')
    expect(animated.some(el => el.classList.contains('main'))).toBe(true)
    // With prefers-reduced-motion, new tabs skip script animations.
    const match = window.matchMedia.bind(window)
    vi.spyOn(window, 'matchMedia').mockImplementation(q => q === '(prefers-reduced-motion: reduce)' ? {...match(q), matches: true} as MediaQueryList : match(q))
    animated.length = 0
    const winterRow = await element('[data-place="' + third + '"]')
    winterRow.dispatchEvent(new MouseEvent('auxclick', {button: 1, bubbles: true, cancelable: true}))
    await vi.waitFor(() => expect(document.querySelectorAll('.tabs > .tab')).toHaveLength(3))
    expect(animated).toHaveLength(0)
  } finally {
    delete window.theoraDesktop
    HTMLElement.prototype.animate = origAnimate
  }
})
