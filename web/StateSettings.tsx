import { useEffect, useRef, useState } from 'react'
import { Dialog } from '@astryxdesign/core/Dialog'
import { errorText, request, type Project } from './api'
import { Icon, IconButton, copyWords } from './icons'
import { MoveSettings } from './MoveSettings'
import { openUnder } from './PointMenu'
import { problemLines, type Problems } from './Problems'
import { SandboxRepair, type Repair } from './SandboxRepair'
import { Setting } from './Setting'
import { Space } from './Space'
import './state.css'
import { narrow } from './tabs'
import { say } from './text'
import { toast, toastFailure } from './Toast'
import { useDesktop } from './Desktop'
import { useRead } from './useRead'

/** value: what there is. problem: why the person should mend it, and mend what the Windows app can do for the sandbox. */
interface Check { name: string; value?: string; problem?: string; mend?: Repair }
const names = {theora: 'Theora', files: say('설정 파일'), sandbox: say('샌드박스'), git: 'Git', node: 'Node.js', accounts: say('계정'), mcp: 'MCP', voice: say('음성 서버'), space: say('여유 공간')}

export function StateSettings({projects, problems, archive, go}: {projects: Project[]; problems?: Problems; archive: (kind: 'task' | 'conversation', id: string) => Promise<void>; go: (address: string) => void}) {
  const [round, setRound] = useState(0), [repair, setRepair] = useState<Repair>(), [report, setReport] = useState(false)
  const checks = useRead<Check[]>('/api/checks', round), app = useDesktop(), repairing = app?.repairing, was = useRef(repairing)
  const [seen, setSeen] = useState(-1), checking = seen !== round
  useEffect(() => { if (checks) setSeen(round) }, [checks])
  const again = () => setRound(n => n + 1)
  useEffect(() => {
    if (was.current && !repairing) again()
    was.current = repairing
  }, [repairing])
  function mends({name, problem, mend}: Check) {
    const to = (label: string, address: string) => <button type="button" className="s-text" onClick={() => go(address)}>{label}</button>
    if (name === 'sandbox') return app && <>
      {repairing ? <small role="status">{repairing === 'register' ? say('등록 중…') : say('허용 중…')}</small> :
        problem && mend && <button type="button" className="s-text" onClick={() => setRepair(mend)}>{mend === 'register' ? say('다시 등록') : say('허용')}</button>}
      <IconButton name="more" label={say('샌드박스 메뉴')} disabled={!!repairing} onClick={e => openUnder(e.currentTarget, say('샌드박스'), [[
        {name: say('다시 등록'), icon: 'refresh', run: () => setRepair('register')}, {name: say('프로필 읽기 허용'), icon: 'eye', run: () => setRepair('profile')}]])}/></>
    if (name === 'voice') return to(say('설정'), '/settings/general#voice')
    if (!problem) return null
    if (name === 'accounts') return to(say('로그인'), '/settings/accounts')
    if (name === 'mcp') return to(say('보기'), '/settings/mcp')
    const file = problemLines(problems)[0]
    return name === 'files' && file && to(say('보기'), '/settings/' + file[1])
  }
  return <>
    <section className="s-group"><div className="s-head"><h2>{say('점검')}</h2><span className="s-end">
      <button type="button" className="s-text" disabled={checking} onClick={again}><Icon name="refresh" className={checking ? 'spin' : ''}/>{say('다시 점검')}</button>
      {problems?.here && !narrow() && <button type="button" className="s-text" data-setting="folder" onClick={() => void request('/api/settings/reveal', {}).catch(toastFailure)}><Icon name="folder"/>{say('설정 폴더 열기')}</button>}</span></div>
      {checks?.error && <p role="alert">{checks.error}</p>}
      {Object.entries(names).map(([name, title]) => {
        const check = checks?.data?.find(c => c.name === name)
        return <div className="s-row s-check" key={name} data-setting={({theora: 'version', files: 'check', sandbox: 'sandbox'} as Record<string, string>)[name]}><span>{title}</span>
          {check?.problem ? <small role="alert"><span className={name === 'accounts' ? 'priv' : undefined}>{check.problem}</span></small> : <small>{check?.value}</small>}
          {check && mends(check)}</div>
      })}</section>
    <Space version={round} projects={projects} archive={archive} go={go}/>
    <MoveSettings/>
    <section className="s-group"><div className="s-head"><h2>{say('문제 신고')}</h2></div>
      <Setting of="report"><button type="button" className="s-text s-end" onClick={() => setReport(true)}>{say('진단 복사')}</button></Setting></section>
    {repair && <SandboxRepair kind={repair} close={() => setRepair(undefined)}/>}
    {report && <Report close={() => setReport(false)}/>}
  </>
}

/** What the person hands on when something is wrong. They read and change it, and take it away themselves. */
function Report({close}: {close: () => void}) {
  const [text, setText] = useState(''), [error, setError] = useState(''), box = useRef<HTMLTextAreaElement>(null)
  useEffect(() => {
    const controller = new AbortController()
    request<{text: string}>('/api/report', undefined, controller.signal).then(r => setText(r.text), e => { if (!controller.signal.aborted) setError(errorText(e)) })
    return () => controller.abort()
  }, [])
  const copy = () => copyWords(text).then(() => { toast(say('복사했습니다')); close() }, () => { box.current?.select(); setError(say('클립보드에 복사할 수 없음')) })
  return <Dialog isOpen width={640} className="mdlg" aria-label={say('진단')} onOpenChange={open => { if (!open) close() }}>
    <header><h2>{say('진단')}</h2></header>
    <div className="mb"><p className="dim">{say('오류는 Theora와 운영체제가 정한 말만 적고, 서버나 프로그램이 한 말과 주소, 명령은 ‹가림›으로 바꿨습니다. 이름과 이메일도 가렸습니다. 고쳐서 쓸 수 있고, 어디로도 보내지 않습니다.')}</p>
      {error && <pre className="errt"><span className="e">{error}</span></pre>}
      <div className="s-field"><textarea ref={box} className="report" aria-label={say('진단')} spellCheck={false} aria-busy={!text && !error} placeholder={error ? '' : say('점검하는 중')} value={text} onChange={e => setText(e.target.value)}/></div></div>
    <footer><button type="button" className="btn" onClick={close}>{say('취소')}</button><button type="button" className="btn primary" disabled={!text} onClick={() => void copy()}>{say('복사')}</button></footer>
  </Dialog>
}
