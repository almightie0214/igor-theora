import { useState } from 'react';
import { t } from '../../app/language';
import { TextInput } from '../../parts/controls';
import { useSettings } from './contract';
import { Compaction, integerError, RawField, SaveState, Section, useFieldFeedback } from './fields';
import { CacheReport } from './CacheReport';
import type { SettingsData, Values } from './types';

export function LimitsSection() {
  const { controller, snapshot } = useSettings();
  const feedback = useFieldFeedback('limits');
  const data = snapshot.data!;
  const limits = data.limits ?? {}, tools = data.tools ?? {};
  const [drag, setDrag] = useState<number | null>(null);
  const parallel = String(limits.max_parallel_tasks ?? '');
  const invalid = integerError(parallel, 1, 16, t('병렬 수는 1~16 정수입니다.'));
  const change = (patch: Values) => {
    const payload = { max_parallel_tasks: limits.max_parallel_tasks, compaction_percent: limits.compaction_percent,
      human_wait: limits.human_wait, run_idle_timeout: tools.run_idle_timeout, ...patch };
    const error = integerError(String(payload.max_parallel_tasks), 1, 16, t('병렬 수는 1~16 정수입니다.'));
    if (!error) payload.max_parallel_tasks = Number(payload.max_parallel_tasks);
    controller.schedule('limits', { path: '/settings/limits', payload, revision: true,
      apply: (raw, sent) => ({ ...raw, limits: { ...raw.limits, ...sent } as Values,
        tools: { ...raw.tools, run_idle_timeout: String(sent.run_idle_timeout) } }),
    }, error);
  };
  return <>
    <Section id="limits-section" title={t('최대 병렬작업 허용 설정값')}
      description={t('저장하면 다음 admission부터 적용됩니다. 낮춰도 진행 중인 Task는 멈추지 않습니다.')}>
      <RawField saveId="limits" id="max-parallel-tasks" label={t('최대 병렬작업 허용 설정값')} type="number" value={parallel}
        error={invalid} onChange={value => change({ max_parallel_tasks: value })} />
      <TextInput {...feedback} label={t('명령 무출력 한도')} value={String(tools.run_idle_timeout ?? '')}
        description={t('출력이 없는 동안만 셉니다. 다음 구현 run부터 적용됩니다.')}
        onChange={value => change({ run_idle_timeout: value })} />
      <TextInput {...feedback} label={t('답변 대기 제한 시간')} value={String(limits.human_wait ?? '')}
        description={t('사람 답을 기다릴 때만 적용됩니다. 기본 20m이며 새 대기부터 적용됩니다.')}
        onChange={value => change({ human_wait: value })} />
      {!invalid && <SaveState id="limits" />}
    </Section>
    <Section id="compaction-section" title={t('작업/대화 압축 타이밍')}
      description={t('창에서 instructions·도구 정의를 뺀 크기의 몇 %에서 대화를 압축할지 정합니다. 높을수록 압축이 드물고 호출마다 입력이 커집니다. 다음 run부터 적용됩니다.')}>
      <Compaction value={drag ?? Number(limits.compaction_percent ?? 50)} onChange={setDrag}
        onChangeEnd={value => { setDrag(null); change({ compaction_percent: value }); }} />
    </Section>
  </>;
}
export function CacheSection() {
  const { controller, snapshot } = useSettings();
  const raw = String(snapshot.data?.cache?.chat_minutes ?? 10);
  const error = integerError(raw, 1, 60, t('대화 캐시 유지 시간은 1~60 정수입니다.'));
  const change = (value: string) => {
    const invalid = integerError(value, 1, 60, t('대화 캐시 유지 시간은 1~60 정수입니다.'));
    controller.schedule('cache', { path: '/settings/cache', revision: true,
      payload: { chat_minutes: invalid ? value : Number(value) },
      apply: (data: SettingsData, payload) => ({ ...data, cache: payload as Values }),
    }, invalid);
  };
  return <Section id="cache-section" title={t('프롬프트 캐시')}>
    <p>{t('Claude 대화방은 5분 캐시와 답 뒤 {0}분의 KA를 사용합니다.', raw)}</p>
    <RawField saveId="cache" id="chat-minutes" label={t('대화 캐시 유지 시간')} type="number" value={raw} error={error} onChange={change} />
    {!error && <SaveState id="cache" />}<CacheReport />
  </Section>;
}
