import { t } from '../../app/language';
import { stageName } from '../../shell/names';
import type { Event } from './types';

const readTools = ['read_file', 'list_dir', 'search', 'read_output', 'diff', 'skill'];
const writeTools = ['edit_file', 'write_file', 'delete_file'];
export const resultTools = [...readTools, 'run', 'delete_file', ''];
export const monoTools = [...readTools, 'run', 'delete_file'];

export function chipLabel(event: Event) {
  if (event.kind === 'stage_start') return stageName(event.label ?? '');
  return toolLabel(event.label ?? '') ?? systemLabel(event.label ?? '');
}
function toolLabel(label: string): string | undefined {
  switch (label) {
    case 'read_file': return t('읽기');
    case 'list_dir': return t('목록');
    case 'search': return t('검색');
    case 'read_output': return t('출력');
    case 'diff': return t('비교');
    case 'skill': return t('스킬');
    case 'edit_file': return t('수정');
    case 'write_file': return t('쓰기');
    case 'delete_file': return t('삭제');
    case 'run': return t('명령');
    case 'submit': return t('제출');
    case 'submit_review': return t('판정');
    default: return undefined;
  }
}
function systemLabel(label: string) {
  switch (label) {
    case 'tool_call': return t('도구');
    case 'note': return t('기록');
    case '모델': return t('모델');
    case '모델 전환': return t('전환');
    case '응답 모델': return t('응답 모델');
    case '캐시 갱신': return t('캐시 갱신');
    case '결과': return t('결과');
    case '실패': return t('실패');
    case '입력': return t('입력');
    case 'operator_answer': return t('답변');
    case 'operator_action': return t('동작');
    default: return label;
  }
}
export function chipTone(event: Event) {
  if (event.kind === 'stage_start') return 'start';
  if (event.kind === 'model_request' || event.kind === 'model_response') return 'model';
  if (event.kind === 'note') return 'note';
  if (event.tone === 'error' || /fail|error/.test(`${event.kind} ${event.label}`) || event.label === '실패') return 'error';
  return toolTone(event.label ?? '');
}
function toolTone(label: string) {
  if (readTools.includes(label)) return 'read';
  if (writeTools.includes(label)) return 'edit';
  if (label === 'run') return 'run';
  if (['submit', 'submit_review'].includes(label)) return 'submit';
  return 'other';
}
export function commandResult(event: Event) {
  if (event.kind !== 'tool_result') return null;
  const match = /^(.*) · (exit -?\d+(?: · .*)?)$/.exec(event.text ?? '');
  return match ? { command: match[1], result: match[2] } : null;
}
export function sourceParts(text = '') {
  const suffix = /… (?:\d+자 더 \(원문 보기\)|\d+ more characters \(view original\)|あと\d+文字（原文を表示）|另有\d+字（(?:查看|檢視)原文）)$/;
  const match = suffix.exec(text);
  const kept = match ? text.slice(0, match.index) : text;
  return { text: kept, cut: match ? [...kept].length : 0 };
}
export function diffWordRanges(lines: readonly string[]) {
  const marks = lines.map(() => [0, 0]);
  for (let i = 0; i + 1 < lines.length; i++) {
    if (!lines[i].startsWith('- ') || !lines[i + 1].startsWith('+ ')) continue;
    const left = [...lines[i].slice(2)], right = [...lines[i + 1].slice(2)];
    let head = 0, tail = 0;
    while (head < left.length && head < right.length && left[head] === right[head]) head++;
    while (tail < left.length - head && tail < right.length - head && left[left.length - 1 - tail] === right[right.length - 1 - tail]) tail++;
    marks[i] = [head, left.length - tail]; marks[i + 1] = [head, right.length - tail]; i++;
  }
  return marks;
}
