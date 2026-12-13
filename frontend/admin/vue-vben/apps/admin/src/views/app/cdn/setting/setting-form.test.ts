import { describe, expect, it } from 'vitest';

import {
  changedSystemValues,
  secretSections,
  systemFormValues,
  systemSectionKeys,
} from './setting-form';

describe('m2-04 setting fields', () => {
  it('m2-08 U-029 only submits editable site fields even when readonly domains are tampered', () => {
    expect(
      changedSystemValues(
        'site',
        {
          adminDomain: 'tampered.cdn.test',
          userDomain: 'tampered-user.cdn.test',
          name: 'TEST ONLY new site name',
          timeZone: 'Asia/Shanghai',
        },
        {
          adminDomain: 'admin.cdn.test',
          userDomain: 'user.cdn.test',
          name: 'TEST ONLY old site name',
          timeZone: 'UTC',
        },
      ),
    ).toEqual({ name: 'TEST ONLY new site name', timeZone: 'Asia/Shanghai' });
  });
  it('only submits dirty approved fields and excludes returned secret metadata', () => {
    expect(
      changedSystemValues(
        'site',
        {
          name: 'new',
          logo: '/logo.svg',
          hasSecret: true,
          secret: 'test-only',
        },
        { name: 'old', logo: '/logo.svg' },
      ),
    ).toEqual({ name: 'new' });
    expect(
      changedSystemValues('retention', { accessLogDays: null }, {}),
    ).toEqual({});
    expect(
      systemFormValues('sms', { provider: 'test-only', hasSecret: true }),
    ).toMatchObject({ provider: 'test-only', secret: '' });
  });
  it('round-trips all six notification template groups', () => {
    const original = {
      templates: {
        PACKAGE_EXPIRY: {
          subject: 'test-only',
          content: 'test-only-body',
          smsTemplateId: 'test-only-template',
        },
      },
    };
    const values = systemFormValues('notification', original);
    expect(values.PACKAGE_EXPIRY_subject).toBe('test-only');
    const changed = changedSystemValues('notification', values, {}) as {
      templates: Record<string, unknown>;
    };
    expect(Object.keys(changed.templates)).toHaveLength(6);
    expect(changed.templates.PACKAGE_EXPIRY).toEqual(
      original.templates.PACKAGE_EXPIRY,
    );
  });
});

// M6-06 §13: the ACME section edits the contact and EAB key ID; the HMAC key is write-only.
describe('acme section', () => {
  it('lists the ACME keys and stores the EAB HMAC as its secret', () => {
    expect(systemSectionKeys.acme).toEqual(['email', 'zerosslEabKid']);
    expect(secretSections.has('acme')).toBe(true);
    expect(
      systemFormValues('acme', { email: 'ops@example.test', hasSecret: true }),
    ).toMatchObject({ email: 'ops@example.test', secret: '' });
  });
});
