import { expect, it, vi } from 'vitest'
import { button, conversation, element, open, reply, sendEvent } from './console_fixture'

const choices = [
  {provider:'custom:local',model:'spring',used:true,context_window:200000,efforts:['low']},
  {provider:'openai',model:'fixture',used:false,context_window:100000,efforts:['low','medium','high']},
  {provider:'openai',model:'autumn',used:false,context_window:100000,efforts:['low']},
  {provider:'hive',model:'winter',used:true,context_window:100000,efforts:null},
  {provider:'custom:local',model:'quiet',used:true,context_window:200000,efforts:[]},
]
const candidates = ['low','medium','high','xhigh','max']
const list = (models: unknown[]) => ({models,problems:{},effort_candidates:candidates})

it('대화에서는 컨텍스트를 아는 사용 모델과 현재 모델의 모든 effort를 보이고, effort를 아직 모르는 모델은 후보를 보인다', async () => {
  reply('/api/models/used',list(choices))
  await open(conversation())
  const select = await element('select[aria-label="대화 모델"]','spring') as HTMLSelectElement
  expect(Array.from(select.options,o => o.value)).toEqual(['custom:local/spring','custom:local/quiet','hive/winter','openai/fixture'])
  expect(Array.from(select.querySelectorAll('optgroup'),g => g.label)).toEqual(['custom:local','hive','openai'])
  expect(select.value).toBe('openai/fixture')
  const effort = await element('select[aria-label="effort"]') as HTMLSelectElement
  expect(Array.from(effort.options,o => o.value)).toEqual(['low','medium','high'])
  expect(effort.value).toBe('medium')
  reply('/api/conversations/defaults',{mode:'auto',model:{provider:'openai',model:'fixture',effort:'medium'}})
  reply('/api/models/used',list([choices[1],choices[0],choices[2]]))
  await open('/')
  const fresh = await element('select[aria-label="대화 모델"]','spring') as HTMLSelectElement
  expect(Array.from(fresh.options,o => o.value)).toEqual(['','custom:local/spring'])
  expect(fresh.value).toBe('')
  expect((await element('select[aria-label="권한 모드"]') as HTMLSelectElement).value).toBe('auto')
  expect((await button('보내기')).getAttribute('aria-disabled')).toBe('true')
  reply('/api/models/used',list([choices[1],choices[2],choices[4]]))
  sendEvent('settings',{})
  await vi.waitFor(() => expect(fresh.options[1]?.value).toBe('custom:local/quiet'))
  expect(Array.from(fresh.options,o => o.value)).toEqual(['','custom:local/quiet'])
  expect(document.querySelector('select[aria-label="effort"]')).toBeNull()
  fresh.value = 'custom:local/quiet'
  fresh.dispatchEvent(new Event('change',{bubbles:true}))
  await vi.waitFor(async () => expect((await button('보내기')).getAttribute('aria-disabled')).not.toBe('true'))
  reply('/api/models/used',list([choices[0]]))
  sendEvent('settings',{})
  await vi.waitFor(() => expect(fresh.value).toBe(''))
  expect((await button('보내기')).getAttribute('aria-disabled')).toBe('true')
  reply('/api/models/used',list(choices))
  await open(conversation({model:{provider:'hive',model:'winter',effort:'high'}}))
  const unknown = await element('select[aria-label="effort"]') as HTMLSelectElement
  expect([Array.from(unknown.options,o => o.value),unknown.value]).toEqual([candidates,'high'])
})

