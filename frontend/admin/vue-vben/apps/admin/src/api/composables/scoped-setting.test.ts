import { describe, expect, it, vi } from 'vitest';

import {
  parseSettingInput,
  settingPatch,
  settingPreview,
  settingValue,
} from './scoped-setting';

vi.mock('#/api/cdn-client', () => ({ cdnApiClient: {} }));
describe('m3-09 / R-CFG-01 scoped input', () => {
  it('retains false, zero, explicit empty and nested leaves', () => {
    for (const value of [false, 0, ''])
      expect(
        settingValue(
          settingPatch('stream.proxy_timeout', value),
          'stream.proxy_timeout',
        ),
      ).toBe(value);
    expect(settingValue({}, 'absent')).toBeUndefined();
  });
  it('parses the worker and port controls without accepting instructions', () => {
    expect(
      parseSettingInput({ path: 'x', kind: 'worker', default: 'auto' }, 'auto'),
    ).toBe('auto');
    expect(
      parseSettingInput({ path: 'x', kind: 'worker', default: 'auto' }, '2'),
    ).toBe(2);
    expect(() =>
      parseSettingInput(
        { path: 'x', kind: 'worker', default: 'auto' },
        '2;bad',
      ),
    ).toThrow();
    expect(
      parseSettingInput(
        { path: 'x', kind: 'ranges', default: [] },
        '80,100-200',
      ),
    ).toEqual([80, '100-200']);
    expect(
      parseSettingInput({ path: 'x', kind: 'ranges', default: [] }, ''),
    ).toEqual([]);
    expect(() =>
      parseSettingInput({ path: 'x', kind: 'ports', default: [] }, '100-200'),
    ).toThrow();
  });
  it('restricts preview network access, while the frame separately denies scripts', () => {
    expect(settingPreview('<script>parent.bad=true</script>')).toContain(
      "default-src 'none'",
    );
  });
});
