import {expect,it,vi} from 'vitest'
import {button,element,open,reply,setWidth} from './console_fixture'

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

it.each([true,false])('ChatGPT 직접 연결의 안내와 로그인 취소를 확인한다 (기기 코드 %s)',async device => {
  if (device) setWidth(390)
  const providers = [{id:'codex-cli',name:'Codex',transport:'cli'},{id:'codex',name:'ChatGPT (codex)'},{id:'openai',name:'OpenAI',key:true}]
    .map(p => ({...p,group:'openai',group_name:'OpenAI'}))
  let login: {provider:string; url:string; code?:string} | undefined
  reply('/api/accounts',()=>Response.json({providers,accounts:[],login}))
  reply('/api/accounts/login',(req:RequestInit)=>{
    if (req.method==='DELETE') {login=undefined; return Response.json({ok:true})}
    expect(JSON.parse(String(req.body))).toEqual({provider:'codex',device})
    login={provider:'codex',url:'https://auth.openai.com/',code:device?'123456':undefined}
    return Response.json(login)
  })
  await open('/settings/accounts')
  await element('.s-group','비공식')
  if (!device) {
    ;(await button('계정 추가')).click()
    await element('dialog .provider-pick', 'OpenAI')
    expect(Array.from(document.querySelectorAll('dialog .provider-pick b'), b => b.textContent)).toEqual(['OpenAI', '사용자 지정'])
    expect(Array.from(document.querySelectorAll('dialog footer button'), b => b.textContent?.trim())).toEqual(['취소'])
    ;(await element('dialog .provider-pick', 'OpenAI')).click()
    await element('dialog .provider-pick', 'Codex')
    expect(Array.from(document.querySelectorAll('dialog .provider-pick b'), b => b.textContent)).toEqual(['Codex', 'ChatGPT (codex)', 'OpenAI'])
    expect(Array.from(document.querySelectorAll('dialog footer button'), b => b.textContent?.trim())).toEqual(['뒤로'])
    ;(await button('뒤로')).click()
    ;(await button('취소')).click()
  }
  ;(await button('ChatGPT 구독 추가')).click()
  await element('dialog','공식 Codex CLI')
  expect(Array.from(document.querySelectorAll('dialog footer button'), b => b.textContent?.trim())).toEqual(['취소'])
  await element('dialog','공식 API 키')
  ;(await button(device?'기기 코드 로그인':'브라우저 로그인')).click()
  await element('dialog a','로그인 페이지 열기')
  if (device) await element('dialog code','123456')
  ;(await button('취소')).click()
  await vi.waitFor(()=>expect(login).toBeUndefined())
})
