import { readFileSync } from 'node:fs'
import { expect, it, onTestFinished, vi } from 'vitest'
import type { Item, Pending, Todo, ToolCall } from './conversation'
import { archivedConversation, button, choices, ConsoleSocket, conversation, element, endEvents, moveDownAndBack, open, openRole, reply, select, sendEvent, setWidth, stamp, task, taskDetails, usage, visible, write } from './console_fixture'

async function openSection(name: string) {
  ;(await element('nav button.quota')).click()
  ;(await element('[role="menu"] [role="menuitem"]', name)).click()
  const current = await element('.set-dlg [aria-current="page"]', name)
  // The section opened is where the keyboard starts.
  await vi.waitFor(() => expect(document.activeElement).toBe(current))
}

it('역할에는 사용 모델만 골라 넣고 같은 모델을 쓰는 모든 역할의 컨텍스트를 지정한다', async () => {
  const base = {provider:'openai', model:'orchard', effort:'low'}
  const target = {provider:'openai', model:'spring', effort:'high'}
  const reviewers = [base,{...base,model:'apple'},{...base,model:'pear'}]
  let roles = {orchestrator:[base], implementer:[base], reviewer:reviewers, reader:[], judge:[]}
  const writes: typeof roles[] = []
  let readerProblem = ''
  reply('/api/settings/roles', (req: RequestInit) => {
    if (req.method === 'PUT') {
      roles = {...roles,...JSON.parse(String(req.body)).roles}
      writes.push(roles)
    }
    return Response.json({roles, target_problems:{reader:{'coral/open':readerProblem}}})
  })
  reply('/api/accounts', {providers:[{id:'openai',name:'OpenAI',group:'openai',group_name:'OpenAI'},{id:'custom:local',name:'custom:local',group:'custom:local',group_name:'custom:local',optional_key:true},
    {id:'coral',name:'Coral',group:'coral',group_name:'Coral'},{id:'typesafe',name:'TypeSafe (Jev)',group:'typesafe',group_name:'TypeSafe (Jev)',judge_only:true}],
    accounts:[{provider:'openai',logged_in:true,account:'openai'},{provider:'custom:local',logged_in:true,account:'custom:local'},{provider:'typesafe',logged_in:true,account:'typesafe'},{provider:'coral',logged_in:true,account:'coral'}]})
  const models = ['spring','orchard'].map(model => ({provider:'openai',model,context_window:100000,provider_context_window:100000,efforts:['low','high'],service_tiers:model === 'spring' ? ['priority'] : []}))
  reply('/api/models', [...models,{provider:'coral',model:'manual',configured:true,manual_only:true,context_window:4000,efforts:null},
    {provider:'coral',model:'open',configured:false,efforts:null,service_tiers:null},
    {provider:'custom:local',model:'quiet',configured:false,context_window:100000,efforts:null,service_tiers:[]}])
  const openai = {group:'openai',group_name:'OpenAI'}
  reply('/api/models/used', {problems:{}, effort_candidates:['low','medium','high','xhigh','max'], models:[
    {provider:'openai',model:'orchard',used:true,context_window:100000,efforts:['low','high'],roles:['implementer','reviewer','orchestrator'],...openai},
    {provider:'openai',model:'spring',used:true,context_window:100000,efforts:['low','high'],...openai},
    {provider:'custom:local',model:'quiet',used:true,context_window:100000,efforts:null,group:'custom:local',group_name:'custom:local'},
    {provider:'openai',model:'winter',used:false,context_window:100000,efforts:['low'],...openai},
    {provider:'coral',model:'open',used:true,efforts:null,group:'coral',group_name:'Coral'},
    // The Codex CLI lists spring too; the role list shows it once under OpenAI, connecting both ways.
    {provider:'codex-cli',model:'spring',used:true,transport:'cli',subscription:true,efforts:['low','high'],...openai},
    {provider:'codex-cli',model:'terminal',used:true,transport:'cli',efforts:['low'],...openai},
    ...['jev-latest','jev-preview'].map(model => ({provider:'typesafe',model,used:model === 'jev-latest',judge_only:true,efforts:null,group:'typesafe',group_name:'TypeSafe (Jev)'})),
  ]})
  const rows = () => [...document.querySelectorAll<HTMLElement>('.pick-pop [role="option"]')]
  const names = () => rows().map(row => row.querySelector('.ell')!.textContent)
  const pick = async (name: string) => (await element('.pick-pop [role="option"]',name)).click()
  await open('/settings/models')
  await openRole('작업 모델')
  expect(document.querySelector('.set-dlg form, .set-dlg datalist, button[aria-label="대화 모델 추가"]')).toBeNull()
  expect(document.querySelector('[aria-label="작업 모델 1번째 우선 처리"]')).toBeNull()
  ;(await button('작업 모델 추가')).click()
  const spring = await element('.pick-pop [role="option"]','spring')
  expect(Array.from(document.querySelectorAll('.pick-pop .pick-group'),h => h.textContent)).toEqual(['OpenAI','custom:local','Coral'])
  expect(names()).toEqual(['orchard','spring','terminal','quiet','open'])
  expect(spring.textContent).toContain('구독 · 공식 프로그램, API · 직접 연결')
  expect(rows()[0].getAttribute('aria-disabled')).toBe('true')
  spring.click()
  await vi.waitFor(() => expect(writes[0]?.implementer).toEqual([base,target]))
  await vi.waitFor(() => expect(rows()).toEqual([]))
  const fast = await button('작업 모델 2번째 우선 처리')
  expect(fast.getAttribute('aria-pressed')).toBe('false')
  fast.click()
  await vi.waitFor(() => expect(writes[1]?.implementer).toEqual([base,{...target,service_tier:'priority'}]))
  await openRole('웹 읽기 모델')
  ;(await button('웹 읽기 모델 추가')).click()
  await pick('open')
  await vi.waitFor(() => expect(writes[2]?.reader).toEqual([{provider:'coral',model:'open',effort:'high'}]))
  const effort = await element('input[aria-label="웹 읽기 모델 1번째 effort"]') as HTMLInputElement
  Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(effort,'max')
  effort.dispatchEvent(new Event('input',{bubbles:true}))
  effort.dispatchEvent(new FocusEvent('focusout',{bubbles:true}))
  await vi.waitFor(() => expect(writes[3]?.reader).toEqual([{provider:'coral',model:'open',effort:'max'}]))
  ;(await element('.model-group .model-pick','open')).click()
  // Refresh the same row while its menu is open. Wait for the new settings to render.
  await element('.pick-pop [role="option"]','quiet')
  readerProblem = '이 모델은 max를 지원하지 않음'
  sendEvent('settings',{})
  await element('.model-group .model-error',readerProblem)
  await pick('quiet')
  await vi.waitFor(() => expect(writes[4]?.reader).toEqual([{provider:'custom:local',model:'quiet',effort:''}]))
  await element('.model-group .model-pick','quiet')
  ;(await button('웹 읽기 모델 1번째 지우기')).click()
  await vi.waitFor(() => expect(writes[5]?.reader).toEqual([]))
  writes.splice(0)
  const priority = {...target,service_tier:'priority'}
  roles = {...roles,implementer:[base,priority],reader:[]}
  const before = roles
  sendEvent('settings',{})
  await openRole('작업 모델')
  await element('.model-group .model-pick','spring')
  ;(await button('orchard 컨텍스트 크기 지정')).click()
  const size = await element('dialog input[inputmode="numeric"]') as HTMLInputElement
  expect(size.closest('dialog')?.textContent).toContain('100,000')
  Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(size,'904,0_0 0')
  size.dispatchEvent(new Event('input',{bubbles:true}))
  ;(await button('저장')).click()
  const assigned = {...base,context_window:904000}
  await vi.waitFor(() => expect(writes[0]).toEqual({
    orchestrator:[assigned], implementer:[assigned,priority], reviewer:[assigned,...reviewers.slice(1)], reader:[], judge:[],
  }))
  await element('.set-dlg [title*="904,000"]','904k')
  ;(await button('orchard 컨텍스트 크기 지정')).click()
  ;(await button('provider 값으로')).click()
  await vi.waitFor(() => expect(writes[1]).toEqual(before))
  await openRole('검토 모델')
  moveDownAndBack(await button('검토 모델 1번째 순서 변경'), row => row.querySelector('.model-pick b')!.textContent!)
  await vi.waitFor(() => expect(writes.slice(2).map(v => v.reviewer.findIndex(t => t.model === 'orchard'))).toEqual([1,2,1,0]))
  roles = {...roles,orchestrator:[]}
  sendEvent('settings',{})
  await openRole('총괄 모델')
  await element('.s-inner .s-head','없으면 Task를 돌리지 못하고, 막힌 대화를 이어받지 않습니다')
  expect(document.body.textContent).not.toContain('새 대화의 기본값')
  await openRole('허락 판단 모델')
  ;(await button('허락 판단 모델 추가')).click()
  // A model shows without its hyphens; the full id stays in the title.
  expect((await element('.pick-pop [role="option"]','jev latest')).title).toBe('jev-latest')
  // The judge picks from the used models as well: those an API answers, and those that only judge.
  expect(names()).toEqual(['orchard','spring','quiet','open','jev latest'])
  await pick('jev latest')
  const jev = {provider:'typesafe',model:'jev-latest',effort:''}
  await vi.waitFor(() => expect(writes.at(-1)?.judge).toEqual([jev]))
  await element('.model-group p[role=status]','글을 쓸 수 있는 모델을 더하세요')
  ;(await button('허락 판단 모델 추가')).click()
  await pick('spring')
  await vi.waitFor(() => expect(writes.at(-1)?.judge).toEqual([jev,{...target,effort:'low'}]))
  expect(document.querySelector('.model-group p[role=status]')).toBeNull()
  reply('/api/settings/roles',(req:RequestInit) => req.method === 'PUT'
    ? Response.json({role:'reviewer',error:'검토 모델 · 중복 대상'},{status:400}) : Response.json({roles}))
  await openRole('총괄 모델')
  ;(await button('총괄 모델 추가')).click()
  await pick('spring')
  // What was pressed here says why it was not kept, and the list tells which role has to change.
  expect((await element('.model-group [role="alert"]','검토 모델 · 중복 대상')).textContent).toBe('검토 모델 · 중복 대상')
  ;(await button('뒤로')).click()
  await element('[data-setting="reviewer"] [role="alert"]','검토 모델 · 중복 대상')
  expect(document.querySelector('[data-setting="orchestrator"] [role="alert"]')).toBeNull()
})

it('좌하단 메뉴에서 남은 비율을 보고 계정 구역을 열어 순서를 바꾸고 API 키를 등록한 뒤 Esc로 닫는다', async () => {
  const providers = [{id:'claude-cli',name:'Claude Code',transport:'cli',subscription:true,multi_account:true,group:'anthropic',group_name:'Anthropic'},
    {id:'anthropic',name:'Anthropic',key:true,group:'anthropic',group_name:'Anthropic'},{id:'google',name:'Google (Gemini decision)',judge_only:true,key:true,group:'google',group_name:'Google'}]
  const rows = [{provider:'anthropic',account:'anthropic',logged_in:true,kind:'key',windows:[
    {label:'5시간',remaining_percent:29,resets_at:new Date(0).toISOString()},
    {label:'주간',remaining_percent:65,resets_at:new Date(Date.now()+48*3600000).toISOString()}]},
    {provider:'anthropic',account:'anthropic-2',logged_in:true,kind:'key',windows:[]},
    {provider:'anthropic',account:'anthropic-3',logged_in:true,kind:'key',windows:[]},
    {provider:'claude-cli',account:'claude-cli',logged_in:true,kind:'cli',windows:[]}]
  const registered = vi.fn()
  reply('/api/accounts',(req:RequestInit) => {
    if (req.method === 'POST') {registered(JSON.parse(String(req.body))); return Response.json({ok:true})}
    return Response.json({providers,accounts:rows})
  })
  const order = vi.fn((req:RequestInit) => {
    const ids = JSON.parse(String(req.body)).accounts as string[]
    rows.sort((a,b) => ids.indexOf(a.account)-ids.indexOf(b.account))
    return Response.json({ok:true})
  })
  reply('/api/accounts/order',order)
  const quotas = vi.fn((_req:RequestInit) => Response.json({errors:{}}))
  reply('/api/accounts/refresh',quotas)
  await open('/')
  const quota = await element('nav button.quota','설정')
  expect(quota.textContent).toBe('설정')
  expect(quota.querySelector('.quota-alert')).toBeNull()
  quota.click()
  await element('.quota-panel [role="img"][aria-label="5시간 29% 남음"]')
  expect(Array.from(document.querySelectorAll('.quota-panel time'),t => t.textContent)).toEqual(['지금','2일 0시간'])
  // The limits can be asked again from the menu; an account the provider refused says so under its bars.
  quotas.mockReturnValueOnce(Response.json({errors:{anthropic:'한도 조회 실패 · 401'}}))
  ;(await button('한도 다시 조회')).click()
  await element('.quota-panel .acct [role="alert"]','한도 조회 실패 · 401')
  expect(quotas.mock.calls[0][0].method).toBe('POST')
  expect(document.querySelectorAll('[role="menuitem"]')).toHaveLength(11)
  await element('[role="menuitem"]','토큰 분석')
  expect(location.pathname).toBe('/')
  ;(await element('[role="menu"] [role="menuitem"]','계정')).click()
  await element('.set-dlg [role="img"][aria-label="5시간 29% 남음"]')
  expect(Array.from(document.querySelectorAll<HTMLElement>('.s-account time'),t => [t.textContent,t.title])).toEqual([['지금','지금 초기화'],['2일 0시간 뒤','2일 0시간 뒤 초기화']])
  expect(location.pathname).toBe('/settings/accounts')
  expect(document.querySelector('[role="menu"]')).toBeNull()
  expect(document.querySelector('.set-dlg [aria-current="page"]')?.textContent).toBe('계정')
  // Claude Code and API key accounts are one company, so they show and reorder in one list.
  expect(Array.from(document.querySelectorAll('.company[aria-label="Anthropic"] .s-account .account-name'),b => b.textContent))
    .toEqual(['anthropic','anthropic-2','anthropic-3','claude-cli'])
  await element('.company[aria-label="Anthropic"] .s-account','Claude Code · 구독 · 공식 프로그램')
  moveDownAndBack(await button('anthropic 순서 변경'),row => row.querySelector('.account-name')!.textContent!)
  await vi.waitFor(() => expect(order).toHaveBeenCalledTimes(4))
  expect(order.mock.calls.map(([req]) => JSON.parse(String(req.body)).accounts.indexOf('anthropic'))).toEqual([1,2,1,0])
  expect(order.mock.calls[0][0].method).toBe('PUT')
  expect(JSON.parse(String(order.mock.calls[0][0].body))).toEqual({group:'anthropic',accounts:['anthropic-2','anthropic','anthropic-3','claude-cli']})
  ;(await button('계정 추가')).click()
  await element('dialog .provider-pick b', '허락 판단 전용')
  ;(await element('dialog .provider-pick','허락 판단 전용')).click()
  await element('dialog','명령이나 도구를 써도 되는지 판단할 때만 쓰는 모델입니다. 대화에는 쓰지 않습니다.')
  expect(Array.from(document.querySelectorAll('dialog .provider-pick'), row => row.textContent)).toEqual(['GoogleGemini decision'])
  ;(await element('dialog .provider-pick','Gemini decision')).click()
  const input = await element('.s-dialog input[type=password]') as HTMLInputElement
  input.value = 'fixture-secret'
  ;(await button('저장')).click()
  await vi.waitFor(() => expect(quotas).toHaveBeenCalledTimes(2))
  expect(registered).toHaveBeenCalledWith({provider:'google',key:'fixture-secret'})
  expect(input.value).toBe('')
  expect(document.querySelector('.s-dialog')).toBeNull()
  expect(document.body.textContent).not.toContain('fixture-secret')
  const settings = document.querySelector('.set-dlg')!
  settings.dispatchEvent(new KeyboardEvent('keydown',{key:'Escape',bubbles:true,cancelable:true}))
  await vi.waitFor(() => expect(document.querySelector('.set-dlg')).toBeNull())
  expect(location.pathname).toBe('/')
  expect(document.activeElement).toBe(quota)
})

it('계정 이름을 바로 고쳐 사용량에서 보고, 같은 이름은 그 행에서 거부하며 비우면 원래 이름으로 돌아간다',async () => {
  const account = {provider:'vertex',account:'vertex',name:'',email:'reader@team@example.org',logged_in:true,kind:'service_account',windows:[{label:'주간',remaining_percent:20,resets_at:null}]}
  reply('/api/accounts',() => Response.json({providers:[{id:'vertex',name:'Vertex AI',group:'google',group_name:'Google'}],accounts:[account,{...account,account:'vertex-2',name:'보조',email:'missing-domain',
    windows:[{label:'주간',remaining_percent:0,resets_at:new Date(Date.now()+48*3600000).toISOString()}]}]}))
  const save = vi.fn((req:RequestInit) => {
    const {name} = JSON.parse(String(req.body))
    if (name === '보조') return Response.json({error:'같은 이름입니다'},{status:400})
    account.name = name
    return Response.json({ok:true})
  })
  reply('/api/accounts/vertex/name',save)
  await open('/settings/accounts')
  await element('.s-account time[title="2일 0시간 뒤까지 건너뜀"]','2일 0시간 뒤')
  await element('.s-account','한도 다 씀')
  async function change(label:string,value:string,key:string) {
    ;(await button(label)).click()
    const input = await element('input[aria-label="계정 이름"]') as HTMLInputElement
    input.value = value
    if (key) input.dispatchEvent(new KeyboardEvent('keydown',{key,bubbles:true,cancelable:true}))
    else input.blur()
  }
  await change('vertex','취소','Escape')
  await button('vertex')
  expect(save).not.toHaveBeenCalled()
  await change('vertex','보조','Enter')
  await element('.s-account [role="alert"]','같은 이름')
  await change('vertex','작업용','')
  await button('작업용')
  ;(await button('이메일 보이기')).click()
  await element('.s-account','reader@team@example.org')
  expect(document.querySelectorAll('.s-account .account-email')[1].textContent).toBe('••••')
  ;(await button('설정 닫기')).click()
  const quota = await element('button.quota')
  quota.click()
  await element('.quota-panel .acct-name','작업용')
  // A low limit shows in the panel; the button marks only what a person must fix.
  expect(quota.title).toBe('설정')
  expect(quota.querySelector('.quota-alert')).toBeNull()
  ;(await element('[role=menuitem]','계정')).click()
  await button('작업용')
  expect(document.body.textContent).not.toContain('reader@team@example.org')
  await element('.account-email','re••••@example.org')
  await change('작업용','','Enter')
  await button('vertex')
  expect(save).toHaveBeenCalledTimes(3)
})

it('읽을 수 없는 인증 파일의 경로를 보고 해당 계정을 제거한다', async () => {
  const path = '/test/profile/.theora/secrets/openai-auth-2.json'
  const remove = vi.fn(() => Response.json({provider:'openai'}))
  reply('/api/accounts',{providers:[{id:'openai',name:'OpenAI',group:'openai',group_name:'OpenAI'}],
    accounts:[{provider:'openai',account:'openai-2',logged_in:false,auth_error:'인증 파일을 읽을 수 없습니다 ('+path+')'}]})
  reply('/api/accounts/openai-2',remove)
  await open(conversation())
  // An address of a section that does not exist is not a screen, so settings still open over the conversation.
  await open('/settings/look', true)
  await open('/settings/accounts', true)
  const row = await element('.set-dlg .s-account',path)
  expect(document.querySelector('button.quota')?.getAttribute('title')).toContain('openai-2 인증 파일 오류')
  expect(document.querySelector('button.quota .quota-alert')).toBeTruthy()
  expect(document.querySelector('main h1')?.textContent).toBe('Spring planting')
  expect(row.textContent).not.toMatch(/API 키|계정 없음/)
  ;(await button('openai-2 제거')).click()
  ;(await element('dialog footer button.danger')).click()
  await vi.waitFor(() => expect(remove).toHaveBeenCalledWith(expect.objectContaining({method:'DELETE'}), expect.any(URL)))
  ;(await button('설정 닫기')).click()
  await vi.waitFor(() => expect(document.querySelector('.set-dlg')).toBeNull())
  expect(location.pathname).toBe('/c/spring')
  ;(await element('nav button.quota')).click()
  await element('[role="menuitem"]','계정')
  expect(document.querySelector('.quota-panel')).toBeNull()
  reply('/api/accounts',{providers:[{id:'openai',name:'OpenAI',group:'openai',group_name:'OpenAI'}],accounts:[{provider:'openai',account:'',logged_in:false}]})
  sendEvent('settings',{})
  await element('button.quota[title="OpenAI 로그인 없음"] .quota-alert')
})

