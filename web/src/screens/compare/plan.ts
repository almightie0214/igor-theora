import { t } from '../../app/language';
import type { ArmDraft, ModelChoice, Plan } from './types';

export function suggestedTitle(titles: readonly string[], date: Date) {
  const prefix = `${t('비교')} ${String(date.getMonth() + 1).padStart(2, '0')}-${String(date.getDate()).padStart(2, '0')} #`;
  let n = 1;
  while (titles.includes(prefix + n)) n++;
  return prefix + n;
}
const wireRole = ({ provider, model, effort, service_tier }: ModelChoice): ModelChoice => ({ provider, model, effort, service_tier });
export function comparisonPlan(title: string, grader: ModelChoice | null, drafts: readonly ArmDraft[], tasks: readonly string[]): Plan {
  const trimmed = title.trim();
  if (!trimmed || /[\r\n]/.test(title) || [...trimmed].length > 40) throw new Error(t('제목은 줄바꿈 없이 1~40자로 입력하세요.'));
  const arms: Plan['arms'] = {};
  for (const arm of drafts) {
    if (Object.hasOwn(arms, arm.name)) throw new Error(t('arm 이름이 중복됩니다.'));
    if (!arm.implementer) throw new Error(t('각 arm의 모델을 선택하세요.'));
    arms[arm.name] = { implementer: [wireRole(arm.implementer)],
      ...(arm.reviewer ? { reviewer: [wireRole(arm.reviewer)] } : {}),
      ...(arm.without.length ? { without: arm.without } : {}), ...(arm.contracts ? { contracts: arm.contracts } : {}) };
  }
  if (!grader) throw new Error(t('심판 모델을 선택하세요.'));
  if (!tasks.length) throw new Error(t('Task를 선택하세요.'));
  return { title: trimmed, grader: [wireRole(grader)], arms, tasks };
}
