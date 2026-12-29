import { expect, it, vi } from 'vitest'
import { button, conversation, element, open, reply, sendEvent, setWidth, stamp, task, taskDetails } from './console_fixture'

it('Task 멈춤과 계정 전환을 진행 화면에서 오류 띠 없이 읽는다', async () => {
  const switched = 'openai/unlisted · 건너뜀 → openai/first · 계정 한도에 도달함 → openai-2/second'
  reply('/api/accounts',{providers:[{id:'openai',name:'OpenAI',group:'openai',group_name:'OpenAI'}],accounts:[{account:'openai',name:'계정 A',provider:'openai',logged_in:true},{account:'openai-2',name:'계정 B',provider:'openai',logged_in:true}]})
  const path = taskDetails({summary: {...task, status: 'running', display_status: 'running'},
    provider_switches: [{id: 21, recorded_at: stamp, summary: switched, attempt_accounts:['','openai']}]})
  await open(path)
  await element('[role="tabpanel"]', 'openai/unlisted · 건너뜀 → 계정 A/first · 계정 한도에 도달함 → 계정 B/second')
  expect(document.querySelector('aside [role="alert"]')).toBeNull()
  taskDetails({summary: {...task, status: 'stopped', display_status: 'stopped', end_reason: 'canceled'},
    decisions: [{id: 22, task: task.id, round: 1, kind: 'stop', choice: 'canceled',
      recorded_at: stamp}]})
  await open(path)
  await element('.now', '멈춤')
  expect(document.querySelector('.now .source-text')).toBeNull()
  await open(path+'/record')
  const row = await element('.ev','멈춤')
  expect(row.querySelector('.who')?.textContent).toBe('멈춤')
  expect(row.querySelector('.txt')?.textContent).toBe('')
  expect(document.querySelector('aside [role="alert"]')).toBeNull()
})

it('반영 실패 기록에서 실패 이유와 전송 기록을 읽는다', async () => {
  const path = taskDetails({summary: {...task, status: 'stopped', display_status: 'stopped', end_reason: 'landing_failed'},
    landing: {round: 1, complete: false, base_branch: 'main', commit_hash: 'abcd1234', push_result: 'rejected',
      worktree_action: '', backup_snapshot: null, recorded_at: stamp},
    decisions: [{id: 1, task: task.id, round: 1, kind: 'landing', actor: 'harness', choice: 'landing_failed {"push":"rejected"}',
      reason: '전송 거절', situation: '반영 실패', recorded_at: stamp}]})
  await open(path)
  await element('.now', '반영 실패')
  await element('.land .pill', 'main abcd123 · 전송 거절')
  await open(path + '/record')
  const row = await element('.ev', '전송 거절')
  expect(row.querySelector('.dot.err')).not.toBeNull()
  expect(row.textContent?.match(/반영 실패/g)).toHaveLength(1)
  expect(row.textContent).toContain('{"push":"rejected"}')
  expect(row.textContent).not.toContain('landing_failed')
})

it('지난 Task 통보는 저장된 글로 보이고 당시 커밋을 펼쳐 볼 수 있다', async () => {
  const summary = {...task, status: 'stopped', display_status: 'stopped', end_reason: 'passed', round: 1}
  const choice = 'commit abcd1234, push origin 없음', reason = '착륙 단계별 처리 결과'
  const text = task.id + ' 착륙: ' + choice + ' · ' + reason
  taskDetails({summary, decisions: [{id: 2, task: task.id, round: 1, kind: 'landing', choice, reason, recorded_at: stamp}],
    landing: {round: 1, complete: true, base_branch: 'main', commit_hash: 'abcd1234', push_result: 'no_origin',
      worktree_action: '갱신', backup_snapshot: null, recorded_at: stamp}})
  const path = conversation({tasks: [summary], items: [
    {id: 1, kind: 'task', task: task.id, recorded_at: stamp},
    {id: 2, kind: 'notice', task: task.id, text, recorded_at: stamp}]})
  await open(path)
  await element('.tline', '반영됨 · 회차 1')
  ;(await element('details.notice summary', text)).click()
  await element('details.notice[open]', 'main · abcd123 · 갱신 · 회차 1')
})

