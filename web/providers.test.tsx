import {expect,it,vi} from 'vitest'
import {button,element,open,reply} from './console_fixture'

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
    return Response.json({providers:list.map(p => ({...p,name:p.id,key:true,optional_key:true})),
      accounts:keys.map((key,i) => ({provider:id,account:id+i,logged_in:true,kind:key?'key':'no_key'}))})
  })
  reply('/api/accounts/refresh',{errors:{}})
  await open('/settings/accounts')
  const add = await button('주소 추가')
  await vi.waitFor(() => expect(add.disabled).toBe(false))
  add.click()
  const form = await element('dialog form') as HTMLFormElement
  const formats = form.querySelector('select')!
  expect(Array.from(formats.options,o=>o.value)).toEqual(['responses','chat_completions','messages','gemini'])
  formats.value = endpoint.format
  form.querySelector<HTMLInputElement>('[name=id]')!.value='local'
  form.querySelector<HTMLInputElement>('[name=url]')!.value=endpoint.base_url
  ;(await button('저장')).click()
  await element('.s-row',endpoint.base_url)
  expect(list).toEqual([endpoint])
  for (const key of ['', 'fixture']) {
    ;(await button('계정 추가')).click()
    ;(await button(id+' API 키')).click()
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