it('크기를 보고하지 않은 CLI도 고르고 에이전트 자체 격리와 Claude Code의 theora-srt를 구분한다', async () => {
  const target = {provider:'agy',model:'gemini-4-hydrogen',effort:''}
  reply('/api/models/used',list([{...target,transport:'cli',used:true,efforts:null}]))
  await open(conversation({model:target}))
  const picker = await element('select[aria-label="대화 모델"]','gemini 4 hydrogen') as HTMLSelectElement
  expect(picker.value).toBe('agy/gemini-4-hydrogen')
  await element('small[title*="에이전트 자체 격리"]','CLI')
  const claude = {provider:'claude-cli',model:'claude-sonnet-5-5',effort:''}
  const saves: unknown[] = []
  reply('/api/conversations/spring/model',(options:RequestInit) => { saves.push(JSON.parse(String(options.body))); return Response.json({}) })
  reply('/api/models/used',list([{...target,transport:'cli',used:true,efforts:null},{...claude,transport:'cli',isolation:'theora-srt',used:true,efforts:null}]))
  sendEvent('settings',{})
  await element('select[aria-label="대화 모델"]','claude sonnet 5.5')
  picker.value = 'claude-cli/claude-sonnet-5-5'
  picker.dispatchEvent(new Event('change',{bubbles:true}))
  await vi.waitFor(() => expect(saves).toEqual([claude]))
  await open(conversation({model:claude}))
  await element('small[title*="theora-srt"]','CLI')
  // Every account of a company tries a model any of its providers lists, so the menu shows it once under the company.
  const company = {group:'openai',group_name:'OpenAI',used:true,efforts:['low'],context_window:100000}
  reply('/api/models/used',list([{provider:'codex-cli',model:'astra',transport:'cli',isolation:'agent',...company},
    {provider:'openai',model:'astra',transport:'direct',...company},{provider:'openai',model:'chat',transport:'direct',...company}]))
  await open(conversation({model:{provider:'openai',model:'astra',effort:'low'}}))
  const merged = await element('select[aria-label="대화 모델"]','chat') as HTMLSelectElement
  expect(Array.from(merged.querySelectorAll('optgroup'),g => g.label)).toEqual(['OpenAI'])
  expect(Array.from(merged.options,o => o.value)).toEqual(['openai/astra','openai/chat'])
  await element('small','API·CLI')
})

it('Codex 대화와 역할에서 CLI 모델의 서비스 등급을 선택한다', async () => {
  const target = {provider:'codex-cli',model:'astra',effort:'high'}
  const model = {...target,transport:'cli',isolation:'agent',used:true,efforts:['low','high'],service_tiers:['priority']}
  reply('/api/models/used',list([model]))
  reply('/api/models',[model])
  reply('/api/accounts',{providers:[{id:target.provider,name:'Codex',transport:'cli',isolation:'agent',group:'openai',group_name:'OpenAI'}],accounts:[]})
  const saves:unknown[] = []
  reply('/api/conversations/spring/model',(options:RequestInit) => {saves.push(JSON.parse(String(options.body)));return Response.json({})})
  await open(conversation({model:target}))
  await element('small[title*="에이전트 자체 격리"]','CLI')
  const tier = await element('select[aria-label="서비스 등급"]','우선 처리') as HTMLSelectElement
  tier.value='priority'
  tier.dispatchEvent(new Event('change',{bubbles:true}))
  const fast = {...target,service_tier:'priority'}
  await vi.waitFor(()=>expect(saves).toEqual([fast]))
  let roles = {assistant:[],implementer:[],orchestrator:[],reviewer:[],reader:[],judge:[]}
  reply('/api/settings/roles',(req:RequestInit)=>{
    if (req.method==='PUT') roles=JSON.parse(String(req.body)).roles
    return Response.json({roles})
  })
  await open('/settings/models')
  ;(await button('구현자 모델 추가')).click()
  ;(await element('[role="menuitem"]','astra')).click()
  await element('.model-pick','Codex · CLI')
  ;(await button('구현자 1번째 우선 처리')).click()
  await vi.waitFor(()=>expect(roles.implementer).toEqual([fast]))
})

