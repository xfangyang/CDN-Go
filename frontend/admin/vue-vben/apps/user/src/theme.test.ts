// @vitest-environment happy-dom
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { restoreTheme, setTheme, THEME_STORAGE_KEY } from './theme';

const { updatePreferences } = vi.hoisted(() => ({
  updatePreferences: vi.fn(),
}));
vi.mock('@vben/preferences', () => ({ updatePreferences }));

const mode = (value: string) => ({ theme: { mode: value } });

describe('portal light/dark switch', () => {
  let systemChanged: () => void = () => {};

  beforeEach(() => {
    updatePreferences.mockClear();
    window.localStorage.clear();
    vi.spyOn(window, 'matchMedia').mockReturnValue({
      addEventListener: (_: string, listener: () => void) => {
        systemChanged = listener;
      },
    } as unknown as MediaQueryList);
  });

  it('keeps the default when the user never chose', () => {
    restoreTheme();
    systemChanged();
    expect(updatePreferences).not.toHaveBeenCalled();
  });

  it('applies and remembers the choice', () => {
    setTheme('light');
    expect(updatePreferences).toHaveBeenLastCalledWith(mode('light'));
    expect(window.localStorage.getItem(THEME_STORAGE_KEY)).toBe('light');

    updatePreferences.mockClear();
    restoreTheme();
    expect(updatePreferences).toHaveBeenLastCalledWith(mode('light'));
  });

  it('keeps the choice when the operating system theme changes', () => {
    setTheme('light');
    restoreTheme();
    updatePreferences.mockClear();
    systemChanged();
    expect(updatePreferences).toHaveBeenCalledWith(mode('light'));
  });
});
