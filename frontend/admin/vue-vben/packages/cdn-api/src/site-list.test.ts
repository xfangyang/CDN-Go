import type { cdnservicev1_Site as Site } from './generated/user/cdn/user/service/v1/index';

import { describe, expect, it } from 'vitest';

import {
  certificateFailureText,
  siteCertificateSummary,
  siteOriginSummary,
  siteProtections,
  siteProtocols,
} from './site-list';

// Each case fills in only the fields the function under test reads.
const site = (fields: object) => fields as Site;

describe('网站列表信息', () => {
  it('没有证书、申请中、已绑定、失败分别显示（R-CERT-04）', () => {
    expect(siteCertificateSummary(site({})).kind).toBe('none');
    expect(siteCertificateSummary(site({ certificateId: '7' })).kind).toBe(
      'bound',
    );
    const certificate = (status: any, bound: boolean) =>
      siteCertificateSummary(site({ certificate: { bound, status } })).kind;
    expect(certificate('CERTIFICATE_STATUS_PENDING', false)).toBe('issuing');
    expect(certificate('CERTIFICATE_STATUS_PENDING', true)).toBe('renewing');
    expect(certificate('CERTIFICATE_STATUS_VALID', true)).toBe('valid');
    expect(certificate('CERTIFICATE_STATUS_VALID', false)).toBe('unbound');
    expect(certificate('CERTIFICATE_STATUS_FAILED', false)).toBe('failed');
  });
  it('默认端口不重复写，关闭的协议不显示', () => {
    expect(siteProtocols(site({ httpPorts: [80] }))).toEqual([
      { label: 'HTTP', ports: '' },
    ]);
    expect(
      siteProtocols(
        site({
          httpEnabled: false,
          httpsEnabled: true,
          httpsPorts: [443, 8443],
        }),
      ),
    ).toEqual([{ label: 'HTTPS', ports: '443, 8443' }]);
  });
  it('源站和已开启的防护', () => {
    expect(
      siteOriginSummary(
        site({
          origin: {
            servers: [{ address: '192.0.2.1' }, { address: '192.0.2.2' }],
          },
        }),
      ),
    ).toEqual({ first: '192.0.2.1', more: 1 });
    expect(siteProtections(site({}))).toEqual([]);
    expect(
      siteProtections(site({ cc: { groupId: '2' }, waf: { enabled: true } })),
    ).toEqual(['CC', 'WAF']);
  });
});

describe('证书失败原因（R-CERT-04）', () => {
  const t = (key: string) => key;
  it('按原因归类，旧格式只留给人看的话，认不出的原样显示', () => {
    expect(certificateFailureText('ACME_TOKEN_TIMEOUT: 1 of 2', t)).toBe(
      'site.certError.nodeToken',
    );
    expect(
      certificateFailureText(
        'acme: error: 429 :: urn:ietf:params:acme:error:rateLimited',
        t,
      ),
    ).toBe('site.certError.rateLimited');
    expect(
      certificateFailureText(
        'error: code = 400 reason = CERTIFICATE_CNAME_NOT_READY message = 请先完成解析 metadata = map[] cause = <nil>',
        t,
      ),
    ).toBe('请先完成解析');
    expect(certificateFailureText('something else', t)).toBe('something else');
    expect(certificateFailureText(undefined, t)).toBe('');
  });
});
