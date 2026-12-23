import { expect, it, vi } from 'vitest'
import { button, conversation, element, open, press, reply, stamp, task, visible, write } from './console_fixture'

const message = async () => await visible('textarea[aria-label="메시지"]') as HTMLTextAreaElement

it('메시지 중간에서 파일과 대화, 터미널을 참조해 보낸다', async () => {
  conversation({id:'other', title:'가을 준비'})
  conversation({id:'stored', title:'보관한 대화', archived:true})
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
  reply('/api/conversations/spring/terminals',{tabs:[{name:'셸',n:1}],background:[],run:'one'})
  await open(conversation())
  const input = await message()
  write(input,'본문 /pdf')
  expect(document.querySelector('[aria-label="스킬 및 명령"]')).toBeNull()
  write(input,'/')
  const list = await visible('[role=listbox][aria-label="스킬 및 명령"]','문서 작성')
  expect(list.textContent).toContain('터미널 보기')
  expect(list.textContent).toContain('/kit:review')
  expect(list.textContent).not.toMatch(/\/off|변경 보기|캔버스 보기|할 일 보기/)
  press(input,'Escape')
  await vi.waitFor(() => expect(list.isConnected).toBe(false))
  expect(input.value).toBe('/')
  write(input,'/pd')
  ;(await visible('[role=option]','/pdf')).click()
  await vi.waitFor(() => expect(input.value).toBe('/pdf '))
  write(input,input.value + '초안\n/터미널보')
  await visible('[role=option]','터미널 보기')
  press(input,'Enter')
  await visible('.phead','터미널')
  expect(location.pathname).toBe('/c/spring/panel/terminal')
  expect(input.value).toBe('/pdf 초안\n')
})

it('패널에서 변경 턴과 미완료 할 일, 캔버스 화면 수를 보고 한 번에 변경으로 전환한다', async () => {
  reply('/api/conversations/spring/diff?turn=all',{from:1,to:0,files:[]})
  await open(conversation({turns:[{seq:1,at:stamp},{seq:2,at:stamp}], canvas:{frames:3,rev:1},
    todos:[{body:'자료',status:'done'},{body:'작성',status:'doing'}]}))
  const quick = '[role=navigation][aria-label="패널 빠른 전환"]'
  await visible(quick + ' button[aria-current=page]','할 일1')
  await visible(quick + ' button','캔버스3')
  ;(await visible(quick + ' button','변경2')).click()
  await visible(quick + ' button[aria-current=page]','변경2')
  await visible('.phead','변경')
  expect(location.pathname).toBe('/c/spring/panel/changes')
})

it('허락을 기다리는 대화는 아무리 오래됐어도 목록 맨 위에 묻는 것과 함께 있다', async () => {
  conversation({id:'winter', title:'겨울', attention:{state:'wait',kind:'permission',ask:'a1',line:'rm -rf old',since:'2020-01-01T00:00:00Z'}})
  for (let i = 0; i < 30; i++) conversation({id:'new'+i,title:'새 기록 '+i,attention:{state:'seen',since:stamp}})
  await open('/c/new0')
  expect((await visible('.conv .srow')).textContent).toBe('겨울rm -rf old')
})

it('찾기 창에서 패널을 바꾸고 화면 모드와 설정을 연다', async () => {
  await open(conversation({todos:[{body:'기록',status:'todo'}]}))
  async function run(name:string) {
    window.dispatchEvent(new KeyboardEvent('keydown',{key:'k',code:'KeyK',ctrlKey:true}))
    write(await visible('[role=combobox][aria-label="찾기"]') as HTMLInputElement,name)
    ;(await visible('[role=option]',name)).click()
  }
  await run('할 일 보기')
  await vi.waitFor(() => expect(location.pathname).toBe('/c/spring/panel/todos'))
  await run('패널 여닫기')
  await element('aside[inert]')
  await run('옆 막대 여닫기')
  await visible('[aria-label="옆 막대 열기"]')
  await run('화면 모드: 다크')
  await element('html.dark')
  await run('설정 · 일반')
  await visible('.set-nav [aria-current]','일반')
  expect(location.pathname).toBe('/settings/general')
  expect((await button('다크')).getAttribute('aria-pressed')).toBe('true')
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
    return Response.json({input: {...input, id: 7}, stash: []})
  })
  await open('/')
  write(await message(), '감자 심기')
  ;(await element('.srow', '새 대화')).click()
  await element('.input-error', '저장하지 못했습니다')
  expect((await message()).value).toBe('감자 심기')
  refuse = false
  ;(await element('.srow', '새 대화')).click()
  await vi.waitFor(async () => expect((await message()).value).toBe(''))
  expect(saved).toEqual(['감자 심기'])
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
})

