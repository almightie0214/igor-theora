import { t } from '../app/language';

const statuses: Record<string, string> = {
  pending: '대기', ready: '대기', running: '실행 중', blocked: '막힘', done: '완료', paused: '일시정지',
  closed: '닫힘', stopped: '정지', succeeded: '완료', failed: '실패', cancelled: '취소됨', completed: '완료',
  interrupted: '중단됨', open: '열림', draining: '정지 중', starting: '시작 중', idle: '대기',
};
const roles: Record<string, string> = {
  designer: '설계자', implementer: '구현자', reviewer: '검토자', advisor: '검토자', retro: '회고자', checker: '착륙 확인', librarian: '사서',
};
const stages: Record<string, string> = {
  implement: '구현', review: '검토', advisor: '검토', merge: '병합', goal_review: 'Goal 최종 검토',
  design: '설계', design_review: '설계 검토', prepare: '준비', capture: '후보 기록', curate: '정리', retro: '회고', check: '착륙 확인', grade: '심판',
};
const execution: Record<string, string> = {
  unselected: '미선택', waiting: '실행 대기', paused: '일시정지', active: '실행 중', stopping: '일시정지 중',
};
export type ProviderLabel = { readonly id: string; readonly name?: string };
export const providerName = (id: string, providers?: readonly ProviderLabel[]) =>
  providers?.find(provider => provider.id === id)?.name || id;
export const statusName = (value: string) => statuses[value] ? t(statuses[value]) : value;
export const roleName = (value: string) => roles[value] ? t(roles[value]) : value;
export const stageName = (value: string) => value === 'gate' ? 'Gate' : stages[value] ? t(stages[value]) : value;
export const executionName = (value: string) => execution[value] ? t(execution[value]) : value;
export const taskStatuses = ['running', 'paused', 'blocked', 'pending', 'done', 'closed'] as const;
export const progress = (total: number, done: number) => t('전체 {0} / 완료 {1}', total, done);
export const processText = (attempt?: number | string | null, round?: number | string | null) => t('시도 {0} · 검토 {1}회차', attempt ?? '—', round ?? 0);

const runPattern = /^run \d+ .+\/a(\d+)\/(\w+)(?:-r(\d+))? \[\w+\](.*)$/;
export function runHeading(header: string) {
  return header.replace(/^(run \d+ )(.+)\/a(\d+)\/(\w+)(?:-r(\d+))? \[(\w+)\]/,
    (_: string, prefix: string, path: string, attempt: string, stage: string, round: string | undefined, status: string) =>
      `${prefix}${path} · ${stageName(stage)} · ${processText(attempt, round)} [${statusName(status)}]`)
    .replace(/^(병합 tree gate · run \d+ )\[(\w+)\]/, (_: string, prefix: string, status: string) =>
      `${prefix.replace('병합 tree gate', t('병합 tree gate'))}[${statusName(status)}]`)
    .replace(' · 병합 tree gate 중', t(' · 병합 tree gate 중'));
}
export function runRole(stage: string) {
  const stageRoles: Record<string, string> = {
    implement: 'implementer', review: 'reviewer', advisor: 'reviewer', design: 'designer',
    design_review: 'reviewer', curate: 'retro', retro: 'retro', check: 'checker', goal_review: 'reviewer',
  };
  if (stage === 'merge') return t('조율자');
  return stageRoles[stage] ? roleName(stageRoles[stage]) : stageName(stage);
}
export function runMeta(header: string) {
  const main = header.match(runPattern);
  if (main) return { role: runRole(main[2]), attempt: Number(main[1]), round: main[3] ? t('{0}회차', main[3]) : '',
    extra: main[4].replace(' · 병합 tree gate 중', t(' · 병합 tree gate 중')) };
  const gate = header.match(/^병합 tree gate · run \d+ \[\w+\](.*)$/);
  if (gate) return { role: 'Gate', attempt: 0, round: '', extra: gate[1] };
  return { role: runHeading(header), attempt: 0, round: '', extra: '' };
}
