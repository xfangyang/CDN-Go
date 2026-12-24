import type { cdnservicev1_Site as Site } from './generated/user/cdn/user/service/v1/index';

import { describe, expect, it } from 'vitest';

import {
  applySiteTemplate,
  emptySiteForm,
  formatCacheRule,
  formatTTL,
  formToSite,
  formToSiteBatch,
  formToSiteTemplate,
  parseTTL,
  SiteFormError,
  sitesToCsv,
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
      { address: '192.0.2.10', role: 'SITE_ORIGIN_ROLE_ONLINE', weight: 5 },
      { address: '192.0.2.11', role: 'SITE_ORIGIN_ROLE_BACKUP', weight: 1 },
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

  it('keeps the force and ignore-vary switches through a round trip (R-SITE-06)', () => {
    const line = 'SUFFIX .jpg 7d ignore-query force ignore-vary';
    const rule = formToSite(form({ cacheRules: line })).cacheRules?.[0];
    expect(rule).toMatchObject({
      force: true,
      ignoreQuery: true,
      ignoreVary: true,
    });
    expect(rule && formatCacheRule(rule)).toBe(line);
    expect(
      formToSite(form({ cacheRules: 'ALL 1h ignore-vary force' }))
        .cacheRules?.[0],
    ).toMatchObject({ force: true, ignoreQuery: false, ignoreVary: true });
  });

  it('keeps the slice switch through a round trip (R-SITE-06)', () => {
    const line = 'SUFFIX .mp4 1d force slice';
    const rule = formToSite(form({ cacheRules: line })).cacheRules?.[0];
    expect(rule).toMatchObject({ force: true, slice: true });
    expect(rule && formatCacheRule(rule)).toBe(line);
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
        origins: '192.0.2.10:8080 3',
        redirectPort: '8443',
      }),
    );
    expect(site.httpsPorts).toEqual([443, 8443]);
    expect(site.https).toEqual({
      forceHttps: true,
      hsts: false,
      http2: true,
      http3: false,
      ocspStapling: false,
      redirectPort: 8443,
      sslCiphers: '',
      sslMode: 'SITE_SSL_MODE_RECOMMENDED',
      sslProtocols: [],
    });
    const values = siteToForm(site);
    expect(values.domains).toBe('a.example.test\nb.example.test');
    expect(site.origin?.httpPort).toBe(8080);
    expect(values.origins).toBe('192.0.2.10:8080 3');
    expect(
      formError(() =>
        formToSite(form({ origins: '192.0.2.10:8080\n192.0.2.11:8081' })),
      ),
    ).toEqual(['origins', 2]);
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

  it('round-trips the advanced tab (M6-03 §9.9 高级设置)', () => {
    const site = formToSite(
      form({
        hotlinkAllowEmpty: false,
        hotlinkDomains: '*.partner.test\nshop.test',
        hotlinkMode: 'ALLOW',
        page404: '<p>missing</p>',
        redirects:
          '301 https://new.test keep-path host=old.test:8080 path=^/old/\n302 http://x.test/p',
        responseHeaders: 'X-Served-By: cdn-go',
        websocket: true,
      }),
    );
    expect(site.advanced).toEqual({
      errorPages: [{ code: '404', html: '<p>missing</p>' }],
      hotlink: {
        allowEmpty: false,
        domains: ['*.partner.test', 'shop.test'],
        mode: 'SITE_HOTLINK_MODE_ALLOW',
      },
      redirects: [
        {
          code: 301,
          host: 'old.test:8080',
          keepPath: true,
          pattern: '^/old/',
          target: 'https://new.test',
        },
        {
          code: 302,
          host: '',
          keepPath: false,
          pattern: '',
          target: 'http://x.test/p',
        },
      ],
      requestHeaders: [{ name: 'X-Real-IP', value: '$client_ip' }],
      responseHeaders: [{ name: 'X-Served-By', value: 'cdn-go' }],
      websocket: true,
    });
    const back = siteToForm(site);
    expect(back.redirects).toBe(
      '301 https://new.test keep-path host=old.test:8080 path=^/old/\n302 http://x.test/p',
    );
    expect(back.hotlinkMode).toBe('ALLOW');
    expect(back.requestHeaders).toBe('X-Real-IP: $client_ip');
    expect(back.page404).toBe('<p>missing</p>');
    expect(formToSite(form({})).advanced?.hotlink).toBeUndefined();
    expect(
      formError(() => formToSite(form({ redirects: '307 https://a.test' }))),
    ).toEqual(['redirects', 1]);
    expect(
      formError(() => formToSite(form({ redirects: '301 /relative' }))),
    ).toEqual(['redirects', 1]);
    expect(
      formError(() => formToSite(form({ responseHeaders: 'no colon' }))),
    ).toEqual(['responseHeaders', 1]);
    expect(siteUpdatePaths(site, site)).toContain('advanced');
  });
});

