import { useState } from 'react';
import { Button as AriaButton } from 'react-aria-components';
import { t } from '../../app/language';
import { IconButton, SmallLabelButton, TextInput } from '../../parts/controls';
import { Callout, ConfirmDialog, SelectionList } from '../../parts/surfaces';
import { DataTable } from '../../parts/table';
import type { TableColumn } from '../../parts/table';
import { useSettings, useSettingsForm } from '../settings/contract';
import { SaveState, Section } from '../settings/fields';
import type { AssistantProfile, AssistantRule } from './types';
import { commandTarget, executionModes, ruleActions, ruleTarget } from './rules';
import { useMCP } from './useMCP';

type RuleForm = { kind: AssistantRule['kind']; command: string; server: string; tool: string; outside: boolean; action: AssistantRule['action'] };
function ReadTarget({ rule }: { rule: AssistantRule }) {
  const [open, setOpen] = useState(false);
  return <AriaButton className="settings-read" aria-expanded={open} onPress={() => setOpen(!open)}>{ruleTarget(rule)}</AriaButton>;
}
export function RuleSettings({ profile }: { profile: AssistantProfile }) {
  const { controller, snapshot } = useSettings(), mcp = useMCP();
  const form = useSettingsForm<RuleForm>('assistant-rule-form', { kind: 'run', command: '', server: '', tool: '', outside: false, action: 'allow' });
  const value = form.value, [error, setError] = useState('');
  const busy = snapshot.saves.get('assistant-rule')?.phase === 'saving';
  const change = (patch: Partial<RuleForm>) => { setError(''); form.change({ ...value, ...patch }); };
  const save = (op: 'add' | 'delete', rule: AssistantRule) => {
    controller.schedule('assistant-rule', { path: '/settings/assistant/rule', revision: true, payload: { op, rule },
      apply: data => {
        const current = data.assistant as AssistantProfile ?? profile;
        const rules = current.rules ?? [];
        const same = (row: AssistantRule) => row.kind === rule.kind && row.outside === rule.outside && row.action === rule.action && row.target.length === rule.target.length && row.target.every((part, i) => part === rule.target[i]);
        const next = op === 'delete' ? rules.filter(row => !same(row)) : rules.some(same) ? rules : [...rules, rule];
        return { ...data, assistant: { ...current, rules: next } };
      },
      onSuccess: () => { if (op === 'add') controller.clearForm('assistant-rule-form', form.generation); },
    }, '', 0);
  };
  const add = () => {
    try {
      if (value.kind === 'send' && (!value.server || !value.tool.trim())) throw new Error(t('MCP 서버와 도구 이름을 골라 주세요.'));
      save('add', { kind: value.kind, target: value.kind === 'run' ? commandTarget(value.command) : [`mcp__${value.server}__${value.tool.trim()}`], outside: value.kind === 'run' && value.outside, action: value.action });
    } catch (failure) { setError(failure instanceof Error ? failure.message : String(failure)); }
  };
  const columns: TableColumn<AssistantRule>[] = [
    { id: 'target', label: t('이럴 때'), minWidth: 240, rowHeader: true, sortValue: ruleTarget, render: rule => <ReadTarget rule={rule} /> },
    { id: 'outside', label: t('실행 방식'), minWidth: 160, sortValue: rule => rule.kind === 'send' ? '' : String(rule.outside), render: rule => rule.kind === 'send' ? '—' : executionModes().find(mode => mode.id === String(rule.outside))?.label },
    { id: 'action', label: t('어떻게'), minWidth: 100, sortValue: rule => ruleActions().find(action => action.id === rule.action)?.label, render: rule => ruleActions().find(action => action.id === rule.action)?.label },
    { id: 'delete', label: t('삭제'), minWidth: 60, render: rule => <ConfirmDialog title={t('삭제')} description={ruleTarget(rule)} confirmLabel={t('삭제')}
      trigger={<IconButton label={t('삭제')} icon="trash" isDisabled={busy} />} onConfirm={async () => {
        save('delete', rule); await controller.flush();
        const entry = controller.getSnapshot().saves.get('assistant-rule');
        if (entry?.error) throw new Error(entry.error);
      }} /> },
  ];
  return <Section id="assistant-rules" title={t('허락 규칙')}>
    <DataTable label={t('허락 규칙')} widthKey="assistant-rules" room="target" saved={[]} columns={columns}
      items={(profile.rules ?? []).map((rule, i) => ({ id: i, value: rule, textValue: ruleTarget(rule) }))} />
    <p>{t('안전 모드에서 일반 실행은 보호 상자 안에서 돌고, 자유 모드에서는 둘 다 상자 없이 돕니다. 규칙은 적힌 실행 방식에만 맞습니다.')}</p>
    <SelectionList label={t('종류')} selectedKey={value.kind} isDisabled={busy} items={[{ id: 'run', label: t('명령') }, { id: 'send', label: t('MCP 쓰기 도구') }]}
      onSelectionChange={kind => { if (kind) change({ kind: kind as AssistantRule['kind'] }); }} />
    {value.kind === 'run' ? <>
      <TextInput label={t('명령')} value={value.command} isDisabled={busy} onChange={command => change({ command })} />
      <SelectionList label={t('실행 방식')} selectedKey={String(value.outside)} items={executionModes()} isDisabled={busy} onSelectionChange={outside => change({ outside: outside === 'true' })} />
    </> : <>
      <SelectionList label={t('MCP 서버')} selectedKey={value.server} isDisabled={busy} items={[{ id: '', label: t('MCP 서버') }, ...mcp.servers.map(server => ({ id: server.name, label: server.name }))]}
        onSelectionChange={server => change({ server: String(server ?? ''), tool: '' })} />
      <TextInput label={t('도구 이름')} value={value.tool} isDisabled={busy} onChange={tool => change({ tool })} />
      <SelectionList label={t('읽기 전용 도구')} selectedKey={mcp.servers.find(server => server.name === value.server)?.tools?.includes(value.tool) ? value.tool : ''} isDisabled={busy} items={[{ id: '', label: t('도구 이름') }, ...(mcp.servers.find(server => server.name === value.server)?.tools ?? []).map(tool => ({ id: tool, label: tool }))]}
        onSelectionChange={tool => { if (tool) change({ tool: String(tool) }); }} />
    </>}
    {mcp.error && <Callout kind="error">{t('MCP 서버를 읽지 못했습니다: ')}{mcp.error}</Callout>}
    <SelectionList label={t('어떻게')} selectedKey={value.action} items={ruleActions()} isDisabled={busy} onSelectionChange={action => { if (action) change({ action: action as AssistantRule['action'] }); }} />
    <div className="assistant-actions"><SmallLabelButton isDisabled={busy} onPress={form.cancel}>{t('취소')}</SmallLabelButton>
      <SmallLabelButton isBusy={busy} onPress={add}>{t('규칙 추가')}</SmallLabelButton></div>
    {error && <Callout kind="error">{error}</Callout>}<SaveState id="assistant-rule" />
    <p>{t("MCP 규칙은 쓰기 도구에만 적용됩니다. 맞는 규칙이 여러 개면 막기 > 묻기 > 허락 순입니다. 맞는 규칙이 없으면 판정을 거칩니다. 인터넷에서 내용을 받아오는 명령(curl 등)은 '바로 허락'하지 마세요.")}</p>
  </Section>;
}
