// 拉黑日志的“规则”列：节点上报的是内部标识，这里换成能看懂的说法。
// The block log's rule column: nodes report internal ids; show something readable.

/** Site custom challenge rules get ids from this base upwards (master: siteCCExceptionRuleBase). */
const SITE_RULE_BASE = 9_000_000_000_000_000_000n;

type Translate = (key: string, values: Record<string, string>) => string;

export function formatRuleRef(ref: string | undefined, t: Translate) {
  if (!ref || ref === '-') return '';
  if (ref === 'waf:auto') return t('ban.refWafAuto', {});
  if (ref.startsWith('waf:')) return t('ban.refWaf', { id: ref.slice(4) });
  // x<n>: the n-th custom rule of the site, deciding block.
  const custom = /^x(\d+)$/.exec(ref);
  if (custom) return t('ban.refSite', { n: String(custom[1]) });
  if (!/^\d+$/.test(ref)) return ref;
  const id = BigInt(ref);
  if (id >= SITE_RULE_BASE) {
    return t('ban.refSite', { n: String(id - SITE_RULE_BASE + 1n) });
  }
  return t('ban.refRule', { id: ref });
}
