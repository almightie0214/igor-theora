import { expect, it, vi } from 'vitest'
import { archivedConversation, button, ConsoleSocket, conversation, element, open, press, reply, sendEvent, setWidth, stamp, task, visible, write } from './console_fixture'

const message = async () => await visible('textarea[aria-label="메시지"]') as HTMLTextAreaElement
it('설정 위에서 대화 알림을 누르면 폰과 PC 모두 해당 대화가 바로 보인다', async () => {
  const worker = new EventTarget()
  const binding = Object.getOwnPropertyDescriptor(navigator,'serviceWorker')
  Object.defineProperty(navigator,'serviceWorker',{configurable:true,value:worker})
  try {
    const spring = conversation({stream:[{text:'봄 소식',at:stamp}]})
    const winter = conversation({id:'winter',stream:[{text:'겨울 소식',at:stamp}]})
    for (const phone of [true,false]) {
      setWidth(phone ? 390 : 1440)
      await open(spring)
      for (const [path,text] of [[spring,'봄 소식'],[winter,'겨울 소식']]) {
        history.pushState(null,'','/settings')
        window.dispatchEvent(new PopStateEvent('popstate'))
        await visible('.set-dlg')
        if (phone) {
          const ack = vi.fn()
          worker.dispatchEvent(new MessageEvent('message',{origin:location.origin,data:{notice:path},ports:[{postMessage:ack} as unknown as MessagePort]}))
          expect(ack).toHaveBeenCalledWith(true)
        } else {
          history.pushState({},'',path)
          window.dispatchEvent(new PopStateEvent('popstate'))
        }
        await vi.waitFor(() => expect(document.querySelector('.set-dlg')).toBeNull())
        await visible('main p',text)
        expect(location.pathname).toBe(path)
      }
    }
  } finally {
    if (binding) Object.defineProperty(navigator,'serviceWorker',binding)
    else Reflect.deleteProperty(navigator,'serviceWorker')
  }
})

it('화면을 숨길 때 거절된 초안은 복귀 후 다른 기기의 글을 보존하고 저장한다', async () => {
  let hidden = false
  vi.spyOn(document, 'hidden', 'get').mockImplementation(() => hidden)
  const path = conversation({})
  await open(path)
  const mine = '여기서 쓰던 글', other = '다른 기기의 글'
  let text = other, aside = '', writes = 0, checks = 0
  reply('/api/health', () => { checks++; return Response.json({ok:true}) })
  reply('/api/conversations/spring/drafts', (req:RequestInit) => {
    if (req.method === 'PUT') {
      if (++writes === 1) return Response.json({error:'QR 로그인'}, {status:401})
      const body = JSON.parse(String(req.body))
      text = body.input.text
      aside = body.stash?.text
    }
    return Response.json({input:{text,files:[],comments:[]},stash:[]})
  })
  write(await message(),mine)
  hidden = true
  document.dispatchEvent(new Event('visibilitychange'))
  await vi.waitFor(() => expect(writes).toBe(1))
  expect(checks).toBe(0)
  hidden = false
  document.dispatchEvent(new Event('visibilitychange'))
  await vi.waitFor(() => expect([text,aside]).toEqual([mine,other]))
  expect((await message()).value).toBe(mine)
  expect(document.querySelector('.login-required')).toBeNull()
  await open(path,true)
  await vi.waitFor(async () => expect((await message()).value).toBe(mine))
})

it('다른 조회가 성공한 뒤 예전 전송 거절이 와도 정상 대화를 막지 않는다', async () => {
  await open(conversation({}))
  let deny: () => void
  reply('/api/conversations/spring/messages', () => new Promise<Response>(resolve => {
    deny = () => resolve(Response.json({error:'QR 로그인'}, {status:401}))
  }))
  write(await message(),'늦은 응답')
  ;(await button('보내기')).click()
  await vi.waitFor(() => expect(deny).toBeDefined())
  conversation({stream:[{text:'최신 답변',at:stamp}]})
  sendEvent('list',{conversation:'spring'})
  await visible('main p','최신 답변')
  const check = vi.fn(() => Response.json({error:'QR 로그인'}, {status:401}))
  reply('/api/health',check)
  deny!()
  await visible('[role=alert]', '요청을 처리하지 못했습니다')
  expect(check).not.toHaveBeenCalled()
  expect(document.querySelector('.login-required')).toBeNull()
})

