import type { ReactNode } from 'react'

type Entry = string | {one: string; other: string}
type Names<S extends string> = S extends `${string}{${infer N}}${infer Rest}` ? N | Names<Rest> : never
type Values<S extends string, V> = [Names<S>] extends [never] ? [] : [values: Record<Names<S>, V>]

/** The server writes the chosen language into the page. Korean is the source and has no table. */
export const language = document.documentElement.lang || 'ko'
const locales: Record<string, string> = {ko: 'ko-KR', ja: 'ja-JP', zh: 'zh-CN'}
export const locale = locales[language] ?? language
const tables = import.meta.glob<Record<string, Entry>>('../core/lang/*/text.json', {import: 'default'})
const table = await tables[`../core/lang/${language}/text.json`]?.() ?? {}

// One Korean word that needs two translations names its place after '#': say('줄바꿈#입력').
function find(source: string, values?: Record<string, unknown>) {
  const entry = table[source] ?? source.replace(/#[가-힣]+$/, '')
  return typeof entry === 'string' ? entry : entry[Number(values?.n) === 1 ? 'one' : 'other']
}

/** Text for the person in the chosen language; {name} takes a value. */
export function say<S extends string>(source: S, ...[values]: Values<S, string | number>): string {
  return find(source, values).replace(/\{(\w+)\}/g, (whole, name) => String((values as Record<string, unknown> | undefined)?.[name] ?? whole))
}

/** The same, for a sentence that holds elements. */
export function sayWith<S extends string>(source: S, ...[values]: Values<S, ReactNode>): ReactNode {
  return find(source, values).split(/\{(\w+)\}/).map((part, i) => i % 2 ? (values as Record<string, ReactNode>)[part] : part)
}
