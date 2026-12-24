// M6-slice S7: one tested conversion between the site API shape and the
// plain-text form both portals use. The server re-validates everything.
import type {
  cdnservicev1_Site as Site,
  cdnservicev1_SiteAdvanced as SiteAdvanced,
  cdnservicev1_SiteCacheRule as SiteCacheRule,
  cdnservicev1_SiteCacheScope as SiteCacheScope,
  cdnservicev1_SiteHeader as SiteHeader,
  cdnservicev1_SiteLoadMethod as SiteLoadMethod,
  cdnservicev1_SiteOriginHostMode as SiteOriginHostMode,
  cdnservicev1_SiteOriginProtocol as SiteOriginProtocol,
  cdnservicev1_SiteOriginRole as SiteOriginRole,
  cdnservicev1_SiteOriginServer as SiteOriginServer,
  cdnservicev1_SiteRedirect as SiteRedirect,
  cdnservicev1_SiteSslMode as SiteSslMode,
} from './generated/user/cdn/user/service/v1/index';

import {
  emptySiteCCForm,
  formToSiteCC,
  SiteCCFormError,
  type SiteCCFormValues,
  siteCCToForm,
} from './site-cc';
import {
  emptySiteWAFForm,
  formToSiteWAF,
  SiteWAFFormError,
  type SiteWAFFormValues,
  siteWAFToForm,
} from './site-waf';

export type HotlinkMode = '' | 'ALLOW' | 'DENY';

export type SiteFormValues = {
  cacheRules: string;
  certificateId: string;
  /** 回源: connect and read timeouts in seconds; empty uses 60. */
  connectTimeout: string;
  /** CORS: origins ("*" or full origins), methods and allowed headers. */
  corsCredentials: boolean;
  corsEnabled: boolean;
  corsHeaders: string;
  corsMaxAge: string;
  corsMethods: string;
  corsOrigins: string;
  domains: string;
  fixedHost: string;
  forceHttps: boolean;
  /** Site group ID; empty for none. */
  groupId: string;
  gzipEnabled: boolean;
  /** MIME types besides text/html. */
  gzipTypes: string;
  /** 健康检查: Host header (empty: first domain), path and healthy codes. */
  healthEnabled: boolean;
  healthHost: string;
  healthPath: string;
  healthStatuses: string;
  hostMode: SiteOriginHostMode;
  /** Hotlink protection: Referer hosts, one per line or space separated. */
  hotlinkAllowEmpty: boolean;
  hotlinkDomains: string;
  hotlinkMode: HotlinkMode;
  hsts: boolean;
  http2: boolean;
  /** HTTP/3 (QUIC); needs the package feature and HTTPS. */
  http3: boolean;
  httpEnabled: boolean;
  httpPorts: string;
  httpsEnabled: boolean;
  httpsPorts: string;
  keepalive: boolean;
  loadMethod: SiteLoadMethod;
  /** 访问日志: request body limit in KB. */
  logBodyLimitKib: string;
  logRequestBody: boolean;
  logRequestHeaders: boolean;
  logResponseHeaders: boolean;
  /** OCSP Stapling for the site certificate. */
  ocspStapling: boolean;
  origins: string;
  /** 回源 SSL 协议, space separated; empty uses the node default. */
  originSslProtocols: string;
  page50x: string;
  /** Custom error page HTML; empty uses the node default. */
  page404: string;
  protocol: SiteOriginProtocol;
  readTimeout: string;
  redirectPort: string;
  /** URL redirect lines: code target [keep-path] [host=h[:port]] [path=regex]. */
  redirects: string;
  remark: string;
  /** "Name: value" lines. */
  requestHeaders: string;
  responseHeaders: string;
  /** SSL 配置: custom uses sslProtocols and sslCiphers. */
  sslCiphers: string;
  sslMode: SiteSslMode;
  sslProtocols: string;
  /** Request body limit in MB; empty uses the node default. */
  uploadLimitMb: string;
  /** Admin portal only: the owning customer. */
  userId: string;
  userPackageId: string;
  websocket: boolean;
} & SiteCCFormValues &
  SiteWAFFormValues;