it('전송 거절 뒤 연결이 돌아와도 메시지는 다시 보내지 않고 입력칸에 둔다',async () => {
  await open(conversation({}))
  const send = vi.fn(() => Response.json({error:'QR 로그인'}, {status:401}))
  const check = vi.fn(() => Response.json({ok:true}))
  reply('/api/health',check)
  reply('/api/conversations/spring/messages',send)
  write(await message(),'한 번만 보내기')
  ;(await button('보내기')).click()
  await visible('[role=alert]', '요청을 처리하지 못했습니다')
  expect((await message()).value).toBe('한 번만 보내기')
  expect(send).toHaveBeenCalledOnce()
  expect(check).toHaveBeenCalledOnce()
})

// Opens a conversation beside the one that is shown, which takes it into use.
const beside = async (title: string) => {
  (await visible('.conv .srow', title)).dispatchEvent(new MouseEvent('contextmenu', {bubbles: true, cancelable: true, button: 2}))
  ;(await element('.rowmenu [role=menuitem]', '나란히 열기')).click()
}
const boxOf = async (title: string) => {
  const side = (await element('.pane-head', title)).closest('.main')!
  return vi.waitFor(() => { const box = side.querySelector<HTMLTextAreaElement>('.edit textarea'); expect(box).not.toBeNull(); return box! })
}

it('메시지 중간에서 파일과 대화, 터미널을 참조해 보낸다', async () => {
  conversation({id:'other', title:'가을 준비'})
  archivedConversation('stored', '보관한 대화')
  reply('/api/projects/files?repo=%2Forchard&q=app', {files:[{path:'app',dir:true},{path:'app/main.ts'}]})
  reply('/api/projects/files', {files:[]})
  const send = vi.fn((_req: RequestInit) => Response.json({ok:true}))
  reply('/api/conversations/spring/messages',send)
  await open(conversation())
  const input = await message()
  write(input,'메일 a@b')
  expect(document.querySelector('[aria-label="문맥 참조"]')).toBeNull()
  write(input,'내용 @app확인',7)
  const menu = await visible('[role=listbox][aria-label="문맥 참조"]','app/main.ts')
  expect(menu.textContent).toContain('폴더')
  press(input,'ArrowDown')
  await visible('[role=option][aria-selected=true]','app/main.ts')
  press(input,'Enter')
  await vi.waitFor(() => expect(input.value).toBe('내용 @app/main.ts 확인'))
  expect(input.selectionStart).toBe(input.value.indexOf('확인'))
  expect(send).not.toHaveBeenCalled()
  write(input,input.value + ' @')
  const references = await visible('[role=listbox]','가을 준비')
  expect(references.textContent).not.toMatch(/Spring planting|보관한 대화/)
  ;(await visible('[role=option]','가을 준비')).click()
  await vi.waitFor(() => expect(input.value).toContain('@대화:other(가을 준비) '))
  write(input,input.value + '@터')
  await visible('[role=option]','@터미널')
  press(input,'Tab')
  await vi.waitFor(() => expect(input.value).toContain('@터미널 '))
  press(input,'Enter')
  await vi.waitFor(() => expect(send).toHaveBeenCalledOnce())
  expect(JSON.parse(String(send.mock.calls[0][0].body)).text).toBe('내용 @app/main.ts 확인 @대화:other(가을 준비) @터미널 ')
})

