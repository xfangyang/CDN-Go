// M6-09 四层转发: text forms for origins and ACL rules.
// Keep this file the same in apps/admin and apps/user.

export type StreamOriginInput = { ip: string; port: number; weight: number };
export type StreamACLInput = {
  action: 'STREAM_ACL_ACTION_ALLOW' | 'STREAM_ACL_ACTION_DENY';
  cidr: string;
};

function port(value: string) {
  const n = Number(value);
  if (!/^\d+$/.test(value) || n < 1 || n > 65_535) {
    throw new Error('STREAM_ORIGIN_FORMAT');
  }
  return n;
}

/**
 * One origin per line: "IP", "IP:端口" or "IP:端口 权重". A line without a
 * port uses defaultPort. The server checks the addresses again.
 */
export function parseStreamOrigins(text: string, defaultPort?: number) {
  const out: StreamOriginInput[] = [];
  for (const raw of text.split(/\r?\n/)) {
    const line = raw.trim();
    if (!line) continue;
    const [address = '', weight, extra] = line.split(/\s+/);
    if (extra !== undefined) throw new Error('STREAM_ORIGIN_FORMAT');
    const [ip = '', portText] = address.split(':');
    const resolved = portText === undefined ? defaultPort : port(portText);
    if (!ip || resolved === undefined) throw new Error('STREAM_ORIGIN_FORMAT');
    out.push({
      ip,
      port: resolved,
      weight: weight === undefined ? 1 : port(weight),
    });
  }
  if (out.length === 0) throw new Error('STREAM_ORIGIN_FORMAT');
  return out;
}

export function formatStreamOrigins(
  origins: { ip?: string; port?: number; weight?: number }[] = [],
) {
  return origins
    .map(
      (o) =>
        `${o.ip}:${o.port}${o.weight && o.weight > 1 ? ` ${o.weight}` : ''}`,
    )
    .join('\n');
}

/** One rule per line, matched in order: "allow 192.0.2.0/24" or "deny 192.0.2.7". */
export function parseStreamACL(text: string) {
  const out: StreamACLInput[] = [];
  for (const raw of text.split(/\r?\n/)) {
    const line = raw.trim();
    if (!line) continue;
    const [verb = '', cidr, extra] = line.split(/\s+/);
    const action = verb.toLowerCase();
    if (
      !cidr ||
      extra !== undefined ||
      (action !== 'allow' && action !== 'deny')
    ) {
      throw new Error('STREAM_ACL_FORMAT');
    }
    out.push({
      action:
        action === 'allow'
          ? 'STREAM_ACL_ACTION_ALLOW'
          : 'STREAM_ACL_ACTION_DENY',
      cidr,
    });
  }
  return out;
}

export function formatStreamACL(
  rules: { action?: string; cidr?: string }[] = [],
) {
  return rules
    .map(
      (r) =>
        `${r.action === 'STREAM_ACL_ACTION_DENY' ? 'deny' : 'allow'} ${r.cidr}`,
    )
    .join('\n');
}

export type StreamOption = { label: string; value: string };

/** The portal-neutral row the shared page reads. */
export type StreamRow = {
  aclIpRules?: { action?: string; cidr?: string }[];
  balance?: string;
  cname?: string;
  connLimitPerIp?: number;
  disableReasons?: string[];
  groupId?: string;
  id?: string;
  listen?: string;
  origins?: { ip?: string; port?: number; weight?: number }[];
  proxyProtocol?: boolean;
  remark?: string;
  revision?: string;
  status?: string;
  userId?: string;
  userPackageId?: string;
};

/** Writable fields; the adapter fills the generated request types. */
export type StreamInput = {
  aclIpRules?: StreamACLInput[];
  balance?: string;
  connLimitPerIp?: number;
  groupId?: string;
  listen?: string;
  origins?: StreamOriginInput[];
  proxyProtocol?: boolean;
  remark?: string;
  userId?: string;
  userPackageId?: string;
};

export type StreamDefaultsInput = {
  balance: string;
  protocol: string;
  proxyProtocol: boolean;
  userId?: string;
};

export type StreamBatchResult = {
  id?: string;
  line?: number;
  listen?: string;
  message?: string;
  reason?: string;
};

/** Each portal supplies these calls; the admin portal passes owner IDs. */
export type StreamApi = {
  batchCreate: (request: {
    continueOnError: boolean;
    groupId?: string;
    lines: string;
    userId?: string;
    userPackageId: string;
  }) => Promise<{ results?: StreamBatchResult[] }>;
  batchUpdate: (
    rows: StreamRow[],
    data: StreamInput,
    paths: string[],
  ) => Promise<{ results?: StreamBatchResult[] }>;
  create: (data: StreamInput) => Promise<unknown>;
  createGroup: (name: string, userId?: string) => Promise<unknown>;
  getDefaults: (userId?: string) => Promise<StreamDefaultsInput>;
  list: (request: {
    groupId?: string;
    page: number;
    pageSize: number;
    port?: number;
    userId?: string;
  }) => Promise<{ items: StreamRow[]; total: number }>;
  listGroups: (
    userId?: string,
  ) => Promise<
    { id?: string; name?: string; streamCount?: string; userId?: string }[]
  >;
  /** User portal only: the caller's packages for pickers. */
  packages?: () => Promise<StreamOption[]>;
  remove: (row: StreamRow) => Promise<unknown>;
  removeGroup: (id: string) => Promise<unknown>;
  renameGroup: (id: string, name: string) => Promise<unknown>;
  setEnabled: (row: StreamRow, enabled: boolean) => Promise<unknown>;
  update: (
    row: StreamRow,
    data: StreamInput,
    paths: string[],
  ) => Promise<unknown>;
  updateDefaults: (data: StreamDefaultsInput) => Promise<unknown>;
};
