import { t } from '../../app/language';
import type { Action } from './recognition';
export function actionNames(): Record<Action, string> {
  return { back: t('뒤로'), forward: t('앞으로'), top: t('맨 위'), bottom: t('맨 아래'), reload: t('새로고침'),
    'new-chat': t('새 대화'), tasks: t('Task · 보드'), done: t('Task · 이력'), usage: t('사용량'), settings: t('설정') };
}
export function directionNames() {
  return { L: t('왼쪽 방향 추가'), R: t('오른쪽 방향 추가'), U: t('위쪽 방향 추가'), D: t('아래쪽 방향 추가') };
}
