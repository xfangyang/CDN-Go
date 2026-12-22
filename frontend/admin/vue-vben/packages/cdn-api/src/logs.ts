// Access, port forwarding and WAF logs: ranges, request parameters, downloads and the link from a
// ranking row, shared by both portals. / M8-04/05, §9.17

import type { CustomRange } from './statistics';

import { pointLabel } from './overview';
import { rangeQuery } from './statistics';

export const logRanges = ['M30', 'H1', 'H6', 'H24', 'D7', 'CUSTOM'] as const;
export type LogRange = (typeof logRanges)[number];

export type LogKind = 'ACCESS' | 'STREAM' | 'WAF';

export const cacheStatuses = [
  'HIT',
  'MISS',
  'BYPASS',
  'EXPIRED',
  'STALE',
  'UPDATING',
  'REVALIDATED',
] as const;

/** Only the first this many lines can be paged through; more needs a download. */
export const logPageWindow = 10_000;

export interface LogFilter {
  action?: string;
  attackType?: string;
  cacheStatus?: string;
  clientIp?: string;
  custom?: CustomRange;
  dimension?: string;
  host?: string;
  nodeId?: string;
  port?: number;
  range: LogRange;
  requestId?: string;
  status?: number;
  uri?: string;
  userId?: string;
  value?: string;
}

const conditionNames: Record<LogKind, readonly (keyof LogFilter)[]> = {
  ACCESS: [
    'host',
    'uri',
    'clientIp',
    'status',
    'cacheStatus',
    'nodeId',
    'port',
    'requestId',
    'dimension',
    'value',
    'userId',
  ],
  STREAM: ['clientIp', 'nodeId', 'port', 'userId'],
  WAF: [
    'host',
    'uri',
    'clientIp',
    'nodeId',
    'attackType',
    'action',
    'requestId',
    'userId',
  ],
};

/** The request of one kind of log: its range and the conditions that are filled in. */
export function logQuery(kind: LogKind, filter: LogFilter) {
  const query: Record<string, number | string | undefined> = {
    ...rangeQuery(filter.range, filter.custom),
    kind,
  };
  for (const name of conditionNames[kind]) {
    const value = filter[name];
    const text = typeof value === 'string' ? value.trim() : value;
    if (text) query[name] = text as number | string;
  }
  return query;
}

export interface LogPiece {
  content?: string;
  fileName?: string;
  size?: string;
}

function decode(content: string) {
  const text = atob(content);
  const bytes = new Uint8Array(text.length);
  for (let i = 0; i < text.length; i++) bytes[i] = text.codePointAt(i) ?? 0;
  return bytes;
}

/** Reads a finished file piece by piece until it is whole. */
export async function collectLogFile(
  read: (offset: number) => Promise<LogPiece>,
) {
  const pieces: Uint8Array[] = [];
  let offset = 0;
  let size = 0;
  let name = 'logs.csv.gz';
  do {
    const piece = await read(offset);
    const bytes = decode(piece.content ?? '');
    size = Number(piece.size ?? 0);
    name = piece.fileName || name;
    // A file that shrank or vanished must not loop for ever.
    if (bytes.length === 0 && offset < size) {
      throw new Error('log download ended early');
    }
    pieces.push(bytes);
    offset += bytes.length;
  } while (offset < size);
  return {
    blob: new Blob(pieces as BlobPart[], { type: 'application/gzip' }),
    name,
  };
}

/** Hands a file to the browser's download list. */
export function saveFile(blob: Blob, name: string) {
  const url = URL.createObjectURL(blob);
  const link = document.createElement('a');
  link.href = url;
  link.download = name;
  link.click();
  // Some browsers read the address after the click returns.
  setTimeout(() => URL.revokeObjectURL(url), 30_000);
}

export const downloadColors: Record<string, string> = {
  DONE: 'success',
  EXPIRED: 'default',
  FAILED: 'error',
  PENDING: 'warning',
  RUNNING: 'processing',
};

/** Waiting files are re-read every few seconds. */
export function downloadsUnfinished(items: { status?: string }[] | undefined) {
  return !!items?.some(
    (item) => item.status === 'PENDING' || item.status === 'RUNNING',
  );
}

export interface RankedRow {
  key?: string;
  port?: number;
  userId?: string;
}

/**
 * The log search behind one ranking row, or null when the row cannot be narrowed to: a row of
 * unknown origin or without a host has nothing to search for.
 */
export function rankingLogQuery(
  kind: 'ACCESS' | 'STREAM',
  dimension: string,
  row: RankedRow,
  window: { from?: string; to?: string },
): null | Record<string, string> {
  if (!window.from || !window.to) return null;
  const query: Record<string, string> = { from: window.from, to: window.to };
  if (row.userId && row.userId !== '0') query.userId = row.userId;
  if (kind === 'STREAM') {
    if (dimension === 'PORT' && row.port) {
      query.port = String(row.port);
      return query;
    }
    if (dimension !== 'IP' || !row.key) return null;
    query.clientIp = row.key.replace(/\.\*$/, '.0/24');
    return query;
  }
  if (!row.key) return null;
  query.dimension = dimension;
  query.value = row.key;
  return query;
}

/** The filter a log page starts with when it was opened from a ranking. */
export function filterFromRoute(
  query: Record<string, unknown>,
): Partial<LogFilter> {
  const text = (name: string) =>
    typeof query[name] === 'string' ? (query[name] as string) : undefined;
  const out: Partial<LogFilter> = {};
  const from = text('from');
  const to = text('to');
  if (from && to) {
    out.range = 'CUSTOM';
    out.custom = { from, to };
  }
  for (const name of [
    'clientIp',
    'dimension',
    'host',
    'userId',
    'value',
  ] as const) {
    const value = text(name);
    if (value) out[name] = value;
  }
  const port = Number(text('port'));
  if (port) out.port = port;
  return out;
}

export interface WafTrendData {
  blocked?: string;
  observed?: string;
  time?: string;
}

/** Stacked bars of what the rules blocked and only watched. */
export function wafTrendOption(
  points: WafTrendData[],
  stepSeconds: number,
  timeZone: string,
  labels: { blocked: string; observed: string },
) {
  const series = (name: string, field: 'blocked' | 'observed') => ({
    barMaxWidth: 28,
    data: points.map((point) => Number(point[field] ?? 0)),
    name,
    stack: 'waf',
    type: 'bar' as const,
  });
  return {
    color: ['#eb6834', '#1677ff'],
    grid: { bottom: 4, containLabel: true, left: 8, right: 16, top: 32 },
    legend: { right: 8, top: 0 },
    series: [
      series(labels.blocked, 'blocked'),
      series(labels.observed, 'observed'),
    ],
    tooltip: { trigger: 'axis' as const },
    xAxis: {
      data: points.map((point) =>
        pointLabel(point.time ?? '', stepSeconds, timeZone),
      ),
      type: 'category' as const,
    },
    yAxis: { minInterval: 1, type: 'value' as const },
  };
}
