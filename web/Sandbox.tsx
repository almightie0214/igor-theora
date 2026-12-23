import { useState } from 'react'
import { conversationEndpoint, errorText, request } from './api'
import { useDesktop } from './Desktop'
import type { GrantRequest } from './conversation'
import { say } from './text'

export function GrantAccess({ticket, path, tree}: GrantRequest) {
  const app = useDesktop()
  const label = tree ? say('이 폴더와 권한을 상속받는 하위 항목에 권한 변경 권리 주기') : say('이 폴더 하나에만 권한 변경 권리 주기')
  const [pending, setPending] = useState(false)
  const [error, setError] = useState('')
  const [granted, setGranted] = useState(false)
  if (app?.helperError) return <span role="alert">{app.helperError}</span>
  if (granted) return <span role="status">{say('권리를 줌')}</span>
  return <span className="grant-action">
    {!pending && <span>{tree ? say('샌드박스가 쓸 수 있도록 현재 Windows 계정에 {path} 및 권한을 상속받는 하위 항목의 권한 목록을 바꿀 권리를 줍니다.', {path}) : say('샌드박스가 쓸 수 있도록 현재 Windows 계정에 {path} 폴더 하나의 권한 목록을 바꿀 권리를 줍니다.', {path})}{' '}
      {say('현재 계정에 이 권리가 없어 관리자 승인이 필요합니다.')}{app?.helper && ' ' + say('승인 창에서 {helper} 경로를 확인하세요. 서명하지 않은 판은 ‘알 수 없는 게시자’로 표시됩니다.', {helper: app.helper})}</span>}
    {!pending && <button className="btn" aria-label={path + ' ' + label} onClick={async () => {
      setPending(true)
      setError('')
      try {
        await request('/api/sandbox/grants/' + encodeURIComponent(ticket), {})
        setGranted(true)
      } catch (e) { setError(errorText(e)) }
      finally { setPending(false) }
    }}>{label}</button>}
    {pending && <span role="status">{say('권한을 바꾸는 중 · PC에서 관리자 승인이 필요합니다')}</span>}
    {error && <span role="alert">{error}</span>}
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
    <button aria-label={say('{command} 끝내기', {command: job.command})} disabled={stopping} onClick={async () => {
      setStopping(true)
      setError('')
      try { await request(conversationEndpoint(conversation) + '/background/' + job.n + '/stop?run=' + encodeURIComponent(run), {}) }
      catch (e) { setError(errorText(e)); setStopping(false) }
    }}>{stopping ? say('끝내는 중') : say('끝내기#명령')}</button>
    {error || job.problem ? <span role="alert">{error || job.problem}</span> : job.retiring && <span>{say('이 명령이 끝나야 닫힘')}{paths && ' · ' + say('쓰기 범위 {paths}', {paths})}</span>}
  </span>
}
