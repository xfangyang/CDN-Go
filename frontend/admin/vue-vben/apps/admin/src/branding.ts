import { watchEffect } from 'vue';

import {
  applyFavicon,
  branding,
  brandName,
  setBranding,
} from '@vben/common-ui/auth';
import { preferences, updatePreferences } from '@vben/preferences';

import { cdnApiClient } from '#/api/cdn-client';

export async function loadBranding() {
  try {
    setBranding(await cdnApiClient.brandingService.GetBranding({}));
  } catch (error) {
    // 读不到就用默认名称和图标，不影响进入系统。
    console.warn('[Branding]', error);
  }
}

export function watchBranding() {
  const builtInLogo = `${import.meta.env.BASE_URL}logo.svg`;
  watchEffect(() => {
    const name = brandName(preferences.app.locale);
    const logo = branding.logo || builtInLogo;
    updatePreferences({
      app: { name },
      copyright: { companyName: name },
      logo: { source: logo },
    });
    applyFavicon(logo);
  });
}
