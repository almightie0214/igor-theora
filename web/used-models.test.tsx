import { expect, it, vi } from 'vitest'
import { button, choices as options, choose, conversation, element, open, openRole, reply, sendEvent, stamp, task, taskDetails, write } from './console_fixture'

const choices = [
  {provider:'custom:local',model:'spring',used:true,context_window:200000,efforts:['low']},
  {provider:'openai',model:'fixture',used:false,context_window:100000,efforts:['low','medium','high']},
  {provider:'openai',model:'autumn',used:false,context_window:100000,efforts:['low']},
  {provider:'hive',model:'winter',used:true,context_window:100000,efforts:null},
  {provider:'custom:local',model:'quiet',used:true,context_window:200000,efforts:[]},
]
const candidates = ['low','medium','high','xhigh','max']
const list = (models: unknown[]) => ({models,problems:{},effort_candidates:candidates})

const names = (rows: HTMLElement[]) => rows.map(row => row.querySelector('.ell')?.textContent)
const pickRows = () => [...document.querySelectorAll<HTMLElement>('.pick-pop [role=option]')]
// Leaves the open choices as they are.
async function escape() {
  document.activeElement!.dispatchEvent(new KeyboardEvent('keydown',{key:'Escape',bubbles:true,cancelable:true}))
  await vi.waitFor(() => expect(pickRows()).toEqual([]))
}

it('대화에서는 컨텍스트를 아는 사용 모델을 최근에 쓴 것부터 보이고 이름과 회사로 찾으며, 고른 모델의 effort만 보인다', async () => {
  reply('/api/models/used',list(choices))
  conversation({id:'winter',title:'Winter',active_at:'2026-12-02T00:00:00Z',model:{provider:'hive',model:'winter',effort:'low'}})
  await open(conversation())
  const rows = await options('대화 모델')
  expect(names(rows)).toEqual(['fixture','winter','spring','quiet','winter','fixture'])
  expect(rows[0].getAttribute('aria-current')).toBe('true')
  expect(Array.from(document.querySelectorAll('.pick-group'),g => g.textContent)).toEqual(['최근','custom:local','hive','openai'])
  await vi.waitFor(() => expect(document.activeElement!.getAttribute('aria-label')).toBe('모델 찾기'))
  const search = document.activeElement as HTMLInputElement
  write(search,'LOCAL')
  await vi.waitFor(() => expect(names(pickRows())).toEqual(['spring','quiet']))
  await escape()
  expect(names(await options('추론 수준'))).toEqual(['low','medium','high'])
  await escape()
  reply('/api/conversations/defaults',{mode:'auto',model:{provider:'openai',model:'fixture',effort:'medium'}})
  reply('/api/models/used',list([choices[1],choices[0],choices[2]]))
  await open('/')
  await button('대화 모델: 모델 고르기')
  await button('권한 모드: 자동')
  expect(names(await options('대화 모델'))).toEqual(['spring'])
  await escape()
  expect((await button('보내기')).getAttribute('aria-disabled')).toBe('true')
  reply('/api/models/used',list([choices[1],choices[2],choices[4]]))
  sendEvent('settings',{})
  await vi.waitFor(async () => {expect(names(await options('대화 모델'))).toEqual(['quiet'])})
  pickRows()[0].click()
  await button('대화 모델: local · quiet')
  expect(document.querySelector('button[aria-label^="추론 수준"]')).toBeNull()
  await vi.waitFor(async () => expect((await button('보내기')).getAttribute('aria-disabled')).not.toBe('true'))
  reply('/api/models/used',list([choices[0]]))
  sendEvent('settings',{})
  await button('대화 모델: 모델 고르기')
  expect((await button('보내기')).getAttribute('aria-disabled')).toBe('true')
  reply('/api/models/used',list(choices))
  await open(conversation({model:{provider:'hive',model:'winter',effort:'high'}}))
  await button('추론 수준: high')
  expect(names(await options('추론 수준'))).toEqual(candidates)
})

