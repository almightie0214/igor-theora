import { t } from '../../app/language';

export type Part = { id: string; name: string; roles: Record<string, string>; badgeText: boolean };
export const roleNames: Record<string, string> = { bg: '배경', text: '글자', icon: '아이콘', line: '테두리', fill: '채움', tick: '눈금' };
// The sample keeps the old part identities; a few tokens carry a different name in this app's stylesheets.
const renamed: Record<string, string> = {
  '--p-toast-done-icon': '--p-toast-success-icon', '--p-toast-warn-icon': '--p-toast-warning-icon',
};
const tokenKey = (key: string) => renamed[key] ?? key;
export function catalog() {
  const states = [['pending', t('대기')], ['ready', t('읽기·시작')], ['running', t('실행 중')],
    ['blocked', t('막힘')], ['done', t('완료')], ['warn', t('경고')]];
  const badgeName = (key: string, name: string) => key === 'ready' ? t('열림') : name;
  const tokenRows = [
    ['bg', t('기본 배경')], ['bg-sub', t('보조 배경')], ['bg-group', t('그룹 행 바탕')],
    ['bg-hover', t('hover 바탕')], ['bg-active', t('누름 바탕')], ['accent-soft', t('선택 바탕')],
    ['line', t('구분선')], ['line-strong', t('입력 선')], ['accent-ring', t('선택 링')],
    ['text', t('본문')], ['text-sub', t('보조 글자')], ['muted', t('메타 글자')],
    ['accent-text', t('강조 글자')], ['danger-text', t('위험 글자')], ['add-text', t('추가 글자')],
    ['del-text', t('삭제 글자')], ['accent-fill', t('주 버튼')], ['on-accent', t('채움 위 글자')],
    ['danger-fill', t('위험 버튼')], ['accent', t('강조색')], ...states,
    ...states.map(([key, name]) => [key + '-icon', t('{0} 아이콘', name)]),
    ...states.flatMap(([key, name]) => [[key + '-bg', t('{0} 바탕', name)], [key + '-label', t('{0} 글자', name)]]),
    ['log-read', t('읽기 로그')], ['log-edit', t('수정 로그')], ['log-cmd', t('명령 로그')],
    ['log-submit', t('제출 로그')], ['log-flag', t('지적 로그')],
  ];
  const tokens = tokenRows.map(([key, name]) => ({ key: '--' + key, name }));
  const common: Part[] = [
    ['base-bg', t('기본 배경'), 'bg', '--bg'], ['body', t('본문'), 'text', '--text'],
    ['subtext', t('보조 글자'), 'text', '--text-sub'], ['meta', t('메타 글자'), 'text', '--muted'],
    ['divider', t('구분선'), 'line', '--line'], ['hover-row', t('포인터가 닿은 자리'), 'bg', '--bg-hover'],
    ['focus-ring', t('포커스 링'), 'line', '--accent-ring'],
  ].map(([id, name, role, key]) => ({ id, name, roles: { [role]: key }, badgeText: false }));
  const rows = [
    ['side', t('사이드바'), 'bg line'], ['avatar', t('사진 자리'), 'bg text'],
    ['nav-on', t('활성 메뉴'), 'bg text line icon'], ['quota', t('사용량 바'), 'bg fill text'],
    ['quota-warn', t('사용량 바(주의)'), 'fill'], ['quota-crit', t('사용량 바(위험)'), 'fill'],
    ['quota-reset', t('사용량 리셋 시각'), 'text'], ['engine-on', t('엔진 점(실행)'), 'icon'], ['engine-restart', t('엔진 점(재시작)'), 'icon'],
    ['header', t('머리줄'), 'bg line'], ['segment', t('세그먼트 바탕'), 'bg'], ['segment-on', t('선택된 세그먼트'), 'bg text line'],
    ['tab-on', t('선택된 탭'), 'bg text'], ['tab-accent', t('강조 탭 글자'), 'text'], ['trigger-open', t('열린 메뉴 버튼'), 'bg'],
    ['icon-on', t('켜진 아이콘 버튼'), 'bg icon'], ['icon-accent', t('강조 아이콘 버튼'), 'icon'],
    ['table-head', t('표 머리'), 'bg line'], ['table-head-meta', t('표 머리 글자'), 'text'],
    ['group-row', t('그룹 행'), 'bg'], ['running-row', t('실행 중 행'), 'bg'], ['selected-row', t('선택 행'), 'bg line'],
    ['scope-row', t('실행 범위 행'), 'bg'], ['column-size', t('열 경계'), 'line'], ['column-size-hover', t('열 경계 hover'), 'line'],
    ['priority-on', t('고른 작업 순서'), 'bg text'], ['badge-plain', t('일반 뱃지'), 'bg'], ['badge-closed-table', t('표의 닫힘 뱃지 점'), 'icon'],
    ...states.map(([key, name]) => ['badge-' + key, t('{0} 뱃지', badgeName(key, name)), 'bg text icon']),
    ...states.map(([key, name]) => ['state-icon-' + key, t('{0} 아이콘', badgeName(key, name)), 'icon']),
    ...states.filter(([key]) => ['pending', 'running', 'blocked', 'done'].includes(key)).map(([key, name]) => ['dot-' + key, t('{0} 점', badgeName(key, name)), 'icon']),
    ['status-tag', t('상태 태그'), 'bg'],
    ['log-start', t('시작 로그 태그'), 'bg text'], ['log-model', t('모델 로그 태그'), 'bg text'], ['log-note', t('메모 로그 태그'), 'bg text'],
    ['log-read', t('읽기 로그 태그'), 'bg text'], ['log-edit', t('수정 로그 태그'), 'bg text'], ['log-run', t('명령 로그 태그'), 'bg text'],
    ['log-submit', t('제출 로그 태그'), 'bg text'], ['log-flag', t('지적 로그 태그'), 'bg text'], ['log-other', t('기타 로그 태그'), 'bg text'],
    ['ctx', t('컨텍스트 게이지'), 'bg fill'], ['ctx-warn', t('컨텍스트 게이지(주의)'), 'fill'], ['ctx-crit', t('컨텍스트 게이지(위험)'), 'fill'],
    ['effort', t('추론 강도 슬라이더'), 'bg fill tick'], ['range', t('비율 슬라이더'), 'fill'],
    ['usage', t('사용량 표 막대'), 'bg fill'], ['usage-warn', t('사용량 표 막대(주의)'), 'fill'], ['usage-crit', t('사용량 표 막대(위험)'), 'fill'],
    ['halt', t('정지 길게 누르기'), 'fill text line'], ['primary', t('주 버튼'), 'bg text'], ['danger', t('위험 버튼'), 'bg text'],
    ['danger-text', t('위험 글자 버튼'), 'text line'], ['button', t('보통 버튼'), 'bg line'], ['button-hover', t('버튼 hover'), 'bg text'],
    ['link', t('링크'), 'text'], ['until', t('기간 버튼 글자'), 'text'], ['until-on', t('켜진 기간 버튼'), 'bg line'],
    ['check', t('체크박스'), 'bg icon line'], ['check-off', t('빈 체크박스'), 'bg'],
    ['input', t('입력칸'), 'bg line'], ['input-focus', t('포커스된 입력칸'), 'line'], ['input-error', t('입력 오류 테두리'), 'line'],
    ...['codex', 'claude', 'coral', 'hive', 'xai', 'tokenharbor', 'vertex'].map(p => ['provider-' + p, t('{0} 제공자 아이콘', p), 'icon']),
    ['diff-add', t('추가 변경량'), 'text'], ['diff-del', t('삭제 변경량'), 'text'], ['diff-line', t('변경량 행 바탕'), 'bg'],
    ['popover', t('팝오버 메뉴'), 'bg text line'], ['menu-hover', t('메뉴 항목 hover'), 'bg'], ['menu-head', t('메뉴 묶음 머리'), 'bg'],
    ['menu-on', t('고른 메뉴 항목'), 'text icon'], ['chat-model-on', t('모델') + ' · ' + t('선택됨'), 'bg'],
    ['dialog', t('대화상자'), 'bg text'], ['backdrop', t('대화상자 뒤 가림'), 'bg'], ['toast', t('토스트'), 'bg text'],
    ['toast-error', t('오류 토스트 아이콘'), 'icon'], ['toast-warn', t('경고 토스트 아이콘'), 'icon'],
    ['toast-done', t('완료 토스트 아이콘'), 'icon'], ['toast-info', t('정보 토스트 아이콘'), 'icon'],
    ['tooltip', t('툴팁'), 'bg text'], ['graph-edge', t('그래프 연결선'), 'line'], ['graph-highlight', t('고른 그래프 연결선'), 'line'],
    ['graph-goal', t('그래프 Goal 바탕'), 'bg line'], ['graph-node', t('그래프 노드'), 'bg line text'], ['graph-stamp', t('그래프 완료 도장'), 'text line'],
    ['graph-selected', t('그래프 노드 선택'), 'bg line'], ['graph-match', t('그래프 검색 일치'), 'bg'], ['chat-on', t('대화 목록 활성 행'), 'bg line text'], ['chat-initial', t('대화 첫 글자'), 'bg'],
    ['choice-done', t('고른 설계 선택지'), 'bg'], ['choice', t('설계 선택지 바탕'), 'bg'],
    ['quota-summary', t('사용량 요약'), 'bg line'], ['quota-account-on', t('고른 사용량 계정'), 'bg line text'],
    ['chip', t('종류 칩'), 'bg'], ['unread', t('안 읽은 수'), 'bg text'], ['card', t('카드 바탕'), 'bg line'], ['detail', t('상세 패널'), 'bg line'],
    ['log', t('로그 바탕'), 'bg'], ['log-new', t('새 로그 안내'), 'bg'], ['log-open', t('펼친 로그 행'), 'bg'],
    ['log-ok', t('로그 성공 결과'), 'text'], ['log-error', t('로그 오류 결과'), 'text'], ['run-head', t('실행 머리줄'), 'bg'],
    ['fast-on', t('켜진 Fast 아이콘'), 'icon'], ['fast-compare-on', t('비교의 켜진 Fast 아이콘'), 'icon'], ['drag', t('순서 이동 중인 행'), 'bg'], ['photo', t('대화 사진 자리'), 'bg'],
    ['mode-on', t('고른 대화 방식'), 'bg line'], ['radio', t('선택 라디오'), 'fill'], ['credit', t('크레딧 글자'), 'text'], ['judge-link', t('Jev 링크'), 'text'],
    ['assistant-request', t('도우미 요청'), 'bg'], ['draft', t('설계 초안 바탕'), 'bg'], ['chat-message', t('내 말풍선'), 'bg'], ['chat-answer', t('답 말풍선'), 'bg'], ['chat-action', t('보내기 (Ctrl+Enter)'), 'icon'], ['attachment', t('첨부'), 'bg'],
    ['model-trigger', t('모델 버튼'), 'bg'], ['code', t('코드 바탕'), 'bg'], ['danger-hover', t('위험 아이콘 hover'), 'icon'], ['danger-dark-hover', t('다크 위험 아이콘 hover'), 'icon'],
    ['label-on', t('켜진 라벨 버튼'), 'bg text'], ['danger-label', t('위험 라벨 테두리'), 'line'],
    ['bottom-nav', t('하단 탐색 바탕'), 'bg line'], ['bottom-nav-on', t('활성 하단 탐색 선'), 'line'],
    ['folder-on', t('고른 폴더'), 'bg line'], ['source', t('원문 상자'), 'bg'], ['callout-error', t('오류 안내 아이콘'), 'icon'],
  ];
  const parts: Part[] = [...common, ...rows.map(([id, name, roles]) => ({ id, name,
    roles: Object.fromEntries(roles.split(' ').map(role => [role, tokenKey(`--p-${id}-${role}`)])),
    badgeText: id.startsWith('badge-') && roles.includes('text'),
  }))];
  return { tokens, parts };
}
export const ratios = () => [
  ['hover', t('hover 바탕 = 글자색을 바탕에 얹는 양')], ['active', t('누름 바탕 = 글자색을 바탕에 얹는 양')],
  ['soft', t('선택 바탕 = 강조색을 바탕에 얹는 양')], ['status-bg', t('상태 바탕 = 상태색을 바탕에 얹는 양')],
  ['status-ink', t('단독 아이콘 = 글자색 쪽으로 섞는 양')], ['status-text', t('위험·변경량 글자 = 글자색 쪽으로 섞는 양')],
];
