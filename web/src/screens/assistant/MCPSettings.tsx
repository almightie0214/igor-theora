import { useEffect, useRef, useState } from 'react';
import { Button as AriaButton } from 'react-aria-components';
import { t } from '../../app/language';
import { Icon, IconButton, SmallLabelButton, StatusIndicator, TextInput } from '../../parts/controls';
import { Callout, ConfirmDialog } from '../../parts/surfaces';
import { DataTable } from '../../parts/table';
import type { TableColumn } from '../../parts/table';
import { useSettings, useSettingsForm } from '../settings/contract';
import { Section } from '../settings/fields';
import { useMCP } from './useMCP';
import type { MCPServer } from './types';

type MCPForm = { name: string; command: string; url: string; token: string; tools: string };
const emptyMCP: MCPForm = { name: '', command: '', url: '', token: '', tools: '' };

function isBlankMCP(value: MCPForm) {
  return !value.name && !value.command && !value.url && !value.token && !value.tools;
}
function validHttpsUrl(raw: string) {
  try {
    const parsed = new URL(raw);
    return parsed.protocol === 'https:' && !!parsed.hostname && !parsed.username && !parsed.password;
  } catch { return false; }
}
function validateCustomMCP(value: MCPForm) {
  if (!/^[a-z0-9-]{1,16}$/.test(value.name)) return t('MCP 서버 이름은 영문 소문자·숫자·하이픈 1~16자입니다.');
  const hasCommand = !!value.command.trim(), hasUrl = !!value.url.trim();
  if (hasCommand === hasUrl) return t('명령 또는 HTTPS URL 중 하나만 입력하세요.');
  if (hasUrl && !validHttpsUrl(value.url.trim())) return t('사용자 정보 없는 https:// 주소를 입력하세요.');
  return '';
}
function ServerName({ server }: { server: MCPServer }) {
  const [open, setOpen] = useState(false);
  return <AriaButton className="settings-read" aria-expanded={open} onPress={() => setOpen(!open)}>{server.name}<small>{server.kind === 'url' ? server.url : server.command?.join(' ')}</small></AriaButton>;
}
function addedServer(body: Record<string, string>): MCPServer {
  const presets: Record<string, { command?: string[]; tools?: string[]; url?: string }> = {
    fetch: { command: ['uvx', 'mcp-server-fetch'], tools: ['fetch'] }, search: { command: ['uvx', 'duckduckgo-mcp-server'], tools: ['search', 'fetch_content'] },
    github: { url: 'https://api.githubcopilot.com/mcp/' },
  };
  const value = body.preset ? presets[body.preset] : { command: body.command.trim().split(/\s+/), tools: body.tools.trim().split(/\s+/).filter(Boolean), url: body.url };
  return { ...value, name: body.preset || body.name, kind: value.url ? 'url' : 'command', state: 'pending', token_configured: !!body.token, env_configured: false };
}
export function MCPSettings() {
  const { controller } = useSettings(), mcp = useMCP(), pending = useRef(false);
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const form = useSettingsForm<MCPForm>('mcp-form', emptyMCP);
  const github = useSettingsForm('mcp-github', '');
  const value = form.value;
  const [writing, setBusy] = useState(false), [queued, setQueued] = useState(false);
  const [error, setError] = useState(''), [invalid, setInvalid] = useState(''), [notice, setNotice] = useState(false);
  const [failedAdd, setFailedAdd] = useState<Record<string, string> | null>(null);
  const busy = writing || mcp.loading;

  useEffect(() => () => clearTimeout(timer.current), []);

  const write = async (op: 'add' | 'delete', body: Record<string, string>, customGeneration?: number) => {
    if (pending.current) return;
    pending.current = true; setBusy(true); setError(''); setFailedAdd(null);
    try {
      await controller.track(controller.api.post(`/mcp/${op}`, body));
      mcp.update(rows => op === 'delete' ? rows.filter(server => server.name !== body.name) : [...rows, addedServer(body)]);
      if (op === 'add' && !body.preset && customGeneration !== undefined) controller.clearForm('mcp-form', customGeneration);
      if (op === 'add' && body.preset === 'github') controller.clearForm('mcp-github', github.generation);
      setNotice(true);
    } catch (failure) {
      if (op === 'add' && !body.preset && customGeneration !== undefined) controller.clearForm('mcp-form', customGeneration);
      if (op === 'add') setFailedAdd(body);
      setError(failure instanceof Error ? failure.message : String(failure));
      throw failure;
    } finally { pending.current = false; setBusy(false); }
  };

  const add = (body: Record<string, string>) => { void write('add', body).catch(() => {}); };

  const change = (patch: Partial<MCPForm>) => {
    clearTimeout(timer.current); timer.current = undefined; setQueued(false);
    setError(''); setFailedAdd(null);
    const next = { ...value, ...patch };
    if (isBlankMCP(next)) { controller.clearForm('mcp-form'); setInvalid(''); return; }
    form.change(next);
    const generation = controller.form('mcp-form')?.generation ?? 0;
    const reason = validateCustomMCP(next);
    setInvalid(reason);
    if (reason) return;
    setQueued(true);
    const body = { name: next.name, command: next.command, url: next.url, token: next.token, tools: next.tools };
    timer.current = setTimeout(() => {
      timer.current = undefined; setQueued(false);
      void write('add', body, generation).catch(() => {});
    }, 500);
  };

  const columns: TableColumn<MCPServer>[] = [
    { id: 'name', label: t('이름'), minWidth: 200, rowHeader: true, sortValue: server => server.name, render: server => <ServerName server={server} /> },
    { id: 'kind', label: t('종류'), minWidth: 140, sortValue: server => server.kind, render: server => <>{server.kind === 'url' ? 'URL' : t('명령')}<small>{t('토큰')} {server.token_configured ? t('설정됨') : t('없음')} · env {server.env_configured ? t('설정됨') : t('없음')}</small></> },
    { id: 'status', label: t('상태'), minWidth: 160, sortValue: server => server.state, render: server => <><StatusIndicator status={server.state === 'connected' ? 'done' : server.state === 'error' ? 'blocked' : 'pending'} label={server.state === 'connected' ? t('연결됨') : server.state === 'error' ? t('오류') : t('대기')} />{server.error && <p>{server.error}</p>}</> },
    { id: 'tools', label: t('도구'), minWidth: 180, sortValue: server => server.state === 'pending' ? null : server.tool_count, render: server => <>{server.state === 'pending' ? '—' : server.tool_count}<small>{server.tools?.join(', ') || t('읽기 전용 도구')}</small></> },
    { id: 'delete', label: t('삭제'), minWidth: 60, render: server => <ConfirmDialog title={t('삭제')}
      description={t('{0} MCP 서버를 삭제할까요? 다음 설계 턴부터 도구가 제외됩니다.', server.name) + ' ' + t('구현·리뷰 run에도 다음 시작부터 적용됩니다.')} confirmLabel={t('삭제')}
      trigger={<IconButton label={t('삭제')} icon="trash" isDisabled={busy} />} onConfirm={() => write('delete', { name: server.name })} /> },
  ];
  return <Section id="mcp-section" title="MCP">
    <p>{t('서버 도구는 대화에서 씁니다. 구현·리뷰 run에는 명령 또는 환경 변수에 {worktree}가 있는 command 서버의 읽기 도구만 붙습니다.')} {t('명령 또는 환경 변수에 {serve}가 있고 {worktree}는 없는 command 서버는 착륙 확인에만 붙으며 쓰기 도구를 포함한 모든 도구를 승인 없이 씁니다.')}</p>
    {mcp.error && <Callout kind="error">{mcp.error}</Callout>}
    <DataTable label="MCP" columns={columns} widthKey="assistant-mcp" room="name" saved={[]}
      items={mcp.servers.map(server => ({ id: server.name, value: server, textValue: server.name }))} emptyState={mcp.loading ? t('불러오는 중…') : mcp.error ? t('조회 실패') : t('서버가 없습니다. 아래 프리셋이나 직접 추가를 쓰세요.')} />
    <div className="assistant-presets"><SmallLabelButton isDisabled={busy} onPress={() => add({ preset: 'fetch' })}>{t('웹 페이지 읽기')}</SmallLabelButton>
      <SmallLabelButton isDisabled={busy} onPress={() => add({ preset: 'search' })}>{t('웹 검색')}</SmallLabelButton>
      <TextInput label="GitHub PAT" type="password" autoComplete="off" value={github.value} isDisabled={busy} onChange={github.change} />
      <SmallLabelButton isDisabled={busy} onPress={() => add({ preset: 'github', token: github.value })}>GitHub</SmallLabelButton></div>
    <details className="settings-stack"><summary>{t('직접 추가')}</summary>
      {(queued || writing) && <span role="status" aria-label={t('저장 중')} title={t('저장 중')} className="settings-saving"><Icon name="spinner" className="control-spin" /></span>}
      <TextInput label={t('이름')} maxLength={16} value={value.name} isDisabled={busy} onChange={name => change({ name })} />
      <TextInput label={t('명령 (공백으로 구분)')} value={value.command} isDisabled={busy} onChange={command => change({ command })} />
      <TextInput label={t('또는 HTTPS URL')} type="url" value={value.url} isDisabled={busy} onChange={url => change({ url })} />
      <TextInput label={t('토큰 (선택)')} type="password" autoComplete="off" value={value.token} isDisabled={busy} onChange={token => change({ token })} />
      <TextInput label={t('읽기 도구 (공백으로 구분)')} value={value.tools} isDisabled={busy} onChange={tools => change({ tools })} />
      {invalid && <p role="alert" className="settings-error">{invalid}</p>}
    </details>
    {notice && <p role="status">{t('다음 설계 턴부터 적용됩니다.')} {t('구현·리뷰 run에도 다음 시작부터 적용됩니다.')}</p>}
    {error && <Callout kind="error">{error}{failedAdd && <SmallLabelButton onPress={() => { add(failedAdd); }}>{t('다시 시도')}</SmallLabelButton>}</Callout>}
  </Section>;
}
