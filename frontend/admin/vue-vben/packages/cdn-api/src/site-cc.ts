// M7-05: the website 访问控制 and CC 防护 tab as plain text, like the other site tabs.
// The server re-validates everything (conditions, limits, groups).
import type {
  cdnservicev1_CcCondition as CcCondition,
  cdnservicev1_SiteCC as SiteCC,
  cdnservicev1_SiteCCException as SiteCCException,
} from './generated/user/cdn/user/service/v1/index';

export type CcCrawler = '' | 'ALLOW' | 'BLOCK';
export type CcBlockMode = '' | 'DROP' | 'PAGE';

/** The form fields of the CC 防护 tab; empty strings mean "follow the global setting". */
export type SiteCCFormValues = {
  aclId: string;
  ccBanSeconds: string;
  ccBlacklist: string;
  ccBlockMode: CcBlockMode;
  ccCookieDomain: string;
  ccCrawler: CcCrawler;
  /** One exception per line: ACTION field op "value" ... [&& field op "value"]. */
  ccExceptions: string;
  ccGroupId: string;
  ccSwitchEnabled: boolean;
  ccSwitchGroupId: string;
  ccSwitchQps: string;
  ccWhitelist: string;
  ccWhitelistSeconds: string;
};

export const emptySiteCCForm = (): SiteCCFormValues => ({
  aclId: '',
  ccBanSeconds: '',
  ccBlacklist: '',
  ccBlockMode: '',
  ccCookieDomain: '',
  ccCrawler: '',
  ccExceptions: '',
  ccGroupId: '',
  ccSwitchEnabled: false,
  ccSwitchGroupId: '',
  ccSwitchQps: '',
  ccWhitelist: '',
  ccWhitelistSeconds: '',
});

/** Thrown with the offending field and 1-based line (0 for a whole field). */
export class SiteCCFormError extends Error {
  constructor(
    readonly field: keyof SiteCCFormValues,
    readonly line = 0,
  ) {
    super(`SITE_FORM_${field}`);
  }
}

/** Actions an exception can take: decide at once, or show a challenge. */
export const siteCCActions = [
  'ALLOW',
  'BLOCK',
  'JS',
  'SHIELD5',
  'CLICK_SIMPLE',
  'SLIDE_SIMPLE',
  'CAPTCHA',
  'ROTATE',
  'CLICK',
  'SLIDE',
] as const;

