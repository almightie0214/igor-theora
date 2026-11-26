import { useEffect, useRef, useState } from 'react';
import { t } from '../../app/language';
import { Button } from '../../parts/controls';
import { ModalDialog } from '../../parts/surfaces';
import { useSettings } from './contract';
import { RawField, SaveState, useCommitField } from './fields';

function capError(value: string) {
  const next = Number(value);
  return !value.trim() || !Number.isFinite(next) || next < 0 ? t('월 상한은 0 이상의 유한한 금액이어야 합니다.') : '';
}

export function JudgeCap() {
  const { controller, snapshot } = useSettings();
  const saved = String((controller.savedData() ?? snapshot.data)?.judge?.monthly_usd_cap ?? 5);
  const [prompt, setPrompt] = useState<{ before: number; next: number } | null>(null);
  const resolve = useRef<((yes: boolean) => void) | null>(null);
  useEffect(() => () => { resolve.current?.(false); }, []);
  const answer = (yes: boolean) => { resolve.current?.(yes); resolve.current = null; setPrompt(null); };
  const field = useCommitField({
    id: 'judge-cap',
    saved,
    validate: capError,
    same: (raw, prev) => !capError(raw) && Number(raw) === Number(prev),
    samePending: (raw, payload) => !capError(raw) && Number(raw) === payload.monthly_usd_cap,
    spec: raw => {
      const next = Number(raw);
      return {
        path: '/judge/cap', revision: true, payload: { monthly_usd_cap: next },
        apply: (data, payload) => ({ ...data, judge: { ...data.judge, monthly_usd_cap: payload.monthly_usd_cap as number } }),
        confirm: async () => {
          const prior = controller.savedData()?.judge?.monthly_usd_cap ?? 5;
          if (!(prior > 0 && (next === 0 || next > prior))) return true;
          return new Promise<boolean>(done => {
            resolve.current = done; setPrompt({ before: prior, next });
          });
        },
      };
    },
  });
  return <div className="settings-stack">
    <RawField saveId="judge-cap" id="judge-monthly-cap" label={t('월 상한 (USD)')} type="number"
      value={field.value} onChange={field.onChange} {...field.handlers}
      description={t('PC 전체 · UTC 월 · 추정 비용입니다. 기본 $5이며 0은 무제한입니다. 다음 판정 호출부터 적용됩니다.')}
      error={field.error || undefined} />
    {!field.error && <SaveState id="judge-cap" />}
    <ModalDialog isOpen={!!prompt} onOpenChange={open => { if (!open) answer(false); }} title={t('월 상한 변경')}
      description={prompt ? t('PC 전체 Jev 월 상한을 {0}에서 {1}(으)로 바꿀까요? 비용이 늘어날 수 있습니다.', '$' + prompt.before, prompt.next === 0 ? t('무제한') : '$' + prompt.next) : ''}
      footer={<><Button autoFocus onPress={() => answer(false)}>{t('취소')}</Button><Button onPress={() => answer(true)}>{t('월 상한 변경')}</Button></>}>{null}</ModalDialog>
  </div>;
}
