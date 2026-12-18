import type { MyBan } from '#/api';

// M7-07 / 导出黑名单: one line per blocked client, ready for a spreadsheet or a firewall list.
const HEADER = 'ip,network,site,reason,rule,banned_at,expires_at';

function field(text: string = ''): string {
  // A value that starts like a formula is kept as text when a spreadsheet opens the file.
  const safe = /^[=+\-@\t\r]/.test(text) ? `'${text}` : text;
  return /[",\n\r]/.test(safe) ? `"${safe.replaceAll('"', '""')}"` : safe;
}

function instant(value: unknown): string {
  return typeof value === 'string' ? value : '';
}

export function blacklistCsv(items: MyBan[]): string {
  const lines = items.map((item) =>
    [
      field(item.ip),
      field(item.network),
      field(item.siteDomain),
      field(item.reason),
      field(item.ruleRef),
      field(instant(item.bannedAt)),
      field(instant(item.expiresAt)),
    ].join(','),
  );
  return `${[HEADER, ...lines].join('\n')}\n`;
}
