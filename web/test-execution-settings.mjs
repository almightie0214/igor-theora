import assert from 'node:assert/strict';
import { policyDraft, defaultLimits, unsupportedLimits, unsupportedSources, limitsSummary } from './execution-settings.js';
const defaults = { Budget: { InputTokens: null, OutputTokens: null, ReasoningTokens: null, CostMicros: null } };
const context = { Defaults: defaults, CrewCeiling: { Budget: {} }, ProjectCeiling: { Budget: {} } };
assert.deepEqual(policyDraft(context), defaults);
assert.equal(limitsSummary(defaults), '토큰 감독 및 자동 배분');
const current = structuredClone(defaults); current.Budget.InputTokens = 0;
assert.deepEqual(unsupportedLimits(current), ['InputTokens']);
assert.equal(policyDraft(context, current).Budget.InputTokens, 0, 'ordinary edit cannot silently discard another explicit limit');
assert.deepEqual(current.Budget, { ...defaults.Budget, InputTokens: 0 });
console.log('PASS: unlimited product time, both ceilings and other resource limit preservation');

for (const key of ['InputTokens', 'OutputTokens', 'ReasoningTokens', 'CostMicros']) {
  for (const value of [0, 7]) {
    const existing = structuredClone(defaults); existing.Budget[key] = value;
    const reset = defaultLimits(context, existing);
    assert.equal(reset.Budget[key], value);
    assert.equal(policyDraft(context, reset).Budget[key], value);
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
