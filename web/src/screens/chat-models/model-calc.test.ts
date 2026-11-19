import { describe, expect, it } from 'vitest';
import { chooseEffort, chooseModel, contextDisplay, effortDisplay, initialModel, modelCapability, modelOptions, toggleFast } from './model-calc';
import type { ChatContext, ModelCapability, ModelCatalog, ModelChoice, ModelItem, ModelSettings } from './types';

const reviewer: ModelChoice = { provider: 'codex', model: 'first', effort: 'high', context_tokens: 1234 };
const lastPick: ModelChoice = { provider: 'claude', model: 'opus', effort: 'max', service_tier: 'default', context_tokens: 2345 };
const settings: ModelSettings = {
  roles: { implementer: [reviewer], reviewer: [reviewer, lastPick] },
  design_model: lastPick,
  models: {
    codex: [{ id: 'first', context_tokens: 1234, reasoning_efforts: ['high', 'low'], service_tiers: [{ id: 'priority', name: 'Fast' }] }],
    claude: [{ id: 'opus', context_tokens: 2345, reasoning_efforts: ['low', 'medium', 'high', 'xhigh', 'max'], service_tiers: [] }],
  },
};
const t = (id: string, ...args: unknown[]) => id.replace(/\{(\d+)\}/g, (_, index: string) => String(args[Number(index)]));

it.each([
  { name: '새 대화의 서버 직전 선택', chat: undefined, expected: lastPick },
  { name: '새 대화의 reviewer 대체', chat: undefined, config: { ...settings, design_model: null }, expected: reviewer },
  { name: '기존 대화의 선택', chat: { model: reviewer }, expected: reviewer },
  { name: '기존 대화에 선택이 없으면 reviewer', chat: { model: null }, expected: reviewer },
  { name: '읽는 도중 고른 로컬 선택 우선', chat: undefined, known: reviewer, expected: reviewer },
  { name: '로컬 선택은 기존 대화에 적용하지 않음', chat: { model: reviewer }, known: lastPick, expected: reviewer },
  { name: '기본 모델을 정하지 못한 서버 자료', chat: undefined, config: { roles: {}, models: {}, design_model: null }, expected: null },
])('초기 선택: $name', ({ chat, config, known, expected }) => {
  const actual = initialModel(config || settings, chat, known);
  expect(actual).toEqual(expected);
  if (expected) expect(actual).not.toBe(expected);
});

it('연결된 provider 순서, 중복 제거와 provider 안 문자열 정렬, 미등재 현재 선택만 보존한다', () => {
  const providers = [
    { id: 'claudecode', name: 'Claude Code', connected: true },
    { id: 'codex', name: 'Codex', connected: false },
    { id: 'claude', name: 'Claude', connected: true },
  ] as const;
  const models: ModelCatalog = {
    claudecode: [{ id: 'z' }, { id: 'A' }, { id: 'z' }], codex: [{ id: 'hidden' }],
    claude: [{ id: 'beta' }, { id: 'a:variant' }, { id: 'Alpha' }],
  };
  const selected: ModelChoice = { provider: 'claude', model: 'unlisted' };
  const snapshot = structuredClone(models);
  const groups = modelOptions(providers, models, selected);
  expect(groups.map(group => [group.provider, group.options.map(option => option.model)])).toEqual([
    ['claudecode', ['A', 'z']], ['claude', ['Alpha', 'a:variant', 'beta', 'unlisted']],
  ]);
  expect(groups[1].options.at(-1)).toEqual({ ...selected, value: 'claude:unlisted', label: 'claude / unlisted', selected: true });
  expect(modelOptions(providers, models, { provider: 'codex', model: 'offline' }).flatMap(group => group.options).some(option => option.provider === 'codex')).toBe(false);
  expect(models).toEqual(snapshot);
  expect(modelOptions(providers, models, { provider: 'claude', model: 'beta' })[1].options.map(option => option.model)).toEqual(['Alpha', 'a:variant', 'beta']);
});