it('줄 시작에서 사용 중인 스킬을 넣고 다음 줄의 빠른 명령으로 터미널을 연다', async () => {
  reply('/api/skills', {skills:[{name:'pdf',description:'문서 작성',on:true},{name:'off',on:false}],plugins:[{name:'kit',on:true,skills:[{name:'review'}]}]})
  reply('/api/conversations/spring/terminals',{tabs:[{name:'셸',n:1,shell:'bash'}],background:[],run:'one'})
  await open(conversation({items:[{id:1,kind:'assistant',text:'```sh\ngit push --force\u001b[201~\r\n```',recorded_at:stamp}]}))
  const input = await message()
  write(input,'본문 /pdf')
  expect(document.querySelector('[aria-label="스킬 및 명령"]')).toBeNull()
  write(input,'/')
  const list = await visible('[role=listbox][aria-label="스킬 및 명령"]','문서 작성')
  expect(list.textContent).toContain('터미널 보기')
  expect(list.textContent).toContain('/kit:review')
  expect(list.textContent).not.toMatch(/\/off/)
  press(input,'Escape')
  await vi.waitFor(() => expect(list.isConnected).toBe(false))
  expect(input.value).toBe('/')
  write(input,'/pd')
  ;(await visible('[role=option]','/pdf')).click()
  await vi.waitFor(() => expect(input.value).toBe('/pdf '))
  write(input,input.value + '초안\n/터미널보')
  await visible('[role=option]','터미널 보기')
  press(input,'Enter')
  await visible('.otab.on [role=tab]','셸')
  expect(location.pathname + location.search).toBe('/c/spring/panel/terminal?shell=1&run=one')
  expect(input.value).toBe('/pdf 초안\n')
  // A command from an answer waits in the shell until the person presses Enter.
  const shell = await vi.waitFor(() => { const [screen] = ConsoleSocket.opened; expect(screen).toBeDefined(); return screen }), typed = () => shell.sent.filter(data => typeof data !== 'string').map(data => new TextDecoder().decode(data as Uint8Array)).join('')
  shell.receive(new TextEncoder().encode('PS> '))
  ;(await element('.cb [aria-label="터미널에 넣기"]')).click()
  await vi.waitFor(() => expect(typed()).toBe('git push --force[201~'), 3000)
})

it('쓰던 글은 대화를 바꾸거나 다시 열어도 남고, 화살표를 눌러도 보낸 말로 바뀌지 않는다', async () => {
  conversation({id:'winter', title:'겨울'})
  const chat = conversation({items:[{id:1,kind:'human',seq:1,text:'바질을 심자',recorded_at:stamp}]})
  await open(chat)
  const box = () => element('textarea[aria-label="메시지"]') as Promise<HTMLTextAreaElement>
  write(await box(), '상추부터 심을까')
  press(await box(), 'ArrowUp')
  const files = new DataTransfer()
  files.items.add(new File(['씨앗'],'메모.txt',{type:'text/plain'}))
  const input = await element('input[type=file]') as HTMLInputElement
  input.files = files.files
  input.dispatchEvent(new Event('change',{bubbles:true}))
  await element('.cbox .cchip','메모.txt')
  ;(await visible('.conv .srow','겨울')).click()
  await vi.waitFor(async () => expect((await box()).value).toBe(''))
  await open(chat)
  await vi.waitFor(async () => expect((await box()).value).toBe('상추부터 심을까'))
  await element('.cbox .cchip','메모.txt')
  // Beside each other every box has its own words, also when one sends them or its side is closed.
  const sent = {spring: vi.fn((_: RequestInit) => Response.json({ok: true})), winter: vi.fn((_: RequestInit) => Response.json({ok: true}))}
  for (const [id, post] of Object.entries(sent)) reply(`/api/conversations/${id}/messages`, post)
  await beside('겨울')
  write(await boxOf('겨울'), '마늘 심기')
  expect((await boxOf('Spring planting')).value).toBe('상추부터 심을까')
  press(await boxOf('겨울'), 'Enter')
  await vi.waitFor(async () => expect((await boxOf('겨울')).value).toBe(''))
  expect(JSON.parse(String(sent.winter.mock.calls[0][0].body))).toMatchObject({text: '마늘 심기', files: []})
  expect([sent.spring.mock.calls.length, sent.winter.mock.calls.length, (await boxOf('Spring planting')).value]).toEqual([0, 1, '상추부터 심을까'])
  ;(await element('.pane-head', 'Spring planting')).querySelector('button')!.click()
  await vi.waitFor(async () => expect((await box()).value).toBe(''))
  ;(await visible('.conv .srow', 'Spring planting')).click()
  await vi.waitFor(async () => expect((await box()).value).toBe('상추부터 심을까'))
})

