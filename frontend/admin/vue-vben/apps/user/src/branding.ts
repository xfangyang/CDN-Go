import { watchEffect } from 'vue';

import {
  applyFavicon,
  branding,
  brandName,
  setBranding,
} from '@vben/common-ui/auth';
import { preferences, updatePreferences } from '@vben/preferences';

import { userApi } from '#/api/client';
import { $t } from '#/locales';

export async function loadBranding() {
  try {
    setBranding(await userApi.brandingService.GetBranding({}));
  } catch (error) {
    // 读不到就用默认名称和图标，不影响进入系统。
    console.warn('[Branding]', error);
  }
}

export function watchBranding() {
  watchEffect(() => {
    const name = brandName(preferences.app.locale);
    updatePreferences({ app: { name }, copyright: { companyName: name } });
    document.title = $t('portal.brand', { name });
    applyFavicon(branding.logo);
  });
}
