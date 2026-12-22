// 浅色 / 深色切换：记住用户的选择；没选过时沿用框架默认（深色）。
// Light/dark switch. The choice is stored under its own key so it survives version
// upgrades; without a stored choice the framework default (dark) stays in charge.
import { updatePreferences } from '@vben/preferences';

export type PortalTheme = 'dark' | 'light';

export const THEME_STORAGE_KEY = 'cdn-user-theme';

export function savedTheme(): PortalTheme | undefined {
  try {
    const value = window.localStorage.getItem(THEME_STORAGE_KEY);
    return value === 'dark' || value === 'light' ? value : undefined;
  } catch (error) {
    console.warn('[PortalTheme]', error);
    return undefined;
  }
}

function applySavedTheme() {
  const mode = savedTheme();
  if (mode) updatePreferences({ theme: { mode } });
}

/** Call once, after the preferences are initialized. */
export function restoreTheme() {
  applySavedTheme();
  // The framework follows the operating system when it changes; an explicit choice
  // wins. Registered after the framework's listener, so this one runs last.
  window
    .matchMedia('(prefers-color-scheme: dark)')
    .addEventListener('change', applySavedTheme);
}

export function setTheme(mode: PortalTheme) {
  try {
    window.localStorage.setItem(THEME_STORAGE_KEY, mode);
  } catch (error) {
    console.warn('[PortalTheme]', error);
  }
  updatePreferences({ theme: { mode } });
}