it('할 일 손잡이에 초점을 둔 채 같은 항목을 연달아 옮긴다', async () => {
  const todos = ['첫째','둘째','셋째'].map(body => ({body,status:'todo' as const}))
  const path = conversation({todos})
  const save = vi.fn((req:RequestInit) => {
    conversation({todos:JSON.parse(String(req.body)).items})
    return Response.json({ok:true})
  })
  reply('/api/conversations/spring/todos',save)
  await open(path)
  moveDownAndBack(await button('할 일 1 순서 변경'),row => row.querySelector('textarea')!.value)
  await vi.waitFor(() => expect(JSON.parse(String(save.mock.lastCall?.[0].body)).items).toEqual(todos))
})

it('할 일의 메뉴를 연 사이에 모델이 목록을 바꿔도, 고른 상태는 새 목록의 그 할 일에만 적힌다', async () => {
  const todos: Todo[] = [{body:'자료 모으기',status:'doing'},{body:'보고서 쓰기',status:'todo'}]
  const save = vi.fn((_:RequestInit) => Response.json({ok:true}))
  reply('/api/conversations/spring/todos',save)
  await open(conversation({todos})+'/panel/todos')
  ;(await button('할 일 2 메뉴')).click()
  const doing = await element('[role=menuitemradio]','하는 중')
  const next: Todo[] = [{body:'표지 그리기',status:'todo'},{...todos[0],status:'done'},todos[1]]
  conversation({todos:next})
  sendEvent('todo',{conversation:'spring'})
  await element('.panel input[aria-label="표지 그리기 완료"]')
  doing.click()
  await vi.waitFor(() => expect(JSON.parse(String(save.mock.lastCall?.[0].body)).items).toEqual([next[0],next[1],{...next[2],status:'doing'}]))
})

it('끝나지 않은 할 일을 골라 Task로 등록해 달라는 말을 입력창에 넣고, 고르다 Esc를 눌러도 응답은 멈추지 않는다', async () => {
  const todos: Todo[] = [{body:'자료 모으기',status:'done'},{body:'보고서 쓰기',status:'doing'},{body:'표지 그리기',status:'todo'},{body:'원고 확인',status:'todo'}]
  const stop = vi.fn(() => Response.json({ok:true}))
  reply('/api/conversations/spring/interrupt',stop)
  await open(conversation({status:'working',todos})+'/panel/todos')
  const pick = async () => {
    ;(await button('할 일 2 메뉴')).click()
    ;(await element('[role=menuitem]','Task로 돌리기…')).click()
    await element('.panel','1개 골랐습니다')
  }
  await pick()
  document.activeElement!.dispatchEvent(new KeyboardEvent('keydown',{key:'Escape',bubbles:true,cancelable:true}))
  await button('할 일 2 메뉴')
  await pick()
  for (const {body} of [todos[0],todos[3]]) (await element('.panel label',body)).click()
  ;(await button('Task로 돌리기(2개)')).click()
  const box = await element('.cbox textarea') as HTMLTextAreaElement
  await vi.waitFor(() => expect(box.value).toBe('할 일 가운데 다음을 저마다 Task로 등록해 줘:\n- 보고서 쓰기\n- 원고 확인'))
  expect(stop).not.toHaveBeenCalled()
})

it('설정에서 각 언어의 표시 이름으로 언어 선택을 찾는다', async () => {
  await open('/settings/screen')
  const search = await element('input[aria-label="설정 찾기"]') as HTMLInputElement
  for (const name of ['简体中文', '日本語', 'English', '한국어']) {
    write(search, name)
    await element('#set-hits [role="option"]', '언어')
    write(search, '')
    await vi.waitFor(() => expect(document.querySelector('#set-hits')).toBeNull())
  }
  // A line that stands on a page inside a section is found by its name as well.
  write(search, '코드 줄바꿈')
  ;(await element('#set-hits [role="option"]', '화면과 대화 › 답이 보이는 모양')).click()
  const wrap = await element('[data-setting="wrap"] input')
  await vi.waitFor(() => expect(document.activeElement).toBe(wrap))
  expect(location.pathname + location.hash).toBe('/settings/screen/answers')
  wrap.dispatchEvent(new KeyboardEvent('keydown', {key: 'Escape', bubbles: true, cancelable: true}))
  const line = await element('[data-page="answers"]')
  await vi.waitFor(() => expect(document.activeElement).toBe(line))
  expect(location.pathname).toBe('/settings/screen')
})

it('폰의 설정은 구역 목록부터 보이고, 구역과 그 안쪽 화면에서 차례로 돌아온다', async () => {
  setWidth(390)
  reply('/api/problems', {files: [{name: 'desktop.json', path: '/home/config/desktop.json', reason: '읽기 실패'}], here: true})
  await open('/settings')
  await element('[data-section="app"]')
  await vi.waitFor(() => expect(document.querySelector('[data-section="app"] [aria-label="고칠 것이 있습니다"]')).not.toBeNull())
  expect(document.querySelectorAll('.set-nav button')).toHaveLength(10)
  expect(document.querySelector('.set-pane')).toBeNull()
  ;(await element('.set-nav button', '화면과 대화')).click()
  await element('.set-title h1', '화면과 대화')
  expect(document.querySelector('.set-nav')).toBeNull()
  // The width of the words is for a wide screen.
  expect(document.querySelector('[data-setting="width"]')).toBeNull()
  ;(await element('[data-page="answers"]')).click()
  ;(await element('.s-inner button[aria-label="뒤로"]')).click()
  await element('[data-page="answers"]')
  ;(await element('.set-title button')).click()
  const row = await element('.set-nav button', '화면과 대화')
  await vi.waitFor(() => expect(document.activeElement).toBe(row))
  ;(await button('설정 닫기')).click()
  await vi.waitFor(() => expect(document.querySelector('.set-dlg')).toBeNull())
})

it('설정에서 글자 크기를 고르면 옆 막대와 설정, 대화의 글자가 바로 같은 비율로 바뀌고 다시 열어도 그대로다', async () => {
  const style = document.head.appendChild(document.createElement('style'))
  style.textContent = ['console', 'layout', 'settings-layout', 'conversation', 'markdown'].map(name => readFileSync(`${import.meta.dirname}/${name}.css`, 'utf8')).join('\n')
  // The list beside the screens, the settings and the piece of a conversation they show, and the conversation behind them.
  const places = ['.task-scroll .srow', '.set-nav button', '.set-pane .s-row', '.set-pane .markdown', '.chat .markdown', '.chat .message-meta', '.cbox textarea']
  const seen = async () => {
    await element('main p', 'The basil is ready.')
    return places.map(place => {
      // The emulated browser forgets how large the letters of the page are once it has read them, until something changes.
      document.documentElement.toggleAttribute('data-read')
      return Math.round(10 * parseFloat(getComputedStyle(document.querySelector(place)!).fontSize)) / 10
    })
  }
  const choose = async (size: string) => (await element('[data-setting="size"] button', size)).click()
  await open(conversation({items: [{id: 1, kind: 'assistant', text: 'The basil is ready.', recorded_at: stamp}]}))
  // What an earlier version kept on this device.
  localStorage.setItem('theora.look', '{"size":16}')
  await open('/settings/screen', true)
  expect(await seen()).toEqual([14.9, 14.9, 14.9, 16, 16, 13.7, 16])
  await choose('보통')
  expect(await seen()).toEqual([13, 13, 13, 14, 14, 12, 14])
  await choose('아주 크게')
  expect(await seen()).toEqual([16.7, 16.7, 16.7, 18, 18, 15.4, 18])
  await open('/settings/screen', true)
  expect(await seen()).toEqual([16.7, 16.7, 16.7, 18, 18, 15.4, 18])
  style.remove()
})

it('behavior 79: the selected theme is visible when the console reopens', async () => {
  await open('/')
  await openSection('화면과 대화')
  expect(location.pathname).toBe('/settings/screen')
  ;(await button('다크')).click()
  await open('/')
  await openSection('화면과 대화')
  expect((await button('다크')).getAttribute('aria-pressed')).toBe('true')
})

it('behavior 81: finding an earlier conversation opens the matching conversation', async () => {
  conversation({items: [{id: 1, kind: 'assistant', text: 'The basil is ready.', recorded_at: stamp}]})
  await open('/')
  window.dispatchEvent(new KeyboardEvent('keydown', {key: 'k', code: 'KeyK', ctrlKey: true}))
  const option = await element('[role="option"]', 'Spring planting')
  option.click()
  await element('main h1', 'Spring planting')
  await element('main', 'The basil is ready.')
})

it('behavior 82: only the open conversation streams and a retry replaces its provisional reply', async () => {
  await open(conversation({status: 'working', stream: [{text: 'Starting', at: stamp}]}))
  await element('main p', 'Starting')
  sendEvent('delta', {conversation: 'winter', text: 'Other conversation'})
  const field = await element('textarea[aria-label="메시지"]') as HTMLTextAreaElement
  sendEvent('delta', {conversation: 'spring', text: ' the'})
  write(field, '한글 입력 중', 2)
  sendEvent('delta', {conversation: 'spring', text: ' draft'})
  await element('main p', 'Starting the draft')
  expect(document.querySelector('main')?.textContent).not.toContain('Other conversation')
  sendEvent('delta', {conversation: 'spring', restart: true, text: 'Revised reply'})
  await element('main p', 'Revised reply')
  expect(document.querySelector('main')?.textContent).not.toContain('Starting the draft')
  expect(document.activeElement).toBe(field)
  expect([field.value, field.selectionStart]).toEqual(['한글 입력 중', 2])
  await element('.edit .mirror', '한글 입력 중')
  conversation({items: [{id: 1, kind: 'assistant', text: 'Revised reply', recorded_at: stamp}]})
  sendEvent('turn', {conversation: 'spring', role: 'assistant'})
  await element('.chat [data-at="item-1"] p', 'Revised reply')
  await vi.waitFor(() => expect(document.querySelectorAll('.chat .msg')).toHaveLength(1))
  expect(field.value).toBe('한글 입력 중')
})