it('같은 모델을 대화와 작업 모델에서 서로 다른 서버로 골라 쓴다', async () => {
  const pc = {provider:'custom:desk',model:'spring',effort:'',endpoint:'desk-api'}
  const gpu = {...pc,provider:'custom:gpu',endpoint:'gpu-api'}
  const models = [pc,gpu].map((t,i) => ({...t, group:t.provider, group_name:i ? 'gpu' : 'desk', host:i ? '192.168.1.12:1234' : 'localhost:1234', used:true, context_window:32768, efforts:[]}))
  reply('/api/models/used',list(models))
  reply('/api/models',models)
  reply('/api/accounts',{providers:models.map(m => ({id:m.provider, name:m.group_name, group:m.group, group_name:m.group_name})), accounts:[]})
  const saves:unknown[] = []
  reply('/api/conversations/spring/model',(req:RequestInit) => {saves.push(JSON.parse(String(req.body))); return Response.json({})})
  conversation({id:'other',model:gpu})
  await open(conversation({model:pc}))
  await button('대화 모델: desk · spring')
  const recent = (await options('대화 모델')).slice(0,2)
  expect(recent.map(row => row.querySelector('small')?.textContent)).toEqual(['desk','gpu'])
  await element('.pick-group','gpu · 192.168.1.12:1234')
  localStorage.setItem('theora.look','{"hide":true}')
  window.dispatchEvent(new StorageEvent('storage',{key:'theora.look'}))
  await element('.pick-group','gpu · ••••')
  expect(document.querySelector('.pick-list')?.textContent).not.toContain('192.168.1.12')
  localStorage.removeItem('theora.look')
  window.dispatchEvent(new StorageEvent('storage',{key:'theora.look'}))
  write(await element('.pick-pop input') as HTMLInputElement,'192.168.1.12')
  await vi.waitFor(() => expect(names(pickRows())).toEqual(['spring']))
  pickRows()[0].click()
  await vi.waitFor(() => expect(saves).toEqual([gpu]))

  let roles = {orchestrator:[],implementer:[],reviewer:[],reader:[],judge:[]}
  reply('/api/settings/roles',(req:RequestInit) => {
    if (req.method === 'PUT') roles = {...roles,...JSON.parse(String(req.body)).roles}
    return Response.json({roles})
  })
  await open('/settings/models')
  await openRole('작업 모델')
  ;(await button('작업 모델 추가')).click()
  await element('.pick-group','desk · localhost:1234')
  write(await element('.pick-pop input') as HTMLInputElement,'localhost')
  await vi.waitFor(() => expect(names(pickRows())).toEqual(['spring']))
  pickRows()[0].click()
  await vi.waitFor(() => expect(roles.implementer).toEqual([{provider:pc.provider,model:pc.model,effort:''}]))
  await element('.model-pick b','desk · spring')
  ;(await button('뒤로')).click()
  await element('.s-open','desk · spring')
})

it('크기를 보고하지 않은 CLI도 고르고 에이전트 자체 격리와 Claude Code의 theora-srt를 구분한다', async () => {
  const target = {provider:'agy',model:'gemini-4-hydrogen',effort:''}
  const claude = {provider:'claude-cli',model:'claude-sonnet-5-5',effort:''}
  const saves: unknown[] = []
  reply('/api/conversations/spring/model',(options:RequestInit) => { saves.push(JSON.parse(String(options.body))); return Response.json({}) })
  reply('/api/models/used',list([{...target,transport:'cli',subscription:true,used:true,efforts:null},{...claude,transport:'cli',subscription:true,isolation:'theora-srt',used:true,efforts:null}]))
  await open(conversation({model:target}))
  await button('대화 모델: gemini 4 hydrogen')
  const rows = await options('대화 모델')
  expect(names(rows)).toEqual(['gemini 4 hydrogen','gemini 4 hydrogen','claude sonnet 5.5'])
  expect(rows[1].title).toContain('구독 · 공식 프로그램 · 에이전트 자체 격리')
  expect(rows[2].title).toBe('claude-cli/claude-sonnet-5-5 · 구독 · 공식 프로그램 · Theora 도구만 사용')
  rows[2].click()
  await vi.waitFor(() => expect(saves).toEqual([claude]))
  // Every account of a company tries a model any of its providers lists, so the list shows it once under the company.
  const company = {group:'openai',group_name:'OpenAI',used:true,efforts:['low'],context_window:100000}
  reply('/api/models/used',list([{provider:'codex-cli',model:'astra',transport:'cli',subscription:true,isolation:'agent',...company},
    {provider:'openai',model:'astra',transport:'direct',...company},{provider:'openai',model:'chat',transport:'direct',...company}]))
  await open(conversation({model:{provider:'openai',model:'astra',effort:'low'}}))
  const merged = await options('대화 모델')
  expect(names(merged)).toEqual(['astra','astra','chat'])
  expect(merged[1].title).toBe('openai/astra · 구독 · 공식 프로그램, API · 직접 연결')
})

