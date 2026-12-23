import { useState } from 'react'
import { request, errorText } from './api'
import { useRead } from './useRead'
import { IconButton } from './icons'
import { say } from './text'

const formats = {responses:'OpenAI Responses', chat_completions:'Chat Completions', messages:'Anthropic Messages', gemini:'Gemini'}
export type CustomEndpoint = {id:string; base_url:string; format:keyof typeof formats} | {id:string; command:string; args?:string[]}
export const customProvidersPath = '/api/settings/providers'

export function customEndpointFromForm(form: HTMLFormElement, acp: boolean): CustomEndpoint {
  const data = new FormData(form)
  const id = String(data.get('id')).trim()
  if (acp) return {id:'acp:'+id, command:String(data.get('command')).trim(), args:String(data.get('args')).split(/\r?\n/).filter(Boolean)}
  return {id:'custom:'+id, format:data.get('format') as keyof typeof formats, base_url:String(data.get('url')).trim()}
}

export function CustomProviderFields({acp}: {acp: boolean}) {
  return <>
    <label className="s-field">{say('제공자 ID ({prefix}: 뒤에 붙는 이름)', {prefix: acp ? 'acp' : 'custom'})}<input name="id" required data-autofocus placeholder="local" maxLength={64}/></label>
    {acp ? <>
      <label className="s-field">{say('실행 명령')}<input name="command" required placeholder="opencode"/></label>
      <label className="s-field">{say('인자 (한 줄에 하나)')}<textarea name="args" placeholder="acp"/></label>
      <p className="s-note">{say('모델 조회부터 사용자 권한으로 실행됩니다. 신뢰하는 에이전트만 등록하고 비밀번호나 키를 넣지 마세요. 로그인은 에이전트에서 진행하세요.')}</p>
    </> : <>
      <label className="s-field">{say('API 규격')}<select name="format">{Object.entries(formats).map(([key,name]) => <option key={key} value={key}>{name}</option>)}</select></label>
      <label className="s-field">{say('기본 주소')}<input name="url" type="url" required placeholder="http://localhost:11434/v1"/></label>
      <p className="s-note">{say('버전 경로까지 입력하세요. API 키와 /models 같은 호출 경로는 제외합니다.')}</p>
    </>}
  </>
}

export function CustomProviders({version,refresh}:{version:number; refresh:()=>void}) {
  const result = useRead<{custom_providers:CustomEndpoint[]}>(customProvidersPath,version)
  const list = result?.data?.custom_providers
  const [busy,setBusy] = useState(false)
  const [error,setError] = useState('')
  async function remove(id:string) {
    if (!list) return
    setBusy(true); setError('')
    try {
      await request(customProvidersPath,{custom_providers:list.filter(other => other.id !== id)},undefined,'PUT')
      refresh()
    } catch (e) {setError(errorText(e))}
    finally {setBusy(false)}
  }
  if (!list?.length && !result?.error && !error) return null
  return <section className="s-group" aria-label={say('사용자 지정 API')}>
    <div className="s-head"><h2>{say('사용자 지정 API')}</h2></div>
    {list?.map(p => <div key={p.id} className="s-row">
      <div className="account-who"><b>{p.id}</b><small>{'command' in p ? 'CLI · '+[p.command,...(p.args || [])].join(' ') : formats[p.format]+' · '+p.base_url}</small></div>
      <div className="s-end"><IconButton name="trash" label={'command' in p ? say('{id} 명령 삭제', {id: p.id}) : say('{id} 주소 삭제', {id: p.id})} disabled={busy} onClick={() => void remove(p.id)}/></div>
    </div>)}
    {list?.some(p => 'format' in p) && <p className="s-note">{say('계정 추가에서 API 키를 등록하세요. 로컬 서버는 키 없이도 등록할 수 있습니다.')}</p>}
    {(result?.error || error) && <p role="alert" className="banner err">{result?.error || error}</p>}
  </section>
}