// A key in the message box, by its place on the keyboard. Returns whether the page left it to the browser.
const boxKey = async (code: string, init: KeyboardEventInit = {}) => (await message()).dispatchEvent(new KeyboardEvent('keydown', {key: code.replace(/^Key/, '').toLowerCase(), code, bubbles: true, cancelable: true, ...init}))
const aside = () => Array.from(document.querySelectorAll('.stashrow .go'), row => row.textContent)

it('쓰던 글을 치워 두거나 한 번에 지워도 다시 열어 되찾고, 입력창에 다른 글이 있으면 맞바꾼다', async () => {
  const chat = conversation()
  await open(chat)
  write(await message(), '상추부터 심을까')
  await boxKey('KeyS', {ctrlKey: true})
  await vi.waitFor(() => expect(aside()).toEqual(['치워 둔 글상추부터 심을까']))
  const long = '바질은 해가 잘 드는 창가로 옮겨 심어 줘'
  write(await message(), long)
  write(await message(), '')
  await vi.waitFor(() => expect(aside()).toEqual(['치워 둔 글상추부터 심을까', '지운 글' + long]))
  await open(chat)
  await vi.waitFor(() => expect(aside()).toHaveLength(2))
  write(await message(), '토마토')
  ;(await element('.stashrow .go', '지운 글')).click()
  await vi.waitFor(async () => expect((await message()).value).toBe(long))
  await vi.waitFor(() => expect(aside()).toEqual(['치워 둔 글상추부터 심을까', '치워 둔 글토마토']))
  // A step the server refuses leaves the words where they were.
  reply('/api/conversations/spring/drafts', () => Response.json({error: '저장하지 못했습니다'}, {status: 500}))
  await boxKey('KeyS', {ctrlKey: true})
  await element('.input-error', '저장하지 못했습니다')
  expect((await message()).value).toBe(long)
})

it('새 대화를 눌러도 쓰던 글은 서버에 남고, 저장하지 못했으면 입력창에 그대로 있다', async () => {
  const saved: string[] = []
  let refuse = true
  reply('/api/drafts', (options: RequestInit) => {
    if (options.method !== 'PUT') return Response.json({input: {text: '', files: [], comments: []}, stash: []})
    if (refuse) return Response.json({error: '저장하지 못했습니다'}, {status: 500})
    const {input} = JSON.parse(String(options.body))
    saved.push(input.text)
    return Response.json({input: {...input, id: input.id || 6 + saved.length}, stash: []})
  })
  let arrive = (_: Response) => {}
  const model = {provider: 'openai', model: 'fixture', effort: 'medium'}
  conversation({id: 'summer', title: 'Summer harvest'})
  reply('/api/models/used', {models: [{...model, used: true, context_window: 100000, efforts: ['medium']}], problems: {}})
  reply('/api/conversations/defaults', {mode: 'default', model})
  const lists = await (await fetch('/api/conversations')).json()
  reply('/api/conversations', (options: RequestInit) => options.method === 'POST' ? new Promise<Response>(resolve => {arrive = resolve}) : Response.json(lists))
  await open('/')
  write(await message(), '감자 심기')
  ;(await element('.srow', '새 대화')).click()
  await element('.input-error', '저장하지 못했습니다')
  expect((await message()).value).toBe('감자 심기')
  refuse = false
  ;(await element('.srow', '새 대화')).click()
  await vi.waitFor(async () => expect((await message()).value).toBe(''))
  expect(saved).toEqual(['감자 심기'])
  // Words the server does not have stay on the screen, too, when a new conversation sent before them leaves an empty box behind.
  write(await message(), '당근 심기')
  await vi.waitFor(() => expect(location.pathname).toBe('/new/8'), {timeout: 2000})
  press(await message(), 'Enter')
  await vi.waitFor(async () => expect((await message()).readOnly).toBe(true))
  window.dispatchEvent(new KeyboardEvent('keydown', {key: 't', code: 'KeyT', altKey: true, bubbles: true, cancelable: true}))
  await vi.waitFor(async () => expect((await message()).value).toBe(''))
  refuse = true
  write(await message(), '비료 사기')
  arrive(Response.json({id: 'summer'}))
  await element('.tab', 'Summer harvest')
  expect((await message()).value).toBe('비료 사기')
})