describe('site transfer options (M6-03 A3 §9.9)', () => {
  it('round-trips gzip, upload limit, CORS and access log', () => {
    const site = formToSite(
      form({
        corsCredentials: true,
        corsEnabled: true,
        corsHeaders: 'X-Token',
        corsMaxAge: '300',
        corsMethods: 'get put',
        corsOrigins: 'https://app.test',
        gzipEnabled: true,
        gzipTypes: 'Text/CSS application/json',
        logBodyLimitKib: '8',
        logRequestBody: true,
        uploadLimitMb: '100',
      }),
    );
    expect(site.advanced?.gzip).toEqual({
      types: ['text/css', 'application/json'],
    });
    expect(site.advanced?.uploadLimitMb).toBe(100);
    expect(site.advanced?.cors).toEqual({
      credentials: true,
      headers: ['X-Token'],
      maxAge: 300,
      methods: ['GET', 'PUT'],
      origins: ['https://app.test'],
    });
    expect(site.advanced?.accessLog).toEqual({
      requestBody: true,
      requestBodyLimitKib: 8,
      requestHeaders: false,
      responseHeaders: false,
    });
    const back = siteToForm(site);
    expect(back.gzipTypes).toBe('text/css application/json');
    expect(back.corsMethods).toBe('GET PUT');
    expect(back.uploadLimitMb).toBe('100');
    expect(back.logBodyLimitKib).toBe('8');
    const plain = formToSite(form({})).advanced;
    expect([plain?.gzip, plain?.cors, plain?.accessLog]).toEqual([
      undefined,
      undefined,
      undefined,
    ]);
    expect(
      formError(() => formToSite(form({ uploadLimitMb: '99999' }))),
    ).toEqual(['uploadLimitMb', 0]);
    expect(
      formError(() =>
        formToSite(form({ logBodyLimitKib: '65', logRequestBody: true })),
      ),
    ).toEqual(['logBodyLimitKib', 0]);
  });
});

describe('site origin health check (M6-03 A3 §9.9 健康检查)', () => {
  it('round-trips the probe and rejects bad codes', () => {
    const site = formToSite(
      form({
        healthEnabled: true,
        healthPath: '/ping',
        healthStatuses: '200 204',
      }),
    );
    expect(site.origin?.healthCheck).toEqual({
      host: '',
      path: '/ping',
      statuses: [200, 204],
    });
    const back = siteToForm(site);
    expect([back.healthEnabled, back.healthStatuses]).toEqual([
      true,
      '200 204',
    ]);
    expect(formToSite(form({})).origin?.healthCheck).toBeUndefined();
    expect(
      formError(() =>
        formToSite(form({ healthEnabled: true, healthStatuses: '700' })),
      ),
    ).toEqual(['healthStatuses', 0]);
  });
});

describe('site HTTP/3 (M6-03 A3 §9.9)', () => {
  it('sends HTTP/3 only with HTTPS on', () => {
    const on = formToSite(form({ http3: true, httpsEnabled: true }));
    expect(on.https?.http3).toBe(true);
    expect(siteToForm(on).http3).toBe(true);
    expect(formToSite(form({ http3: true })).https?.http3).toBe(false);
  });
});

describe('site origin tuning and SSL mode (M6-03 A3 §9.9)', () => {
  it('round-trips timeouts, keepalive and the custom TLS settings', () => {
    const site = formToSite(
      form({
        connectTimeout: '10',
        httpsEnabled: true,
        keepalive: true,
        loadMethod: 'SITE_LOAD_METHOD_LEAST_CONN',
        ocspStapling: true,
        originSslProtocols: 'TLSv1.2 TLSv1.3',
        readTimeout: '300',
        sslCiphers: 'ECDHE-RSA-AES128-GCM-SHA256',
        sslMode: 'SITE_SSL_MODE_CUSTOM',
        sslProtocols: 'TLSv1.2',
      }),
    );
    expect(site.origin?.connectTimeout).toBe(10);
    expect(site.origin?.readTimeout).toBe(300);
    expect(site.origin?.sslProtocols).toEqual(['TLSv1.2', 'TLSv1.3']);
    expect(site.https?.sslProtocols).toEqual(['TLSv1.2']);
    const back = siteToForm(site);
    expect([back.keepalive, back.readTimeout, back.sslMode]).toEqual([
      true,
      '300',
      'SITE_SSL_MODE_CUSTOM',
    ]);
    const plain = formToSite(form({}));
    expect(plain.https?.sslProtocols).toEqual([]);
    expect(plain.origin?.connectTimeout).toBe(0);
    expect(formError(() => formToSite(form({ connectTimeout: '90' })))).toEqual(
      ['connectTimeout', 0],
    );
  });
});