it('behavior 83: an answer renders tables, code and links while script markup remains text', async () => {
  const markup = '<script>void 0</script>'
  const text = ['| Crop | Yield |','| --- | --- |','| Basil | 14 |','','| Check | Public | Private |','| --- | :---: | :---: |','| Lint | yes | no |','','```','seed basil','```','',
    '[Field notes](https://example.org/notes)', markup, '',
    'https://a.b/cを開く https://a.b/d。次に theora://c/C-3を開く。次はtheora://task/T-7。查看Task https://example.org/café/menu에서 https://a.b/café！ “https://example.org/café”。 https://example.org/x…', '',
    'https://a.b/c한국어 https://example.com/docs/中文/index.html https://ja.wikipedia.org/wiki/日本',
    'https://example.com/docs・https://example.com/blog—更多 ‘https://a.b/c’ https://a.b/d…https://a.b/e', '',
    '1. Prepare the soil', '', '2. Sow the seeds', '    - Basil', '\t- Mint', '',
    '   Cover lightly.', '', '   ```', '   water gently', '   ```', '3. Label each bed', '',
    'Next week', '3. Check the leaves'].join('\n')
  await open(conversation({items: [{id: 1, kind: 'assistant', text, recorded_at: stamp}]}))
  await element('main table th', 'Yield')
  await element('main table td', '14')
  await element('main pre code', 'seed basil')
  // Cells that are laid out as anything else pile up in one column. The styles of the page count, not only the table's.
  const style = document.head.appendChild(document.createElement('style'))
  style.textContent = ['layout', 'steps', 'markdown'].map(name => readFileSync(`${import.meta.dirname}/${name}.css`, 'utf8')).join('\n')
  const cells = (await element('main table', 'Private')).querySelectorAll('td')
  const plain = getComputedStyle(cells[0]).display
  expect(Array.from(cells, cell => [cell.textContent, getComputedStyle(cell).display])).toEqual([['Lint', plain], ['yes', plain], ['no', plain]])
  expect(getComputedStyle(cells[1]).textAlign).toBe('center')
  style.remove()
  const link = await element('main a', 'Field notes')
  expect(link.getAttribute('href')).toBe('https://example.org/notes')
  expect(Array.from(document.querySelectorAll('main .markdown a'), a => a.getAttribute('href'))).toEqual([
    'https://example.org/notes', 'https://a.b/c', 'https://a.b/d', '/c/C-3', '/task/T-7', 'https://example.org/café/menu', 'https://a.b/café', 'https://example.org/café', 'https://example.org/x',
    'https://a.b/c', 'https://example.com/docs/中文/index.html', 'https://ja.wikipedia.org/wiki/日本',
    'https://example.com/docs', 'https://example.com/blog', 'https://a.b/c', 'https://a.b/d', 'https://a.b/e'])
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

it('대화 말풍선과 Task 기록에서 같은 원문의 이미지를 열고 넘겨 보고, Task 기록에서 원문의 파일을 연다', async () => {
  const names = ['표지.png','지도.png']
  const images = names.map(name => '/api/conversations/spring/images/'+encodeURIComponent(name))
  taskDetails({origin:{conversation_id:'spring', words:[{seq:1, body:'인쇄 원고', recorded_at:stamp, images:names, files:[{name:'교정 메모.txt', stored:'memo.txt'}]}]}})
  await open(conversation({tasks:[task], items:[{id:1, kind:'human', seq:1, text:'인쇄 원고', recorded_at:stamp, images}]}))
  const bubble = await element('[data-at="word-1"]','인쇄 원고')
  expect(bubble.querySelector('time')?.getAttribute('datetime')).toBe(stamp)
  expect(bubble.querySelector('a[target="_blank"]')).toBeNull()
  const first = bubble.querySelector<HTMLButtonElement>('button.thumbnail')!
  first.click()
  const viewer = await element('dialog[aria-label="이미지 보기"]')
  expect(viewer.querySelector('img')?.getAttribute('src')).toBe(images[0])
  ;(await button('다음 이미지')).click()
  await element('dialog img[alt="붙인 이미지 2"]')
  expect(viewer.querySelector('img')?.getAttribute('src')).toBe(images[1])
  for (const [key, alt] of [['ArrowLeft','붙인 이미지 1'],['ArrowRight','붙인 이미지 2']]) {
    viewer.dispatchEvent(new KeyboardEvent('keydown',{key,bubbles:true}))
    await element('dialog img[alt="'+alt+'"]')
  }
  // A sideways swipe turns the picture, and the click that ends it leaves the viewer open.
  const picture = viewer.querySelector('img')!
  for (const [type, x] of [['pointerdown',300],['pointerup',150]] as const) picture.dispatchEvent(new PointerEvent(type,{clientX:x,clientY:400,bubbles:true}))
  picture.click()
  await element('dialog img[alt="붙인 이미지 1"]')
  expect(viewer.isConnected).toBe(true)
  viewer.dispatchEvent(new KeyboardEvent('keydown',{key:'Escape',bubbles:true,cancelable:true}))
  await vi.waitFor(() => expect(viewer.isConnected).toBe(false))
  ;(await element('[role="tab"]','기록')).click()
  const original = await element('.origin','인쇄 원고')
  // Neither a picture nor a text file leaves the page.
  expect(original.querySelector('a[target="_blank"]')).toBeNull()
  reply('/api/conversations/spring/files/memo.txt',() => new Response('셋째 줄의 띄어쓰기'))
  original.querySelector<HTMLButtonElement>('.cchip .go')!.click()
  await element('dialog[aria-label="교정 메모.txt"] pre','셋째 줄의 띄어쓰기')
  ;(await element('dialog[aria-label="교정 메모.txt"] button[aria-label="닫기"]')).click()
  ;(await button('지도.png')).click()
  const dialog = await element('dialog[aria-label="이미지 보기"]')
  expect(dialog.querySelector('img')?.getAttribute('src')).toBe(images[1])
  ;(await button('이전 이미지')).click()
  await element('dialog img[alt="표지.png"]')
  for (const type of ['pointerdown','pointerup']) dialog.dispatchEvent(new PointerEvent(type,{bubbles:true}))
  dialog.click()
  await vi.waitFor(() => expect(dialog.isConnected).toBe(false))
})

it('작업 중 붙인 이미지를 확인하고 하나를 빼고 나머지를 끝나면 전달한다', async () => {
  const post = vi.fn((_req:RequestInit) => Response.json({ok:true}))
  reply('/api/conversations/spring/messages',post)
  await open(conversation({status:'working'}))
  const files = new DataTransfer()
  for (const name of ['표지','지도']) files.items.add(new File([name],name+'.png',{type:'image/png'}))
  const input = await element('input[type=file]') as HTMLInputElement
  input.files = files.files
  input.dispatchEvent(new Event('change',{bubbles:true}))
  const thumb = await element('button img[alt="지도.png"]')
  thumb.closest('button')!.click()
  const dialog = await element('dialog[aria-label="이미지 보기"]')
  expect(dialog.querySelector('img')?.getAttribute('src')).toBe(thumb.getAttribute('src'))
  ;(await button('닫기')).click()
  await vi.waitFor(() => expect(document.querySelector('dialog')).toBeNull())
  ;(await button('표지.png 빼기')).click()
  await vi.waitFor(() => expect(document.querySelector('img[alt="표지.png"]')).toBeNull())
  expect(document.querySelector('dialog')).toBeNull()
  // A picture dragged within the page is not attached again; a file dragged in from outside is,
  // even after a drag within the page whose source was drawn again and never ended.
  const carrying = (name: string) => {
    const carried = new DataTransfer()
    carried.items.add(new File([name], name, {type: 'image/png'}))
    return carried
  }
  const drag = (target: Element, type: string, carried: DataTransfer) => {
    const event = new Event(type, {bubbles: true, cancelable: true})
    Object.defineProperty(event, 'dataTransfer', {value: carried})
    target.dispatchEvent(event)
  }
  const box = await element('.cbox')
  const shown = () => Array.from(box.querySelectorAll('.thumbs img'), img => img.getAttribute('alt'))
  const inPage = carrying('지도.png')
  drag(await element('.cbox img[alt="지도.png"]'), 'dragstart', inPage)
  drag(box.querySelector('textarea')!, 'drop', inPage)
  expect(shown()).toEqual(['지도.png'])
  drag(box.querySelector('textarea')!, 'drop', carrying('바깥.png'))
  await element('.cbox img[alt="바깥.png"]')
  expect(shown()).toEqual(['지도.png', '바깥.png'])
  ;(await button('바깥.png 빼기')).click()
  await vi.waitFor(() => expect(shown()).toEqual(['지도.png']))
  ;(await element('button img[alt="지도.png"]')).closest('button')!.click()
  const single = await element('dialog[aria-label="이미지 보기"]')
  expect(single.querySelector('button[aria-label="다음 이미지"]')).toBeNull()
  ;(await button('닫기')).click()
  // A narrow message box has the button for files in a menu.
  const chooser = vi.spyOn(input,'click')
  ;(await element('.cbox .more-ways')).click()
  ;(await element('[role=menuitem]','파일 붙이기')).click()
  expect(chooser).toHaveBeenCalledOnce()
  const now = await button('바로 전달'), later = await button('끝나면 전달')
  expect(now.getAttribute('aria-label')).toBe('바로 전달')
  expect(now.title).toBe('바로 전달 · Enter')
  expect(later.getAttribute('aria-label')).toBe('끝나면 전달')
  expect(later.title).toBe('끝나면 전달 · Ctrl+Enter')
  expect(later.parentElement?.textContent).not.toContain('Enter')
  later.click()
  await vi.waitFor(() => expect(post).toHaveBeenCalledOnce())
  expect(JSON.parse(String(post.mock.calls[0][0].body))).toEqual({text:'', later:true, files:[{name:'지도.png',stored:'stored-지도.png'}]})
})

it('고른 사진은 올리는 동안에도 보이고, 빼면 올리기를 멈추고, 모두 올라가야 고른 순서대로 보내며, 이 화면에 있는 사진은 서버에서 다시 읽지 않는다', async () => {
  const at = '/api/conversations/spring', uploads = new Map<string, {signal: AbortSignal; arrive: () => void; refuse: () => void}>()
  const post = vi.fn((_req: RequestInit) => Response.json({ok: true}))
  await open(conversation())
  reply(at + '/messages', post)
  reply(at + '/drafts/files', ({signal}: RequestInit, url: URL) => new Promise<Response>((resolve, reject) => {
    const name = url.searchParams.get('name')!
    signal!.addEventListener('abort', () => reject(signal!.reason))
    uploads.set(name, {signal: signal!, arrive: () => resolve(Response.json({name, stored: 'stored-' + name})), refuse: () => resolve(Response.json({error: name + ': 읽지 못함'}, {status: 400}))})
  }))
  const files = new DataTransfer()
  for (const name of ['표지.png', '지도.png', '목차.png', '색인.png']) files.items.add(new File([name], name, {type: 'image/png'}))
  const input = await element('input[type=file]') as HTMLInputElement
  input.files = files.files
  input.dispatchEvent(new Event('change', {bubbles: true}))
  const pictures = (of: string, attribute: string) => Array.from(document.querySelectorAll(of + ' .thumbs img'), img => img.getAttribute(attribute))
  const waiting = (n: number) => vi.waitFor(() => expect(document.querySelectorAll('.cbox [role=progressbar]')).toHaveLength(n))
  const held = async () => (await button('보내기')).matches(':disabled,[aria-disabled=true]')
  await waiting(4)
  expect(pictures('.cbox', 'alt')).toEqual(['표지.png', '지도.png', '목차.png', '색인.png'])
  ;(await button('표지.png 빼기')).click()
  await waiting(3)
  expect(uploads.get('표지.png')!.signal.aborted).toBe(true)
  // One that the server refuses leaves at once with the reason, also from the viewer.
  ;(await element('.cbox img[alt="목차.png"]')).closest('button')!.click()
  ;(await button('다음 이미지')).click()
  await element('dialog img[alt="색인.png"]')
  uploads.get('색인.png')!.refuse()
  await element('.input-error', '색인.png: 읽지 못함')
  await element('dialog img[alt="목차.png"]')
  ;(await button('닫기')).click()
  await waiting(2)
  // The last one is there first and keeps its place.
  uploads.get('목차.png')!.arrive()
  await waiting(1)
  expect(await held()).toBe(true)
  uploads.get('지도.png')!.arrive()
  await waiting(0)
  expect(pictures('.cbox', 'alt')).toEqual(['지도.png', '목차.png'])
  const drawn = pictures('.cbox', 'src')
  expect(drawn.every(src => src!.startsWith('blob:'))).toBe(true)
  expect(await held()).toBe(false)
  ;(await button('보내기')).click()
  await vi.waitFor(() => expect(post).toHaveBeenCalledOnce())
  const sent = JSON.parse(String(post.mock.calls[0][0].body)).files
  expect(sent).toEqual([{name: '지도.png', stored: 'stored-지도.png'}, {name: '목차.png', stored: 'stored-목차.png'}])
  conversation({items: [{id: 1, kind: 'human', seq: 1, text: '', recorded_at: stamp, images: sent.map((f: {stored: string}) => at + '/images/' + f.stored)}]})
  sendEvent('turn', {conversation: 'spring'})
  await element('[data-at="word-1"] img')
  expect(pictures('[data-at="word-1"]', 'src')).toEqual(drawn)
})

it('PDF와 텍스트 파일을 붙여 보내고, 읽지 못하는 형식은 이유와 함께 붙지 않으며, 보낸 파일은 말풍선에서 연다', async () => {
  const post = vi.fn((_req:RequestInit) => Response.json({ok:true}))
  reply('/api/conversations/spring/messages',post)
  const kept = {name:'지난 계획.pdf', url:'/api/conversations/spring/files/kept.pdf'}
  await open(conversation({items:[{id:1, kind:'human', seq:1, text:'이대로 갑니다', recorded_at:stamp, files:[kept]}]}))
  await element('[data-at="word-1"] .files button','지난 계획.pdf')
  const note = '씨앗 목록\n상추, 바질\n'
  const files = new DataTransfer()
  files.items.add(new File(['%PDF-1.7\n'],'설계.pdf',{type:'application/pdf'}))
  files.items.add(new File([note],'메모.txt',{type:'text/plain'}))
  files.items.add(new File([new Uint8Array([0x50,0x4b,3,4,0,0xff])],'표.xlsx'))
  files.items.add(new File(['x'.repeat(10*1024*1024+1)],'긴 기록.log'))
  files.items.add(new File(['임시'],'임시.md'))
  const uploaded: Record<string,unknown> = {}
  reply('/api/conversations/spring/drafts/files', (req: RequestInit, url: URL) => {
    const name = url.searchParams.get('name')!
    uploaded[name] = req.body
    return name === '표.xlsx' ? Response.json({error:'표.xlsx: 붙일 수 없음'},{status:400}) : Response.json({name,stored:'stored-'+name})
  })
  const input = await element('input[type=file]') as HTMLInputElement
  expect(input.hasAttribute('accept')).toBe(false)
  input.files = files.files
  input.dispatchEvent(new Event('change',{bubbles:true}))
  const refused = (await element('.input-error','표.xlsx')).textContent
  expect(refused).toContain('표.xlsx: 붙일 수 없음')
  expect(refused).toContain('긴 기록.log · 파일 하나는 10MiB까지 붙일 수 있습니다')
  expect(await (uploaded['메모.txt'] as File).text()).toBe(note)
  expect(uploaded).not.toHaveProperty('긴 기록.log')
  const chips = () => Array.from(document.querySelectorAll('.cbox .cchip'), chip => chip.textContent)
  expect(chips()).toEqual(['설계.pdf','메모.txt','임시.md'])
  ;(await button('임시.md 빼기')).click()
  await vi.waitFor(() => expect(chips()).toEqual(['설계.pdf','메모.txt']))
  ;(await button('보내기')).click()
  await vi.waitFor(() => expect(post).toHaveBeenCalledOnce())
  expect(JSON.parse(String(post.mock.calls[0][0].body))).toEqual({text:'', later:false, files:[
    {name:'설계.pdf', stored:'stored-설계.pdf'}, {name:'메모.txt', stored:'stored-메모.txt'},
  ]})
  await vi.waitFor(() => expect(chips()).toEqual([]))
})

async function comment(row: Element, text: string) {
  for (const type of ['mousedown', 'mouseup']) row.querySelector('button')!.dispatchEvent(new MouseEvent(type, {bubbles: true}))
  ;(await element('.linebar button', '댓글')).click()
  const box = await element('.cbubble textarea') as HTMLTextAreaElement
  write(box, text)
  box.dispatchEvent(new KeyboardEvent('keydown', {key: 'Enter', bubbles: true}))
}

it('답에 나온 파일:줄을 패널에서 열고, 변경 줄에 단 댓글을 칩으로 모았다가 다음 말과 함께 보낸다', async () => {
  await open(conversation({turns: [{seq: 1, at: stamp}], items: [
    {id: 1, kind: 'human', seq: 1, text: 'Rename the label.', recorded_at: stamp},
    {id: 2, kind: 'tools', recorded_at: stamp, calls: [{id: 2, kind: 'edit', name: 'edit', target: '/orchard/web/Panel.tsx'}]},
    {id: 3, kind: 'assistant', text: 'The label is at `web/Panel.tsx:2` now.', recorded_at: stamp},
  ]}))
  reply('/api/conversations/spring/file', {path: 'web/Panel.tsx', text: 'one\ntwo\nthree\n', size: 14, truncated: false})
  ;(await element('.msg .flink', 'web/Panel.tsx:2')).click()
  expect(location.pathname + location.search).toBe('/c/spring/panel/file?path=web%2FPanel.tsx&line=2')
  expect((await element('.code .l.hit')).textContent).toContain('two')
  // The panel scrolls to the line once; a streamed answer redrawing the page leaves the reader where they are.
  let jumps = 0
  Object.defineProperty(document.querySelector('.pbody')!, 'scrollTop', {configurable: true, get: () => 0, set: () => { jumps++ }})
  sendEvent('delta', {conversation: 'spring', text: 'Still writing'})
  await new Promise(resolve => setTimeout(resolve, 50))
  expect(jumps).toBe(0)
  // The chosen view is in the address: reloading shows the same file.
  await open(location.pathname + location.search)
  await element('.code .l.hit', 'two')
  reply('/api/conversations/spring/diff?range=all', {files: [{path: 'web/Panel.tsx', added: 1, deleted: 1, sum: '1'}]})
  reply('/api/conversations/spring/diff?range=all&file=web%2FPanel.tsx', {path: 'web/Panel.tsx', added: 1, deleted: 1, sum: '1', patch: '@@ -2,1 +2,1 @@\n-  old\n+two\n', truncated: false})
  window.dispatchEvent(new KeyboardEvent('keydown', {key: '2', code: 'Digit2', altKey: true}))
  // The removed and the added line share number 2: the comment marks only the side it was made on.
  await comment(await element('.code .l.a'), 'Say two.')
  const chip = await element('.cchip', 'web/Panel.tsx:2')
  expect(chip.textContent).toContain('Say two.')
  // A comment added while the words are on their way stays for the next words.
  let arrive = () => {}
  const post = vi.fn((_req: RequestInit) => new Promise<Response>(resolve => { arrive = () => resolve(Response.json({ok: true})) }))
  reply('/api/conversations/spring/messages', post)
  write(await element('textarea[aria-label="메시지"]') as HTMLTextAreaElement, 'Go on.')
  ;(await button('보내기')).click()
  await vi.waitFor(() => expect(post).toHaveBeenCalledOnce())
  await comment(await element('.code .l.d'), 'Keep old.')
  arrive()
  expect(JSON.parse(String(post.mock.calls[0][0].body))).toEqual({text: 'Go on.', files: [], later: false,
    comments: [{path: 'web/Panel.tsx', line: 2, range: 'all', deleted: false, quote: 'two', text: 'Say two.'}]})
  await vi.waitFor(() => expect([...document.querySelectorAll('.cchip')].map(c => c.textContent)).toEqual(['web/Panel.tsx:2 지운 줄· Keep old.']))
  ;(await button('보내기')).click()
  await vi.waitFor(() => expect(post).toHaveBeenCalledTimes(2))
  arrive()
  expect(JSON.parse(String(post.mock.calls[1][0].body)).comments).toEqual(
    [{path: 'web/Panel.tsx', line: 2, range: 'all', deleted: true, quote: '  old', text: 'Keep old.'}])
  await vi.waitFor(() => expect(document.querySelector('.cchip')).toBeNull())
})

it('관계도는 대화 도우미에서 백그라운드 명령·웹 읽기 모델·Task·조각을 카드로 잇고, 카드를 누르면 그 자리로 간다', async () => {
  const running = {...task, status: 'running', display_status: 'running', round: 2, started_at: stamp}
  const landed = {...task, id: 'T-11', title: 'Shell output', status: 'stopped', display_status: 'stopped', end_reason: 'passed', round: 1, started_at: stamp, ended_at: stamp}
  const session = (role: string, piece: string | null, model: string, ended_at: string | null = null) =>
    ({role, piece, ended_at, model})
  const path = conversation({tasks: [running, landed], items: [
    {id: 1, kind: 'human', seq: 1, text: 'Read the page.', recorded_at: stamp},
    {id: 5, kind: 'tools', recorded_at: stamp, calls: [{id: 5, kind: 'web', name: 'web_read', target: 'https://example.test', pages: ['https://example.test']}]},
    {id: 6, kind: 'assistant', text: 'Read it.', recorded_at: stamp}]})
  const graph = {
    roles: [{role: 'assistant', provider: 'anthropic', model: 'claude-opus-5-5', calls: 3, last_at: stamp, call: null},
      {role: 'reader', provider: 'anthropic', model: 'claude-haiku-5', calls: 9, last_at: stamp, call: 5}],
    run: 'r1', background: [{n: 7, command: 'npm run dev', started_at: stamp, exit_code: 0, retiring: true, scope: ['/orchard']}],
    tasks: [{...running, sessions: [session('orchestrator', null, 'claude-opus-5-5'), session('implementer', 'p1', 'gpt-6.2-astra'), session('reviewer', null, 'gpt-6.2-astra')],
      pieces: [{id: 'p1', status: 'running', reviews: 0}]},
    {...landed, sessions: [session('orchestrator', null, 'claude-opus-5-5', stamp)], pieces: []}]}
  const agents = vi.fn(() => Response.json(graph))
  reply('/api/conversations/spring/agents', agents)
  const taskList = vi.fn(() => Response.json([]))
  reply('/api/tasks', taskList)
  await open(path + '/panel/agents')
  const names = () => [...document.querySelectorAll('.gnode .tx b')].map(b => b.textContent)
  await element('.gnode', '조각 1')
  // The ended Task starts folded; the running one shows its coordinator and piece.
  expect(names()).toEqual(['대화 도우미', 'npm run dev', '웹 읽기 모델', 'T-12 Harvest report', '총괄 모델', '조각 1', '검토 모델', 'T-11 Shell output'])
  expect((await element('.gnode', '대화 도우미')).textContent).toContain('claude-opus-5-5 · 묻기')
  expect((await element('.gnode', '조각 1')).textContent).toContain('gpt-6.2-astra')
  // The graph reads again for its own Tasks' sessions and its own background commands, not for another Task.
  await element('.job-stop', '이 명령이 끝나야 닫힘 · 쓰기 범위 /orchard')
  const stop = vi.fn(() => Response.json({error: '종료 실패'}, {status: 500}))
  reply('/api/conversations/spring/background/7/stop?run=r1', stop)
  ;(await button('npm run dev 끝내기')).click()
  await element('.job-stop [role=alert]', '종료 실패')
  const reads = agents.mock.calls.length, lists = taskList.mock.calls.length
  sendEvent('session', {task: 'T-99'})
  sendEvent('task_status', {task: 'T-99'})
  await vi.waitFor(() => expect(taskList.mock.calls.length).toBeGreaterThan(lists))
  expect(agents).toHaveBeenCalledTimes(reads)
  sendEvent('session', {task: 'T-12'})
  await vi.waitFor(() => expect(agents).toHaveBeenCalledTimes(reads + 1))
  sendEvent('background', {conversation: 'spring'})
  await vi.waitFor(() => expect(agents).toHaveBeenCalledTimes(reads + 2))
  ;(await button('T-11 펼치기')).click()
  await vi.waitFor(() => expect(names().filter(n => n === '총괄 모델')).toHaveLength(2))
  // The reading model opens the turn's tool list at the call it served.
  ;(await element('.gnode[role=button]', '웹 읽기 모델')).click()
  expect(location.hash).toBe('#call-5')
  await element('.wk', 'example.test')
  ;(await element('.gnode[role=button]', '조각 1')).click()
  expect(location.pathname).toBe('/c/spring/task/T-12/piece/p1')
  // A background command opens its output, which takes no words; no shell starts for it.
  const terminals = vi.fn((options?: RequestInit) => Response.json(options?.method === 'POST' ? {n: 1, name: 'PowerShell'} : {tabs: [], background: graph.background, run: 'r1'}))
  reply('/api/conversations/spring/terminals', terminals)
  history.back()
  ;(await element('.gnode[role=button]', 'npm run dev')).click()
  expect(location.pathname + location.search).toBe('/c/spring/panel/terminal?job=7&run=r1')
  await element('.otab.on [role=tab]', 'npm run dev')
  await vi.waitFor(() => expect(ConsoleSocket.opened.map(s => new URL(s.url).pathname + new URL(s.url).search)).toEqual(['/api/conversations/spring/background/7/ws?run=r1']))
  await element('.terminal-view .fbar', '이 명령이 끝나야 닫힘')
  ;(await button('npm run dev 끝내기')).click()
  await element('.terminal-view .fbar [role=alert]', '종료 실패')
  expect(stop).toHaveBeenCalledTimes(2)
  const socket = ConsoleSocket.opened[0]
  socket.receive(new TextEncoder().encode('VITE ready in 412 ms\r\n'))
  await element('.term .xterm-rows', 'VITE ready in 412 ms')
  // A dropped connection attaches again and the output the console kept replaces the screen.
  socket.drop()
  await element('.term .xterm-rows', '다시 연결하는 중')
  await vi.waitFor(() => expect(ConsoleSocket.opened).toHaveLength(2))
  const again = ConsoleSocket.opened[1]
  again.receive(new TextEncoder().encode('VITE ready in 412 ms\r\nready for requests\r\n'))
  await element('.term .xterm-rows', 'ready for requests')
  const rows = (await element('.term .xterm-rows')).textContent!
  expect(rows.split('VITE ready in 412 ms')).toHaveLength(2)
  expect(rows).not.toContain('다시 연결하는 중')
  again.receive(JSON.stringify({end: '끝남 · 종료 코드 0'}))
  await element('.terminal-view', '끝남 · 종료 코드 0')
  expect((await element('.term[role=textbox]')).getAttribute('aria-readonly')).toBe('true')
  expect([...socket.sent, ...again.sent]).toEqual([])
  expect(terminals.mock.calls.every(([options]) => options?.method !== 'POST')).toBe(true)
  // A restarted console numbers from 1 again: what was open leaves the panel, and nothing of the
  // new run is attached to or started until the person asks.
  const restarted = vi.fn((options?: RequestInit) => Response.json(options?.method === 'POST' ? {n: 1, name: 'PowerShell'} : {tabs: [{n: 1, name: 'PowerShell'}], background: graph.background, run: 'r2'}))
  reply('/api/conversations/spring/terminals', restarted)
  sendEvent('terminal', {conversation: 'spring'})
  await vi.waitFor(() => expect(document.querySelector('.otabs')?.textContent).not.toContain('npm run dev'))
  expect(ConsoleSocket.opened.map(s => new URL(s.url).search)).toEqual(['?run=r1', '?run=r1'])
  expect(restarted.mock.calls.every(([options]) => options?.method !== 'POST')).toBe(true)
})

it('터미널에서 고른 글은 밝은 화면에서도 어두운 화면에서도 배경과 구분된다', async () => {
  // The emulated browser lays nothing out and hands none of the page's colours down to what is in it. Every letter here is 8 by 16 pixels.
  const style = document.head.appendChild(document.createElement('style'))
  onTestFinished(() => style.remove())
  style.textContent = readFileSync(`${import.meta.dirname}/console.css`, 'utf8').replace(/^\.(light|dark)\{/gm, '.$1,.$1 *{') + '.xterm-screen{padding:0}'
  vi.spyOn(HTMLElement.prototype, 'offsetWidth', 'get').mockReturnValue(32 * 8)
  vi.spyOn(HTMLElement.prototype, 'offsetHeight', 'get').mockReturnValue(16)
  reply('/api/conversations/spring/terminals', {tabs: [{n: 1, name: '셸', shell: 'bash'}], background: [], run: 'r1'})
  const digits = (colour: string) => [1, 3, 5].map(at => parseInt(colour.slice(at, at + 2), 16))
  for (const [i, theme] of ['light', 'dark'].entries()) {
    await fetch('/api/settings/console', {method: 'PUT', body: JSON.stringify({theme})})
    await open(conversation() + '/panel/terminal?shell=1&run=r1')
    await vi.waitFor(() => expect(ConsoleSocket.opened).toHaveLength(i + 1))
    ConsoleSocket.opened[i].receive(new TextEncoder().encode('harvest failed\r\n'))
    const row = await element(`.${theme} .term .xterm-rows > div`, 'harvest failed')
    // The third press in a row takes the whole line.
    for (const type of ['mousedown', 'mouseup']) row.dispatchEvent(new MouseEvent(type, {detail: 3, bubbles: true, clientX: 20, clientY: 8}))
    await element('.selbar', '고쳐 달라고 하기')
    const ground = digits(getComputedStyle(document.documentElement).getPropertyValue('--recess'))
    const painted = digits(getComputedStyle(document.querySelector('.term .xterm-selection div')!).backgroundColor)
    // In the red, green or blue that differs most, of 255.
    expect(Math.max(...painted.map((v, n) => Math.abs(v - ground[n]))), theme).toBeGreaterThan(40)
  }
})

const chart = '<svg viewBox="0 0 10 10"><rect width="5" height="5" fill="var(--ok)"/></svg>'

it('채팅의 그림을 크게 보거나 캔버스에 넣은 뒤 캔버스 화면에 단 댓글을 다음 말과 보내고 프로젝트에 저장한다', async () => {
  const drawing = vi.fn(() => Response.json({id: 2, title: '턴별 바뀐 줄', html: chart}))
  reply('/api/conversations/spring/visuals/2', drawing)
  await open(conversation({canvas: {frames: 1, rev: 1}, items: [
    {id: 1, kind: 'human', seq: 1, text: 'Draw the turns.', recorded_at: stamp},
    {id: 2, kind: 'tools', recorded_at: stamp, calls: [{id: 2, kind: 'other', name: 'show_visual', target: '턴별 바뀐 줄', visual: '턴별 바뀐 줄'}]},
    {id: 3, kind: 'assistant', text: 'Turn 3 changed most.', recorded_at: stamp},
  ]}))
  expect((await element('.chat figure.vis .vh')).textContent).toBe('턴별 바뀐 줄')

  ;(await button('크게')).click()
  expect(location.pathname + location.search).toBe('/c/spring/panel/visual?id=2&name=' + encodeURIComponent('턴별 바뀐 줄').replaceAll('%20', '+'))
  await element('.panel .pbody iframe.rend')
  await element('.chat figure.vis iframe.rend')
  // The drawing's markup is read once, however many places draw it.
  expect(drawing).toHaveBeenCalledOnce()
  await element('.otab.on [role=tab]', '턴별 바뀐 줄')

  const frames = [{name: '관계도 초안', file: '관계도-초안.html', kind: 'html', x: 0, y: 0, w: 420, h: 280, html: '<p>draft</p>'},
    {name: '턴별 바뀐 줄', file: '턴별-바뀐-줄.html', kind: 'html', x: 480, y: 0, w: 420, h: 280, html: chart},
    {name: '참고 사진', file: '참고-사진.png', kind: 'png', x: 0, y: 350, w: 420, h: 280, error: '화면 파일을 읽지 못함: gone'}]
  const put = vi.fn((_req: RequestInit) => Response.json({ok: true}))
  reply('/api/conversations/spring/canvas', (req: RequestInit) => req?.method === 'POST' ? put(req) : Response.json({frames}))
  ;(await element('.chat figure.vis button[aria-label="캔버스에 넣기"]')).click()
  await vi.waitFor(() => expect(put).toHaveBeenCalledOnce())
  expect(JSON.parse(String(put.mock.calls[0][0].body))).toEqual({visual: 2})
  await vi.waitFor(() => expect(location.pathname).toBe('/c/spring/panel/canvas'))
  expect(new URLSearchParams(location.search).get('frame')).toBe('턴별 바뀐 줄')
  expect([...document.querySelectorAll('.board .cframe .cn')].map(n => n.textContent)).toEqual(['관계도 초안', '턴별 바뀐 줄', '참고 사진'])
  expect((await element('.cframe.sel .cn')).textContent).toBe('턴별 바뀐 줄')
  // A frame whose file is gone shows why; the others still draw.
  expect((await element('.cframe[data-frame="참고 사진"] [role=alert]')).textContent).toContain('gone')
  expect(document.querySelectorAll('.board iframe.rend')).toHaveLength(2)

  ;(await button('턴별 바뀐 줄에 댓글')).click()
  const box = await element('.board .cbubble textarea') as HTMLTextAreaElement
  write(box, 'Thicker bars.')
  box.dispatchEvent(new KeyboardEvent('keydown', {key: 'Enter', bubbles: true}))
  expect((await element('.cchip', '캔버스 턴별 바뀐 줄')).textContent).toContain('Thicker bars.')
  const sent = vi.fn((_req: RequestInit) => Response.json({ok: true}))
  reply('/api/conversations/spring/messages', sent)
  write(await element('textarea[aria-label="메시지"]') as HTMLTextAreaElement, 'Go on.')
  ;(await button('보내기')).click()
  await vi.waitFor(() => expect(sent).toHaveBeenCalledOnce())
  expect(JSON.parse(String(sent.mock.calls[0][0].body)).comments).toEqual([{canvas: '턴별 바뀐 줄', path: '', line: 0, range: '', quote: '', text: 'Thicker bars.'}])

  // A file already in the project is kept and shown; overwriting it is the person's choice.
  const save = vi.fn((req: RequestInit) => Response.json(JSON.parse(String(req.body)).overwrite
    ? {saved: ['C:\\repo\\docs\\design\\턴별-바뀐-줄.html'], existing: []}
    : {saved: ['C:\\repo\\docs\\design\\관계도-초안.html'], existing: ['C:\\repo\\docs\\design\\턴별-바뀐-줄.html']}))
  reply('/api/conversations/spring/canvas/save', save)
  ;(await button('프로젝트에 저장')).click()
  expect((await element('dialog .plist')).textContent).toBe('docs/design/턴별-바뀐-줄.html')
  ;(await element('dialog .s-seg button', '전체')).click()
  await vi.waitFor(() => expect([...document.querySelectorAll('dialog .plist > div')].map(n => n.textContent)).toEqual(
    ['docs/design/관계도-초안.html', 'docs/design/턴별-바뀐-줄.html', 'docs/design/참고-사진.png']))
  ;(await element('dialog footer button', '저장')).click()
  await vi.waitFor(() => expect(save).toHaveBeenCalledOnce())
  expect(JSON.parse(String(save.mock.calls[0][0].body))).toEqual({folder: 'docs/design/', names: ['관계도 초안', '턴별 바뀐 줄', '참고 사진'], overwrite: false})
  expect((await element('dialog .plist > div', '이미 있음')).textContent).toBe('docs/design/턴별-바뀐-줄.html · 이미 있음')
  ;(await element('dialog footer button', '덮어쓰기')).click()
  await vi.waitFor(() => expect(save).toHaveBeenCalledTimes(2))
  expect(JSON.parse(String(save.mock.calls[1][0].body))).toEqual({folder: 'docs/design/', names: ['턴별 바뀐 줄'], overwrite: true})
  await vi.waitFor(() => expect(document.querySelector('dialog[open]')).toBeNull())
})

it('캔버스의 화면은 내용이 다 보이는 크기로 놓이고, 끌면 옮겨지고, 키우면 옆 화면이 비켜나고, 누르면 그 안을 쓸 수 있다', async () => {
  vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(1000)
  vi.spyOn(HTMLElement.prototype, 'clientHeight', 'get').mockReturnValue(800)
  const put = vi.fn((_req: RequestInit) => Response.json({ok: true}))
  const frames: object[] = [
    {name: '설정', file: 'a.html', kind: 'html', width: 1280, html: '<p>settings</p>'},
    {name: '폰', file: 'b.html', kind: 'html', width: 390, html: '<p>phone</p>'},
    {name: '옛 화면', file: 'c.html', kind: 'html', x: 0, y: 0, w: 420, h: 280, html: '<p>old</p>'}]
  reply('/api/conversations/spring/canvas', (req: RequestInit) => req?.method === 'PUT' ? put(req) : Response.json({frames}))
  await open(conversation({canvas: {frames: 3, rev: 1}}) + '/panel/canvas')
  const frame = (name: string) => document.querySelector<HTMLElement>(`.cframe[data-frame="${name}"]`)!
  const place = (name: string) => (['left', 'top', 'width', 'height'] as const).map(side => parseFloat(frame(name).style[side]))
  // What the page in a frame tells about itself, as the browser would pass it on.
  const tells = (name: string, seen: number[], whole: number[], grown = false) => {
    const page = frame(name).querySelector('iframe')!
    window.dispatchEvent(new MessageEvent('message', {data: {rendH: whole[1], seen, whole, grown}, source: page.contentWindow}))
  }
  await element('.cframe[data-frame="폰"] iframe')
  expect(document.querySelector('.world.unseen')).not.toBeNull()
  tells('설정', [1280, 800], [1280, 1500])
  tells('폰', [390, 844], [390, 844])
  // A place from before frames followed their content stays as it was kept; the others come below it, none cut and none covered.
  await vi.waitFor(() => expect(place('설정')).toEqual([0, 472, 1280, 1500]))
  expect(place('옛 화면')).toEqual([0, 0, 420, 280])
  expect(place('폰')).toEqual([1328, 472, 390, 844])
  await vi.waitFor(() => expect(document.querySelector('.world.unseen')).toBeNull())
  // A part as high as the window must not make its frame grow without end.
  tells('설정', [1280, 1500], [1280, 2200])
  expect(place('설정')[3]).toBe(1500)

  const zoom = () => Number(document.querySelector<HTMLElement>('.world')!.style.getPropertyValue('--k'))
  const drag = (on: Element, x: number, y: number) => {
    const k = zoom()
    for (const [type, at] of [['pointerdown', 0], ['pointermove', 1], ['pointerup', 1]] as const)
      on.dispatchEvent(new PointerEvent(type, {clientX: 100 + at * x * k, clientY: 100 + at * y * k, pointerId: 1, pointerType: 'mouse', bubbles: true}))
  }
  const sent = (call: number) => JSON.parse(String(put.mock.calls[call][0].body)).places
  // A window can lose capture before the button comes up. The next move must not keep carrying the frame.
  const board = await element('.board')
  for (const [type, x] of [['pointerdown', 100], ['pointermove', 200], ['lostpointercapture', 200], ['pointermove', 300]] as const)
    frame('폰').querySelector('.cb')!.dispatchEvent(new PointerEvent(type, {clientX: x, pointerId: 1, pointerType: 'mouse', bubbles: true}))
  await new Promise(requestAnimationFrame)
  expect(board.classList.contains('pan')).toBe(false)
  expect(place('폰')).toEqual([1328, 472, 390, 844])
  drag(frame('폰').querySelector('.cb')!, 400, 0)
  await vi.waitFor(() => expect(place('폰')).toEqual([1728, 472, 390, 844]))
  expect(sent(0)).toEqual({'설정': {x: 0, y: 472}, '폰': {x: 1728, y: 472}, '옛 화면': {x: 0, y: 0, w: 420, h: 280}})
  drag(frame('옛 화면').querySelector('.corner')!, 400, 400)
  await vi.waitFor(() => expect(place('옛 화면')).toEqual([0, 0, 824, 680]))
  expect(place('설정')).toEqual([0, 872, 1280, 1500])
  expect(sent(1)['옛 화면']).toEqual({x: 0, y: 0, w: 824, h: 680})
  // Dropped on another, a frame goes to a free place beside it.
  drag(frame('폰').querySelector('.cb')!, -1000, 600)
  await vi.waitFor(() => expect(put).toHaveBeenCalledTimes(3))
  const [x, y, w, h] = place('폰'), [sx, sy, sw, sh] = place('설정')
  expect(x < sx + sw && sx < x + w && y < sy + sh && sy < y + h).toBe(false)

  drag(frame('설정').querySelector('.cb')!, 0, 0)
  await element('.cframe.live[data-frame="설정"]')
  expect(document.querySelectorAll('.cframe.live')).toHaveLength(1)
  expect(put).toHaveBeenCalledTimes(3)
  // Another one that comes leaves what the person looks at in its place.
  const look = () => document.querySelector<HTMLElement>('.world')!.style.transform, before = look()
  frames.push({name: '새 화면', file: 'd.html', kind: 'html', w: 420, h: 280, html: '<p>new</p>'})
  conversation({canvas: {frames: 4, rev: 2}})
  sendEvent('canvas', {conversation: 'spring'})
  await element('.cframe[data-frame="새 화면"]')
  await new Promise(requestAnimationFrame)
  expect(look()).toBe(before)
})

it('모델이 캔버스에 넣은 화면과 사람에게 넘긴 페이지는 패널이 열리며 보이고, 사람이 패널을 닫거나 쓰는 동안과 다른 대화에서는 그대로 둔다', async () => {
  const at = (minute: number) => `2026-12-01T12:${String(minute).padStart(2, '0')}:00Z`, names: string[] = []
  const said = (id: number): Item => ({id, kind: 'human', seq: id, text: 'Draw it.', recorded_at: at(id)})
  const put = (id: number, name: string): Item => {
    if (!names.includes(name)) names.push(name)
    return {id, kind: 'tools', recorded_at: at(id), calls: [call(id, 'other', name, {name: 'canvas_put'})]}
  }
  for (const id of ['spring', 'autumn']) reply('/api/conversations/' + id + '/canvas', () => Response.json({frames: names.map(name => ({name, file: name + '.html', kind: 'html', html: '<p>' + name + '</p>'}))}))
  const items = [said(1)], show = async (...more: Item[]) => {
    items.push(...more)
    conversation({title: 'Draft ' + items.at(-1)!.id, status: 'working', items: [...items], canvas: {frames: names.length, rev: names.length}})
    sendEvent('turn', {conversation: 'spring'})
    await element('main h1', 'Draft ' + items.at(-1)!.id)
  }
  const shut = async () => { await element('aside[inert]'); expect(document.querySelector('aside:not([inert])')).toBeNull() }
  const close = async () => { (await element('aside:not([inert]) button[aria-label="패널 닫기"]')).click(); await shut() }
  /** It would have opened by now. */
  const stays = async () => { await new Promise(resolve => setTimeout(resolve, 30)); await shut() }
  const chosen = () => document.querySelector('.cframe.sel .cn')?.textContent

  conversation({id: 'autumn', title: 'Autumn harvest'})
  await open(conversation({status: 'working', items}))
  await shut()
  const box = await element('textarea[aria-label="메시지"]'), entries = history.length
  box.focus()
  await show(put(2, '설정'))
  await visible('aside .otab.on', '캔버스')
  await vi.waitFor(() => expect(chosen()).toBe('설정'))
  expect(document.activeElement).toBe(box)
  expect(history.length).toBe(entries)
  // Several are shown together.
  await show(put(3, '폰'))
  await element('.cframe[data-frame="폰"]')
  await vi.waitFor(() => expect(chosen()).toBeUndefined())
  // Another conversation has the panel as the person left it, and this one has the canvas again.
  ;(await element('nav button', 'Autumn harvest')).click()
  await element('main h1', 'Autumn harvest')
  await shut()
  ;(await element('nav button', 'Draft 3')).click()
  await visible('aside .otab.on', '캔버스')

  await close()
  await show(put(4, '규칙'))
  await stays()
  ;(await element('nav button', 'Autumn harvest')).click()
  await element('main h1', 'Autumn harvest')
  ;(await button('패널 열기')).click()
  await visible('aside .nrow')
  expect(document.querySelector('aside .otab.on')).toBeNull()
  await close()
  ;(await element('nav button', 'Draft 4')).click()
  await element('main h1', 'Draft 4')
  await shut()
  await show(said(5), put(6, '폰'))
  await visible('aside .otab.on', '캔버스')
  await vi.waitFor(() => expect(chosen()).toBe('폰'))

  // What the person uses in the panel stays in front.
  ;(await element('aside .otab.on button[aria-label="닫기 · 캔버스"]')).click()
  await shut()
  ;(await button('패널 열기')).click()
  ;(await visible('aside .nrow', '할 일')).click()
  const todo = await visible('aside [data-view=todos] input, aside [data-view=todos] textarea')
  todo.focus()
  await show(said(7), put(8, '설정'))
  await visible('aside .otab:not(.on)', '캔버스')
  expect((await visible('aside .otab.on')).textContent).toContain('할 일')
  expect(document.activeElement).toBe(todo)
  await close()
  // Shut with its tab, what came over a shut panel leaves it shut, whatever else is open there.
  await show(said(9), put(10, '설정'))
  await visible('aside .otab.on', '캔버스')
  ;(await element('aside .otab.on button[aria-label="닫기 · 캔버스"]')).click()
  await shut()

  // Nothing came where it failed, and beside another conversation nothing opens by itself.
  await show(said(11), {id: 12, kind: 'tools', recorded_at: at(12), calls: [call(12, 'other', '설정', {name: 'canvas_put', status: 'failed'})]})
  await stays()
  const split = () => document.body.dispatchEvent(new KeyboardEvent('keydown', {key: '\\', code: 'Backslash', ctrlKey: true, bubbles: true}))
  split()
  await element('.panes > :nth-child(2)')
  ;(await element('.panes [data-at="word-11"]')).dispatchEvent(new PointerEvent('pointerdown', {bubbles: true}))
  await show(said(13), put(14, '설정'))
  await stays()
  split()
  await vi.waitFor(() => expect(document.querySelector('.panes > :nth-child(2)')).toBeNull())
  await stays()

  // A plan that waits for an answer goes before it. In a window as narrow as a phone it would lie over the conversation.
  await show(said(15), put(16, '설정'))
  await visible('aside .otab.on', '캔버스')
  setWidth(400)
  await shut()
  setWidth(1440)
  await visible('aside .otab.on', '캔버스')
  const plan = {id: 'plan', kind: 'plan' as const, tool: 'plan', name: 'Draw again', summary: '', rule: null, action: '', target: ''}
  reply('/api/conversations/spring/plans/17', {title: 'Draw again', body: 'First the phone.', versions: [{id: 17, at: stamp, version: 1}]})
  conversation({status: 'asking', pending: plan, items: [...items, {id: 17, kind: 'plan', text: 'Draw again', version: 1, recorded_at: at(17), data: plan}], canvas: {frames: 3, rev: 3}})
  sendEvent('plan', {conversation: 'spring'})
  await visible('aside .otab.on', '계획')
  await visible('aside .otab:not(.on)', '캔버스')

  // In a new window it comes if nobody has seen it, and not on a phone.
  conversation({status: 'idle', items, canvas: {frames: 3, rev: 3}})
  await open('/c/spring')
  await visible('aside .otab.on', '캔버스')
  conversation({status: 'idle', items, canvas: {frames: 3, rev: 3}, seen_at: at(16)})
  await open('/c/spring')
  await element('.chat')
  await stays()
  setWidth(400)
  conversation({status: 'idle', items, canvas: {frames: 3, rev: 3}})
  await open('/c/spring')
  await element('.chat')
  await stays()

  setWidth(1440)
  reply('/api/conversations/spring/pages', {run: 'b1', pages: [{id: 'p1', local: false, address: 'https://shop.example/login', title: 'Shop', from: 'model', by: 'person', wants: true}], none: false})
  await open(conversation({status: 'idle', seen_at: at(9), items: [said(1), {id: 9, kind: 'tools', recorded_at: at(9), calls: [call(9, 'browser', 'shop.example/login', {name: 'browser', did: 'handover', page: 'p1'})]}]}))
  await visible('aside .otab.on', 'Shop')
  await close()
  sendEvent('page', {conversation: 'spring'})
  await stays()
})

it('브라우저가 늦게 켜지면 페이지가 열릴 때까지 켜는 중이라고 알린다', async () => {
  vi.useFakeTimers({toFake: ['setTimeout', 'clearTimeout'], shouldAdvanceTime: true})
  onTestFinished(() => { vi.useRealTimers() })
  const told = () => document.querySelector('.toast')?.textContent
  let opened = (_: Response) => {}
  const page = {id: 'p1', local: true, address: 'http://localhost:5173/', title: 'Orchard shop'}
  reply('/api/conversations/spring/pages', (options: RequestInit) => options.method === 'POST' ? new Promise<Response>(resolve => { opened = resolve }) : Response.json({run: '', pages: [], none: false}))
  await open(conversation({status: 'idle', items: [{id: 1, kind: 'assistant', text: 'It runs at http://localhost:5173/', recorded_at: stamp}]}))
  ;(await element('.chat a', 'localhost:5173')).click()
  await vi.advanceTimersByTimeAsync(2000)
  expect(told()).toBeUndefined()
  await vi.advanceTimersByTimeAsync(1500)
  await element('.toast', '브라우저를 켜는 중입니다')
  await vi.advanceTimersByTimeAsync(60000)
  expect(told()).toContain('브라우저를 켜는 중입니다')
  reply('/api/conversations/spring/pages', {run: 'b1', pages: [page], none: false})
  opened(Response.json(page))
  await visible('aside .otab.on', 'Orchard shop')
  await vi.waitFor(() => expect(told()).toBeUndefined())
})

const seedCommand = 'sort seeds.txt'
const seedRequest = {id: 'sort-seeds', kind: 'permission' as const, tool: 'shell', action: 'shell', target: seedCommand, name: '셸 ' + seedCommand, summary: '', rule: null}
const seedAsk: Item = {id: 3, kind: 'permission', data: seedRequest, recorded_at: stamp}

const seedAnswer = (id: number, decision: string): Item => ({id, kind: 'permission', data: {id: seedRequest.id, decision}, recorded_at: stamp})
/** One tool call as the server records it. */
const call = (id: number, kind: ToolCall['kind'], target: string, more: Partial<ToolCall> = {}): ToolCall => ({id, kind, name: kind, target, ...more})
const told = (node: Element) => node.textContent?.replace(/\s+/g, ' ').trim()

it('작업 모델이 한 일은 맡긴 줄 하나에 접히고, 아직 하는 중이면 지금까지 한 일을 세어 보인다', async () => {
  const pages = (work: number, id: number) => [call(id, 'read', '/orchard/seeds.txt', {work}), call(id + 1, 'edit', '/orchard/pages.txt', {work, change: {added: 2, deleted: 0}})]
  await open(conversation({status: 'working', items: [
    {id: 1, kind: 'human', seq: 1, text: 'Number the pages.', recorded_at: stamp},
    {id: 6, kind: 'tools', recorded_at: stamp, calls: [...pages(1, 2), call(4, 'delegate', 'Number the pages', {work: 1, model: 'claude-sonnet-5-6'}), ...pages(2, 5)]},
  ]}))
  ;(await element('.toolsum', '작업 1번 맡김')).click()
  const lines = () => [...document.querySelectorAll('.wk')].map(told)
  await element('.wk', '작업을 맡김')
  expect(lines()).toEqual([expect.stringMatching(/^작업을 맡김Number the pages.*sonnet 5\.6/i), '작업 모델파일 1개 고침 · 파일 1개 읽음'])
  reply('/api/conversations/spring/steps/4', {input: {title: 'Number the pages', text: 'Write pages.txt.'}, output: 'Both numbers are in.'})
  ;(await element('.wk', '작업을 맡김')).click()
  await element('.wkb', 'Both numbers are in.')
  await element('.wkb', 'Write pages.txt.')
  expect(lines().slice(1, 3)).toEqual(['읽음seeds.txt', '고침pages.txt+2'])
})

it('한 턴이 한 일은 말 아래 한 줄로 세어 보이고, 누르면 원래 자리에서 펼쳐지고 다시 누르면 닫힌다', async () => {
  await open(conversation({items: [
    {id: 1, kind: 'human', seq: 1, text: 'Sort the seeds.', recorded_at: stamp},
    {id: 2, kind: 'assistant', text: 'Checking the seed list.', recorded_at: stamp},
    {id: 3, kind: 'tools', recorded_at: stamp, calls: [call(3, 'shell', 'sort seeds.txt', {exit_code: 2}), call(4, 'shell', 'rm -rf seeds', {status: 'blocked'})]},
    {id: 5, kind: 'assistant', text: 'Kept the original order.', recorded_at: stamp},
    {id: 6, kind: 'human', seq: 2, text: 'Check the labels.', recorded_at: stamp},
    {id: 7, kind: 'tools', recorded_at: stamp, calls: [call(7, 'read', '/orchard/labels.txt')]},
  ]}))
  await element('main p', 'Kept the original order.')
  const lines = () => [...document.querySelectorAll('.chat :is(.toolsum, .wk, .msg)')].map(node => told(node.querySelector(':scope > div') ?? node))
  const shut = ['Sort the seeds.', '명령 1번', 'Checking the seed list.', 'Kept the original order.', 'Check the labels.', '파일 1개 읽음']
  expect(lines()).toEqual(shut)
  const summary = await element('.toolsum', '명령 1번')
  summary.click()
  await element('.wk', 'rm -rf')
  expect(lines()).toEqual(['Sort the seeds.', '명령 1번', 'Checking the seed list.', '셸 명령sort seeds.txt종료 2', '셸 명령rm -rf seeds막힘', 'Kept the original order.', 'Check the labels.', '파일 1개 읽음'])
  summary.click()
  await vi.waitFor(() => expect(lines()).toEqual(shut))
})

it('권한 답은 대화에 한 줄로 남고 그 명령은 턴의 한 줄에 더해진다', async () => {
  const items: Item[] = [{id: 1, kind: 'tools', recorded_at: stamp, calls: [call(1, 'read', '/orchard/seeds.txt')]}, seedAsk, seedAnswer(4, 'allow_once')]
  await open(conversation({items, status: 'working'}))
  expect(told(await element('.flow', '이번만 허용함'))).toBe('이번만 허용함' + seedCommand)
  const plain = seedAnswer(4, 'allow_once')
  conversation({items: [...items.slice(0, 2), {...plain, data: {...plain.data!, asked: '씨앗을 정리해도 될까요?'}}], status: 'working'})
  sendEvent('turn', {conversation: 'spring', role: 'tool'})
  expect(told(await element('.flow', '씨앗을 정리해도 될까요?'))).toBe('이번만 허용함씨앗을 정리해도 될까요?')
  const summary = await element('.toolsum', '파일 1개 읽음')
  conversation({items: [...items, {id: 5, kind: 'tools', recorded_at: stamp, calls: [call(5, 'shell', seedCommand)]}]})
  sendEvent('turn', {conversation: 'spring', role: 'tool'})
  await vi.waitFor(() => expect(told(summary)).toBe('명령 1번 · 파일 1개 읽음'))
  expect(document.querySelectorAll('.toolsum')).toHaveLength(1)
  expect(document.querySelectorAll('.flow')).toHaveLength(1)
})

it('자동으로 막은 작업은 작업 내역에만 짧게 남고 원문을 펼쳐도 허용할 수 없다', async () => {
  const blocked = {status: 'blocked' as const, judge: {effect: 'deny' as const, model: 'haiku', scores: {loss: .89, export: .02, system: .84, asked: .32, necessary: .18}, risks: ['loss', 'system']}}
  const items: Item[] = [{id: 1, kind: 'tools', recorded_at: stamp, calls: [call(2, 'shell', 'rm -rf seeds', {...blocked, brief: '씨앗 폴더 삭제'}), call(3, 'shell', 'rm -rf labels', {...blocked, brief_error: '모델 연결 실패'})]}]
  const read = vi.fn(() => Response.json({input: {command: 'rm -rf seeds'}, output: ''}))
  reply('/api/conversations/spring/steps/2', read)
  await open(conversation({items}))
  const history = await element('.toolsum', '작업 내역')
  expect(document.querySelector('.chat')!.textContent).not.toMatch(/rm -rf|씨앗 폴더|89%|이번만 허용/)
  history.click()
  const row = await element('.wk', '씨앗 폴더 삭제')
  expect(told(row)).toBe('실행하지 않음씨앗 폴더 삭제')
  expect(told(await element('.wk', '명령 실행'))).toBe('실행하지 않음명령 실행')
  expect(document.querySelector('.chat')!.textContent).not.toMatch(/rm -rf|89%|이번만 허용/)
  row.click()
  const detail = await element('.wkb', '시스템 설정이나 권한이 바뀔 수 있습니다.')
  expect(detail.textContent).toContain('자료가 사라지면 되돌리기 어려울 수 있습니다.')
  expect(detail.textContent).not.toContain('개인 자료가 외부로')
  expect(read).not.toHaveBeenCalled()
  expect(detail.textContent).not.toMatch(/rm -rf|89%|이번만 허용/)
  ;(await element('.wkb button', '원문과 판단 근거 보기')).click()
  await element('.wkb .kvs', 'rm -rf seeds')
  expect(detail.textContent).toContain('되돌릴 수 없는 손실 89%')
  expect(detail.textContent).toContain('꼭 필요함 18%')
  expect(detail.textContent).not.toContain('이번만 허용')
})

it('behavior 84: the shell permission card shows the working directory, input and environment', async () => {
  const post = vi.fn((_: RequestInit) => Response.json({ok: true}))
  reply('/api/conversations/spring/asks/ask', post)
  await open(conversation({status: 'asking', pending: {id: 'ask', kind: 'permission', tool: 'shell', action: 'shell', target: 'go test', name: '셸 go test', keep: 'conversation', plain: {ask: '시험을 돌려도 될까요?', does: '고친 것이 맞는지 봅니다.', loses: '지난 결과', undo: 'some', undoing: '이 폴더만 됩니다.'},
    scope: '저장소 전체 쓰기 허락 · /orchard', dir: '/orchard/src', stdin: 'first line\nlast line', env: {LANG: 'ko_KR'}, summary: '시간 제한(초): 5\n뒤에서 실행', rule: null}}))
  const card = await element('section[aria-labelledby]', 'go test')
  expect(told(card.querySelector('h3')!)).toBe('시험을 돌려도 될까요?')
  expect(told(card.querySelector('.card-words')!)).toBe('하는 일고친 것이 맞는지 봅니다.사라지는 것지난 결과되돌리기일부만 됩니다. 이 폴더만 됩니다.')
  // The command is for who reads it, and stays open for the next card then.
  const raw = card.querySelector('.card-call') as HTMLDetailsElement
  expect(raw.open).toBe(false)
  raw.querySelector('summary')!.click()
  await vi.waitFor(() => expect(raw.open).toBe(true))
  expect(localStorage.getItem('theora.card.raw')).toBe('true')
  expect(card.textContent).toContain('/orchard/src')
  expect(card.textContent).toContain('LANG=ko_KR')
  expect(card.textContent).toContain('first line\nlast line')
  expect(card.textContent).toContain('저장소 전체 쓰기 허락 · /orchard')
  expect(card.textContent).toContain('시간 제한(초): 5\n뒤에서 실행')
  expect(card.textContent).toContain('이번만 허용')
  // Only the same command can be meant, so there is nothing more to fill in.
  const longer = Array.from(card.querySelectorAll('button')).find(b => b.textContent?.includes('똑같은 명령은 이 대화에서 그만 묻기'))!
  longer.click()
  await vi.waitFor(() => expect(post).toHaveBeenCalledOnce())
  expect(JSON.parse(String(post.mock.calls[0][0].body))).toMatchObject({decision: 'conversation', rule: {action: 'shell', target: 'go test'}})
})

const catalogRepo = '/orchard/seed-catalog'
const registration: Pending = {id:'register', kind:'permission', tool:'task_add', action:'theora', target:'task_add', name:'Task 등록 · Seed catalog', summary:'',
  reason:'등록 승인 필요', rule:{action:'theora', target:'task_add', effect:'ask', locked:true}, dir:'/working',
  tasks:[{human_words:[2,5], spec:{repo:task.repo, title:'Seed catalog', outcome:'sort the catalog\nby season', base:'main',
    criteria:[{text:'sorted',verify:'auto'}, {text:'legible',verify:'review'}], out_of_scope:['fruit prices'], constraints:['offline'], design:['design.md']},
  contract_name:'AGENTS.md', contract_text:'Keep the seed catalog sorted.', gate_text:'{"checks":[{"run":"npm test"}]}'}]}
const asked = registration.tasks![0]
it.each([
  [task.repo, undefined, ''], [catalogRepo, undefined, ''], [catalogRepo, 59_454_259, '56.7MB'],
] as const)('behavior 85: the registration card shows what approval does (%s, %s bytes)', async (repo, bytes, size) => {
  const newRepo = bytes !== undefined
  const steps = ['이 폴더에 git 저장소를 만듦 (git init, 브랜치 main)', '폴더의 파일을 첫 커밋으로 담음 · .gitignore가 빼는 파일은 담지 않음 · 정션 1개는 담지 않음', '원격은 만들지 않음 · push하지 않음']
  const spec = {...asked.spec, repo}
  const contract = newRepo ? '' : asked.contract_text!
  await open(conversation({pending:{...registration, tasks:[{...asked, spec, contract_text:contract, repo_init:newRepo ? {folder:repo, files:1234, bytes, steps} : undefined}]}}))
  const card = await element('.permit')
  const approve = newRepo ? '저장소 만들고 등록' : '등록'
  expect(card.querySelector('h3')?.textContent?.trim()).toBe(spec.title)
  expect(card.querySelector('.registration-outcome')?.getAttribute('title')).toBe(spec.outcome)
  expect(card.textContent?.trim()).toBe(spec.title + spec.outcome + '1' + approve + '2거부…패널에서 보기')
  await visible('aside .otab.on',spec.title)
  expect(document.querySelectorAll('aside button[aria-label="패널 닫기"]')).toHaveLength(1)
  const panel = await visible('aside .pbody','완료 기준')
  for (const value of [spec.outcome,'sorted 자동 검사','legible 리뷰','범위 밖','fruit prices','제약','offline','설계서','design.md',
    'base','main','근거 사람 원문 순번','2, 5','등록 승인 필요','Theora task_add 묻기 규칙','작업 폴더 /working']) {
    expect(panel.textContent).toContain(value)
  }
  if (repo !== task.repo) expect(panel.textContent).toContain(repo)
  else expect(panel.textContent).not.toContain(repo)
  for (const [file, text] of [['AGENTS.md',contract],['theora.gate.json',asked.gate_text!]]) {
    const summary = await visible('aside details:not([open]) summary',file)
    summary.click()
    await visible('aside details[open] summary',file)
    expect(summary.parentElement!.querySelector('pre')!.textContent).toBe(text)
  }
  if (newRepo) {
    for (const line of ['git 저장소가 아님 · /orchard/seed-catalog', `폴더 안 파일 1,234개 · ${size}`, '등록하면', ...steps.map((step, i) => `${i + 1}. ${step}`), '하지 않음 · 전역 git 설정 변경, 폴더 밖 쓰기']) {
      expect(panel.textContent).toContain(line)
    }
  } else {
    expect(panel.textContent).not.toContain('git 저장소가 아님')
  }
  const post = vi.fn((_options: RequestInit) => Response.json({ok:true}))
  reply('/api/conversations/spring/asks/register',post)
  const deny = !newRepo && repo !== task.repo
  if (deny) {
    ;(await button('거부…')).click()
    const input = await element('input[aria-label="거부 이유"]')
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,'value')!.set!.call(input,'다음에 등록')
    input.dispatchEvent(new Event('input',{bubbles:true}))
    ;(await button('거부')).click()
  } else (await button(approve)).click()
  await vi.waitFor(() => expect(post).toHaveBeenCalledOnce())
  expect(JSON.parse(String(post.mock.calls[0][0].body))).toEqual(deny ? {decision:'deny',reason:'다음에 등록'} : {decision:'allow_once'})
})

it('등록 명세를 닫거나 다른 것을 고른 상태를 대화마다 유지하고 답한 뒤 보던 Task로 돌아간다', async () => {
  const linked = {...task, origin_conversation:'spring'}
  const fields = {tasks:[linked], items:[{id:1,kind:'task',task:task.id,recorded_at:stamp}]}
  const cardShown = (title = 'Seed catalog') => document.querySelector('aside:not([inert])')?.querySelector('.otab.on')?.textContent?.includes(title)
  const taskPage = conversation({...fields, pending:registration}) + taskDetails({summary:linked})
  await open(taskPage)
  await visible('aside .otab.on','Seed catalog')
  ;(await element('nav button',task.id)).click()
  await visible('aside .ptabs')
  expect(cardShown()).toBeFalsy()
  ;(await button('패널에서 보기')).click()
  await visible('aside .otab.on','Seed catalog')
  ;(await element('.tline',task.id)).click()
  await visible('aside .ptabs')
  ;(await button('패널에서 보기')).click()
  await visible('aside .otab.on','Seed catalog')
  reply('/api/conversations/spring/asks/register', () => {conversation(fields); return Response.json({ok:true})})
  ;(await button('등록')).click()
  await visible('aside .ptabs')
  expect(document.querySelector('.permit')).toBeNull()
  ;(await element('aside button[aria-label="패널 닫기"]')).click()
  expect((await element('aside[inert]')).querySelector('.ptabs')).not.toBeNull()

  const autumn = {...registration, id:'register-autumn', tasks:[{...asked, spec:{...asked.spec, title:'Cider press'}}]}
  conversation({id:'autumn', title:'Autumn harvest', pending:autumn})
  conversation({...fields, pending:registration})
  await open(taskPage)
  await visible('aside .otab.on','Seed catalog')
  ;(await element('main button[aria-label="패널 닫기"]')).click()
  expect((await element('aside[inert]')).querySelector('.otab.on')?.textContent).toContain('Seed catalog')
  history.back()
  await visible('aside .ptabs')
  expect(cardShown()).toBeFalsy()
  conversation({...fields, pending:registration, title:'다시 읽은 대화'})
  sendEvent('permission',{conversation:'spring'})
  await element('main h1','다시 읽은 대화')
  expect(cardShown()).toBeFalsy()
  ;(await element('nav button','Autumn harvest')).click()
  await visible('aside .otab.on','Cider press')
  ;(await element('aside button[aria-label="패널 닫기"]')).click()
  await element('aside[inert]')
  ;(await button('패널 열기')).click()
  await visible('aside .otab.on','Cider press')
  ;(await element('aside button[aria-label="패널 닫기"]')).click()
  await element('aside[inert]')
  ;(await element('nav button','다시 읽은 대화')).click()
  await element('.permit','Seed catalog')
  ;(await button('패널에서 보기')).click()
  await visible('aside .otab.on','Seed catalog')

  conversation(fields)
  await open(taskPage)
  ;(await visible('[role="tab"]','기록')).click()
  await visible('[role="tab"][aria-selected="true"]','기록')
  conversation({...fields, pending:registration})
  sendEvent('permission',{conversation:'spring'})
  await visible('aside .otab.on','Seed catalog')
  history.back()
  await visible('[role="tab"][aria-selected="true"]','진행')
  expect(cardShown()).toBeFalsy()
  history.forward()
  await visible('[role="tab"][aria-selected="true"]','기록')
  expect(cardShown()).toBeFalsy()

  setWidth(400)
  await open(conversation({pending:registration}))
  await element('.permit')
  expect(document.querySelector('aside:not([inert])')).toBeNull()
  const opener = await button('패널에서 보기')
  opener.focus()
  const entries = history.length
  opener.click()
  await visible('aside.sheet .otab.on','Seed catalog')
  expect(history.length).toBe(entries + 1)
  expect(document.activeElement).toBe(document.querySelector('aside.sheet .openrow button[aria-label="패널 닫기"]'))
  history.back()
  await element('aside.sheet[inert]')
  expect(location.pathname).toBe('/c/spring')
  expect(document.activeElement).toBe(opener)
  history.forward()
  await visible('aside.sheet .otab.on','Seed catalog')
  expect(document.activeElement).toBe(document.querySelector('aside.sheet .openrow button[aria-label="패널 닫기"]'))
  ;(await element('aside.sheet .openrow button[aria-label="패널 닫기"]')).click()
  await element('aside.sheet[inert]')
  expect(document.activeElement).toBe(opener)
})

const worker = {id: 4, role: 'implementer', model: 'gpt-6-sol', piece: 'sorting', started_at: stamp, ended_at: stamp,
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
    {command: 'write log', exit_code: 0, error: 'close log: disk full'},
  ].map((c, id) => ({id: id + 1, at: stamp, stopped: '', exit_code: null, output_tail: [], ...c}))
  reply(sessionAPI + '4/transcript', {commands})
  reply(sessionAPI + '5/transcript', {commands: [{id: 1, command: 'serve files', at: today.toISOString(), exit_code: null, stopped: '', output_tail: []}]})
  await open(path + '/log')
  for (const [command, result] of [['go build',''], ['go test','7'], ['list source','안 돌림'],
    ['get version','결과 없음'], ['count files','시간 초과'], ['write log','0 · 오류']]) {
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
  ;(await element('.command-table button', 'write log')).click()
  await element('.command-table td.expand', 'close log: disk full')
  ;(await element('[role="tabpanel"] button', '실패')).click()
  await element('button[aria-pressed="true"]', '실패')
  const log = document.querySelector('.command-table')?.textContent
  expect(log).not.toContain('go build')
  for (const name of ['get version', 'list source', 'go test', 'count files', 'write log']) expect(log).toContain(name)
})

it('behavior 87: opening and reopening a piece URL selects that piece and its requested tab', async () => {
  const round = {usage, started_at: stamp, ended_at: null, candidate_snapshot: null, intervention_stage: null, verdict: null}
  const path = taskDetails({summary: {...task, round: 2, status: 'running', display_status: 'running'},
    rounds: [{...round, number: 1, ended_at: stamp}, {...round, number: 2}],
    pieces: [{id: 'labels', description: 'Garden labels', usage, rounds: [1, 2],
    usage_by_round: {1: {...usage, input: 80}, 2: {...usage, input: 180}}, status: 'running',
    start_snapshot: null, end_snapshot: null, report: null, commands: null, started_at: stamp, ended_at: stamp,
    context_usage: null, last_command: null}]})
  const address = path + '/piece/labels/changes'
  reply('/api/tasks/' + task.id + '/diff?piece=labels', {base: 'aaa', end: 'bbb', files: [{path: 'basil.txt', at: stamp, added: 1, deleted: 0}]})
  async function check(url: string) {
    await open(url)
    await element('aside', 'Garden labels')
    await element('.piece-cover .fbar', '회차 1–2')
    expect((await element('.ptab[aria-selected="true"]')).getAttribute('aria-label')).toBe('변경')
    await element('[role="tabpanel"]', 'basil.txt')
    expect((await element('[role="tabpanel"] time')).getAttribute('datetime')).toBe(stamp)
  }
  await open(path)
  await element('.active-round summary', '조각 1 · 도는 것 1')
  // The token figures read as input with cache, output and hit rate, with the parts of input in the title.
  expect((await element('.active-round .piece-context .token-usage', '180')).title).toContain('입력 180 · 새 입력 0 · 캐시 적중 0 · 캐시 쓰기 0')
  ;(await element('.round:not(.active-round) summary', '회차 1')).click()
  const prior = await element('.round:not(.active-round) .piece-row', '다음 회차로 이어짐')
  expect(prior.querySelector('.piece-context')?.textContent).toContain('80')
  expect(prior.querySelector('.num')?.textContent).toBe('')
  await check(address)
  const taskPath = '/api/tasks/' + task.id
  reply(taskPath + '/diff?piece=labels&file=basil.txt', {patch: '', truncated: false})
  reply(taskPath + '/file-path?path=basil.txt', {path: '/orchard/basil.txt'})
  ;(await element('.dfile button', 'basil.txt')).click()
  ;(await button('경로 복사')).click()
  await vi.waitFor(async () => expect(await navigator.clipboard.readText()).toBe('/orchard/basil.txt'))
  await check(location.pathname)
})

it('behavior 88: a hidden tab pauses updates and shows current work upon return', async () => {
  let hidden = false
  vi.spyOn(document, 'hidden', 'get').mockImplementation(() => hidden)
  await open(conversation({stream: [{text: 'Planting seeds', at: stamp}]}))
  await element('main p', 'Planting seeds')
  hidden = true
  document.dispatchEvent(new Event('visibilitychange'))
  conversation({stream: [{text: 'Harvest ready', at: stamp}]})
  sendEvent('delta', {conversation: 'spring', restart: true, text: 'Harvest ready'})
  await new Promise(requestAnimationFrame)
  expect(document.querySelector('main')?.textContent).toContain('Planting seeds')
  hidden = false
  document.dispatchEvent(new Event('visibilitychange'))
  await element('main p', 'Harvest ready')
})

it('Behavior H6: 세션을 역할과 조각으로 골라 보고와 컨텍스트를 읽는다', async () => {
  const path = taskDetails({sessions: [worker, {...worker, id: 5, role: 'reviewer', piece: null},
    {...worker, id: 7, role: 'implementer', piece: 'A2'}, {...worker, id: 9, role: 'orchestrator', piece: null}]})
  reply(sessionAPI + '4/reports', [{at: stamp, text: 'Sorting pages', final: false},
    {at: '2026-12-01T12:01:00Z', text: 'Index complete', final: true}])
  reply(sessionAPI + '5/reports', [{at: '', text: 'Binding edition', final: false}])
  await open(path + '/report?session=4')
  const panel = await element('[role="tabpanel"]', 'Index complete')
  expect(panel.textContent!.indexOf('Sorting pages')).toBeLessThan(panel.textContent!.indexOf('Index complete'))
  expect(Array.from(panel.querySelectorAll('time'), t => t.dateTime)).toEqual([stamp, '2026-12-01T12:01:00Z'])
  await element('[role="tabpanel"] strong, [role="tabpanel"] b', 'Index complete')
  ;(await button('세션 고르기')).click()
  const picker = await element('dialog', '검토 모델')
  for (const label of ['A2', '총괄 모델', worker.piece]) {
    expect(picker.textContent).toContain(label)
  }
  ;(await button('검토 모델')).click()
  await element('[role="tabpanel"]', 'Binding edition')
  expect(panel.textContent).not.toContain('Sorting pages')
  ;(await button('컨텍스트')).click()
  await element('[role="tabpanel"] button', '검토 모델')
  ;(await button('보고')).click()
  await element('[role="tabpanel"]', 'Binding edition')
})

it('Behavior H4: 지금 단계를 누르면 그 세션의 컨텍스트가 열린다', async () => {
  const planner = {...worker, id: 11, role: 'orchestrator', piece: null}
  const summary = {...task, status: 'running', display_status: 'running'}
  const path = taskDetails({summary, sessions: [planner, worker],
    stage: {name: 'pieces', started_at: new Date(Date.now()-3000).toISOString(), session_id: planner.id,
      check_name: null, last_tool: {name: 'read'}, context_usage: 0.25}})
  reply(sessionAPI + '11/transcript', {head: [{kind: 'contract', bytes: 1}, {kind: 'brief', bytes: 1}],
    context_tokens: 250, context_window: 1000, memo_bytes: 0, tail_bytes: 0, compact_limit: 800, compacted_at: null, commands: []})
  for (const width of [1440, 390]) {
    setWidth(width)
    await open(path)
    const stage = await element('.now button', '조각 진행')
    expect(stage.textContent).toMatch(/조각 진행\s*·\s*\d+초/)
    expect(stage.textContent).toContain('read')
    expect(stage.textContent).toContain('25%')
    stage.click()
    await element('[role="tabpanel"]', '250 / 1,000')
    expect(location.pathname + location.search).toBe(path + '/context?session=11')
    await open(path + '/context')
    await element('[role="tabpanel"]', '250 / 1,000')
  }
  await open(path)
  await element('.now button', '조각 진행')
  taskDetails({summary, sessions: [], stage: {name: '검사 정의 확인', started_at: new Date().toISOString(),
    session_id: null, check_name: 'go test ./...', last_tool: null, context_usage: null}})
  sendEvent('task_stage', {task: task.id})
  const stage = await element('.now', 'go test ./...')
  expect(stage.textContent).toContain('검사 정의 확인')
  expect(document.querySelector('.now button')).toBeNull()
})

it('컨텍스트에서 토큰 수와 항목별 토큰 추정치를 읽는다', async () => {
  const path = taskDetails({sessions: [worker]})
  reply(sessionAPI + '4/transcript', {head: [{kind: 'contract', bytes: 20}, {kind: 'tools', bytes: 10}, {kind: 'file', name: 'AGENTS.md', bytes: 10}, {kind: 'brief', bytes: 20}],
    context_tokens: 400, context_window: 1000, memo_bytes: 20, tail_bytes: 20, compact_limit: 800, compacted_at: stamp, commands: []})
  await open(path + '/context')
  const panel = await element('[role="tabpanel"]', '남은 공간')
  for (const text of ['계약', '도구 정의', '첫 입력', 'AGENTS.md', '압축 메모', '대화 원문', '자동 압축 여유분', '40%', '압축됨']) {
    expect(panel.textContent).toContain(text)
  }
  expect(panel.textContent).toMatch(/약\s*120/)
  expect(panel.querySelector('progress[aria-label="컨텍스트 토큰 수"]')).toBeTruthy()
  expect(panel.textContent).not.toMatch(/고정 머리|압축 구간|원문 꼬리/)
  expect(panel.querySelector('details')).toBeNull()
})

it('쉬는 대화는 제목만 보이고 메시지 시각 옆에서 말과 답의 원문을 복사한다', async () => {
  const copy = vi.spyOn(navigator.clipboard, 'writeText').mockResolvedValue()
  const now = Date.now()
  const sent = new Date(now - 46 * 60000).toISOString()
  const answered = new Date(now - 43 * 60000).toISOString()
  await open(conversation({active_at:answered, items:[
    {id:1,kind:'human',seq:1,text:'Check seeds',recorded_at:sent},
    {id:2,kind:'assistant',text:'**Done**\nNext steps',recorded_at:answered},
  ]}))
  const row = await element('nav .conv .srow', 'Spring planting')
  expect(row.textContent).toBe('Spring planting')
  expect(row.querySelector('.dot')).toBeNull()
  const times = [...document.querySelectorAll('.chat .msg time')]
  expect(times.map(t => t.getAttribute('datetime'))).toEqual([sent, answered])
  expect(times[0].textContent).toMatch(/^\d{2}:\d{2}$/)
  expect(times[1].textContent).toMatch(/^\d{2}:\d{2}.*43분 전$/)
  ;(await visible('.msg.me .message-meta button[aria-label="내 메시지 복사"]')).click()
  ;(await visible('.msg:not(.me) .message-meta button[aria-label="답변 복사"]')).click()
  expect(copy.mock.calls).toEqual([['Check seeds'], ['**Done**\nNext steps']])
})

it('보관함과 고른 대화에서 지우기 전에 이름을 보이고 확인하며, 보관되지 않은 것은 지우지 않는다', async () => {
  let stored = [{id: 'autumn', title: '가을걷이'}, {id: 'frost', title: '서리 막기'}].map(i => ({...i, project: task.repo, kind: 'conversation', archived_at: '2026-12-01T03:00:00.000000000Z'}))
  const deleted: unknown[] = []
  conversation({id: 'busy', title: '물 주는 중', status: 'working'})
  conversation({id: 'winter', title: '겨울'})
  reply('/api/archives', (options: RequestInit) => {
    if (options.method !== 'POST') return Response.json(stored)
    // It began to work after the person was asked.
    return Response.json({done: JSON.parse(String(options.body)).ids.filter((id: string) => id !== 'busy')})
  })
  reply('/api/archives/delete', (options: RequestInit) => {
    const {ids} = JSON.parse(String(options.body))
    deleted.push(ids)
    stored = stored.filter(i => !ids.includes(i.id))
    return Response.json({ok: true})
  })
  await open('/archive')
  ;(await element('.arow', '서리 막기')).querySelector('input')!.click()
  ;(await element('.abar button', '지우기')).click()
  expect((await element('dialog[open]', '되돌릴 수 없습니다')).textContent).toContain('서리 막기')
  ;(await button('취소')).click()
  expect(deleted).toEqual([])
  ;(await element('.abar button', '지우기')).click()
  ;(await element('dialog[open] .danger')).click()
  await vi.waitFor(() => expect(deleted).toEqual([['frost']]))
  await vi.waitFor(() => expect(document.querySelectorAll('.arow')).toHaveLength(1))
  for (const name of ['물 주는 중', '겨울']) (await element('.conv .srow', name)).dispatchEvent(new MouseEvent('click', {bubbles: true, ctrlKey: true}))
  ;(await element('.pickbar button', '지우기')).click()
  ;(await element('dialog[open] .danger')).click()
  await vi.waitFor(() => expect(deleted).toEqual([['frost'], ['winter']]))
})

it('고른 대화를 보관하면 서버의 답을 기다리지 않고 목록과 화면에서 빠지고, 보관하지 못한 것만 돌아온다', async () => {
  const names = ['감자 싹', '무 씨앗', '겨울 상추'], ids = ['potato', 'radish', 'lettuce']
  const put = (archived: string[]) => ids.forEach((id, i) => archived.includes(id) ? archivedConversation(id, names[i]) : conversation({id, title: names[i]}))
  const listed = () => Array.from(document.querySelectorAll('.conv .srow .t'), row => row.textContent).filter(name => names.includes(name!)).sort()
  const pick = async (...some: string[]) => {
    for (const name of some) (await element('.conv .srow', name)).dispatchEvent(new MouseEvent('click', {bubbles: true, ctrlKey: true}))
    ;(await element('.pickbar button', '보관')).click()
  }
  put([])
  let answer!: (response: Response) => void
  const post = vi.fn((_: RequestInit) => new Promise<Response>(resolve => { answer = resolve }))
  reply('/api/archives', post)
  await open('/c/potato')
  await element('main h1', '감자 싹')
  await pick('감자 싹', '무 씨앗')
  await vi.waitFor(() => expect(post).toHaveBeenCalledOnce())
  await vi.waitFor(() => expect(listed()).toEqual(['겨울 상추']))
  expect(location.pathname).not.toBe('/c/potato')
  // The one on the screen began to work meanwhile.
  put(['radish'])
  answer(Response.json({done: ['radish'], sides: 0}))
  await vi.waitFor(() => expect(listed()).toEqual(['감자 싹', '겨울 상추']))
  await vi.waitFor(() => expect(location.pathname).toBe('/c/potato'))
  // A failure brings all back.
  await pick('감자 싹', '겨울 상추')
  await vi.waitFor(() => expect(listed()).toEqual([]))
  answer(Response.json({error: '보관하지 못했습니다'}, {status: 500}))
  await vi.waitFor(() => expect(listed()).toEqual(['감자 싹', '겨울 상추']))
})

it('토큰 분석에서 기준마다 묶어 보고, 캐시 적중·쓰기를 보고하지 않은 호출은 모름으로 보인다', async () => {
  const totals = (input: number, hit: number, write: number, out: number, unknown = 0, calls = 1, hitUnknown = 0) =>
    ({...usage, calls, input, new_input: input - hit - write, cached_input: hit, cache_write: write, output: out,
      cache_percent: input ? hit / input * 100 : null, cache_write_unknown: unknown, cache_unknown: hitUnknown})
  const claude = totals(1000, 600, 100, 40), codex = totals(2000, 1500, 0, 80, 1)
  const jev = {...totals(500, 0, 0, 10, 1, 1, 1), cache_percent: null}
  const asked: URLSearchParams[] = []
  reply('/api/accounts', {providers:[{id:'anthropic',name:'Anthropic',group:'anthropic',group_name:'Anthropic'},{id:'openai',name:'OpenAI',group:'openai',group_name:'OpenAI'}],
    accounts:[{provider:'anthropic',account:'anthropic-6',name:'연구용',logged_in:true,kind:'key'},{provider:'openai',account:'openai',logged_in:true,kind:'key'}]})
  reply('/api/usage', (_: RequestInit, url: URL) => {
    const by = url.searchParams.get('by')
    asked.push(url.searchParams)
    if (by === 'role') return Response.json({archive_errors:{'T-1':'T-1.tar.gz: 읽기 실패'},total:totals(3000,2100,100,120,1,2),rows:[
      {key:'assistant',usage:{...codex, cli:1, subscriptions:1, unknown:1}},
      {key:'implementer',usage:{...claude, cli:1, host_cli:1, subscriptions:1}},
      {key:'reviewer',usage:{...codex, calls:2, cli:1, subscriptions:1}},
    ]})
    return Response.json({total: {...totals(3500, 2100, 100, 130, 2, 3, 1), cache_percent: 70}, rows: [
      {key: by === 'account' ? 'openai' : 'gpt', provider: 'openai', usage: codex},
      {key: by === 'account' ? 'anthropic-6' : 'opus', provider: 'anthropic', usage: claude},
      {key: by === 'account' ? 'typesafe' : 'jev', provider: 'typesafe', usage: jev}]})
  })
  await open('/settings/tokens')
  const table = await element('.set-dlg table', 'gpt')
  expect(table.querySelector('th')?.textContent).toBe('모델')
  expect(Array.from(table.querySelectorAll('tr.total td'), td => td.textContent)).toEqual(['합계', '3.5k', '1.3k', '2.1k+', '100+', '130', '70%'])
  const rows = Array.from(table.querySelectorAll('tbody tr:not(.total)'), row => Array.from(row.querySelectorAll('td'), td => td.textContent))
  expect(rows[0]).toEqual(['gptOpenAI · API · 직접 연결', '2k', '500', '1.5k', '—', '80', '75%'])
  expect(rows[1]).toEqual(['opusAnthropic · API · 직접 연결', '1k', '300', '600', '100', '40', '60%'])
  expect(rows[2]).toEqual(['jevtypesafe', '500', '500', '—', '—', '10', '—'])
  expect(document.querySelector('.usage-tiles')?.textContent).toContain('70%2.1k+')
  select(await element('select[aria-label="묶는 기준"]'), 'account')
  await element('.set-dlg table', '연구용')
  expect(document.querySelector('.set-dlg table th')?.textContent).toBe('계정')
  expect(document.querySelector('.set-dlg tbody tr:nth-child(2)')?.textContent).toContain('openaiOpenAI · API 키')
  expect(document.querySelector('.set-dlg tbody tr:nth-child(3)')?.textContent).toContain('연구용Anthropic · API 키')
  expect(document.querySelector('.set-dlg table a')).toBeNull()
  select(await element('select[aria-label="묶는 기준"]'), 'role')
  await element('.usage-name b','대화')
  expect((await element('[role="alert"]', '일부만 집계')).textContent).toContain('T-1.tar.gz: 읽기 실패')
  expect(Array.from(document.querySelectorAll<HTMLElement>('.usage-name'), cell => cell.title)).toEqual(['구독 · 공식 프로그램 · 에이전트 자체 격리 · 확인 불가 1건',
    '구독 · 공식 프로그램 · Theora 도구만 사용 · 격리 모드에서 theora-srt · 보고됨', '구독 · 공식 프로그램, API · 직접 연결 · 격리 모드에서 theora-srt + 에이전트 자체 격리 · 보고됨'])
  expect([...new Set(asked.map(q => q.get('by')))].sort()).toEqual(['account', 'date', 'model', 'role'])
  expect(asked.every(q => q.get('since'))).toBe(true)
})

it('Behavior D2: choosing options and writing an answer posts the card, then its answer event folds it to one line', async () => {
  const questions = [
    {header:'표지', question:'어떤 표지?', options:[{label:'파랑', description:'푸른색'}, {label:'초록', description:'초록색'}]},
    {header:'인쇄', question:'무엇을 인쇄?', multiSelect:true, options:[{label:'지도', description:'지도 한 장'}, {label:'목차', description:'목차 한 장'}]},
    {header:'용지', question:'어떤 용지?', options:[{label:'모조지', description:'무광'}, {label:'아트지', description:'유광'}]},
  ]
  const pending = {id:'print', kind:'question' as const, tool:'ask_human', summary:'표지 · 인쇄 · 용지', questions, rule:null, action:'', target:''}
  const ask: Item = {id:1, kind:'question', recorded_at:stamp, data:pending}
  const post = vi.fn((_options: RequestInit) => Response.json({ok:true}))
  reply('/api/conversations/spring/asks/print', post)
  await open(conversation({items:[ask], status:'asking', pending}))
  const card = await element('.question-card')
  expect(document.querySelector('aside:not([inert])')).toBeNull()
  expect(card.querySelector('h3')?.textContent).toContain('1/3')
  expect(card.textContent).not.toMatch(/보내기|이전|무엇을 인쇄/)
  expect((await button('다음')).disabled).toBe(true)
  const blue = await element('.question-choice','파랑')
  blue.focus()
  blue.dispatchEvent(new MouseEvent('click',{bubbles:true,detail:1}))
  await element('.question-card h3','2/3')
  expect(document.activeElement).toBe(card.querySelector('fieldset'))
  ;(await element('.question-choice','지도')).dispatchEvent(new MouseEvent('click',{bubbles:true,detail:2}))
  expect(card.querySelector('[aria-pressed=true]')).toBeNull()
  expect((await button('다음')).disabled).toBe(true)
  const back = await button('이전')
  back.focus()
  back.click()
  await element('.question-choice[aria-pressed=true]','파랑')
  expect(document.activeElement).toBe(card.querySelector('fieldset'))
  ;(await button('다음')).click()
  await element('.question-card h3','2/3')
  ;(await element('.question-choice','지도')).click()
  ;(await button('이전')).click()
  await element('.question-choice[aria-pressed=true]','파랑')
  const input = await element('.question-card textarea[aria-label="직접 쓰기"]') as HTMLTextAreaElement
  Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, 'value')!.set!.call(input, '빨강')
  input.dispatchEvent(new Event('input', {bubbles:true}))
  await vi.waitFor(() => expect(card.querySelector('[aria-pressed=true]')).toBeNull())
  expect(card.querySelector('h3')?.textContent).toContain('1/3')
  expect(document.querySelector('dialog')).toBeNull()
  input.dispatchEvent(new KeyboardEvent('keydown', {key:'Enter', bubbles:true}))
  await element('.question-choice[aria-pressed=true]','지도')
  expect(document.activeElement).toBe(card.querySelector('fieldset'))
  ;(await element('.question-choice','목차')).click()
  ;(await button('다음')).click()
  await element('.question-card h3','3/3')
  const send = await button('보내기')
  expect(send.disabled).toBe(true)
  ;(await element('.question-choice','모조지')).click()
  await element('.question-choice[aria-pressed=true]','모조지')
  expect(send.disabled).toBe(false)
  expect(post).not.toHaveBeenCalled()
  send.click()
  const answers = {'어떤 표지?':['빨강'], '무엇을 인쇄?':['지도','목차'], '어떤 용지?':['모조지']}
  await vi.waitFor(() => expect(post).toHaveBeenCalledOnce())
  const [options] = post.mock.calls[0]
  expect(options.method).toBe('POST')
  expect(JSON.parse(String(options.body))).toEqual({decision:'answer',answers})
  conversation({items:[ask, {id:2, kind:'question', recorded_at:stamp, data:{id:'print',decision:'answer',answers,file_names:{'어떤 표지?':['표지.png']}}}]})
  sendEvent('question', {conversation:'spring',role:'answer'})
  const record = await element('.question-line.answered', '어떤 표지?')
  expect(document.querySelector('.question-card')).toBeNull()
  expect(Array.from(record.querySelectorAll('.question-answer'), a => a.querySelector('.question-ask')?.textContent)).toEqual(['표지 · 어떤 표지?','인쇄 · 무엇을 인쇄?','용지 · 어떤 용지?'])
  expect(Array.from(record.querySelectorAll('.question-pick b'), b => b.textContent)).toEqual(['빨강','표지.png','지도','목차','모조지'])
  expect(record.textContent).not.toMatch(/파랑|초록|아트지/)
  await open(conversation({status:'asking', pending:{...pending, summary:'표지', questions:questions.slice(0,1)}}))
  const single = await element('.question-card')
  expect(single.querySelector('h3')?.textContent?.trim()).toBe('표지')
  expect(single.textContent).not.toMatch(/이전|다음/)
  // A picture given as the answer shows while it is on its way, and the answer goes only with it.
  let arrive = () => {}
  reply('/api/conversations/spring/asks/print/files', () => new Promise<Response>(resolve => { arrive = () => resolve(Response.json({name:'표지.png', stored:'cover.png'})) }))
  const given = new DataTransfer(), chooser = single.querySelector<HTMLInputElement>('input[type=file]')!
  given.items.add(new File(['표지'],'표지.png',{type:'image/png'}))
  chooser.files = given.files
  chooser.dispatchEvent(new Event('change',{bubbles:true}))
  await element('.question-card img[alt="표지.png"]')
  expect((await button('보내기')).disabled).toBe(true)
  arrive()
  await vi.waitFor(async () => expect((await button('보내기')).disabled).toBe(false))
  ;(await button('보내기')).click()
  await vi.waitFor(() => expect(post).toHaveBeenCalledTimes(2))
  expect(JSON.parse(String(post.mock.calls[1][0].body))).toEqual({decision:'answer',answers:{'어떤 표지?':[]},files:{'어떤 표지?':[{name:'표지.png',stored:'cover.png'}]}})
})

