import { expect, it, vi } from 'vitest'
import { button, conversation, element, open, reply, select } from './console_fixture'

const press = async (name: string) => (await button(name)).click()
const pick = async (text: string) => (await element('dialog .provider-pick', text)).click()

it('이름·주소·키를 한 번에 적어 연결하고, 키가 거절되면 주소도 남기지 않으며, 마지막 계정과 함께 주소를 지운다', async () => {
  const id = 'custom:local'
  const endpoint = {id, format: 'responses', base_url: 'http://localhost:11434/v1', context_window: 128000}
  let list: {id: string}[] = [], inUse = true, keys: string[] = []
  reply('/api/settings/providers', (req: RequestInit) => {
    if (req.method === 'PUT') {
      const next = JSON.parse(String(req.body)).custom_providers
      if (!next.length && list.length && inUse) return Response.json({error: '먼저 역할에서 빼세요'}, {status: 400})
      list = next
    }
    return Response.json({custom_providers: list})
  })
  reply('/api/accounts', (req: RequestInit) => {
    if (req.method === 'POST') {
      const body = JSON.parse(String(req.body))
      if (body.provider !== id) return Response.json({error: '키를 확인하세요'}, {status: 400})
      keys.push(body.key)
      return Response.json({ok: true})
    }
    return Response.json({providers: list.map(p => ({...p, name: p.id, group: p.id, group_name: p.id, key: true, optional_key: true})),
      accounts: keys.map((key, i) => ({provider: id, account: id + i, logged_in: true, kind: key ? 'key' : 'no_key'}))})
  })
  for (const i of [0, 1]) reply('/api/accounts/' + encodeURIComponent(id + i), () => { keys = keys.slice(0, -1); return Response.json({provider: id}) })
  reply('/api/accounts/refresh', {errors: {}})
  await open('/settings/accounts')
  await element('.s-note', '아직 없습니다')
  async function connect(fields: Record<string, string>) {
    await press('계정 추가')
    await pick('사용자 지정')
    await pick('API 주소')
    const form = await element('dialog form') as HTMLFormElement
    for (const [name, value] of Object.entries(fields)) form.querySelector<HTMLInputElement>('[name=' + name + ']')!.value = value
    const save = await button('연결')
    await vi.waitFor(() => expect(save.disabled).toBe(false))
    const formats = Array.from(form.querySelector('select')!.options, o => o.value)
    save.click()
    return formats
  }
  expect(await connect({id: 'Local', url: endpoint.base_url, format: endpoint.format, key: 'fixture', size: '128,000'})).toEqual(['responses', 'chat_completions', 'messages', 'gemini'])
  expect((await element('.company[aria-label="local"] .s-account', 'API 키 · OpenAI Responses')).textContent).toContain(endpoint.base_url)
  expect([list, keys]).toEqual([[endpoint], ['fixture']])
  await press('계정 추가')
  await pick('사용자 지정')
  await pick('이미 적은 주소에 키를 더합니다')
  await element('dialog input[type=password]')
  await press('저장')
  await element('.s-account', '키 없음')
  expect(keys).toEqual(['fixture', ''])
  await connect({id: 'broken', url: 'http://localhost:8081/v1', key: 'wrong'})
  await element('dialog [role=alert]', '키를 확인하세요')
  expect(list).toEqual([endpoint])
  await press('뒤로')
  await press('뒤로')
  await press('취소')
  for (const account of ['local1', 'local0']) {
    await press(account + ' 제거')
    await element('dialog', '마지막 계정이면 적어 둔 주소도 지웁니다')
    await press('제거')
    await vi.waitFor(() => expect(document.body.textContent).not.toContain(account))
  }
  // A role still names it, so the address stays with the reason, and can go later.
  await element('[role=alert]', '먼저 역할에서 빼세요')
  await element('.company[aria-label="local"] .s-account', '계정 없음')
  inUse = false
  await press('local 주소 삭제')
  await element('.s-note', '아직 없습니다')
  expect(list).toEqual([])
})

