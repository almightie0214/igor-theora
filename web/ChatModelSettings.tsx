import { useEffect, useState } from 'react'
import { errorText, request, type AccountProvider } from './api'
import { useChatCatalog } from './ChatModel'
import { IconButton } from './icons'
import { sameModel } from './ModelPicker'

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
  const ids = data ? [...new Set([...data.models.map(m => m.provider),...Object.keys(data.problems)])] : []
  if (!ids.length && !result?.error) return null
  return <div className="s-group">
    <div className="s-head"><h2>대화에서 고를 모델</h2></div>
    {result?.error && <p className="model-error" role="alert">{result.error}</p>}
    {data && ids.map(id => {
      const name = providers.find(p => p.id === id)?.name || id
      const problem = data.problems[id]
      return <section key={id} className="chat-model-provider" aria-label={name}>
        <div className="model-options-head"><h3>{name}</h3>
          {problem && <IconButton name="refresh" label={name+' 모델 다시 조회'} disabled={retrying[id]} onClick={() => void retry(id)}/>}</div>
        {problem && <p role="alert" className="model-error">{problem}</p>}
        {errors[id] && <p role="alert" className="model-error">{errors[id]}</p>}
        <div className="chat-model-grid">{data.models.filter(m => m.provider === id).map(m => {
          const key = id+'/'+m.model
          const fixed = !!data.default && sameModel(data.default,m)
          return <label className="s-row" key={key}>
            <input type="checkbox" title={fixed ? '새 대화의 기본 모델은 항상 표시됩니다' : undefined}
              checked={fixed || (pending[key]?.shown ?? m.shown)} disabled={fixed || key in pending}
              onChange={e => void save(id,m.model,e.target.checked)}/>{m.model}</label>
        })}</div>
      </section>
    })}
  </div>
}