it('미리보기가 있는 질문은 가리킨 선택지의 미리보기를 패널에 그대로 보이고, 닫은 뒤에는 눈 단추로 연다', async () => {
  const art = (name: string) => `┌────────┐\n│  ${name}   a  b │\n└────────┘`
  const questions = [
    {header:'배치', question:'어떤 배치?', multiSelect:true, options:[{label:'위', description:'위쪽', preview:art('위')},
      {label:'아래', description:'아래쪽', preview:art('아래')}, {label:'없음', description:'그림 없음'}]},
    {header:'색', question:'어떤 색?', options:[{label:'파랑', description:'푸른색'}, {label:'초록', description:'초록색'}]},
    {header:'폭', question:'어떤 폭?', options:[{label:'좁게', description:'360', preview:art('좁게')}, {label:'넓게', description:'760', preview:art('넓게')}]},
  ]
  const pending = {id:'layout', kind:'question' as const, tool:'ask_human', summary:'배치 · 색 · 폭', questions, rule:null, action:'', target:''}
  const ask: Item = {id:1, kind:'question', recorded_at:stamp, data:pending}
  const post = vi.fn((_options: RequestInit) => Response.json({ok:true}))
  reply('/api/conversations/spring/asks/layout', post)
  const shows = async (label: string) => {
    const pre = await element('aside:not([inert]) pre', art(label))
    expect(pre.textContent).toBe(art(label))
    expect(pre.closest('aside')?.querySelector('.otab.on')?.textContent).toBe(label)
  }
  const closed = async () => {
    await element('aside[inert]')
    expect(document.querySelector('aside:not([inert])')).toBeNull()
  }
  await open(conversation({items:[ask], status:'asking', pending}))
  const card = await element('.question-card')
  await shows('위')
  expect(card.textContent).not.toContain('┌')
  const entries = history.length
  ;(await button('아래 미리보기')).click()
  await shows('아래')
  expect(history.length).toBe(entries)
  const up = await element('.question-choice','위쪽')
  const down = await element('.question-choice','아래쪽')
  const plain = await element('.question-choice','그림 없음')
  up.dispatchEvent(new MouseEvent('mouseover',{bubbles:true}))
  await shows('위')
  up.dispatchEvent(new MouseEvent('mouseout',{bubbles:true,relatedTarget:down}))
  down.dispatchEvent(new MouseEvent('mouseover',{bubbles:true,relatedTarget:up}))
  await shows('아래')
  down.dispatchEvent(new MouseEvent('mouseout',{bubbles:true,relatedTarget:plain}))
  plain.dispatchEvent(new MouseEvent('mouseover',{bubbles:true,relatedTarget:down}))
  plain.click()
  await element('.question-choice[aria-pressed=true]','그림 없음')
  await shows('아래')
  ;(await button('다음')).click()
  await element('.question-card h3','2/3')
  await closed()
  ;(await button('패널 열기')).click()
  await element('aside:not([inert])')
  ;(await element('aside button[aria-label="패널 닫기"]')).click()
  await closed()
  ;(await element('.question-choice','파랑')).click()
  await element('.question-card h3','3/3')
  await closed()
  ;(await button('좁게 미리보기')).click()
  await shows('좁게')
  const wide = await element('.question-choice','넓게')
  wide.focus()
  await shows('넓게')
  wide.click()
  await element('.question-choice[aria-pressed=true]','넓게')
  ;(await button('이전')).click()
  await element('.question-card h3','2/3')
  await closed()
  ;(await button('다음')).click()
  await element('.question-card h3','3/3')
  await shows('넓게')
  ;(await element('aside button[aria-label="패널 닫기"]')).click()
  await closed()
  ;(await button('이전')).click()
  await element('.question-card h3','2/3')
  ;(await button('다음')).click()
  await element('.question-card h3','3/3')
  await closed()
  ;(await button('좁게 미리보기')).click()
  await shows('좁게')
  ;(await button('보내기')).click()
  await vi.waitFor(() => expect(post).toHaveBeenCalledOnce())
  expect(JSON.parse(String(post.mock.calls[0][0].body))).toEqual({decision:'answer',answers:{'어떤 배치?':['없음'],'어떤 색?':['파랑'],'어떤 폭?':['넓게']}})
  conversation({items:[ask, {id:2, kind:'question', recorded_at:stamp, data:{id:'layout',decision:'answer',answers:{}}}]})
  sendEvent('question', {conversation:'spring',role:'answer'})
  await element('.question-line')
  await closed()

  conversation({id:'autumn', title:'Autumn harvest'})
  conversation({items:[ask], status:'asking', pending})
  await open('/c/spring')
  await shows('위')
  ;(await element('.question-choice','아래쪽')).click()
  ;(await button('다음')).click()
  await element('.question-card h3','2/3')
  ;(await element('nav button','Autumn harvest')).click()
  await element('main h1','Autumn harvest')
  ;(await element('nav button','Spring planting')).click()
  await element('.question-card h3','1/3')
  await closed()
  ;(await button('위 미리보기')).click()
  await shows('위')

  setWidth(400)
  await open(conversation({items:[ask], status:'asking', pending}))
  await element('.question-card')
  expect(document.querySelector('aside:not([inert])')).toBeNull()
  ;(await button('아래 미리보기')).click()
  await element('aside.sheet:not([inert]) pre', art('아래'))
})

