import { useState } from 'react'
import { canStart, errorText, isRunning, request, taskEndpoint, type Task } from './api'
import { IconButton } from './icons'
import { Modal } from './Modal'
import { say } from './text'

type Batch = { action: 'run' | 'stop'; targets: Task[] }

export function ProjectTaskActions({tasks}: {tasks: Task[]}) {
  const [batch, setBatch] = useState<Batch>()
  const [busy, setBusy] = useState(false)
  const [failures, setFailures] = useState<Record<string, string>>({})
  const start = tasks.filter(canStart)
  const stop = tasks.filter(isRunning)
  function open(action: Batch['action'], targets: Task[]) {
    setBatch({action, targets})
    setFailures({})
  }
  async function confirm() {
    if (!batch || busy) return
    setBusy(true)
    const failures: Record<string, string> = {}
    await Promise.all(batch.targets.map(async task => {
      try { await request(taskEndpoint(task.id) + '/' + batch.action, {}) }
      catch (e) { failures[task.id] = errorText(e) }
    }))
    setBusy(false)
    setFailures(failures)
    if (!Object.keys(failures).length) setBatch(undefined)
  }
  const label = batch?.action === 'run' ? say('Task 전체 시작') : say('Task 전체 정지')
  return <span className="task-actions">
    {start.length > 0 && <IconButton name="play" label={say('Task 전체 시작')} onClick={() => open('run', start)}/>}
    {stop.length > 0 && <IconButton name="stop" label={say('Task 전체 정지')} onClick={() => open('stop', stop)}/>}
    {batch && <Modal title={label} close={() => {if (!busy) setBatch(undefined)}}>
      <ul className="batch-tasks">{batch.targets.map(task => <li key={task.id}>
        <span className="id">{task.id}</span> {task.title}
        {failures[task.id] && <div role="alert">{failures[task.id]}</div>}
      </li>)}</ul>
      {!Object.keys(failures).length && <button className="btn" disabled={busy} onClick={confirm}>{busy ? say('처리 중…') : label}</button>}
    </Modal>}
  </span>
}
