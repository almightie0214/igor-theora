import { expect, it, vi } from 'vitest'
import { button, choices, ConsoleSocket, conversation, element, open, press, reply, sendEvent, stamp, task, visible, write } from './console_fixture'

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

it('대화를 고정하면 스무 개 밖에서도 남고 확인할 대화와 프로젝트를 골라 볼 수 있다', async () => {
  conversation({id:'winter', title:'겨울', unread:true})
  const chat = conversation()
  await open(chat)
  ;(await visible('[aria-label="대화 거르기"] button','진행 중')).click()
  await visible('[role=status]','조건에 맞는 대화가 없습니다')
  ;(await visible('[aria-label="대화 거르기"] button','전체')).click()
  const winter = await visible('.conv .srow','겨울')
  winter.dispatchEvent(new MouseEvent('contextmenu',{bubbles:true,button:2}))
  ;(await visible('[role=menuitem]','상단 고정')).click()
  await visible('.shead','고정됨')
  expect((await visible('.conv .srow')).textContent).toContain('겨울')
  expect(location.pathname).toBe(chat)
  for (let i = 0; i < 21; i++) conversation({id:'new'+i,title:'새 기록 '+i})
  conversation({id:'house',title:'온실',repo:'/house',status:'working'})
  reply('/api/tasks',[{...task,origin_conversation:'spring',display_status:'stopped',end_reason:'error'}])
  await open('/')
  await visible('.shead','고정됨')
  expect((await visible('.conv .srow')).textContent).toContain('겨울')
  const chip = (name:string) => visible('[aria-label="대화 거르기"] button',name)
  ;(await chip('확인 필요2')).click()
  await visible('[aria-label="대화 거르기"] [aria-pressed=true]','확인 필요')
  expect([...document.querySelectorAll('.conv .t')].map(t => t.textContent)).toEqual(['겨울','Spring planting'])
  ;(await chip('진행 중')).click()
  await visible('.conv .srow','온실')
  expect(document.querySelectorAll('.conv')).toHaveLength(1)
  ;(await chip('전체')).click()
  ;(await button('프로젝트별 묶기')).click()
  ;(await visible('.project-fold','house')).click()
  await visible('.project-fold[aria-expanded=false]','house')
  expect(document.querySelector('.task-scroll')?.textContent).not.toContain('온실')
  await visible('.project-fold','Orchard')
  await open('/')
  await visible('.project-fold','house')
  ;(await button('겨울 고정 해제')).click()
  await vi.waitFor(() => expect(document.querySelector('.task-scroll')?.textContent).not.toContain('겨울'))
  await element('[role=status]','고정을 풀었습니다')
  ;(await button('실행 취소')).click()
  await visible('.conv .srow','겨울')
})

it('프로젝트 창에서 이름이나 경로로 찾아 고르고, 별표한 프로젝트는 위에 온다', async () => {
  const chat = conversation()
  const house = {id:'house',title:'온실 온도',repo:'/house',active_at:stamp,status:'idle'}
  reply('/api/projects',[{repo:task.repo,name:'Orchard'},{repo:'/house',name:'온실'}])
  reply('/api/conversations?project=%2Fhouse',[house])
  await open(chat)
  ;(await button('모든 프로젝트')).click()
  await element('dialog [role=option]','/house · main')
  const rows = () => Array.from(document.querySelectorAll('dialog [role=option]'), row => (row.querySelector('.ell') ?? row).textContent)
  expect(rows()).toEqual(['모든 프로젝트','Orchard','온실','다른 폴더 열기…'])
  ;(await button('온실 즐겨찾기')).click()
  await vi.waitFor(() => expect(rows()).toEqual(['모든 프로젝트','온실','Orchard','다른 폴더 열기…']))
  const find = await element('dialog [role=combobox]') as HTMLInputElement
  write(find,'HOUSE')
  await vi.waitFor(() => expect(rows()).toEqual(['온실','다른 폴더 열기…']))
  press(find,'Enter')
  await button('온실')
  await vi.waitFor(() => expect(document.querySelector('.task-scroll')?.textContent).toMatch(/온실 온도/))
  expect(document.querySelector('.task-scroll')?.textContent).not.toContain('Spring planting')
  // The project picked is also where a new conversation starts.
  expect(location.pathname).toBe('/')
  await element('button.ctx b','house')
})

it('처음에는 계정과 모델, 프로젝트를 갖추는 단계를 보이고, 다 갖추면 예시와 최근 것에서 시작한다', async () => {
  reply('/api/projects',[])
  await open('/')
  const steps = () => Array.from(document.querySelectorAll('.step'), step => (step.querySelector('[role=img]') ? '✓ ' : '') + step.childNodes[1].textContent)
  await vi.waitFor(() => expect(steps()).toEqual(['계정 연결','모델 켜기','프로젝트 열기']))
  ;(await element('.step','계정 연결')).click()
  await vi.waitFor(() => expect(location.pathname).toBe('/settings/accounts'))
  reply('/api/accounts',{accounts:[{id:'a',provider:'openai',name:'a',logged_in:true}],providers:[]})
  reply('/api/models/used',{models:[{provider:'openai',model:'fixture',used:true,efforts:['medium']}],problems:{}})
  await open('/')
  await vi.waitFor(() => expect(steps()).toEqual(['✓ 계정 연결','✓ 모델 켜기','프로젝트 열기']))
  ;(await element('.step','프로젝트 열기')).click()
  await element('dialog [role=option]','다른 폴더 열기…')
  reply('/api/projects',[{repo:task.repo,name:'Orchard'}])
  const chat = conversation()
  await open('/')
  const idea = '실패하는 시험을 고쳐 줘'
  ;(await button(idea)).click()
  await vi.waitFor(async () => expect((await message()).value).toBe(idea))
  expect(steps()).toEqual([])
  ;(await element('[aria-label="최근 프로젝트"] button','Orchardmain')).click()
  await element('button.ctx b','orchard')
  ;(await element('[aria-label="최근 대화"] button','Spring planting')).click()
  await vi.waitFor(() => expect(location.pathname).toBe(chat))
})