/** Thrown with an i18n key suffix and the offending line (1-based) or 0. */
export class SiteFormError extends Error {
  constructor(
    readonly field: keyof SiteFormValues,
    readonly line = 0,
  ) {
    super(`SITE_FORM_${field}`);
  }
}

const scopes: Record<string, SiteCacheScope> = {
  ALL: 'SITE_CACHE_SCOPE_ALL',
  DIR: 'SITE_CACHE_SCOPE_DIRECTORY',
  HOME: 'SITE_CACHE_SCOPE_HOME',
  PATH: 'SITE_CACHE_SCOPE_PATH',
  SUFFIX: 'SITE_CACHE_SCOPE_SUFFIX',
};
const scopeNames = Object.fromEntries(
  Object.entries(scopes).map(([k, v]) => [v, k]),
) as Record<SiteCacheScope, string>;
const roles: Record<string, SiteOriginRole> = {
  backup: 'SITE_ORIGIN_ROLE_BACKUP',
  offline: 'SITE_ORIGIN_ROLE_OFFLINE',
  online: 'SITE_ORIGIN_ROLE_ONLINE',
};
const units = { d: 86_400, h: 3600, m: 60, s: 1 } as const;

const DEFAULT_GZIP_TYPES =
  'text/plain text/css text/javascript application/javascript application/json application/xml image/svg+xml';

/** Whole number in [min, max], or the SiteFormError for field. */
function bounded(
  text: string,
  field: keyof SiteFormValues,
  min: number,
  max: number,
): number {
  const value = text.trim();
  if (!/^\d+$/.test(value) || Number(value) < min || Number(value) > max)
    throw new SiteFormError(field);
  return Number(value);
}

export const emptySiteForm = (): SiteFormValues => ({
  ...emptySiteCCForm(),
  ...emptySiteWAFForm(),
  cacheRules: '',
  certificateId: '',
  connectTimeout: '',
  corsCredentials: false,
  corsEnabled: false,
  corsHeaders: '',
  corsMaxAge: '600',
  corsMethods: 'GET HEAD POST',
  corsOrigins: '',
  domains: '',
  fixedHost: '',
  forceHttps: false,
  groupId: '',
  gzipEnabled: false,
  gzipTypes: DEFAULT_GZIP_TYPES,
  healthEnabled: false,
  healthHost: '',
  healthPath: '/',
  healthStatuses: '200',
  hostMode: 'SITE_ORIGIN_HOST_MODE_REQUEST_HOST',
  hotlinkAllowEmpty: true,
  hotlinkDomains: '',
  hotlinkMode: '',
  hsts: false,
  http2: true,
  http3: false,
  httpEnabled: true,
  httpPorts: '80',
  httpsEnabled: false,
  httpsPorts: '443',
  keepalive: false,
  loadMethod: 'SITE_LOAD_METHOD_ROUND_ROBIN',
  logBodyLimitKib: '4',
  logRequestBody: false,
  logRequestHeaders: false,
  logResponseHeaders: false,
  ocspStapling: false,
  origins: '',
  originSslProtocols: '',
  page50x: '',
  page404: '',
  protocol: 'SITE_ORIGIN_PROTOCOL_HTTP',
  readTimeout: '',
  redirectPort: '',
  redirects: '',
  remark: '',
  // New sites tell the origin the visitor IP. / §9.9 高级设置
  requestHeaders: 'X-Real-IP: $client_ip',
  responseHeaders: '',
  sslCiphers: '',
  sslMode: 'SITE_SSL_MODE_RECOMMENDED',
  sslProtocols: 'TLSv1.2 TLSv1.3',
  uploadLimitMb: '',
  userId: '',
  userPackageId: '',
  websocket: false,
});

const lines = (text: string) =>
  text
    .split('\n')
    .map((line) => line.trim())
    .filter((line) => line && !line.startsWith('#'));
