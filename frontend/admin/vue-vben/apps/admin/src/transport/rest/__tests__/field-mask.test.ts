import { describe, expect, it } from 'vitest';

import { makeUpdateMask } from '../utils';

describe('m2-02 CDN partial update contract', () => {
  it('preserves GoWind masks while CDN masks omit the read-only identity', () => {
    expect(makeUpdateMask(['nickname'])).toBe('nickname,id');
    expect(makeUpdateMask(['email', 'userGroupId'], false)).toBe(
      'email,userGroupId',
    );
    expect(makeUpdateMask(['host', 'tlsMode', 'password'], false)).toBe(
      'host,tlsMode,password',
    );
    expect(makeUpdateMask(['enabled'], false)).toBe('enabled');
  });
});
