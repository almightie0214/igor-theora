import { useState } from 'react';
import { t } from '../../app/language';
import { TextInput } from '../../parts/controls';
import { useSettings } from './contract';
import { Compaction, integerError, RawField, SaveState, Section, useCommitField } from './fields';
import { CacheReport } from './CacheReport';
import type { SettingsData, Values } from './types';

function limitsBody(raw: SettingsData, patch: Values) {
  const limits = raw.limits ?? {}, tools = raw.tools ?? {};
  return {
    max_parallel_tasks: limits.max_parallel_tasks,
    compaction_percent: limits.compaction_percent,
    human_wait: limits.human_wait,
    run_idle_timeout: tools.run_idle_timeout,
    ...patch,
  };
}
function applyLimit(raw: SettingsData, patch: Values): SettingsData {
  const { run_idle_timeout, ...rest } = patch;
  return {
    ...raw,
    limits: { ...raw.limits, ...rest } as Values,
    ...(run_idle_timeout !== undefined ? { tools: { ...raw.tools, run_idle_timeout: String(run_idle_timeout) } } : {}),
  };
}

export function LimitsSection() {
  const { controller, snapshot } = useSettings();
  const saved = controller.savedData() ?? snapshot.data!;
  const savedLimits = saved.limits ?? {}, savedTools = saved.tools ?? {};
  const liveLimits = snapshot.data?.limits ?? {};
  const [drag, setDrag] = useState<number | null>(null);

  const parallelError = (raw: string) => integerError(raw, 1, 16, t('병렬 수는 1~16 정수입니다.'));
  const parallel = useCommitField({
    id: 'limits-parallel',
    saved: String(savedLimits.max_parallel_tasks ?? ''),
    validate: parallelError,
    same: (raw, prev) => !parallelError(raw) && Number(raw) === Number(prev),
    samePending: (raw, payload) => !parallelError(raw) && Number(raw) === payload.max_parallel_tasks,
    spec: raw => ({
      path: '/settings/limits', revision: true, payload: { max_parallel_tasks: Number(raw) },
      build: current => limitsBody(current, { max_parallel_tasks: Number(raw) }),
      apply: current => applyLimit(current, { max_parallel_tasks: Number(raw) }),
    }),
  });
  const idle = useCommitField({
    id: 'limits-idle',
    saved: String(savedTools.run_idle_timeout ?? ''),
    samePending: (raw, payload) => payload.run_idle_timeout === raw,
    spec: raw => ({
      path: '/settings/limits', revision: true, payload: { run_idle_timeout: raw },
      build: current => limitsBody(current, { run_idle_timeout: raw }),
      apply: current => applyLimit(current, { run_idle_timeout: raw }),
    }),
  });
  const humanWait = useCommitField({
    id: 'limits-human-wait',
    saved: String(savedLimits.human_wait ?? ''),
    samePending: (raw, payload) => payload.human_wait === raw,
    spec: raw => ({
      path: '/settings/limits', revision: true, payload: { human_wait: raw },
      build: current => limitsBody(current, { human_wait: raw }),
      apply: current => applyLimit(current, { human_wait: raw }),
    }),
  });
  const savedCompaction = Number(savedLimits.compaction_percent ?? 50);
  const saveCompaction = (value: number) => {
    if (!controller.isSending('compaction') && value === savedCompaction) {
      controller.cancelPending('compaction');
      return;
    }
    controller.schedule('compaction', {
      path: '/settings/limits', revision: true, revertOnError: true, payload: { compaction_percent: value },
      build: current => limitsBody(current, { compaction_percent: value }),
      apply: current => applyLimit(current, { compaction_percent: value }),
    });
  };
  return <>
    <Section id="limits-section" title={t('최대 병렬작업 허용 설정값')}
      description={t('저장하면 다음 admission부터 적용됩니다. 낮춰도 진행 중인 Task는 멈추지 않습니다.')}>
      <RawField saveId="limits-parallel" id="max-parallel-tasks" label={t('최대 병렬작업 허용 설정값')} type="number"
        value={parallel.value} error={parallel.error} onChange={parallel.onChange} {...parallel.handlers} />
      {!parallel.error && <SaveState id="limits-parallel" />}
      <TextInput {...idle.feedback} label={t('명령 무출력 한도')} value={idle.value}
        description={t('출력이 없는 동안만 셉니다. 다음 구현 run부터 적용됩니다.')}
        onChange={idle.onChange} {...idle.handlers} />
      <SaveState id="limits-idle" />
      <TextInput {...humanWait.feedback} label={t('답변 대기 제한 시간')} value={humanWait.value}
        description={t('사람 답을 기다릴 때만 적용됩니다. 기본 20m이며 새 대기부터 적용됩니다.')}
        onChange={humanWait.onChange} {...humanWait.handlers} />
      <SaveState id="limits-human-wait" />
    </Section>
    <Section id="compaction-section" title={t('작업/대화 압축 타이밍')}
      description={t('창에서 instructions·도구 정의를 뺀 크기의 몇 %에서 대화를 압축할지 정합니다. 높을수록 압축이 드물고 호출마다 입력이 커집니다. 다음 run부터 적용됩니다.')}>
      <Compaction value={drag ?? Number(liveLimits.compaction_percent ?? 50)} onChange={setDrag}
        onChangeEnd={value => { setDrag(null); saveCompaction(value); }} />
      <SaveState id="compaction" />
    </Section>
  </>;
}
export function CacheSection() {
  const { controller, snapshot } = useSettings();
  const savedMinutes = String((controller.savedData() ?? snapshot.data)?.cache?.chat_minutes ?? 10);
  const validate = (value: string) => integerError(value, 1, 60, t('대화 캐시 유지 시간은 1~60 정수입니다.'));
  const field = useCommitField({
    id: 'cache',
    saved: savedMinutes,
    validate,
    same: (raw, prev) => !validate(raw) && Number(raw) === Number(prev),
    samePending: (raw, payload) => !validate(raw) && Number(raw) === payload.chat_minutes,
    spec: raw => ({
      path: '/settings/cache', revision: true, payload: { chat_minutes: Number(raw) },
      apply: (data: SettingsData, payload) => ({ ...data, cache: payload as Values }),
    }),
  });
  return <Section id="cache-section" title={t('프롬프트 캐시')}>
    <p>{t('Claude 대화방은 5분 캐시와 답 뒤 {0}분의 KA를 사용합니다.', field.value)}</p>
    <RawField saveId="cache" id="chat-minutes" label={t('대화 캐시 유지 시간')} type="number"
      value={field.value} error={field.error} onChange={field.onChange} {...field.handlers} />
    {!field.error && <SaveState id="cache" />}<CacheReport />
  </Section>;
}