it('새 대화에서 전체 권한을 고르면 그 대화를 만들 때 적용한다', async () => {
  const model = {provider:'openai', model:'fixture', effort:'medium',service_tier:'priority'}
  reply('/api/models/used', {models:[{...model,used:true,context_window:100000,efforts:['medium']}], problems:{}})
  reply('/api/conversations/defaults', {mode:'auto',model})
  reply('/api/projects/branch', {project:'/notes', branch:''})
  reply('/api/projects/branch?repo=%2Fwork', {project:'/work', branch:''})
  let kept = {input:{text:'', files:[], comments:[]}, start:undefined as {mode:string} | undefined}
  reply('/api/drafts', (req:RequestInit) => {
    if (req.method === 'PUT') kept = {...kept, ...JSON.parse(String(req.body))}
    return Response.json({...kept, stash:[]})
  })
  reply('/api/folders', {path:'/', parent:'', folders:[{name:'notes', path:'/notes'}]})
  const create = vi.fn((req:RequestInit) => {
    if (req.method !== 'POST') return Response.json([])
    conversation({mode:'full', project:'/notes'})
    return Response.json({id:'spring'})
  })
  reply('/api/conversations', create)
  await open('/')
  await button('권한 모드: 자동')
  // The mode of the project is kept with the words as none that was picked, or it would outlast a change of the project's.
  const input = await element('textarea[aria-label="메시지"]') as HTMLTextAreaElement
  write(input, '파일을')
  await vi.waitFor(() => expect(kept).toMatchObject({input:{text:'파일을'}, start:{mode:''}}), {timeout:2000})
  const modes = await choices('권한 모드')
  expect(modes.map(row => row.textContent)).toEqual(['계획','묻기','자동','전체 권한'])
  expect(modes.at(-1)!.title).toContain('격리 없이 사용자 권한으로 실행')
  // A typed or pasted path can be opened as it stands; outside the Windows app the folder list opens in the same window.
  reply('/api/folders?path=%2Fwork', {path:'/work', parent:'/', folders:[]})
  ;(await element('button.ctx')).click()
  write(await element('[role=combobox][aria-label="프로젝트 찾기"]') as HTMLInputElement, ' /work ')
  ;(await element('[role=option]', '/work 열기')).click()
  await element('button.ctx b','work')
  ;(await element('button.ctx')).click()
  ;(await element('[role=option]', '다른 폴더 열기…')).click()
  ;(await button('notes 고르기')).click()
  await element('button.ctx b','notes')
  modes.at(-1)!.click()
  await button('권한 모드: 전체 권한')
  // A folder inside the project is the same project, so the mode that was picked for it stays.
  reply('/api/folders?path=%2Fnotes%2Fdeep', {path:'/notes/deep', parent:'/notes', folders:[]})
  ;(await element('button.ctx')).click()
  write(await element('[role=combobox][aria-label="프로젝트 찾기"]') as HTMLInputElement, '/notes/deep')
  ;(await element('[role=option]', '/notes/deep 열기')).click()
  await vi.waitFor(() => expect(document.querySelector('[role=combobox][aria-label="프로젝트 찾기"]')).toBeNull())
  await button('권한 모드: 전체 권한')
  write(input, '파일을 확인해 줘')
  const send = await button('보내기')
  expect(send.getAttribute('aria-label')).toBe('보내기')
  expect(send.title).toBe('보내기 · Enter')
  send.click()
  await vi.waitFor(() => expect(location.pathname).toBe('/c/spring'))
  const posted = create.mock.calls.find(([req]) => req.method === 'POST')?.[0].body
  expect(JSON.parse(String(posted))).toMatchObject({mode:'full', project:'/notes', model, text:'파일을 확인해 줘'})
})