it('주소가 바뀐 대화는 같은 모델을 다시 골라야 하며 실측된 기본 수준을 유지한다', async () => {
  const current = {...choices[0], endpoint:'new', efforts:['low','medium','']}
  reply('/api/models/used',list([current]))
  const saves: unknown[] = []
  reply('/api/conversations/spring/model', (options: RequestInit) => { saves.push(JSON.parse(String(options.body))); return Response.json({}) })
  await open(conversation({model:{provider:current.provider,model:current.model,effort:'',endpoint:'old'}}))
  const select = await element('select[aria-label="대화 모델"]','spring') as HTMLSelectElement
  expect(select.value).toBe('')
  expect(saves).toEqual([])
  select.value = 'custom:local/spring'
  select.dispatchEvent(new Event('change',{bubbles:true}))
  await vi.waitFor(() => expect(saves).toEqual([{provider:current.provider,model:current.model,effort:'',endpoint:'new'}]))
})

it('사용 모델 드롭다운은 회사의 같은 모델을 한 줄로 보이고, 그 모델을 받는 모든 연결을 함께 켜고 끈다', async () => {
  // Claude Code names its models as the company does and takes any of them, so every row runs on both.
  const company = {group:'anthropic',group_name:'Anthropic',efforts:['low'],via:['cli','direct']}
  const models = [
    {provider:'anthropic',model:'claude-opus-5-5',transport:'direct',used:true,context_window:1000000,...company},
    {provider:'claude-cli',model:'claude-opus-5-5',transport:'cli',isolation:'theora-srt',used:true,...company},
    {provider:'anthropic',model:'claude-fable-5',transport:'direct',used:false,context_window:200000,...company},
  ]
  const saves: unknown[] = []
  reply('/api/models/used',(req: RequestInit) => {
    if (req.method !== 'PUT') return Response.json({models,problems:{}})
    const body = JSON.parse(String(req.body))
    saves.push(body)
    for (const m of models) if (body.models.some((v: typeof m) => v.provider === m.provider && v.model === m.model)) m.used = body.used
    return Response.json({ok:true})
  })
  reply('/api/accounts',{providers:[{id:'anthropic',name:'Anthropic',group:'anthropic',group_name:'Anthropic'},
    {id:'claude-cli',name:'Claude Code',transport:'cli',group:'anthropic',group_name:'Anthropic'}],accounts:[]})
  reply('/api/models',[])
  reply('/api/settings/roles',{roles:{assistant:[],reader:[],judge:[],implementer:[],reviewer:[],orchestrator:[]}})
  await open('/settings/models')
  const pick = await element('button.um-pick','1 / 2') as HTMLButtonElement
  pick.click()
  const rows = () => Array.from(document.querySelectorAll('.um-item'),row => row.querySelector('span')!.textContent)
  await vi.waitFor(() => expect(rows()).toEqual(['claude opus 5.5API·CLI','claude fable 5API·CLI']))
  expect(document.querySelector('.um-item .num')?.textContent).toBe('1M')
  document.querySelector<HTMLInputElement>('.um-item input')!.click()
  await vi.waitFor(() => expect(saves).toEqual([{models:[{provider:'anthropic',model:'claude-opus-5-5'},{provider:'claude-cli',model:'claude-opus-5-5'}],used:false}]))
  await element('button.um-pick','0 / 2')
})

function type(input: HTMLInputElement, text: string) {
  Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,'value')!.set!.call(input,text)
  input.dispatchEvent(new Event('input',{bubbles:true}))
}

