import { useEffect, useState } from 'react'
import { errorText, request } from './api'
import { Icon } from './icons'

type Branches = Record<string, {branch?: string; error?: string}>

/** The branch each project is on, read once: every one is a git call. */
export function useBranches(repos: string[]) {
  const [branches, setBranches] = useState<Branches>({})
  const list = repos.join('\n')
  useEffect(() => {
    const abort = new AbortController()
    for (const repo of list ? list.split('\n') : []) request<{branch: string}>('/api/projects/branch?repo=' + encodeURIComponent(repo), undefined, abort.signal)
      .catch(e => ({error: errorText(e)}))
      .then(found => { if (!abort.signal.aborted) setBranches(all => ({...all, [repo]: found})) })
    return () => abort.abort()
  }, [list])
  return branches
}
export const Branch = ({name}: {name: string}) => <span className="branch"><Icon name="branch"/>{name}</span>
