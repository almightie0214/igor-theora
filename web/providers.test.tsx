import {expect,it,vi} from 'vitest'
import {button,element,open,reply,sendEvent,setWidth} from './console_fixture'

it('사용자 지정 주소에 키 없는 계정과 API 키를 등록하고, 역할에서 쓰는 주소는 삭제 오류를 표시한다',async () => {
  const id = 'custom:local'
  const endpoint = {id,base_url:'http://localhost:11434/v1',format:'chat_completions'}
  let list: typeof endpoint[] = []
  let inUse = true
  const keys:string[] = []
  reply('/api/settings/providers',(req:RequestInit) => {
    if (req.method === 'PUT') {
      const next = JSON.parse(String(req.body)).custom_providers
      if (!next.length && inUse) return Response.json({error:'먼저 역할에서 빼세요'},{status:400})
      list = next
    }
    return Response.json({custom_providers:list})
  })
  reply('/api/accounts',(req:RequestInit) => {
    if (req.method === 'POST') {
      const body = JSON.parse(String(req.body))
      if (body.provider === id) keys.push(body.key)
      return Response.json({ok:true})
    }
    return Response.json({providers:list.map(p => ({...p,name:p.id,group:p.id,group_name:p.id,key:true,optional_key:true})),
      accounts:keys.map((key,i) => ({provider:id,account:id+i,logged_in:true,kind:key?'key':'no_key'}))})
  })
  reply('/api/accounts/refresh',{errors:{}})
  await open('/settings/accounts')
  const add = await button('계정 추가')
  await vi.waitFor(() => expect(add.disabled).toBe(false))
  expect(Array.from(document.querySelectorAll('section[aria-label="계정"] button'), b => b.textContent?.trim())).not.toContain('주소 추가')
  add.click()
  ;(await element('dialog .provider-pick','사용자 지정')).click()
  ;(await element('dialog .provider-pick','사용자 지정 API')).click()
  await element('dialog form')
  expect(Array.from(document.querySelectorAll('dialog footer button'), b => b.textContent?.trim())).toEqual(['뒤로', '저장'])
  const form = await element('dialog form') as HTMLFormElement
  const formats = form.querySelector('select')!
  expect(Array.from(formats.options,o=>o.value)).toEqual(['responses','chat_completions','messages','gemini'])
  formats.value = endpoint.format
  form.querySelector<HTMLInputElement>('[name=id]')!.value='local'
  form.querySelector<HTMLInputElement>('[name=url]')!.value=endpoint.base_url
  const save = await button('저장')
  await vi.waitFor(() => expect(save.disabled).toBe(false))
  save.click()
  await element('.s-row',endpoint.base_url)
  expect(list).toEqual([endpoint])
  for (const key of ['', 'fixture']) {
    ;(await button('계정 추가')).click()
    ;(await element('dialog .provider-pick','사용자 지정')).click()
    ;(await element('dialog .provider-pick',id)).click()
    const field = await element('dialog input[type=password]') as HTMLInputElement
    field.value = key
    ;(await button('저장')).click()
    await element('.s-account', key ? 'API 키' : '키 없음')
    expect(field.value).toBe('')
  }
  expect(keys).toEqual(['','fixture'])
  ;(await button(id+' 주소 삭제')).click()
  await element('[role=alert]','먼저 역할에서 빼세요')
  inUse=false
  ;(await button(id+' 주소 삭제')).click()
  await vi.waitFor(()=>expect(document.body.textContent).not.toContain(endpoint.base_url))
  expect(list).toEqual([])
})

