import { $t } from '#/locales';

// 后端预置参数的英文名（pkg/constants DefaultConfigs）与界面文案的对应。
const BUILT_IN: Record<string, [string, string]> = {
  'sys.password.historyCount': [
    'Password history retention count (0 disables history check)',
    'historyCount',
  ],
  'sys.password.maxAgeDays': [
    'Password maximum age in days (0 disables expiry)',
    'maxAgeDays',
  ],
  'sys.password.minLen': ['Password minimum length', 'minLen'],
};

/** 只替换没改过名的内置参数。 / Translate only untouched built-in names. */
export function builtInConfigName(key?: string, name?: string) {
  const entry = BUILT_IN[key ?? ''];
  return entry && entry[0] === name
    ? $t(`page.config.builtInName.${entry[1]}`)
    : (name ?? '');
}