const words = (text: string) => text.split(/[\s,]+/).filter(Boolean);

/** "3600", "10m", "2h" or "7d" to seconds; 0 when invalid. */
export function parseTTL(value: string): number {
  const match = /^(\d+)([dhms]?)$/i.exec(value.trim());
  if (!match) return 0;
  const unit = (match[2] || 's').toLowerCase() as keyof typeof units;
  const seconds = Number(match[1]) * units[unit];
  return Number.isSafeInteger(seconds) ? seconds : 0;
}
export function formatTTL(seconds: number): string {
  for (const unit of ['d', 'h', 'm'] as const) {
    if (seconds >= units[unit] && seconds % units[unit] === 0)
      return `${seconds / units[unit]}${unit}`;
  }
  return String(seconds);
}

export function formatCacheRule(rule: SiteCacheRule): string {
  const scope = scopeNames[rule.scope ?? 'SITE_CACHE_SCOPE_UNSPECIFIED'];
  return [
    scope ?? 'ALL',
    rule.value || undefined,
    formatTTL(rule.ttlSeconds ?? 0),
    rule.ignoreQuery ? 'ignore-query' : undefined,
    rule.force ? 'force' : undefined,
    rule.ignoreVary ? 'ignore-vary' : undefined,
    rule.slice ? 'slice' : undefined,
  ]
    .filter(Boolean)
    .join(' ');
}

// 时长后面的开关词，顺序不限。
const cacheFlags = new Set(['force', 'ignore-query', 'ignore-vary', 'slice']);

function parseCacheRules(text: string, previous: SiteCacheRule[]) {
  return lines(text).map((line, index): SiteCacheRule => {
    // An unchanged line keeps its "do not cache" conditions from the API.
    const kept = previous.find((rule) => formatCacheRule(rule) === line);
    if (kept) return kept;
    const parts = words(line);
    const scope = scopes[(parts.shift() ?? '').toUpperCase()];
    const flags = new Set<string>();
    while (cacheFlags.has(parts.at(-1)?.toLowerCase() ?? '')) {
      flags.add((parts.pop() ?? '').toLowerCase());
    }
    const ttl = parseTTL(parts.pop() ?? '');
    const value = parts.join(' ');
    const needsValue =
      scope !== 'SITE_CACHE_SCOPE_ALL' && scope !== 'SITE_CACHE_SCOPE_HOME';
    if (!scope || !ttl || needsValue !== !!value || parts.length > 1)
      throw new SiteFormError('cacheRules', index + 1);
    return {
      bypass: [],
      // 没开的开关留空，与接口省略 false 一致。
      force: flags.has('force') || undefined,
      ignoreQuery: flags.has('ignore-query'),
      ignoreVary: flags.has('ignore-vary') || undefined,
      scope,
      slice: flags.has('slice') || undefined,
      ttlSeconds: ttl,
      value,
    };
  });
}

/**
 * Origin lines are "address[:port] [weight] [backup|offline]". The API keeps
 * one origin HTTP port for the pool, so every written port must agree.
 */
function parseOrigins(
  text: string,
  previousPort?: number,
): { port?: number; servers: SiteOriginServer[] } {
  let port: number | undefined;
  const servers = lines(text).map((line, index): SiteOriginServer => {
    const [written, ...rest] = words(line);
    const match = /^(.+):(\d{1,5})$/.exec(written ?? '');
    const address = match ? match[1] : written;
    if (match) {
      const value = Number(match[2]);
      if (value < 1 || value > 65_535 || (port !== undefined && port !== value))
        throw new SiteFormError('origins', index + 1);
      port = value;
    }
    let weight = 1;
    let role: SiteOriginRole = 'SITE_ORIGIN_ROLE_ONLINE';
    for (const part of rest) {
      const named = roles[part.toLowerCase()];
      if (/^\d+$/.test(part)) weight = Number(part);
      else if (named) role = named;
      else throw new SiteFormError('origins', index + 1);
    }
    if (!address || weight < 1 || weight > 100)
      throw new SiteFormError('origins', index + 1);
    return { address, role, weight };
  });
  if (servers.length === 0) throw new SiteFormError('origins');
  return { port: port ?? previousPort, servers };
}

