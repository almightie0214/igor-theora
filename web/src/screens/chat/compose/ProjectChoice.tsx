import { Tooltip, TooltipTrigger } from 'react-aria-components';
import { t } from '../../../app/language';
import { useAddress, useNavigate } from '../../../app/navigation';
import { useHeaderProjects } from '../../../header/HeaderServices';
import { Button } from '../../../parts/controls';
import { Menu } from '../../../parts/surfaces';
import { href } from '../../workspace/navigation';

export function ProjectChoice({ project }: { project: string }) {
  const { projects } = useHeaderProjects(), navigate = useNavigate(), address = useAddress();
  const name = projects.find(item => item.id === project)?.name ?? project;
  const items = projects.map(item => ({ id: item.id, label: item.name, isDisabled: !!item.error, description: item.error }));
  return <Menu label={t('프로젝트 선택')} selectionMode="single" selectedKeys={[project]} items={items}
    onAction={key => navigate(href({ kind: 'new', project: String(key) }, address.project))}
    trigger={<TooltipTrigger delay={300}><Button icon="folder" className="compose-project" aria-label={`${t('프로젝트 선택')} · ${name}`}>{name || t('프로젝트 선택')}</Button>
      <Tooltip className="control-tooltip">{name}</Tooltip></TooltipTrigger>} />;
}
