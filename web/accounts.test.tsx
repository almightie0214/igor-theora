import { expect, it, vi } from 'vitest'
import { button, conversation, element, open, reply, sendEvent, setWidth } from './console_fixture'

const press = async (name: string) => (await button(name)).click()
const pick = async (text: string) => (await element('dialog .provider-pick', text)).click()
const back = async () => (await element('dialog footer button', '뒤로')).click()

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
  await pick('local')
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

it('다른 프로그램과 인자를 등록하고 공식 프로그램 로그인과 자체 격리를 표시한다', async () => {
  let list: {id: string}[] = [], login: unknown
  reply('/api/settings/providers', (req: RequestInit) => {
    if (req.method === 'PUT') list = JSON.parse(String(req.body)).custom_providers
    return Response.json({custom_providers: list})
  })
  reply('/api/accounts', (req: RequestInit) => {
    if (req.method === 'POST') { login = JSON.parse(String(req.body)); return Response.json({ok: true}) }
    return Response.json({providers: [{id: 'agy', name: 'Antigravity CLI', transport: 'cli', group: 'google', group_name: 'Google'}, ...list.map(p => ({...p, name: p.id, transport: 'cli', group: p.id, group_name: p.id}))],
      accounts: [{account: 'agy', provider: 'agy', kind: 'cli', logged_in: true}, ...list.map(p => ({account: p.id, provider: p.id, kind: 'cli', logged_in: true}))]})
  })
  reply('/api/accounts/refresh', {errors: {}})
  await open('/settings/accounts')
  await element('.company[aria-label="Google"]', '에이전트 자체 격리')
  await press('계정 추가')
  await pick('사용자 지정')
  await pick('다른 프로그램')
  await element('dialog', '다른 앱에서 불러 쓰는 기능(ACP)이 있는 프로그램만 됩니다.')
  await element('dialog', '명령 뒤에 붙일 인자 · 한 줄에 하나')
  await element('dialog', '모델 조회 때부터 실행됩니다. 내 계정 권한으로 실행됩니다. 믿는 프로그램만 등록하고 비밀번호나 키는 넣지 마세요. 로그인은 그 프로그램에서 합니다.')
  const form = await element('dialog form') as HTMLFormElement
  form.querySelector<HTMLInputElement>('[name=id]')!.value = 'local'
  form.querySelector<HTMLInputElement>('[name=command]')!.value = 'opencode'
  form.querySelector<HTMLTextAreaElement>('[name=args]')!.value = 'acp\nwith spaces'
  const save = await button('연결')
  await vi.waitFor(() => expect(save.disabled).toBe(false))
  save.click()
  expect((await element('.company[aria-label="local"] .s-account', '다른 프로그램')).textContent).toContain('opencode acp with spaces')
  expect(list).toEqual([{id: 'acp:local', command: 'opencode', args: ['acp', 'with spaces']}])
  await press('local 제거')
  await press('제거')
  await vi.waitFor(() => expect(list).toEqual([]))
  await press('계정 추가')
  await pick('Google')
  expect(Array.from(document.querySelectorAll('dialog .provider-pick b'), b => b.textContent)).toEqual(['구독 · 공식 프로그램'])
  await pick('구독 · 공식 프로그램')
  await element('dialog', '이 PC에 설치된 Antigravity CLI에서 로그인합니다. 브라우저가 열리면 로그인을 마치세요.')
  await element('dialog', '단일 계정만 지원합니다.')
  expect(Array.from(document.querySelectorAll('dialog footer button'), b => b.textContent?.trim())).toEqual(['뒤로', '로그인'])
  await press('로그인')
  await vi.waitFor(() => expect(login).toEqual({provider: 'agy'}))
})

