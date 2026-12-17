import { describe, expect, it } from 'vitest';

import {
  emptySiteForm,
  formatCCExceptions,
  formToSite,
  formToSiteCC,
  parseCCExceptions,
  SiteCCFormError,
  SiteFormError,
  siteToForm,
  siteUpdatePaths,
} from './index';

// M7-05 / §9.12: the CC tab as text.
describe('cC exceptions as text', () => {
  it('reads actions, header keys, quoted values and several conditions', () => {
    const items = parseCCExceptions(
      [
        '# comment',
        'ALLOW uri_path prefix /api/ /v2/',
        'SHIELD5 uri_path prefix "/login" && header:X-Token not_exists',
        'BLOCK ua regex "bot (a|b)" && method eq POST',
      ].join('\n'),
    );
    expect(items).toHaveLength(3);
    expect(items[0]).toMatchObject({
      action: 'ALLOW',
      conditions: [
        { field: 'uri_path', op: 'prefix', values: ['/api/', '/v2/'] },
      ],
    });
    expect(items[1]?.conditions?.[1]).toEqual({
      field: 'header',
      key: 'X-Token',
      op: 'not_exists',
      values: [],
    });
    expect(items[2]?.conditions?.[0]?.values).toEqual(['bot (a|b)']);
  });

  it('writes back what it read', () => {
    const text = [
      'ALLOW uri_path prefix /api/ /v2/',
      'SHIELD5 uri_path prefix /login && header:X-Token not_exists',
      'BLOCK ua regex "bot (a|b)" && method eq POST',
    ].join('\n');
    expect(formatCCExceptions(parseCCExceptions(text))).toBe(text);
  });

  it.each([
    ['LOG uri_path prefix /x', 1],
    ['ALLOW uri_path nope /x', 1],
    ['ALLOW uri_path prefix', 1],
    ['ALLOW uri_path exists /x', 1],
    ['ALLOW', 1],
    ['ALLOW header: exists', 1],
    ['ALLOW uri_path prefix "broken', 1],
    ['ALLOW uri_path prefix /a\nBLOCK && uri_path eq /b', 2],
  ])('names the line of a mistake: %s', (text, line) => {
    try {
      parseCCExceptions(text);
      expect.unreachable();
    } catch (error) {
      expect(error).toBeInstanceOf(SiteCCFormError);
      expect((error as SiteCCFormError).line).toBe(line);
    }
  });
});

describe('the tab in the site form', () => {
  const filled = () => ({
    ...emptySiteForm(),
    ccBanSeconds: '900',
    ccBlacklist: '198.51.100.7\n# comment\n192.0.2.0/24',
    ccBlockMode: 'DROP' as const,
    ccCookieDomain: 'Example.com',
    ccCrawler: 'ALLOW' as const,
    ccExceptions: 'ALLOW uri_path prefix /api/',
    ccGroupId: '5',
    ccSwitchEnabled: true,
    ccSwitchGroupId: '9',
    ccSwitchQps: '300',
    ccWhitelist: '203.0.113.0/24',
    ccWhitelistSeconds: '3600',
    domains: 'www.example.com',
    origins: '192.0.2.10',
  });

  it('sends nothing without a rule group', () => {
    expect(formToSiteCC({ ...filled(), ccGroupId: '' })).toBeUndefined();
  });

  it('turns the tab into the request and back into the form', () => {
    const site = formToSite(filled());
    expect(site.cc).toMatchObject({
      banSeconds: 900,
      blacklist: ['198.51.100.7', '192.0.2.0/24'],
      cookieDomain: 'example.com',
      groupId: '5',
      switchEnabled: true,
      switchGroupId: '9',
      switchQps: 300,
      whitelistSeconds: 3600,
    });
    const back = siteToForm({ ...site, aclId: '12' });
    expect(back.ccGroupId).toBe('5');
    expect(back.ccBlacklist).toBe('198.51.100.7\n192.0.2.0/24');
    expect(back.ccExceptions).toBe('ALLOW uri_path prefix /api/');
    expect(back.aclId).toBe('12');
  });

  it.each([
    ['ccBanSeconds', '0x'],
    ['ccBanSeconds', '3000000'],
    ['ccWhitelistSeconds', '599'],
    ['ccSwitchQps', '0'],
    ['ccSwitchGroupId', ''],
  ])('refuses %s = %s', (field, value) => {
    expect(() => formToSite({ ...filled(), [field]: value })).toThrow(
      SiteFormError,
    );
  });

  it('clears the ACL of a site that had one, and always sends both tabs', () => {
    const previous = formToSite({ ...filled(), aclId: '12' });
    previous.aclId = '12';
    const cleared = formToSite({ ...filled(), aclId: '' }, previous);
    expect(cleared.aclId).toBe('0');
    expect(formToSite({ ...filled(), aclId: '' }).aclId).toBeUndefined();
    expect(siteUpdatePaths(cleared, previous)).toEqual(
      expect.arrayContaining(['aclId', 'cc']),
    );
  });
});