it('provider 때문에 멈추면 멈춤 기록에서 뜻과 할 일을 읽고 원문을 펼친다', async () => {
  const raw = 'HTTP 401: expired token from the provider'
  const reason = '인증 만료 · 다시 로그인 필요'
  const path = taskDetails({summary: {...task, status: 'stopped', display_status: 'stopped', end_reason: 'error'},
    decisions: [{id: 1, task: task.id, round: 1, kind: 'stop', actor: 'provider', choice: 'error',
      reason: reason + '\n로그인 후 이어서 실행하세요.', situation: raw, recorded_at: stamp}]})
  await open(path)
  const now = await element('.now summary', reason)
  expect(now.textContent).toBe(reason)
  expect(now.closest('details')?.open).toBe(false)
  now.click()
  await element('.now details[open] pre', '로그인 후 이어서 실행하세요.')
  await open(path + '/record')
  const summary = await element('summary', reason)
  expect(summary.closest('details')?.open).toBe(false)
  summary.click()
  await element('details[open] pre', raw)
})

it('Task 머리에서 대기와 멈춤은 바로 시작하고 실행 중에는 확인 후 멈춘다', async () => {
  const path = taskDetails()
  const api = '/api/tasks/' + task.id
  const run = vi.fn(() => {
    taskDetails({summary: {...task, status: 'running', display_status: 'running'}})
    sendEvent('task_status', {task: task.id})
    return Response.json({ok: true})
  })
  const stop = vi.fn(() => {
    taskDetails({summary: {...task, status: 'stopped', display_status: 'stopped', end_reason: 'canceled'}})
    sendEvent('task_status', {task: task.id})
    return Response.json({ok: true})
  })
  reply(api + '/run', run)
  reply(api + '/stop', stop)
  await open(path)
  for (let attempt = 1; attempt <= 2; attempt++) {
    ;(await button('시작')).click()
    const control = await button('멈춤…')
    expect(run).toHaveBeenCalledTimes(attempt)
    expect(run).toHaveBeenCalledWith(expect.objectContaining({method: 'POST'}), expect.any(URL))
    expect(document.querySelector('aside [aria-label="시작"]')).toBeNull()
    control.click()
    await element('[role="alertdialog"], [role="dialog"]', task.id)
    expect(stop).toHaveBeenCalledTimes(attempt - 1)
    ;(await button('멈춤')).click()
    await button('시작')
    expect(stop).toHaveBeenCalledTimes(attempt)
  }
  taskDetails({summary: {...task, status: 'stopped', display_status: 'stopped', end_reason: 'passed'}})
  await open(path)
  await element('aside [role="tablist"]')
  expect(document.querySelector('aside [aria-label="시작"], aside [aria-label="멈춤…"]')).toBeNull()
})

it('프로젝트 전체 시작과 정지는 확인한 Task만 처리하고 실패 이유를 해당 줄에 남긴다', async () => {
  const other = {...task, id: 'T-18', title: '다른 프로젝트', repo: '/elsewhere'}
  const retry = {...task, id: 'T-13', title: '멈춘 Task', status: 'stopped', display_status: 'stopped', end_reason: 'canceled'}
  const active = {...task, id: 'T-14', title: '실행 중 Task', status: 'running', display_status: 'running'}
  const passed = {...retry, id: 'T-15', title: '반영된 Task', end_reason: 'passed'}
  const rows = [task, retry, active, passed, other].map(row => ({...row}))
  const update = () => reply('/api/tasks', rows.map(row => ({...row, attention: {state: row.display_status === 'running' ? 'work' : 'seen'}})))
  update()
  const requests: string[] = []
  for (const row of rows) for (const action of ['run', 'stop']) {
    const path = '/api/tasks/' + row.id + '/' + action
    reply(path, (options: RequestInit) => {
      requests.push(options.method + ' ' + path)
      if (row.id === retry.id) return Response.json({error: '저장소를 열 수 없음'}, {status: 409})
      row.display_status = row.status = action === 'run' ? 'running' : 'stopped'
      update()
      sendEvent('task_status', {task: row.id})
      return Response.json({ok: true})
    })
  }
  await open('/')
  await element('nav button', task.title)
  expect(document.querySelector('nav [aria-label="Task 전체 시작"], nav [aria-label="Task 전체 정지"]')).toBeNull()
  ;(await button('모든 프로젝트')).click()
  ;(await element('[role=option]', task.repo)).click()
  ;(await button('Task 전체 시작')).click()
  let dialog = await element('dialog', retry.id)
  expect(dialog.textContent).toContain(task.title)
  expect(dialog.textContent).not.toMatch(/실행 중 Task|다른 프로젝트|반영된 Task/)
  expect(requests).toHaveLength(0)
  ;(await element('dialog button', 'Task 전체 시작')).click()
  const error = await element('dialog li [role="alert"]', '저장소를 열 수 없음')
  expect(error.closest('li')?.textContent).toContain(retry.id)
  expect(requests.toSorted()).toEqual([task.id, retry.id].map(id => 'POST /api/tasks/' + id + '/run').toSorted())
  ;(await button('닫기')).click()
  await element('nav button[title="' + task.id + ' ' + task.title + '"]:has(.dot.run)')
  ;(await button('Task 전체 정지')).click()
  dialog = await element('dialog', active.id)
  expect(dialog.textContent).toContain(task.id)
  expect(dialog.textContent).not.toContain(retry.id)
  ;(await element('dialog button', 'Task 전체 정지')).click()
  await vi.waitFor(() => expect(requests.slice(2).toSorted()).toEqual([task.id, active.id].map(id => 'POST /api/tasks/' + id + '/stop').toSorted()))
})

