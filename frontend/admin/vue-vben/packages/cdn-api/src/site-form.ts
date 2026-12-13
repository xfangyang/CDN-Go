// M6-slice S7: one tested conversion between the site API shape and the
// plain-text form both portals use. The server re-validates everything.
import type {
  cdnservicev1_Site as Site,
  cdnservicev1_SiteCacheRule as SiteCacheRule,
  cdnservicev1_SiteCacheScope as SiteCacheScope,
  cdnservicev1_SiteLoadMethod as SiteLoadMethod,
  cdnservicev1_SiteOriginHostMode as SiteOriginHostMode,
  cdnservicev1_SiteOriginProtocol as SiteOriginProtocol,
  cdnservicev1_SiteOriginRole as SiteOriginRole,
  cdnservicev1_SiteOriginServer as SiteOriginServer,
} from './generated/user/cdn/user/service/v1/index';

export type SiteFormValues = {
  cacheRules: string;
  certificateId: string;
  domains: string;
  fixedHost: string;
  forceHttps: boolean;
  hostMode: SiteOriginHostMode;
  hsts: boolean;
  http2: boolean;
  httpEnabled: boolean;
  httpPorts: string;
  httpsEnabled: boolean;
  httpsPorts: string;
  loadMethod: SiteLoadMethod;
  origins: string;
  protocol: SiteOriginProtocol;
  redirectPort: string;
  remark: string;
  /** Admin portal only: the owning customer. */
  userId: string;
  userPackageId: string;
};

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

export const emptySiteForm = (): SiteFormValues => ({
  cacheRules: '',
  certificateId: '',
  domains: '',
  fixedHost: '',
  forceHttps: false,
  hostMode: 'SITE_ORIGIN_HOST_MODE_REQUEST_HOST',
  hsts: false,
  http2: true,
  httpEnabled: true,
  httpPorts: '80',
  httpsEnabled: false,
  httpsPorts: '443',
  loadMethod: 'SITE_LOAD_METHOD_ROUND_ROBIN',
  origins: '',
  protocol: 'SITE_ORIGIN_PROTOCOL_HTTP',
  redirectPort: '',
  remark: '',
  userId: '',
  userPackageId: '',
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
  ]
    .filter(Boolean)
    .join(' ');
}

function parseCacheRules(text: string, previous: SiteCacheRule[]) {
  return lines(text).map((line, index): SiteCacheRule => {
    // An unchanged line keeps its "do not cache" conditions from the API.
    const kept = previous.find((rule) => formatCacheRule(rule) === line);
    if (kept) return kept;
    const parts = words(line);
    const scope = scopes[(parts.shift() ?? '').toUpperCase()];
    const ignore = parts.at(-1)?.toLowerCase() === 'ignore-query';
    if (ignore) parts.pop();
    const ttl = parseTTL(parts.pop() ?? '');
    const value = parts.join(' ');
    const needsValue =
      scope !== 'SITE_CACHE_SCOPE_ALL' && scope !== 'SITE_CACHE_SCOPE_HOME';
    if (!scope || !ttl || needsValue !== !!value || parts.length > 1)
      throw new SiteFormError('cacheRules', index + 1);
    return { bypass: [], ignoreQuery: ignore, scope, ttlSeconds: ttl, value };
  });
}

function parseOrigins(text: string): SiteOriginServer[] {
  const servers = lines(text).map((line, index): SiteOriginServer => {
    const [address, ...rest] = words(line);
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
  return servers;
}

function formatOrigins(servers: SiteOriginServer[] = []) {
  return servers
    .map((s) => {
      const role = Object.entries(roles).find(([, v]) => v === s.role)?.[0];
      const parts = [s.address];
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

export function siteToForm(site: Site): SiteFormValues {
  const origin = site.origin;
  return {
    ...emptySiteForm(),
    cacheRules: (site.cacheRules ?? [])
      .map((rule) => formatCacheRule(rule))
      .join('\n'),
    certificateId:
      site.certificateId && site.certificateId !== '0'
        ? site.certificateId
        : '',
    domains: (site.domains ?? []).join('\n'),
    fixedHost: origin?.fixedHost ?? '',
    forceHttps: !!site.https?.forceHttps,
    hostMode: origin?.hostMode ?? 'SITE_ORIGIN_HOST_MODE_REQUEST_HOST',
    hsts: !!site.https?.hsts,
    http2: site.https?.http2 ?? true,
    httpEnabled: site.httpEnabled ?? true,
    httpPorts: (site.httpPorts ?? []).join(' '),
    httpsEnabled: !!site.httpsEnabled,
    httpsPorts: (site.httpsPorts ?? []).join(' ') || '443',
    loadMethod: origin?.loadMethod ?? 'SITE_LOAD_METHOD_ROUND_ROBIN',
    origins: formatOrigins(origin?.servers),
    protocol: origin?.protocol ?? 'SITE_ORIGIN_PROTOCOL_HTTP',
    redirectPort: site.https?.redirectPort
      ? String(site.https.redirectPort)
      : '',
    remark: site.remark ?? '',
    userId: site.userId && site.userId !== '0' ? site.userId : '',
    userPackageId: site.userPackageId ?? '',
  };
}

/** Builds the request body; throws SiteFormError on unreadable input. */
export function formToSite(values: SiteFormValues, previous?: Site): Site {
  const domains = words(values.domains);
  if (domains.length === 0) throw new SiteFormError('domains');
  const redirect = values.redirectPort.trim();
  return {
    cacheRules: parseCacheRules(values.cacheRules, previous?.cacheRules ?? []),
    certificateId: values.certificateId.trim() || '0',
    cname: undefined,
    createdAt: undefined,
    disableReasons: undefined,
    domains,
    httpEnabled: values.httpEnabled,
    httpPorts: values.httpEnabled
      ? parsePorts(values.httpPorts, 'httpPorts')
      : [],
    https: {
      forceHttps: values.forceHttps,
      hsts: values.hsts,
      http2: values.http2,
      redirectPort:
        values.forceHttps && redirect
          ? parsePorts(redirect, 'redirectPort')[0]
          : undefined,
    },
    httpsEnabled: values.httpsEnabled,
    httpsPorts: values.httpsEnabled
      ? parsePorts(values.httpsPorts, 'httpsPorts')
      : [],
    id: previous?.id,
    origin: {
      fixedHost:
        values.hostMode === 'SITE_ORIGIN_HOST_MODE_FIXED'
          ? values.fixedHost.trim()
          : '',
      hostMode: values.hostMode,
      // Default origin ports have no field in the form yet; keep them.
      httpPort: previous?.origin?.httpPort,
      httpsPort: previous?.origin?.httpsPort,
      loadMethod: values.loadMethod,
      protocol: values.protocol,
      servers: parseOrigins(values.origins),
    },
    remark: values.remark,
    revision: previous?.revision,
    status: undefined,
    updatedAt: undefined,
    userId: values.userId.trim() || undefined,
    userPackageId: values.userPackageId.trim() || undefined,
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
    'remark',
  ];
  const same =
    (next.domains ?? []).join('\n').toLowerCase() ===
    (previous.domains ?? []).join('\n').toLowerCase();
  return same ? paths : ['domains', ...paths];
}
