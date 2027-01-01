import { useEffect, useRef, useState } from 'react'
import { Icon, IconButton } from './icons'
import { openUnder } from './PointMenu'
import { problemLines, type Problems } from './Problems'
import { SandboxRepair, type Repair } from './SandboxRepair'
import { LineName, OpenRow } from './Setting'
import { innerPath, type SettingId } from './settingRows'
import { say } from './text'
import { useDesktop } from './Desktop'
import { useRead } from './useRead'

/** value: what there is. problem: why the person should mend it, and mend what the Windows app can do for the sandbox. */
interface Check { name: string; value?: string; problem?: string; mend?: Repair }
const names: Record<string, string> = {theora: 'Theora', files: say('설정 파일'), sandbox: say('샌드박스'), git: 'Git', node: 'Node.js', accounts: say('계정'), mcp: 'MCP', voice: say('음성 서버'), space: say('여유 공간')}
const lines: Record<string, SettingId> = {theora: 'version', sandbox: 'sandbox'}

/** Whether all that the console needs is well, asked when the section opens. wrong: what to mend, and the line that opens the rest. */
export function useChecks(problems: Problems | undefined, go: (address: string) => void) {
  const [round, setRound] = useState(0), [repair, setRepair] = useState<Repair>()
  const read = useRead<Check[]>('/api/checks', round), app = useDesktop(), repairing = app?.repairing, was = useRef(repairing)
  const [seen, setSeen] = useState(-1), checking = seen !== round
  useEffect(() => { if (read) setSeen(round) }, [read])
  const again = () => setRound(n => n + 1)
  useEffect(() => {
    if (was.current && !repairing) again()
    was.current = repairing
  }, [repairing])
  function mends({name, problem, mend}: Check) {
    const to = (label: string, address: string) => <button type="button" className="btn" onClick={() => go(address)}>{label}</button>
    if (name === 'sandbox') return app && <>
      {repairing ? <small role="status">{repairing === 'register' ? say('등록 중…') : say('허용 중…')}</small> :
        problem && mend && <button type="button" className="btn" onClick={() => setRepair(mend)}>{mend === 'register' ? say('다시 등록') : say('허용')}</button>}
      <IconButton name="more" label={say('샌드박스 메뉴')} disabled={!!repairing} onClick={e => openUnder(e.currentTarget, say('샌드박스'), [[
        {name: say('다시 등록'), icon: 'refresh', run: () => setRepair('register')}, {name: say('프로필 읽기 허용'), icon: 'eye', run: () => setRepair('profile')}]])}/></>
    if (name === 'voice') return to(say('설정'), innerPath('speech'))
    if (!problem) return null
    if (name === 'accounts') return to(say('로그인'), '/settings/accounts')
    if (name === 'mcp') return to(say('보기'), '/settings/tools')
    const file = problemLines(problems)[0]
    return name === 'files' && file && to(say('보기'), '/settings/' + file[1])
  }
  const found = Object.keys(names).map(name => read?.data?.find(c => c.name === name) ?? {name}), wrong = found.filter(c => c.problem)
  const line = (check: Check) => <div className="s-row" key={check.name} data-setting={lines[check.name]}>
    <LineName name={names[check.name]} note={check.problem && <span role="alert" className={check.name === 'accounts' ? 'priv' : undefined}>{check.problem}</span>}/>
    <span className="s-end">{!check.problem && <small>{check.value}</small>}{mends(check)}</span></div>
  const failure = read?.error && <p role="alert">{read.error}</p>
  return {
    again: <button type="button" className="btn" disabled={checking} onClick={again}><Icon name="refresh" className={checking ? 'spin' : ''}/>{say('다시 점검')}</button>,
    all: <>{failure}{found.map(line)}</>,
    wrong: <>{failure}{wrong.map(line)}<OpenRow of="checks" page="checks" end={checking ? say('점검하는 중') : read?.data && say('{n}개 정상', {n: read.data.length - wrong.length})} open={() => go(innerPath('checks'))}/></>,
    over: repair && <SandboxRepair kind={repair} close={() => setRepair(undefined)}/>,
  }
}
