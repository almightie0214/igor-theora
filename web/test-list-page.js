import { mountShell } from './shell.js';
import { mountTasks } from './tasks.js';

// Test-only snapshot: titles/dependencies visible in the user-supplied reference.
const groups = [['g1', 'Self-hosting bootstrap'], ['g2', '운영 UI'], ['g3', '컨텍스트 안정화']];
const records = [
  ['A', 'g1', '실행 계약 정리', []], ['B', 'g1', 'Flow 스케줄러', ['A']],
  ['C', 'g1', 'Studio 실행기', ['A']], ['D', 'g1', '실행 범위 제어', ['B']],
  ['E', 'g1', '호출 자원 예약', ['C']], ['F', 'g1', '병렬 실행 검증', ['D', 'E']],
  ['G', 'g1', 'Self-hosting 전환', ['F']], ['H', 'g2', 'UI 뼈대', []],
  ['I', 'g2', '태스크 그래프', ['H']], ['J', 'g2', '실행 상세 패널', ['H']],
  ['K', 'g2', '운영 UI 통합', ['I', 'J']], ['L', 'g3', 'Context admission', []],
  ['M', 'g3', '원본 참조 뷰어', ['L']], ['N', 'g3', '재개 흐름 검증', ['M']],
];
const phases = ['Implement', 'Prepare', 'Gate', 'Review', 'Publish'];
const fixture = { Project: 'list-fixture', Goals: groups.map(([ID, Objective]) => ({
  Bundle: { Project: 'list-fixture', ID, Key: ID, Objective, Graph: { ID: ID + '-graph', Revision: 1 },
    Tasks: records.filter(row => row[1] === ID).map(([ID, , Objective]) => ({ ID, Key: ID, Objective,
      Graph: { Nodes: phases.map(Key => ({ ID: ID + '-' + Key, Key })),
        Edges: phases.slice(1).map((key, i) => ({ From: ID + '-' + phases[i], To: ID + '-' + key })) } })),
    Edges: records.filter(row => row[1] === ID).flatMap(([To, , , deps]) => deps.map(From => ({ From, To }))) },
  State: 'active', Tasks: Object.fromEntries(records.filter(row => row[1] === ID).map(([id]) => [id, ['A', 'H'].includes(id) ? 'succeeded' : 'pending'])),
})) };
const calls = [];
let observationMode = 'current';
window.fetch = async (route, options) => {
  const body = JSON.parse(options.body); calls.push([route, body]);
  const goal = fixture.Goals.find(g => g.Bundle.ID === body.Goal);
  if (route === '/api/flow/scope/preview') return { ok: true, json: async () => ({
    Decision: { Project: fixture.Project,
      Required: [{ Ref: { Goal: 'g1', Task: 'C' }, Automatic: true }, ...body.Selection.Endpoints.filter(ref => ref.Task !== 'A').map(Ref => ({ Ref }))],
      Reused: [{ Ref: { Goal: 'g1', Task: 'A' } }], Endpoints: body.Selection.Endpoints.map(Ref => ({ Ref, Mode: 'until' })),
    }, Selection: body.Selection, Graphs: [], ScopeRevision: 0, CandidateDigest: Array(32).fill(1), Change: { Kind: 'add' },
  }) };
  if (route === '/api/flow/tasks/query') return { ok: true, json: async () => structuredClone(fixture) };
  if (route === '/api/flow/runtime/query') return { ok: true, json: async () => ({ Snapshot: { Bundle: goal.Bundle }, Frontier: { Nodes: {} }, Nodes: {} }) };
  if (route === '/api/execution/query') {
    if (observationMode === 'unavailable') return { ok: true, json: async () => ({ Flow: { Status: 'unavailable' }, Studio: { Status: 'unavailable' } }) };
    const bundle = structuredClone(goal.Bundle);
    if (observationMode === 'stale') bundle.Graph.Revision++;
    return { ok: true, json: async () => ({ Flow: { Status: 'ok', Data: {
      Runtime: { Snapshot: { Bundle: bundle }, Tasks: goal.Tasks, Nodes: {}, Frontier: { Nodes: {
        ...Object.fromEntries(goal.Bundle.Tasks.flatMap(task => task.Graph.Nodes.map(node => [node.ID, { Task: task.ID, State: goal.Tasks[task.ID] === 'succeeded' ? 'succeeded' : 'pending' }]))),
        'B-Implement': { Task: 'B', State: 'succeeded' }, 'B-Prepare': { Task: 'B', State: 'running' },
      } } }, Scope: { Revision: 1, Members: goal.Bundle.Tasks.map(t => ({ Goal: goal.Bundle.ID, Task: t.ID })) },
    } }, Studio: { Status: 'unavailable' } }) };
  }
  return { ok: true, json: async () => ({}) };
};

