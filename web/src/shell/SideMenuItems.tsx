import type { MouseEvent as ReactMouseEvent, ReactNode } from 'react';
import {
  DropdownMenuDivider,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSubMenu,
} from '@astryxdesign/core/DropdownMenu';
import { Text } from '@astryxdesign/core/Text';
import type { Address } from '../app/address';
import { langCode, languages, t } from '../app/language';
import { Icon } from '../parts/controls';
import { useThemePick } from '../screens/theme/ThemeList';
import { useThemes } from '../screens/theme/ThemeServices';
import { useUsageMenu } from '../screens/usage/UsagePanel';
import type { UsageMenuState } from '../screens/usage/UsagePanel';
import { setTextSize, useTextSize } from './environment';
import type { TextSize } from './environment';
import type { EngineViewState, SideMenuController } from './SideMenu';

type Follow = (to: string) => (event: ReactMouseEvent) => void;

function EndText({ children }: { children: ReactNode }) {
  return <Text size="sm" color="secondary">{children}</Text>;
}

/** Astryx는 menuWidth를 최소 폭으로만 쓰므로, 긴 설명이 메뉴를 272 밖으로 늘리지 않게 여기서 줄을 바꾼다. */
function Note({ children }: { children: ReactNode }) {
  return <span className="shell-side-menu-note">{children}</span>;
}

/** A sub-menu row has no end slot of its own, so its current value rides in the label. */
function SubLabel({ label, value }: { label: string; value: string }) {
  return <span className="shell-side-menu-sub"><span>{label}</span><EndText>{value}</EndText></span>;
}

export function SideMenuItems({ address, engineView, ctrl }: {
  address: Address;
  engineView: EngineViewState;
  ctrl: SideMenuController;
}) {
  const here = (path: string) => (address.path === path ? 'page' : undefined);
  return (
    <>
      <UsageGroup open={ctrl.open} current={here('/usage')} follow={ctrl.follow} />
      <DropdownMenuDivider />
      <DropdownMenuItem label={t('프로젝트')} icon={<Icon name="folder" />} href="/projects"
        aria-current={here('/projects')} onClick={ctrl.follow('/projects')} />
      <DropdownMenuItem label={t('비교')} icon={<Icon name="compare" />} href="/compare"
        aria-current={here('/compare')} onClick={ctrl.follow('/compare')} />
      <DropdownMenuItem label={t('설정')} icon={<Icon name="settings" />} href="/settings"
        aria-current={address.path?.startsWith('/settings') ? 'page' : undefined} onClick={ctrl.follow('/settings')} />
      <DropdownMenuDivider />
      <ThemeSubMenu ctrl={ctrl} />
      <TextSizeSubMenu />
      <LanguageSubMenu ctrl={ctrl} />
      <DropdownMenuDivider />
      <EngineSubMenu engineView={engineView} ctrl={ctrl} />
    </>
  );
}

/** 엔진은 맨 아래 한 줄이다. 줄에는 상태와 일하는 이름만 보이고 끄기·켜기, UI 재시작, 자세히는 하위 메뉴에 둔다. */
function EngineSubMenu({ engineView, ctrl }: { engineView: EngineViewState; ctrl: SideMenuController }) {
  const { pending, label, names, readable, stopped, engineBusy, restartBusy } = engineView;
  return (
    <DropdownMenuSubMenu icon={<Icon name="cpu" />} label={<SubLabel label={label} value={names} />}>
      {readable ? (
        <DropdownMenuItem
          icon={<Icon name="power" />}
          label={pending ? label : stopped ? t('엔진 켜기') : t('엔진 끄기')}
          variant={stopped ? 'default' : 'destructive'}
          description={stopped ? <Note>{t('엔진을 켜면 Task 선택과 자동시작이 초기화되어 아무 Task도 실행하지 않습니다.')}</Note> : undefined}
          isDisabled={engineBusy}
          onClick={ctrl.handleEngineAction}
        />
      ) : (
        <DropdownMenuItem label={t('상태 확인 불가')} isDisabled />
      )}
      <DropdownMenuItem icon={<Icon name="refresh" />} label={t('UI 재시작')} isDisabled={restartBusy} onClick={ctrl.handleRestartAction} />
      <DropdownMenuItem icon={<Icon name="list" />} label={t('엔진 자세히')} onClick={ctrl.handleDetails} />
    </DropdownMenuSubMenu>
  );
}

