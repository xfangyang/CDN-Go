// M7-10: the website WAF 防护 tab as plain text and simple fields, like the CC tab. The server
// re-validates everything (conditions, limits, libraries, the package permission). / §9.14
import type {
  cdnservicev1_SiteWaf as SiteWaf,
  cdnservicev1_WafCondition as WafCondition,
  cdnservicev1_WafRule as WafRule,
} from './generated/user/cdn/user/service/v1/index';

export type WafModuleMode = 'disabled' | 'observe' | 'protect';

/** The ten built-in modules in the order they run. */
export const wafModuleIds = [
  'sqli',
  'xss',
  'file_upload',
  'file_include',
  'cmd_injection',
  'java_code',
  'java_deserialization',
  'php_code',
  'php_deserialization',
  'ssti',
] as const;
export const wafModuleModes: WafModuleMode[] = [
  'protect',
  'observe',
  'disabled',
];

/** Recommended automatic ban, §9.14. */
export const wafAutoBanDefaults = {
  banSeconds: '600',
  threshold: '20',
  windowSeconds: '60',
} as const;

export type SiteWAFFormValues = {
  /** One allow rule per line: field[:key][|transform] op "value" ... [&& ...] [|| ...]. */
  wafAllow: string;
  wafAutoBanEnabled: boolean;
  wafAutoBanSeconds: string;
  wafAutoBanThreshold: string;
  wafAutoBanWindow: string;
  wafEnabled: boolean;
  /** Library ids in the order they run. */
  wafLibraryIds: string[];
  /** Module id to mode; all protect unless changed. */
  wafModules: Record<string, WafModuleMode>;
};

export const allWafModules = (mode: WafModuleMode) =>
  Object.fromEntries(wafModuleIds.map((id) => [id, mode])) as Record<
    string,
    WafModuleMode
  >;

export const emptySiteWAFForm = (): SiteWAFFormValues => ({
  wafAllow: '',
  wafAutoBanEnabled: false,
  wafAutoBanSeconds: wafAutoBanDefaults.banSeconds,
  wafAutoBanThreshold: wafAutoBanDefaults.threshold,
  wafAutoBanWindow: wafAutoBanDefaults.windowSeconds,
  wafEnabled: false,
  wafLibraryIds: [],
  wafModules: allWafModules('protect'),
});

/** Thrown with the offending field and 1-based line (0 for a whole field). */
export class SiteWAFFormError extends Error {
  constructor(
    readonly field: keyof SiteWAFFormValues,
    readonly line = 0,
  ) {
    super(`SITE_FORM_${field}`);
  }
}