it.each<[string, [string, string[]][]]>([
  ['CLAUDE / OP', [['claude', ['opus']]]], ['codex', [['codex', ['first']]]],
  ['not-a-model', []], [' ', [['codex', ['first']], ['claude', ['opus']]]],
])('검색은 provider id / 모델의 대소문자 없는 부분 일치: %s', (query, expected) => {
  const providers = [{ id: 'codex', name: 'Codex', connected: true }, { id: 'claude', name: '별도 이름', connected: true }] as const;
  expect(modelOptions(providers, settings.models, null, query).map(group => [group.provider, group.options.map(option => option.model)])).toEqual(expected);
});

const capabilityRow: ModelItem = {
  id: 'first', context_tokens: 200000,
  reasoning_efforts: ['max', 'low', 'high', 'low'], service_tiers: [{ id: 'priority', name: 'Fast' }],
};
it.each([
  { name: '성공', models: { codex: [capabilityRow], status: { codex: { ok: true } } }, expected: capabilityRow },
  { name: 'status가 없는 저장 자료', models: { codex: [capabilityRow] }, expected: capabilityRow },
  { name: 'provider 조회 실패', models: { codex: [capabilityRow], status: { codex: { ok: false, error: 'offline' } } }, expected: {} },
  { name: '모델 능력 조회 실패', models: { codex: [{ ...capabilityRow, capability_lookup_failed: true }] }, expected: {} },
  { name: '등재되지 않음', models: {}, expected: {} },
])('능력 조회: $name', ({ models, expected }) => {
  expect(modelCapability(models, reviewer)).toEqual(expected);
  expect(modelCapability(models, null)).toEqual({});
});

it.each([
  { name: '누락', row: { id: 'first' }, levels: [], note: '지원 미확인' },
  { name: 'null', row: { id: 'first', reasoning_efforts: null }, levels: [], note: '지원 미확인' },
  { name: '지원 없음', row: { id: 'first', reasoning_efforts: [] }, levels: [], note: '강도 미지원' },
  { name: '알려진 단계만 순서대로', row: capabilityRow, levels: ['low', 'high', 'max'], note: '' },
  { name: '저장 강도가 지원 목록 밖', row: { ...capabilityRow, reasoning_efforts: ['low'] }, levels: ['low'], note: '지원 목록에 없음' },
])('추론 표시: $name', ({ row, levels, note }) => {
  const view = effortDisplay({ codex: [row] }, reviewer);
  expect(view.levels).toEqual(levels);
  expect(view.note).toBe(note);
  expect(view.disabled).toBe(!levels.length);
  expect(view.index).toBe(Math.max(0, levels.indexOf('high')));
});

it.each([
  { tiers: null, fast: undefined }, { tiers: [], fast: undefined },
  { tiers: [{ id: 'fast' }], fast: undefined },
  { tiers: [{ id: 'priority', name: '다른 이름' }], fast: 'priority' },
  { tiers: [{ id: 'quick', name: 'fAsT' }], fast: 'quick' },
  { tiers: [{ id: 'flex', name: 'Flex' }, { id: 'quick', name: 'Fast' }, { id: 'priority' }], fast: 'quick' },
])('Fast는 확인된 tier id 또는 이름으로만 판정: $tiers', ({ tiers, fast }) => {
  const models: ModelCatalog = { codex: [{ id: 'first', service_tiers: tiers }] };
  const view = effortDisplay(models, { ...reviewer, service_tier: 'flex' });
  expect(view.fast?.id).toBe(fast);
  expect(view.fastOn).toBe(false);
  expect(view.savedTier).toBe('flex');
  if (fast) {
    const active = effortDisplay(models, { ...reviewer, service_tier: fast });
    expect(active.fastOn).toBe(true);
    expect(active.savedTier).toBe('');
  }
});