it('Codex 대화와 역할에서 CLI 모델의 우선 처리를 켠다', async () => {
  const target = {provider:'codex-cli',model:'astra',effort:'high'}
  const model = {...target,transport:'cli',subscription:true,isolation:'agent',used:true,efforts:['low','high'],service_tiers:['priority']}
  reply('/api/models/used',list([model]))
  reply('/api/models',[model])
  reply('/api/accounts',{providers:[{id:target.provider,name:'Codex CLI',transport:'cli',subscription:true,isolation:'agent',group:'openai',group_name:'OpenAI'}],accounts:[]})
  const saves:unknown[] = []
  reply('/api/conversations/spring/model',(options:RequestInit) => {saves.push(JSON.parse(String(options.body)));return Response.json({})})
  await open(conversation({model:target}))
  ;(await button('우선 처리')).click()
  const fast = {...target,service_tier:'priority'}
  await vi.waitFor(()=>expect(saves).toEqual([fast]))
  let roles = {orchestrator:[],implementer:[],reviewer:[],reader:[],judge:[]}
  reply('/api/settings/roles',(req:RequestInit)=>{
    if (req.method==='PUT') roles={...roles,...JSON.parse(String(req.body)).roles}
    return Response.json({roles})
  })
  await open('/settings/models')
  await openRole('작업 모델')
  ;(await button('작업 모델 추가')).click()
  ;(await element('.pick-pop [role="option"]','astra')).click()
  await element('.model-pick','OpenAI · 구독 · 공식 프로그램')
  ;(await button('작업 모델 1번째 우선 처리')).click()
  await vi.waitFor(()=>expect(roles.implementer).toEqual([fast]))
})

it('주소가 바뀐 대화는 같은 모델을 다시 골라야 하며 실측된 기본 수준을 유지한다', async () => {
  const current = {...choices[0], endpoint:'new', efforts:['low','medium','']}
  reply('/api/models/used',list([current]))
  const saves: unknown[] = []
  reply('/api/conversations/spring/model', (options: RequestInit) => { saves.push(JSON.parse(String(options.body))); return Response.json({}) })
  await open(conversation({model:{provider:current.provider,model:current.model,effort:'',endpoint:'old'}}))
  await button('대화 모델: 모델 고르기')
  expect(saves).toEqual([])
  await choose('대화 모델','spring')
  await vi.waitFor(() => expect(saves).toEqual([{provider:current.provider,model:current.model,effort:'',endpoint:'new'}]))
})

it('사용 모델 드롭다운은 회사의 같은 모델을 한 줄로 보이고, 그 모델을 받는 모든 연결을 함께 켜고 끈다', async () => {
  // Claude Code names its models as the company does and takes any of them, so every row runs on both.
  const company = {group:'anthropic',group_name:'Anthropic',efforts:['low'],via:[{transport:'cli',subscription:true},{transport:'direct',subscription:false}]}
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
  reply('/api/settings/roles',{roles:{orchestrator:[],implementer:[],reviewer:[],reader:[],judge:[]}})
  await open('/settings/models')
  const pick = await element('button.um-pick','1 / 2') as HTMLButtonElement
  pick.click()
  const rows = () => Array.from(document.querySelectorAll('.um-item'),row => row.querySelector('span')!.textContent)
  await vi.waitFor(() => expect(rows()).toEqual(['claude opus 5.5구독 · 공식 프로그램API · 직접 연결','claude fable 5구독 · 공식 프로그램API · 직접 연결']))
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
  reply('/api/settings/roles',{roles:{orchestrator:[],implementer:[],reviewer:[],reader:[],judge:[]}})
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
  await element('.model-settings [role="alert"]','Coral: 목록 조회 실패')
  const again = await button('모델 목록 다시 조회')
  const pick = await element('button.um-pick') as HTMLButtonElement
  expect(pick.textContent).toBe('3 / 4')
  expect(pick.querySelector('.um-count')?.textContent).toBe('3 / 4')
  pick.focus()
  pick.click()
  const search = await element('input[aria-label="모델 찾기"]') as HTMLInputElement
  await vi.waitFor(() => expect(document.activeElement).toBe(search))
  const rows = () => Array.from(document.querySelectorAll('.um-item'),row => row.querySelector('span')!.textContent)
  expect(rows()).toEqual(['spring','autumn','planner총괄 모델·작업 모델','fixture'])
  const fixed = Array.from(document.querySelectorAll<HTMLLabelElement>('.um-item.fixed'))
  expect(fixed.map(row => [row.title,row.querySelector('input')!.checked && row.querySelector('input')!.disabled])).toEqual([
    ['총괄 모델·작업 모델이 씀 · 역할에서 빼야 끌 수 있음',true]])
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
  await vi.waitFor(() => expect(rows()).toEqual(['autumn','planner총괄 모델·작업 모델','fixture']))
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
  await vi.waitFor(() => expect(document.querySelector('.model-settings [role="alert"]')).toBeNull())
  expect(lookUp).toHaveBeenCalledTimes(1)
})