it('에이전트 명령과 인자를 등록하고 공식 CLI 로그인과 자체 격리를 표시한다', async () => {
  let list: {id: string}[] = [], login: unknown
  reply('/api/settings/providers', (req: RequestInit) => {
    if (req.method === 'PUT') list = JSON.parse(String(req.body)).custom_providers
    return Response.json({custom_providers: list})
  })
  reply('/api/accounts', (req: RequestInit) => {
    if (req.method === 'POST') { login = JSON.parse(String(req.body)); return Response.json({ok: true}) }
    return Response.json({providers: [{id: 'agy', name: 'Antigravity', transport: 'cli', group: 'google', group_name: 'Google'}, ...list.map(p => ({...p, name: p.id, transport: 'cli', group: p.id, group_name: p.id}))],
      accounts: [{account: 'agy', provider: 'agy', kind: 'cli', logged_in: true}, ...list.map(p => ({account: p.id, provider: p.id, kind: 'cli', logged_in: true}))]})
  })
  reply('/api/accounts/refresh', {errors: {}})
  await open('/settings/accounts')
  await element('.company[aria-label="Google"]', '에이전트 자체 격리')
  await press('계정 추가')
  await pick('사용자 지정')
  await pick('에이전트 명령')
  const form = await element('dialog form') as HTMLFormElement
  form.querySelector<HTMLInputElement>('[name=id]')!.value = 'local'
  form.querySelector<HTMLInputElement>('[name=command]')!.value = 'opencode'
  form.querySelector<HTMLTextAreaElement>('[name=args]')!.value = 'acp\nwith spaces'
  const save = await button('연결')
  await vi.waitFor(() => expect(save.disabled).toBe(false))
  save.click()
  expect((await element('.company[aria-label="local"] .s-account', 'ACP')).textContent).toContain('opencode acp with spaces')
  expect(list).toEqual([{id: 'acp:local', command: 'opencode', args: ['acp', 'with spaces']}])
  await press('local 제거')
  await press('제거')
  await vi.waitFor(() => expect(list).toEqual([]))
  await press('계정 추가')
  await pick('Google')
  await button('공식 CLI 로그인')
  expect(Array.from(document.querySelectorAll('dialog footer button'), b => b.textContent?.trim())).toEqual(['뒤로', '공식 CLI 로그인'])
  await press('공식 CLI 로그인')
  await vi.waitFor(() => expect(login).toEqual({provider: 'agy'}))
})