const target = { provider: 'claude', model: 'opus' } as const;
const before: ModelChoice = { ...reviewer, effort: 'none', service_tier: 'priority', context_tokens: 9999 };
it.each<{
  name: string; roles?: ModelSettings['roles']; previous?: ModelChoice;
  efforts: readonly string[] | null; tiers: ModelCapability['service_tiers'];
  effort: string; tier: string; adjusted: boolean;
}>([
  { name: '역할의 첫 일치가 직전 선택보다 우선', roles: { implementer: [{ ...target, effort: 'ultra' }], reviewer: [lastPick] }, efforts: ['low'], tiers: null, effort: 'ultra', tier: '', adjusted: false },
  { name: '같은 모델 재선택은 직전 강도 보존', previous: { ...before, ...target }, efforts: ['low'], tiers: [], effort: 'none', tier: 'default', adjusted: true },
  { name: '다른 모델의 미지원 강도는 high로', efforts: ['low', 'high'], tiers: [], effort: 'high', tier: 'default', adjusted: true },
  { name: 'high가 없으면 첫 단계로', efforts: ['medium', 'low'], tiers: [], effort: 'low', tier: 'default', adjusted: true },
  { name: '지원 강도는 유지', previous: { ...before, effort: 'low' }, efforts: ['low'], tiers: [{ id: 'priority' }], effort: 'low', tier: 'priority', adjusted: false },
  { name: '미확인 능력은 추론 유지, 직전 tier는 넘기지 않음', efforts: null, tiers: null, effort: 'none', tier: '', adjusted: false },
  { name: '빈 지원 단계는 서버 admission에 맡김', efforts: [], tiers: [], effort: 'none', tier: 'default', adjusted: true },
  { name: '저장 tier도 확인된 목록 밖이면 보정', roles: { reviewer: [{ ...target, effort: 'max', service_tier: 'flex', context_tokens: 8888 }] }, efforts: ['low'], tiers: [], effort: 'max', tier: 'default', adjusted: true },
  { name: '저장 tier는 미확인일 때 보존', roles: { reviewer: [{ ...target, service_tier: 'flex' }] }, efforts: null, tiers: null, effort: 'none', tier: 'flex', adjusted: false },
  { name: '빈 저장 강도는 직전에서 상속한 뒤 보정', roles: { reviewer: [{ ...target, effort: '' }] }, efforts: ['low'], tiers: null, effort: 'low', tier: '', adjusted: true },
])('명시 모델 선택: $name', ({ roles, previous = before, efforts, tiers, effort, tier, adjusted }) => {
  const config: ModelSettings = { roles: roles || {}, models: { claude: [{ id: 'opus', reasoning_efforts: efforts, service_tiers: tiers }] } };
  const snapshot = structuredClone({ config, previous });
  const result = chooseModel(target, previous, config);
  expect(result.model).toEqual({ ...target, effort, service_tier: tier, context_tokens: 0 });
  expect(result.note).toBe(adjusted ? '이 모델의 지원에 맞춰 다음 전송 설정을 기본값으로 바꿨습니다.' : '');
  expect({ config, previous }).toEqual(snapshot);
});

it('첫 선택과 실패한 능력 조회는 창·지원 규칙을 클라이언트에서 결정하지 않는다', () => {
  expect(chooseModel(target, null, { roles: {}, models: {} }).model).toEqual({ ...target, effort: '', service_tier: '', context_tokens: 0 });
  const failed: ModelCatalog = { codex: [{ ...capabilityRow, capability_lookup_failed: true }] };
  expect(effortDisplay(failed, before).note).toBe('지원 미확인');
  expect(chooseModel(reviewer, before, { roles: {}, models: failed }).model).toEqual({ ...before, context_tokens: 0 });
});