it('behavior 80: the Task panel shares a desktop window and covers a narrow screen', async () => {
  taskDetails()
  for (const width of [1440, 400]) {
    setWidth(width)
    await open('/')
    if (width === 400) (await button('옆 막대 열기')).click()
    ;(await element('nav button', task.title)).click()
    await element('aside:not([inert]) [role="tablist"]')
    expect(document.querySelector('main')?.hasAttribute('inert')).toBe(width === 400)
  }
})

it.each([390, 1280])('폭 %i에서 승인할 후보와 원격 전송 대상을 확인한다', async width => {
  setWidth(width)
  const target = {ref:'refs/heads/main', local:'local-head', expected:'remote-head'}
  const review = {id:'approval-number', stale:false, target, Verdict:{proposal:'표지 수정', conflict_accepted:true, check_conflict:'기존 검사 유지'}}
  const path = taskDetails({summary:{...task, status:'stopped',display_status:'stopped',end_reason:'review_ready'},
    review, controls:{landing_mode:'review',on_check_conflict:'auto',max_cost_usd:'0',max_tokens:0,max_seconds:0}})
  const api = '/api/tasks/'+task.id
  const apply = vi.fn(()=>Response.json({ok:true}))
  reply(api+'/diff?review=1',{review,destination:'origin.git',diffs:[{base:'base',patch:'+표지'},{base:'parent',patch_base64:'//4=',warning:'UTF-8이 아닌 패치'}]})
  reply(api+'/apply',apply)
  await open(path)
  const preview = await button('변경과 전송 대상 확인')
  expect(document.querySelector('aside [aria-label="시작"]')).toBeNull()
  await element('.task-control','기존 검사 유지')
  preview.click()
  await element('.task-control pre','+표지')
  await element('.task-control','UTF-8이 아닌 패치')
  await element('.task-control pre','//4=')
  await element('.task-control','remote-head')
  ;(await button('승인 · 원격 전송 후 로컬 반영')).click()
  await vi.waitFor(()=>expect(apply).toHaveBeenCalledWith(expect.objectContaining({body:JSON.stringify({review_id:review.id})}),expect.any(URL)))
})

it('승인 뒤 중단된 반영은 재전송이나 폐기 대신 복구를 시작한다', async () => {
  const path = taskDetails({summary:{...task, status:'landing',display_status:'interrupted',end_reason:'',needs_approval:true,landing_pending:true},
    landing_pending:true, review:{id:'already-approved',stale:false,target:{ref:'refs/heads/main', local:'local',expected:'remote'},Verdict:{proposal:'수정',conflict_accepted:false}},
    controls:{landing_mode:'review',on_check_conflict:'auto',max_cost_usd:'0',max_tokens:0,max_seconds:0}})
  const recover = vi.fn(()=>Response.json({ok:true}))
  reply('/api/tasks/'+task.id+'/run', recover)
  await open(path)
  const control = await button('반영 결과 확인 및 로컬 복구')
  expect(document.querySelector('aside [aria-label="시작"],aside [aria-label="Task 보관"]')).toBeNull()
  expect(document.querySelector('.task-control')?.textContent).not.toContain('폐기')
  control.click()
  await vi.waitFor(()=>expect(recover).toHaveBeenCalledWith(expect.objectContaining({body:'{}'}),expect.any(URL)))
})

it('실행 중에는 누적 시간에 마지막 서버 조회 뒤의 경과 시간을 더한다', async () => {
  const path = taskDetails({summary:{...task,status:'running',display_status:'running'},
    meter:{tokens: 70, elapsed_ns: 2500000000, sampled_at: new Date(Date.now()-10000).toISOString()},
    controls:{landing_mode:'auto',on_check_conflict:'auto',max_cost_usd:'0',max_tokens:90,max_seconds:100}})
  await open(path)
  await element('.control-totals dt','캐시 제외 토큰 수')
  await element('.control-totals dd','70 / 90')
  const elapsed = await element('.control-totals div:last-child dd','초 / 100초')
  expect(parseFloat(elapsed.textContent!)).toBeGreaterThanOrEqual(12.5)
})
