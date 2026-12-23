import type { App } from 'vue';
import { computed } from 'vue';

import {
  $t,
  $te,
  setupI18n as coreSetup,
  loadLocaleMessages,
  loadLocalesMapFromDir,
} from '@vben/locales';
import { preferences, updatePreferences } from '@vben/preferences';

import enUS from 'ant-design-vue/es/locale/en_US';
import zhCN from 'ant-design-vue/es/locale/zh_CN';

const localesMap = loadLocalesMapFromDir(
  /\.\/langs\/([^/]+)\/(.*)\.json$/,
  import.meta.glob('./langs/**/*.json'),
);

const antdLocale = computed(() =>
  preferences.app.locale === 'en-US' ? enUS : zhCN,
);

async function setupI18n(app: App) {
  await coreSetup(app, {
    defaultLocale: preferences.app.locale,
    loadMessages: async (lang) => {
      const messages = await localesMap[lang]?.();
      return messages?.default;
    },
    missingWarn: !import.meta.env.PROD,
  });
}

async function toggleLocale() {
  const locale = preferences.app.locale === 'zh-CN' ? 'en-US' : 'zh-CN';
  try {
    await loadLocaleMessages(locale);
    updatePreferences({ app: { locale } });
  } catch (error) {
    console.error('[PortalLocale]', error);
    throw error;
  }
}

export { $t, $te, antdLocale, setupI18n, toggleLocale };