it('강도·Fast 명시 선택은 지원될 때만 적용하고 창을 초기화한다', () => {
  const models: ModelCatalog = { codex: [capabilityRow] };
  expect(chooseEffort(reviewer, models, 0)).toEqual({ ...reviewer, effort: 'low', context_tokens: 0 });
  expect(chooseEffort(reviewer, models, 2)).toEqual({ ...reviewer, effort: 'max', context_tokens: 0 });
  for (const index of [-1, 0.5, 3]) expect(chooseEffort(reviewer, models, index)).toBe(reviewer);
  expect(chooseEffort(reviewer, {}, 0)).toBe(reviewer);
  expect(chooseEffort(null, models, 0)).toBeNull();
  const fast = toggleFast(reviewer, models);
  expect(fast).toEqual({ ...reviewer, service_tier: 'priority', context_tokens: 0 });
  expect(toggleFast(fast, models)).toEqual({ ...reviewer, service_tier: 'default', context_tokens: 0 });
  expect(toggleFast(reviewer, {})).toBe(reviewer);
  expect(toggleFast(null, models)).toBeNull();
});

const measured: ChatContext = { context_model: 'codex/first', context_used: 116600, context_window: 1000000, context_turn: 80 };
describe('컨텍스트 표시', () => {
  it.each([
    { name: '마지막 완료 요청', chat: measured, value: '116.6k / 1M', ratio: '12%', fill: 12 },
    { name: '선택 모델이 달라도 측정값 유지', chat: measured, model: lastPick, value: '116.6k / 1M', ratio: '12%', fill: 12, mismatch: true },
    { name: '대화 창 우선', value: '— / 1M', ratio: '', fill: 0 },
    { name: 'catalog 창 대체', model: { ...reviewer, context_tokens: 0 }, value: '— / 1.2k', ratio: '', fill: 0 },
    { name: '창 없는 모델', model: { ...reviewer, model: 'unknown', context_tokens: 0 }, value: '측정값 없음', ratio: '', fill: 0 },
    { name: '선택 없음', model: null, value: '측정값 없음', ratio: '', fill: 0 },
    { name: '측정 창 미확인', chat: { ...measured, context_window: 0 }, value: '116.6k / 창 크기 미확인', ratio: '', fill: 0 },
    { name: '빈 서버 측정은 미측정', chat: { ...measured, context_model: '', context_used: 0, context_window: 0 }, value: '— / 1M', ratio: '', fill: 0 },
    { name: '0 토큰도 측정값', chat: { ...measured, context_used: 0 }, value: '0 / 1M', ratio: '0%', fill: 0 },
  ])('$name', ({ chat, model = { ...reviewer, context_tokens: 1000000 }, value, ratio, fill, mismatch = false }) => {
    const display = contextDisplay(model, settings.models, chat, t);
    expect(display).toMatchObject({ value, ratio, fill, mismatch });
    const source = chat?.context_model ? '마지막 완료 요청 · 턴 80 · codex/first' : '측정값 없음';
    expect(display.note).toBe((mismatch ? '선택 모델 컨텍스트: 다음 요청에서 확인 · ' : '') + source);
    expect(display.description).toBe(`컨텍스트 · ${value}${ratio ? ' · ' + ratio : ''} · ${display.note}`);
    const choice = model ? `${model.provider}/${model.model}` : '';
    expect(display.modelLabel).toBe(`모델 ${choice} · 추론 ${model?.effort || '선택 없음'} · 컨텍스트 ${value}${ratio ? ' · ' + ratio : ''}`);
  });
  it.each<[number, string, number, string]>([
    [740000, '74%', 74, ''], [745000, '75%', 75, 'warning'], [750000, '75%', 75, 'warning'],
    [895000, '90%', 90, 'critical'], [900000, '90%', 90, 'critical'], [1200000, '120%', 100, 'critical'],
  ])('측정 사용량 %i의 반올림·색·채움', (used, ratio, fill, tone) => {
    expect(contextDisplay(reviewer, settings.models, { ...measured, context_used: used }, t)).toMatchObject({ ratio, fill, tone });
  });
  it('조회 실패한 catalog 창은 미확인이고 명시된 대화 창은 보존한다', () => {
    const models: ModelCatalog = { codex: [capabilityRow], status: { codex: { ok: false } } };
    expect(contextDisplay({ ...reviewer, context_tokens: 0 }, models, null, t).value).toBe('측정값 없음');
    expect(contextDisplay(reviewer, models, null, t).value).toBe('— / 1.2k');
  });
});
