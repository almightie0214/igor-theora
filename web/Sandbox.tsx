import { useState } from 'react'
import { conversationEndpoint, errorText, request } from './api'
import type { GrantRequest } from './conversation'

export function GrantAccess({ticket, path, tree, file}: GrantRequest) {
  const label = file ? '이 파일 하나에만 권한 변경 권리 주기' : tree ? '이 폴더와 권한을 상속받는 하위 항목에 권한 변경 권리 주기' : '이 폴더 하나에만 권한 변경 권리 주기'
  const [state, setState] = useState('')
  const pending = state === 'PC 화면에서 관리자 승인을 기다림'
  if (state === '권리를 줌') return <span role="status">{state}</span>
  return <span className="grant-action">
    {!pending && <button className="btn" aria-label={path + ' ' + label} onClick={async () => {
      setState('PC 화면에서 관리자 승인을 기다림')
      try {
        await request('/api/sandbox/grants/' + encodeURIComponent(ticket), {})
        setState('권리를 줌')
      } catch (e) { setState(errorText(e)) }
    }}>{label}</button>}
    {state && <span role="status">{state}</span>}
  </span>
}

export interface Job {
  n: number; command: string; started_at: string; ended_at?: string; exit_code: number; stopped?: string
  problem?: string; retiring?: boolean; scope?: string[]
}

export function JobControls({conversation, job, run}: {conversation: string; job: Job; run: string}) {
  const [stopping, setStopping] = useState(false)
  const [error, setError] = useState('')
  if (job.ended_at) return job.problem ? <span className="job-controls"><span role="alert">{job.problem}</span></span> : null
  const paths = job.scope?.join(' · ')
  return <span className="job-controls">
    <button aria-label={job.command + ' 끝내기'} disabled={stopping} onClick={async () => {
      setStopping(true)
      setError('')
      try { await request(conversationEndpoint(conversation) + '/background/' + job.n + '/stop?run=' + encodeURIComponent(run), {}) }
      catch (e) { setError(errorText(e)); setStopping(false) }
    }}>{stopping ? '끝내는 중' : '끝내기'}</button>
    {error || job.problem ? <span role="alert">{error || job.problem}</span> : job.retiring && <span>이 명령이 끝나야 닫힘{paths && ' · 쓰기 범위 ' + paths}</span>}
  </span>
}
