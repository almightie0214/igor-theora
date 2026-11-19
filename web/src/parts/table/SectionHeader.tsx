import type { ReactNode } from 'react';
import { Heading } from 'react-aria-components';
import './table.css';

export function SectionHeader({ id, title, description, actions, level = 2 }: {
  id?: string; title: ReactNode; description?: ReactNode; actions?: ReactNode; level?: 2 | 3 | 4;
}) {
  return <header className="table-section-header">
    <div className="table-section-title">
      <Heading id={id} level={level}>{title}</Heading>
      {actions && <div className="table-group-actions">{actions}</div>}
    </div>
    {description && <p className="table-section-description">{description}</p>}
  </header>;
}
