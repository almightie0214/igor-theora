const stateKinds = ['decision', 'piece', 'round_end', 'task_status', 'landing', 'message']

// EventSource only dispatches named events to listeners for that exact name.
const detailKinds = [
  'round_start', 'gate_verdict', 'check', 'model_request', 'model_response',
  'function_call', 'function_call_output', 'snapshot', 'mcp', 'compaction',
  'window_refresh', 'memo_model_request', 'memo_model_response', 'memo_window_refresh',
]

type Hooks = {
  currentTask(): string
  refreshState(taskIds: Set<string>): void
  refreshDetail(): void
  reset(): void
  connection(state: 'connecting' | 'open' | 'error', missed?: number): void
}

export function connectEvents(hooks: Hooks) {
  let stream: EventSource | null = null
  let cursor = ''
  let reconnecting = false
  let missed = 0
  let noticeTimer: ReturnType<typeof setTimeout> | undefined

  let frame: number | undefined
  let detailTimer: ReturnType<typeof setTimeout> | undefined
  let lastDetail = -Infinity
  let dirtyTask = ''
  let dirtyState = new Set<string>()
  let resetPending = false

  function schedule() {
    if (frame === undefined && !document.hidden) frame = requestAnimationFrame(flush)
  }

  function flush() {
    frame = undefined
    const task = hooks.currentTask()
    const ids = dirtyState
    dirtyState = new Set()
    if (resetPending || (task && ids.has(task))) {
      dirtyTask = ''
      lastDetail = Date.now()
      clearTimeout(detailTimer)
      detailTimer = undefined
    }
    if (resetPending) {
      resetPending = false
      hooks.reset()
    } else if (ids.size) {
      hooks.refreshState(ids)
    }
    if (dirtyTask && dirtyTask === task) {
      const remaining = lastDetail + 1000 - Date.now()
      if (remaining <= 0) {
        dirtyTask = ''
        lastDetail = Date.now()
        hooks.refreshDetail()
      } else if (detailTimer === undefined) {
        detailTimer = setTimeout(() => {
          detailTimer = undefined
          schedule()
        }, remaining)
      }
    } else {
      dirtyTask = ''
    }
    if (missed) {
      hooks.connection('open', missed)
      missed = 0
      clearTimeout(noticeTimer)
      noticeTimer = setTimeout(() => hooks.connection('open'), 3000)
    }
  }

  function interrupted() {
    reconnecting = true
    missed = 0
    clearTimeout(noticeTimer)
  }

  function close() {
    stream?.close()
    stream = null
    if (frame !== undefined) cancelAnimationFrame(frame)
    frame = undefined
    clearTimeout(detailTimer)
    detailTimer = undefined
    interrupted()
  }

  function open() {
    if (document.hidden || stream) return
    hooks.connection('connecting')
    const source = new EventSource(cursor ? '/api/events?after=' + cursor : '/api/events')
    stream = source
    source.onerror = () => {
      if (stream !== source) return
      interrupted()
      hooks.connection('error')
    }
    const receive = (event: MessageEvent<string>) => {
      if (stream !== source) return
      // The server always sends an id. ready marks the end of the replay with its count.
      const first = !cursor
      cursor = event.lastEventId
      if (event.type === 'ready') {
        // Without a cursor the stream starts at the server tip, so reread the snapshot once.
        if (first) resetPending = true
        else if (reconnecting) missed = Number(event.data)
        reconnecting = false
        hooks.connection('open')
      } else if (event.type === 'reset') {
        resetPending = true
      } else {
        const task: string = JSON.parse(event.data).task
        if (stateKinds.includes(event.type)) dirtyState.add(task)
        else if (task === hooks.currentTask()) dirtyTask = task
      }
      if (resetPending || dirtyState.size || missed || (dirtyTask && detailTimer === undefined)) schedule()
    }
    for (const kind of [...stateKinds, ...detailKinds, 'reset', 'ready']) {
      source.addEventListener(kind, receive as EventListener)
    }
    schedule()
  }

  function visibility() {
    if (document.hidden) close()
    else open()
  }

  document.addEventListener('visibilitychange', visibility)
  open()
  return () => {
    document.removeEventListener('visibilitychange', visibility)
    close()
  }
}
