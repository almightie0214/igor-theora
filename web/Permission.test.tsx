import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { renderToStaticMarkup } from 'react-dom/server'
import { expect, it } from 'vitest'
import { Permission } from './Permission'

it('shows the full environment and reason for a one-time approval', () => {
  const env = {LABEL: '가'.repeat(160), COLOR: 'blue'}
  const p = {id:'p', action:'shell', target:'echo ok', tool:'shell', rule:null, summary:'…', env, reason:'모델이 준 환경 변수'}
  const root = document.createElement('div')
  root.innerHTML = renderToStaticMarkup(<Permission p={p} conversation="C-1" mode="auto" repo="." refresh={() => {}}/>)
  expect(root.textContent).toContain(p.reason)
  for (const [name,value] of Object.entries(env)) expect(root.textContent).toContain(`${name}=${value}`)
  expect(Array.from(root.querySelectorAll('button'), b => b.textContent)).toEqual(['이번만 허용','거부…'])
})

it('shows the committed project contract in a collapsed row before registration', () => {
  const p = {id:'p', action:'theora', target:'task_add', tool:'task_add', rule:null, summary:'',
    spec:{outcome:'원문 보존', criteria:[], out_of_scope:[], constraints:[], base:'main'},
    contract_name:'AGENTS.md', contract_text:'go test ./...'}
  const root = document.createElement('div')
  root.innerHTML = renderToStaticMarkup(<Permission p={p} conversation="C-1" mode="auto" repo="." refresh={() => {}}/>)
  const row = Array.from(root.querySelectorAll('tr')).find(r => r.querySelector('th')?.textContent === '프로젝트 계약')
  expect(row?.querySelector('details:not([open]) > summary')?.textContent).toBe(p.contract_name)
  expect(row?.querySelector('details > pre')?.textContent).toBe(p.contract_text)
})

it('opens the deny form in a dialog instead of growing the card', async () => {
  (globalThis as {IS_REACT_ACT_ENVIRONMENT?: boolean}).IS_REACT_ACT_ENVIRONMENT = true
  const p = {id:'p', action:'shell', target:'echo ok', tool:'shell', rule:null, summary:'…', reason:'r'}
  const host = document.body.appendChild(document.createElement('div'))
  const root = createRoot(host)
  await act(async () => root.render(<Permission p={p} conversation="C-1" mode="auto" repo="." refresh={() => {}}/>))
  await act(async () => Array.from(host.querySelectorAll('button')).find(b => b.textContent === '거부…')!.click())
  expect(host.querySelector('input[aria-label="거부 이유"]')?.closest('dialog[aria-modal="true"]')).toBeTruthy()
  act(() => root.unmount())
})