it('답한 모델을 연결과 상관없이 같은 이름으로 보이고, 구독인지 API인지와 직접 연결인지 CLI인지를 함께 적는다', async () => {
  const anthropic = {group:'anthropic',group_name:'Anthropic'}, openai = {group:'openai',group_name:'OpenAI'}
  reply('/api/accounts',{accounts:[{provider:'claude',account:'claude',logged_in:true},{provider:'anthropic',account:'anthropic',logged_in:true}],providers:[
    {id:'claude-cli',name:'Claude Code',transport:'cli',subscription:true,...anthropic},{id:'claude',name:'Claude',transport:'direct',subscription:true,...anthropic},
    {id:'anthropic',name:'Anthropic',transport:'direct',subscription:false,key:true,...anthropic},{id:'codex',name:'ChatGPT (codex)',transport:'direct',subscription:true,...openai},
    {id:'openai',name:'OpenAI',transport:'direct',subscription:false,key:true,...openai},{id:'acp:local',name:'local',transport:'cli',subscription:false,group:'acp:local',group_name:'local'}]})
  const opus = (provider: string) => ({provider,model:'claude-opus-5-6',effort:'max'}), astra = (provider: string) => ({provider,model:'gpt-6.3-astra',effort:'high'})
  // A company lists a model once, so the one that was chosen names a provider that need not be the one that answers.
  const chosen = {model:opus('anthropic')}
  conversation({id:'new',title:'Not answered',...chosen})
  conversation({id:'subscription',title:'By subscription',...chosen,answered:[opus('claude')]})
  conversation({id:'both',title:'Went on with a key',...chosen,answered:[opus('claude'),opus('anthropic')]})
  conversation({id:'others',title:'Two models',...chosen,answered:[opus('claude-cli'),astra('codex')]})
  conversation({id:'agent',title:'An agent',model:astra('acp:local'),answered:[astra('acp:local')]})
  taskDetails({summary:{...task,model:'gpt-6.3-astra',provider:'openai'}})
  const spent = {ms:0,new_input:0,cached_input:0,output:0}
  const path = conversation({...chosen,answered:[opus('claude'),opus('anthropic')],items:[
    {id:1,kind:'human',seq:1,text:'Dig.',recorded_at:stamp},{id:2,kind:'assistant',text:'Dug.',recorded_at:stamp},{id:3,kind:'done',recorded_at:stamp,spent:{...spent,...opus('claude')}},
    {id:4,kind:'human',seq:2,text:'Sow.',recorded_at:stamp},{id:5,kind:'switch',recorded_at:stamp,switched:{from:{...opus('claude'),account:'claude'},to:{...opus('anthropic'),account:'anthropic'},kind:'quota'}},
    {id:6,kind:'assistant',text:'Sown.',recorded_at:stamp},{id:7,kind:'done',recorded_at:stamp,spent:{...spent,...opus('anthropic')}}]})
  await open('/now')
  await element('.nr','Two models')
  const shown = Object.fromEntries(Array.from(document.querySelectorAll('.nr'),row => [row.querySelector('.nmb')!.textContent,row.querySelectorAll('td')[2].textContent]))
  expect(shown).toEqual({
    'Not answered':'claude opus 5.6',
    'By subscription':'claude opus 5.6 구독 · 직접 연결',
    'Went on with a key':'claude opus 5.6 구독 · 직접 연결, API · 직접 연결',
    'Two models':'claude opus 5.6 구독 · 공식 프로그램, gpt 6.3 astra 구독 · 직접 연결',
    'An agent':'gpt 6.3 astra 다른 프로그램',
    'T-12 Harvest report':'gpt 6.3 astra API · 직접 연결',
    'Spring planting':'claude opus 5.6 구독 · 직접 연결, API · 직접 연결',
  })
  await open(path)
  await element('.msg','Sown.')
  const feet = Array.from(document.querySelectorAll('.chat .told-of'),foot => Array.from(foot.querySelectorAll('.tm'),fact => fact.textContent)).filter(facts => facts.length)
  expect(feet).toEqual([['claude opus 5.6 max','구독 · 직접 연결'],['claude opus 5.6 max','API · 직접 연결']])
  expect((await element('.chat .flow','→')).textContent).toBe('Anthropic claude 구독 · 직접 연결 → Anthropic anthropic API · 직접 연결한도')
})

