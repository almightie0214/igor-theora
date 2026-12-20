import { useState } from 'react'
import { request, errorText } from './api'
import { SettingsDialog } from './SettingsControls'
import { useRead } from './useRead'
import { IconButton } from './icons'

const formats = {responses:'OpenAI Responses', chat_completions:'Chat Completions', messages:'Anthropic Messages', gemini:'Gemini'}
type Endpoint = {id:string; base_url:string; format:keyof typeof formats} | {id:string; command:string; args?:string[]}
const path = '/api/settings/providers'

export function CustomProviders({version,refresh}:{version:number; refresh:()=>void}) {
  const result = useRead<{custom_providers:Endpoint[]}>(path,version)
  const list = result?.data?.custom_providers
  const [acp,setAcp] = useState(false)
  const [editing,setEditing] = useState(false)
  const [busy,setBusy] = useState(false)
  const [error,setError] = useState('')
  async function save(next:Endpoint[]) {
    setBusy(true); setError('')
    try {
      await request(path,{custom_providers:next},undefined,'PUT')
      setEditing(false); refresh()
    } catch (e) {setError(errorText(e))}
    finally {setBusy(false)}
  }
  function add(form:HTMLFormElement) {
    if (!list) return
    const data = new FormData(form)
    const id = String(data.get('id')).trim()
    if (acp) void save([...list,{id:'acp:'+id, command:String(data.get('command')).trim(),args:String(data.get('args')).split(/\r?\n/).filter(Boolean)}])
    else void save([...list,{id:'custom:'+id,format:data.get('format') as keyof typeof formats,base_url:String(data.get('url')).trim()}])
  }
  return <section className="s-group" aria-label="사용자 지정 API">
    <div className="s-head"><h2>사용자 지정 API</h2><div className="s-end">
      <button className="s-text" disabled={busy || !list} onClick={() => {setError(''); setAcp(false); setEditing(true)}}>주소 추가</button>
      <button className="s-text" disabled={busy || !list} onClick={() => {setError('');setAcp(true);setEditing(true)}}>ACP 추가</button>
    </div></div>
    {list?.map(p => <div key={p.id} className="s-row">
      <div className="account-who"><b>{p.id}</b><small>{'command' in p ? 'CLI · '+[p.command,...(p.args || [])].join(' ') : formats[p.format]+' · '+p.base_url}</small></div>
      <div className="s-end"><IconButton name="trash" label={p.id+('command' in p ? ' 명령 삭제' : ' 주소 삭제')} disabled={busy} onClick={() => void save(list.filter(other => other.id !== p.id))}/></div>
    </div>)}
    {list?.some(p => 'format' in p) && <p className="s-note">계정 추가에서 API 키를 등록하세요. 로컬 서버는 키 없이도 등록할 수 있습니다.</p>}
    {(result?.error || !editing && error) && <p role="alert" className="banner err">{result?.error || error}</p>}
    {editing && <SettingsDialog title={acp ? '사용자 지정 ACP 추가' : '사용자 지정 API 추가'} close={() => {if (!busy) setEditing(false)}} footer={<>
      <button className="s-text" disabled={busy} onClick={() => setEditing(false)}>취소</button>
      <button className="s-text primary" type="submit" form="custom-provider" disabled={busy}>저장</button>
    </>}>
      <form id="custom-provider" onSubmit={e => {e.preventDefault(); add(e.currentTarget)}}>
        <label className="s-field">제공자 ID ({acp ? 'acp' : 'custom'}: 뒤에 붙는 이름)<input name="id" required data-autofocus placeholder="local" maxLength={64}/></label>
        {acp ? <><label className="s-field">실행 명령<input name="command" required placeholder="opencode"/></label>
          <label className="s-field">인자 (한 줄에 하나)<textarea name="args" placeholder="acp"/></label>
          <p className="s-note">모델 조회부터 사용자 권한으로 실행됩니다. 신뢰하는 에이전트만 등록하고 비밀번호나 키를 넣지 마세요. 로그인은 에이전트에서 진행하세요.</p></> : <>
        <label className="s-field">API 규격<select name="format">{Object.entries(formats).map(([key,name]) => <option key={key} value={key}>{name}</option>)}</select></label>
        <label className="s-field">기본 주소<input name="url" type="url" required placeholder="http://localhost:11434/v1"/></label>
        <p className="s-note">버전 경로까지 입력하세요. API 키와 /models 같은 호출 경로는 제외합니다.</p></>}
        {error && <p role="alert" className="banner err">{error}</p>}
      </form>
    </SettingsDialog>}
  </section>
}
