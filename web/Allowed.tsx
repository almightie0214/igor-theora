import { useState } from 'react'
import { conversationEndpoint, errorText, request } from './api'
import { ruleActions, type Rule } from './conversation'
import { dayLabel, timeOf } from './detail'
import { Modal, SureButton } from './Modal'
import { say } from './text'
import { useRead } from './useRead'

interface Allowance { action: string; target: string; recorded_at: string; rule?: Rule; n?: number }

/** What the person let this conversation do: the rules made here, which can be taken back, and what was allowed once. */
export default function Allowed({conversation, close, changed}: {conversation: string; close: () => void; changed: () => void}) {
  const [revision, setRevision] = useState(0)
  const read = useRead<Allowance[]>(conversationEndpoint(conversation) + '/allowed', revision)
  const [error, setError] = useState('')
  const rows = read?.data || []
  async function takeBack({n, rule}: Allowance) {
    setError('')
    try {
      await request('/api/permissions/' + n, rule, undefined, 'DELETE')
      changed()
      if (rows.length === 1) close()
      else setRevision(v => v + 1)
    } catch (err) { setError(errorText(err)) }
  }
  const section = (name: string, list: Allowance[]) => !!list.length && <><h3 className="allowed-head">{name}</h3><table className="allowed"><tbody>{list.map((a, i) => <tr key={i}>
    <td>{ruleActions[a.action]?.[0] || say('셸 명령')}</td>
    <td><code>{a.rule?.target ?? a.target}</code>{a.rule?.project && <small>{a.rule.project}</small>}</td>
    <td>{a.rule ? <SureButton label={say('거두기')} sure={say('정말 거두기')} run={() => void takeBack(a)}/> : <time dateTime={a.recorded_at}>{dayLabel(a.recorded_at)} {timeOf(a.recorded_at)}</time>}</td></tr>)}</tbody></table></>
  return <Modal title={say('이 대화에서 허용한 것')} close={close}>
    {section(say('규칙'), rows.filter(a => a.rule))}
    {section(say('한 번 허용함'), rows.filter(a => !a.rule))}
    {(error || read?.error) && <p role="alert" className="input-error">{error || read?.error}</p>}
  </Modal>
}