it('회사의 순서와 주력 모델을 바꾸며, 주소로 연결할 서비스는 추가 목록에 없고, 준비가 끝나면 첫 대화를 연다', async () => {
  const company = (group: string, group_name: string, more = {}) => ({id: group, name: group_name, group, group_name, key: true, ...more})
  const account = (provider: string, more = {}) => ({provider, account: provider, logged_in: true, kind: 'key', ...more})
  const spent = {account: 'openai-2', windows: [{label: '5h', remaining_percent: 0, resets_at: null}, {label: '1주 · Fable', remaining_percent: 40, resets_at: null}]}
  reply('/api/accounts', {providers: [company('openai', 'OpenAI'), company('anthropic', 'Anthropic'), company('hive', 'Hive', {by_address: true}), company('typesafe', 'TypeSafe (Jev)', {judge_only: true})],
    accounts: [account('typesafe'), account('hive'), account('openai'), account('openai', spent), account('anthropic')]})
  const model = (provider: string, name: string) => ({provider, model: name})
  let auto: {companies: {group: string; main?: unknown; models: unknown[]}[]} = {companies: [
    {group: 'anthropic', main: model('anthropic', 'claude-opus-5-6'), models: [model('anthropic', 'claude-opus-5-6'), model('anthropic', 'claude-haiku-5-5')]},
    {group: 'openai', main: model('openai', 'gpt-6.3-astra'), models: [model('openai', 'gpt-6.3-astra'), model('openai', 'gpt-6.2-sol')]}, {group: 'hive', models: []}]}
  const changes: unknown[] = []
  reply('/api/settings/auto', (req: RequestInit) => {
    if (req.method !== 'PUT') return Response.json(auto)
    const change = JSON.parse(String(req.body))
    changes.push(change)
    auto = {companies: change.order?.map((g: string) => auto.companies.find(c => c.group === g)) ?? auto.companies.map(c => c.group === change.group ? {...c, main: change.main} : c)}
    return Response.json({ok: true})
  })
  reply('/api/models/used', {models: [], problems: {hive: '목록 조회 실패'}, effort_candidates: []})
  let checks: unknown[] = [{name: 'sandbox', value: '준비됨'}, {name: 'git', problem: 'git이 없습니다'}]
  reply('/api/checks', () => Response.json(checks))
  await open('/settings/accounts')
  const names = () => Array.from(document.querySelectorAll('.company-who b'), b => b.textContent)
  await vi.waitFor(() => expect(names()).toEqual(['Anthropic', 'OpenAI', 'Hive', 'TypeSafe (Jev)']))
  await element('.company[aria-label="Hive"] .company-who [role=alert]', '목록 조회 실패')
  await element('.company[aria-label="TypeSafe (Jev)"] .company-who', '판정 전용')
  expect(Array.from(document.querySelectorAll('.s-account'), row => !!row.querySelector('em'))).toEqual([false, false, true, false, false])
  // The accounts of a company have handles of their own, and the keys move the company alone.
  const handle = await button('OpenAI 순서 변경')
  handle.focus()
  handle.dispatchEvent(new KeyboardEvent('keydown', {key: 'ArrowUp', altKey: true, bubbles: true}))
  expect(names()).toEqual(['OpenAI', 'Anthropic', 'Hive', 'TypeSafe (Jev)'])
  expect(document.activeElement?.getAttribute('aria-label')).toBe('OpenAI 순서 변경')
  document.activeElement!.dispatchEvent(new KeyboardEvent('keydown', {key: 'ArrowDown', altKey: true, bubbles: true}))
  expect(names()).toEqual(['Anthropic', 'OpenAI', 'Hive', 'TypeSafe (Jev)'])
  expect(document.activeElement?.getAttribute('aria-label')).toBe('OpenAI 순서 변경')
  select(await element('select[aria-label="OpenAI 주력 모델"]'), 'openai/gpt-6.2-sol')
  await vi.waitFor(() => expect(changes).toEqual([{order: ['openai', 'anthropic', 'hive']}, {order: ['anthropic', 'openai', 'hive']}, {group: 'openai', main: model('openai', 'gpt-6.2-sol')}]))
  await press('계정 추가')
  await element('dialog .provider-pick', 'ChatGPT')
  expect(Array.from(document.querySelectorAll('dialog .provider-pick b'), b => b.textContent)).toEqual(['OpenAI', 'Anthropic', 'TypeSafe (Jev)', '사용자 지정'])
  await press('취소')
  await element('.ready', 'Git: git이 없습니다')
  checks = []
  await open('/settings/accounts')
  await element('.ready', '첫 대화의 모델은 Anthropic claude opus 5.6입니다')
  await press('첫 대화 시작')
  await vi.waitFor(() => expect([location.pathname, document.querySelector('.set-dlg')]).toEqual(['/', null]))
  conversation()
  await open('/settings/accounts')
  await element('.company[aria-label="OpenAI"]')
  await vi.waitFor(() => expect(document.querySelector('.ready')).toBeNull())
})

it('새 대화는 계정이 없으면 계정 추가 하나만, 있으면 프로젝트를 골랐을 때의 예시와 최근 것을 보인다', async () => {
  reply('/api/accounts', {accounts: [], providers: []})
  await open('/')
  ;(await element('.empty .step', '계정 추가')).click()
  await element('.set-dlg .btn.primary', '계정 추가')
  expect([document.querySelectorAll('.empty .step').length, document.querySelector('.empty .ideas')]).toEqual([1, null])
  reply('/api/accounts', {accounts: [{provider: 'openai', account: 'openai', logged_in: true}], providers: [{id: 'openai', name: 'OpenAI', group: 'openai', group_name: 'OpenAI', key: true}]})
  reply('/api/models/used', {models: [], problems: {openai: '목록 조회 실패'}, effort_candidates: []})
  await open('/')
  await element('.empty .step', '목록 조회 실패')
  await element('.empty .ideas button', '이 저장소가 무엇을 하는지 알려 줘')
  const target = {provider: 'openai', model: 'gpt-6.3-astra', efforts: ['low', 'medium'], used: true, context_window: 922000, family: 'gpt-astra', group: 'openai', group_name: 'OpenAI'}
  reply('/api/models/used', {models: [target], problems: {}, effort_candidates: []})
  reply('/api/conversations/defaults', {mode: 'default', model: {provider: target.provider, model: target.model, effort: 'medium'}})
  reply('/api/projects', [])
  await open('/')
  await button('대화 모델: gpt 6.3 astra')
  await vi.waitFor(() => expect([document.querySelector('.empty .step'), document.querySelector('.empty .ideas')]).toEqual([null, null]))
})

