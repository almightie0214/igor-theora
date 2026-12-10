import { expect, it, vi } from 'vitest'
import { button, conversation, element, open, reply, sendEvent } from './console_fixture'

const choices = [
  {provider:'claude',model:'spring',shown:true,efforts:['low']},
  {provider:'codex',model:'fixture',shown:false,efforts:['low','medium','high']},
  {provider:'codex',model:'autumn',shown:false,efforts:['low']},
  {provider:'coral',model:'winter',shown:false,efforts:['high']},
]

it('기존 대화에서는 고른 모델과 현재 모델의 모든 effort를 표시한다', async () => {
  reply('/api/conversations/models',{default:null,models:choices,problems:{}})
  await open(conversation())
  const select = await element('select[aria-label="대화 모델"]','spring') as HTMLSelectElement
  expect(Array.from(select.options,o => o.value)).toEqual(['claude/spring','codex/fixture'])
  expect(Array.from(select.querySelectorAll('optgroup'),g => g.label)).toEqual(['claude','codex'])
  expect(select.value).toBe('codex/fixture')
  const effort = await element('select[aria-label="effort"]') as HTMLSelectElement
  expect(Array.from(effort.options,o => o.value)).toEqual(['low','medium','high'])
  expect(effort.value).toBe('medium')
  reply('/api/conversations/models',{default:null,models:[choices[1],choices[0]],problems:{}})
  await open('/')
  const fresh = await element('select[aria-label="대화 모델"]','spring') as HTMLSelectElement
  expect(Array.from(fresh.options,o => o.value)).toEqual(['claude/spring'])
  reply('/api/conversations/models',{default:null,models:choices.slice(1),problems:{}})
  sendEvent('settings',{})
  await vi.waitFor(() => expect(fresh.value).toBe('codex/fixture'))
  expect(Array.from(fresh.options,o => o.value)).toEqual(['codex/fixture'])
})

it('설정에서 공급자별 모델을 바로 체크하고 저장 실패 시 서버 값으로 되돌린다', async () => {
  const models = choices.slice(0,3).map(m => ({...m}))
  let problems: Record<string,string> = {coral:'목록 조회 실패'}
  reply('/api/conversations/models',() => Response.json({default:{...choices[0],effort:'low'},models,problems}))
  reply('/api/accounts',{providers:[{id:'claude',name:'Claude'},{id:'codex',name:'Codex'},{id:'coral',name:'Coral'}],accounts:[]})
  reply('/api/models',[])
  reply('/api/settings/roles',{roles:{assistant:[],reader:[],judge:[],implementer:[],reviewer:[],orchestrator:[]},cached_providers:[]})
  let finish!: (ok:boolean) => void
  const save = vi.fn(async (req:RequestInit) => {
    const ok = await new Promise<boolean>(resolve => {finish = resolve})
    if (!ok) return Response.json({error:'저장 실패'},{status:400})
    models[1].shown = JSON.parse(String(req.body)).shown
    return Response.json({ok:true})
  })
  reply('/api/settings/chat-models',save)
  const retry = vi.fn(() => {problems = {}; return Response.json({models:[]})})
    .mockImplementationOnce(() => {
      problems = {coral:'공급자 응답 지연'}
      return Response.json({models:[],error:problems.coral})
    })
  reply('/api/models/refresh',retry)
  await open('/settings/models')
  const fixed = await element('section[aria-label="Claude"] input') as HTMLInputElement
  expect(fixed.checked && fixed.disabled).toBe(true)
  expect(fixed.title).toContain('기본')
  const label = await element('section[aria-label="Codex"] label','fixture')
  const box = label.querySelector('input')!
  expect(box.checked).toBe(false)
  box.click()
  await vi.waitFor(() => expect(box.checked && box.disabled).toBe(true))
  const req = save.mock.calls[0][0]
  expect(req.method).toBe('PUT')
  expect(JSON.parse(String(req.body))).toEqual({provider:'codex',model:'fixture',shown:true})
  finish(true)
  await vi.waitFor(() => expect(box.checked && !box.disabled).toBe(true))
  box.click()
  await vi.waitFor(() => expect(!box.checked && box.disabled).toBe(true))
  finish(false)
  await element('section[aria-label="Codex"] [role="alert"]','저장 실패')
  await vi.waitFor(() => expect(box.checked && !box.disabled).toBe(true))
  models.length = 0
  sendEvent('settings',{})
  await vi.waitFor(() => expect(document.querySelector('section[aria-label="Claude"]')).toBeNull())
  await element('h2','대화에서 고를 모델')
  await element('section[aria-label="Coral"] [role="alert"]','목록 조회 실패')
  ;(await button('Coral 모델 다시 조회')).click()
  await element('section[aria-label="Coral"] [role="alert"]','공급자 응답 지연')
  ;(await button('Coral 모델 다시 조회')).click()
  await vi.waitFor(() => expect(document.querySelector('section[aria-label="Coral"]')).toBeNull())
  expect(retry).toHaveBeenCalledTimes(2)
})