it('사용 모델 드롭다운에서 찾아 바로 켜고 끄며, Esc는 드롭다운만 닫는다', async () => {
  const models = [
    {provider:'anthropic',model:'spring',used:true,context_window:200000,efforts:['low','max']},
    {provider:'openai',model:'fixture',used:false,context_window:100000,efforts:['low','high']},
    {provider:'openai',model:'autumn',used:true,efforts:[]},
    {provider:'openai',model:'planner',used:true,context_window:100000,efforts:['low'],roles:['orchestrator','implementer']},
  ]
  let problems: Record<string,string> = {coral:'목록 조회 실패'}
  reply('/api/models/used',(req: RequestInit) => {
    if (req.method === 'PUT') return save(req)
    return Response.json({models,problems})
  })
  reply('/api/accounts',{providers:[{id:'anthropic',name:'Anthropic',group:'anthropic',group_name:'Anthropic'},{id:'openai',name:'OpenAI',group:'openai',group_name:'OpenAI'},
    {id:'coral',name:'Coral',group:'coral',group_name:'Coral'}],accounts:[]})
  reply('/api/models',[])
  reply('/api/settings/roles',{roles:{assistant:[],reader:[],judge:[],implementer:[],reviewer:[],orchestrator:[]}})
  let finish!: (ok:boolean) => void
  const save = vi.fn(async (req:RequestInit) => {
    const ok = await new Promise<boolean>(resolve => {finish = resolve})
    if (!ok) return Response.json({error:'저장 실패'},{status:400})
    const body = JSON.parse(String(req.body))
    for (const m of models) if (body.models.some((v:typeof m) => v.model === m.model)) m.used = body.used
    return Response.json({ok:true})
  })
  const lookUp = vi.fn(() => {problems = {}; return Response.json({})})
  reply('/api/models/used/refresh',lookUp)
  await open('/settings/models')
  await element('.model-settings > [role="alert"]','Coral: 목록 조회 실패')
  const again = await button('모델 목록 다시 조회')
  const pick = await element('button.um-pick') as HTMLButtonElement
  expect(pick.textContent).toBe('3 / 4')
  expect(pick.querySelector('.um-count')?.textContent).toBe('3 / 4')
  pick.click()
  const search = await element('input[aria-label="모델 찾기"]') as HTMLInputElement
  await vi.waitFor(() => expect(document.activeElement).toBe(search))
  const rows = () => Array.from(document.querySelectorAll('.um-item'),row => row.querySelector('span')!.textContent)
  expect(rows()).toEqual(['spring','autumn','planner조율자·구현자','fixture'])
  const fixed = Array.from(document.querySelectorAll<HTMLLabelElement>('.um-item.fixed'))
  expect(fixed.map(row => [row.title,row.querySelector('input')!.checked && row.querySelector('input')!.disabled])).toEqual([
    ['조율자·구현자가 씀 · 역할에서 빼야 끌 수 있음',true]])
  const groupButton = await element('.um-group','OpenAI') as HTMLButtonElement
  groupButton.focus()
  groupButton.click()
  await vi.waitFor(() => expect(rows()).toEqual(['spring']))
  expect(groupButton.getAttribute('aria-expanded')).toBe('false')
  expect(groupButton.textContent).toBe('OpenAI2 / 3')
  expect(document.activeElement).toBe(groupButton)
  expect(localStorage.getItem('theora.usedModels.folded')).toBe('openai')
  type(search,'autu')
  await vi.waitFor(() => expect(rows()).toEqual(['autumn']))
  groupButton.click()
  expect(groupButton.getAttribute('aria-expanded')).toBe('true')
  type(search,'')
  await vi.waitFor(() => expect(rows()).toEqual(['spring']))
  groupButton.click()
  await vi.waitFor(() => expect(rows()).toHaveLength(4))
  expect(localStorage.getItem('theora.usedModels.folded')).toBe('')
  type(search,'zzz')
  await element('.um-empty','맞는 모델 없음')
  type(search,'openai')
  await vi.waitFor(() => expect(rows()).toEqual(['autumn','planner조율자·구현자','fixture']))
  type(search,'TUR')
  await vi.waitFor(() => expect(rows()).toEqual(['fixture']))
  expect(document.querySelector('.um-item mark')?.textContent).toBe('tur')
  const box = document.querySelector<HTMLInputElement>('.um-item input')!
  box.click()
  await vi.waitFor(() => expect(box.checked && box.disabled).toBe(true))
  expect(JSON.parse(String(save.mock.calls[0][0].body))).toEqual({models:[{provider:'openai',model:'fixture'}],used:true})
  finish(true)
  await vi.waitFor(() => expect(box.checked && !box.disabled).toBe(true))
  expect(document.activeElement).toBe(search)
  expect(pick.querySelector('.um-count')?.textContent).toBe('4 / 4')
  box.click()
  await vi.waitFor(() => expect(!box.checked && box.disabled).toBe(true))
  finish(false)
  await element('.um-pop [role="alert"]','fixture: 저장 실패')
  await vi.waitFor(() => expect(box.checked && !box.disabled).toBe(true))
  const group = document.querySelector<HTMLInputElement>('[aria-label="OpenAI 모델 전체 선택"]')!
  for (const used of [false,true]) {
    group.click()
    await vi.waitFor(() => expect(save).toHaveBeenCalledTimes(used ? 4 : 3))
    expect(JSON.parse(String(save.mock.calls.at(-1)![0].body))).toEqual({models:[{provider:'openai',model:'fixture'},{provider:'openai',model:'autumn'}],used})
    finish(true)
    await vi.waitFor(() => expect([group.disabled,group.indeterminate,group.checked]).toEqual([false,!used,used]))
  }
  search.dispatchEvent(new KeyboardEvent('keydown',{key:'Escape',bubbles:true,cancelable:true}))
  await vi.waitFor(() => expect(document.querySelector('.um-pop')).toBeNull())
  expect(document.activeElement).toBe(pick)
  expect(document.querySelector('.set-dlg')).not.toBeNull()
  again.click()
  await vi.waitFor(() => expect(document.querySelector('.model-settings > [role="alert"]')).toBeNull())
  expect(lookUp).toHaveBeenCalledTimes(1)
})

