import type { cdnservicev1_Site as Site } from './generated/user/cdn/user/service/v1/index';

/** 网站列表里“HTTPS 证书”一列显示的状态。 */
export type SiteCertificateKind =
  | 'bound'
  | 'expired'
  | 'expiring'
  | 'failed'
  | 'issuing'
  | 'none'
  | 'renewing'
  | 'unbound'
  | 'valid';

export interface SiteCertificateSummary {
  error?: string;
  kind: SiteCertificateKind;
  notAfter?: string;
}

/** 网站用的证书，或正在申请、尚未绑定的一键证书。 / R-CERT-04 */
export function siteCertificateSummary(site: Site): SiteCertificateSummary {
  const state = site.certificate;
  const boundId = String(site.certificateId ?? '0');
  if (!state) {
    return { kind: boundId === '0' || boundId === '' ? 'none' : 'bound' };
  }
  const kinds: Record<string, SiteCertificateKind> = {
    CERTIFICATE_STATUS_EXPIRED: 'expired',
    CERTIFICATE_STATUS_EXPIRING: 'expiring',
    CERTIFICATE_STATUS_FAILED: 'failed',
    CERTIFICATE_STATUS_ISSUING: state.bound ? 'renewing' : 'issuing',
    CERTIFICATE_STATUS_PENDING: state.bound ? 'renewing' : 'issuing',
    CERTIFICATE_STATUS_VALID: state.bound ? 'valid' : 'unbound',
  };
  return {
    error: state.lastError || undefined,
    kind: kinds[state.status ?? ''] ?? 'bound',
    notAfter: state.notAfter || undefined,
  };
}

/** 证书失败原因的归类；页面按 site.certError.<key> 显示说明。 */
const certificateFailureKinds: [RegExp, string][] = [
  [/ACME_NO_NODES/, 'noNodes'],
  [/ACME_TOKEN_(?:NODE_FAILED|TIMEOUT)/, 'nodeToken'],
  [/AUTO_BIND_FAILED/, 'autoBind'],
  [/CANDIDATE_ROLLED_BACK/, 'rolledBack'],
  [/rateLimited|too many/i, 'rateLimited'],
  [/urn:ietf:params:acme:error:caa|CAA record/i, 'caa'],
  [/NXDOMAIN|DNS problem|no valid A|urn:ietf:params:acme:error:dns/i, 'dns'],
  [/unauthorized|invalid response|timeout during connect|:connection/i, 'http'],
];

/** 把保存的失败原因变成用户能看懂的一句话；认不出的原样显示。 */
export function certificateFailureText(
  raw: string | undefined,
  t: (key: string) => string,
): string {
  if (!raw) return '';
  const kind = certificateFailureKinds.find(([pattern]) => pattern.test(raw));
  if (kind) return t(`site.certError.${kind[1]}`);
  // 旧记录保存的是整段内部错误，只取其中给人看的那句。
  return /message = (.*?) metadata = /.exec(raw)?.[1] ?? raw;
}

/** 访问协议和端口；默认端口（80、443）不重复写出来。 */
export function siteProtocols(
  site: Site,
): { label: 'HTTP' | 'HTTPS'; ports: string }[] {
  const extra = (ports: number[] | undefined, usual: number) =>
    (ports ?? []).some((port) => port !== usual)
      ? (ports ?? []).join(', ')
      : '';
  return [
    ...(site.httpEnabled === false
      ? []
      : [{ label: 'HTTP' as const, ports: extra(site.httpPorts, 80) }]),
    ...(site.httpsEnabled
      ? [{ label: 'HTTPS' as const, ports: extra(site.httpsPorts, 443) }]
      : []),
  ];
}

/** 第一个源站地址，和其余源站的个数。 */
export function siteOriginSummary(site: Site): { first: string; more: number } {
  const addresses = (site.origin?.servers ?? [])
    .map((server) => server.address ?? '')
    .filter(Boolean);
  return {
    first: addresses[0] ?? '',
    more: Math.max(0, addresses.length - 1),
  };
}

/** 已经开启的防护。 */
export function siteProtections(site: Site): ('CC' | 'WAF')[] {
  return [
    ...(site.cc?.groupId && String(site.cc.groupId) !== '0'
      ? ['CC' as const]
      : []),
    ...(site.waf?.enabled ? ['WAF' as const] : []),
  ];
}