it('ACP 명령과 인자를 별도로 등록하고 공식 CLI 로그인과 자체 격리를 표시한다',async () => {
  let list:unknown[] = []
  let login:unknown
  reply('/api/settings/providers',(req:RequestInit) => {
    if(req.method==='PUT') list=JSON.parse(String(req.body)).custom_providers
    return Response.json({custom_providers:list})
  })
  reply('/api/accounts',(req:RequestInit)=>{
    if(req.method==='POST'){login=JSON.parse(String(req.body));return Response.json({ok:true})}
    return Response.json({providers:[{id:'agy',name:'Antigravity',transport:'cli',group:'google',group_name:'Google'}],accounts:[{account:'agy',provider:'agy',kind:'cli',logged_in:true}]})
  })
  reply('/api/accounts/refresh',{errors:{}})
  await open('/settings/accounts')
  await element('.s-group','에이전트 자체 격리')
  ;(await button('계정 추가')).click()
  ;(await element('dialog .provider-pick','사용자 지정')).click()
  ;(await element('dialog .provider-pick','사용자 지정 ACP')).click()
  const form=await element('dialog form') as HTMLFormElement
  form.querySelector<HTMLInputElement>('[name=id]')!.value='local'
  form.querySelector<HTMLInputElement>('[name=command]')!.value='opencode'
  form.querySelector<HTMLTextAreaElement>('[name=args]')!.value='acp\nwith spaces'
  const saveAcp = await button('저장')
  await vi.waitFor(() => expect(saveAcp.disabled).toBe(false))
  saveAcp.click()
  await element('.s-row','opencode acp with spaces')
  expect(list).toEqual([{id:'acp:local',command:'opencode',args:['acp','with spaces']}])
  ;(await button('acp:local 명령 삭제')).click()
  await vi.waitFor(()=>expect(list).toEqual([]))
  ;(await button('계정 추가')).click()
  ;(await element('dialog .provider-pick','Google')).click()
  await button('공식 CLI 로그인')
  expect(Array.from(document.querySelectorAll('dialog footer button'), b => b.textContent?.trim())).toEqual(['뒤로', '공식 CLI 로그인'])
  ;(await button('공식 CLI 로그인')).click()
  await vi.waitFor(()=>expect(login).toEqual({provider:'agy'}))
})

it.each([
  ['claude-cli','Claude Code','theora-srt','Claude Code · 구독 한도','anthropic','Anthropic'],
  ['codex-cli','Codex','agent','Codex · 구독 한도 · 에이전트 자체 격리','openai','OpenAI'],
])('%s 구독을 추가하고 격리·한도·계정별 순서와 제거를 표시한다', async (id,name,isolation,label,group,group_name) => {
  const accounts=[id]
  reply('/api/accounts',(req:RequestInit)=>{
    if(req.method==='POST') {
      expect(JSON.parse(String(req.body))).toEqual({provider:id})
      accounts.push(id+'-2')
      return Response.json({ok:true})
    }
    return Response.json({providers:[{id,name,transport:'cli',isolation,multi_account:true,group,group_name}],
      accounts:accounts.map(account=>({account,provider:id,kind:'cli',logged_in:true,credits:'10',windows:[{label:'5시간',remaining_percent:35}]}))})
  })
  reply('/api/accounts/refresh',{errors:{}})
  reply('/api/accounts/'+id+'-2',(req:RequestInit)=>{
    expect(req.method).toBe('DELETE')
    accounts.pop()
    return Response.json({provider:id})
  })
  await open('/settings/accounts')
  await element(`.s-group[aria-label="${group_name}"] .s-account`,label)
  await element('.s-account','잔액 10')
  await element('.s-account','구독 한도')
  await element('.qbar','35% 남음')
  ;(await button('계정 추가')).click()
  ;(await button(group_name)).click()
  await element('dialog','별도 계정')
  ;(await button('공식 CLI 로그인')).click()
  await element('.s-account',id+'-2')
  await element(`[aria-label="${id}-2 순서 변경"]`)
  ;(await button(id+'-2 제거')).click()
  ;(await button('제거')).click()
  await vi.waitFor(()=>expect(document.body.textContent).not.toContain(id+'-2'))
  expect(accounts).toEqual([id])
})