it('프로젝트 없이 새 대화를 시작하고, Windows 앱에서는 시스템 폴더 선택 창으로 프로젝트를 고른다', async () => {
  const model = {provider:'openai', model:'fixture', effort:'medium'}
  reply('/api/models/used', {models:[{...model,used:true,context_window:100000,efforts:['medium']}], problems:{}})
  reply('/api/conversations/defaults', {mode:'auto',model})
  reply('/api/projects', [])
  reply('/api/projects/branch', {project:'c:\\work\\book', branch:'main'})
  const create = vi.fn((req:RequestInit) => {
    if (req.method !== 'POST') return Response.json([])
    conversation({project:'/profile/theora-playground/1', playground:true})
    return Response.json({id:'spring'})
  })
  reply('/api/conversations', create)
  const sent: string[] = []
  const original = window.chrome
  try {
    await open('/')
    // With no project yet, a new conversation starts without one.
    const ctx = await element('button.ctx','플레이그라운드')
    window.chrome = {...original, webview:{postMessage: message => sent.push(message)}}
    window.theoraDesktop = {quit:false, startup:false, repairing:'', helper:'', hotkey: '', connectionError:''}
    window.dispatchEvent(new Event('theora-desktop'))
    ctx.click()
    ;(await element('[role=option]', '다른 폴더 열기…')).click()
    await vi.waitFor(() => expect(sent).toContain('pick-folder '))
    expect(document.querySelector('.folders')).toBeNull()
    window.dispatchEvent(new CustomEvent('theora-folder', {detail:{path:'C:\\work\\book'}}))
    await element('button.ctx b','book')
    ;(await element('button.ctx')).click()
    ;(await element('[role=option]', '프로젝트 없이 이 대화만의 빈 폴더에서 시작')).click()
    await element('button.ctx b','플레이그라운드')
    const input = await element('textarea[aria-label="메시지"]') as HTMLTextAreaElement
    Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, 'value')!.set!.call(input, '실험해 보자')
    input.dispatchEvent(new Event('input', {bubbles:true}))
    // Nothing is sent before the box shows the mode that would go with it.
    await button('권한 모드: 자동')
    ;(await button('보내기')).click()
    await vi.waitFor(() => expect(location.pathname).toBe('/c/spring'))
    const posted = create.mock.calls.find(([req]) => req.method === 'POST')?.[0].body
    expect(JSON.parse(String(posted))).toMatchObject({project:'', mode:'auto', text:'실험해 보자'})
    await element('.crumb','플레이그라운드')
  } finally {
    window.chrome = original
    delete window.theoraDesktop
    window.dispatchEvent(new Event('theora-desktop'))
  }
})

