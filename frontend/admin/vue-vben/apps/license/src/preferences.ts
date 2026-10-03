import { defineOverridesPreferences } from '@vben/preferences';

export const overridesPreferences = defineOverridesPreferences({
  app: { name: import.meta.env.VITE_APP_TITLE },
  copyright: { companyName: 'CDN-Go', companySiteLink: '' },
});