function formatOrigins(servers: SiteOriginServer[] = [], port?: number) {
  const suffix = port && port !== 80 ? `:${port}` : '';
  return servers
    .map((s) => {
      const role = Object.entries(roles).find(([, v]) => v === s.role)?.[0];
      const parts = [`${s.address}${suffix}`];
      if ((s.weight ?? 1) !== 1) parts.push(String(s.weight));
      if (role && role !== 'online') parts.push(role);
      return parts.join(' ');
    })
    .join('\n');
}

function parsePorts(text: string, field: keyof SiteFormValues): number[] {
  return words(text).map((part) => {
    const port = Number(part);
    if (!Number.isInteger(port) || port < 1 || port > 65_535)
      throw new SiteFormError(field);
    return port;
  });
}

function parseHeaders(
  text: string,
  field: 'requestHeaders' | 'responseHeaders',
): SiteHeader[] {
  return lines(text).map((line, index) => {
    const colon = line.indexOf(':');
    const name = colon > 0 ? line.slice(0, colon).trim() : '';
    if (!/^[A-Z0-9-]+$/i.test(name)) throw new SiteFormError(field, index + 1);
    return { name, value: line.slice(colon + 1).trim() };
  });
}
const formatHeaders = (headers: SiteHeader[] = []) =>
  headers.map((h) => `${h.name}: ${h.value ?? ''}`).join('\n');

function parseRedirects(text: string): SiteRedirect[] {
  return lines(text).map((line, index): SiteRedirect => {
    const [code, target, ...rest] = line.split(/\s+/);
    const rule: SiteRedirect = {
      code: Number(code),
      host: '',
      keepPath: false,
      pattern: '',
      target,
    };
    for (const part of rest) {
      if (part === 'keep-path') rule.keepPath = true;
      else if (part.startsWith('host=')) rule.host = part.slice(5);
      else if (part.startsWith('path=')) rule.pattern = part.slice(5);
      else throw new SiteFormError('redirects', index + 1);
    }
    if (
      (rule.code !== 301 && rule.code !== 302) ||
      !/^https?:\/\//.test(target ?? '')
    )
      throw new SiteFormError('redirects', index + 1);
    return rule;
  });
}
function formatRedirects(rules: SiteRedirect[] = []) {
  return rules
    .map((r) =>
      [
        String(r.code ?? 301),
        r.target,
        r.keepPath ? 'keep-path' : undefined,
        r.host ? `host=${r.host}` : undefined,
        r.pattern ? `path=${r.pattern}` : undefined,
      ]
        .filter(Boolean)
        .join(' '),
    )
    .join('\n');
}

function formToAdvanced(values: SiteFormValues): SiteAdvanced {
  const pages = (
    [
      ['404', values.page404],
      ['50x', values.page50x],
    ] as const
  )
    .filter(([, html]) => html.trim())
    .map(([code, html]) => ({ code, html }));
  const upload = values.uploadLimitMb.trim();
  const logged =
    values.logRequestHeaders ||
    values.logResponseHeaders ||
    values.logRequestBody;
  return {
    accessLog: logged
      ? {
          requestBody: values.logRequestBody,
          requestBodyLimitKib: values.logRequestBody
            ? bounded(values.logBodyLimitKib, 'logBodyLimitKib', 1, 64)
            : 4,
          requestHeaders: values.logRequestHeaders,
          responseHeaders: values.logResponseHeaders,
        }
      : undefined,
    cors: values.corsEnabled
      ? {
          credentials: values.corsCredentials,
          headers: words(values.corsHeaders),
          maxAge: bounded(values.corsMaxAge || '0', 'corsMaxAge', 0, 86_400),
          methods: words(values.corsMethods.toUpperCase()),
          origins: words(values.corsOrigins),
        }
      : undefined,
    errorPages: pages,
    gzip: values.gzipEnabled
      ? { types: words(values.gzipTypes.toLowerCase()) }
      : undefined,
    hotlink: values.hotlinkMode
      ? {
          allowEmpty: values.hotlinkAllowEmpty,
          domains: words(values.hotlinkDomains),
          mode: `SITE_HOTLINK_MODE_${values.hotlinkMode}`,
        }
      : undefined,
    redirects: parseRedirects(values.redirects),
    requestHeaders: parseHeaders(values.requestHeaders, 'requestHeaders'),
    responseHeaders: parseHeaders(values.responseHeaders, 'responseHeaders'),
    uploadLimitMb: upload
      ? bounded(upload, 'uploadLimitMb', 1, 10_240)
      : undefined,
    websocket: values.websocket,
  };
}

