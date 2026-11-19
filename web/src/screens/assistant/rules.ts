import { t } from '../../app/language';
import type { AssistantRule } from './types';

export function commandTarget(text: string) {
  const target: string[] = [];
  let word = '', quoted = false, started = false;
  for (const char of text) {
    if (char === '"') { quoted = !quoted; started = true; }
    else if (/\s/.test(char) && !quoted) {
      if (started) { target.push(word); word = ''; started = false; }
    } else { word += char; started = true; }
  }
  if (quoted) throw new Error(t('명령의 큰따옴표를 닫아 주세요.'));
  if (started) target.push(word);
  if (!target.length) throw new Error(t('명령을 입력하세요.'));
  return target;
}
export function ruleTarget(rule: AssistantRule) {
  if (rule.kind === 'run') return t('「{0}」로 시작하는 명령', rule.target.map(word => /\s/.test(word) ? `"${word}"` : word).join(' '));
  const match = rule.target[0]?.match(/^mcp__(.+?)__(.+)$/);
  return match ? t('MCP 서버 「{0}」의 도구 「{1}」 사용', match[1], match[2]) : rule.target[0];
}
export const ruleActions = () => [{ id: 'allow', label: t('바로 허락') }, { id: 'ask', label: t('매번 묻기') }, { id: 'deny', label: t('항상 막기') }];
export const executionModes = () => [{ id: 'false', label: t('일반 실행') }, { id: 'true', label: t('보호 상자 밖 실행 요청') }];
