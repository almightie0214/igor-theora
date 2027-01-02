export type Target = {provider: string; model: string; effort: string; service_tier?: string; context_window?: number}
export type Model = {
  provider: string; model: string; context_window?: number; provider_context_window?: number
  configured: boolean; manual_only?: boolean; efforts: string[] | null; service_tiers: string[] | null
}
export const sameModel = (a: Pick<Target,'provider'|'model'>, b: Pick<Target,'provider'|'model'>) =>
  a.provider === b.provider && a.model === b.model
export const providerWindow = (m?: Model) => m?.provider_context_window
// A model reads as its id without the path of an organization: claude-opus-5-6 is "claude opus 5.6". It is the same name
// whatever answers it, and how it was reached stands beside it. The full id stays in titles.
export const modelLabel = (model: string) => model.slice(model.lastIndexOf('/')+1).split('-')
  .reduce((out,w,i,words) => out + (/^\d+$/.test(w) && /^\d+$/.test(words[i-1]) ? '.' : ' ') + w)
/** A custom API names a particular server even before an account has answered. */
export const serverName = (provider?: string) => provider?.startsWith('custom:') ? provider.slice('custom:'.length) : ''
/** Where there is no company heading, keep the server visible even on a narrow screen. */
export const targetLabel = ({provider, model}: {provider?: string; model: string}) =>
  [serverName(provider), modelLabel(model)].filter(Boolean).join(' · ')
/** A search finds a model by its full id or by the name shown. */
export const matches = (m: Pick<Target,'provider'|'model'>, query: string) =>
  [m.model,modelLabel(m.model)].some(s => s.toLowerCase().includes(query.trim().toLowerCase()))
export const shortWindow = (n?: number) => !n ? '' : n >= 1e6 ? Math.round(n/1e4)/100+'M' : n >= 1000 ? Math.round(n/1000)+'k' : String(n)