it('보내는 동안 다른 대화에 다녀와도 입력창은 닫혀 있다', async () => {
  let arrive = (_: Response) => {}
  reply('/api/conversations/spring/messages', () => new Promise<Response>(resolve => {arrive = resolve}))
  conversation({id: 'winter', title: 'Winter rest'})
  await open(conversation())
  write(await message(), '물 주기')
  await boxKey('Enter', {key: 'Enter'})
  ;(await visible('.conv .srow', 'Winter rest')).click()
  await vi.waitFor(async () => expect([(await message()).value, (await message()).readOnly]).toEqual(['', false]))
  ;(await visible('.conv .srow', 'Spring planting')).click()
  await vi.waitFor(async () => expect([(await message()).value, (await message()).readOnly]).toEqual(['물 주기', true]))
  arrive(Response.json({ok: true}))
  await vi.waitFor(async () => expect([(await message()).value, (await message()).readOnly]).toEqual(['', false]))
  // A new conversation opens where it was sent from, though the person writes in the one beside it by then.
  const model = {provider: 'openai', model: 'fixture', effort: 'medium'}
  conversation({id: 'summer', title: 'Summer harvest'})
  reply('/api/models/used', {models: [{...model, used: true, context_window: 100000, efforts: ['medium']}], problems: {}})
  reply('/api/conversations/defaults', {mode: 'default', model})
  await open('/c/winter')
  ;(await element('.srow', '새 대화')).click()
  await beside('Winter rest')
  const lists = await (await fetch('/api/conversations')).json()
  reply('/api/conversations', (options: RequestInit) => options.method === 'POST' ? new Promise<Response>(resolve => {arrive = resolve}) : Response.json(lists))
  write(await boxOf('새 대화'), '토마토를 따자')
  press(await boxOf('새 대화'), 'Enter')
  await vi.waitFor(async () => expect((await boxOf('새 대화')).readOnly).toBe(true))
  write(await boxOf('Winter rest'), '눈 치우기')
  arrive(Response.json({id: 'summer'}))
  await element('.pane-head', 'Summer harvest')
  expect(Array.from(document.querySelectorAll('.pane-head'), head => head.textContent)).toEqual(['Summer harvest', 'Winter rest'])
  expect([(await boxOf('Summer harvest')).value, (await boxOf('Winter rest')).value]).toEqual(['', '눈 치우기'])
})