it('회사의 순서를 바꾸며, 주소로 연결할 서비스는 추가 목록에 없고, 준비가 끝나면 첫 대화를 연다', async () => {
  const company = (group: string, group_name: string, more = {}) => ({id: group, name: group_name, group, group_name, key: true, ...more})
  const account = (provider: string, more = {}) => ({provider, account: provider, logged_in: true, kind: 'key', ...more})
  const spent = {account: 'openai-2', windows: [{label: '5h', remaining_percent: 0, resets_at: null}, {label: '1주 · Fable', remaining_percent: 40, resets_at: null}]}
  reply('/api/accounts', {providers: [company('openai', 'OpenAI'), company('anthropic', 'Anthropic'), company('hive', 'Hive', {by_address: true}), company('typesafe', 'TypeSafe (Jev)', {judge_only: true})],
    accounts: [account('typesafe'), account('hive'), account('openai'), account('openai', spent), account('anthropic')]})
  let auto: {companies: {group: string; main?: unknown}[]} = {companies: [{group: 'anthropic', main: {provider: 'anthropic', model: 'claude-opus-5-6'}}, {group: 'openai', main: {provider: 'openai', model: 'gpt-6.3-astra'}}, {group: 'hive'}]}
  const changes: unknown[] = []
  reply('/api/settings/auto', (req: RequestInit) => {
    if (req.method !== 'PUT') return Response.json(auto)
    const change = JSON.parse(String(req.body))
    changes.push(change)
    auto = {companies: change.order.map((g: string) => auto.companies.find(c => c.group === g))}
    return Response.json({ok: true})
  })
  reply('/api/models/used', {models: [], problems: {hive: '목록 조회 실패'}, effort_candidates: []})
  let checks: unknown[] = [{name: 'sandbox', value: '준비됨'}, {name: 'git', problem: 'git이 없습니다'}]
  reply('/api/checks', () => Response.json(checks))
  await open('/settings/accounts')
  const names = () => Array.from(document.querySelectorAll('.company-who b'), b => b.textContent)
  await vi.waitFor(() => expect(names()).toEqual(['Anthropic', 'OpenAI', 'Hive', 'TypeSafe (Jev)']))
  await element('.company[aria-label="Hive"] .company-who [role=alert]', '목록 조회 실패')
  await element('.company[aria-label="TypeSafe (Jev)"] .company-who', '허락 판단 전용')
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
  await vi.waitFor(() => expect(changes).toEqual([{order: ['openai', 'anthropic', 'hive']}, {order: ['anthropic', 'openai', 'hive']}]))
  await press('계정 추가')
  await element('dialog .provider-pick', 'ChatGPT')
  expect(Array.from(document.querySelectorAll('dialog .provider-pick b'), b => b.textContent)).toEqual(['OpenAI', 'Anthropic', '허락 판단 전용', '사용자 지정'])
  expect(Array.from(document.querySelectorAll('dialog .provider-pick'), row => row.querySelector('.provider-pick-side')?.textContent ?? '')).toEqual(['ChatGPT', 'Claude', '', ''])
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

const astra = {provider: 'openai', model: 'gpt-6.3-astra', effort: 'high'}, opus = {provider: 'anthropic', model: 'claude-opus-5-6', effort: 'high'}

it('계정을 연결해 목록에 적은 모델을 계정 화면에 보이고, 적지 못했으면 까닭을 보인다', async () => {
  const none = {orchestrator: [], implementer: [], reviewer: [], reader: [], judge: []}
  let settings: object = {roles: {...none, orchestrator: [opus]}, auto: ['orchestrator', 'implementer', 'reviewer', 'reader']}
  reply('/api/settings/roles', () => Response.json(settings))
  await open('/settings/accounts')
  await element('[aria-label="연결한 계정"]')
  expect(document.querySelector('.set-dlg p[role=status]')).toBeNull()
  const luna = {...astra, model: 'gpt-6-luna'}
  settings = {roles: {...none, orchestrator: [opus, astra], implementer: [astra], reader: [luna]}, auto: ['orchestrator', 'implementer', 'reviewer', 'reader']}
  sendEvent('settings', {})
  await element('[aria-label="연결한 계정"] [role=status]', '역할마다 쓸 모델을 적어 두었습니다: gpt 6.3 astra (총괄 모델 · 작업 모델), gpt 6 luna (웹 읽기 모델)')
  settings = {...settings, unsettled: '자동 설정을 저장하지 못했습니다: 디스크가 가득 참'}
  sendEvent('settings', {})
  await element('[aria-label="연결한 계정"] [role=alert]', '디스크가 가득 참')
})

it('역할이 쓰는 모델의 새 버전을 알리고, 누를 때만 바꾼다', async () => {
  let newer = [{provider: 'anthropic', model: 'claude-opus-5-6', to: 'claude-opus-5-7', roles: ['orchestrator', 'reviewer']}]
  const taken: unknown[] = []
  reply('/api/settings/roles', () => Response.json({roles: {orchestrator: [opus], implementer: [], reviewer: [opus], reader: [], judge: []}, auto: [], newer}))
  reply('/api/settings/roles/newer', (req: RequestInit) => { taken.push(JSON.parse(String(req.body))); newer = []; return Response.json({ok: true}) })
  await open('/')
  await element('.banner[role=status]', '새 버전의 모델이 나왔습니다: claude opus 5.6 → claude opus 5.7')
  await press('닫기')
  await vi.waitFor(() => expect(document.querySelector('.banner[role=status]')).toBeNull())
  // The news stays closed, and the settings still offer the version.
  await open('/settings/models', true)
  await element('[aria-label="새 버전의 모델"] .s-row', '총괄 모델 · 검토 모델')
  expect([document.querySelector('.banner[role=status]'), taken.length]).toEqual([null, 0])
  await press('claude opus 5.6 새 버전으로 바꾸기')
  await vi.waitFor(() => expect([document.querySelector('[aria-label="새 버전의 모델"]'), taken]).toEqual([null, [{provider: 'anthropic', model: 'claude-opus-5-6'}]]))
})

it('자동 설정이 적은 목록을 고치면 그 목록만 저장하고, 비우면 무엇을 못 하는지 보이며, 다시 자동 설정으로 채운다', async () => {
  const filled = [astra, opus]
  let roles: Record<string, typeof filled> = {orchestrator: filled, implementer: filled, reviewer: [], reader: [], judge: []}
  const writes: unknown[] = []
  reply('/api/settings/roles', (req: RequestInit) => {
    if (req.method === 'PUT') {
      const sent: Record<string, typeof filled | null> = JSON.parse(String(req.body)).roles
      writes.push(sent)
      for (const [role, list] of Object.entries(sent)) roles = {...roles, [role]: list ?? filled}
    }
    return Response.json({roles, auto: Object.keys(roles).filter(role => JSON.stringify(roles[role]) === JSON.stringify(filled))})
  })
  reply('/api/accounts', {providers: [{id: 'openai', name: 'OpenAI', group: 'openai', group_name: 'OpenAI'}, {id: 'anthropic', name: 'Anthropic', group: 'anthropic', group_name: 'Anthropic'}], accounts: []})
  reply('/api/models', [])
  const own = (m: typeof astra, group_name: string, more = {}) => ({...m, used: true, context_window: 1000000, efforts: ['low', 'high'], group: m.provider, group_name, ...more})
  reply('/api/models/used', {problems: {}, effort_candidates: [], models: [own(astra, 'OpenAI'), own({...astra, model: 'gpt-6.2-astra'}, 'OpenAI', {used: false, older: true}), own(opus, 'Anthropic'),
    own({...opus, model: 'claude-opus-5-5'}, 'Anthropic', {older: true}), own({...opus, model: 'claude-opus-4-5'}, 'Anthropic', {used: false, older: true})]})
  await open('/settings/models')
  await element('[data-setting="reviewer"]', '비어 있음')
  ;(await element('[data-page="implementer"]', 'gpt 6.3 astra 외 1개')).click()
  await element('.model-group', '자동 설정이 회사마다 모델 하나씩 적은 목록입니다')
  await press('작업 모델 2번째 지우기')
  await vi.waitFor(() => expect(document.querySelectorAll('.model-group .model-pick')).toHaveLength(1))
  await press('작업 모델 1번째 지우기')
  await element('.s-inner .s-head', '없으면 Task를 돌리지 못하고, 대화 모델이 큰 일도 직접 합니다')
  await press('자동 설정으로 채우기')
  await vi.waitFor(() => expect(writes).toEqual([{implementer: [astra]}, {implementer: []}, {implementer: null}]))
  await element('.model-group', '자동 설정이 회사마다 모델 하나씩 적은 목록입니다')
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

it('회사마다 세 가지 연결을 순서대로 보이고, 없는 방식은 감추며, 설치 안내와 허락 판단 전용을 안내한다', async () => {
  setWidth(390)
  const pass = {command: 'irm https://chatgpt.com/codex/install.ps1 | iex', docs: 'https://learn.chatgpt.com/docs/codex/cli', windows: true}
  let museMissing = true, installed = 0, login: unknown, printed: {provider: string; url: string; code: string} | undefined, callOff = () => {}
  const providers = () => [
    {id: 'codex', name: 'ChatGPT (codex)', group: 'openai', group_name: 'OpenAI', transport: 'direct', subscription: true},
    {id: 'codex-cli', name: 'Codex CLI', group: 'openai', group_name: 'OpenAI', transport: 'cli', subscription: true, install: pass},
    {id: 'openai', name: 'OpenAI', group: 'openai', group_name: 'OpenAI', key: true},
    {id: 'gemini', name: 'Gemini', group: 'google', group_name: 'Google', key: true},
    {id: 'vertex', name: 'Vertex AI', group: 'google', group_name: 'Google', service_account: true, transport: 'direct'},
    {id: 'agy', name: 'Antigravity CLI', group: 'google', group_name: 'Google', transport: 'cli', subscription: true},
    {id: 'xai', name: 'xAI', group: 'xai', group_name: 'xai', key: true},
    {id: 'muse-cli', name: 'Muse Code', group: 'meta', group_name: 'Meta', transport: 'cli', subscription: true,
      ...museMissing && {install: {command: 'irm https://dev.meta.ai/install.ps1 | iex', docs: 'https://dev.meta.ai/docs/muse-code', windows: true}}},
    {id: 'meta', name: 'Meta', group: 'meta', group_name: 'Meta', key: true},
    {id: 'typesafe', name: 'TypeSafe (Jev)', group: 'typesafe', group_name: 'TypeSafe (Jev)', key: true, judge_only: true},
    {id: 'google', name: 'Google (Gemini decision)', group: 'google', group_name: 'Google', key: true, judge_only: true},
    {id: 'custom:local', name: 'custom:local', group: 'custom:local', group_name: 'custom:local', optional_key: true},
  ]
  reply('/api/accounts', (req: RequestInit) => {
    if (req.method === 'POST') { login = JSON.parse(String(req.body)); return new Promise<Response>(resolve => { callOff = () => resolve(Response.json({error: '로그인이 취소됨'}, {status: 400})) }) }
    return Response.json({providers: providers(), accounts: [], login: printed})
  })
  reply('/api/accounts/login', (req: RequestInit) => { expect(req.method).toBe('DELETE'); printed = undefined; callOff(); return Response.json({ok: true}) })
  reply('/api/settings/providers', {custom_providers: []})
  reply('/api/accounts/refresh', {errors: {}})
  reply('/api/accounts/check-install', () => {
    installed++
    if (installed > 1) { museMissing = false; return Response.json({provider: 'muse-cli', installed: true}) }
    return Response.json({provider: 'muse-cli', installed: false})
  })
  await open('/settings/accounts')
  await press('계정 추가')
  const rows = () => Array.from(document.querySelectorAll('dialog .provider-pick'), row => [row.querySelector('b')!.textContent, row.querySelector('.provider-pick-side')?.textContent ?? ''])
  expect(rows()).toEqual([['OpenAI', 'ChatGPT'], ['Google', 'Gemini'], ['xai', 'Grok'], ['Meta', 'Muse'], ['허락 판단 전용', ''], ['사용자 지정', '']])
  await pick('OpenAI')
  await vi.waitFor(() => expect(rows()).toEqual([['구독 · 직접 연결', 'ChatGPT'], ['구독 · 공식 프로그램', '설치 필요 Codex CLI'], ['API 키', '']]))
  await back()
  await vi.waitFor(() => expect(rows()).toEqual([['OpenAI', 'ChatGPT'], ['Google', 'Gemini'], ['xai', 'Grok'], ['Meta', 'Muse'], ['허락 판단 전용', ''], ['사용자 지정', '']]))
  await pick('Google')
  await vi.waitFor(() => expect(rows()).toEqual([['구독 · 공식 프로그램', 'Antigravity CLI'], ['API 키', 'Gemini, Vertex AI']]))
  await pick('API 키')
  await vi.waitFor(() => expect(document.querySelector('dialog header')?.textContent).toBe('Google API 키'))
  await vi.waitFor(() => expect(rows()).toEqual([['Gemini', ''], ['Vertex AI', '서비스 계정']]))
  await pick('Gemini')
  await element('dialog label', 'API 키')
  await back()
  await vi.waitFor(() => expect(rows()).toEqual([['Gemini', ''], ['Vertex AI', '서비스 계정']]))
  await back()
  await vi.waitFor(() => expect(rows()).toEqual([['구독 · 공식 프로그램', 'Antigravity CLI'], ['API 키', 'Gemini, Vertex AI']]))
  await back()
  await vi.waitFor(() => expect(rows()).toEqual([['OpenAI', 'ChatGPT'], ['Google', 'Gemini'], ['xai', 'Grok'], ['Meta', 'Muse'], ['허락 판단 전용', ''], ['사용자 지정', '']]))
  await pick('xai')
  await vi.waitFor(() => expect(rows()).toEqual([['API 키', '']]))
  await pick('API 키')
  await element('dialog label', 'API 키')
  await back()
  await vi.waitFor(() => expect(rows()).toEqual([['API 키', '']]))
  await back()
  await vi.waitFor(() => expect(rows()).toEqual([['OpenAI', 'ChatGPT'], ['Google', 'Gemini'], ['xai', 'Grok'], ['Meta', 'Muse'], ['허락 판단 전용', ''], ['사용자 지정', '']]))
  await pick('허락 판단 전용')
  await element('dialog', '명령이나 도구를 써도 되는지 판단할 때만 쓰는 모델입니다. 대화에는 쓰지 않습니다.')
  await vi.waitFor(() => expect(rows()).toEqual([['TypeSafe', 'Jev'], ['Google', 'Gemini decision']]))
  await back()
  await vi.waitFor(() => expect(rows()).toEqual([['OpenAI', 'ChatGPT'], ['Google', 'Gemini'], ['xai', 'Grok'], ['Meta', 'Muse'], ['허락 판단 전용', ''], ['사용자 지정', '']]))
  await pick('사용자 지정')
  await vi.waitFor(() => expect(rows()).toEqual([['API 주소', 'LM Studio 등'], ['다른 프로그램', 'opencode 등'], ['local', '키 추가']]))
  await back()
  await vi.waitFor(() => expect(rows()).toEqual([['OpenAI', 'ChatGPT'], ['Google', 'Gemini'], ['xai', 'Grok'], ['Meta', 'Muse'], ['허락 판단 전용', ''], ['사용자 지정', '']]))
  await pick('Meta')
  await vi.waitFor(() => expect(rows()).toEqual([['구독 · 공식 프로그램', '설치 필요 Muse Code'], ['API 키', '']]))
  await pick('구독 · 공식 프로그램')
  await vi.waitFor(() => expect(document.querySelector('dialog header')?.textContent).toBe('Muse Code 설치'))
  await element('dialog', '이 PC에 Muse Code가 없습니다.')
  await element('dialog li', '시작 메뉴에서 PowerShell을 찾아 엽니다')
  await element('dialog li', '아래 명령을 붙여 넣고 Enter를 누릅니다')
  await element('dialog code', 'irm https://dev.meta.ai/install.ps1 | iex')
  await element('dialog li', '끝나면 ‘다시 확인’을 누릅니다')
  expect((await element('dialog a', '공식 설치 안내') as HTMLAnchorElement).href).toBe('https://dev.meta.ai/docs/muse-code')
  const copy = vi.spyOn(navigator.clipboard, 'writeText').mockResolvedValue()
  await press('복사')
  await vi.waitFor(() => expect(copy).toHaveBeenCalledWith('irm https://dev.meta.ai/install.ps1 | iex'))
  expect(Array.from(document.querySelectorAll('dialog footer button'), b => b.textContent?.trim())).toEqual(['뒤로', '다시 확인'])
  await press('다시 확인')
  await element('dialog [role=alert]', '아직 찾지 못했습니다. 설치가 끝났으면 Theora를 다시 시작하세요.')
  await press('다시 확인')
  await vi.waitFor(() => expect(document.querySelector('dialog header')?.textContent).toBe('Muse Code 로그인'))
  await element('dialog', '이 PC에 설치된 Muse Code에서 로그인합니다. 로그인을 누르면 로그인 페이지와 확인 코드가 나옵니다.')
  await element('dialog', '구독이 있으면 구독 한도를 쓰고, 없으면 쓴 만큼 요금이 나올 수 있습니다. 시험 지원 중인 연결입니다.')
  expect(Array.from(document.querySelectorAll('dialog footer button'), b => b.textContent?.trim())).toEqual(['뒤로', '로그인'])
  await press('로그인')
  await vi.waitFor(() => expect(login).toEqual({provider: 'muse-cli'}))
  // The program prints its page and its code, and waits until the person approves or calls it off.
  printed = {provider: 'muse-cli', url: 'https://auth.meta.com/oauth/device/?code=ABCD-2345', code: 'ABCD-2345'}
  sendEvent('settings', {})
  expect((await element('dialog a', '로그인 페이지 열기') as HTMLAnchorElement).href).toBe(printed.url)
  await element('dialog code', 'ABCD-2345')
  await press('로그인 취소')
  await vi.waitFor(() => expect(Array.from(document.querySelectorAll('dialog footer button'), b => b.textContent?.trim())).toEqual(['뒤로', '로그인']))
  expect(document.querySelector('dialog [role=alert]')).toBeNull()
})