const operators = new Set([
  'contains',
  'eq',
  'exists',
  'gt',
  'in_cidr',
  'ne',
  'not_contains',
  'not_exists',
  'not_in_cidr',
  'not_regex',
  'prefix',
  'regex',
  'suffix',
]);
const valueless = new Set(['exists', 'not_exists']);
const token = /"(?:[^"\\]|\\.)*"|\S+/g;
const bareValue = /^[^\s"&]+$/;

function lines(text: string): [number, string][] {
  return text
    .split('\n')
    .map((line, index): [number, string] => [index + 1, line.trim()])
    .filter(([, line]) => line && !line.startsWith('#'));
}

function condition(
  words: string[],
  line: number,
  field: keyof SiteCCFormValues,
): CcCondition {
  const [target, op, ...rest] = words;
  if (!target || !op || !operators.has(op))
    throw new SiteCCFormError(field, line);
  const header = target.startsWith('header:');
  const name = header ? target.slice(7) : target;
  if (header && !name) throw new SiteCCFormError(field, line);
  const values = rest.map((word) => {
    if (!word.startsWith('"')) return word;
    try {
      return String(JSON.parse(word));
    } catch {
      throw new SiteCCFormError(field, line);
    }
  });
  if (valueless.has(op) !== (values.length === 0))
    throw new SiteCCFormError(field, line);
  return {
    field: header ? 'header' : name,
    key: header ? name : '',
    op,
    values,
  };
}

/** Reads the exception lines; throws SiteCCFormError with the line of the first mistake. */
export function parseCCExceptions(text: string): SiteCCException[] {
  return lines(text).map(([number, line]) => {
    const words = line.match(token) ?? [];
    const action = words.shift() ?? '';
    if (!(siteCCActions as readonly string[]).includes(action))
      throw new SiteCCFormError('ccExceptions', number);
    const groups: string[][] = [[]];
    for (const word of words) {
      if (word === '&&') groups.push([]);
      else groups.at(-1)?.push(word);
    }
    return {
      action,
      conditions: groups.map((group) =>
        condition(group, number, 'ccExceptions'),
      ),
      name: '',
    };
  });
}

const value = (text: string) =>
  bareValue.test(text) ? text : JSON.stringify(text);

/** The inverse of parseCCExceptions. */
export function formatCCExceptions(items: SiteCCException[] | undefined) {
  return (items ?? [])
    .map((item) => {
      const conditions = (item.conditions ?? []).map((c) =>
        [
          c.field === 'header' ? `header:${c.key ?? ''}` : c.field,
          c.op,
          ...(c.values ?? []).map((v) => value(v)),
        ].join(' '),
      );
      return `${item.action} ${conditions.join(' && ')}`;
    })
    .join('\n');
}

function whole(
  text: string,
  field: keyof SiteCCFormValues,
  min: number,
  max: number,
) {
  const trimmed = text.trim();
  if (!trimmed) return 0;
  const number = Number(trimmed);
  if (!/^\d+$/.test(trimmed) || number < min || number > max)
    throw new SiteCCFormError(field);
  return number;
}

const entries = (text: string) =>
  text
    .split('\n')
    .map((line) => line.trim())
    .filter((line) => line && !line.startsWith('#'));

/** The CC tab of a site, or undefined when no rule group is chosen. */
export function formToSiteCC(values: SiteCCFormValues): SiteCC | undefined {
  // A select that was cleared holds undefined, not an empty string.
  const group = (values.ccGroupId ?? '').trim();
  const switchGroup = (values.ccSwitchGroupId ?? '').trim();
  if (!group) return undefined;
  const switchEnabled = values.ccSwitchEnabled;
  if (switchEnabled && !switchGroup)
    throw new SiteCCFormError('ccSwitchGroupId');
  return {
    banSeconds: whole(values.ccBanSeconds, 'ccBanSeconds', 1, 2_592_000),
    blacklist: entries(values.ccBlacklist),
    blockMode: values.ccBlockMode,
    cookieDomain: values.ccCookieDomain.trim().toLowerCase(),
    crawler: values.ccCrawler,
    exceptions: parseCCExceptions(values.ccExceptions),
    groupId: group,
    switchEnabled,
    switchGroupId: switchEnabled ? switchGroup : '0',
    switchQps: switchEnabled
      ? whole(values.ccSwitchQps, 'ccSwitchQps', 1, 1_000_000)
      : 0,
    whitelist: entries(values.ccWhitelist),
    whitelistSeconds: whole(
      values.ccWhitelistSeconds,
      'ccWhitelistSeconds',
      600,
      604_800,
    ),
  };
}

const idOrEmpty = (id: string | undefined) => (id && id !== '0' ? id : '');
const secondsOrEmpty = (n: number | undefined) => (n ? String(n) : '');

/** The CC and ACL form fields of a stored site. */
export function siteCCToForm(
  aclId: string | undefined,
  cc: SiteCC | undefined,
): SiteCCFormValues {
  return {
    aclId: idOrEmpty(aclId),
    ccBanSeconds: secondsOrEmpty(cc?.banSeconds),
    ccBlacklist: (cc?.blacklist ?? []).join('\n'),
    ccBlockMode: (cc?.blockMode ?? '') as CcBlockMode,
    ccCookieDomain: cc?.cookieDomain ?? '',
    ccCrawler: (cc?.crawler ?? '') as CcCrawler,
    ccExceptions: formatCCExceptions(cc?.exceptions),
    ccGroupId: idOrEmpty(cc?.groupId),
    ccSwitchEnabled: !!cc?.switchEnabled,
    ccSwitchGroupId: idOrEmpty(cc?.switchGroupId),
    ccSwitchQps: secondsOrEmpty(cc?.switchQps),
    ccWhitelist: (cc?.whitelist ?? []).join('\n'),
    ccWhitelistSeconds: secondsOrEmpty(cc?.whitelistSeconds),
  };
}
