import { expect, it, vi } from 'vitest'
import type { Item, Pending, ToolCall } from './conversation'
import { button, choices, ConsoleSocket, conversation, element, moveDownAndBack, open, press, reply, sendEvent, setWidth, stamp, task, taskDetails, usage, visible, write } from './console_fixture'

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
  let roles = {implementer:[base], reviewer:reviewers, orchestrator:[base], reader:[], assistant:[], judge:[]}
  const writes: typeof roles[] = []
  let readerProblem = ''
  reply('/api/settings/roles', (req: RequestInit) => {
    if (req.method === 'PUT') {
      roles = JSON.parse(String(req.body)).roles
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
    // The Codex CLI lists spring too; the role menu shows it once under OpenAI, connecting both ways.
    {provider:'codex-cli',model:'spring',used:true,transport:'cli',efforts:['low','high'],...openai},
  ]})
  let finishLookup!: (result:Response) => void
  const pendingJudge = new Promise<Response>(resolve => {finishLookup = resolve})
  const catalogs = vi.fn((req: RequestInit) => JSON.parse(String(req.body)).provider === 'typesafe' ? pendingJudge : Response.json({models}))
  reply('/api/models/refresh', catalogs)
  await open('/settings/models')
  await element('.set-dlg .model-group', '조율자')
  expect(document.querySelector('.set-dlg form, .set-dlg datalist, button[aria-label="대화 모델 추가"]')).toBeNull()
  expect(document.querySelector('[aria-label="구현자 1번째 우선 처리"]')).toBeNull()
  ;(await button('구현자 모델 추가')).click()
  const menu = await element('[role="menu"][aria-label="구현자 모델"]')
  expect(Array.from(menu.querySelectorAll('h5'),h => h.textContent)).toEqual(['OpenAI','custom:local','Coral'])
  expect(Array.from(menu.querySelectorAll('[role="menuitem"]'),b => b.firstChild!.textContent)).toEqual(['orchard','spring','quiet','open'])
  expect((await element('[role="menuitem"]','spring')).textContent).toContain('API·CLI')
  expect((await element('[role="menuitem"]','orchard') as HTMLButtonElement).disabled).toBe(true)
  ;(await element('[role="menuitem"]','spring')).click()
  await vi.waitFor(() => expect(writes[0]?.implementer).toEqual([base,target]))
  expect(document.querySelector('[role="menu"][aria-label="구현자 모델"]')).toBeNull()
  const fast = await button('구현자 2번째 우선 처리')
  expect(fast.getAttribute('aria-pressed')).toBe('false')
  fast.click()
  await vi.waitFor(() => expect(writes[1]?.implementer).toEqual([base,{...target,service_tier:'priority'}]))
  ;(await button('읽기 모델 추가')).click()
  ;(await element('[role="menu"][aria-label="읽기 모델"] [role="menuitem"]','open')).click()
  await vi.waitFor(() => expect(writes[2]?.reader).toEqual([{provider:'coral',model:'open',effort:'high'}]))
  const effort = await element('input[aria-label="읽기 1번째 effort"]') as HTMLInputElement
  Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(effort,'max')
  effort.dispatchEvent(new Event('input',{bubbles:true}))
  effort.dispatchEvent(new FocusEvent('focusout',{bubbles:true}))
  await vi.waitFor(() => expect(writes[3]?.reader).toEqual([{provider:'coral',model:'open',effort:'max'}]))
  ;(await element('section[aria-labelledby="role-reader"] .model-pick','open')).click()
  // Refresh the same row while its menu is open. Wait for the new settings to render.
  await element('[role="menu"][aria-label="읽기 모델"] [role="menuitem"]','quiet')
  readerProblem = '이 모델은 max를 지원하지 않음'
  sendEvent('settings',{})
  await element('section[aria-labelledby="role-reader"] .model-error',readerProblem)
  ;(await element('[role="menu"][aria-label="읽기 모델"] [role="menuitem"]','quiet')).click()
  await vi.waitFor(() => expect(writes[4]?.reader).toEqual([{provider:'custom:local',model:'quiet',effort:''}]))
  await element('section[aria-labelledby="role-reader"] .model-pick','quiet')
  expect(catalogs).not.toHaveBeenCalled()
  ;(await button('대화 대체 모델 추가')).click()
  ;(await element('[role="menu"][aria-label="대화 대체 모델"] [role="menuitem"]','quiet')).click()
  await vi.waitFor(() => expect(writes[5]?.assistant).toEqual([{provider:'custom:local',model:'quiet',effort:''}]))
  ;(await button('대화 대체 1번째 지우기')).click()
  await vi.waitFor(() => expect(writes[6]?.assistant).toEqual([]))
  writes.splice(0)
  const priority = {...target,service_tier:'priority'}
  roles = {...roles,implementer:[base,priority],reader:[]}
  const before = roles
  sendEvent('settings',{})
  await vi.waitFor(() => expect(document.querySelector('section[aria-labelledby="role-reader"] .model-pick')).toBeNull())
  ;(await button('orchard 컨텍스트 크기 지정')).click()
  const size = await element('dialog input[inputmode="numeric"]') as HTMLInputElement
  expect(size.closest('dialog')?.textContent).toContain('100,000')
  Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(size,'904,0_0 0')
  size.dispatchEvent(new Event('input',{bubbles:true}))
  ;(await button('저장')).click()
  const assigned = {...base,context_window:904000}
  await vi.waitFor(() => expect(writes[0]).toEqual({
    implementer:[assigned,priority], reviewer:[assigned,...reviewers.slice(1)], orchestrator:[assigned], reader:[], assistant:[], judge:[],
  }))
  await element('.set-dlg [title*="904,000"]','904k')
  ;(await button('orchard 컨텍스트 크기 지정')).click()
  ;(await button('provider 값으로')).click()
  await vi.waitFor(() => expect(writes[1]).toEqual(before))
  moveDownAndBack(await button('리뷰어 1번째 순서 변경'), row => row.querySelector('.model-pick b')!.textContent!)
  await vi.waitFor(() => expect(writes.slice(2).map(v => v.reviewer.findIndex(t => t.model === 'orchard'))).toEqual([1,2,1,0]))
  roles = {...roles,orchestrator:[]}
  sendEvent('settings',{})
  await element('.model-group','없으면 Task를 돌릴 수 없음')
  expect(document.body.textContent).not.toContain('새 대화의 기본값')
  ;(await button('판정 모델 추가')).click()
  await element('dialog [aria-label="TypeSafe (Jev)"] [role="status"]','모델 목록을 읽는 중…')
  finishLookup(Response.json({models:['jev-preview','jev-latest'].map(model => ({provider:'typesafe',model,efforts:null,service_tiers:null}))}))
  // A model shows without its hyphens; the full id stays in the title.
  expect((await element('dialog [role="option"]','jev preview')).title).toBe('jev-preview')
  ;(await element('dialog [role="option"]','jev latest')).click()
  ;(await button('추가')).click()
  await vi.waitFor(() => expect(writes.at(-1)?.judge).toEqual([{provider:'typesafe',model:'jev-latest',effort:''}]))
  reply('/api/settings/roles',(req:RequestInit) => req.method === 'PUT'
    ? Response.json({role:'reviewer',error:'리뷰어 · 중복 대상'},{status:400}) : Response.json({roles}))
  ;(await button('조율자 모델 추가')).click()
  ;(await element('[role="menuitem"]','spring')).click()
  const problem = await element('[aria-labelledby="role-reviewer"] [role="alert"]','리뷰어 · 중복 대상')
  expect(problem.textContent).toBe('리뷰어 · 중복 대상')
  expect(document.querySelector('[aria-labelledby="role-orchestrator"] [role="alert"]')).toBeNull()
})

