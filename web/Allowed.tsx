import { useState } from 'react'
import { conversationEndpoint, errorText, request } from './api'
import { ruleActions, type Rule } from './conversation'
import { dayLabel, timeOf } from './detail'
import { Modal, SureButton } from './Modal'
import { Given } from './Steps'
import { say } from './text'
import { useRead } from './useRead'

interface Allowance { id: string; action: string; tool: string; target: string; stdin?: string; env?: Record<string,string>; dir?: string; scope?: string; summary?: string; recorded_at: string; decision: 'allow_once' | 'conversation' | 'rule'; rule?: Rule; n?: number }

/** What the person let this conversation do. What still holds, for the conversation or as a rule, can be taken back. */
export default function Allowed({conversation, close, changed}: {conversation: string; close: () => void; changed: () => void}) {
  const [revision, setRevision] = useState(0)
  const read = useRead<Allowance[]>(conversationEndpoint(conversation) + '/allowed', revision)
  const [error, setError] = useState('')
  const rows = read?.data || []
  async function takeBack({id, decision, n, rule}: Allowance) {
    setError('')
    try {
      if (decision === 'rule') await request('/api/permissions/' + n, rule, undefined, 'DELETE')
      else await request(conversationEndpoint(conversation) + '/allowed/' + encodeURIComponent(id), undefined, undefined, 'DELETE')
      changed()
      if (rows.length === 1) close()
      else setRevision(v => v + 1)
    } catch (err) { setError(errorText(err)) }
  }
  const section = (name: string, list: Allowance[]) => !!list.length && <><h3 className="allowed-head">{name}</h3><table className="allowed"><tbody>{list.map(a => <tr key={a.id}>
    <td>{a.tool === 'git_push' ? say('올리기') : a.action === 'browser' ? say('브라우저') : ruleActions[a.action]?.[0] || say('셸 명령')}</td>
    <td><code>{a.target}</code><Given p={a}/>{a.rule?.project && <div className="where">{a.rule.project}</div>}</td>
    <td>{a.decision !== 'allow_once' ? <SureButton label={say('거두기#권한')} sure={say('정말 거두기')} run={() => void takeBack(a)}/> : <time dateTime={a.recorded_at}>{dayLabel(a.recorded_at)} {timeOf(a.recorded_at)}</time>}</td></tr>)}</tbody></table></>
  return <Modal title={say('이 대화에서 허용한 것')} close={close}>
    {section(say('이 대화 동안'), rows.filter(a => a.decision === 'conversation'))}
    {section(say('늘 허용함'), rows.filter(a => a.decision === 'rule'))}
    {section(say('한 번 허용함'), rows.filter(a => a.decision === 'allow_once'))}
    {(error || read?.error) && <p role="alert" className="input-error">{error || read?.error}</p>}
  </Modal>
}