it('ChatGPT 구독의 기기 코드를 보고 로그인을 취소한다',async () => {
  setWidth(390)
  const providers = [{id:'codex-cli',name:'Codex',transport:'cli'},{id:'codex',name:'ChatGPT (codex)'},{id:'openai',name:'OpenAI',key:true}]
    .map(p => ({...p,group:'openai',group_name:'OpenAI'}))
  let login: {provider:string; url:string; code?:string} | undefined
  reply('/api/accounts',()=>Response.json({providers,accounts:[],login}))
  reply('/api/accounts/login',(req:RequestInit)=>{
    if (req.method==='DELETE') {login=undefined; return Response.json({ok:true})}
    expect(JSON.parse(String(req.body))).toEqual({provider:'codex',device:true})
    login={provider:'codex',url:'https://auth.openai.com/',code:'123456'}
    return Response.json(login)
  })
  await open('/settings/accounts')
  await element('.s-group','비공식')
  ;(await button('ChatGPT 구독 추가')).click()
  await element('dialog','공식 Codex CLI')
  await element('dialog','공식 API 키')
  await button('브라우저 로그인')
  ;(await button('기기 코드 로그인')).click()
  await element('dialog a','로그인 페이지 열기')
  await element('dialog code','123456')
  ;(await button('취소')).click()
  await vi.waitFor(()=>expect(login).toBeUndefined())
})

it('Anthropic에서 Claude Code와 API 키를 유지하고 Claude 구독은 브라우저로 직접 연결한다', async () => {
  const providers = [{id:'claude-cli',name:'Claude Code',transport:'cli'}, {id:'claude',name:'Claude',transport:'direct'}, {id:'anthropic',name:'Anthropic',key:true}]
    .map(p => ({...p,group:'anthropic',group_name:'Anthropic'}))
  const accounts = [{account:'claude-cli',provider:'claude-cli',kind:'cli',logged_in:true},{account:'anthropic',provider:'anthropic',kind:'key',logged_in:true}]
  let login: {provider:string; url:string} | undefined
  reply('/api/accounts',() => Response.json({providers,accounts,login}))
  reply('/api/accounts/login',(req:RequestInit) => {
    expect(JSON.parse(String(req.body))).toEqual({provider:'claude',device:false})
    login = {provider:'claude',url:'https://claude.com/cai/oauth/authorize'}
    return Response.json(login)
  })
  await open('/settings/accounts')
  await element('.s-account','Claude Code')
  ;(await button('계정 추가')).click()
  ;(await element('dialog .provider-pick','Anthropic')).click()
  ;(await element('dialog .provider-pick','구독 로그인')).click()
  await element('.s-dialog','비공식 방식')
  expect(document.querySelector('.s-dialog')?.textContent).not.toContain('기기 코드')
  ;(await button('브라우저 로그인')).click()
  expect((await element('dialog a','로그인 페이지 열기') as HTMLAnchorElement).hostname).toBe('claude.com')
  login = undefined
  accounts.push({account:'claude',provider:'claude',kind:'subscription',logged_in:true})
  sendEvent('settings',{})
  const row = await element('.s-account','Claude 구독 · 직접 연결')
  expect(row.textContent).not.toContain('잔액 조회')
  expect(document.querySelectorAll('.s-account')).toHaveLength(3)
  await vi.waitFor(() => expect(document.querySelector('.s-dialog')).toBeNull())
})