it('MCP 호출을 한 번 허용하고 권한 설정과 서버 연결 시험에서 오류와 재시도 결과를 확인한다', async () => {
  await open(conversation({status:'asking', pending:{id:'lookup',kind:'permission',action:'mcp',tool:'mcp__desk__lookup',target:'desk/lookup',name:'MCP desk/lookup',rule:null,summary:''}}))
  const card = await element('section[aria-labelledby]', 'desk/lookup')
  expect(card.textContent).toContain('이번만 허용')
  expect(card.textContent).not.toContain('이 대화 동안')
  const rules: unknown[] = [], saved: unknown[] = []
  reply('/api/permissions', (req: RequestInit) => {
    if (req.method === 'POST') { saved.push(JSON.parse(String(req.body))); rules.push(saved.at(-1)) }
    return Response.json({rules, invalid:[
      {entry:1,raw:{action:'mcp',target:'desk',effect:'allow'},reason:'MCP는 거부 규칙만 저장할 수 있습니다'},
      {entry:2,raw:{action:'write',target:'**',effect:'allow'},reason:'쓰기 허용은 저장할 수 없습니다'},
    ]})
  })
  let on = false
  const linked: unknown[] = []
  reply('/api/desk', (req: RequestInit) => {
    if (req.method === 'PUT') { linked.push(JSON.parse(String(req.body))); on = true }
    return Response.json({works:true, desktop:'GNOME', on, ...on && {why:'로그아웃했다가 다시 로그인한다'}})
  })
  await openSection('권한')
  await element('li','MCP는 거부 규칙만')
  const link = await element('.s-group','GNOME 연결')
  expect(link.textContent).toContain('GNOME 확장 프로그램')
  link.querySelector('input')!.click()
  await element('.s-group [role=status]','로그아웃했다가')
  expect(linked).toEqual([{on:true}])
  await element('li','쓰기 허용은')
  expect(document.querySelector('.set-pane form')).toBeNull()
  const add = await button('규칙 추가')
  add.focus()
  add.click()
  const dialog = await element('.s-dialog','규칙 추가')
  await vi.waitFor(() => expect(document.activeElement).toBe(dialog.querySelector('input')))
  const choices = (group: string) => Array.from(dialog.querySelectorAll(`[aria-label="${group}"] button`), b => b.textContent)
  expect(choices('동작')).toEqual(['파일 읽기','파일 쓰기','웹','MCP','PC의 앱','Theora'])
  const pick = (group: string, name: string) => Array.from(dialog.querySelectorAll<HTMLButtonElement>(`[aria-label="${group}"] button`)).find(b => b.textContent === name)!.click()
  pick('동작', 'MCP')
  await vi.waitFor(() => expect(choices('결과')).toEqual(['거부']))
  pick('동작', '웹')
  await vi.waitFor(() => expect(choices('결과')).toEqual(['허용','묻기','거부']))
  pick('결과', '허용')
  const target = dialog.querySelector('input')!
  Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(target, ' github.com ')
  target.dispatchEvent(new Event('input', {bubbles: true}))
  ;(await button('추가')).click()
  await vi.waitFor(() => expect(saved).toEqual([{action:'web', target:'github.com', effect:'allow', project:''}]))
  await vi.waitFor(() => expect(document.querySelector('.s-dialog')).toBeNull())
  await vi.waitFor(() => expect(document.activeElement).toBe(add))
  const row = await element('.set-dlg section[aria-label="내가 만든 규칙"] tr','github.com')
  expect(row.textContent).toContain('허용')

  const warning = '샌드박스 정리 중입니다. 잠시 뒤에 다시 시도하세요.'
  const desk = {name:'desk',on:true,command:['node','desk.cjs'],state:'idle'}
  const remote = {name:'remote',on:true,url:'https://example.test/mcp',state:'login'}
  reply('/api/health',{cleaning:true})
  const available = ['list_pull_requests','create_pull_request','merge_pull_request','create_issue'].map(name => ({name,description:''}))
  const git = {name:'github',on:true,state:'ok',github:'github.com',url:'https://api.githubcopilot.com/mcp/',available,offers:available.slice(0,1),tools:['list_pull_requests']}
  const readOnly = {...git, name:'reviews', read_only:true, available:git.offers}
  reply('/api/mcp',() => Response.json({servers:[desk,remote,git,readOnly]}))
  reply('/api/mcp/test',() => Response.json({error:warning},{status:409}))
  reply('/api/skills',{skills:[],plugins:[],size:0,dir:'',ready:[]})
  await open('/settings/tools')
  ;(await button('desk 아직 연결하지 않음')).click()
  ;(await button('다시 연결')).click()
  await visible('.mdlg [role=alert]',warning)
  reply('/api/health',{cleaning:false})
  sendEvent('settings',{})
  reply('/api/mcp/test',() => {
    desk.state = 'ok'
    return Response.json({state:'ok',tools:[]})
  })
  ;(await button('다시 연결')).click()
  await visible('.mrow','연결됨 · 도구 0개')
  expect(document.body.textContent).not.toContain(warning)
  ;(await button('닫기')).click()

  ;(await button('reviews 연결됨 · 도구 1개')).click()
  await visible('.mseen', 'GitHub 연결이 읽기 전용입니다')
  ;(await button('닫기')).click()
  ;(await button('github 연결됨 · 도구 1개')).click()
  await visible('.mseen','서버 도구 4개 · 대화에 선택한 도구 1개')
  await visible('.mseen','제공하지 않는 PR 도구: update_pull_request')
  await visible('.mseen','대화에 선택하지 않은 PR 도구: create_pull_request, merge_pull_request')
  ;(await button('대화 도구 고르기')).click()
  ;(await button('PR 변경 도구 선택')).click()
  reply('/api/mcp/test', {state:'ok',tools:available})
  ;(await button('연결 시험')).click()
  await visible('.mdlg .trow button:not(:disabled)', '연결 시험')
  await visible('.trow','고른 3')
  const save = vi.fn((_req: RequestInit) => Response.json({}))
  reply('/api/mcp/github',save)
  const saveTools = async () => {
    const submit = await visible('.mdlg footer .primary','저장') as HTMLButtonElement
    await vi.waitFor(() => expect(submit.disabled).toBe(false))
    submit.click()
    await vi.waitFor(() => expect(document.querySelector('.mdlg footer .primary')).toBeNull())
  }
  await saveTools()
  await vi.waitFor(() => expect(save).toHaveBeenCalledOnce())
  expect(JSON.parse(String(save.mock.calls[0][0].body)).tools).toEqual(['list_pull_requests','create_pull_request','merge_pull_request'])
  ;(await button('github 고치기')).click()
  const all = await element('.mall input')
  all.click()
  await visible('.trow','고른 4')
  all.click()
  await visible('.trow','고른 0')
  await saveTools()
  expect(save).toHaveBeenCalledTimes(2)
  expect(JSON.parse(String(save.mock.calls[1][0].body)).tools).toEqual([])

  vi.spyOn(window,'open').mockReturnValue(null)
  ;(await button('remote 로그인 필요')).click()
  for (const [action,state] of [['로그인','logging'],['로그인 취소','login']]) {
    const reason = action + ' 요청 실패'
    reply('/api/mcp/remote/login',() => Response.json({error:reason},{status:500}))
    ;(await button(action)).click()
    await visible('.mdlg [role=alert]',reason)
    reply('/api/mcp/remote/login',() => {
      remote.state = state
      return Response.json({})
    })
    ;(await button(action)).click()
    await button(state === 'logging' ? '로그인 취소' : '로그인')
    expect(document.body.textContent).not.toContain(reason)
  }
})

