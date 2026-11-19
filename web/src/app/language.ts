export type LanguageModule = {
  langCode: string;
  languages: readonly { code: string; name: string }[];
  t: (id: string, ...args: unknown[]) => string;
};

export let langCode = 'ko';
export let languages: LanguageModule['languages'] = [];
export let t: LanguageModule['t'] = id => id;

export function applyLanguage(language: LanguageModule, doc: Document = document) {
  ({ langCode, languages, t } = language);
  doc.documentElement.lang = langCode;
  doc.title = `Theora · ${t('로컬 콘솔')}`;
}

export async function loadLanguage() {
  const address = '/static/lang.js';
  const language: LanguageModule = await import(/* @vite-ignore */ address);
  applyLanguage(language);
}