const hotlinkModes: Record<string, HotlinkMode> = {
  SITE_HOTLINK_MODE_ALLOW: 'ALLOW',
  SITE_HOTLINK_MODE_DENY: 'DENY',
};

export function siteToForm(site: Site): SiteFormValues {
  const origin = site.origin;
  const advanced = site.advanced;
  const page = (code: string) =>
    advanced?.errorPages?.find((p) => p.code === code)?.html ?? '';
  return {
    ...emptySiteForm(),
    ...siteCCToForm(site.aclId, site.cc),
    ...siteWAFToForm(site.waf),
    cacheRules: (site.cacheRules ?? [])
      .map((rule) => formatCacheRule(rule))
      .join('\n'),
    certificateId:
      site.certificateId && site.certificateId !== '0'
        ? site.certificateId
        : '',
    connectTimeout: origin?.connectTimeout ? String(origin.connectTimeout) : '',
    corsCredentials: !!advanced?.cors?.credentials,
    corsEnabled: !!advanced?.cors,
    corsHeaders: (advanced?.cors?.headers ?? []).join(' '),
    corsMaxAge: String(advanced?.cors?.maxAge ?? 600),
    corsMethods: advanced?.cors
      ? (advanced.cors.methods ?? []).join(' ')
      : 'GET HEAD POST',
    corsOrigins: (advanced?.cors?.origins ?? []).join('\n'),
    domains: (site.domains ?? []).join('\n'),
    fixedHost: origin?.fixedHost ?? '',
    forceHttps: !!site.https?.forceHttps,
    groupId: site.groupId && site.groupId !== '0' ? site.groupId : '',
    gzipEnabled: !!advanced?.gzip,
    gzipTypes: advanced?.gzip
      ? (advanced.gzip.types ?? []).join(' ')
      : DEFAULT_GZIP_TYPES,
    healthEnabled: !!origin?.healthCheck,
    healthHost: origin?.healthCheck?.host ?? '',
    healthPath: origin?.healthCheck?.path || '/',
    healthStatuses: (origin?.healthCheck?.statuses ?? [200]).join(' '),
    hostMode: origin?.hostMode ?? 'SITE_ORIGIN_HOST_MODE_REQUEST_HOST',
    hotlinkAllowEmpty: advanced?.hotlink?.allowEmpty ?? true,
    hotlinkDomains: (advanced?.hotlink?.domains ?? []).join('\n'),
    hotlinkMode: hotlinkModes[advanced?.hotlink?.mode ?? ''] ?? '',
    hsts: !!site.https?.hsts,
    http2: site.https?.http2 ?? true,
    http3: !!site.https?.http3,
    httpEnabled: site.httpEnabled ?? true,
    httpPorts: (site.httpPorts ?? []).join(' '),
    httpsEnabled: !!site.httpsEnabled,
    httpsPorts: (site.httpsPorts ?? []).join(' ') || '443',
    keepalive: !!origin?.keepalive,
    loadMethod: origin?.loadMethod ?? 'SITE_LOAD_METHOD_ROUND_ROBIN',
    logBodyLimitKib: String(advanced?.accessLog?.requestBodyLimitKib || 4),
    logRequestBody: !!advanced?.accessLog?.requestBody,
    logRequestHeaders: !!advanced?.accessLog?.requestHeaders,
    logResponseHeaders: !!advanced?.accessLog?.responseHeaders,
    ocspStapling: !!site.https?.ocspStapling,
    origins: formatOrigins(origin?.servers, origin?.httpPort),
    originSslProtocols: (origin?.sslProtocols ?? []).join(' '),
    page50x: page('50x'),
    page404: page('404'),
    protocol: origin?.protocol ?? 'SITE_ORIGIN_PROTOCOL_HTTP',
    readTimeout: origin?.readTimeout ? String(origin.readTimeout) : '',
    redirectPort: site.https?.redirectPort
      ? String(site.https.redirectPort)
      : '',
    redirects: formatRedirects(advanced?.redirects),
    remark: site.remark ?? '',
    requestHeaders: formatHeaders(advanced?.requestHeaders),
    responseHeaders: formatHeaders(advanced?.responseHeaders),
    sslCiphers: site.https?.sslCiphers ?? '',
    sslMode:
      !site.https?.sslMode || site.https.sslMode === 'SITE_SSL_MODE_UNSPECIFIED'
        ? 'SITE_SSL_MODE_RECOMMENDED'
        : site.https.sslMode,
    sslProtocols: site.https?.sslProtocols?.length
      ? site.https.sslProtocols.join(' ')
      : 'TLSv1.2 TLSv1.3',
    uploadLimitMb: advanced?.uploadLimitMb
      ? String(advanced.uploadLimitMb)
      : '',
    userId: site.userId && site.userId !== '0' ? site.userId : '',
    userPackageId: site.userPackageId ?? '',
    websocket: !!advanced?.websocket,
  };
}

