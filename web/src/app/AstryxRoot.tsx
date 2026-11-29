import { useEffect, useMemo, useState, useSyncExternalStore } from 'react';
import type { ReactNode } from 'react';
import { InternationalizationProvider } from '@astryxdesign/core/i18n';
import { Theme } from '@astryxdesign/core/theme';
import { neutralTheme } from '@astryxdesign/theme-neutral/built';
import { langCode } from './language';
import { subscribeThemeScheme, themeScheme } from './theme';

export type AstryxLocale = 'en' | 'ja-JP' | 'ko-KR' | 'zh-CN' | 'zh-TW';
export type AstryxMessages = Readonly<Record<string, string>>;
export type AstryxLocaleLoader = (locale: Exclude<AstryxLocale, 'en'>) => Promise<AstryxMessages>;

export function astryxLocale(code: string): AstryxLocale {
  switch (code) {
    case 'ja': return 'ja-JP';
    case 'ko': return 'ko-KR';
    case 'zh-Hans': return 'zh-CN';
    case 'zh-Hant': return 'zh-TW';
    default: return 'en';
  }
}

export async function loadAstryxMessages(locale: Exclude<AstryxLocale, 'en'>): Promise<AstryxMessages> {
  switch (locale) {
    case 'ja-JP': return (await import('@astryxdesign/core/locales/ja-JP.generated.js')).default;
    case 'ko-KR': return (await import('@astryxdesign/core/locales/ko-KR.generated.js')).default;
    case 'zh-CN': return (await import('@astryxdesign/core/locales/zh-CN.generated.js')).default;
    case 'zh-TW': return (await import('@astryxdesign/core/locales/zh-TW.generated.js')).default;
  }
}

export function AstryxRoot({
  children,
  loadMessages = loadAstryxMessages,
}: {
  children: ReactNode;
  loadMessages?: AstryxLocaleLoader;
}) {
  const mode = useSyncExternalStore(subscribeThemeScheme, themeScheme);
  const locale = astryxLocale(langCode);
  const [loaded, setLoaded] = useState<{ locale: AstryxLocale; catalog: AstryxMessages } | null>(null);

  useEffect(() => {
    if (locale === 'en') return;
    let cancelled = false;
    loadMessages(locale).then(
      catalog => { if (!cancelled) setLoaded({ locale, catalog }); },
      () => { /* Keep Astryx default (en) messages when locale loading fails. */ },
    );
    return () => { cancelled = true; };
  }, [locale, loadMessages]);

  const messages = useMemo(
    () => (loaded && loaded.locale === locale ? { [locale]: loaded.catalog } : undefined),
    [loaded, locale],
  );

  return (
    <InternationalizationProvider locale={locale} messages={messages}>
      <Theme theme={neutralTheme} mode={mode}>{children}</Theme>
    </InternationalizationProvider>
  );
}