it('켠 모델이 없으면 역할 추가 단추를 감추고, 목록을 못 읽으면 펼친 자리에 원인을 보인다', async () => {
  const empty = {orchestrator:[],implementer:[],reviewer:[],reader:[],judge:[]}
  reply('/api/settings/roles',{roles:empty})
  reply('/api/accounts',{providers:[{id:'openai',name:'OpenAI',group:'openai',group_name:'OpenAI'}],accounts:[]})
  reply('/api/models',[])
  let fail = false
  reply('/api/models/used',() => fail ? Response.json({error:'목록 읽기 실패'},{status:500}) : Response.json(list([])))
  await open('/settings/models/judge')
  await element('h2','허락 판단 모델')
  expect(document.querySelector('button[aria-label="허락 판단 모델 추가"]')).toBeNull()
  await openRole('작업 모델')
  expect(document.querySelector('button[aria-label="작업 모델 추가"]')).toBeNull()
  fail = true
  sendEvent('settings',{})
  ;(await button('작업 모델 추가')).click()
  await element('.pick-pop [role="alert"]','목록 읽기 실패')
})

it('설정 파일의 effort가 목록과 맞지 않아 건너뛰는 대상은 그 역할 줄에 이유를 보이고, 빈 effort 칸은 자리 글로 보인다', async () => {
  const plain = {provider:'openai',model:'plain',effort:'low'}
  const vague = {provider:'openai',model:'vague',effort:''}
  reply('/api/settings/roles',{roles:{orchestrator:[],implementer:[],reviewer:[],reader:[plain,vague],judge:[]},
    target_problems:{reader:{'openai/plain':'effort "low"를 지원하지 않습니다(지원: 없음)','openai/vague':'목록이 effort를 알려 주지 않아 effort를 적어야 합니다'}}})
  reply('/api/accounts',{providers:[{id:'openai',name:'OpenAI',group:'openai',group_name:'OpenAI'}],accounts:[]})
  reply('/api/models',[{provider:'openai',model:'plain',configured:false,context_window:100000,efforts:[],service_tiers:[]},
    {provider:'openai',model:'vague',configured:false,context_window:100000,efforts:null,service_tiers:null}])
  reply('/api/models/used',list([{provider:'openai',model:'plain',used:true,context_window:100000,efforts:[],roles:['reader']}]))
  await open('/settings/models')
  await element('[data-setting="reader"] [role="alert"]','effort "low"를 지원하지 않습니다(지원: 없음)')
  await openRole('웹 읽기 모델')
  await element('.model-group .model-error','effort "low"를 지원하지 않습니다(지원: 없음)')
  await element('.model-group .model-error','effort를 적어야 합니다')
  const field = await element('input[aria-label="웹 읽기 모델 2번째 effort"]') as HTMLInputElement
  expect([field.value,field.placeholder]).toEqual(['','effort'])
})

it('작업 모델을 쓸지 대화마다 대화 모델 메뉴에서 고르고, 고른 모델과 함께 선택을 보낸다', async () => {
  const chat = choices[1], work = {provider:'openai',model:'autumn',used:true,context_window:100000,efforts:['low']}
  const saves: unknown[] = []
  reply('/api/models/used',{...list([chat,work]),implementer:{provider:'openai',model:'autumn'}})
  reply('/api/conversations/spring/model',(req:RequestInit) => {saves.push(JSON.parse(String(req.body))); return Response.json({})})
  const model = {provider:'openai',model:'fixture',effort:'medium'}
  await open(conversation({model}))
  ;(await button('대화 모델: fixture')).click()
  const on = await element('button[aria-label="작업 맡김: 작업 모델에 맡김 · autumn"]')
  expect(on.getAttribute('aria-pressed')).toBe('true')
  expect(on.title).toContain('누르면 이 대화에서는 대화 모델이 도구로 직접 일한다')
  on.click()
  await vi.waitFor(() => expect(saves).toEqual([{provider:'openai',model:'fixture',effort:'medium',delegate:false}]))
  const direct = {...model,delegate:false}
  await open(conversation({model:direct}))
  ;(await button('대화 모델: fixture')).click()
  const off = await element('button[aria-label="작업 맡김: 직접 작업"]')
  expect(off.getAttribute('aria-pressed')).toBe('false')
  off.click()
  await vi.waitFor(() => expect(saves[1]).toEqual({provider:'openai',model:'fixture',effort:'medium',delegate:true}))
  // Choosing another model preserves this conversation's setting.
  await open(conversation({model:direct}))
  const rows = await options('대화 모델')
  rows.find(r => r.querySelector('.ell')?.textContent === 'autumn')!.click()
  await vi.waitFor(() => expect(saves[2]).toEqual({provider:'openai',model:'autumn',effort:'low',delegate:false}))
})
