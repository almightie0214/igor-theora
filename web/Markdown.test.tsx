import { renderToStaticMarkup } from 'react-dom/server'
import { expect, it } from 'vitest'
import { Markdown } from './Markdown'

it('renders safe links, literal HTML and fenced code', () => {
  const root = document.createElement('div')
  root.innerHTML = renderToStaticMarkup(<Markdown text={'[안전](https://example.com) [위험](javascript:alert) <img src=x>\n\n```go\n<x>\n```'}/>)
  expect(root.querySelectorAll('a')).toHaveLength(1)
  expect(root.querySelector('a')?.rel).toBe('noopener noreferrer')
  expect(root.querySelector('img')).toBeNull()
  expect(root.querySelector('pre code')?.textContent).toBe('<x>')
})
it('renders a table with inline formatting', () => {
  const html = renderToStaticMarkup(<Markdown text={'| 이름 | 값 |\n| --- | --- |\n| **회차** | 2 |'}/>)
  expect(html).toContain('<th>이름</th>')
  expect(html).toContain('<td><strong>회차</strong></td>')
})
