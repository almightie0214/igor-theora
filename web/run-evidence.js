import { renderLogBody } from './log-presentation.js';

// Public owner evidence is rendered as text. Private context and wire data are
// never fetched; result receipt presence alone is not a review/publish verdict.
export const text = (tag, value) => {
  const node = document.createElement(tag);
  if (value !== undefined) node.textContent = value;
  return node;
};

const eventLabels = new Map([
  ['invocation', '모델 호출 기록'],
  ['usage', '사용량 기록'],
  ['selection_failure', '호출 준비 실패'],
  ['runtime_wait', '같은 실행의 계정·정산 대기'],
  ['call_confirmation', '호출 사후 확인 기록'],
  ['tool_processing', 'Tool 처리 결과'],
  ['submission_processing', 'Role 제출 처리 결과'],
]);

export const eventLabel = event => event?.Kind === 'progress'
  ? event.Reference === 'investigate' ? '같은 실패가 교정 뒤에도 반복되어 원인 조사를 요청했습니다.'
    : event.Reference === 'failure_correction' ? '같은 실패를 감지해 다음 모델 요청을 위한 구체적인 교정을 기록했습니다.'
      : '새 진전 근거가 없어 다음 모델 요청을 위한 교정을 기록했습니다.'
  : eventLabels.get(event?.Kind) || '진행 기록';

export const renderLog = renderLogBody;
