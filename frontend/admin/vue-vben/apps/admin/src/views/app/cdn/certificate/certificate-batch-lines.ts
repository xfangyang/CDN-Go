// M6-06 批量申请: one certificate per non-empty line; a line's domains are
// separated by whitespace. Keep this file the same in apps/admin and apps/user.
export type CertificateBatchLine = { domains: string[]; line: number };

export const certificateBatchMaxLines = 100;

export function parseCertificateBatchLines(
  raw: string,
): CertificateBatchLine[] {
  return raw
    .split('\n')
    .map((text, index) => ({
      domains: text.trim().split(/\s+/).filter(Boolean),
      line: index + 1,
    }))
    .filter((item) => item.domains.length > 0);
}