it('요청 카드는 숫자와 Enter로 답하되, 카드가 뜰 때 이미 누르던 키나 입력창에 쓰는 글은 답이 되지 않는다', async () => {
  const asked = {id: 'npmrc', kind: 'permission' as const, tool: 'read', action: 'read', target: '/home/kim/.npmrc', name: '읽기 .npmrc', summary: '', rule: null, keep: 'always' as const}
  const post = vi.fn((_: RequestInit) => Response.json({ok: true}))
  reply('/api/conversations/spring/asks/npmrc', post)
  await open(conversation({status: 'asking', items: [{id: 1, kind: 'permission', recorded_at: stamp, data: asked}], pending: asked}))
  const card = await element('.ask-card', '/home/kim/.npmrc')
  const picked = () => card.querySelector('.picked')?.textContent
  expect(picked()).toBe('1이번만 허용')
  await boxKey('Enter', {key: 'Enter'})
  await vi.waitFor(async () => {await boxKey('Digit2', {key: '2'}); expect(picked()).toBe('2계속 허용…')})
  await boxKey('Digit1', {key: '1'})
  await vi.waitFor(() => expect(picked()).toBe('1이번만 허용'))
  write(await message(), '다른 말')
  expect(await boxKey('Digit3', {key: '3'})).toBe(true)
  document.body.dispatchEvent(new KeyboardEvent('keydown', {key: 'Enter', code: 'Enter', bubbles: true, cancelable: true}))
  expect(picked()).toBe('1이번만 허용')
  write(await message(), '')
  await boxKey('Escape', {key: 'Escape'})
  const why = await element('input[aria-label="거부 이유"]') as HTMLInputElement
  expect(post).not.toHaveBeenCalled()
  write(why, '그대로 둬')
  press(why, 'Enter')
  await vi.waitFor(() => expect(post).toHaveBeenCalledOnce())
  expect(JSON.parse(String(post.mock.calls[0][0].body))).toEqual({decision: 'deny', reason: '그대로 둬'})
})

it('현황에서는 펼친 대화의 요청에만 답하고, 밑에 깔린 대화의 카드와 누르고 있던 Enter는 답이 되지 않는다', async () => {
  const asked = (id: string) => ({id, kind: 'permission' as const, tool: 'read', action: 'read', target: '/' + id, name: '읽기 ' + id, summary: '', rule: null, keep: 'always' as const})
  const posts = {spring: vi.fn((_: RequestInit) => Response.json({ok: true})), winter: vi.fn((_: RequestInit) => Response.json({ok: true}))}
  for (const [id, post] of Object.entries(posts)) reply(`/api/conversations/${id}/asks/${id}`, post)
  const wait = (id: string) => ({state: 'wait' as const, kind: 'permission' as const, ask: id, since: stamp, line: '/' + id})
  conversation({id: 'winter', title: 'Winter rest', status: 'asking', pending: asked('winter'), attention: wait('winter')})
  await open(conversation({status: 'asking', pending: asked('spring'), attention: wait('spring')}))
  await element('.ask-card', '/spring')
  ;(await element('button.srow', '현황')).click()
  const row = await element('.nr', 'Winter rest')
  const key = (target: EventTarget, repeat = false) => target.dispatchEvent(new KeyboardEvent('keydown', {key: 'Enter', code: 'Enter', repeat, bubbles: true, cancelable: true}))
  await new Promise(done => setTimeout(done, 450))
  key(document.body)
  row.click()
  await element('.overview .ask-card', '/winter')
  await new Promise(done => setTimeout(done, 450))
  key(row, true)
  expect([posts.spring.mock.calls.length, posts.winter.mock.calls.length]).toEqual([0, 0])
  key(row)
  await vi.waitFor(() => expect(posts.winter).toHaveBeenCalledOnce())
  expect(JSON.parse(String(posts.winter.mock.calls[0][0].body))).toEqual({decision: 'allow_once'})
  expect(posts.spring).not.toHaveBeenCalled()
})

it('요청 카드에서 고른 파일과 기간만큼만 계속 허용한다', async () => {
  const post = vi.fn((_: RequestInit) => Response.json({ok: true}))
  reply('/api/conversations/spring/asks/server', post)
  const sent = () => JSON.parse(String(post.mock.calls.at(-1)![0].body))
  const asked = {id: 'server', kind: 'permission' as const, tool: 'edit', action: 'write', target: 'src/server.go', name: '파일 고치기', summary: '', rule: null, keep: 'conversation' as const}
  await open(conversation({repo: '/orchard', status: 'asking', pending: asked}))
  ;(await element('.ask-card button', '이 대화 동안 허용…')).click()
  const files = await element('input[aria-label="허용할 파일"]') as HTMLInputElement
  write(files, 'src/**')
  press(files, 'Enter')
  await vi.waitFor(() => expect(post).toHaveBeenCalledOnce())
  expect(sent()).toEqual({decision: 'conversation', rule: {action: 'write', target: 'src/**', effect: 'allow', project: ''}})
  await open(conversation({repo: '/orchard', status: 'asking', pending: {...asked, tool: 'search', action: 'read', target: '/seeds/', name: '파일 찾기', keep: 'always'}}))
  ;(await element('.ask-card button', '계속 허용…')).click()
  const span = await element('select[aria-label="허용할 동안"]') as HTMLSelectElement
  span.value = 'project'
  span.dispatchEvent(new Event('change', {bubbles: true}))
  ;(await button('허용')).click()
  await vi.waitFor(() => expect(post).toHaveBeenCalledTimes(2))
  expect(sent()).toEqual({decision: 'rule', rule: {action: 'read', target: '/seeds/**', effect: 'allow', project: '/orchard'}})
})