/** The CC 防护 tab, with its mistakes reported like the other tabs'. */
function ccOf(values: SiteFormValues): Site['cc'] {
  try {
    return formToSiteCC(values);
  } catch (error) {
    if (error instanceof SiteCCFormError)
      throw new SiteFormError(error.field, error.line);
    throw error;
  }
}

/** The WAF 防护 tab, with its mistakes reported like the other tabs'. */
function wafOf(values: SiteFormValues): Site['waf'] {
  try {
    return formToSiteWAF(values);
  } catch (error) {
    if (error instanceof SiteWAFFormError)
      throw new SiteFormError(error.field, error.line);
    throw error;
  }
}

/** Builds the request body; throws SiteFormError on unreadable input. */
export function formToSite(values: SiteFormValues, previous?: Site): Site {
  const pool = parseOrigins(values.origins, previous?.origin?.httpPort);
  const domains = words(values.domains);
  if (domains.length === 0) throw new SiteFormError('domains');
  const redirect = values.redirectPort.trim();
  return {
    // Cleared selects hold undefined, not an empty string.
    aclId: (values.aclId ?? '').trim() || (previous?.aclId ? '0' : undefined),
    advanced: formToAdvanced(values),
    cacheRules: parseCacheRules(values.cacheRules, previous?.cacheRules ?? []),
    cc: ccOf(values),
    certificateId: (values.certificateId ?? '').trim() || '0',
    cname: undefined,
    createdAt: undefined,
    disableReasons: undefined,
    domains,
    groupId:
      (values.groupId ?? '').trim() || (previous?.groupId ? '0' : undefined),
    httpEnabled: values.httpEnabled,
    httpPorts: values.httpEnabled
      ? parsePorts(values.httpPorts, 'httpPorts')
      : [],
    https: {
      forceHttps: values.forceHttps,
      hsts: values.hsts,
      http2: values.http2,
      http3: values.httpsEnabled && values.http3,
      ocspStapling: values.ocspStapling,
      redirectPort:
        values.forceHttps && redirect
          ? parsePorts(redirect, 'redirectPort')[0]
          : undefined,
      sslCiphers:
        values.sslMode === 'SITE_SSL_MODE_CUSTOM'
          ? values.sslCiphers.trim()
          : '',
      sslMode: values.sslMode,
      sslProtocols:
        values.sslMode === 'SITE_SSL_MODE_CUSTOM'
          ? words(values.sslProtocols)
          : [],
    },
    httpsEnabled: values.httpsEnabled,
    httpsPorts: values.httpsEnabled
      ? parsePorts(values.httpsPorts, 'httpsPorts')
      : [],
    id: previous?.id,
    origin: {
      connectTimeout: values.connectTimeout.trim()
        ? bounded(values.connectTimeout, 'connectTimeout', 1, 75)
        : 0,
      fixedHost:
        values.hostMode === 'SITE_ORIGIN_HOST_MODE_FIXED'
          ? values.fixedHost.trim()
          : '',
      healthCheck: values.healthEnabled
        ? {
            host: values.healthHost.trim(),
            path: values.healthPath.trim() || '/',
            statuses: words(values.healthStatuses).map((code) =>
              bounded(code, 'healthStatuses', 100, 599),
            ),
          }
        : undefined,
      hostMode: values.hostMode,
      // The HTTP origin port comes from "address:port"; HTTPS keeps its value.
      httpPort: pool.port,
      httpsPort: previous?.origin?.httpsPort,
      keepalive: values.keepalive,
      loadMethod: values.loadMethod,
      protocol: values.protocol,
      readTimeout: values.readTimeout.trim()
        ? bounded(values.readTimeout, 'readTimeout', 1, 3600)
        : 0,
      servers: pool.servers,
      sslProtocols: words(values.originSslProtocols),
    },
    remark: values.remark,
    revision: previous?.revision,
    status: undefined,
    updatedAt: undefined,
    userId: values.userId.trim() || undefined,
    userPackageId: values.userPackageId.trim() || undefined,
    waf: wafOf(values),
  };
}

