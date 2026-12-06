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
  expect(Array.from(root.querySelectorAll('button'), b => b.textContent)).toEqual(['이번만 허용','거부'])
})
