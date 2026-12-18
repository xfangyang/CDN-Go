import { describe, expect, it } from 'vitest';

import {
  allWafModules,
  emptySiteForm,
  emptySiteWAFForm,
  formatWAFAllow,
  formToSite,
  formToSiteWAF,
  parseWAFAllow,
  SiteFormError,
  siteToForm,
  siteUpdatePaths,
  SiteWAFFormError,
  siteWAFToForm,
} from './index';

// M7-10 / §9.14: the WAF tab of a site.
describe('site WAF tab', () => {
  it('sends nothing for an untouched tab, so the server clears it', () => {
    expect(formToSiteWAF(emptySiteWAFForm())).toBeUndefined();
  });

  it('sends the switch, only the modules that are not protect, libraries in order and the ban', () => {
    const form = {
      ...emptySiteWAFForm(),
      wafAutoBanEnabled: true,
      wafAutoBanThreshold: '30',
      wafEnabled: true,
      wafLibraryIds: ['9', '3'],
      wafModules: {
        ...allWafModules('protect'),
        sqli: 'observe',
        ssti: 'disabled',
      },
    } as ReturnType<typeof emptySiteWAFForm>;
    expect(formToSiteWAF(form)).toMatchObject({
      allow: [],
      autoBanEnabled: true,
      autoBanSeconds: 600,
      autoBanThreshold: 30,
      autoBanWindowSeconds: 60,
      enabled: true,
      libraryIds: ['9', '3'],
      modules: { sqli: 'observe', ssti: 'disabled' },
    });
  });

  it('refuses an automatic ban outside its range, naming the field', () => {
    const form = {
      ...emptySiteWAFForm(),
      wafAutoBanEnabled: true,
      wafAutoBanWindow: '5',
    };
    expect(() => formToSiteWAF(form)).toThrow(SiteWAFFormError);
    try {
      formToSiteWAF(form);
    } catch (error) {
      expect((error as SiteWAFFormError).field).toBe('wafAutoBanWindow');
    }
  });

  it('reads allow rules as text and writes them back', () => {
    const text = [
      '# office',
      'ip in_cidr 203.0.113.0/24 198.51.100.7',
      'path prefix "/api/" && method eq POST',
      'header:User-Agent|lower contains "my bot" || cookie:sid exists',
    ].join('\n');
    const rules = parseWAFAllow(text);
    expect(rules).toHaveLength(3);
    expect(rules[0]).toMatchObject({
      action: 'pass',
      matcherGroups: [
        {
          matcher: [
            {
              field: 'ip',
              key: '',
              op: 'in_cidr',
              transform: [],
              value: ['203.0.113.0/24', '198.51.100.7'],
            },
          ],
        },
      ],
    });
    expect(rules[2]?.matcherGroups).toHaveLength(2);
    expect(rules[2]?.matcherGroups?.[0]?.matcher?.[0]).toEqual({
      field: 'header',
      key: 'User-Agent',
      op: 'contains',
      transform: ['lower'],
      value: ['my bot'],
    });
    // Quotes come back only where a value needs them.
    expect(formatWAFAllow(rules)).toBe(
      [
        'ip in_cidr 203.0.113.0/24 198.51.100.7',
        'path prefix /api/ && method eq POST',
        'header:User-Agent|lower contains "my bot" || cookie:sid exists',
      ].join('\n'),
    );
  });

  it('reports the line of a mistake in the allow rules', () => {
    for (const bad of [
      'ip in_cidr',
      'header contains x',
      'path exists x',
      'path prefix "unterminated',
      'PATH eq x',
    ]) {
      try {
        parseWAFAllow(`# ok\n${bad}`);
        expect.unreachable(bad);
      } catch (error) {
        expect(error).toBeInstanceOf(SiteWAFFormError);
        expect((error as SiteWAFFormError).line).toBe(2);
      }
    }
  });

  it('round-trips through the site form and is part of every update', () => {
    const form = {
      ...emptySiteForm(),
      domains: 'a.example.test',
      origins: '192.0.2.1',
      userPackageId: '1',
      wafAllow: 'ip eq 203.0.113.9',
      wafEnabled: true,
      wafLibraryIds: ['4'],
    };
    const site = formToSite(form);
    expect(site.waf).toMatchObject({ enabled: true, libraryIds: ['4'] });
    const back = siteToForm({ ...site, id: '7', revision: '1' });
    expect(back.wafEnabled).toBe(true);
    expect(back.wafAllow).toBe('ip eq 203.0.113.9');
    expect(back.wafModules.sqli).toBe('protect');
    expect(siteUpdatePaths(site, site)).toContain('waf');
    expect(() => formToSite({ ...form, wafAllow: 'nope' })).toThrow(
      SiteFormError,
    );
    expect(siteWAFToForm(undefined)).toEqual(emptySiteWAFForm());
  });
});
