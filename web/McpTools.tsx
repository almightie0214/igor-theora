import { useEffect, useState } from 'react'
import { errorText, request } from './api'
import { say } from './text'

interface Server { name: string; server: {command?: string[]; url?: string; env?: Record<string, string>; token?: string}; problem?: string; taken?: boolean }
/** Another agent tool with the MCP servers it has. error: why they cannot be read. */
export interface Tool { tool: string; from: string; servers: Server[]; error?: string }

const id = (t: Tool, s: Server) => t.tool + ' ' + s.name
/** Brings in the picked servers, turned off. */
export async function takeServers(tools: Tool[], picked: Set<string>) {
  for (const t of tools) {
    const names = t.servers.filter(s => picked.has(id(t,s))).map(s => s.name)
    if (names.length) await request('/api/mcp/external', {tool: t.tool, names})
  }
}

/** The servers that the other agent tools on this computer have, to pick from. */
export function OtherTools({tools, setTools, taken, setTaken, refused}: {refused: string; tools?: Tool[]; setTools: (t: Tool[]) => void; taken: Set<string>; setTaken: (t: Set<string>) => void}) {
  const [error, setError] = useState('')
  useEffect(() => {
    if (tools) return
    const controller = new AbortController()
    request<Tool[]>('/api/mcp/external', undefined, controller.signal).then(found => {
      const names = new Set<string>()
      setTools(found)
      // Two tools can have one server; the first of them gives it.
      setTaken(new Set(found.flatMap(t => t.servers.filter(s => !s.problem && !names.has(s.name) && names.add(s.name)).map(s => id(t,s)))))
    }, e => { if (!controller.signal.aborted) setError(errorText(e)) })
    return () => controller.abort()
  }, [])
  if (error) return <pre className="errt"><span className="e">{error}</span></pre>
  if (!tools) return <p className="dim">{say('다른 도구의 설정을 읽는 중')}</p>
  return <>{tools.map(t => <div className="mtool" key={t.tool}><h3>{t.tool} <small>{t.from}{t.error && ' · ' + t.error}</small></h3>
    {!t.error && !t.servers.length && <p className="dim">{say('MCP 서버가 없습니다')}</p>}
    {t.servers.map(s => {
      const keys = [...Object.keys(s.server.env ?? {}), ...s.server.token ? [say('토큰#인증')] : []]
      return <label className={s.problem ? 'off' : ''} key={s.name}><input type="checkbox" disabled={!!s.problem} checked={taken.has(id(t,s))} onChange={e => {
        // A name can come in only once.
        const next = new Set([...taken].filter(other => !other.endsWith(' ' + s.name)))
        if (e.target.checked) next.add(id(t,s))
        setTaken(next)
      }}/><span>{s.name}<small><code>{s.server.command?.join(' ') ?? s.server.url}</code>{!!keys.length && ' · ' + say('{keys}도 함께', {keys: keys.join(', ')})}</small></span>
        <span className="dim">{s.taken ? say('이미 있음') : s.problem}</span></label>
    })}</div>)}
    {refused && <pre className="errt"><span className="e">{refused}</span></pre>}
    <p className="dim">{say('꺼진 채로 들어옵니다. 실행할 명령을 보고 켜세요.')}</p></>
}
