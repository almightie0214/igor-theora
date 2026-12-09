import { expect, it, vi } from 'vitest'
import { button, element, open, reply, sendEvent } from './console_fixture'

it('순서 저장과 재조회가 모두 실패하면 서버가 마지막으로 보여 준 계정 순서를 복원한다', async () => {
  const ids = ['codex-2','codex','codex-3']
  const accounts = ids.map(account => ({provider:'codex',account,logged_in:true,kind:'key'}))
  let failRead = false
  reply('/api/accounts',() => failRead ? Response.json({error:'재조회 실패'},{status:503}) :
    Response.json({providers:[{id:'codex',name:'Codex'}],accounts}))
  let rejectOrder: () => void = () => {}
  reply('/api/accounts/order',() => new Promise<Response>(resolve => {
    rejectOrder = () => {failRead=true; resolve(Response.json({error:'순서 저장 실패'},{status:500}))}
  }))
  await open('/settings/accounts')
  const handle = await button('codex-2 순서 변경')
  handle.focus()
  const names = () => [...document.querySelectorAll('.account-who b')].map(node => node.textContent)
  handle.dispatchEvent(new KeyboardEvent('keydown',{key:'ArrowDown',altKey:true,bubbles:true}))
  expect(names()).toEqual(['codex','codex-2','codex-3'])
  await Promise.resolve()
  rejectOrder()
  await element('main [role=alert]','재조회 실패')
  expect(names()).toEqual(ids)
})

it('로그인 실패를 본 창을 닫으면 계정 추가 창을 다시 열 때 실패가 지워져 있다', async () => {
  const failed = '로그인 시간이 만료되었습니다'
  const base = {provider:'xai',url:'https://example.invalid/device',code:'CODE'}
  let login: {provider:string; url?:string; code?:string; error?:string} | undefined = {provider:'xai',error:failed}
  reply('/api/accounts',() => Response.json({providers:[{id:'xai',name:'xAI',login:true}],accounts:[],login}))
  const clear = vi.fn(() => {login=undefined; return Response.json({ok:true})})
  reply('/api/accounts/login?failed=xai',clear)
  reply('/api/accounts/login',(req:RequestInit) => {
    expect(req.method).toBe('POST')
    login=base
    return Response.json(base)
  })
  await open('/settings/accounts')
  ;(await button('계정 추가')).click()
  await element('.provider-choice',failed)
  ;(await button('취소')).click()
  await vi.waitFor(() => expect(document.querySelector('dialog')).toBeNull())
  expect(clear).toHaveBeenCalledTimes(1)
  ;(await button('계정 추가')).click()
  const start = await button('xAI 구독 로그인')
  expect(document.querySelector('dialog')?.textContent).not.toContain(failed)
  start.click()
  await element('dialog code','CODE')
  login={provider:'xai',error:failed}
  sendEvent('settings',{})
  await element('dialog [role=alert]',failed)
  ;(await button('취소')).click()
  await vi.waitFor(() => expect(document.querySelector('dialog')).toBeNull())
  expect(clear).toHaveBeenCalledTimes(2)
  ;(await button('계정 추가')).click()
  await button('xAI 구독 로그인')
  expect(document.querySelector('dialog')?.textContent).not.toContain(failed)
})
