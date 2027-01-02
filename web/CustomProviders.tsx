import { say } from './text'

const formats = {responses:'OpenAI Responses', chat_completions:'Chat Completions', messages:'Anthropic Messages', gemini:'Gemini'}
export type CustomEndpoint = {id:string; base_url:string; format:keyof typeof formats; context_window?:number} | {id:string; command:string; args?:string[]}
export const customProvidersPath = '/api/settings/providers'

/** The name that the person gave, without the kind that the id begins with. */
export const ownName = (id:string) => id.replace(/^(custom|acp):/,'')
export const endpointKind = (p:CustomEndpoint) => 'command' in p ? say('다른 프로그램') : formats[p.format]
export const endpointPlace = (p:CustomEndpoint) => 'command' in p ? [p.command,...(p.args || [])].join(' ') : p.base_url

export function customEndpointFromForm(form: HTMLFormElement, acp: boolean): CustomEndpoint {
  const data = new FormData(form)
  const id = String(data.get('id')).trim().toLowerCase().replace(/[\s.]+/g,'-')
  if (acp) return {id:'acp:'+id, command:String(data.get('command')).trim(), args:String(data.get('args')).split(/\r?\n/).filter(Boolean)}
  const size = Number(String(data.get('size')).replace(/[,\s_]/g,''))
  return {id:'custom:'+id, format:data.get('format') as keyof typeof formats, base_url:String(data.get('url')).trim(), ...size > 0 && {context_window:size}}
}

/** An example, which must not look like what is already filled in. */
const like = (example: string) => say('예: {example}', {example})

/** What a custom API or a local agent is reached by. The key goes with the address, so one form connects it. */
export function CustomProviderFields({acp}: {acp: boolean}) {
  return <>
    <label className="s-field">{say('이름 · 영문과 숫자')}<input name="id" required data-autofocus placeholder={like(acp ? 'opencode' : 'hive')} maxLength={64} autoComplete="off" spellCheck={false}/></label>
    {acp ? <>
      <label className="s-field">{say('실행 명령')}<input name="command" required placeholder={like('opencode')}/></label>
      <label className="s-field">{say('명령 뒤에 붙일 인자 · 한 줄에 하나')}<textarea name="args" placeholder={like('acp')}/></label>
      <p className="s-note">{say('모델 조회 때부터 실행됩니다. 내 계정 권한으로 실행됩니다. 믿는 프로그램만 등록하고 비밀번호나 키는 넣지 마세요. 로그인은 그 프로그램에서 합니다.')}</p>
    </> : <>
      <label className="s-field">{say('기본 주소 · 버전 경로까지')}<input name="url" type="url" required placeholder={like('https://api-cdn.thehive.ai/api/v3')}/></label>
      <label className="s-field">{say('API 규격')}<select name="format" defaultValue="chat_completions">{Object.entries(formats).map(([key,name]) => <option key={key} value={key}>{name}</option>)}</select></label>
      <label className="s-field">{say('API 키 · 없으면 비워 둡니다')}<input name="key" type="password" autoComplete="off"/></label>
      <label className="s-field">{say('모델이 한 번에 읽는 크기(토큰) · 서버가 알려 주면 비워 둡니다')}<input name="size" inputMode="numeric" pattern="[0-9,_ ]*" placeholder={like('128000')} autoComplete="off"/></label>
    </>}
  </>
}
