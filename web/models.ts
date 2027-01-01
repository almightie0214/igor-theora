export type Target = {provider: string; model: string; effort: string; service_tier?: string; context_window?: number}
export type Model = {
  provider: string; model: string; context_window?: number; provider_context_window?: number
  configured: boolean; manual_only?: boolean; efforts: string[] | null; service_tiers: string[] | null
}
export const sameModel = (a: Pick<Target,'provider'|'model'>, b: Pick<Target,'provider'|'model'>) =>
  a.provider === b.provider && a.model === b.model
export const providerWindow = (m?: Model) => m?.provider_context_window
// A model reads as family and version: gemini-4-neon under gemini is "4 neon". The provider shows
// beside it, so an organization path and a leading provider name are dropped; the full id stays in titles.
export function modelLabel(model: string, provider: string) {
  let words = model.slice(model.lastIndexOf('/')+1).split('-')
  if (words.length > 1 && words[0].toLowerCase() === provider.toLowerCase()) words = words.slice(1)
  return words.reduce((out,w,i) => out + (i === 0 ? '' : /^\d+$/.test(w) && /^\d+$/.test(words[i-1]) ? '.' : ' ') + w, '')
}
/** A search finds a model by its full id or by the name shown. */
export const matches = (m: Pick<Target,'provider'|'model'>, query: string) =>
  [m.model,modelLabel(m.model,m.provider)].some(s => s.toLowerCase().includes(query.trim().toLowerCase()))
export const shortWindow = (n?: number) => !n ? '' : n >= 1e6 ? Math.round(n/1e4)/100+'M' : n >= 1000 ? Math.round(n/1000)+'k' : String(n)
