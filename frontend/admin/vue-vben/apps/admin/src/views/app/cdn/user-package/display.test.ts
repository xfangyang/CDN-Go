import { describe, expect, it, vi } from 'vitest';

import { snapshotFields, snapshotValue } from './display';

vi.mock('#/locales', () => ({ $t: (key: string) => key }));

describe('m5-11 website limit in the sold snapshot', () => {
  it('shows unlimited for legacy and zero values and offers explicit sync', () => {
    expect(snapshotFields).toContain('websiteLimit');
    expect(snapshotValue({}, 'websiteLimit')).toBe('packages.unlimited');
    expect(snapshotValue({ websiteLimit: 0 }, 'websiteLimit')).toBe(
      'packages.unlimited',
    );
    expect(snapshotValue({ websiteLimit: 6 }, 'websiteLimit')).toBe(6);
  });

  it('keeps absent counters and features distinct', () => {
    expect(snapshotValue({}, 'certLimit')).toBe('0');
    expect(snapshotValue({}, 'customCcAllowed')).toBe('cdn.disabled');
    expect(snapshotValue({ customCcAllowed: true }, 'customCcAllowed')).toBe(
      'packages.enabled',
    );
  });
});