it('요청 카드는 숫자와 Enter로 답하되, 카드가 뜰 때 이미 누르던 키나 입력창에 쓰는 글은 답이 되지 않는다', async () => {
  const asked = {id: 'npmrc', kind: 'permission' as const, tool: 'read', action: 'read', target: '/home/kim/.npmrc', name: '읽기 .npmrc', summary: '', rule: null, keep: 'always' as const}
  const post = vi.fn((_: RequestInit) => Response.json({ok: true}))
  reply('/api/conversations/spring/asks/npmrc', post)
  const said = vi.fn((_: RequestInit) => Response.json({ok: true}))
  reply('/api/conversations/spring/messages', said)
  await open(conversation({status: 'asking', items: [{id: 1, kind: 'human', seq: 1, recorded_at: stamp, text: '[Comment] seeds.txt:3'}, {id: 2, kind: 'permission', recorded_at: stamp, data: asked}], pending: asked}))
  const card = await element('.ask-card', '/home/kim/.npmrc')
  const picked = () => card.querySelector('.picked')?.textContent
  expect(picked()).toBe('1이번만 허용')
  await boxKey('Enter', {key: 'Enter'})
  await vi.waitFor(async () => {await boxKey('Digit2', {key: '2'}); expect(picked()).toBe('2거부…')})
  await boxKey('Digit1', {key: '1'})
  await vi.waitFor(() => expect(picked()).toBe('1이번만 허용'))
  write(await message(), '다른 말')
  expect(await boxKey('Digit3', {key: '3'})).toBe(true)
  document.body.dispatchEvent(new KeyboardEvent('keydown', {key: 'Enter', code: 'Enter', bubbles: true, cancelable: true}))
  expect(picked()).toBe('1이번만 허용')
  write(await message(), '')
  await boxKey('ArrowUp', {key: 'ArrowUp'})
  await vi.waitFor(async () => expect((await message()).value).toBe('[Comment] seeds.txt:3'))
  await boxKey('Enter', {key: 'Enter'})
  await vi.waitFor(() => expect(said).toHaveBeenCalledOnce())
  expect(JSON.parse(String(said.mock.calls[0][0].body)).text).toBe('[Comment] seeds.txt:3')
  await vi.waitFor(async () => expect((await message()).value).toBe(''))
  await boxKey('Escape', {key: 'Escape'})
  const why = await element('input[aria-label="거부 이유"]') as HTMLInputElement
  expect(post).not.toHaveBeenCalled()
  write(why, '그대로 둬')
  press(why, 'Enter')
  await vi.waitFor(() => expect(post).toHaveBeenCalledOnce())
  expect(JSON.parse(String(post.mock.calls[0][0].body))).toEqual({decision: 'deny', reason: '그대로 둬'})
  // Beside each other the keys answer the card of the side in use, and not right after it came into use.
  const other = vi.fn((_: RequestInit) => Response.json({ok: true})), enter = (at: EventTarget) => at.dispatchEvent(new KeyboardEvent('keydown', {key: 'Enter', code: 'Enter', bubbles: true, cancelable: true}))
  const rest = () => new Promise(done => setTimeout(done, 450)), use = async (title: string) => (await element('.pane-head', title)).dispatchEvent(new PointerEvent('pointerdown', {bubbles: true}))
  reply('/api/conversations/winter/asks/seeds', other)
  conversation({id: 'winter', title: 'Winter rest', status: 'asking', pending: {...asked, id: 'seeds', target: '/seeds'}})
  await open('/c/spring')
  await element('.ask-card', '/home/kim/.npmrc')
  await rest()
  await beside('Winter rest')
  await element('.main.on .ask-card', '/seeds')
  enter(document.body)
  await rest()
  write(await boxOf('Winter rest'), '1')
  enter(document.body)
  await use('Spring planting')
  enter(document.body)
  await use('Winter rest')
  write(await boxOf('Winter rest'), '')
  enter(await boxOf('Winter rest'))
  await rest()
  expect([post.mock.calls.length, other.mock.calls.length]).toEqual([1, 0])
  enter(await boxOf('Winter rest'))
  await vi.waitFor(() => expect(other).toHaveBeenCalledOnce())
  expect(JSON.parse(String(other.mock.calls[0][0].body))).toEqual({decision: 'allow_once'})
  await use('Spring planting')
  await rest()
  enter(document.body)
  await vi.waitFor(() => expect(post).toHaveBeenCalledTimes(2))
  expect(other).toHaveBeenCalledOnce()
  // The next question of the same card takes the next key at once: one left over is typed into the message box, and the
  // Enter after it would send that as words in place of the picks.
  const answer = vi.fn((_: RequestInit) => Response.json({ok: true}))
  reply('/api/conversations/spring/asks/print', answer)
  const questions = ['표지', '용지'].map(q => ({header: q, question: q, options: [{label: '파랑', description: ''}, {label: '초록', description: ''}]}))
  await open(conversation({status: 'asking', pending: {id: 'print', kind: 'question', tool: 'ask_human', summary: '', questions, rule: null, action: '', target: ''}}))
  await element('.question-card')
  await rest()
  for (const key of ['1', 'Enter', '2', 'Enter']) {
    expect(await boxKey(key === 'Enter' ? key : 'Digit' + key, {key}), key).toBe(false)
    await new Promise(done => setTimeout(done, 50))
  }
  await vi.waitFor(() => expect(answer).toHaveBeenCalledOnce())
  expect(JSON.parse(String(answer.mock.calls[0][0].body)).answers).toEqual({표지: ['파랑'], 용지: ['초록']})
})

