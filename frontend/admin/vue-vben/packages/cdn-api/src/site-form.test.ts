import { describe, expect, it } from 'vitest';

import {
  emptySiteForm,
  formatTTL,
  formToSite,
  parseTTL,
  SiteFormError,
  siteToForm,
  siteUpdatePaths,
} from './site-form';

const form = (values: Partial<ReturnType<typeof emptySiteForm>>) => ({
  ...emptySiteForm(),
  domains: 'www.example.test',
  origins: '192.0.2.10:80',
  ...values,
});

function formError(fn: () => unknown) {
  try {
    fn();
  } catch (error) {
    if (error instanceof SiteFormError) return [error.field, error.line];
    throw error;
  }
  return undefined;
}

describe('site form (M6-slice S7)', () => {
  it('parses and formats TTL units (R-SITE-06)', () => {
    expect(parseTTL('3600')).toBe(3600);
    expect(parseTTL('10m')).toBe(600);
    expect(parseTTL('2H')).toBe(7200);
    expect(parseTTL('7d')).toBe(604_800);
    expect(parseTTL('1w')).toBe(0);
    expect(parseTTL('')).toBe(0);
    expect(formatTTL(604_800)).toBe('7d');
    expect(formatTTL(90)).toBe('90');
    expect(formatTTL(120)).toBe('2m');
  });

  it('builds origin pools with weight and role (R-SITE-05)', () => {
    const site = formToSite(
      form({ origins: '192.0.2.10:80 5\n# comment\n192.0.2.11:80 backup' }),
    );
    expect(site.origin?.servers).toEqual([
      { address: '192.0.2.10:80', role: 'SITE_ORIGIN_ROLE_ONLINE', weight: 5 },
      { address: '192.0.2.11:80', role: 'SITE_ORIGIN_ROLE_BACKUP', weight: 1 },
    ]);
    expect(formError(() => formToSite(form({ origins: '' })))).toEqual([
      'origins',
      0,
    ]);
    expect(
      formError(() => formToSite(form({ origins: 'a:80\nb:80 heavy' }))),
    ).toEqual(['origins', 2]);
    expect(formError(() => formToSite(form({ origins: 'a:80 101' })))).toEqual([
      'origins',
      1,
    ]);
  });

  it('parses cache rules and rejects malformed lines (R-SITE-06)', () => {
    const site = formToSite(
      form({ cacheRules: 'suffix .jpg 7d ignore-query\nHOME 60' }),
    );
    expect(site.cacheRules).toEqual([
      {
        bypass: [],
        ignoreQuery: true,
        scope: 'SITE_CACHE_SCOPE_SUFFIX',
        ttlSeconds: 604_800,
        value: '.jpg',
      },
      {
        bypass: [],
        ignoreQuery: false,
        scope: 'SITE_CACHE_SCOPE_HOME',
        ttlSeconds: 60,
        value: '',
      },
    ]);
    expect(formError(() => formToSite(form({ cacheRules: 'DIR 1h' })))).toEqual(
      ['cacheRules', 1],
    );
    expect(
      formError(() => formToSite(form({ cacheRules: 'ALL 1h\nNOPE 1h' }))),
    ).toEqual(['cacheRules', 2]);
    expect(
      formError(() => formToSite(form({ cacheRules: 'ALL /x 1h' }))),
    ).toEqual(['cacheRules', 1]);
    expect(
      formError(() => formToSite(form({ cacheRules: 'SUFFIX .jpg .png 1h' }))),
    ).toEqual(['cacheRules', 1]);
  });

  it('keeps bypass conditions on unchanged cache lines (R-SITE-06)', () => {
    const previous = formToSite(form({ cacheRules: 'DIR /static 1d' }));
    const [rule] = previous.cacheRules ?? [];
    if (!rule) throw new Error('missing rule');
    rule.bypass = [
      {
        field: 'SITE_CACHE_BYPASS_FIELD_ARG',
        name: 'nocache',
        pattern: '1',
      },
    ];
    const values = siteToForm(previous);
    expect(values.cacheRules).toBe('DIR /static 1d');
    expect(formToSite(values, previous).cacheRules).toEqual(
      previous.cacheRules,
    );
  });

  it('round-trips a site and only sends domains when they change', () => {
    const site = formToSite(
      form({
        certificateId: '42',
        domains: 'a.example.test b.example.test',
        forceHttps: true,
        httpsEnabled: true,
        httpsPorts: '443 8443',
        origins: '192.0.2.10:80 3',
        redirectPort: '8443',
      }),
    );
    expect(site.httpsPorts).toEqual([443, 8443]);
    expect(site.https).toEqual({
      forceHttps: true,
      hsts: false,
      http2: true,
      redirectPort: 8443,
    });
    const values = siteToForm(site);
    expect(values.domains).toBe('a.example.test\nb.example.test');
    expect(values.origins).toBe('192.0.2.10:80 3');
    expect(values.redirectPort).toBe('8443');
    expect(formToSite(values, site).origin).toEqual(site.origin);
    expect(siteUpdatePaths(site, site)).not.toContain('domains');
    expect(
      siteUpdatePaths({ ...site, domains: ['c.example.test'] }, site),
    ).toContain('domains');
  });

  it('rejects bad ports and empty domains (R-SITE-03)', () => {
    expect(formError(() => formToSite(form({ domains: ' ' })))).toEqual([
      'domains',
      0,
    ]);
    expect(
      formError(() => formToSite(form({ httpPorts: '80 70000' }))),
    ).toEqual(['httpPorts', 0]);
    expect(
      formToSite(form({ httpEnabled: false, httpPorts: 'x' })).httpPorts,
    ).toEqual([]);
  });
});