/**
 * Update mask in JSON (lowerCamel) form, which protojson maps to the repo's
 * snake_case paths: every tab, plus domains only when they changed.
 */
export function siteUpdatePaths(next: Site, previous: Site): string[] {
  const paths = [
    'origin',
    'cacheRules',
    'httpEnabled',
    'httpPorts',
    'httpsEnabled',
    'httpsPorts',
    'certificateId',
    'https',
    'advanced',
    'aclId',
    'cc',
    'waf',
    'groupId',
    'remark',
  ];
  const same =
    (next.domains ?? []).join('\n').toLowerCase() ===
    (previous.domains ?? []).join('\n').toLowerCase();
  // 切换套餐 only when the package changed. / R-SITE-04
  if (next.userPackageId && next.userPackageId !== previous.userPackageId)
    paths.push('userPackageId');
  return same ? paths : ['domains', ...paths];
}

/** The form fields a 默认设置 template carries. / R-SITE-02 */
const templateFields = [
  'cacheRules',
  'corsCredentials',
  'corsEnabled',
  'corsHeaders',
  'corsMaxAge',
  'corsMethods',
  'corsOrigins',
  'fixedHost',
  'gzipEnabled',
  'gzipTypes',
  'healthEnabled',
  'healthHost',
  'healthPath',
  'healthStatuses',
  'hostMode',
  'hotlinkAllowEmpty',
  'hotlinkDomains',
  'hotlinkMode',
  'connectTimeout',
  'hsts',
  'http2',
  'keepalive',
  'originSslProtocols',
  'readTimeout',
  'httpEnabled',
  'httpPorts',
  'loadMethod',
  'logBodyLimitKib',
  'logRequestBody',
  'logRequestHeaders',
  'logResponseHeaders',
  'page50x',
  'page404',
  'protocol',
  'redirects',
  'requestHeaders',
  'responseHeaders',
  'uploadLimitMb',
  'websocket',
] as const satisfies readonly (keyof SiteFormValues)[];

/**
 * Copies a template's fields into a new-site form, keeping what identifies
 * the site (owner, package, domains, origin addresses, certificate).
 */
