import { memo, useCallback, useState } from 'react';
import { Menu, MenuItem, MenuSection, MenuTrigger, Text } from 'react-aria-components';
import { t } from '../../app/language';
import type { Address, BoardView } from '../../app/address';
import { useNavigate } from '../../app/navigation';
import type { ConsoleState, SourceSnapshot } from '../../data';
import { useHeaderProjects } from '../../header/HeaderServices';
import { HeaderTools } from '../../header/HeaderTools';
import { Icon, IconButton, IconToggle, Segments, SmallLabelButton } from '../../parts/controls';
import { SurfacePopover } from '../../parts/surfaces';
import { LayoutFocus, layoutTarget } from '../../shell/LayoutFocus';
import { focusVisible } from '../../shell/ScreenRegion';
import { useMedia, writePreference } from '../../shell/environment';
import { BulkExecutionControls, useActiveSelector, useExecution } from '../detail/ExecutionControls';
import { bulkExecutionNext } from '../detail/labels';
import type { ExecutionControl, Task } from '../detail/types';
import { boardHref } from './addresses';

type ProjectExecutionState = { tasks: readonly Task[]; execution?: ExecutionControl; name: string };

function createProjectExecutionReader() {
  let prevProject = '';
  let prevTasks: SourceSnapshot['tasks'];
  let prevExecution: SourceSnapshot['execution'];
  let prevName: unknown;
  let prevValue: ProjectExecutionState | undefined;
  return (state: ConsoleState, project: string): ProjectExecutionState => {
    const source = state.sources[project];
    const tasks = source?.tasks, execution = source?.execution, name = source?.project?.name;
    if (prevValue && prevProject === project && prevTasks === tasks && prevExecution === execution && prevName === name) {
      return prevValue;
    }
    prevProject = project; prevTasks = tasks; prevExecution = execution; prevName = name;
    prevValue = { tasks: (tasks ?? []) as readonly Task[], execution: execution as ExecutionControl | undefined, name: String(name ?? project) };
    return prevValue;
  };
}

const ProjectOperations = memo(function ProjectOperations({ project }: { project: string }) {
  const owner = useExecution(), registry = useHeaderProjects();
  const [read] = useState(createProjectExecutionReader);
  const data = useActiveSelector(useCallback(state => read(state, project), [read, project]));
  const name = registry.projects.find(item => item.id === project)?.name || data.name || project;
  const next = bulkExecutionNext(data.tasks.map(task => owner.decorate({ ...task, project, execution_control: data.execution })));
  return <BulkExecutionControls compact auto name={name} next={next}
    target={{ project, execution_scope: 'project', execution_control: data.execution }} />;
});

/** Board-family view tools. The status, Goal and graph views of /tasks share one owner
 * so an open phone menu, the priority toggle and its panel follow the same rules. */
export function BoardTools({ address, grouped = false, setGrouped, priorityShown, onTogglePriority }: {
  address: Address; grouped?: boolean; setGrouped?: (value: boolean) => void;
  priorityShown: boolean; onTogglePriority: (fromMenu?: boolean) => void;
}) {
  const navigate = useNavigate();
  const phone = useMedia('(width < 760px)'), [open, setOpen] = useState(false);
  const view = address.boardView ?? 'status', canGroup = Boolean(setGrouped) && !address.project && view !== 'graph';
  const views = [{ id: 'status', label: t('상태별'), icon: 'list' }, { id: 'goals', label: t('Goal별'), icon: 'layers' },
    { id: 'graph', label: t('그래프'), icon: 'graph' }] as const;
  const changeView = (next: string) => {
    writePreference('boardView', next); navigate(boardHref(address, next as BoardView));
  };
  const changeGroup = (value: boolean) => { setGrouped?.(value); writePreference('boardProjectGroups', value ? 'on' : 'off'); };
  const onMenuAction = (key: string) => {
    if (key === 'group') changeGroup(!grouped);
    else if (key === 'priority') { setOpen(false); onTogglePriority(true); }
    else changeView(key);
  };
  const extras = [{ id: 'priority', label: t('우선순위') },
    ...(canGroup ? [{ id: 'group', label: t('프로젝트로 묶기') }] : [])];
  const selectedExtras = [priorityShown ? 'priority' : '', canGroup && grouped ? 'group' : ''].filter(Boolean);
  // Keep an open menu's trigger across width changes; hand off only after closing.
  return <HeaderTools><LayoutFocus mode={`${phone}:${open}`} resolve={(_saved, root) =>
    layoutTarget(root, 'board-tools')?.querySelector<HTMLElement>('input:checked') ?? layoutTarget(root, 'board-tools')}>
    <div hidden={phone || open} className="header-wide-tools" data-layout-focus="board-tools">
      <Segments label={t('보드 보기')} value={view} onChange={changeView} items={views} />
      <SmallLabelButton icon="rank" aria-pressed={priorityShown}
        data-priority-panel="" data-priority-scope={address.project} onPress={() => onTogglePriority()}>{t('우선순위')}</SmallLabelButton>
      {canGroup && <IconToggle icon="folder" label={t('프로젝트로 묶기')} isSelected={grouped} onChange={changeGroup} />}
    </div>
    <MenuTrigger isOpen={open} onOpenChange={setOpen}>
      <IconButton icon={views.find(item => item.id === view)!.icon} hidden={!phone && !open}
        onFocus={event => {
          if (!phone && !open) focusVisible(event.currentTarget.parentElement?.querySelector<HTMLInputElement>('input:checked'));
        }}
        label={t('보드 보기') + ' · ' + views.find(item => item.id === view)!.label} data-layout-focus="board-tools"
        data-priority-menu-trigger="" data-priority-scope={address.project} />
      <SurfacePopover><Menu aria-label={t('보드 보기')} aria-labelledby="" className="surface-menu"
        onAction={key => onMenuAction(String(key))}>
        <MenuSection selectionMode="single" selectedKeys={[view]}>
          {views.map(item => <MenuItem key={item.id} id={item.id} textValue={item.label} className="surface-item">
            {({ isSelected }) => <><span className="surface-check">{isSelected && <Icon name="check" />}</span><Text slot="label">{item.label}</Text></>}
          </MenuItem>)}
        </MenuSection>
        <MenuSection selectionMode="multiple" selectedKeys={selectedExtras}>
          {extras.map(item => <MenuItem key={item.id} id={item.id} textValue={item.label} className="surface-item">
            {({ isSelected }) => <><span className="surface-check">{isSelected && <Icon name="check" />}</span><Text slot="label">{item.label}</Text></>}
          </MenuItem>)}
        </MenuSection>
      </Menu></SurfacePopover>
    </MenuTrigger>
  </LayoutFocus>{address.project && <ProjectOperations project={address.project} />}</HeaderTools>;
}