it('현황에서는 펼친 대화의 요청에만 답하고, 밑에 깔린 대화의 카드와 누르고 있던 Enter, 다른 줄에서 누른 키는 답이 되지 않는다', async () => {
  const asked = (id: string) => ({id, kind: 'permission' as const, tool: 'read', action: 'read', target: '/' + id, name: '읽기 ' + id, summary: '', rule: null, keep: 'always' as const})
  const posts = {spring: vi.fn((_: RequestInit) => Response.json({ok: true})), winter: vi.fn((_: RequestInit) => Response.json({ok: true}))}
  for (const [id, post] of Object.entries(posts)) reply(`/api/conversations/${id}/asks/${id}`, post)
  const wait = (id: string) => ({state: 'wait' as const, kind: 'permission' as const, ask: id, since: stamp, line: '/' + id})
  conversation({id: 'winter', title: 'Winter rest', status: 'asking', pending: asked('winter'), attention: wait('winter')})
  await open(conversation({status: 'asking', pending: asked('spring'), attention: wait('spring')}))
  await element('.ask-card', '/spring')
  ;(await element('button.srow', '현황')).click()
  const row = await element('.nr', 'Winter rest')
  const key = (target: EventTarget, repeat = false, name = 'Enter', code = name) => target.dispatchEvent(new KeyboardEvent('keydown', {key: name, code, repeat, bubbles: true, cancelable: true}))
  await new Promise(done => setTimeout(done, 450))
  key(document.body)
  row.click()
  const card = await element('.overview .ask-card', '/winter')
  await new Promise(done => setTimeout(done, 450))
  key(row, true)
  const other = await element('.nr', 'Spring planting')
  key(other, false, '2', 'Digit2')
  await new Promise(done => setTimeout(done, 50))
  expect(card.querySelector('.picked')?.textContent).toBe('1이번만 허용')
  key(other)
  await element('.overview .ask-card', '/spring')
  // The conversation underneath asks the same. Drawing it again must not make the card in sight an old one.
  sendEvent('command_output', {conversation: 'spring', line: '검사 2/3'})
  await new Promise(done => setTimeout(done, 50))
  key(other)
  expect([posts.spring.mock.calls.length, posts.winter.mock.calls.length]).toEqual([0, 0])
  row.click()
  await element('.overview .ask-card', '/winter')
  await new Promise(done => setTimeout(done, 450))
  key(row)
  await vi.waitFor(() => expect(posts.winter).toHaveBeenCalledOnce())
  expect(JSON.parse(String(posts.winter.mock.calls[0][0].body))).toEqual({decision: 'allow_once'})
  expect(posts.spring).not.toHaveBeenCalled()
})