const token = /"(?:[^"\\]|\\.)*"|\S+/g;
const bareValue = /^[^\s"&|]+$/;
const identifier = /^[a-z_]+$/;
const keyed = new Set(['arg', 'cookie', 'header']);
const valueless = new Set(['exists', 'not_exists']);

function condition(words: string[], line: number): WafCondition {
  const [target, op, ...rest] = words;
  if (!target || !op || !identifier.test(op))
    throw new SiteWAFFormError('wafAllow', line);
  const [name = '', ...transform] = target.split('|');
  const colon = name.indexOf(':');
  const field = colon === -1 ? name : name.slice(0, colon);
  const key = colon === -1 ? '' : name.slice(colon + 1);
  if (!identifier.test(field) || keyed.has(field) !== (colon !== -1))
    throw new SiteWAFFormError('wafAllow', line);
  if (keyed.has(field) && !key) throw new SiteWAFFormError('wafAllow', line);
  const value = rest.map((word) => {
    if (!word.startsWith('"')) return word;
    try {
      return String(JSON.parse(word));
    } catch {
      throw new SiteWAFFormError('wafAllow', line);
    }
  });
  if (valueless.has(op) !== (value.length === 0))
    throw new SiteWAFFormError('wafAllow', line);
  return { field, key, op, transform, value };
}

/** Reads the allow rule lines; throws SiteWAFFormError with the line of the first mistake. */
export function parseWAFAllow(text: string): WafRule[] {
  return text
    .split('\n')
    .map((line, index): [number, string] => [index + 1, line.trim()])
    .filter(([, line]) => line && !line.startsWith('#'))
    .map(([number, line], index) => {
      const groups: string[][][] = [[[]]];
      for (const word of line.match(token) ?? []) {
        if (word === '||') groups.push([[]]);
        else if (word === '&&') groups.at(-1)?.push([]);
        else groups.at(-1)?.at(-1)?.push(word);
      }
      return {
        action: 'pass',
        actionConfig: { location: '', status: 0 },
        enable: true,
        id: '',
        matcherGroups: groups.map((group) => ({
          matcher: group.map((words) => condition(words, number)),
        })),
        name: `allow ${index + 1}`,
        source: 'MANUAL',
      };
    });
}

const quoted = (text: string) =>
  bareValue.test(text) ? text : JSON.stringify(text);

/** The inverse of parseWAFAllow. */
export function formatWAFAllow(rules: undefined | WafRule[]) {
  return (rules ?? [])
    .map((rule) =>
      (rule.matcherGroups ?? [])
        .map((group) =>
          (group.matcher ?? [])
            .map((c) =>
              [
                [
                  c.key ? `${c.field}:${c.key}` : c.field,
                  ...(c.transform ?? []),
                ].join('|'),
                c.op,
                ...(c.value ?? []).map((v) => quoted(v)),
              ].join(' '),
            )
            .join(' && '),
        )
        .join(' || '),
    )
    .join('\n');
}

function whole(
  text: string,
  field: keyof SiteWAFFormValues,
  min: number,
  max: number,
) {
  const trimmed = text.trim();
  if (!/^\d+$/.test(trimmed) || Number(trimmed) < min || Number(trimmed) > max)
    throw new SiteWAFFormError(field);
  return Number(trimmed);
}

/** The WAF tab of a site; undefined when nothing is configured (the server clears the tab). */
export function formToSiteWAF(values: SiteWAFFormValues): SiteWaf | undefined {
  const modules = Object.fromEntries(
    wafModuleIds
      .filter((id) => (values.wafModules[id] ?? 'protect') !== 'protect')
      .map((id) => [id, values.wafModules[id] as string]),
  );
  const allow = parseWAFAllow(values.wafAllow);
  const ban = values.wafAutoBanEnabled;
  if (
    !values.wafEnabled &&
    !ban &&
    allow.length === 0 &&
    values.wafLibraryIds.length === 0 &&
    Object.keys(modules).length === 0
  )
    return undefined;
  return {
    allow,
    autoBanEnabled: ban,
    autoBanSeconds: ban
      ? whole(values.wafAutoBanSeconds, 'wafAutoBanSeconds', 10, 86_400)
      : 0,
    autoBanThreshold: ban
      ? whole(values.wafAutoBanThreshold, 'wafAutoBanThreshold', 1, 100_000)
      : 0,
    autoBanWindowSeconds: ban
      ? whole(values.wafAutoBanWindow, 'wafAutoBanWindow', 10, 3600)
      : 0,
    enabled: values.wafEnabled,
    libraryIds: [...values.wafLibraryIds],
    modules,
  };
}

const orDefault = (n: number | undefined, fallback: string) =>
  n ? String(n) : fallback;

/** The WAF form fields of a stored site. */
export function siteWAFToForm(waf: SiteWaf | undefined): SiteWAFFormValues {
  return {
    wafAllow: formatWAFAllow(waf?.allow),
    wafAutoBanEnabled: !!waf?.autoBanEnabled,
    wafAutoBanSeconds: orDefault(
      waf?.autoBanSeconds,
      wafAutoBanDefaults.banSeconds,
    ),
    wafAutoBanThreshold: orDefault(
      waf?.autoBanThreshold,
      wafAutoBanDefaults.threshold,
    ),
    wafAutoBanWindow: orDefault(
      waf?.autoBanWindowSeconds,
      wafAutoBanDefaults.windowSeconds,
    ),
    wafEnabled: !!waf?.enabled,
    wafLibraryIds: [...(waf?.libraryIds ?? [])],
    wafModules: {
      ...allWafModules('protect'),
      ...(waf?.modules as Record<string, WafModuleMode> | undefined),
    },
  };
}