it('스킬 설정은 설치된 스킬과 플러그인을 보이고, 둘 다 끄며, 다른 도구의 스킬을 골라 복사해 온다', async () => {
  let list = {skills: [{name: 'pdf', on: true, description: 'Fill PDF forms.', path: '/home/skills/pdf/SKILL.md'}],
    plugins: [{name: 'kit', description: 'Review helpers', dir: '/home/plugins/kit', on: true, skills: [{name: 'review', description: 'Review.', path: ''}], rules: ['/home/plugins/kit/rules/a.md'], start_hooks: ['echo hi'], unused: ['훅 PostToolUse']}]}
  const writes: {path: string; method?: string; body?: unknown}[] = []
  reply('/api/skills', (req: RequestInit) => {
    if (req.method === 'POST') {
      const body = JSON.parse(String(req.body))
      writes.push({path: '/api/skills', method: 'POST', body})
      list = {...list, skills: [...list.skills, {name: 'notes', on: true, description: 'Notes.', path: ''}]}
      return Response.json({kind: 'skill', name: 'notes', skipped: ['link']})
    }
    return Response.json(list)
  })
  reply('/api/plugins/kit', (req: RequestInit) => {
    writes.push({path: '/api/plugins/kit', method: req.method, body: JSON.parse(String(req.body))})
    list = {...list, plugins: list.plugins.map(p => ({...p, on: false}))}
    return Response.json({ok: true})
  })
  reply('/api/skills/pdf', (req: RequestInit) => {
    writes.push({path: '/api/skills/pdf', method: req.method, body: JSON.parse(String(req.body))})
    return Response.json({ok: true})
  })
  reply('/api/skills/external', {items: [
    {harness: 'Claude Code', kind: 'skill', name: 'notes', path: '/p/.claude/skills/notes', description: 'Notes.'},
    {harness: 'Codex', kind: 'skill', name: 'NOTES', path: '/p/.agents/skills/notes'},
    {harness: 'Codex', kind: 'skill', name: 'review', path: '/p/.agents/skills/review'}]})
  reply('/api/mcp', {servers: []})
  await open('/')
  await openSection('MCP와 스킬')
  await element('.kparts', '스킬 1: review · 규칙 1 · 시작 훅 1 · Theora가 쓰지 않음: 훅 PostToolUse')
  expect(document.querySelector('section[aria-label="스킬과 플러그인"] p')).toBeNull()
  ;(await button('kit 끄기')).click()
  await vi.waitFor(() => expect(writes).toEqual([{path: '/api/plugins/kit', method: 'PUT', body: {on: false}}]))
  await button('kit 켜기')
  ;(await button('pdf 끄기')).click()
  await vi.waitFor(() => expect(writes[1]).toEqual({path: '/api/skills/pdf', method: 'PUT', body: {on: false}}))
  ;(await button('가져오기')).click()
  await element('.skill-choice', 'NOTES')
  const boxes = [...document.querySelectorAll<HTMLInputElement>('.import-list input')]
  expect(boxes.map(b => b.checked)).toEqual(Array(5).fill(false))
  const [, first, codex, second, other] = boxes
  codex.click()
  await vi.waitFor(() => expect([codex.checked, second.checked, other.checked]).toEqual([true, true, true]))
  codex.click()
  await vi.waitFor(() => expect(boxes.every(b => !b.checked)).toBe(true))
  second.click()
  const importButton = await button('가져오기 1')
  expect([first.checked, second.checked, codex.indeterminate]).toEqual([true, true, true])
  importButton.click()
  await element('.banner', 'notes: 링크는 복사하지 않음 · link')
  expect(writes.slice(2)).toEqual([{path: '/api/skills', method: 'POST', body: {source: '/p/.claude/skills/notes'}}])
  await element('.krow', 'Notes.')
})

it('폴더 권한 알림에서 승인과 처리 중 상태를 보이고 하위 실패 뒤 다시 시도한다', async () => {
  let finish!: (r: Response) => void
  const pending = new Promise<Response>(resolve => {finish = resolve})
  reply('/api/sandbox/grants/folder', () => pending)
  await open(conversation({items:[{id: 1, kind: 'notice', text: '권한 변경 권리가 없음', recorded_at: stamp, grants: [{ticket:'folder', path:'X:\\shared', tree:false},{ticket:'repo', path:'X:\\repo', tree:true}]}]}))
  await visible('.notice code', 'X:\\repo')
  await visible('.notice', '권한 목록을 바꿀 권리를 줍니다.')
  await visible('.notice', '관리자 승인이 필요합니다.')
  const desktop = {quit:false, startup:false, repairing:'', hotkey: '', connectionError:'', helper:''}
  try {
    window.theoraDesktop = {...desktop, helperError:'설치 프로그램을 다시 실행하세요'}
    window.dispatchEvent(new Event('theora-desktop'))
    await visible('.notice [role=alert]', '설치 프로그램을 다시 실행하세요')
    expect(document.querySelector('.notice')?.textContent).not.toContain('승인 창에서')
    window.theoraDesktop = {...desktop, helper:'C:\\Program Files\\Theora\\theora-admin.exe'}
    window.dispatchEvent(new Event('theora-desktop'))
    await visible('.notice', '승인 창에서 C:\\Program Files\\Theora\\theora-admin.exe')
  } finally {
    delete window.theoraDesktop
    window.dispatchEvent(new Event('theora-desktop'))
  }
  await button('X:\\repo 이 폴더와 권한을 상속받는 하위 항목에 권한 변경 권리 주기')
  ;(await button('X:\\shared 이 폴더 하나에만 권한 변경 권리 주기')).click()
  await element('.notice', '권한을 바꾸는 중 · PC에서 관리자 승인이 필요합니다')
  finish(Response.json({ok: true}))
  await element('.notice', '권리를 줌')
  setWidth(400)
  const problem = 'X:\\repo 하위 일부에 권리를 주지 못했습니다. 셸 명령을 다시 실행하면 남은 항목을 알립니다.'
  const tree = 'X:\\repo 이 폴더와 권한을 상속받는 하위 항목에 권한 변경 권리 주기'
  reply('/api/sandbox/grants/repo', () => Response.json({error:problem}, {status:400}))
  ;(await button(tree)).click()
  await visible('.notice [role=alert]', problem)
  reply('/api/sandbox/grants/repo', {ok:true})
  ;(await button(tree)).click()
  await vi.waitFor(() => {
    expect(document.querySelector('.notice [role=alert]')).toBeNull()
    expect(document.querySelectorAll('.notice .grant-action')).toHaveLength(0)
  })
})

it('시작 정리에서 실패한 폴더마다 승인 단추를 보이고 처리한 요청은 다시 표시하지 않는다', async () => {
  const first = {path:'/projects/first', ticket:'one', tree:false}
  const second = {path:'/projects/second', ticket:'two', tree:true}
  const path = conversation()
  reply('/api/health', {cleanup_error:'권한 변경 필요', grants:[first, second]})
  const grant = vi.fn(() => {
    reply('/api/health', {cleanup_error:'권한 변경 필요', grants:[first]})
    return Response.json({ok:true})
  })
  reply('/api/sandbox/grants/two', grant)
  await open(path)
  await button(first.path+' 이 폴더 하나에만 권한 변경 권리 주기')
  ;(await button(second.path+' 이 폴더와 권한을 상속받는 하위 항목에 권한 변경 권리 주기')).click()
  await vi.waitFor(() => expect(grant).toHaveBeenCalledOnce())
  sendEvent('settings',{})
  await vi.waitFor(() => expect(document.querySelectorAll('.cleanup-grant')).toHaveLength(1))
  await open(path)
  await button(first.path+' 이 폴더 하나에만 권한 변경 권리 주기')
  expect(document.querySelectorAll('.cleanup-grant')).toHaveLength(1)
  reply('/api/health', {ok:true})
  sendEvent('settings',{})
  await vi.waitFor(() => expect(document.querySelector('.cleanup-grant')).toBeNull())
})

it('대화를 한 번 읽지 못해도 로그인 확인 뒤 같은 창에서 최신 답을 표시한다', async () => {
  await open(conversation({}))
  const path = '/api/conversations/spring?refresh=1'
  let checks = 0
  reply('/api/health', () => { checks++; return Response.json({ok:true}) })
  const latest = await (await fetch('/api/conversations/spring')).json()
  reply(path, () => {
    reply(path, {...latest, stream:[{text:'이어지는 답변',at:stamp}]})
    return Response.json({error:'QR 로그인'}, {status:401})
  })
  sendEvent('list',{conversation:'spring'})
  await visible('main p', '이어지는 답변')
  expect(checks).toBeLessThanOrEqual(1)
  expect(document.querySelector('.login-required')).toBeNull()
})

it('복귀 중 함께 거절된 조회는 한 번만 확인하고 통신 장애 때는 로그인 대신 다시 확인한다', async () => {
  await open(conversation({}))
  const denied = () => Response.json({error:'QR 로그인'}, {status:401})
  let checks = 0
  reply('/api/health', () => { checks++; throw new TypeError('offline') })
  reply('/api/unsent', denied)
  reply('/api/conversations', denied)
  sendEvent('list', {})
  await visible('.login-required', '연결 실패')
  expect(document.body.textContent).not.toContain('QR 로그인')
  expect(checks).toBe(1)
  reply('/api/health', {ok:true})
  reply('/api/unsent', [])
  reply('/api/conversations', [])
  conversation({stream:[{text:'연결이 돌아왔다',at:stamp}]})
  ;(await button('다시 확인')).click()
  await visible('main p', '연결이 돌아왔다')
  expect(document.querySelector('.login-required')).toBeNull()
})

it('접속이 만료되면 서버가 보낸 기기별 로그인 안내를 표시한다', async () => {
  await open(conversation({items:[]}))
  const message = '시험 콘솔의 새 주소를 받으세요. 폰용 코드도 새로 발급됩니다.'
  reply('/api/health', () => Response.json({error:message}, {status:401}))
  sendEvent('settings', {})
  await visible('.login-required [role="alert"]', message)
  reply('/api/health',{ok:true})
  ;(await button('다시 확인')).click()
  await vi.waitFor(() => expect(document.querySelector('.login-required')).toBeNull())
  conversation({stream:[{text:'새 소식',at:stamp}]})
  sendEvent('list',{conversation:'spring'})
  await visible('main p','새 소식')
})

it('폰에서 업데이트를 시작하고, 앱이 꺼진 동안 다시 연결을 시도하다가 새 버전의 화면을 불러온다', async () => {
  const known = {own:'0.8.0', latest:'0.9.0', newer:true, percent:0}, asked: string[] = []
  const reload = vi.spyOn(location, 'reload').mockImplementation(() => {})
  setWidth(390)
  await open('/')
  reply('/api/update', (options: RequestInit) => { asked.push(JSON.parse(String(options.body)).ask); return Response.json({ok:true}) })
  expect(document.body.textContent).not.toContain('업데이트')
  sendEvent('update', known)
  await visible('.banner', '업데이트가 가능합니다')
  ;(await button('업데이트')).click()
  sendEvent('update', {...known, step:'load', percent:40})
  await visible('.banner', '40%')
  sendEvent('update', {...known, step:'ask', work:[{kind:'task', title:'T-7 표지 고치기'}]})
  await visible('[role=alertdialog] li', 'T-7 표지 고치기')
  ;(await button('멈추고 업데이트')).click()
  expect(asked).toEqual(['load', 'start'])

  // Nobody at the PC could approve it, so the app stays.
  sendEvent('update', {...known, step:'start'})
  await visible('.banner', '연결이 끊겼다가 다시 이어집니다')
  sendEvent('update', {...known, error:'관리자 승인이 필요합니다'})
  await visible('.banner.err', '관리자 승인이 필요합니다')
  expect(reload).not.toHaveBeenCalled()

  let tries = 0
  vi.useFakeTimers({toFake:['setTimeout', 'clearTimeout']})
  try {
    sendEvent('update', {...known, step:'start'})
    await visible('.banner', '연결이 끊겼다가 다시 이어집니다')
    reply('/api/health', () => { tries++; return new Response('Bad Gateway', {status:502}) })
    const back = endEvents()
    await vi.advanceTimersByTimeAsync(2900)
    expect(tries).toBe(1)
    expect(back()).toBe(false)
    await vi.advanceTimersByTimeAsync(200)
    expect(back()).toBe(true)
    reply('/api/health', {ok:true})
    sendEvent('update', null)
    await visible('.banner', '연결이 끊겼다가 다시 이어집니다')
    await vi.advanceTimersByTimeAsync(5 * 60_000)
    await visible('.banner.err', 'PC를 확인하세요')
  } finally { vi.useRealTimers() }
  sendEvent('update', {own:'0.9.0', latest:'0.9.0', percent:0})
  expect(reload).toHaveBeenCalledOnce()
})

it('폰의 설정에 업데이트가 보이고, 다른 곳에서 새 버전으로 바뀌면 화면을 바꾸지 않고 단추로 알린다', async () => {
  const reload = vi.spyOn(location, 'reload').mockImplementation(() => {})
  setWidth(390)
  await open('/settings/app')
  expect(document.querySelector('[data-setting=update]')).toBeNull()
  sendEvent('update', {own:'0.8.0', latest:'0.8.0', percent:0})
  await visible('[data-setting=update]', '지금 버전 0.8.0 · 최신 버전입니다')
  await open('/')
  sendEvent('update', {own:'0.8.0', latest:'0.9.0', newer:true, percent:0})
  await visible('.banner', '업데이트가 가능합니다')
  sendEvent('update', {own:'0.9.0', latest:'0.9.0', percent:0})
  const refresh = await button('화면 새로 고침')
  expect(reload).not.toHaveBeenCalled()
  refresh.click()
  expect(reload).toHaveBeenCalledOnce()

  // Words the server could not keep would be lost with the page.
  reload.mockClear()
  await open('/')
  reply('/api/drafts', () => Response.json({error:'저장 실패'}, {status:500}))
  write(await element('.cbox textarea') as HTMLTextAreaElement, '아직 저장되지 않은 글')
  sendEvent('update', {own:'0.8.0', latest:'0.9.0', newer:true, step:'start', percent:0})
  await visible('.banner', '연결이 끊겼다가 다시 이어집니다')
  sendEvent('update', {own:'0.9.0', latest:'0.9.0', percent:0})
  await button('화면 새로 고침')
  expect(reload).not.toHaveBeenCalled()
})

it('업데이트는 설정을 열 때 확인하고 단추를 눌러야 시작하며, 하던 일이 있으면 무엇인지 보이고 묻는다', async () => {
  const app = {quit:false, startup:false, repairing:'', helper:'', hotkey: '', connectionError:''}
  const known = {own:'0.3.1', latest:'0.4.0', newer:true, percent:0}
  const sent: string[] = [], original = window.chrome
  const show = (update?: Partial<NonNullable<NonNullable<typeof window.theoraDesktop>['update']>>) => {
    window.theoraDesktop = {...app, update: {...known, ...update}}
    window.dispatchEvent(new Event('theora-desktop'))
  }
  try {
    await open('/')
    window.chrome = {...original, webview:{postMessage: message => sent.push(message)}}
    show()
    await visible('.banner', '업데이트가 가능합니다')
    const asked = () => sent.filter(message => message.startsWith('update '))
    expect(asked()).toEqual([])
    ;(await button('업데이트')).click()
    expect(asked()).toEqual(['update load'])
    show({step:'load', percent:40})
    await visible('.banner', '40%')

    show({step:'ask', work:[{kind:'task', title:'T-7 표지 고치기', line:'회차 2'}, {kind:'shell', title:'지도 그리기', line:'node'}]})
    const question = await visible('[role=alertdialog]', '하던 일을 멈추고 업데이트할까요?')
    expect(Array.from(question.querySelectorAll('li')).map(li => li.textContent)).toEqual(['Task · T-7 표지 고치기회차 2', '터미널 · 지도 그리기node'])
    ;(await button('취소')).click()
    expect(asked()).toEqual(['update load', 'update cancel'])
    ;(await button('멈추고 업데이트')).click()
    // Nothing else goes with it: the app would take the question back and not start.
    expect(asked()).toEqual(['update load', 'update cancel', 'update start'])

    // One that does not open the data here is only told of.
    show({barred:true})
    await visible('.banner', '지금 자료를 그대로 읽지 못해')
    expect(Array.from(document.querySelectorAll('button')).some(b => b.textContent === '업데이트')).toBe(false)

    sent.length = 0
    await open('/settings/screen')
    await vi.waitFor(() => expect(asked()).toEqual(['update check']))
    show({step:'check'})
    await open('/settings/app')
    const line = await visible('[data-setting=update]', '지금 버전 0.3.1 · 업데이트 확인 중…')
    sent.length = 0
    ;(Array.from(line.querySelectorAll('button')).find(b => b.textContent === '업데이트')!).click()
    expect(asked()).toEqual(['update load'])
  } finally {
    window.chrome = original
    delete window.theoraDesktop
    window.dispatchEvent(new Event('theora-desktop'))
  }
})