it('좌하단 메뉴에서 남은 비율을 보고 계정 구역을 열어 순서를 바꾸고 API 키를 등록한 뒤 Esc로 닫는다', async () => {
  const providers = [{id:'claude-cli',name:'Claude Code',transport:'cli',multi_account:true,group:'anthropic',group_name:'Anthropic'},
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
  expect(document.querySelectorAll('[role="menuitem"]')).toHaveLength(8)
  await element('[role="menuitem"]','토큰 분석')
  expect(location.pathname).toBe('/')
  ;(await element('[role="menu"] [role="menuitem"]','계정')).click()
  await element('.set-dlg [role="img"][aria-label="5시간 29% 남음"]')
  expect(Array.from(document.querySelectorAll('.s-account time'),t => t.textContent)).toEqual(['지금 초기화','2일 0시간 뒤 초기화'])
  expect(location.pathname).toBe('/settings/accounts')
  expect(document.querySelector('[role="menu"]')).toBeNull()
  expect(document.querySelector('.set-dlg [aria-current="page"]')?.textContent).toBe('계정')
  // Claude Code and API key accounts are one company, so they show and reorder in one list.
  expect(Array.from(document.querySelectorAll('section.s-group[aria-label="Anthropic"] .s-account .account-name'),b => b.textContent))
    .toEqual(['anthropic','anthropic-2','anthropic-3','claude-cli'])
  await element('section.s-group[aria-label="Anthropic"] .s-account','Claude Code · 구독 한도')
  moveDownAndBack(await button('anthropic 순서 변경'),row => row.querySelector('.account-name')!.textContent!)
  await vi.waitFor(() => expect(order).toHaveBeenCalledTimes(4))
  expect(order.mock.calls.map(([req]) => JSON.parse(String(req.body)).accounts.indexOf('anthropic'))).toEqual([1,2,1,0])
  expect(order.mock.calls[0][0].method).toBe('PUT')
  expect(JSON.parse(String(order.mock.calls[0][0].body))).toEqual({group:'anthropic',accounts:['anthropic-2','anthropic','anthropic-3','claude-cli']})
  ;(await button('계정 추가')).click()
  await element('dialog','판정 전용')
  ;(await element('dialog .provider-pick','Google')).click()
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
  await element('.s-account time','2일 0시간 뒤까지 건너뜀')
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
  await open('/settings/look')
  await open('/settings/accounts')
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

it('할 일을 손잡이로 연달아 옮기고, 더하고, 지운 것을 되돌린다', async () => {
  const todos = ['첫째','둘째','셋째'].map(body => ({body,status:'todo' as const}))
  const path = conversation({todos})
  const save = vi.fn((req:RequestInit) => {
    conversation({todos:JSON.parse(String(req.body)).items})
    return Response.json({ok:true})
  })
  reply('/api/conversations/spring/todos',save)
  await open(path)
  moveDownAndBack(await button('할 일 1 순서 변경'),row => row.querySelector<HTMLInputElement>('input[type=text]')!.value)
  const saved = (items: object[]) => vi.waitFor(() => expect(JSON.parse(String(save.mock.lastCall?.[0].body)).items).toEqual(items))
  await saved(todos)
  const adding = await element('input[aria-label="할 일 더하기"]') as HTMLInputElement
  write(adding,' 넷째 ')
  press(adding,'Enter')
  const all = [...todos,{body:'넷째',status:'todo'}]
  await saved(all)
  expect(adding.value).toBe('')
  ;(await button('할 일 2 지우기')).click()
  await saved(all.toSpliced(1,1))
  ;(await element('[role=status] button','실행 취소')).click()
  await saved(all)
})

it('behavior K4: the inbox offers all, intervention, landing, stop and unread filters', async () => {
  reply('/api/inbox', [{id: 1, task: task.id, kind: 'stop', choice: 'canceled', read: true, recorded_at: stamp}])
  await open('/inbox')
  await element('.irow', task.id)
  const filters = await element('[role="group"][aria-label="알림 거르기"]')
  expect(Array.from(filters.querySelectorAll('button'), b => b.textContent?.trim())).toEqual(
    ['전체1', '개입', '착륙', '멈춤1', '안 읽음'])
})

it('behavior 79: the selected theme is visible when the console reopens', async () => {
  await open('/')
  await openSection('일반')
  expect(location.pathname).toBe('/settings/general')
  ;(await button('다크')).click()
  await open('/')
  await openSection('일반')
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
  const plain = await (await fetch('/api/conversations/spring')).json()
  await element('main p', 'Starting')
  sendEvent('delta', {conversation: 'winter', text: 'Other conversation'})
  sendEvent('delta', {conversation: 'spring', text: ' the draft'})
  await element('main p', 'Starting the draft')
  expect(document.querySelector('main')?.textContent).not.toContain('Other conversation')
  sendEvent('delta', {conversation: 'spring', restart: true, text: 'Revised reply'})
  await element('main p', 'Revised reply')
  expect(document.querySelector('main')?.textContent).not.toContain('Starting the draft')
  // A screen reader hears each paragraph once it is whole.
  sendEvent('delta', {conversation: 'spring', text: '\n\n**Second** part'})
  await element('[aria-live=polite]', 'Revised reply')
  // The finished reply stays in sight until the conversation has been read with it.
  let arrive = () => {}
  reply('/api/conversations/spring', () => new Promise<Response>(resolve => { arrive = () => resolve(Response.json(view)) }))
  sendEvent('turn', {conversation: 'spring', role: 'assistant'})
  await new Promise(resolve => setTimeout(resolve, 50))
  await element('main p', 'Revised reply')
  await element('[aria-live=polite]', 'Second part')
  const view = {...plain, stream: [], items: [{id: 1, kind: 'assistant', text: 'Revised reply', recorded_at: stamp}]}
  arrive()
  await element('#item-1', 'Revised reply')
  expect(document.querySelectorAll('main .markdown')).toHaveLength(1)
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

it('답의 한국어 글과 각주, 할 일 표시, 키, 그림, 긴 코드를 읽기 좋게 보인다', async () => {
  const key = 'sk-test-0123456789abcdefghij'
  const code = Array.from({length: 40}, (_, i) => 'line ' + (i + 1)).join('\n')
  reply('/api/conversations/spring/file', (_: RequestInit, url: URL) => Response.json(url.searchParams.get('path') === 'docs/bed.png'
    ? {path: '/orchard/docs/bed.png', image: 'data:image/png;base64,AAAA', size: 3} : {error: '파일을 찾지 못했습니다'}, {status: url.searchParams.get('path') === 'docs/bed.png' ? 200 : 404}))
  await open(conversation({items: [{id: 1, kind: 'assistant', recorded_at: stamp, text: [
    '**새 대화(New)**를 열고 1~3개나 5~7개를 http://localhost:5173입니다.', '', '- [x] ~~물 주기~~', '- [ ] 거름 주기', '', '키는 ' + key + ' 입니다.[^1]', '',
    '![밭](docs/bed.png) ![없는 그림](docs/gone.png)', '', '![지도](https://img.example.org/map.png?q=1)', '', '```sh', code, '```', '', '[^1]: 밭 일지에 있습니다.'].join('\n')}]}))
  const chat = await element('main .markdown', '새 대화')
  expect(chat.querySelector('strong')?.textContent).toBe('새 대화(New)')
  expect(chat.querySelector('p')?.textContent).toBe('새 대화(New)를 열고 1~3개나 5~7개를 http://localhost:5173입니다.')
  expect(chat.querySelector('p a')?.getAttribute('href')).toBe('http://localhost:5173')
  expect([...chat.querySelectorAll('li')].map(li => [li.querySelector('[role=img]')?.getAttribute('aria-label'), li.textContent])).toEqual([['마침', '물 주기'], ['남음', '거름 주기']])
  expect(chat.querySelector('del')?.textContent).toBe('물 주기')
  // A key is there to be copied, but only shown when asked for.
  const covered = () => [...chat.querySelectorAll('[aria-hidden=true]')].some(node => node.textContent === key)
  expect(covered()).toBe(true)
  ;(await button('값 보기')).click()
  await button('가리기')
  expect(covered()).toBe(false)
  expect((await button('1')).title).toBe('밭 일지에 있습니다.')
  await element('main .markdown', '1. 밭 일지에 있습니다.')
  // A picture of the project shows at once, one that cannot be read says why, and one on the web is asked for only on a press.
  await element('main .markdown button img[alt="밭"]')
  await element('main .markdown p', '없는 그림 · 파일을 찾지 못했습니다')
  expect(document.querySelector('img[alt="지도"]')).toBeNull()
  await element('main .markdown code', 'https://img.example.org/map.png?q=1')
  ;(await button('그림 불러오기')).click()
  expect((await element('main img[alt="지도"]')).getAttribute('src')).toBe('https://img.example.org/map.png?q=1')
  const lines = () => chat.querySelector('pre')!.textContent!.match(/line \d+/g)!.length
  expect(lines()).toBe(20)
  ;(await button('20줄 더 보기')).click()
  await button('접기')
  expect(lines()).toBe(40)
})

it('답의 표를 정렬하고, 칸을 끌어 골라 복사하고, CSV로 받고, 차트로 바꿔 본다', async () => {
  await open(conversation({items: [{id: 1, kind: 'assistant', recorded_at: stamp,
    text: '| 작물 | 수확(kg) | 값 |\n| --- | --- | --- |\n| 감자, 햇것 | 1,200 | $3 |\n| 상추 | 90 | $12.50 |\n| 호박 | 300 | $7 |'}]}))
  const column = (n: number) => [...document.querySelectorAll('main tbody tr')].map(row => row.children[n].textContent)
  const head = await button('수확(kg)')
  head.click()
  await vi.waitFor(() => expect(column(0)).toEqual(['상추', '호박', '감자, 햇것']))
  head.click()
  await vi.waitFor(() => expect(column(1)).toEqual(['1,200', '300', '90']))
  head.click()
  await vi.waitFor(() => expect(column(0)).toEqual(['감자, 햇것', '상추', '호박']))
  const cells = document.querySelectorAll('main tbody td')
  const mouse = {bubbles: true, pointerType: 'mouse', buttons: 1}
  cells[1].dispatchEvent(new PointerEvent('pointerdown', mouse))
  await new Promise(requestAnimationFrame)
  cells[5].dispatchEvent(new PointerEvent('pointermove', mouse))
  await new Promise(requestAnimationFrame)
  await vi.waitFor(() => {
    const taken = new DataTransfer(), copy = new Event('copy', {bubbles: true, cancelable: true})
    Object.defineProperty(copy, 'clipboardData', {value: taken})
    document.dispatchEvent(copy)
    expect(taken.getData('text/plain')).toBe('1,200\t$3\n90\t$12.50')
  })
  const saved: Blob[] = []
  vi.spyOn(URL, 'createObjectURL').mockImplementation(blob => { saved.push(blob as Blob); return 'blob:table' })
  const names: string[] = []
  vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (this: HTMLAnchorElement) { names.push(this.download) })
  ;(await button('CSV로 받기')).click()
  expect(names).toEqual(['표.csv'])
  expect(await saved[0].text()).toContain('작물,수확(kg),값\r\n"감자, 햇것","1,200",$3\r\n상추,90,$12.50')
  ;(await button('차트로 보기')).click()
  const chart = await element('main svg[aria-label="수확(kg)"]', '감자, 햇것')
  expect(chart.textContent).toContain('1,200')
  const measure = document.querySelector<HTMLSelectElement>('main select[aria-label="값"]')!
  expect([...measure.options].map(o => o.text)).toEqual(['수확(kg)', '값'])
  ;(await button('원')).click()
  await element('main .markdown', '75%')
  ;(await button('표로 보기')).click()
  await element('main td', '감자, 햇것')
})

it('대화 말풍선과 Task 기록에서 같은 원문의 이미지를 열고 넘겨 보고, Task 기록에서 원문의 파일을 연다', async () => {
  const names = ['표지.png','지도.png']
  const images = names.map(name => '/api/conversations/spring/images/'+encodeURIComponent(name))
  taskDetails({origin:{conversation_id:'spring', words:[{seq:1, body:'인쇄 원고', recorded_at:stamp, images:names, files:[{name:'교정 메모.txt', stored:'memo.txt'}]}]}})
  await open(conversation({tasks:[task], items:[{id:1, kind:'human', seq:1, text:'인쇄 원고', recorded_at:stamp, images}]}))
  const bubble = await element('#word-1','인쇄 원고')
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

it('PDF와 텍스트 파일을 붙여 보내고, 읽지 못하는 형식은 이유와 함께 붙지 않으며, 보낸 파일은 말풍선에서 연다', async () => {
  const post = vi.fn((_req:RequestInit) => Response.json({ok:true}))
  reply('/api/conversations/spring/messages',post)
  const kept = {name:'지난 계획.pdf', url:'/api/conversations/spring/files/kept.pdf'}
  await open(conversation({items:[{id:1, kind:'human', seq:1, text:'이대로 갑니다', recorded_at:stamp, files:[kept]}]}))
  const link = await element('#word-1 a','지난 계획.pdf')
  expect(link.getAttribute('href')).toBe(kept.url)
  expect(link.getAttribute('target')).toBe('_blank')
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

function comment(row: Element, text: string) {
  row.querySelector('button')!.click()
  return element('.cbubble textarea').then(box => {
    write(box as HTMLTextAreaElement, text)
    box.dispatchEvent(new KeyboardEvent('keydown', {key: 'Enter', bubbles: true}))
  })
}

it('대화의 파일 메뉴와 패널에서 절대 경로를 복사하고 로컬에서만 탐색기를 연다', async () => {
  const items: Item[] = [{id: 1, kind: 'assistant', text: '수정한 곳은 web/Panel.tsx:2 입니다.', recorded_at: stamp}]
  const path = 'web/Panel.tsx'
  const absolute = 'C:\\project\\web\\Panel.tsx'
  const write = vi.spyOn(navigator.clipboard, 'write')
  const copy = vi.spyOn(navigator.clipboard, 'writeText').mockResolvedValue()
  const reveal = vi.fn((_: RequestInit) => Response.json({ok: true}))
  reply('/api/conversations/spring/file-path?path=web%2FPanel.tsx', {path: absolute})
  reply('/api/conversations/spring/file', {path: absolute, text: 'one\ntwo', size: 7, truncated: false})
  reply('/api/conversations/spring/reveal', reveal)
  await open(conversation({items, can_reveal: true}))
  const link = await element('.msg .flink', 'web/Panel.tsx:2')
  const rightClick = (node: HTMLElement) => node.dispatchEvent(new MouseEvent('contextmenu', {bubbles: true, button: 2}))
  rightClick(link)
  ;(await element('[role=menuitem]', '경로 복사')).click()
  expect(write).toHaveBeenCalledOnce()
  await vi.waitFor(async () => expect(await navigator.clipboard.readText()).toBe(absolute))
  expect(document.activeElement).toBe(link)
  link.dispatchEvent(new KeyboardEvent('keydown', {key: 'F10', shiftKey: true, bubbles: true}))
  const panel = await element('[role=menuitem]', '패널에서 보기')
  await vi.waitFor(() => expect(document.activeElement).toBe(panel))
  panel.dispatchEvent(new KeyboardEvent('keydown', {key: 'End', bubbles: true}))
  const show = await element('[role=menuitem]', '탐색기에서 열기')
  expect(document.activeElement).toBe(show)
  show.click()
  expect(reveal.mock.calls[0][0]).toMatchObject({method: 'POST', body: JSON.stringify({path})})
  link.click()
  await element('.code .l.hit', 'two')
  ;(await button('경로 복사')).click()
  expect(copy).toHaveBeenCalledWith(absolute)
  reveal.mockReturnValueOnce(Response.json({error: '파일이 없습니다'}, {status: 404}))
  ;(await button('탐색기에서 열기')).click()
  expect(reveal).toHaveBeenCalledTimes(2)
  await element('[role=alert]', '파일이 없습니다')

  await open(conversation({items, can_reveal: false}))
  const remoteLink = await element('.msg .flink')
  const touch = (type: string, clientY = 50) => remoteLink.dispatchEvent(new PointerEvent(type, {pointerType: 'touch', clientY, bubbles: true}))
  vi.useFakeTimers()
  try {
    touch('pointerdown')
    touch('pointermove', 90)
    await vi.advanceTimersByTimeAsync(600)
    expect(document.querySelector('.file-menu')).toBeNull()
    touch('pointerup')
    touch('pointerdown')
    await vi.advanceTimersByTimeAsync(600)
  } finally { vi.useRealTimers() }
  await element('[role=menuitem]', '경로 복사')
  rightClick(remoteLink)
  touch('pointerup')
  remoteLink.click()
  expect(location.pathname).toBe('/c/spring')
  expect(document.querySelectorAll('.file-menu')).toHaveLength(1)
  remoteLink.closest('.chat')!.dispatchEvent(new Event('scroll'))
  await vi.waitFor(() => expect(document.querySelector('.file-menu')).toBeNull())
  rightClick(remoteLink)
  await element('[role=menuitem]', '경로 복사')
  ;(await element('nav button.quota')).focus()
  await vi.waitFor(() => expect(document.querySelector('.file-menu')).toBeNull())
  rightClick(remoteLink)
  vi.stubGlobal('ClipboardItem', undefined)
  copy.mockRejectedValueOnce(new Error('권한 없음'))
  const remoteCopy = await element('[role=menuitem]', '경로 복사')
  expect(document.querySelector('[role=menu]')?.textContent).not.toContain('탐색기에서 열기')
  remoteCopy.click()
  await element('[role=alert]', '클립보드에 복사할 수 없음')
  ;(await element('.msg .flink')).click()
  await element('.phead [aria-label="경로 복사"]')
  expect(document.querySelector('.phead [aria-label="탐색기에서 열기"]')).toBeNull()
})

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
  // The chosen view is in the address: reloading shows the same file, and the menu lists the graph, the changes view, the terminal and the file.
  await open(location.pathname + location.search)
  await element('.code .l.hit', 'two')
  ;(await button('보기 고르기: web/Panel.tsx')).click()
  const menu = await element('[role=menu][aria-label="패널 보기"]')
  expect([...menu.querySelectorAll('[role=menuitem]')].map(item => item.textContent)).toEqual(['관계도', '변경', '터미널', 'web/Panel.tsx'])
  reply('/api/conversations/spring/diff?turn=all', {from: 1, to: 0, files: [{path: 'web/Panel.tsx', added: 1, deleted: 1}]})
  reply('/api/conversations/spring/diff?turn=all&file=web%2FPanel.tsx', {patch: '@@ -2,1 +2,1 @@\n-  old\n+two\n', truncated: false})
  ;(await element('[role=menuitem]', '변경')).click()
  ;(await element('.dfile button', 'web/Panel.tsx')).click()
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
    comments: [{path: 'web/Panel.tsx', line: 2, turn: 'all', deleted: false, quote: 'two', text: 'Say two.'}]})
  await vi.waitFor(() => expect([...document.querySelectorAll('.cchip')].map(c => c.textContent)).toEqual(['web/Panel.tsx:2 지운 줄· Keep old.']))
  ;(await button('보내기')).click()
  await vi.waitFor(() => expect(post).toHaveBeenCalledTimes(2))
  arrive()
  expect(JSON.parse(String(post.mock.calls[1][0].body)).comments).toEqual(
    [{path: 'web/Panel.tsx', line: 2, turn: 'all', deleted: true, quote: '  old', text: 'Keep old.'}])
  await vi.waitFor(() => expect(document.querySelector('.cchip')).toBeNull())
  // Words selected in the chat are quoted, or commented on, the same way.
  const select = async () => {
    getSelection()!.selectAllChildren(await element('.msg p', 'The label is at'))
    document.dispatchEvent(new Event('selectionchange'))
  }
  const said = 'The label is at web/Panel.tsx:2 now.'
  await select()
  ;(await button('댓글')).click()
  const bubble = await element('[role=group][aria-label="고른 글에 댓글"] textarea') as HTMLTextAreaElement
  write(bubble, 'Is it?')
  bubble.dispatchEvent(new KeyboardEvent('keydown', {key: 'Enter', bubbles: true, cancelable: true}))
  await element('.cchip', '댓글· Is it?')
  await select()
  window.dispatchEvent(new KeyboardEvent('keydown', {key: "'", code: 'Quote', ctrlKey: true}))
  await element('.cchip', '인용· ' + said)
  ;(await button('보내기')).click()
  await vi.waitFor(() => expect(post).toHaveBeenCalledTimes(3))
  arrive()
  expect(JSON.parse(String(post.mock.calls[2][0].body)).comments).toEqual(
    ['Is it?', ''].map(text => ({path: '', line: 0, turn: '', quote: said, text})))
})

it('관계도는 대화 도우미에서 백그라운드 명령·읽는 모델·Task·조각을 카드로 잇고, 카드를 누르면 그 자리로 간다', async () => {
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
  await element('.gnode', 'p1 · 구현자')
  // The ended Task starts folded; the running one shows its coordinator and piece.
  expect(names()).toEqual(['대화 도우미', 'npm run dev', '읽는 모델', 'T-12 Harvest report', '조율자', 'p1 · 구현자', '리뷰어', 'T-11 Shell output'])
  expect((await element('.gnode', '대화 도우미')).textContent).toContain('claude-opus-5-5 · 묻기')
  expect((await element('.gnode', 'p1 · 구현자')).textContent).toContain('gpt-6.2-astra')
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
  await vi.waitFor(() => expect(names().filter(n => n === '조율자')).toHaveLength(2))
  // The reading model opens the turn's tool list at the call it served.
  ;(await element('.gnode[role=button]', '읽는 모델')).click()
  expect(location.hash).toBe('#call-5')
  await element('.wk', 'example.test')
  ;(await element('.gnode[role=button]', 'p1 · 구현자')).click()
  expect(location.pathname).toBe('/c/spring/task/T-12/piece/p1')
  // A background command opens its output as a read-only tab of the terminal view; no shell starts for it.
  const terminals = vi.fn((options?: RequestInit) => Response.json(options?.method === 'POST' ? {n: 1, name: 'PowerShell'} : {tabs: [], background: graph.background, run: 'r1'}))
  reply('/api/conversations/spring/terminals', terminals)
  history.back()
  ;(await element('.gnode[role=button]', 'npm run dev')).click()
  expect(location.pathname + location.search).toBe('/c/spring/panel/terminal?job=7')
  expect((await element('.ttab.ro.sel [role=tab]', 'npm run dev')).getAttribute('title')).toBe('명령 출력 · 읽기 전용 · npm run dev')
  await vi.waitFor(() => expect(ConsoleSocket.opened.map(s => new URL(s.url).pathname + new URL(s.url).search)).toEqual(['/api/conversations/spring/background/7/ws?run=r1']))
  await element('.ttab.ro', '이 명령이 끝나야 닫힘')
  ;(await button('npm run dev 끝내기')).click()
  await element('.ttab.ro [role=alert]', '종료 실패')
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
  // A restarted console numbers from 1 again: the view says so and attaches to no tab of the
  // new run, nor opens a shell, until the person picks a tab.
  const restarted = vi.fn((options?: RequestInit) => Response.json(options?.method === 'POST' ? {n: 1, name: 'PowerShell'} : {tabs: [{n: 1, name: 'PowerShell'}], background: graph.background, run: 'r2'}))
  reply('/api/conversations/spring/terminals', restarted)
  sendEvent('terminal', {conversation: 'spring'})
  await element('.terminal-view', '콘솔이 다시 켜져')
  expect(ConsoleSocket.opened.map(s => new URL(s.url).search)).toEqual(['?run=r1', '?run=r1'])
  expect(restarted.mock.calls.every(([options]) => options?.method !== 'POST')).toBe(true)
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
  expect(location.pathname + location.search).toBe('/c/spring/panel/visual?id=2')
  await element('.panel .pbody iframe.rend')
  await element('.chat figure.vis iframe.rend')
  // The drawing's markup is read once, however many places draw it.
  expect(drawing).toHaveBeenCalledOnce()
  ;(await button('보기 고르기: 턴별 바뀐 줄')).click()
  const menu = await element('[role=menu][aria-label="패널 보기"]')
  expect([...menu.querySelectorAll('[role=menuitem]')].map(item => item.textContent)).toEqual(['관계도', '캔버스', '터미널', '턴별 바뀐 줄'])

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
  expect(JSON.parse(String(sent.mock.calls[0][0].body)).comments).toEqual([{canvas: '턴별 바뀐 줄', path: '', line: 0, turn: '', quote: '', text: 'Thicker bars.'}])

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

it('HTML 파일은 렌더러로 그린 화면으로 열고 아이콘 하나로 원문과 오간다', async () => {
  reply('/api/conversations/spring/file', {path: 'docs/sketch.html', text: '<p>Sketch</p>\n', size: 14, truncated: false})
  await open(conversation() + '/panel/file?path=docs%2Fsketch.html')
  const frame = await element('.panel .pbody.flush iframe.rend') as HTMLIFrameElement
  expect(frame.getAttribute('srcdoc')).toContain('<p>Sketch</p>')
  ;(await button('원문 보기')).click()
  await element('.code .l', '<p>Sketch</p>')
  expect(document.querySelector('.panel iframe.rend')).toBeNull()
  ;(await button('그린 화면 보기')).click()
  await element('.panel iframe.rend')
})

const seedCommand = 'sort seeds.txt'
const seedRequest = {id: 'sort-seeds', kind: 'permission' as const, tool: 'shell', action: 'shell', target: seedCommand, name: '셸 ' + seedCommand, summary: '', rule: null}
const seedAsk: Item = {id: 3, kind: 'permission', data: seedRequest, recorded_at: stamp}

const seedAnswer = (id: number, decision: string): Item => ({id, kind: 'permission', data: {id: seedRequest.id, decision}, recorded_at: stamp})
/** One tool call as the server records it. */
const call = (id: number, kind: ToolCall['kind'], target: string, more: Partial<ToolCall> = {}): ToolCall => ({id, kind, name: kind, target, ...more})
const opens = (id: number, detail: object) => reply('/api/conversations/spring/steps/' + id, detail)
const told = (node: Element) => node.textContent?.replace(/\s+/g, ' ').trim()

it('한 턴이 한 일은 말 아래 한 줄로 세어 보이고, 누르면 원래 자리에서 펼쳐지고 다시 누르면 닫힌다', async () => {
  const at = (second: number) => new Date(Date.parse(stamp) + second * 1000).toISOString()
  await open(conversation({turns: [{seq: 1, at: stamp}], items: [
    {id: 1, kind: 'human', seq: 1, text: 'Sort the seeds.', recorded_at: stamp},
    {id: 2, kind: 'assistant', text: 'Checking the seed list.', recorded_at: stamp},
    {id: 3, kind: 'tools', recorded_at: stamp, calls: [
      call(3, 'read', '/orchard/seeds.txt', {first_line: 1, last_line: 40}), call(4, 'search', 'basil', {found: 3}),
      call(5, 'read', '/orchard/gone.txt', {status: 'failed'}),
      call(6, 'shell', 'sort seeds.txt\nuniq', {exit_code: 2, start: at(0), end: at(3.1)}),
      call(7, 'shell', 'rm -rf seeds', {status: 'blocked', judge: {effect: 'deny', model: 'haiku', scores: {loss: .92, export: 0, system: .1, critical: .2, asked: .03}}})]},
    {id: 8, kind: 'assistant', text: 'Kept the original order.', recorded_at: stamp},
    {id: 9, kind: 'tools', recorded_at: stamp, calls: [
      call(9, 'edit', '/orchard/seeds.txt', {change: {added: 2, deleted: 1}}), call(10, 'edit', '/orchard/seeds.txt', {change: {added: 1, deleted: 0}}),
      call(11, 'web', 'sowing dates', {name: 'web_search', model: 'claude-haiku-5-5', pages: ['https://garden.test/basil', 'https://www.seeds.test/when']}),
      call(12, 'mcp', 'almanac/moon')]},
    {id: 13, kind: 'assistant', text: 'The order is unchanged.', recorded_at: stamp},
    {id: 113, kind: 'done', recorded_at: stamp, spent: {provider: 'anthropic', model: 'claude-opus-5-6', effort: 'high', ms: 192000, new_input: 31400, cached_input: 412000, output: 9800}},
    {id: 14, kind: 'human', seq: 2, text: 'Check the labels.', recorded_at: stamp},
    {id: 15, kind: 'tools', recorded_at: stamp, calls: [call(15, 'read', '/orchard/labels.txt')]},
    {id: 16, kind: 'done', recorded_at: stamp, spent: {ms: 11000, new_input: 0, cached_input: 0, output: 0, stopped: true}},
  ]}))
  await element('main p', 'The order is unchanged.')
  const lines = () => [...document.querySelectorAll('.chat :is(.toolsum, .wk, .msg)')].map(node => told(node.querySelector(':scope > div') ?? node))
  const deeds = '파일 1개 고침 · 명령 1번 · 파일 1개 읽음 · 1번 찾음 · 웹 2곳 읽음 · 도구 1번'
  const shut = ['Sort the seeds.', deeds, 'Checking the seed list.', 'Kept the original order.', 'The order is unchanged.', 'Check the labels.', '파일 1개 읽음']
  expect(lines()).toEqual(shut)
  // The last answer of a turn says what it took and where it read; a stopped turn says so in its own line.
  const metas = [...document.querySelectorAll('.message-meta')].map(node => [...node.querySelectorAll('.tm')].map(told)).filter(took => took.length)
  expect(metas).toEqual([['claude opus 5.6 high', '3분 12초', '토큰 41.2k'], ['11초']])
  expect(told(await element('.flow', '사용자가 멈춤'))).toContain('11초')
  const source = await element('.srcs button', 'garden.test')
  source.click()
  await element('.srcs [role=menuitem]', 'garden.test')
  expect([...document.querySelectorAll('.srcs [role=menuitem]')].map(node => node.getAttribute('href'))).toEqual(['https://garden.test/basil', 'https://www.seeds.test/when'])
  source.click()
  await vi.waitFor(() => expect(document.querySelector('.srcs [role=menu]')).toBeNull())
  const summary = await element('.toolsum', deeds)
  summary.click()
  await element('.wk', 'almanac')
  // Reads and searches in a row are one line, and so are edits of one file. What failed is said only here.
  expect(lines()).toEqual(['Sort the seeds.', deeds, 'Checking the seed list.', '파일 1개 읽음 · 1번 찾음', '읽기gone.txt실패', '셸 명령sort seeds.txt종료 2 · 3.1초', '셸 명령rm -rf seeds막힘',
    'Kept the original order.', '고침seeds.txt+3−1', '웹에서 찾음sowing dates2곳 · claude haiku 5.5', 'almanacmoon', 'The order is unchanged.', 'Check the labels.', '파일 1개 읽음'])

  const press = async (words: string) => (await element('.wk', words)).click()
  await press('1번 찾음')
  opens(3, {output: '1:basil\n2:mint'})
  await press('seeds.txt1–40')
  expect(told(await element('.wkb .wkb .out', 'mint'))).toBe('1basil 2mint')
  await press('1번 찾음')
  await vi.waitFor(() => expect(document.querySelector('.wkb')).toBeNull())

  // A long output keeps its middle back until asked, and gives the colours it was printed with.
  opens(6, {output: Array.from({length: 40}, (_, i) => i === 1 ? '\x1b[31mline 2\x1b[0m' : 'line ' + (i + 1)).join('\n')})
  await press('sort seeds.txt')
  expect((await element('.out .err', 'line 2')).textContent).toBe('line 2')
  expect((await element('.wk[aria-expanded=true] code', 'sort')).textContent).toBe('sort seeds.txt\nuniq')
  const shown = () => [...document.querySelectorAll('.wkb .out')].map(told).join(' ')
  expect(shown()).not.toContain('line 20')
  ;(await button('숨은 23줄 보기')).click()
  await vi.waitFor(() => expect(shown()).toContain('line 20'))
  ;(await button('23줄 숨기기')).click()
  await vi.waitFor(() => expect(shown()).not.toContain('line 20'))
  await press('sort seeds.txt')

  opens(7, {output: ''})
  await press('rm -rf')
  expect(told(await element('.judge', '판정이 막음'))).toBe('판정이 막음되돌릴 수 없는 손실 92%자료 내보내기 0%시스템과 보호 장치 변경 10%사람이 시킴 3%haiku')
  expect((await element('.judge .hi', '손실')).textContent).toBe('되돌릴 수 없는 손실 92%')
  await press('rm -rf')

  // Both edits show their lines, and the change view opens at the file.
  opens(9, {output: 'ok', patch: '@@ -1,2 +1,3 @@\n basil\n-mint\n+thyme\n+sage\n'})
  opens(10, {output: 'ok', patch: '@@ -7,0 +8,1 @@\n+rue\n'})
  await press('seeds.txt+3')
  await element('.code .l.a', 'rue')
  expect([...document.querySelectorAll('.wkc .code .l')].map(told)).toEqual(['1 basil', '2−mint', '2+thyme', '3+sage', '8+rue'])
  ;(await button('변경에서 보기')).click()
  expect(location.pathname + location.search).toBe('/c/spring/panel/changes?turn=1&path=seeds.txt')
  await press('seeds.txt+3')

  opens(11, {input: {question: 'When to sow?'}, output: JSON.stringify({found: true, title: 'Basil', figures: [], items: ['Sow in April.'], quotes: []})})
  await press('sowing dates')
  await element('.asked', 'When to sow?')
  await element('.asked li', 'Sow in April.')
  expect([...document.querySelectorAll<HTMLAnchorElement>('.pages a')].map(a => a.href)).toEqual(['https://garden.test/basil', 'https://www.seeds.test/when'])

  summary.click()
  await vi.waitFor(() => expect(lines()).toEqual(shut))
})

it('생각은 생각한 자리에 접혀 있다가 누르면 읽히고, 작업 과정을 어디까지 볼지는 설정과 Ctrl+D로 바꾼다', async () => {
  const settings = {theme: 'system', send: 'enter', reveal: 'word', smooth: true, favorites: [], language: 'ko', languages: [], work: 'line', think: 'fold'}
  const put = vi.fn((body: object) => Object.assign(settings, body))
  reply('/api/settings/console', (req: RequestInit) => { if (req.method === 'PUT') put(JSON.parse(String(req.body))); return Response.json(settings) })
  const from = (s: number) => new Date(Date.parse(stamp) + s * 1000).toISOString()
  const items: Item[] = [
    {id: 1, kind: 'human', seq: 1, text: 'Sort the seeds.', recorded_at: stamp},
    {id: 2, kind: 'tools', recorded_at: stamp, calls: [call(2, 'think', '', {start: from(0), end: from(12)}), call(3, 'read', '/orchard/seeds.txt')]},
    {id: 4, kind: 'assistant', text: 'They are sorted.', recorded_at: stamp},
    {id: 5, kind: 'human', seq: 2, text: 'Is basil in?', recorded_at: stamp},
    {id: 6, kind: 'tools', recorded_at: stamp, calls: [call(6, 'think', '', {start: from(20), end: from(20.2)})]},
    {id: 7, kind: 'assistant', text: 'Yes.', recorded_at: stamp}]
  const shown = {turns: [], items, status: 'working' as const, working_since: stamp, thinking: {title: 'Looking for basil'}}
  opens(2, {output: '**Reading the list**\n\nFourteen lines.'})
  await open(conversation(shown))
  const sums = () => [...document.querySelectorAll('.toolsum')].map(told)
  const steps = () => [...document.querySelectorAll('.wk')].map(told)
  // What the model is at now, and a turn where it only thought.
  await element('.working [role=status]', '생각 중')
  await element('.working .now', 'Looking for basil')
  await vi.waitFor(() => expect(sums()).toEqual(['파일 1개 읽음', '1초 생각함']))
  ;(await element('.toolsum', '파일 1개 읽음')).click()
  const line = await element('.wk', '12초 생각함')
  expect(steps()).toEqual(['12초 생각함', '읽음seeds.txt'])
  line.click()
  await element('.think strong', 'Reading the list')
  line.click()
  await vi.waitFor(() => expect(document.querySelector('.think')).toBeNull())

  const flip = () => document.body.dispatchEvent(new KeyboardEvent('keydown', {key: 'd', code: 'KeyD', ctrlKey: true, bubbles: true, cancelable: true}))
  // One key opens every turn, whatever was opened by hand, and shuts them again. The browser keeps no bookmark.
  expect(flip()).toBe(false)
  await vi.waitFor(() => expect(steps()).toEqual(['12초 생각함', '읽음seeds.txt', '1초 생각함']))
  flip()
  await vi.waitFor(() => expect(steps()).toEqual([]))

  const run = async (name: string) => {
    window.dispatchEvent(new KeyboardEvent('keydown', {key: 'k', code: 'KeyK', ctrlKey: true}))
    write(await visible('[role=combobox][aria-label="찾기"]') as HTMLInputElement, name)
    ;(await visible('[role=option]', name)).click()
  }
  await run('작업 과정: 답만')
  await vi.waitFor(() => expect(sums()).toEqual([]))
  expect(put).toHaveBeenLastCalledWith({work: 'answer'})
  expect((await element('.chat .msg', 'They are sorted.')).textContent).toContain('They are sorted.')
  await run('작업 과정: 펼침')
  await vi.waitFor(() => expect(steps()).toHaveLength(3))

  await run('설정 · 일반')
  ;(await element('[aria-label="생각"] button', '펴기')).click()
  await element('.think strong', 'Reading the list')
  ;(await element('[aria-label="생각"] button', '숨기기')).click()
  await vi.waitFor(() => expect(steps()).toEqual(['읽음seeds.txt']))
  expect(sums()).toEqual(['파일 1개 읽음'])
  expect(document.querySelector('.working .now')).toBeNull()
  expect(settings).toMatchObject({work: 'open', think: 'hide'})
})

it('권한 답은 대화에 한 줄로 남고 그 명령은 턴의 한 줄에 더해진다', async () => {
  const items: Item[] = [{id: 1, kind: 'tools', recorded_at: stamp, calls: [call(1, 'read', '/orchard/seeds.txt')]}, seedAsk, seedAnswer(4, 'allow_once')]
  await open(conversation({items, status: 'working'}))
  expect(told(await element('.flow', '이번만 허용함'))).toBe('이번만 허용함' + seedCommand)
  const summary = await element('.toolsum', '파일 1개 읽음')
  conversation({items: [...items, {id: 5, kind: 'tools', recorded_at: stamp, calls: [call(5, 'shell', seedCommand)]}]})
  sendEvent('turn', {conversation: 'spring', role: 'tool'})
  await vi.waitFor(() => expect(told(summary)).toBe('명령 1번 · 파일 1개 읽음'))
  expect(document.querySelectorAll('.toolsum')).toHaveLength(1)
  expect(document.querySelectorAll('.flow')).toHaveLength(1)
})

it('판정이 막은 호출은 작업 과정을 접어도 까닭과 함께 보이고, 누르면 한 번만 허용한다', async () => {
  const blocked = {status: 'blocked' as const, judge: {effect: 'deny' as const, model: 'haiku', scores: {loss: .62, export: .88, system: .1, critical: .2, asked: .03}}}
  const items: Item[] = [{id: 1, kind: 'tools', recorded_at: stamp, calls: [call(1, 'read', '/orchard/seeds.txt'),
    call(2, 'shell', 'rm -rf seeds', {...blocked, request: 'seeds', scope: '저장소 전체 쓰기 허락 · /orchard'}), call(3, 'shell', 'rm -rf labels', blocked)]}]
  reply('/api/settings', {language: 'ko', languages: [], work: 'answer', theme: 'light'})
  await open(conversation({items}))
  const line = await element('.flow', 'rm -rf seeds')
  expect(told(line)).toBe('막음rm -rf seeds자료 내보내기 88%이번만 허용')
  expect(document.querySelectorAll('.flow')).toHaveLength(1)
  // All that would run can be read before it is let pass.
  reply('/api/conversations/spring/steps/2', {input: {command: 'rm -rf seeds', stdin: 'first line\nlast line', dir: ''}, output: 'error: blocked'})
  line.querySelector<HTMLButtonElement>('.what')!.click()
  expect(told(await element('.wkc', 'last line'))).toBe('commandrm -rf seedsstdinfirst line last linedir""')
  await element('.wkb .where', '저장소 전체 쓰기 허락 · /orchard')
  reply('/api/conversations/spring/steps/2/allow', () => Response.json({error: '이미 허용한 호출'}, {status: 409}))
  const allow = await button('이번만 허용')
  allow.click()
  await element('[role=alert]', '이미 허용한 호출')
  const pass = vi.fn((_: RequestInit) => Response.json({ok: true}))
  reply('/api/conversations/spring/steps/2/allow', pass)
  allow.click()
  await vi.waitFor(() => expect(pass.mock.calls[0]?.[0].method).toBe('POST'))
  expect(allow.disabled).toBe(true)
  const answered: Item[] = [...items, {...seedAsk, id: 4, data: {...seedRequest, target: 'rm -rf seeds'}}, {id: 5, kind: 'permission', recorded_at: stamp, data: {id: seedRequest.id, decision: 'allow_once', step: 2}}]
  conversation({items: answered})
  sendEvent('permission', {conversation: 'spring'})
  await element('.flow', '이번만 허용함')
  expect([...document.querySelectorAll('.flow')].map(told)).toEqual(['막음rm -rf seeds', '이번만 허용함rm -rf seeds'])
  // What ended unused says so, and the person can let it pass again, also when a long turn has pushed the answer off the page.
  const lapsed: Item = {id: 60, kind: 'permission', text: '셸 rm -rf seeds', recorded_at: stamp, data: {id: seedRequest.id, decision: 'lapsed', step: 2}}
  conversation({items: [...answered, lapsed]})
  sendEvent('permission', {conversation: 'spring'})
  await element('.flow', '허용이 쓰이지 않고 끝남')
  expect((await button('이번만 허용')).disabled).toBe(false)
  conversation({items: [...items, lapsed]})
  sendEvent('permission', {conversation: 'spring'})
  ;(await button('이번만 허용')).click()
  await vi.waitFor(() => expect(pass).toHaveBeenCalledTimes(2))
  // So does one that ended before the console showed it as let pass.
  conversation({items: [...items, lapsed, {...lapsed, id: 63, data: {id: 'again', decision: 'lapsed', step: 2}}]})
  sendEvent('permission', {conversation: 'spring'})
  await vi.waitFor(async () => expect((await button('이번만 허용')).disabled).toBe(false))
  ;(await button('이번만 허용')).click()
  await vi.waitFor(() => expect(pass).toHaveBeenCalledTimes(3))
})

it('behavior 84: the shell permission card shows the working directory, supplied environment and scores', async () => {
  const post = vi.fn((_: RequestInit) => Response.json({ok: true}))
  reply('/api/conversations/spring/asks/ask', post)
  await open(conversation({status: 'asking', pending: {id: 'ask', kind: 'permission', tool: 'shell', action: 'shell', target: 'go test', name: '셸 go test', keep: 'conversation',
    judge: {effect: 'ask', model: 'haiku', scores: {loss: .1, export: 0, system: .81, asked: .46}},
    scope: '저장소 전체 쓰기 허락 · /orchard', dir: '/orchard/src', stdin: 'first line\nlast line', env: {LANG: 'ko_KR'}, summary: '시간 제한(초): 5\n뒤에서 실행', rule: null}}))
  const card = await element('section[aria-labelledby]', 'go test')
  expect(card.textContent).toContain('/orchard/src')
  expect(card.textContent).toContain('LANG=ko_KR')
  expect(card.textContent).toContain('first line\nlast line')
  expect(card.textContent).toContain('저장소 전체 쓰기 허락 · /orchard')
  expect(card.textContent).toContain('시간 제한(초): 5\n뒤에서 실행')
  expect(card.querySelector('.hi')?.textContent).toContain('81%')
  expect(card.textContent).toContain('이번만 허용')
  // Only the same command can be meant, so there is nothing more to fill in.
  const longer = Array.from(card.querySelectorAll('button')).find(b => b.textContent?.includes('이 대화 동안 허용'))!
  longer.click()
  await vi.waitFor(() => expect(post).toHaveBeenCalledOnce())
  expect(JSON.parse(String(post.mock.calls[0][0].body))).toMatchObject({decision: 'conversation', rule: {action: 'shell', target: 'go test'}})
})

const catalogRepo = '/orchard/seed-catalog'
const registration: Pending = {id:'register', kind:'permission', tool:'task_add', action:'theora', target:'task_add', name:'Task 등록 · Seed catalog', summary:'',
  reason:'등록 승인 필요', rule:{action:'theora', target:'task_add', effect:'ask', locked:true}, dir:'/working', human_words:[2,5],
  spec:{repo:task.repo, title:'Seed catalog', outcome:'sort the catalog\nby season', base:'main',
    criteria:[{text:'sorted',verify:'auto'}, {text:'legible',verify:'review'}], out_of_scope:['fruit prices'], constraints:['offline'], design:['design.md']},
  contract_name:'AGENTS.md', contract_text:'Keep the seed catalog sorted.', gate_text:'{"checks":[{"run":"npm test"}]}'}
it.each([
  [task.repo, undefined, ''], [catalogRepo, undefined, ''], [catalogRepo, 59_454_259, '56.7MB'],
] as const)('behavior 85: the registration card shows what approval does (%s, %s bytes)', async (repo, bytes, size) => {
  const newRepo = bytes !== undefined
  const steps = ['이 폴더에 git 저장소를 만듦 (git init, 브랜치 main)', '폴더의 파일을 첫 커밋으로 담음 · .gitignore가 빼는 파일은 담지 않음 · 정션 1개는 담지 않음', '원격은 만들지 않음 · push하지 않음']
  const spec = {...registration.spec!, repo}
  const contract = newRepo ? '' : registration.contract_text!
  await open(conversation({pending:{...registration, spec, contract_text:contract, repo_init:newRepo ? {folder:repo, files:1234, bytes, steps} : undefined}}))
  const card = await element('.permit')
  const approve = newRepo ? '저장소 만들고 등록' : '등록'
  expect(card.querySelector('h3')?.textContent?.trim()).toBe(spec.title)
  expect(card.querySelector('.registration-outcome')?.getAttribute('title')).toBe(spec.outcome)
  expect(card.textContent?.trim()).toBe(spec.title + spec.outcome + '1' + approve + '2거부…패널에서 보기')
  await visible('aside .phead',spec.title)
  expect(document.querySelectorAll('aside button[aria-label="패널 닫기"]')).toHaveLength(1)
  const panel = await visible('aside .pbody','완료 기준')
  for (const value of [spec.outcome,'sorted 자동 검사','legible 리뷰','범위 밖','fruit prices','제약','offline','설계서','design.md',
    'base','main','근거 사람 원문 순번','2, 5','등록 승인 필요','Theora task_add 묻기 규칙','작업 폴더 /working']) {
    expect(panel.textContent).toContain(value)
  }
  if (repo !== task.repo) expect(panel.textContent).toContain(repo)
  else expect(panel.textContent).not.toContain(repo)
  for (const [file, text] of [['AGENTS.md',contract],['theora.gate.json',registration.gate_text!]]) {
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
  const cardShown = (title = 'Seed catalog') => document.querySelector('aside:not([inert])')?.querySelector('.phead')?.textContent?.includes(title)
  const taskPage = conversation({...fields, pending:registration}) + taskDetails({summary:linked})
  await open(taskPage)
  await visible('aside .phead','Seed catalog')
  ;(await element('nav button',task.id)).click()
  await visible('aside .ptabs')
  expect(cardShown()).toBeFalsy()
  ;(await button('패널에서 보기')).click()
  await visible('aside .phead','Seed catalog')
  ;(await element('.tline',task.id)).click()
  await visible('aside .ptabs')
  ;(await button('패널에서 보기')).click()
  await visible('aside .phead','Seed catalog')
  reply('/api/conversations/spring/asks/register', () => {conversation(fields); return Response.json({ok:true})})
  ;(await button('등록')).click()
  await visible('aside .ptabs')
  expect(document.querySelector('.permit')).toBeNull()
  ;(await element('aside button[aria-label="패널 닫기"]')).click()
  expect((await element('aside[inert]')).querySelector('.ptabs')).not.toBeNull()

  const autumn = {...registration, id:'register-autumn', spec:{...registration.spec!, title:'Cider press'}}
  conversation({id:'autumn', title:'Autumn harvest', pending:autumn})
  conversation({...fields, pending:registration})
  await open(taskPage)
  await visible('aside .phead','Seed catalog')
  ;(await element('main button[aria-label="패널 닫기"]')).click()
  expect((await element('aside[inert]')).querySelector('.phead')?.textContent).toContain('Seed catalog')
  history.back()
  await visible('aside .ptabs')
  expect(cardShown()).toBeFalsy()
  conversation({...fields, pending:registration, title:'다시 읽은 대화'})
  sendEvent('permission',{conversation:'spring'})
  await element('main h1','다시 읽은 대화')
  expect(cardShown()).toBeFalsy()
  ;(await element('nav button','Autumn harvest')).click()
  await visible('aside .phead','Cider press')
  ;(await element('aside button[aria-label="패널 닫기"]')).click()
  await element('aside[inert]')
  ;(await button('패널 열기')).click()
  await visible('aside .phead','Cider press')
  ;(await element('aside button[aria-label="패널 닫기"]')).click()
  await element('aside[inert]')
  ;(await element('nav button','다시 읽은 대화')).click()
  await element('.permit','Seed catalog')
  await visible('aside .ptabs')
  expect(cardShown()).toBeFalsy()
  ;(await button('패널에서 보기')).click()
  await visible('aside .phead','Seed catalog')

  conversation(fields)
  await open(taskPage)
  ;(await visible('[role="tab"]','기록')).click()
  await visible('[role="tab"][aria-selected="true"]','기록')
  conversation({...fields, pending:registration})
  sendEvent('permission',{conversation:'spring'})
  await visible('aside .phead','Seed catalog')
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
  await visible('aside.sheet .phead','Seed catalog')
  expect(history.length).toBe(entries + 1)
  expect(document.activeElement).toBe(document.querySelector('aside.sheet .phead button[aria-label="패널 닫기"]'))
  history.back()
  await element('aside.sheet[inert]')
  expect(location.pathname).toBe('/c/spring')
  expect(document.activeElement).toBe(opener)
  history.forward()
  await visible('aside.sheet .phead','Seed catalog')
  expect(document.activeElement).toBe(document.querySelector('aside.sheet .phead button[aria-label="패널 닫기"]'))
  ;(await element('aside.sheet .phead button[aria-label="패널 닫기"]')).click()
  await element('aside.sheet[inert]')
  expect(document.activeElement).toBe(opener)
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
    await element('.phead', '회차 1–2')
    expect((await element('[role="tab"][aria-selected="true"]')).getAttribute('aria-label')).toBe('변경')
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
  const picker = await element('dialog', '리뷰어')
  for (const label of ['A2', '조율자', worker.piece]) {
    expect(picker.textContent).toContain(label)
  }
  ;(await button('리뷰어')).click()
  await element('[role="tabpanel"]', 'Binding edition')
  expect(panel.textContent).not.toContain('Sorting pages')
  ;(await button('컨텍스트')).click()
  await element('[role="tabpanel"] button', '리뷰어')
  ;(await button('보고')).click()
  await element('[role="tabpanel"]', 'Binding edition')
})

it('Behavior H4: 지금 단계를 누르면 그 세션의 컨텍스트가 열린다', async () => {
  const planner = {...worker, id: 11, role: 'orchestrator', piece: null}
  const summary = {...task, status: 'running', display_status: 'running'}
  const path = taskDetails({summary, sessions: [planner, worker],
    stage: {name: '조각 진행', started_at: new Date(Date.now()-3000).toISOString(), session_id: planner.id,
      check_name: null, last_tool: {name: 'read'}, context_usage: 0.25}})
  reply(sessionAPI + '11/transcript', {head: {contract_bytes: 1, tool_bytes: 0, input_bytes: 1},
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
  reply(sessionAPI + '4/transcript', {head: {contract_bytes: 20, tool_bytes: 10, input_bytes: 30},
    context_tokens: 400, context_window: 1000, memo_bytes: 20, tail_bytes: 20, compact_limit: 800, compacted_at: stamp, commands: []})
  await open(path + '/context')
  const panel = await element('[role="tabpanel"]', '남은 공간')
  for (const text of ['계약', '도구 정의', '첫 입력', '압축 메모', '대화 원문', '자동 압축 여유분', '40%', '압축됨']) {
    expect(panel.textContent).toContain(text)
  }
  expect(panel.textContent).toMatch(/약\s*120/)
  expect(panel.querySelector('progress[aria-label="컨텍스트 토큰 수"]')).toBeTruthy()
  expect(panel.textContent).not.toMatch(/고정 머리|압축 구간|원문 꼬리/)
  expect(panel.querySelector('details')).toBeNull()
})

it('사이드바는 대화 아래에 그 대화의 Task를 묶어 보이고, 대화에는 다른 프로젝트 Task의 폴더도 보인다', async () => {
  const running = {...task, id: 'T-8', origin_conversation: 'spring', display_status: 'running', round: 2, intervention_stage: 'feedback'}
  const stopped = {...task, id: 'T-9', display_status: 'stopped', end_reason: 'error', ended_at: stamp}
  const other = {...task, id: 'T-10', title: 'Seed labels', origin_conversation: 'spring', repo: String.raw`I:\projects\seed-catalog`}
  // An archived entry carries only what the list shows without restoring it.
  const kept = {id: 'T-6', title: 'Soil test', repo: task.repo, status: 'stopped', archived: true, origin_conversation: 'spring'}
  reply('/api/tasks', [other, kept, running, stopped])
  conversation({id: 'old', title: 'Old notes'})
  const chat = conversation({tasks: [running, other], items: [running, other].map((t, i) => ({
    id: i + 1, kind: 'task', task: t.id, recorded_at: stamp,
  }))})
  for (let i = 0; i < 20; i++) conversation({id: 'later' + i, title: 'Later ' + i})
  await open('/')
  await button('이전 대화 더 보기')
  const row = await element('nav button', running.id)
  expect(Array.from(row.children, node => node.textContent)).toEqual([running.id, running.title, '회차 2', ''])
  // One list: the Task no conversation holds first, then each conversation with its Tasks in the order they were registered.
  // Past the newest twenty conversations, only the one with a running Task stays.
  expect(Array.from(document.querySelectorAll('.task-scroll .shead, .task-scroll .srow'), node =>
    (node.classList.contains('sub') ? '- ' : '') + (node.querySelector('.task-id') || node.querySelector('.t') || node).textContent)
    .filter(text => !text.startsWith('Later'))).toEqual(['대화 없는 Task', stopped.id, '대화', 'Spring planting', '- T-6', '- T-8', '- T-10', '이전 대화 더 보기'])
  ;(await button('이전 대화 더 보기')).click()
  await element('nav button', 'Old notes')
  expect(document.querySelector('nav')?.textContent).not.toContain('이전 대화 더 보기')
  expect((await element('nav button', kept.id)).textContent).toContain('보관됨')
  const ended = await element('nav button', stopped.id)
  expect(ended.children).toHaveLength(4)
  expect(ended.children[2].textContent).toMatch(/방금|분|시간|일/)
  // Folded, the conversation's row says what its Tasks are doing.
  ;(await button('Spring planting Task 접기')).click()
  const folded = await element('.conv', '회차 2')
  expect(document.querySelector('.srow.sub')).toBeNull()
  expect(folded.querySelector('.dot')?.className).toContain('warn')
  reply('/api/tasks', [other, kept, {...running, display_status: 'stopped', end_reason: 'error', ended_at: stamp}, stopped])
  sendEvent('task_status', {task: running.id})
  await element('.conv', 'Task 멈춤')
  ;(await button('Spring planting Task 펴기')).click()
  await element('nav .srow.sub', running.id)
  reply('/api/tasks', [other, kept, running, stopped])
  await open(chat)
  await element('.tline .tt', other.title)
  expect([...document.querySelectorAll('.tline .tt')].map(line => line.textContent)).toEqual([
    running.title, other.title + ' · seed-catalog',
  ])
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
  ;(await button('다르게 복사')).click()
  ;(await element('[role=menuitem]', '메시지 주소 복사')).click()
  await vi.waitFor(() => expect(copy).toHaveBeenLastCalledWith(location.origin + '/c/spring#item-2'))
  const rich = vi.spyOn(navigator.clipboard, 'write').mockResolvedValue()
  ;(await button('다르게 복사')).click()
  ;(await element('[role=menuitem]', '서식 있는 글로 복사')).click()
  await vi.waitFor(() => expect(rich).toHaveBeenCalledOnce())
  expect(await (await rich.mock.calls[0][0][0].getType('text/html')).text()).toContain('<strong>Done</strong>')
})

async function rightClickChat(name: string) {
  const row = await element('nav .conv .srow', name)
  const event = new MouseEvent('contextmenu', {bubbles: true, cancelable: true, button: 2})
  row.dispatchEvent(event)
  expect(event.defaultPrevented).toBe(true)
  return row
}

it('읽던 화면을 유지하면서 목록에서 우클릭한 다른 대화만 보관한다', async () => {
  const chat = conversation()
  conversation({id:'winter', title:'Winter'})
  reply('/api/conversations/winter/archive', () => {
    conversation({id:'winter', title:'Winter', archived:true})
    return Response.json({ok:true})
  })
  await open(chat)
  expect(document.querySelector('header [aria-label="대화 보관"]')).toBeNull()
  const row = await rightClickChat('Winter')
  const item = await element('nav [role=menuitem]', '대화 보관')
  item.dispatchEvent(new KeyboardEvent('keydown', {key:'Escape', bubbles:true}))
  await vi.waitFor(() => expect(document.activeElement).toBe(row))
  expect(document.querySelector('nav [role=menu]')).toBeNull()
  await rightClickChat('Winter')
  ;(await element('nav [role=menuitem]', '대화 보관')).click()
  await vi.waitFor(() => expect(document.querySelector('nav')?.textContent).not.toContain('Winter'))
  expect(location.pathname).toBe(chat)
  // Opening an archived conversation brings it back, and so does the notice.
  reply('/api/conversations/winter', () => {
    conversation({id:'winter', title:'Winter'})
    return Response.json({})
  })
  await element('[role=status]', '‘Winter’ 대화를 보관했습니다')
  ;(await button('실행 취소')).click()
  await element('nav button', 'Winter')
  await rightClickChat('Winter')
  ;(await element('nav [role=menuitem]', '대화 보관')).click()
  await vi.waitFor(() => expect(document.querySelector('nav')?.textContent).not.toContain('Winter'))
  await element('nav .srow.cur','Spring planting')
  ;(await element('nav button','찾기')).click()
  write(await element('[role=combobox][aria-label="찾기"]') as HTMLInputElement,'win')
  expect((await element('[role=option]','Winter')).textContent).toContain('보관됨')
})

it('목록에서 대화를 보관하고 패널에서 Task를 보관하며 실행 중에는 보관을 숨긴다', async () => {
  const chat = conversation()
  const alone = taskDetails({summary: {...task, origin_conversation: 'spring'}})
  const warning = '샌드박스 정리 중입니다. 잠시 뒤에 다시 시도하세요.'
  const cleaning = () => Response.json({error: warning}, {status: 409})
  reply('/api/conversations/spring/archive', cleaning)
  reply('/api/tasks/' + task.id + '/archive', cleaning)
  await open(chat + alone)
  await rightClickChat('Spring planting')
  ;(await element('nav [role=menuitem]', '대화 보관')).click()
  await visible('nav [role=alert]', warning)
  ;(await button('Task 보관')).click()
  await visible('aside [role=alert]', warning)
  reply('/api/conversations/spring/archive', () => {
    reply('/api/conversations', [{id: 'spring', title: 'Spring planting', repo: task.repo, archived: true}])
    return Response.json({ok: true})
  })
  const selected = () => [...document.querySelectorAll('nav .srow.cur')].map(row => (row.querySelector('.task-id') || row.querySelector('.t'))!.textContent)
  // The sidebar selects only the page the main area shows: a Task opened inside its conversation leaves the conversation selected.
  await element('aside [role="tablist"]')
  expect(selected()).toEqual(['Spring planting'])
  await rightClickChat('Spring planting')
  ;(await element('nav [role=menuitem]', '대화 보관')).click()
  await vi.waitFor(() => expect(document.querySelector('nav')?.textContent).not.toContain('Spring planting'))
  expect(location.pathname).toBe('/')
  // A Task must remain reachable without restoring its archived conversation.
  ;(await element('nav button', task.id)).click()
  await element('aside [role="tablist"]')
  expect(location.pathname).toBe(alone)
  expect(selected()).toEqual([task.id])
  await open(conversation({status:'working'}))
  await element('main h1', 'Spring planting')
  await rightClickChat('Spring planting')
  expect(document.querySelector('nav [role=menu]')).toBeNull()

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

it('일반에서 보관본과 지울 날을 보고, 골라 지우거나 모두 골라 지우기 전에 확인한다', async () => {
  const items = [task.id, 'spring'].map((id, index) => ({
    id, kind: index ? 'conversation' : 'task', title: index ? 'Spring planting' : task.title,
    project: task.repo, size: 512, archived_at: '2026-12-01T03:00:00.000000000Z',
  }))
  let stored = items
  let days = 0
  const deletes: unknown[] = []
  let idle = 600
  reply('/api/sandbox/settings', (options: RequestInit) => {
    if (options.method === 'PUT') idle = JSON.parse(String(options.body)).idle_seconds
    return Response.json({idle_seconds: idle})
  })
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
    stored = stored.filter(row => !body.ids.includes(row.id))
    return Response.json({ok: true})
  })
  await open('/')
  await openSection('일반')
  await element('#archives-heading', '2건')
  expect(document.querySelector('.archive-all')?.textContent).toContain('1KB')
  expect(document.querySelector('.set-dlg')?.textContent).not.toContain('지움')
  const seconds = await element('input[aria-label="샌드박스 대기 시간(초)"]') as HTMLInputElement
  expect(seconds.value).toBe('600')
  Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(seconds,'120')
  seconds.dispatchEvent(new Event('input',{bubbles:true}))
  ;(await button('저장')).click()
  await vi.waitFor(() => expect(idle).toBe(120))
  await vi.waitFor(() => expect(document.querySelector('.archive-days button')).toBeNull())
  const toggle = await element('input[aria-label="자동 정리"]') as HTMLInputElement
  toggle.click()
  ;(await button('저장')).click()
  await vi.waitFor(() => expect(days).toBe(30))
  await element('.archive-row', '12월 31일 지움')
  ;(await element('.archive-row', task.title)).querySelector('input')!.click()
  ;(await button('선택한 1건 지우기')).click()
  ;(await button('취소')).click()
  expect(deletes).toHaveLength(0)
  ;(await button('선택한 1건 지우기')).click()
  await element('[role="alertdialog"], dialog', '되살릴 수 없습니다')
  ;(await button('지우기')).click()
  await vi.waitFor(() => expect(deletes).toEqual([{ids: [task.id]}]))
  await element('#archives-heading', '1건')
  await vi.waitFor(() => expect(document.querySelector('nav')?.textContent).not.toContain(task.title))
  expect(document.querySelector('#archives-heading')?.textContent).not.toContain('선택한')
  ;(await element('input[aria-label="보관본 모두 고르기"]')).click()
  ;(await button('선택한 1건 지우기')).click()
  ;(await button('지우기')).click()
  await vi.waitFor(() => expect(deletes).toEqual([{ids: [task.id]}, {ids: ['spring']}]))
  await vi.waitFor(() => expect(document.querySelector('.archive-row')).toBeNull())
  await vi.waitFor(() => expect(document.querySelector('nav')?.textContent).not.toContain('Spring planting'))
  await open('/settings/general')
  expect((await element('input[aria-label="보관 일수"]') as HTMLInputElement).value).toBe('30')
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
    if (by === 'role') return Response.json({total:totals(3000,2100,100,120,1,2),rows:[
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
  expect(rows[0]).toEqual(['gptOpenAIAPI · 격리 모드에서 theora-srt · 보고됨', '2k', '500', '1.5k', '—', '80', '75%'])
  expect(rows[1]).toEqual(['opusAnthropicAPI · 격리 모드에서 theora-srt · 보고됨', '1k', '300', '600', '100', '40', '60%'])
  expect(rows[2]).toEqual(['jevtypesafeAPI · 격리 모드에서 theora-srt · 보고됨', '500', '500', '—', '—', '10', '—'])
  expect(document.querySelector('.usage-tiles')?.textContent).toContain('70%2.1k+')
  ;(await element('[aria-label="묶는 기준"] button', '계정')).click()
  await element('.set-dlg table', '연구용')
  expect(document.querySelector('.set-dlg table th')?.textContent).toBe('계정')
  expect(document.querySelector('.set-dlg tbody tr:nth-child(2)')?.textContent).toContain('openaiOpenAI · API 키')
  expect(document.querySelector('.set-dlg tbody tr:nth-child(3)')?.textContent).toContain('연구용Anthropic · API 키')
  expect(document.querySelector('.set-dlg table a')).toBeNull()
  ;(await element('[aria-label="묶는 기준"] button','역할')).click()
  await element('.usage-name b','대화')
  expect(document.querySelector('.usage-name')?.textContent).toContain('CLI · 에이전트 자체 격리 · 구독 한도 · 확인 불가 1건')
  await element('.usage-name','CLI · 격리 모드에서 theora-srt · 구독 한도 · 보고됨')
  await element('.usage-name','API + CLI · 격리 모드에서 theora-srt + 에이전트 자체 격리 · 구독 한도 · 보고됨')
  expect([...new Set(asked.map(q => q.get('by')))]).toEqual(['model', 'account','role'])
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
  await open(conversation({items:[ask], status:'asking', ask_kind:'question', pending}))
  const card = await element('.question-card')
  expect(document.querySelector('aside:not([inert])')).toBeNull()
  await element('nav button', '답 기다림')
  await vi.waitFor(() => expect(document.title).toContain('!'))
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
  conversation({items:[ask, {id:2, kind:'question', recorded_at:stamp, data:{id:'print',decision:'answer',answers}}]})
  sendEvent('question', {conversation:'spring',role:'answer'})
  const record = await element('.question-line.answered', '어떤 표지?')
  expect(document.querySelector('.question-card')).toBeNull()
  expect(Array.from(record.querySelectorAll('.question-answer'), a => a.querySelector('.question-ask')?.textContent)).toEqual(['표지 · 어떤 표지?','인쇄 · 무엇을 인쇄?','용지 · 어떤 용지?'])
  expect(Array.from(record.querySelectorAll('.question-pick b'), b => b.textContent)).toEqual(['빨강','지도','목차','모조지'])
  expect(record.textContent).not.toMatch(/파랑|초록|아트지/)
  await open(conversation({status:'asking', pending:{...pending, summary:'표지', questions:questions.slice(0,1)}}))
  const single = await element('.question-card')
  expect(single.querySelector('h3')?.textContent?.trim()).toBe('표지')
  expect(single.textContent).not.toMatch(/이전|다음/)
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
    expect(pre.closest('aside')?.querySelector('.phead')?.textContent).toBe(label)
  }
  const closed = async () => {
    await element('aside[inert]')
    expect(document.querySelector('aside:not([inert])')).toBeNull()
  }
  await open(conversation({items:[ask], status:'asking', ask_kind:'question', pending}))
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
  conversation({items:[ask], status:'asking', ask_kind:'question', pending})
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
  await open(conversation({items:[ask], status:'asking', ask_kind:'question', pending}))
  await element('.question-card')
  expect(document.querySelector('aside:not([inert])')).toBeNull()
  ;(await button('아래 미리보기')).click()
  await element('aside.sheet:not([inert]) pre', art('아래'))
})

it('새 대화에서 전체 권한을 고르면 그 대화를 만들 때 적용한다', async () => {
  const model = {provider:'openai', model:'fixture', effort:'medium',service_tier:'priority'}
  reply('/api/models/used', {models:[{...model,used:true,context_window:100000,efforts:['medium']}], problems:{}})
  reply('/api/conversations/defaults', {mode:'auto',model})
  reply('/api/projects/branch', {branch:''})
  reply('/api/folders', {path:'/', parent:'', folders:[{name:'notes', path:'/notes'}]})
  const create = vi.fn((req:RequestInit) => {
    if (req.method !== 'POST') return Response.json([])
    conversation({mode:'full', repo:'/notes'})
    return Response.json({id:'spring'})
  })
  reply('/api/conversations', create)
  await open('/')
  await button('권한 모드: 자동')
  const modes = await choices('권한 모드')
  expect(modes.map(row => row.textContent)).toEqual(['묻기','자동','전체 권한'])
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
  const input = await element('textarea[aria-label="메시지"]') as HTMLTextAreaElement
  Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, 'value')!.set!.call(input, '파일을 확인해 줘')
  input.dispatchEvent(new Event('input', {bubbles:true}))
  const send = await button('보내기')
  expect(send.getAttribute('aria-label')).toBe('보내기')
  expect(send.title).toBe('보내기 · Enter')
  send.click()
  await vi.waitFor(() => expect(location.pathname).toBe('/c/spring'))
  const posted = create.mock.calls.find(([req]) => req.method === 'POST')?.[0].body
  expect(JSON.parse(String(posted))).toMatchObject({mode:'full', repo:'/notes', model, text:'파일을 확인해 줘'})
})

it('프로젝트 없이 새 대화를 시작하고, Windows 앱에서는 시스템 폴더 선택 창으로 프로젝트를 고른다', async () => {
  const model = {provider:'openai', model:'fixture', effort:'medium'}
  reply('/api/models/used', {models:[{...model,used:true,context_window:100000,efforts:['medium']}], problems:{}})
  reply('/api/conversations/defaults', {mode:'auto',model})
  reply('/api/projects', [])
  reply('/api/projects/branch', {branch:'main'})
  const create = vi.fn((req:RequestInit) => {
    if (req.method !== 'POST') return Response.json([])
    conversation({repo:'/profile/theora-playground/1', playground:true})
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
    window.theoraDesktop = {quit:false, startup:false, repairing:'', helper:'', registration:'', connectionError:''}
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
    ;(await button('보내기')).click()
    await vi.waitFor(() => expect(location.pathname).toBe('/c/spring'))
    const posted = create.mock.calls.find(([req]) => req.method === 'POST')?.[0].body
    expect(JSON.parse(String(posted))).toMatchObject({repo:'', text:'실험해 보자'})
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
  await openSection('권한')
  await element('li','MCP는 거부 규칙만')
  await element('li','쓰기 허용은')
  expect(document.querySelector('.set-dlg form, .set-dlg input')).toBeNull()
  const add = await button('규칙 추가')
  add.focus()
  add.click()
  const dialog = await element('.s-dialog','규칙 추가')
  await vi.waitFor(() => expect(document.activeElement).toBe(dialog.querySelector('input')))
  const choices = (group: string) => Array.from(dialog.querySelectorAll(`[aria-label="${group}"] button`), b => b.textContent)
  expect(choices('동작')).toEqual(['파일 읽기','파일 쓰기','웹','MCP','Theora'])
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
  const row = await element('.set-dlg section[aria-label="사용자 규칙"] tr','github.com')
  expect(row.textContent).toContain('허용')

  const warning = '샌드박스 정리 중입니다. 잠시 뒤에 다시 시도하세요.'
  const desk = {name:'desk',command:['node','desk.cjs'],state:'idle'}
  const remote = {name:'remote',url:'https://example.test/mcp',state:'login'}
  reply('/api/health',{cleaning:true})
  reply('/api/mcp',() => Response.json({servers:[desk,remote]}))
  reply('/api/mcp/test',() => Response.json({error:warning},{status:409}))
  await open('/settings/mcp')
  ;(await button('desk 시험')).click()
  await visible('.set-dlg [role=alert]',warning)
  reply('/api/health',{cleaning:false})
  sendEvent('settings',{})
  reply('/api/mcp/test',() => {
    desk.state = 'ok'
    return Response.json({state:'ok',tools:[]})
  })
  ;(await button('desk 시험')).click()
  await visible('.mrow','연결됨')
  expect(document.body.textContent).not.toContain(warning)

  vi.spyOn(window,'open').mockReturnValue(null)
  for (const [action,state] of [['로그인','logging'],['로그인 취소','login']]) {
    const reason = action + ' 요청 실패'
    reply('/api/mcp/remote/login',() => Response.json({error:reason},{status:500}))
    ;(await button('remote '+action)).click()
    await visible('.set-dlg [role=alert]',reason)
    reply('/api/mcp/remote/login',() => {
      remote.state = state
      return Response.json({})
    })
    ;(await button('remote '+action)).click()
    await button(state === 'logging' ? 'remote 로그인 취소' : 'remote 로그인')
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
  await open('/')
  await openSection('스킬/플러그인')
  await element('.set-nav [aria-current]', '스킬/플러그인')
  await element('.kparts', '스킬 1: review · 규칙 1 · 시작 훅 1 · Theora가 쓰지 않음: 훅 PostToolUse')
  expect(document.querySelector('section[aria-label="스킬/플러그인"] p')).toBeNull()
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
  const desktop = {quit:false, startup:false, repairing:'', registration:'', connectionError:'', helper:''}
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

it('머리줄에서 정리 중 표시가 사라져도 샌드박스가 열릴 때까지 대화와 옆 막대에 준비 중을 보인다', async () => {
  reply('/api/health', {cleaning:true})
  reply('/api/conversations/spring/agents',{roles:[], tasks:[], background:[]})
  await open(conversation({status:'preparing', sandbox_pending:true})+'/panel/agents')
  await visible('.gnode .st','샌드박스 준비 중')
  await element('.working','샌드박스 준비 중')
  const stop = vi.fn(() => Response.json({ok:true}))
  reply('/api/conversations/spring/interrupt',stop)
  ;(await button('응답 멈춤')).click()
  await vi.waitFor(() => expect(stop).toHaveBeenCalledOnce())
  conversation({status:'working'})
  sendEvent('sandbox',{conversation:'spring'})
  await element('.head [role=status]', '샌드박스 정리 중')
  await element('.head .dot.run.pulse')
  await visible('.gnode .st','작업 중')
  await element('.working', '작업 중')
  conversation({status:'working', sandbox_pending:true})
  sendEvent('sandbox',{conversation:'spring'})
  await element('.working','샌드박스 준비 중')
  await element('.srow.cur .r','샌드박스 준비 중')
  await visible('.gnode .st','샌드박스 준비 중')
  ;(await button('패널 닫기')).click()
  await rightClickChat('Spring planting')
  expect(document.querySelector('nav [role=menu]')).toBeNull()
  await button('응답 멈춤')
  setWidth(360)
  await element('.ptop [role=status]', '샌드박스 정리 중')
  reply('/api/health', {cleaning:false})
  sendEvent('settings',{})
  await vi.waitFor(() => expect(document.body.textContent).not.toContain('샌드박스 정리 중'))
  await element('.working','샌드박스 준비 중')
  conversation({status:'working'})
  sendEvent('sandbox',{conversation:'spring'})
  await element('.working','작업 중')
  await element('.srow.cur .r','작업 중')
  await vi.waitFor(() => expect(document.body.textContent).not.toContain('샌드박스 준비 중'))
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

it('정리 오류는 받은편지함에 남고 현재 정리 문제와 사건 연결 상태만 본문에 보인다', async () => {
  const cause = '권한을 회수하지 못했습니다.'
  const reconnect = '콘솔 사건을 다시 연결하는 중'
  const errors = [{id:-1,read:false,recorded_at:stamp,text:'지난 세션 정리 실패: '+cause}]
  const show = (connectionError: string) => {
    window.theoraDesktop = {quit:false, startup:false, repairing:'', helper:'', registration:'', errors, connectionError}
    window.dispatchEvent(new Event('theora-desktop'))
  }
  try {
    show('')
    reply('/api/health', {cleanup_error:cause})
    await open(conversation({items:[]}))
    await visible('main [role="alert"]',cause)
    expect(document.querySelectorAll('main [role="alert"]')).toHaveLength(1)
    reply('/api/health', {ok:true})
    sendEvent('settings',{})
    await vi.waitFor(() => expect(document.querySelector('main [role="alert"]')).toBeNull())
    show(reconnect)
    await visible('main [role="alert"]',reconnect)
    setWidth(400)
    show('')
    await vi.waitFor(() => expect(document.querySelector('main [role="alert"]')).toBeNull())
    setWidth(1440)
    await openSection('일반')
    window.theoraDesktop = {...window.theoraDesktop!, helperError:'설치 프로그램을 다시 실행하세요'}
    window.dispatchEvent(new Event('theora-desktop'))
    await visible('.desktop-repair [role=alert]', '설치 프로그램을 다시 실행하세요')
    ;(await button('허용')).click()
    await element('.s-dialog','토큰이 든 설정 파일')
    ;(await button('취소')).click()
    ;(await button('설정 닫기')).click()
    ;(await element('button.srow','받은편지함')).click()
    await element('.irow',cause)
  } finally {
    delete window.theoraDesktop
    window.dispatchEvent(new Event('theora-desktop'))
  }
})

it('접속이 만료되면 서버가 보낸 기기별 로그인 안내를 표시한다', async () => {
  await open(conversation({items:[]}))
  const message = '시험 콘솔의 새 주소를 받으세요. 폰용 코드도 새로 발급됩니다.'
  reply('/api/health', () => Response.json({error:message}, {status:401}))
  sendEvent('settings', {})
  await visible('.login-required [role="alert"]', message)
})