export function applySiteTemplate(
  values: SiteFormValues,
  template?: Site,
): SiteFormValues {
  const source = siteToForm(template ?? ({} as Site));
  return {
    ...values,
    ...Object.fromEntries(templateFields.map((key) => [key, source[key]])),
  };
}

/** Builds a 默认设置 template; throws SiteFormError on unreadable input. */
export function formToSiteTemplate(
  values: SiteFormValues,
  previous?: Site,
): Site {
  const site = formToSite(
    {
      ...values,
      domains: 'template.invalid',
      forceHttps: false,
      httpsEnabled: false,
      origins: '192.0.2.1',
      redirectPort: '',
    },
    previous,
  );
  return {
    ...site,
    aclId: undefined,
    cc: undefined,
    certificateId: undefined,
    domains: undefined,
    groupId: undefined,
    https: {
      forceHttps: false,
      hsts: values.hsts,
      http2: values.http2,
      http3: false,
      ocspStapling: false,
      sslCiphers: '',
      sslMode: 'SITE_SSL_MODE_RECOMMENDED',
      sslProtocols: [],
    },
    httpsEnabled: undefined,
    httpsPorts: undefined,
    id: undefined,
    origin: site.origin && {
      ...site.origin,
      httpPort: previous?.origin?.httpPort,
      servers: [],
    },
    remark: undefined,
    revision: undefined,
    userId: undefined,
    userPackageId: undefined,
    waf: undefined,
  };
}

/** 批量修改 sections and the update-mask paths each one sends. / M6-05 */
export const siteBatchSections = {
  advanced: ['advanced'],
  cache: ['cacheRules'],
  group: ['groupId'],
  listen: ['httpEnabled', 'httpPorts'],
  origin: ['origin'],
} as const;
export type SiteBatchSection = keyof typeof siteBatchSections;

/** Builds a 批量修改 body; throws SiteFormError on unreadable input. */
export function formToSiteBatch(
  values: SiteFormValues,
  sections: SiteBatchSection[],
): { data: Site; paths: string[] } {
  if (sections.length === 0) throw new SiteFormError('origins');
  const site = formToSite({
    ...values,
    domains: 'batch.invalid',
    origins: sections.includes('origin') ? values.origins : '192.0.2.1',
  });
  return {
    data: { ...site, groupId: (values.groupId ?? '').trim() || '0' },
    paths: sections.flatMap((section) => [...siteBatchSections[section]]),
  };
}

const csvCell = (value: unknown) => {
  const text = String(value ?? '');
  return /[",\n]/.test(text) ? `"${text.replaceAll('"', '""')}"` : text;
};

/** 导出 (CSV), one site per line. / §9.9 列表 */
export function sitesToCsv(
  rows: Site[],
  labels: Record<string, string>,
  admin = false,
): string {
  const header = [
    'ID',
    ...(admin ? [labels.userId ?? 'User'] : []),
    labels.domains ?? 'Domains',
    labels.httpPorts ?? 'HTTP',
    labels.httpsPorts ?? 'HTTPS',
    labels.origins ?? 'Origins',
    'CNAME',
    labels.package ?? 'Package',
    labels.group ?? 'Group',
    labels.status ?? 'Status',
  ];
  const lines = rows.map((row) =>
    [
      row.id,
      ...(admin ? [row.userId] : []),
      (row.domains ?? []).join(' '),
      row.httpEnabled === false ? '' : (row.httpPorts ?? []).join(' '),
      row.httpsEnabled ? (row.httpsPorts ?? []).join(' ') : '',
      (row.origin?.servers ?? []).map((s) => s.address).join(' '),
      row.cname,
      row.userPackageId,
      row.groupId && row.groupId !== '0' ? row.groupId : '',
      [row.status, ...(row.disableReasons ?? [])].filter(Boolean).join(' '),
    ]
      .map((cell) => csvCell(cell))
      .join(','),
  );
  return [header.map((cell) => csvCell(cell)).join(','), ...lines].join('\n');
}