it('Anthropic API 키 행에 해당 조직과 잔액만 보이고 잔액에서 연결·갱신·해제한다',async () => {
  const sessions:string[] = []
  const team = {id:'team',organizations:[{uuid:'org-b',name:'Team B'},{uuid:'org-a',name:'Team A'}]}
  let connected = false
  let credits = ''
  let organizationKnown = false
  reply('/api/accounts',() => Response.json({providers:[{id:'anthropic',name:'Anthropic',transport:'direct',group:'anthropic',group_name:'Anthropic',key:true}],
    accounts:['a','b'].map(key => ({account:key,provider:'anthropic',kind:'key',logged_in:true,organization_id:organizationKnown ? 'org-'+key : undefined,credits: key === 'a' ? credits : '',windows:[]})),
    consoles:connected ? [team] : []}))
  reply('/api/accounts/console',(req:RequestInit) => {
    const session = JSON.parse(String(req.body)).session_key
    if (session === 'expired') return Response.json({error:'Claude Console 로그인이 만료되었습니다'},{status:400})
    sessions.push(session)
    connected = true
    return Response.json(team)
  })
  reply('/api/accounts/refresh',() => {
    organizationKnown = true
    credits = sessions.length === 1 ? '$12.34' : '$8.00'
    return Response.json({errors:{}})
  })
  reply('/api/accounts/console/team',(req:RequestInit) => {
    expect(req.method).toBe('DELETE')
    connected = false
    return Response.json({ok:true})
  })
  const sent:string[] = []
  const original = window.chrome
  try {
    await open('/settings/accounts')
    const group = await element('.s-group[aria-label="Anthropic"]','잔액 조회')
    expect(group.querySelector('input')).toBeNull()
    expect(group.textContent).not.toContain('Claude Console')
    ;(await button('잔액 조회')).click()
    const field = await element('.s-dialog input[type=password]') as HTMLInputElement
    field.value = 'expired'
    ;(await button('연결')).click()
    await element('[role=alert]','만료')
    expect(field.value).toBe('')
    field.value = 'pasted'
    ;(await button('연결')).click()
    const row = await element('.s-account','$12.34')
    expect(row.textContent).toContain('Team A')
    expect(row.textContent).not.toContain('Team B')
    expect(group.querySelectorAll('.s-row')).toHaveLength(2)
    expect(group.textContent?.match(/Team A/g)).toHaveLength(1)
    expect(group.textContent).not.toContain('Claude Console')
    expect(document.querySelector('input[type=password]')).toBeNull()

    window.chrome = {...original, webview:{postMessage: message => sent.push(message)}}
    window.theoraDesktop = {quit:false, startup:false, repairing:'', helper:'', registration: '', hotkey: '', connectionError:''}
    window.dispatchEvent(new Event('theora-desktop'))
    ;(await button('잔액 $12.34')).click()
    ;(await button('다시 연결')).click()
    await button('로그인 창에서 진행 중…')
    expect(sent).toContain('anthropic-console')
    expect(document.querySelector('input[type=password]')).toBeNull()
    window.dispatchEvent(new CustomEvent('theora-anthropic-console',{detail:{error:'로그인 창을 닫아 로그인하지 않았습니다'}}))
    await element('[role=alert]','창을 닫아')
    ;(await button('다시 연결')).click()
    await button('로그인 창에서 진행 중…')
    window.dispatchEvent(new CustomEvent('theora-anthropic-console',{detail:{session_key:'from-window'}}))
    ;(await button('잔액 $8.00')).click()
    expect(sessions).toEqual(['pasted','from-window'])
    ;(await button('연결 해제')).click()
    await vi.waitFor(() => expect(group.textContent).not.toContain('Team A'))
    expect(group.textContent).not.toContain('Team B')
    expect(row.textContent).toContain('잔액 조회')
    expect(row.textContent).not.toContain('$8.00')
    expect(group.querySelectorAll('.s-account')).toHaveLength(2)

    // A key with no previous lookup can use a saved login without signing in again.
    connected = true
    organizationKnown = false
    await open('/settings/accounts')
    ;(await button('잔액 조회')).click()
    await element('.s-account','Team A')
    expect(document.querySelector('.s-dialog')).toBeNull()
    expect(sessions).toEqual(['pasted','from-window'])
  } finally {
    window.chrome = original
    delete window.theoraDesktop
  }
})
