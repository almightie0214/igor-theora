import { afterEach, expect, it, vi } from 'vitest'
import { connectEvents, streamText } from './events'

class FakeSource extends EventTarget {
  static instances: FakeSource[] = []
  closed = false
  onerror?: () => void
  readonly url: string

  constructor(url: string) {
    super()
    this.url = url
    FakeSource.instances.push(this)
  }

  close() { this.closed = true }

  emit(kind: string, id: number, task = 'a', count = 0) {
    const data = kind === 'reset' ? id : kind === 'ready' ? count : { task }
    this.dispatchEvent(new MessageEvent(kind, { data: JSON.stringify(data), lastEventId: String(id) }))
  }
}

class Visibility extends EventTarget {
  hidden = false
  change(hidden: boolean) {
    this.hidden = hidden
    this.dispatchEvent(new Event('visibilitychange'))
  }
}

function setup() {
  vi.useFakeTimers()
  const doc = new Visibility()
  vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response('{}')))
  vi.stubGlobal('document', doc)
  vi.stubGlobal('EventSource', FakeSource)
  vi.stubGlobal('requestAnimationFrame', (fn: () => void) => setTimeout(fn, 16))
  vi.stubGlobal('cancelAnimationFrame', clearTimeout)
  const hooks = {
    currentConversation: () => 'C-1', stream: vi.fn(), conversations: vi.fn(),
    currentTask: () => 'a', refreshState: vi.fn(), refreshDetail: vi.fn(),
    reset: vi.fn(), connection: vi.fn(),
  }
  const stop = connectEvents(hooks)
  const first = FakeSource.instances[0]
  first.emit('ready', 0)
  vi.advanceTimersByTime(16)
  return { hooks, doc, first, stop }
}

afterEach(() => {
  FakeSource.instances = []
  vi.clearAllTimers()
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

it('routes deltas only to the open conversation, replaces on restart and clears on completion', () => {
  const {first,hooks} = setup()
  let text = '지금'
  hooks.stream.mockImplementation(delta => { text = streamText(text, delta) })
  const emit = (kind: string, data: unknown) => first.dispatchEvent(new MessageEvent(kind, {data:JSON.stringify(data)}))
  emit('delta', {conversation:'C-2', text:'다른 답'})
  emit('delta', {conversation:'C-1', text:' 답'})
  expect(text).toBe('지금 답')
  emit('delta', {conversation:'C-1', restart:true, text:'다시'})
  expect(text).toBe('다시')
  emit('turn', {conversation:'C-1',role:'assistant'})
  emit('status', {conversation:'C-1',role:'idle'})
  vi.advanceTimersByTime(16)
  expect(text).toBe('')
  expect(hooks.conversations).toHaveBeenCalledExactlyOnceWith(new Set(['C-1']))
})

it('reopens after the last received id and retains work queued just before hiding', () => {
  const { hooks, doc, first, stop } = setup()
  first.emit('piece', 17)
  doc.change(true)
  expect(first.closed).toBe(true)
  vi.advanceTimersByTime(2000)
  expect(hooks.refreshState).not.toHaveBeenCalled()
  doc.change(false)
  const next = FakeSource.instances[1]
  expect(next.url).toBe('/api/events?after=17')
  doc.change(false)
  expect(FakeSource.instances).toHaveLength(2)
  next.emit('check', 18, 'b')
  next.emit('ready', 18, 'a', 1)
  vi.advanceTimersByTime(16)
  expect(hooks.refreshState).toHaveBeenCalledWith(new Set(['a']))
  expect(hooks.connection).toHaveBeenLastCalledWith('open', 1)
  next.emit('check', 19, 'b')
  vi.advanceTimersByTime(3000)
  expect(hooks.connection).toHaveBeenLastCalledWith('open')
  stop()
  doc.change(false)
  expect(next.closed).toBe(true)
  expect(FakeSource.instances).toHaveLength(2)
})

it('coalesces all six state kinds per frame and lets a reset replace the batch', () => {
  const { hooks, first } = setup()
  for (const [i, kind] of ['decision', 'piece', 'round_end', 'task_status', 'landing', 'message'].entries()) {
    first.emit(kind, i + 1, kind)
  }
  vi.advanceTimersByTime(16)
  expect(hooks.refreshState.mock.calls).toEqual([[new Set(['decision', 'piece', 'round_end', 'task_status', 'landing', 'message'])]])
  hooks.reset.mockClear()
  hooks.refreshState.mockClear()
  first.emit('model_response', 7)
  first.emit('decision', 8)
  first.emit('reset', 509)
  vi.advanceTimersByTime(2000)
  expect(hooks.reset).toHaveBeenCalledTimes(1)
  expect(hooks.refreshState).not.toHaveBeenCalled()
  expect(hooks.refreshDetail).not.toHaveBeenCalled()
})

it('throttles detail events for the selected task and drops stale trailing refreshes', () => {
  const { hooks, first } = setup()
  vi.advanceTimersByTime(1000)
  first.emit('model_request', 1, 'b')
  vi.advanceTimersByTime(16)
  expect(hooks.refreshDetail).not.toHaveBeenCalled()
  first.emit('model_response', 2)
  first.emit('function_call', 3)
  vi.advanceTimersByTime(16)
  expect(hooks.refreshDetail).toHaveBeenCalledTimes(1)
  first.emit('function_call_output', 4)
  vi.advanceTimersByTime(999)
  expect(hooks.refreshDetail).toHaveBeenCalledTimes(1)
  vi.advanceTimersByTime(17)
  expect(hooks.refreshDetail).toHaveBeenCalledTimes(2)
  first.emit('memo_model_response', 5)
  vi.advanceTimersByTime(16)
  hooks.currentTask = () => 'c'
  vi.advanceTimersByTime(1000)
  expect(hooks.refreshDetail).toHaveBeenCalledTimes(2)
  expect(hooks.refreshState).not.toHaveBeenCalled()
})

it('rereads the snapshot only on the first ready and counts what a native reconnect replays', () => {
  const { hooks, first } = setup()
  expect(hooks.reset).toHaveBeenCalledTimes(1)
  first.onerror?.()
  expect(hooks.connection).toHaveBeenLastCalledWith('error')
  first.emit('decision', 1)
  first.emit('ready', 1, 'a', 1)
  vi.advanceTimersByTime(16)
  expect(FakeSource.instances).toEqual([first])
  expect(hooks.reset).toHaveBeenCalledTimes(1)
  expect(hooks.connection).toHaveBeenLastCalledWith('open', 1)
})
