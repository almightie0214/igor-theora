import { useEffect, useRef } from 'react';
import { Pressable } from 'react-aria-components';
import { Button } from '@astryxdesign/core/Button';
import { Folder } from 'lucide-react';
import { t } from '../../../app/language';
import { useAddress, useNavigate } from '../../../app/navigation';
import { useHeaderProjects } from '../../../header/HeaderServices';
import { Menu } from '../../../parts/surfaces';
import { href } from '../../workspace/navigation';

export function ProjectChoice({ project, onHiddenFocus }: { project: string; onHiddenFocus?: () => void }) {
  const { projects } = useHeaderProjects(), navigate = useNavigate(), address = useAddress();
  const wrapperRef = useRef<HTMLDivElement>(null);
  const hadFocusRef = useRef(false);
  const empty = projects.length === 0;
  useEffect(() => {
    if (empty && hadFocusRef.current) {
      hadFocusRef.current = false;
      onHiddenFocus?.();
    }
  }, [empty, onHiddenFocus]);
  if (empty) return null;
  const name = projects.find(item => item.id === project)?.name ?? project;
  const items = projects.map(item => ({ id: item.id, label: item.name, isDisabled: !!item.error, description: item.error }));
  return <div ref={wrapperRef} className="chat-project-choice"
    onFocusCapture={() => { hadFocusRef.current = true; }}
    onBlurCapture={event => {
      const next = event.relatedTarget as Node | null;
      if (!wrapperRef.current?.contains(next) && !(next instanceof Element && next.closest('[role="menu"]'))) {
        hadFocusRef.current = false;
      }
    }}>
    <Menu label={t('프로젝트 선택')} selectionMode="single" selectedKeys={[project]} items={items}
      onAction={key => {
        hadFocusRef.current = false;
        navigate(href({ kind: 'new', project: String(key) }, address.project));
      }}
      trigger={<Pressable>
        <Button variant="ghost" size="sm" icon={<Folder size={16} />} className="chat-project-trigger"
          label={`${t('프로젝트 선택')} · ${name}`} tooltip={name || undefined}>
          {name || t('프로젝트 선택')}
        </Button>
      </Pressable>} />
  </div>;
}