it('일반에서 소리를 켜면 대화가 확인을 기다리기 시작할 때 소리가 나고, 답이 나타나는 단위를 고른다', async () => {
  const played = vi.fn()
  vi.stubGlobal('AudioContext', class {
    currentTime = 0
    createOscillator = () => ({frequency: {}, connect: (next: unknown) => next, start: played, stop() {}})
    createGain = () => ({gain: {setValueAtTime() {}, exponentialRampToValueAtTime() {}}, connect() {}})
  })
  conversation({status:'asking'})
  await open('/settings/general')
  ;(await element('label','확인이 필요할 때 소리')).querySelector('input')!.click()
  await vi.waitFor(() => expect(played).toHaveBeenCalledTimes(1))
  ;(await button('문단')).click()
  await element('[aria-label="답이 나타나는 단위"] [aria-pressed=true]','문단')
  sendEvent('list',{})
  conversation({id:'winter',title:'겨울',status:'asking'})
  sendEvent('list',{})
  await visible('.conv .srow','겨울')
  await vi.waitFor(() => expect(played).toHaveBeenCalledTimes(2))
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

it('단축키는 한글 입력에서도 눌리고, 터미널과 떠 있는 창에는 제 키를 남기고, 떠 있는 것이 없을 때 Esc가 일을 멈춘다', async () => {
  conversation({id:'winter', title:'겨울'})
  const chat = conversation({status:'working'})
  reply('/api/projects/files', {files:[]})
  reply('/api/projects/files?repo=%2Forchard&q=main', {files:[{path:'app/main',dir:true},{path:'app/main.ts'}]})
  reply('/api/conversations/spring/file', {path:'app/main.ts', text:'let a = 1', size:9})
  reply('/api/conversations/spring/terminals', {tabs:[{name:'셸',n:1}],background:[],run:'one'})
  const stop = vi.fn(() => Response.json({ok:true}))
  reply('/api/conversations/spring/interrupt', stop)
  await open(chat)
  const input = await message()
  await vi.waitFor(() => expect(document.activeElement).toBe(input))
  // Returns whether the page took the key from the browser.
  function key(code: string, init: KeyboardEventInit = {}, at: Element = document.activeElement!) {
    return !at.dispatchEvent(new KeyboardEvent('keydown', {code, bubbles:true, cancelable:true, ...init}))
  }
  const finding = () => document.querySelector<HTMLInputElement>('[role=combobox][aria-label="찾기"]')

  key('KeyK', {key:'ㅏ', ctrlKey:true, isComposing:true})
  expect(finding()).toBeNull()
  key('KeyP', {key:'ㅔ', ctrlKey:true})
  await visible('[aria-pressed=true]', '파일')
  write(finding()!, 'main')
  const file = await visible('[role=option]', 'app/main.ts')
  expect(file.getAttribute('aria-selected')).toBe('true')
  key('Enter', {key:'Enter'}, finding()!)
  await visible('.phead', 'app/main.ts')
  expect(location.search).toContain('main.ts')

  key('KeyK', {key:'k', ctrlKey:true})
  write((await visible('[role=combobox][aria-label="찾기"]')) as HTMLInputElement, '>패널')
  await visible('[aria-pressed=true]', '동작')
  await vi.waitFor(() => expect(finding()!.value).toBe('패널'))
  expect((await visible('[role=option]', '패널 여닫기')).textContent).toContain('J')
  // Only what works over a window answers there.
  key('KeyJ', {key:'j', ctrlKey:true})
  expect(document.querySelector('aside[inert]')).toBeNull()
  key('Escape', {key:'Escape'})
  await vi.waitFor(() => expect(finding()).toBeNull())
  expect(stop).not.toHaveBeenCalled()

  key('Backquote', {key:'`', ctrlKey:true})
  const terminal = await visible('.term')
  expect(key('KeyB', {key:'b', ctrlKey:true}, terminal)).toBe(false)
  key('Escape', {key:'Escape'}, terminal)
  expect(document.querySelector('.side-hidden')).toBeNull()
  expect(stop).not.toHaveBeenCalled()
  key('Backquote', {key:'`', ctrlKey:true}, terminal)
  await element('aside[inert]')

  expect(key('Slash', {key:'?', shiftKey:true}, input)).toBe(false)
  key('Slash', {key:'/', ctrlKey:true}, input)
  const help = await visible('dialog', '옆 막대 여닫기')
  expect(help.textContent).toContain('입력창으로 가기')
  ;(await button('사용 안내')).click()
  ;(await visible('dialog button', '폰에서 쓰기')).click()
  await vi.waitFor(() => expect(document.querySelector('dialog')).toBeNull())
  expect(input.value).toContain('폰에서 쓰기')
  await element('.cbox .cchip', 'Theora 사용 안내.md')

  key('Escape', {key:'Escape'}, input)
  await vi.waitFor(() => expect(stop).toHaveBeenCalledOnce())
  key('ArrowDown', {key:'ArrowDown', altKey:true}, input)
  await element('main h1', '겨울')
  await vi.waitFor(() => expect((document.activeElement as HTMLTextAreaElement).ariaLabel ?? document.activeElement?.getAttribute('aria-label')).toBe('메시지'))
})

it('쓰던 글은 대화를 바꾸거나 다시 열어도 남고, 남은 대화는 옆 막대에 연필이 보인다', async () => {
  conversation({id:'winter', title:'겨울', draft:true})
  const chat = conversation()
  await open(chat)
  const box = () => element('textarea[aria-label="메시지"]') as Promise<HTMLTextAreaElement>
  write(await box(), '상추부터 심을까')
  const files = new DataTransfer()
  files.items.add(new File(['씨앗'],'메모.txt',{type:'text/plain'}))
  const input = await element('input[type=file]') as HTMLInputElement
  input.files = files.files
  input.dispatchEvent(new Event('change',{bubbles:true}))
  await element('.cbox .cchip','메모.txt')
  const winter = await visible('.conv .srow','겨울')
  expect(winter.querySelector('[title="보내지 않은 글이 있습니다"]')).not.toBeNull()
  winter.click()
  await vi.waitFor(async () => expect((await box()).value).toBe(''))
  ;(await visible('.conv .srow','Spring planting')).click()
  await vi.waitFor(async () => expect((await box()).value).toBe('상추부터 심을까'))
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
  expect([(await message()).value, aside()]).toEqual(['', []])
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
  // Words aside go for good only when the notice leaves without being undone.
  ;(await button('지우기')).click()
  await vi.waitFor(() => expect(aside()).toHaveLength(1))
  ;(await button('실행 취소')).click()
  await vi.waitFor(() => expect(aside()).toHaveLength(2))
  ;(await button('지우기')).click()
  await element('[role=status]', '치워 둔 글을 지웠습니다')
  window.dispatchEvent(new Event('pagehide'))
  await open(chat)
  await vi.waitFor(() => expect(aside()).toEqual(['치워 둔 글토마토']))
  // A step the server refuses leaves the words where they were.
  reply('/api/conversations/spring/drafts', () => Response.json({error: '저장하지 못했습니다'}, {status: 500}))
  await boxKey('KeyS', {ctrlKey: true})
  await element('.input-error', '저장하지 못했습니다')
  expect((await message()).value).toBe(long)
})

it('보내는 동안 다른 대화에 다녀와도 입력창은 닫혀 있고, 다른 화면이 치운 파일은 쓰던 글에서 빠졌다고 알린다', async () => {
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
  ;(await message()).focus()
  arrive(Response.json({ok: true}))
  await vi.waitFor(async () => expect([(await message()).value, (await message()).readOnly]).toEqual(['', false]))
  // The next words can be typed right away.
  expect(document.activeElement).toBe(await message())
  reply('/api/conversations/spring/drafts', (options: RequestInit) => Response.json({input: {...JSON.parse(String(options.body)).input, files: []}, stash: []}))
  const data = new DataTransfer()
  data.setData('text/plain', '상추\n'.repeat(21))
  ;(await message()).dispatchEvent(new ClipboardEvent('paste', {clipboardData: data, bubbles: true, cancelable: true}))
  await element('.cbox .cchip .go', '붙여 넣은 글 21줄')
  write(await message(), '이것도 봐 줘')
  await boxKey('KeyS', {ctrlKey: true})
  await element('[role=status]', '다른 화면에서 보냈거나 지워서 뺐습니다: 붙여 넣은 글 21줄')
})

it('빈 입력창에서 화살표로 보낸 말을 오가고, 지난 말 찾기에서 고른 말이 입력창에 들어간다', async () => {
  const said = (seq: number, text: string) => ({id: seq, kind: 'human', seq, text, recorded_at: stamp})
  const words = vi.fn((_: RequestInit, url: URL) => Response.json(url.searchParams.get('conversation') ? [] : [{conversation: 'winter', title: '겨울', text: '작년에\n심은 것'}]))
  reply('/api/words', words)
  await open(conversation({items: [said(1, '상추를 심자'), said(2, '바질도 심자')]}))
  for (const [code, value] of [['ArrowDown', ''], ['ArrowUp', '바질도 심자'], ['ArrowUp', '상추를 심자'], ['ArrowUp', '상추를 심자'], ['ArrowDown', '바질도 심자'], ['ArrowDown', '']]) {
    await boxKey(code, {key: code})
    await vi.waitFor(async () => expect((await message()).value).toBe(value))
  }
  // Words of one's own are never replaced.
  write(await message(), '물 주기')
  await boxKey('ArrowUp', {key: 'ArrowUp'})
  expect((await message()).value).toBe('물 주기')
  await boxKey('KeyR', {ctrlKey: true})
  await element('.find-win [role=status]', '찾은 것이 없습니다')
  ;(await element('.find-kinds button', '전체')).click()
  ;(await element('.find-win [role=option]', '작년에 심은 것')).click()
  await vi.waitFor(async () => expect((await message()).value).toBe('물 주기\n작년에\n심은 것'))
  expect(words.mock.calls.map(([, url]) => [url.searchParams.get('conversation'), url.searchParams.get('repo')])).toEqual([['spring', ''], ['', '']])
})

it('길게 붙여 넣은 글은 파일로 붙어 열어 보거나 글로 풀 수 있고, 서식 있는 글은 마크다운으로 들어간다', async () => {
  await open(conversation())
  const paste = async (text: string, html = '') => {
    const data = new DataTransfer()
    data.setData('text/plain', text)
    data.setData('text/html', html)
    return (await message()).dispatchEvent(new ClipboardEvent('paste', {clipboardData: data, bubbles: true, cancelable: true}))
  }
  // The browser puts short words in by itself.
  expect(await paste('짧은 글')).toBe(true)
  document.execCommand = vi.fn(() => true)
  expect(await paste('심을 것', '<h2>심을 것</h2><ul><li><b>상추</b></li><li><a href="https://farm.example/basil">바질</a></li></ul>')).toBe(false)
  expect(document.execCommand).toHaveBeenCalledWith('insertText', false, '## 심을 것\n\n- **상추**\n- [바질](https://farm.example/basil)')
  const log = Array.from({length: 21}, (_, i) => i + '째 줄').join('\n')
  reply('/api/conversations/spring/drafts/files/' + encodeURIComponent('stored-붙여 넣은 글 21줄'), () => new Response(log))
  expect(await paste(log)).toBe(false)
  ;(await element('.cbox .cchip .go', '붙여 넣은 글 21줄')).click()
  await element('dialog pre', '20째 줄')
  ;(await button('글로 풀기')).click()
  await vi.waitFor(async () => expect((await message()).value).toBe(log))
  expect(document.querySelector('.cbox .cchip')).toBeNull()
})

it('Ctrl+Enter로 보내기를 고르면 Enter는 줄바꿈이고, 일하는 중에는 Shift를 더해 끝나면 전달한다', async () => {
  const settings = {theme: 'system', send: 'ctrl-enter', reveal: 'word', smooth: true, favorites: [], language: 'ko', languages: []}
  reply('/api/settings/console', settings)
  const post = vi.fn((_: RequestInit) => Response.json({ok: true}))
  reply('/api/conversations/spring/messages', post)
  await open(conversation({status: 'working'}))
  await vi.waitFor(async () => expect((await message()).placeholder).toBe('Ctrl+Enter 바로 전달 · Ctrl+Shift+Enter 끝나면 전달 · Esc 멈춤'))
  for (const [init, later] of [[{ctrlKey: true}, false], [{ctrlKey: true, shiftKey: true}, true]] as const) {
    write(await message(), '물 주기')
    expect(await boxKey('Enter', {key: 'Enter'})).toBe(true)
    await boxKey('Enter', {key: 'Enter', ...init})
    await vi.waitFor(async () => expect((await message()).value).toBe(''))
    expect(JSON.parse(String(post.mock.lastCall![0].body))).toMatchObject({text: '물 주기', later})
  }
  expect(post).toHaveBeenCalledTimes(2)
})

it('요청 카드는 입력창 위에 떠서 숫자로 고르고 Enter로 보내며, Esc는 거부 이유를 먼저 묻는다', async () => {
  const command = 'npm config set registry https://npm.example.test/'
  const asked = {id: 'npmrc', kind: 'permission' as const, tool: 'read', action: 'read', target: '/home/kim/.npmrc', name: '읽기 .npmrc', summary: '', rule: null, keep: 'always' as const}
  const post = vi.fn((_: RequestInit) => Response.json({ok: true}))
  const stop = vi.fn(() => Response.json({ok: true}))
  reply('/api/conversations/spring/asks/npmrc', post)
  reply('/api/conversations/spring/interrupt', stop)
  await open(conversation({status: 'asking', items: [{id: 1, kind: 'permission', recorded_at: stamp, data: asked}], pending: asked}))
  const card = await element('.ask-card', '허락 기다림 · 읽기')
  expect(card.querySelector('pre')?.textContent).toBe('/home/kim/.npmrc')
  expect(document.querySelector('.chat')!.textContent).not.toContain('.npmrc')
  const picked = () => card.querySelector('.picked')?.textContent
  expect(picked()).toBe('1이번만 허용')
  expect((await message()).placeholder).toBe('숫자로 고르기 · Enter 보내기 · Esc 거부 이유 적기')
  // A key already on its way as the card came is not an answer to it.
  await boxKey('Enter', {key: 'Enter'})
  await vi.waitFor(async () => {await boxKey('Digit2', {key: '2'}); expect(picked()).toBe('2계속 허용…')})
  expect(post).not.toHaveBeenCalled()
  await boxKey('Enter', {key: 'Enter'})
  const target = await element('input[aria-label="허용할 파일"]') as HTMLInputElement
  expect(target.value).toBe('/home/kim/.npmrc')
  target.dispatchEvent(new KeyboardEvent('keydown', {key: 'Escape', bubbles: true, cancelable: true}))
  await vi.waitFor(() => expect(picked()).toBe('1이번만 허용'))
  // With words in the box the keys are the person's own again, and Escape stops the work.
  write(await message(), '다른 말')
  expect(await boxKey('Digit3', {key: '3'})).toBe(true)
  // Also while the focus is somewhere else.
  document.body.dispatchEvent(new KeyboardEvent('keydown', {key: 'Enter', code: 'Enter', bubbles: true, cancelable: true}))
  expect(picked()).toBe('1이번만 허용')
  expect(post).not.toHaveBeenCalled()
  await boxKey('Escape', {key: 'Escape'})
  await vi.waitFor(() => expect(stop).toHaveBeenCalledOnce())
  write(await message(), '')
  // Folded, it is one line and leaves the keys alone.
  ;(await button('접기')).click()
  expect((await element('.ask-card.folded .go')).textContent).toContain('/home/kim/.npmrc')
  await vi.waitFor(async () => expect((await message()).placeholder).not.toContain('거부 이유'))
  expect(await boxKey('Digit3', {key: '3'})).toBe(true)
  ;(await button('펴기')).click()
  await boxKey('Escape', {key: 'Escape'})
  const why = await element('input[aria-label="거부 이유"]') as HTMLInputElement
  expect(post).not.toHaveBeenCalled()
  write(why, '레지스트리는 그대로 둬')
  why.dispatchEvent(new KeyboardEvent('keydown', {key: 'Enter', bubbles: true, cancelable: true}))
  await vi.waitFor(() => expect(post).toHaveBeenCalledOnce())
  expect(JSON.parse(String(post.mock.calls[0][0].body))).toEqual({decision: 'deny', reason: '레지스트리는 그대로 둬'})
  expect(stop).toHaveBeenCalledOnce()

  // What was allowed is in the mode list, and what still holds can be taken back.
  const rule = {action: 'web', target: 'npm.example.test', effect: 'allow', project: '/orchard'}
  const once = {id: 'once', decision: 'allow_once', action: 'shell', target: command, stdin: 'what the command reads', env: {LANG: 'ko_KR'}, dir: '/orchard/src', summary: '뒤에서 실행', scope: '함께 쓸 수 있는 곳 /elsewhere', recorded_at: stamp}
  const kept = {id: 'src', decision: 'conversation', action: 'write', target: 'src/**', recorded_at: stamp}
  const drop = vi.fn((_: RequestInit) => {reply('/api/conversations/spring/allowed', [kept, once]); return Response.json({ok: true})})
  const dropKept = vi.fn((_: RequestInit) => {reply('/api/conversations/spring/allowed', [once]); return Response.json({ok: true})})
  reply('/api/conversations/spring/allowed', [{id: 'npm', decision: 'rule', action: 'web', target: 'npm.example.test', recorded_at: stamp, rule, n: 7}, kept, once])
  reply('/api/permissions/7', drop)
  reply('/api/conversations/spring/allowed/src', dropKept)
  await open(conversation({allowed: 3}))
  ;(await choices('권한 모드')).at(-1)!.click()
  const list = await element('dialog[aria-label="이 대화에서 허용한 것"]', command)
  const takeBack = async (target: string, left: number) => {
    const row = await element('.allowed tr', target)
    row.querySelector('button')!.click()
    ;(await button('정말 거두기')).click()
    await vi.waitFor(() => expect(list.querySelectorAll('tr')).toHaveLength(left))
  }
  ;(await element('.allowed tr', 'npm.example.test')).querySelector('button')!.click()
  await button('정말 거두기')
  expect(drop).not.toHaveBeenCalled()
  ;(await button('정말 거두기')).click()
  await vi.waitFor(() => expect(list.querySelectorAll('tr')).toHaveLength(2))
  expect([drop.mock.calls[0][0].method, JSON.parse(String(drop.mock.calls[0][0].body))]).toEqual(['DELETE', rule])
  await takeBack('src/**', 1)
  expect(dropKept.mock.calls[0][0].method).toBe('DELETE')
  expect(list.textContent).toContain(command + 'what the command readsLANG=ko_KR뒤에서 실행/orchard/src함께 쓸 수 있는 곳 /elsewhere')
})

it('편집 카드는 바뀔 줄을 보여 주고, 파일과 기간을 정해 계속 허용할 수 있다', async () => {
  const post = vi.fn((_: RequestInit) => Response.json({ok: true}))
  reply('/api/conversations/spring/asks/server', post)
  const asked = {id: 'server', kind: 'permission' as const, tool: 'edit', action: 'write', target: 'src/server.go', name: '파일 고치기', summary: '+guard', rule: null, keep: 'conversation' as const,
    change: {added: 14, deleted: 3, patch: '@@ -1,1 +1,1 @@\n-open()\n+guard()'}}
  await open(conversation({repo: '/orchard', status: 'asking', pending: asked}))
  const card = await element('.ask-card', '허락 기다림 · 편집')
  expect(card.querySelector('.diffhead')?.textContent?.replace(/\s/g, '')).toBe('src/server.go+14−3')
  await element('.ask-card .code', 'guard()')
  const sent = () => JSON.parse(String(post.mock.calls.at(-1)![0].body))
  ;(await element('.ask-card button', '이 대화 동안 허용…')).click()
  const files = await element('input[aria-label="허용할 파일"]') as HTMLInputElement
  expect(card.querySelector('select')).toBeNull()
  write(files, 'src/**')
  press(files, 'Enter')
  await vi.waitFor(() => expect(post).toHaveBeenCalledOnce())
  expect(sent()).toEqual({decision: 'conversation', rule: {action: 'write', target: 'src/**', effect: 'allow', project: ''}})

  // A read or a site can also be allowed for good, here or everywhere.
  reply('/api/conversations/spring/asks/list', post)
  await open(conversation({repo: '/orchard', status: 'asking', pending: {id: 'list', kind: 'permission', tool: 'search', action: 'read', target: '/seeds/', name: '파일 찾기', summary: '', rule: null, keep: 'always'}}))
  ;(await element('.ask-card button', '계속 허용…')).click()
  expect((await element('input[aria-label="허용할 파일"]') as HTMLInputElement).value).toBe('/seeds/**')
  const span = await element('select[aria-label="허용할 동안"]') as HTMLSelectElement
  span.value = 'project'
  span.dispatchEvent(new Event('change', {bubbles: true}))
  ;(await button('허용')).click()
  await vi.waitFor(() => expect(post).toHaveBeenCalledTimes(2))
  expect(sent()).toEqual({decision: 'rule', rule: {action: 'read', target: '/seeds/**', effect: 'allow', project: '/orchard'}})
})

it('질문 카드는 숫자로 고르고 Enter와 Tab으로 다음 질문에 가며, 마지막 답에서 보낸다', async () => {
  const option = (label: string) => ({label, description: label + ' 설명'})
  const questions = [
    {header: '표지', question: '어떤 표지?', options: [option('파랑'), option('초록')]},
    {header: '인쇄', question: '무엇을 인쇄?', multiSelect: true, options: [option('지도'), option('목차')]},
  ]
  const pending = {id: 'print', kind: 'question' as const, tool: 'ask_human', summary: '표지 · 인쇄', questions, rule: null, action: '', target: ''}
  const post = vi.fn((_: RequestInit) => Response.json({ok: true}))
  reply('/api/conversations/spring/asks/print', post)
  await open(conversation({status: 'asking', ask_kind: 'question', pending}))
  const on = () => Array.from(document.querySelectorAll('.question-row.selected b'), b => b.textContent)
  await vi.waitFor(async () => {await boxKey('Digit2', {key: '2'}); expect(on()).toEqual(['초록'])})
  await element('.ask-card h3', '1/2')
  await boxKey('Tab', {key: 'Tab'})
  await element('.ask-card h3', '2/2')
  await boxKey('Tab', {key: 'Tab'})
  await element('.ask-card h3', '1/2')
  expect(on()).toEqual(['초록'])
  await boxKey('Enter', {key: 'Enter'})
  await element('.ask-card h3', '2/2')
  await boxKey('Digit1', {key: '1'})
  await vi.waitFor(() => expect(on()).toEqual(['지도']))
  await boxKey('Digit2', {key: '2'})
  await vi.waitFor(() => expect(on()).toEqual(['지도', '목차']))
  await boxKey('Digit3', {key: '3'})
  const own = document.activeElement as HTMLTextAreaElement
  expect(own.getAttribute('aria-label')).toBe('직접 쓰기')
  write(own, '색인')
  expect(post).not.toHaveBeenCalled()
  press(own, 'Enter')
  await vi.waitFor(() => expect(post).toHaveBeenCalledOnce())
  expect(JSON.parse(String(post.mock.calls[0][0].body))).toEqual({decision: 'answer', answers: {'어떤 표지?': ['초록'], '무엇을 인쇄?': ['지도', '목차', '색인']}})
})

it('터미널 출력에서 찾고, 도는 탭은 두 번 눌러 닫고, 끝난 셸을 다시 시작한다', async () => {
  let tabs: object[] = [{n:1,name:'셸'},{n:2,name:'셸 2',busy:true}]
  const list = vi.fn((options?: RequestInit) => {
    if (options?.method === 'POST') { tabs = [...tabs,{n:3,name:'셸 3'}]; return Response.json({n:3,name:'셸 3'}) }
    return Response.json({tabs,background:[],run:'one'})
  })
  const closed = vi.fn()
  reply('/api/conversations/spring/terminals', list)
  for (const n of [1,2]) reply('/api/conversations/spring/terminals/' + n, () => { closed(n); tabs = tabs.filter(t => (t as {n:number}).n !== n); return Response.json({ok:true}) })
  await open(conversation() + '/panel/terminal?shell=1')
  await vi.waitFor(() => expect(ConsoleSocket.opened).toHaveLength(1))
  const print = (text: string) => ConsoleSocket.opened[0].receive(new TextEncoder().encode(text))
  print('시험 실패 web/Panel.tsx:12\r\n다시 실패\r\nhttps://example.test/a 끝\r\n')
  await element('.term .xterm-rows', '다시 실패')
  // The address and the path are marked as something to press.
  await vi.waitFor(() => expect(document.querySelectorAll('.term-marks .link')).toHaveLength(2))

  const terminal = await visible('.term')
  terminal.dispatchEvent(new KeyboardEvent('keydown', {code:'KeyF', key:'f', ctrlKey:true, bubbles:true, cancelable:true}))
  const words = await visible('input[aria-label="터미널에서 찾기"]') as HTMLInputElement
  const count = () => document.querySelector('.terminal-view [role=search] [role=status]')?.textContent
  write(words, '실패')
  await vi.waitFor(() => expect(count()).toBe('2/2'))
  press(words, 'Enter')
  await vi.waitFor(() => expect(count()).toBe('1/2'))
  print('또 실패\r\n')
  await vi.waitFor(() => expect(count()).toBe('1/3'))
  press(words, 'Escape')
  await vi.waitFor(() => expect(words.isConnected).toBe(false))

  ;(await button('셸 2 탭 닫기')).click()
  const sure = await visible('.terminal-view button', '도는 중 · 닫기')
  expect(closed).not.toHaveBeenCalled()
  sure.click()
  await vi.waitFor(() => expect(closed).toHaveBeenCalledWith(2))

  tabs = [{n:1,name:'셸',end:'셸이 끝남 · 종료 코드 3',exit:3}]
  sendEvent('terminal', {conversation:'spring'})
  await element('.terminal-view', '셸이 끝남 · 종료 코드 3')
  ;(await visible('.terminal-view button', '다시 시작')).click()
  await vi.waitFor(() => expect(closed).toHaveBeenLastCalledWith(1))
  await visible('[role=tab][aria-selected=true]', '셸 3')
  expect(document.querySelector('.terminal-view')?.textContent).not.toContain('종료 코드')
})

it('압축한 자리와 바뀐 계정은 답만 볼 때도 보이고, 오류 띠에서 다시 로그인한 뒤 다시 시도한다', async () => {
  const provider = {id:'openai', name:'OpenAI', group:'openai', group_name:'OpenAI', key:true, service_account:false, judge_only:false}
  const account = (id: string, name: string, more = {}) => ({provider:'openai', account:id, name, kind:'key', logged_in:true, ...more})
  const expired = {rejection:{reason:'expired', status:401}}
  reply('/api/accounts', {accounts:[account('one','개인',expired),account('two','회사',expired)], providers:[provider]})
  reply('/api/settings/console', {theme:'system', grouped:false, send:'enter', reveal:'word', smooth:true, wrap:false, sound:false, work:'answer', favorites:[], language:'ko', languages:[{id:'ko',name:'한국어'}]})
  reply('/api/conversations/spring/compactions/2', {remaining:['다시 재기'], findings:null, blockers:[], decisions:['열 번 재고 가운데 값을 쓴다'], discarded:null})
  const at = (account: string) => ({provider:'openai', model:'fixture', account})
  const stopped = {status:'error', error:'all provider accounts blocked: HTTP 401', failure:{kind:'auth', accounts:[{...at('one'),kind:'auth'},{...at('two'),kind:'auth'}]}}
  const items = [{id:1, kind:'human', seq:1, text:'속도를 재 줘', recorded_at:stamp}, {id:2, kind:'compact', compacted:{from:803000,to:14200}, recorded_at:stamp},
    {id:3, kind:'switch', switched:{from:at('one'),to:at('two'),kind:'quota',window:'5시간'}, recorded_at:stamp}, {id:4, kind:'assistant', text:'1.02초', recorded_at:stamp}]
  await open(conversation({items,...stopped}))
  await visible('.flow', 'OpenAI 개인 → OpenAI 회사5시간 한도')
  const packed = await visible('.packed', '컨텍스트 압축 · 803k → 14.2k')
  packed.click()
  const kept = await visible('.kept', '다시 재기')
  expect([...kept.querySelectorAll('h4')].map(h => h.textContent)).toEqual(['남은 일','정한 것'])
  packed.click()
  await vi.waitFor(() => expect(document.querySelector('.kept')).toBeNull())

  expect((await visible('.err-col [role=alert]')).textContent).toContain('OpenAI 개인 계정의 인증이 거부되었습니다. OpenAI 회사 계정의 인증이 거부되었습니다.')
  const added = vi.fn((_req: RequestInit) => {
    reply('/api/accounts', {accounts:[account('one','개인'),account('two','회사',expired)], providers:[provider]})
    return Response.json({ok:true})
  })
  ;(await visible('.err-col button', '다시 로그인')).click()
  const key = await visible('[role=dialog] input[type=password], dialog input[type=password]') as HTMLInputElement
  reply('/api/accounts', added)
  write(key, 'new-key')
  ;(await visible('dialog button, [role=dialog] button', '저장')).click()
  const again = await visible('.err-col button', '다시 시도')
  expect(added).toHaveBeenCalledOnce()
  const retry = vi.fn(() => { conversation({items,status:'working'}); return Response.json({ok:true}) })
  reply('/api/conversations/spring/retry', retry)
  again.click()
  await vi.waitFor(() => expect(document.querySelector('.err-col')).toBeNull())
  expect(retry).toHaveBeenCalledOnce()
})

it('모든 계정의 한도가 차면 가장 먼저 풀리는 계정과 시각을 알린다', async () => {
  const provider = {id:'claude', name:'Claude', group:'anthropic', group_name:'Claude', key:false, service_account:false, judge_only:false}
  const blocked = [2,1].map(hours => ({provider:'claude', account:'claude-'+hours, kind:'quota', opens_at:new Date(Date.now() + hours*36e5).toISOString()}))
  reply('/api/accounts', {accounts:blocked.map(b => ({...b, kind:'subscription', name:b.account === 'claude-1' ? '회사' : '개인', logged_in:true})), providers:[provider]})
  await open(conversation({status:'error', error:'all provider accounts blocked', model:{provider:'claude',model:'fixture',effort:'medium'}, failure:{kind:'quota',accounts:blocked}}))
  const band = await visible('.err-col [role=alert]', '모든 계정의 한도가 찼습니다.')
  expect(band.textContent).toMatch(/\d\d:\d\d에 Claude 회사 계정이 가장 먼저 풀립니다/)
  expect(band.textContent).toContain('다시 시도')
})

it('고리는 컨텍스트가 얼마나 찼는지 보이고, 누르면 채운 것과 지금 압축이 나오며, 가지 이름은 턴이 끝날 때 다시 읽는다', async () => {
  const branches = vi.fn(() => Response.json({branch: branches.mock.calls.length > 1 ? 'fix/session' : 'main'}))
  reply('/api/projects/branch', branches)
  const head = {contract_bytes:1000, tool_bytes:2000, input_bytes:0}
  reply('/api/conversations/spring/context', {head, memo_bytes:0, tail_bytes:7000, context_tokens:70000, context_window:100000, compact_limit:80000, commands:[]})
  const pack = vi.fn(() => Response.json({later:true}))
  reply('/api/conversations/spring/compact', pack)
  const context = {tokens:70000, window:100000, limit:80000}
  await open(conversation({status:'working', context}))
  await visible('.branch-now', 'main')
  const ring = await visible('.ctxring.full')
  expect(ring.getAttribute('aria-label')).toBe('컨텍스트 70k · 80k에서 압축')
  ring.click()
  const parts = await visible('.ctxpop', '대화 원문')
  expect([...parts.querySelectorAll('li')].map(li => li.textContent)).toEqual(['계약약 7k','도구 정의약 14k','대화 원문약 49k'])
  ;[...parts.querySelectorAll('button')].find(b => b.textContent === '지금 압축')!.click()
  await visible('[role=status]', '다음 요청 전에 압축합니다')
  expect(pack).toHaveBeenCalledOnce()
  expect(branches).toHaveBeenCalledOnce()

  // A compaction leaves the size unknown until the next answer, and the ring goes.
  conversation({items:[{id:9, kind:'done', spent:{ms:1000,new_input:0,cached_input:0,output:0}, recorded_at:stamp}]})
  sendEvent('turn', {conversation:'spring'})
  await vi.waitFor(() => expect(document.querySelector('.ctxring')).toBeNull())
  await visible('.branch-now', 'fix/session')
})

it('직접 쓰는 답에 파일을 붙이면 그 질문의 답으로 보내고, 선택지를 고르면 보내지 않는다', async () => {
  const option = (label: string) => ({label, description: label + ' 설명'})
  const questions = [
    {header: '표지', question: '어떤 표지?', options: [option('파랑'), option('초록')]},
    {header: '인쇄', question: '무엇을 인쇄?', options: [option('지도'), option('목차')]},
  ]
  const pending = {id: 'print', kind: 'question' as const, tool: 'ask_human', summary: '표지 · 인쇄', questions, rule: null, action: '', target: ''}
  const post = vi.fn((_: RequestInit) => Response.json({ok: true}))
  reply('/api/conversations/spring/asks/print', post)
  reply('/api/conversations/spring/asks/print/files?name=cover.png', () => Response.json({name: 'cover.png', stored: 'A.png'}))
  reply('/api/conversations/spring/asks/print/files?name=list.txt', () => Response.json({name: 'list.txt', stored: 'B.txt'}))
  reply('/api/conversations/spring/asks/print/files?name=bad.bin', () => new Response('bad.bin: 붙일 수 없음', {status: 400}))
  await open(conversation({status: 'asking', ask_kind: 'question', pending}))
  const card = await element('.question-card')
  const give = (...files: File[]) => {
    const taken = new DataTransfer()
    for (const f of files) taken.items.add(f)
    const input = card.querySelector<HTMLInputElement>('input[type=file]')!
    input.files = taken.files
    input.dispatchEvent(new Event('change', {bubbles: true}))
  }
  const chosen = () => card.querySelector('.question-row.selected')
  give(new File(['png'], 'cover.png'), new File(['?'], 'bad.bin'))
  const picture = await element('.question-card .thumbs img') as HTMLImageElement
  expect(picture.getAttribute('src')).toBe('/api/conversations/spring/drafts/files/A.png')
  await element('.question-card [role=alert]', 'bad.bin: 붙일 수 없음')
  expect(chosen()?.querySelector('textarea')).toBeTruthy()
  // Files alone are an answer; an option picked instead sets them aside, and they come back with the words.
  ;(await button('다음')).click()
  await element('.question-card h3', '2/2')
  give(new File(['words'], 'list.txt'))
  await element('.question-card .files', 'list.txt')
  ;(await element('.question-choice', '지도')).click()
  await vi.waitFor(() => expect(chosen()?.textContent).toContain('지도'))
  ;(await button('보내기')).click()
  await vi.waitFor(() => expect(post).toHaveBeenCalledOnce())
  expect(JSON.parse(String(post.mock.calls[0][0].body))).toEqual({decision: 'answer', answers: {'어떤 표지?': [], '무엇을 인쇄?': ['지도']}, files: {'어떤 표지?': [{name: 'cover.png', stored: 'A.png'}]}})
})

it('패널과 옆 막대 단추는 열려 있으면 그쪽 칸이 채워진 그림이다', async () => {
  await open(conversation())
  const filled = async (name: string) => !!(await button(name)).querySelector('path[fill=currentColor]')
  expect(await filled('옆 막대 접기')).toBe(true)
  expect(await filled('패널 열기')).toBe(false)
  ;(await button('패널 열기')).click()
  await visible('header button[aria-label="패널 닫기"] path[fill=currentColor]')
  ;(await button('옆 막대 접기')).click()
  expect(await filled('옆 막대 열기')).toBe(false)
})
