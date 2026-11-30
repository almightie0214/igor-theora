import { langCode } from '../app/language';

export function selectLanguage(
  reload: { leave: (request?: { language?: string }) => Promise<void> },
  code: string,
) {
  if (code !== langCode) void reload.leave({ language: code });
}