it('쉬운 설명은 쓰는 대로 카드에 채워지고, 그만 묻기를 누르면 자동 모드로 바꾼 뒤 이번 것을 허용한다', async () => {
  const sent: string[] = []
  reply('/api/conversations/spring/mode', (o: RequestInit) => {sent.push(o.method + ' ' + String(o.body)); return Response.json({ok: true})})
  reply('/api/conversations/spring/asks/photos', (o: RequestInit) => {sent.push('answer ' + String(o.body)); return Response.json({ok: true})})
  const asked = {id: 'photos', kind: 'permission' as const, tool: 'shell', action: 'shell', target: 'magick mogrify photos', name: '셸 magick mogrify photos', summary: '', rule: null, ease: true}
  const view = {status: 'asking', pending: {...asked, plain: {ask: '이 명령을 실행해도 될까요?', undo: 'all' as const, writing: true}}}
  await open(conversation(view))
  await element('.ask-card .card-words', '쉬운 말로 풀어 쓰는 중…')
  conversation({...view, pending: {...asked, plain: {ask: '사진 12장을 작게 줄여도 될까요?', does: '페이지가 빨리 열립니다.', changes: '사진 12장', undo: 'all' as const}}})
  sendEvent('sandbox', {conversation: 'spring'})
  const card = await element('.ask-card', '사진 12장을 작게 줄여도 될까요?')
  expect(card.querySelector('.card-words')?.textContent).toBe('하는 일페이지가 빨리 열립니다.바뀌는 것사진 12장되돌리기됩니다. ')
  ;(await element('.ask-card button', '파일과 명령은 이 대화에서 그만 묻기')).click()
  await vi.waitFor(() => expect(sent).toEqual(['PUT {"mode":"auto"}', 'answer {"decision":"allow_once"}']))
  // Without the words the command itself stands open, with why.
  await open(conversation({status: 'asking', pending: {...asked, plain: {ask: '이 명령을 실행해도 될까요?', undo: 'all' as const, failed: '허락 판단 모델이 비어 있음'}}}))
  const bare = await element('.ask-card', '허락 판단 모델이 비어 있음')
  expect((bare.querySelector('.card-call') as HTMLDetailsElement).open).toBe(true)
})

it('요청 카드에서 고른 파일과 기간만큼만 계속 허용한다', async () => {
  const post = vi.fn((_: RequestInit) => Response.json({ok: true}))
  reply('/api/conversations/spring/asks/server', post)
  const sent = () => JSON.parse(String(post.mock.calls.at(-1)![0].body))
  const asked = {id: 'server', kind: 'permission' as const, tool: 'edit', action: 'write', target: 'src/server.go', name: '파일 고치기', summary: '', rule: null, keep: 'conversation' as const}
  await open(conversation({project: '/orchard', status: 'asking', pending: asked}))
  ;(await element('.ask-card button', '이 파일은 그만 묻기…')).click()
  const files = await element('input[aria-label="허용할 파일"]') as HTMLInputElement
  write(files, 'src/**')
  press(files, 'Enter')
  await vi.waitFor(() => expect(post).toHaveBeenCalledOnce())
  expect(sent()).toEqual({decision: 'conversation', rule: {action: 'write', target: 'src/**', effect: 'allow', project: ''}})
  await open(conversation({project: '/orchard', status: 'asking', pending: {...asked, tool: 'search', action: 'read', target: '/seeds/', name: '파일 찾기', keep: 'always'}}))
  ;(await element('.ask-card button', '이 파일은 그만 묻기…')).click()
  const span = await element('select[aria-label="허용할 동안"]') as HTMLSelectElement
  span.value = 'project'
  span.dispatchEvent(new Event('change', {bubbles: true}))
  ;(await button('허용')).click()
  await vi.waitFor(() => expect(post).toHaveBeenCalledTimes(2))
  expect(sent()).toEqual({decision: 'rule', rule: {action: 'read', target: '/seeds/**', effect: 'allow', project: '/orchard'}})
})
