// Website and port forwarding statistics: ranges, figures and chart options shared by both
// portals. / M8-02..04, §9.17

import {
  amountText,
  bandwidthAmount,
  byteAmount,
  pointLabel,
} from './overview';

export const seriesRanges = ['H1', 'H6', 'H12', 'CUSTOM'] as const;
export type SeriesRange = (typeof seriesRanges)[number];

export const rankingRanges = ['M5', 'M10', 'M30', 'H1', 'CUSTOM'] as const;
export type RankingRange = (typeof rankingRanges)[number];

export const siteDimensions = [
  'DOMAIN',
  'URL',
  'TLS_FINGERPRINT',
  'HTTP_FINGERPRINT',
  'USER_AGENT',
  'IP',
  'COUNTRY',
  'PROVINCE',
  'ISP',
  'REFERER',
] as const;
export type SiteDimension = (typeof siteDimensions)[number];

export const portDimensions = [
  'PORT',
  'IP',
  'COUNTRY',
  'PROVINCE',
  'CITY',
  'ISP',
] as const;
export type PortDimension = (typeof portDimensions)[number];

export interface CustomRange {
  from: string;
  to: string;
}

export interface SeriesFilter {
  custom?: CustomRange;
  host?: string;
  port?: number;
  range: SeriesRange;
}

export interface RankingFilter {
  custom?: CustomRange;
  keyword?: string;
  port?: number;
  range: RankingRange;
  userId?: string;
}

/** A custom range is only asked for once both ends are picked. / R-STAT-07 */
export function rangeReady(range: string, custom?: CustomRange) {
  return range !== 'CUSTOM' || !!custom;
}

export function rangeQuery(range: string, custom?: CustomRange) {
  return {
    from: range === 'CUSTOM' ? custom?.from : undefined,
    range,
    to: range === 'CUSTOM' ? custom?.to : undefined,
  };
}

const count = (value: number | string | undefined) => Number(value ?? 0);

export function percentText(
  part: number | string | undefined,
  whole: number | string | undefined,
) {
  const total = count(whole);
  return total ? `${((count(part) / total) * 100).toFixed(2)}%` : '-';
}

export function secondsText(seconds: number) {
  if (seconds >= 1) return `${seconds.toFixed(2)} s`;
  return `${Math.round(seconds * 1000)} ms`;
}

export function averageText(
  sum: number | string | undefined,
  items: number | string | undefined,
) {
  return count(items) ? secondsText(count(sum) / count(items)) : '-';
}

export function countText(value: number) {
  return new Intl.NumberFormat('en-US', { maximumFractionDigits: 2 }).format(
    value,
  );
}

const regionNames = new Intl.DisplayNames(['zh-CN'], { type: 'region' });

/** The Chinese name of a two-letter country code; anything else is shown as it is. */
export function regionName(code: string) {
  if (!/^[A-Z]{2}$/.test(code)) return code;
  return regionNames.of(code) ?? code;
}

let codesByName: Map<string, string> | undefined;

/** The code a typed country name stands for, so that "中国" finds CN. */
export function regionCode(keyword: string) {
  const text = keyword.trim();
  if (!codesByName) {
    codesByName = new Map();
    const letters = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ';
    for (const first of letters) {
      for (const second of letters) {
        const code = `${first}${second}`;
        const name = regionNames.of(code);
        if (name && name !== code && !codesByName.has(name)) {
          codesByName.set(name, code);
        }
      }
    }
  }
  return codesByName.get(text) ?? text;
}

export type StatUnit =
  'bandwidth' | 'bytes' | 'count' | 'percent' | 'rate' | 'seconds';

export function unitText(value: number, unit: StatUnit) {
  switch (unit) {
    case 'bandwidth': {
      return amountText(bandwidthAmount(value));
    }
    case 'bytes': {
      return amountText(byteAmount(value));
    }
    case 'percent': {
      return `${Number(value.toFixed(2))}%`;
    }
    case 'seconds': {
      return secondsText(value);
    }
    default: {
      return countText(value);
    }
  }
}

export interface ChartSeries {
  name: string;
  /** null leaves a gap: there was nothing to measure in that step. */
  values: (null | number)[];
}

export interface Chart {
  key: string;
  series: ChartSeries[];
  unit: StatUnit;
}

export interface TrafficPointData {
  bandwidthBps?: string;
  bytes?: string;
  hitBytes?: string;
  hits?: string;
  originBandwidthBps?: string;
  originBytes?: string;
  originRequests?: string;
  originSeconds?: number;
  originStatus4xx?: string;
  originStatus5xx?: string;
  requests?: string;
  responseSeconds?: number;
  status2xx?: string;
  status3xx?: string;
  status4xx?: string;
  status5xx?: string;
  time?: string;
}

export interface PortPointData {
  bandwidthBps?: string;
  bytesIn?: string;
  bytesOut?: string;
  connections?: string;
  time?: string;
}

