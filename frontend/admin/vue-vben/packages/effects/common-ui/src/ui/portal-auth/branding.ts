// 产品名称与 Logo：主控后台「系统设置 → 站点」里配置，未配置时用这里的默认值。
// The product name and logo come from the master's site settings; these are the defaults.
import { reactive } from 'vue';

export const DEFAULT_BRAND = '羽驿';
const DEFAULT_BRAND_ENGLISH = 'Yuyi';

export const branding = reactive({ logo: '', name: '' });

export function setBranding(value: { logo?: string; name?: string }) {
  branding.logo = value.logo ?? '';
  branding.name = value.name?.trim() ?? '';
}

export function brandName(locale: string): string {
  if (branding.name && branding.name !== DEFAULT_BRAND) return branding.name;
  return locale.startsWith('en') ? DEFAULT_BRAND_ENGLISH : DEFAULT_BRAND;
}

/** 浏览器标签图标跟着 Logo 走。/ Keep the tab icon in step with the logo. */
export function applyFavicon(logo: string) {
  if (!logo) return;
  let link = document.querySelector<HTMLLinkElement>('link[rel~="icon"]');
  if (!link) {
    link = document.createElement('link');
    link.rel = 'icon';
    document.head.append(link);
  }
  link.removeAttribute('type');
  link.href = logo;
}
