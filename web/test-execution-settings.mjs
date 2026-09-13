import assert from 'node:assert/strict';
import { policyDraft, defaultLimits, unsupportedLimits, unsupportedSources, limitsSummary } from './execution-settings.js';
const defaults = { Concurrency: 1, Budget: { InputTokens: null, OutputTokens: null, ReasoningTokens: null, CostMicros: null } };
const context = { Defaults: defaults, CrewCeiling: { Concurrency: 4, Budget: {} }, ProjectCeiling: { Concurrency: 2, Budget: {} } };
const values = { Concurrency: '1' };
assert.deepEqual(policyDraft(values, context), defaults);
assert.throws(() => policyDraft({ ...values, Concurrency: '' }, context));
assert.throws(() => policyDraft({ ...values, Concurrency: '3' }, context));
assert.equal(limitsSummary(defaults), '동시 작업 1개 · 토큰 감독 및 자동 배분');
const current = structuredClone(defaults); current.Budget.InputTokens = 0;
assert.deepEqual(unsupportedLimits(current), ['InputTokens']);
assert.equal(policyDraft(values, context, current).Budget.InputTokens, 0, 'ordinary edit cannot silently discard another explicit limit');
assert.deepEqual(current.Budget, { ...defaults.Budget, InputTokens: 0 });
console.log('PASS: unlimited product time, both ceilings and other resource limit preservation');

for (const key of ['InputTokens', 'OutputTokens', 'ReasoningTokens', 'CostMicros']) {
  for (const value of [0, 7]) {
    const existing = structuredClone(defaults); existing.Budget[key] = value;
    const reset = defaultLimits(context, existing);
    assert.equal(reset.Budget[key], value);
    assert.equal(policyDraft(values, context, reset).Budget[key], value);
  }
}
for (const key of ['InputTokens', 'OutputTokens', 'ReasoningTokens', 'CostMicros']) {
  for (const source of ['CrewCeiling', 'ProjectCeiling']) for (const value of [0, 7]) {
    const restricted = structuredClone(context); restricted[source].Budget[key] = value;
    const warnings = unsupportedSources(defaults, restricted);
    assert.equal(warnings.length, 1);
    assert.match(warnings[0], source === 'CrewCeiling' ? /에이전트 권한 상한/ : /프로젝트 권한 상한/);
  }
}
