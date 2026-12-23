import { describe, expect, it } from 'vitest';

import {
  siteCertificateSummary,
  siteOriginSummary,
  siteProtections,
  siteProtocols,
} from './site-list';

describe('网站列表信息', () => {
  it('没有证书、申请中、已绑定、失败分别显示（R-CERT-04）', () => {
    expect(siteCertificateSummary({}).kind).toBe('none');
    expect(siteCertificateSummary({ certificateId: '7' }).kind).toBe('bound');
    const certificate = (status: any, bound: boolean) =>
      siteCertificateSummary({ certificate: { bound, status } }).kind;
    expect(certificate('CERTIFICATE_STATUS_PENDING', false)).toBe('issuing');
    expect(certificate('CERTIFICATE_STATUS_PENDING', true)).toBe('renewing');
    expect(certificate('CERTIFICATE_STATUS_VALID', true)).toBe('valid');
    expect(certificate('CERTIFICATE_STATUS_VALID', false)).toBe('unbound');
    expect(certificate('CERTIFICATE_STATUS_FAILED', false)).toBe('failed');
  });
  it('默认端口不重复写，关闭的协议不显示', () => {
    expect(siteProtocols({ httpPorts: [80] })).toEqual([
      { label: 'HTTP', ports: '' },
    ]);
    expect(
      siteProtocols({
        httpEnabled: false,
        httpsEnabled: true,
        httpsPorts: [443, 8443],
      }),
    ).toEqual([{ label: 'HTTPS', ports: '443, 8443' }]);
  });
  it('源站和已开启的防护', () => {
    expect(
      siteOriginSummary({
        origin: {
          servers: [{ address: '192.0.2.1' }, { address: '192.0.2.2' }],
        },
      }),
    ).toEqual({ first: '192.0.2.1', more: 1 });
    expect(siteProtections({})).toEqual([]);
    expect(
      siteProtections({ cc: { groupId: '2' }, waf: { enabled: true } }),
    ).toEqual(['CC', 'WAF']);
  });
});
