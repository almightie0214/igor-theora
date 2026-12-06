import { flushSync } from 'react-dom'
import { createRoot } from 'react-dom/client'
import { expect, it, vi } from 'vitest'
import { Commands } from './Commands'
import type { Session } from './detail'

it('filters the visible commands by failure, running state and truncated output', async () => {
  const session: Session = {id:1, role:'implementer', piece:'p1', started_at:'now', ended_at:null,
    context_tokens:null, context_window:null, context_usage:null, tokens:null, cache_percent:null}
  function command(id: number, command: string, exit_code: number | null, stopped = '', truncated = false) {
    return {id, command, exit_code, stopped, truncated, output_tail:[], output_bytes:0}
  }
  const commands = [
    command(1, 'successful', 0), command(2, 'failed', 1, '', true),
    command(3, 'running', null), command(4, 'timed out', null, 'timeout'),
  ]
  vi.stubGlobal('fetch', async () => Response.json({commands}))
  const container = document.createElement('div')
  const root = createRoot(container)
  const visible = () => commands.map(c => c.command).filter(name => container.textContent?.includes(name)).sort()
  try {
    flushSync(() => root.render(<Commands task="T-1" sessions={[session]} version={1} round={1}/>))
    await vi.waitFor(() => expect(visible()).toEqual(['failed', 'running', 'successful', 'timed out']))
    for (const [label, want] of [['실패', ['failed', 'timed out']], ['도는 중', ['running']], ['잘림', ['failed']]] as const) {
      const control = Array.from(container.querySelectorAll('button')).find(b => b.textContent?.includes(label))
      expect(control).toBeDefined()
      flushSync(() => control!.click())
      expect(visible()).toEqual(want)
    }
    flushSync(() => root.render(<Commands task="T-1" sessions={[{...session, ended_at:'later'}]} version={1} round={1}/>))
    const running = Array.from(container.querySelectorAll('button')).find(b => b.textContent?.includes('도는 중'))
    flushSync(() => running!.click())
    expect(visible()).toEqual([])
  } finally {
    root.unmount()
    vi.unstubAllGlobals()
  }
})
