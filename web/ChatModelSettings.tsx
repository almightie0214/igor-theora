import { useEffect, useRef, useState } from 'react'
import { errorText, request, type AccountProvider } from './api'
import { useChatCatalog } from './ChatModel'
import { IconButton } from './icons'
import { sameModel, shortWindow } from './ModelPicker'

export function ChatModelSettings({version, providers, refresh}: {version:number; providers:AccountProvider[]; refresh:() => void}) {
  const result = useChatCatalog(version)
  const data = result?.data
  const [pending,setPending] = useState<Record<string,{data:typeof data; shown:boolean}>>({})
  const [errors,setErrors] = useState<Record<string,string>>({})
  const [retrying,setRetrying] = useState<Record<string,boolean>>({})
  // A click on the new snapshot can arrive before its effect clears the previous edits.
  useEffect(() => {
    setPending(old => Object.fromEntries(Object.entries(old).filter(([,edit]) => edit.data === data)))
  },[data])
  async function save(provider:string, model:string, shown:boolean) {
    const key = provider+'/'+model
    const edit = {data,shown}
    setPending(old => ({...old,[key]:edit}))
    setErrors(old => ({...old,[provider]:''}))
    try {
      await request('/api/settings/chat-models',{provider,model,shown},undefined,'PUT')
    } catch (e) {
      setErrors(old => ({...old,[provider]:errorText(e)}))
      setPending(old => {
        if (old[key] !== edit) return old
        const next = {...old}
        delete next[key]
        return next
      })
    } finally {
      refresh()
    }
  }
  async function retry(provider:string) {
    setRetrying(old => ({...old,[provider]:true}))
    setErrors(old => ({...old,[provider]:''}))
    try {
      await request('/api/models/refresh',{provider})
    } catch (e) {
      setErrors(old => ({...old,[provider]:errorText(e)}))
    } finally {
      setRetrying(old => ({...old,[provider]:false}))
      refresh()
    }
  }
  // Rows keep the order they had when first shown, enabled first, so a click never moves the row under the pointer.
  const rank = useRef(new Map<string,number>())
  for (const m of data ? data.models.toSorted((a,b) => Number(b.shown) - Number(a.shown)) : [])
    if (!rank.current.has(m.provider+'/'+m.model)) rank.current.set(m.provider+'/'+m.model,rank.current.size)
  const ids = data ? [...new Set([...data.models.map(m => m.provider),...Object.keys(data.problems)])] : []
  if (!ids.length && !result?.error) return null
  return <div className="chat-models">
    <div className="s-head"><h2>대화에서 고를 모델</h2><small>대화 화면의 모델 목록에 보일 것</small></div>
    {result?.error && <p className="model-error" role="alert">{result.error}</p>}
    {data && ids.map(id => {
      const name = providers.find(p => p.id === id)?.name || id
      const problem = data.problems[id]
      const rows = data.models.filter(m => m.provider === id).toSorted((a,b) => rank.current.get(a.provider+'/'+a.model)! - rank.current.get(b.provider+'/'+b.model)!)
      const fixed = (m: typeof rows[number]) => !!data.default && sameModel(data.default,m)
      const on = (m: typeof rows[number]) => fixed(m) || (pending[id+'/'+m.model]?.shown ?? m.shown)
      return <section key={id} className="s-group chat-model-provider" aria-label={name}>
        <h3>{name}{rows.length > 0 && <small>{rows.filter(on).length} / {rows.length}</small>}
          {problem && <span className="s-end"><IconButton name="refresh" label={name+' 모델 다시 조회'} disabled={retrying[id]} onClick={() => void retry(id)}/></span>}</h3>
        {problem && <p role="alert" className="model-error">{problem}</p>}
        {errors[id] && <p role="alert" className="model-error">{errors[id]}</p>}
        {rows.map(m => {
          const key = id+'/'+m.model
          return <label className="s-row chat-model-row" key={key}>
            <input type="checkbox" title={fixed(m) ? '새 대화의 기본 모델은 항상 표시됩니다' : undefined}
              checked={on(m)} disabled={fixed(m) || key in pending}
              onChange={e => void save(id,m.model,e.target.checked)}/>
            <span><b>{m.model}</b>{fixed(m) && <span className="tag">기본</span>}</span>
            <small>{shortWindow(m.context_window)}</small>
            <small>{m.efforts.length > 1 ? m.efforts[0]+'–'+m.efforts.at(-1) : m.efforts[0] || '—'}</small>
          </label>
        })}
      </section>
    })}
  </div>
}