it('비어 있는 역할은 저절로 채운 모델을 보이고, 직접 정하면 그것으로 시작해 다시 자동으로 되돌리며, 대화 대체는 모두 빼면 아무도 이어받지 않는다', async () => {
  const astra = {provider: 'openai', model: 'gpt-6.3-astra', effort: 'high'}, opus = {provider: 'anthropic', model: 'claude-opus-5-6', effort: 'high'}
  let roles: Record<'assistant' | 'reader' | 'judge' | 'implementer' | 'reviewer' | 'orchestrator', unknown[]> & {alone?: boolean} = {assistant: [], reader: [], judge: [], implementer: [], reviewer: [], orchestrator: []}
  const writes: typeof roles[] = []
  reply('/api/settings/roles', (req: RequestInit) => {
    if (req.method === 'PUT') { roles = JSON.parse(String(req.body)).roles; writes.push(roles) }
    const filled = (['orchestrator', 'implementer', 'assistant'] as const).filter(role => !roles[role].length && !(role === 'assistant' && roles.alone))
    return Response.json({roles, auto: Object.fromEntries(filled.map(role => [role, [astra, opus]]))})
  })
  reply('/api/accounts', {providers: [{id: 'openai', name: 'OpenAI', group: 'openai', group_name: 'OpenAI'}, {id: 'anthropic', name: 'Anthropic', group: 'anthropic', group_name: 'Anthropic'}], accounts: []})
  reply('/api/models', [])
  const own = (m: typeof astra, group_name: string, more = {}) => ({...m, used: true, context_window: 1000000, efforts: ['low', 'high'], group: m.provider, group_name, ...more})
  reply('/api/models/used', {problems: {}, effort_candidates: [], models: [own(astra, 'OpenAI'), own({...astra, model: 'gpt-6.2-astra'}, 'OpenAI', {used: false, older: true}), own(opus, 'Anthropic'),
    own({...opus, model: 'claude-opus-5-5'}, 'Anthropic', {older: true}), own({...opus, model: 'claude-opus-4-5'}, 'Anthropic', {used: false, older: true})]})
  await open('/settings/models')
  await element('[data-setting="implementer"]', '자동 · gpt 6.3 astra 외 1개')
  ;(await element('[data-page="implementer"]')).click()
  await element('.s-inner .s-row', 'Anthropic · high')
  await press('직접 정하기')
  await element('.model-group .model-pick', 'claude opus 5.6')
  await press('자동으로 되돌리기')
  await vi.waitFor(() => expect(writes.map(w => w.implementer)).toEqual([[astra, opus], []]))
  await button('직접 정하기')
  await press('뒤로')
  ;(await element('[data-page="assistant"]', '자동 · gpt 6.3 astra 외 1개')).click()
  await element('.model-group .s-note', '원하지 않는 회사는 직접 정해서 빼세요')
  writes.length = 0
  await press('직접 정하기')
  await press('대화 대체 1번째 지우기')
  await vi.waitFor(() => expect(document.querySelectorAll('.model-group .model-pick')).toHaveLength(1))
  await press('대화 대체 1번째 지우기')
  await element('.s-inner', '선택한 대화 모델만 사용')
  expect(document.querySelector('.model-group .s-row')).toBeNull()
  await press('자동으로 되돌리기')
  await vi.waitFor(() => expect(writes.map(w => [w.assistant, w.alone])).toEqual([[[astra, opus], false], [[opus], false], [[], true], [[], false]]))
  await button('직접 정하기')
  // Earlier versions that nobody wants are folded, and a search finds them.
  await press('뒤로')
  const list = await element('button.um-pick', '3 / 3')
  list.click()
  const shown = () => Array.from(document.querySelectorAll('.um-item'), row => row.querySelector('span')!.title)
  await vi.waitFor(() => expect(shown()).toEqual(['gpt-6.3-astra', 'claude-opus-5-6', 'claude-opus-5-5']))
  const folds = Array.from(document.querySelectorAll<HTMLButtonElement>('.um-older'))
  expect(folds.map(b => b.textContent)).toEqual(['이전 버전 1개', '이전 버전 1개'])
  folds[1].click()
  await vi.waitFor(() => expect(shown()).toEqual(['gpt-6.3-astra', 'claude-opus-5-6', 'claude-opus-5-5', 'claude-opus-4-5']))
  const search = await element('input[aria-label="모델 찾기"]') as HTMLInputElement
  Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(search, '6.2')
  search.dispatchEvent(new Event('input', {bubbles: true}))
  await vi.waitFor(() => expect(shown()).toEqual(['gpt-6.2-astra']))
})