function UsageStatus({ state, follow }: { state: UsageMenuState; follow: Follow }) {
  const loading = !state.known && state.readBusy;
  return (
    <>
      {state.engine === 'stopped'
        ? <DropdownMenuItem label={t('엔진 정지')} isDisabled />
        : (state.refreshPending || loading) && <DropdownMenuItem label={t('조회 중…')} isDisabled />}
      {state.error && (
        <DropdownMenuItem
          label={`${t('조회 실패')} · ${t('다시 시도')}`}
          description={<Note>{state.error}</Note>}
          hasCloseOnSelect={false}
          onClick={state.retryRead}
        />
      )}
      {state.known && !state.lines.length && (
        <DropdownMenuItem label={t('연결된 계정 없음')} href="/settings/accounts" onClick={follow('/settings/accounts')} />
      )}
    </>
  );
}

function UsageGroup({ open, current, follow }: { open: boolean; current?: 'page'; follow: Follow }) {
  const state = useUsageMenu(open);
  return (
    <DropdownMenuGroup title={t('사용현황')}>
      {state?.lines.map(line => (
        <DropdownMenuItem key={line.provider} label={line.label} description={line.issue ? <Note>{line.issue}</Note> : undefined} endContent={<EndText>{line.value}</EndText>} />
      ))}
      {state && <UsageStatus state={state} follow={follow} />}
      <DropdownMenuItem label={t('사용량 자세히')} icon={<Icon name="chart" />} href="/usage"
        aria-current={current} onClick={follow('/usage')} />
    </DropdownMenuGroup>
  );
}

function ThemeSubMenu({ ctrl }: { ctrl: SideMenuController }) {
  const { themes, selected } = useThemes();
  const { pick, blocked, error, retry } = useThemePick(true);
  return (
    <DropdownMenuSubMenu
      icon={<Icon name="moon" />}
      label={<SubLabel label={t('테마')} value={selected.name} />}
      onOpenChange={open => { if (!open) ctrl.restoreTheme(); }}
    >
      <DropdownMenuRadioGroup
        label={t('테마')}
        value={selected.id}
        hasCloseOnSelect={false}
        onChange={id => { if (pick(id)) ctrl.handleThemePicked(); }}
      >
        {themes.map(theme => (
          <DropdownMenuRadioItem key={theme.id} value={theme.id} label={theme.name} onFocus={() => ctrl.previewTheme(theme)} />
        ))}
      </DropdownMenuRadioGroup>
      {(blocked || error) && (
        <DropdownMenuItem isDisabled
          label={<span role="alert">{blocked || `${t('저장하지 못했습니다. 다시 시도하세요.')} ${error}`}</span>} />
      )}
      {retry && <DropdownMenuItem label={t('다시 시도')} hasCloseOnSelect={false} onClick={retry} />}
      <DropdownMenuDivider />
      <DropdownMenuItem label={t('테마 수정')} icon={<Icon name="pencil" />} href="/settings/theme" onClick={ctrl.follow('/settings/theme')} />
    </DropdownMenuSubMenu>
  );
}

function TextSizeSubMenu() {
  const size = useTextSize();
  const names: Record<TextSize, string> = { compact: t('촘촘'), roomy: t('넉넉') };
  return (
    <DropdownMenuSubMenu icon={<Icon name="textSize" />} label={<SubLabel label={t('크기')} value={names[size]} />}>
      <DropdownMenuRadioGroup label={t('크기')} value={size} onChange={value => setTextSize(value as TextSize)}>
        <DropdownMenuRadioItem value="compact" label={names.compact} />
        <DropdownMenuRadioItem value="roomy" label={names.roomy} />
      </DropdownMenuRadioGroup>
    </DropdownMenuSubMenu>
  );
}

function LanguageSubMenu({ ctrl }: { ctrl: SideMenuController }) {
  const current = languages.find(item => item.code === langCode)?.name ?? langCode;
  return (
    <DropdownMenuSubMenu
      icon={<Icon name="globe" />}
      label={<SubLabel label={t('언어')} value={current} />}
      isDisabled={Boolean(ctrl.reload?.busy)}
    >
      <DropdownMenuRadioGroup label={t('언어')} value={langCode} onChange={ctrl.handleLanguagePick}>
        {languages.map(language => (
          <DropdownMenuRadioItem key={language.code} value={language.code} label={language.name} />
        ))}
      </DropdownMenuRadioGroup>
    </DropdownMenuSubMenu>
  );
}