it('켠 모델이 없으면 역할 추가 단추를 감추고, 목록을 못 읽으면 메뉴에 원인을 보인다', async () => {
  const empty = {assistant:[],reader:[],judge:[],implementer:[],reviewer:[],orchestrator:[]}
  reply('/api/settings/roles',{roles:empty})
  reply('/api/accounts',{providers:[{id:'openai',name:'OpenAI',group:'openai',group_name:'OpenAI'}],accounts:[]})
  reply('/api/models',[])
  let fail = false
  reply('/api/models/used',() => fail ? Response.json({error:'목록 읽기 실패'},{status:500}) : Response.json(list([])))
  await open('/settings/models')
  await element('h2','구현자')
  expect(document.querySelector('button[aria-label="구현자 모델 추가"]')).toBeNull()
  expect(document.querySelector('button[aria-label="판정 모델 추가"]')).not.toBeNull()
  fail = true
  sendEvent('settings',{})
  ;(await button('구현자 모델 추가')).click()
  await element('[role="menu"][aria-label="구현자 모델"] [role="alert"]','목록 읽기 실패')
})

it('설정 파일의 effort가 목록과 맞지 않아 건너뛰는 대상은 그 역할 줄에 이유를 보이고, 빈 effort 칸은 자리 글로 보인다', async () => {
  const plain = {provider:'openai',model:'plain',effort:'low'}
  const vague = {provider:'openai',model:'vague',effort:''}
  reply('/api/settings/roles',{roles:{assistant:[],reader:[plain,vague],judge:[],implementer:[],reviewer:[],orchestrator:[]},
    target_problems:{reader:{'openai/plain':'effort "low"를 지원하지 않습니다(지원: 없음)','openai/vague':'목록이 effort를 알려 주지 않아 effort를 적어야 합니다'}}})
  reply('/api/accounts',{providers:[{id:'openai',name:'OpenAI',group:'openai',group_name:'OpenAI'}],accounts:[]})
  reply('/api/models',[{provider:'openai',model:'plain',configured:false,context_window:100000,efforts:[],service_tiers:[]},
    {provider:'openai',model:'vague',configured:false,context_window:100000,efforts:null,service_tiers:null}])
  reply('/api/models/used',list([{provider:'openai',model:'plain',used:true,context_window:100000,efforts:[],roles:['reader']}]))
  await open('/settings/models')
  await element('section[aria-labelledby="role-reader"] .model-error','effort "low"를 지원하지 않습니다(지원: 없음)')
  await element('section[aria-labelledby="role-reader"] .model-error','effort를 적어야 합니다')
  const field = await element('input[aria-label="읽기 2번째 effort"]') as HTMLInputElement
  expect([field.value,field.placeholder]).toEqual(['','effort'])
})
