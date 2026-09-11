import assert from 'node:assert/strict';
import { serverUnits, policyDraft, defaultLimits, unsupportedLimits, unsupportedSources, limitsSummary } from './execution-settings.js';
const defaults = { Concurrency: 1, Budget: { MaxSteps: null, InputTokens: null, OutputTokens: null, ReasoningTokens: null, CostMicros: null, WallMilliseconds: 3600000 } };
const context = { Defaults: defaults, CrewCeiling: { Concurrency: 4, Budget: {} }, ProjectCeiling: { Concurrency: 2, Budget: { WallMilliseconds: 7200000 } } };
const values = { Concurrency: '1', TimeMode: 'default' };
assert.deepEqual(policyDraft(values, context), defaults);
assert.equal(serverUnits('1.25', 'hours'), 4500000);
assert.equal(serverUnits('0.001', 'seconds'), 1);
assert.equal(serverUnits('0.000001', 'USD'), 1);
assert.equal(serverUnits('1.234567', 'USD'), 1234567);
assert.equal(serverUnits('0', 'minutes'), 0);
for (const value of ['', '-1', '1e3', 'Infinity', '0.0001', '9007199254740993']) assert.throws(() => serverUnits(value, 'seconds'));
assert.throws(() => policyDraft({ ...values, Concurrency: '' }, context));
assert.throws(() => policyDraft({ ...values, Concurrency: '3' }, context));
assert.throws(() => policyDraft({ ...values, TimeMode: 'custom', TimeValue: '' }, context));
assert.throws(() => policyDraft({ ...values, TimeMode: 'custom', TimeValue: '3', TimeUnit: 'hours' }, context));
const stopped = policyDraft({ ...values, TimeMode: 'custom', TimeValue: '0', TimeUnit: 'seconds' }, context);
assert.equal(stopped.Budget.WallMilliseconds, 0);
assert.match(limitsSummary(stopped), /실행 금지/);
const current = structuredClone(defaults); current.Budget.InputTokens = 0;
assert.deepEqual(unsupportedLimits(current), ['InputTokens']);
assert.equal(policyDraft(values, context, current).Budget.InputTokens, 0, 'ordinary edit cannot silently discard another explicit limit');
assert.deepEqual(current.Budget, { ...defaults.Budget, InputTokens: 0 });
console.log('PASS: product defaults, exact time/currency conversion, empty/zero, both ceilings and unsupported limit preservation');

for (const key of ['MaxSteps', 'InputTokens', 'OutputTokens', 'ReasoningTokens', 'CostMicros']) {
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