export type TrafficTab = 'basic' | 'origin' | 'quality';

const ratio = (part: number, whole: number) =>
  whole ? (part / whole) * 100 : null;
const average = (sum: number, items: number) => (items ? sum / items : null);

/** The charts of one tab of the realtime page. Names are translation keys. / §9.17 */
export function trafficCharts(
  tab: TrafficTab,
  points: TrafficPointData[],
  stepSeconds: number,
): Chart[] {
  const chart = (
    key: string,
    unit: StatUnit,
    ...series: [string, (point: TrafficPointData) => null | number][]
  ): Chart => ({
    key,
    series: series.map(([name, value]) => ({
      name,
      values: points.map((point) => value(point)),
    })),
    unit,
  });
  if (tab === 'basic') {
    return [
      chart('bandwidth', 'bandwidth', [
        'bandwidth',
        (p) => count(p.bandwidthBps),
      ]),
      chart('traffic', 'bytes', ['traffic', (p) => count(p.bytes)]),
      chart('requests', 'count', ['requests', (p) => count(p.requests)]),
      chart('qps', 'rate', [
        'qps',
        (p) => count(p.requests) / (stepSeconds || 60),
      ]),
    ];
  }
  if (tab === 'quality') {
    return [
      chart(
        'hitRate',
        'percent',
        ['requestHitRate', (p) => ratio(count(p.hits), count(p.requests))],
        ['byteHitRate', (p) => ratio(count(p.hitBytes), count(p.bytes))],
      ),
      chart(
        'errors',
        'count',
        ['status4xx', (p) => count(p.status4xx)],
        ['status5xx', (p) => count(p.status5xx)],
      ),
      chart('responseTime', 'seconds', [
        'responseTime',
        (p) => average(count(p.responseSeconds), count(p.requests)),
      ]),
    ];
  }
  return [
    chart('originBandwidth', 'bandwidth', [
      'originBandwidth',
      (p) => count(p.originBandwidthBps),
    ]),
    chart('originTraffic', 'bytes', [
      'originTraffic',
      (p) => count(p.originBytes),
    ]),
    chart('originTime', 'seconds', [
      'originTime',
      (p) => average(count(p.originSeconds), count(p.originRequests)),
    ]),
    chart(
      'originErrors',
      'count',
      ['status4xx', (p) => count(p.originStatus4xx)],
      ['status5xx', (p) => count(p.originStatus5xx)],
    ),
  ];
}

export function portCharts(points: PortPointData[]): Chart[] {
  const values = (value: (point: PortPointData) => number) =>
    points.map((point) => value(point));
  return [
    {
      key: 'bandwidth',
      series: [
        {
          name: 'bandwidth',
          values: values((p) => count(p.bandwidthBps)),
        },
      ],
      unit: 'bandwidth',
    },
    {
      key: 'traffic',
      series: [
        { name: 'bytesOut', values: values((p) => count(p.bytesOut)) },
        { name: 'bytesIn', values: values((p) => count(p.bytesIn)) },
      ],
      unit: 'bytes',
    },
    {
      key: 'connections',
      series: [
        { name: 'connections', values: values((p) => count(p.connections)) },
      ],
      unit: 'count',
    },
  ];
}

// Checked for colour-blind separation and contrast on both themes.
const seriesColors = ['#1677ff', '#eb6834'];

/** A line chart of one or two series on one axis. */
export function statChartOption(
  chart: Chart,
  times: string[],
  stepSeconds: number,
  timeZone: string,
  label: (name: string) => string,
) {
  const several = chart.series.length > 1;
  return {
    color: seriesColors,
    grid: {
      bottom: 4,
      containLabel: true,
      left: 8,
      right: 40,
      top: several ? 32 : 16,
    },
    legend: several ? { right: 8, top: 0 } : undefined,
    series: chart.series.map((series) => ({
      areaStyle: several ? undefined : { opacity: 0.12 },
      data: series.values,
      name: label(series.name),
      // A value between two gaps has no line through it, only its dot shows it.
      showSymbol: series.values.includes(null),
      smooth: true,
      smoothMonotone: 'x' as const,
      symbolSize: 4,
      type: 'line' as const,
    })),
    tooltip: {
      trigger: 'axis' as const,
      valueFormatter: (value: unknown) =>
        value === null || value === undefined || value === '-'
          ? '-'
          : unitText(Number(value), chart.unit),
    },
    xAxis: {
      boundaryGap: false,
      data: times.map((time) => pointLabel(time, stepSeconds, timeZone)),
      type: 'category' as const,
    },
    yAxis: {
      axisLabel: {
        formatter: (value: number) => unitText(value, chart.unit),
      },
      max: chart.unit === 'percent' ? 100 : undefined,
      minInterval: chart.unit === 'count' ? 1 : 0,
      type: 'value' as const,
    },
  };
}