const $ = selector => document.querySelector(selector);
const row = id => $(`[data-task="${id}"]`);
const click = selector => $(selector).click();
const tick = () => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)));
const assert = (value, message) => { if (!value) throw Error(message); };
const params = new URLSearchParams(location.search);
if (params.has('narrow')) {
  $('#app').remove();
  $('#checks').innerHTML = '<a href="/test-list.html">기본 화면</a> · 아래 프레임은 실제 320px viewport';
  const frame = document.createElement('iframe'); frame.src = '/test-list.html?frame=1'; frame.title = '320px 목록 검증';
  frame.width = '320'; frame.height = '740'; frame.style.border = '0'; document.body.append(frame);
} else {
  const shell = mountShell($('#app'));
  const tasks = mountTasks(shell);
  await tasks.connectLocal(fixture.Project);
  shell.useLocalConnection();
  click('[data-mode=list]');
  for (const id of ['A', 'B', 'D', 'E', 'F']) row(id).querySelector('[data-endpoint-check]').click();
  for (const id of ['B', 'C']) row(id).querySelector('[data-task-expand]').click();
  row('F').querySelector('[data-task-detail]').click(); click('[data-close-detail]');
  // Match the supplied screenshot's board-only presentation without changing production defaults.
  if (!params.has('frame')) $('.app-shell').classList.add('test-frame-expanded');
  $('#test-result').textContent = '준비 완료 · 실행 API는 fixture로 대체됨';
  $('#run-checks').onclick = async () => {
    const results = [];
    const runStart = calls.length;
    try {
      assert(!$('.task-list-table .task-node'), '그래프 카드 중첩'); results.push('전용 행');
      const endpoints = () => [...document.querySelectorAll('[data-endpoint-check]:checked')].map(input => input.closest('[data-task]').dataset.identity).sort().join();
      const selected = endpoints(), initialCalls = calls.length;
      row('B').querySelector('[data-task-expand]').click();
      assert(endpoints() === selected && calls.length === initialCalls && $('.detail-area').hidden, '펼침의 독립 동작');
      assert(getComputedStyle(row('B').querySelector('.task-row-expansion')).display === 'none', '접힌 패널이 표시됨');
      row('B').querySelector('[data-task-expand]').click();
      row('C').querySelector('[data-endpoint-check]').click();
      assert($('.detail-area').hidden && row('C').querySelector('[data-task-expand]').getAttribute('aria-expanded') === 'true', '체크가 상세/펼침 변경');
      row('C').querySelector('[data-endpoint-check]').click(); results.push('체크/펼침 독립');
      row('B').querySelector('[data-task-detail]').click();
      assert(endpoints() === selected, '상세가 선택 변경'); click('[data-close-detail]'); results.push('상세 독립');
      for (const mode of ['graph', 'list']) click(`[data-mode=${mode}]`);
      assert(endpoints() === selected && row('B').querySelector('[data-task-expand]').getAttribute('aria-expanded') === 'true' && row('C').querySelector('[data-task-expand]').getAttribute('aria-expanded') === 'true', '보기 전환 보존');
      $('#task-search').value = 'Studio'; $('#task-search').dispatchEvent(new Event('input'));
      assert(document.querySelectorAll('.task-row').length === 1 && $('[data-endpoints]').textContent.includes('가려진 선택 5개'), '검색/숨은 선택');
      $('#task-search').value = ''; $('#task-search').dispatchEvent(new Event('input'));
      assert(endpoints() === selected && row('B').querySelector('[data-task-expand]').getAttribute('aria-expanded') === 'true', '검색 이후 복원'); results.push('검색/보기 보존');
      const group = $('.goal-group'); group.open = false;
      $('#task-search').dispatchEvent(new Event('input'));
      assert(!$('.goal-group').open, 'Goal 접힘 보존'); $('.goal-group').open = true;
      fixture.Goals[0].Bundle.Tasks[0].Objective = '긴제목과키보드및320px화면에서도모든제어와선행정보를보존합니다'.repeat(5);
      dispatchEvent(new Event('theora-owner-change')); await tick();
      assert(row('A').querySelector('.task-row-body').scrollWidth <= row('A').querySelector('.task-row-body').clientWidth + 1, '긴 제목 넘침');
      assert(document.documentElement.scrollWidth <= innerWidth, '문서 가로 넘침');
      assert($('.task-list-table').scrollWidth <= $('.task-list-table').clientWidth + 1, '목록 가로 넘침'); results.push('긴 제목/현재 viewport');
      fixture.Goals[0].Bundle.Tasks[0].Objective = records[0][2]; dispatchEvent(new Event('theora-owner-change')); await tick();
      observationMode = 'current'; dispatchEvent(new Event('theora-owner-change')); await tick();
      assert(row('B').querySelectorAll('[data-task-progress] [role="listitem"]').length === 5 && row('B').querySelector('[aria-current="step"]').textContent === '통합 준비' && row('B').querySelector('[data-task-progress] [data-state="succeeded"]').textContent === '모델 구현', '전체 구간과 완료·진행 아이콘');
      observationMode = 'stale'; dispatchEvent(new Event('theora-owner-change')); await tick();
      assert(row('B').querySelectorAll('[data-task-progress] [data-state="unknown"]').length === 5, '다른 Graph 관측을 재사용');
      observationMode = 'unavailable'; dispatchEvent(new Event('theora-owner-change')); await tick(); results.push('단계 상태/오래된 관측');
      const area = $('[data-goals]'); area.scrollTop = 120;
      const position = area.scrollTop;
      click('[data-mode=graph]'); click('[data-mode=list]');
      assert(Math.abs(area.scrollTop - position) < 2, '목록 위치 손실');
      const check = row('B').querySelector('[data-endpoint-check]'); check.focus({ preventScroll: true });
      // Asynchronous owner replacement while a row control has focus.
      dispatchEvent(new Event('theora-owner-change')); check.focus({ preventScroll: true }); await tick();
      assert(document.activeElement === row('B').querySelector('[data-endpoint-check]'), '갱신 후 키보드 위치 손실'); results.push('스크롤/포커스');
      assert(calls.slice(runStart).every(([route]) => !/approve|publish|claim|scope\/preview/.test(route)), '선택만으로 실행 요청');
      click('[data-scope-preview]'); await tick();
      for (const control of row('B').querySelectorAll('[data-task-detail]')) {
        const hint = document.getElementById(control.getAttribute('aria-describedby'));
        assert(hint?.textContent.includes('상세 기준 Task') && hint.textContent.includes('미리보기: 종료점'), '상세 버튼 설명 연결 누락');
      }
      const prerequisiteHint = document.getElementById(row('C').querySelector('[data-task-detail]').getAttribute('aria-describedby'));
      assert(prerequisiteHint?.textContent.includes('자동 선행'), '자동 선행 설명 누락'); results.push('접힘/접근성 설명');
      $('#test-result').textContent = 'PASS: ' + results.join(' · ') + ` · viewport ${innerWidth}px`;
    } catch (error) { $('#test-result').textContent = 'FAIL: ' + error.message; }
  };
}
