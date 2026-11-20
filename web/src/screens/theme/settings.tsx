import { t } from '../../app/language';
import type { SettingsSection } from '../settings/contract';
import { ThemeList } from './ThemeList';
import { ThemeEditor } from './ThemeEditor';
import { useThemes } from './ThemeServices';

export function ThemeSettings() {
  const { selected } = useThemes();
  return <section className="settings-section theme-settings"><h2>{t('테마')}</h2>
    <ThemeList /><ThemeEditor key={selected.id} current={selected} />
  </section>;
}
export default { id: 'theme', tab: 'theme', order: 10, needsServerSettings: false, Component: ThemeSettings } satisfies SettingsSection;