// R-SITE-02: a template round-trips through the form and only fills
// template fields of a new site.
describe('site defaults template', () => {
  it('builds a template without identity or origin servers', () => {
    const values = {
      ...emptySiteForm(),
      cacheRules: 'SUFFIX .png 1h',
      hsts: true,
      httpPorts: '80 8080',
      protocol: 'SITE_ORIGIN_PROTOCOL_HTTPS' as const,
    };
    const template = formToSiteTemplate(values);
    expect(template.domains).toBeUndefined();
    expect(template.origin?.servers).toEqual([]);
    expect(template.httpPorts).toEqual([80, 8080]);
    expect(template.https?.hsts).toBe(true);
    expect(template.cacheRules?.[0]?.ttlSeconds).toBe(3600);
  });

  it('keeps what identifies the site', () => {
    const typed = {
      ...emptySiteForm(),
      domains: 'a.test',
      origins: '192.0.2.10',
      userPackageId: '7',
    };
    const filled = applySiteTemplate(
      typed,
      formToSite(
        form({
          cacheRules: 'ALL 1m',
          domains: 'template.test',
          loadMethod: 'SITE_LOAD_METHOD_IP_HASH',
          origins: '192.0.2.99',
        }),
      ),
    );
    expect(filled.domains).toBe('a.test');
    expect(filled.origins).toBe('192.0.2.10');
    expect(filled.userPackageId).toBe('7');
    expect(filled.loadMethod).toBe('SITE_LOAD_METHOD_IP_HASH');
    expect(filled.cacheRules).toBe('ALL 1m');
  });
});

// M6-05 批量修改 and 导出.
describe('site batch update and export', () => {
  it('sends only the chosen sections', () => {
    const { data, paths } = formToSiteBatch(
      { ...emptySiteForm(), cacheRules: 'ALL 1h' },
      ['cache', 'listen'],
    );
    expect(paths).toEqual(['cacheRules', 'httpEnabled', 'httpPorts']);
    expect(data.cacheRules?.[0]?.ttlSeconds).toBe(3600);
    expect(() => formToSiteBatch(emptySiteForm(), [])).toThrow(SiteFormError);
    expect(() =>
      formToSiteBatch({ ...emptySiteForm(), origins: '' }, ['origin']),
    ).toThrow(SiteFormError);
  });

  it('quotes CSV cells', () => {
    const csv = sitesToCsv(
      [
        {
          cname: 'x.cdn.test',
          domains: ['a.test', 'b.test'],
          httpPorts: [80],
          id: '1',
          origin: { servers: [{ address: '192.0.2.1' }] },
          remark: 'a,"b"',
          status: 'SITE_STATUS_ENABLED',
        } as Site,
      ],
      {},
      true,
    );
    expect(csv.split('\n')[1]).toBe(
      '1,,a.test b.test,80,,192.0.2.1,x.cdn.test,,,SITE_STATUS_ENABLED',
    );
  });
});

// R-SITE-04 切换套餐 is sent only when the package changed.
describe('site package switch', () => {
  it('adds userPackageId to the mask on change', () => {
    const previous = { domains: ['a.test'], userPackageId: '1' } as Site;
    expect(
      siteUpdatePaths({ ...previous, userPackageId: '2' }, previous),
    ).toContain('userPackageId');
    expect(siteUpdatePaths(previous, previous)).not.toContain('userPackageId');
  });
});

// R-SITE-08 / R-SITE-04: clearing a select leaves undefined in the form; saving must
// still work, so CC protection, ACL and group can be taken off a site.
describe('cleared selects', () => {
  const cleared = undefined as unknown as string;
  const previous = formToSite(
    form({ aclId: '3', ccGroupId: '7', groupId: '2' }),
  );

  it('takes off CC, ACL, certificate and group', () => {
    const site = formToSite(
      form({
        aclId: cleared,
        ccGroupId: cleared,
        ccSwitchGroupId: cleared,
        certificateId: cleared,
        groupId: cleared,
      }),
      previous,
    );
    expect(site.cc).toBeUndefined();
    expect([site.aclId, site.certificateId, site.groupId]).toEqual([
      '0',
      '0',
      '0',
    ]);
  });

  it('asks for the switch group instead of failing', () => {
    expect(
      formError(() =>
        formToSite(
          form({
            ccGroupId: '7',
            ccSwitchEnabled: true,
            ccSwitchGroupId: cleared,
          }),
        ),
      ),
    ).toEqual(['ccSwitchGroupId', 0]);
  });

  it('clears the group in a batch change', () => {
    const batch = formToSiteBatch(form({ groupId: cleared }), ['group']);
    expect(batch.data.groupId).toBe('0');
  });
});
