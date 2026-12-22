// Service overview: units, comparisons and chart options shared by both portals. / M8-06

export const overviewRanges = [
  'M5',
  'M30',
  'H1',
  'TODAY',
  'YESTERDAY',
  'D7',
  'D30',
  'CUSTOM',
] as const;
export type OverviewRange = (typeof overviewRanges)[number];

export const overviewMetrics = [
  'bandwidth',
  'requests',
  'bytes',
  'bannedIps',
] as const;
export type OverviewMetric = (typeof overviewMetrics)[number];

export const overviewDimensions = ['DOMAIN', 'URL', 'IP', 'COUNTRY'] as const;
export type OverviewDimension = (typeof overviewDimensions)[number];

export interface Amount {
  unit: string;
  value: string;
}

function scaled(input: number, base: number, units: string[]): Amount {
  let value = input;
  let index = 0;
  while (value >= base && index < units.length - 1) {
    value /= base;
    index += 1;
  }
  const text = index === 0 ? String(Math.round(value)) : value.toFixed(2);
  return { unit: units[index] ?? '', value: text };
}

/** Bytes in binary steps, the way the node counts them. */
export function byteAmount(bytes: number | string | undefined): Amount {
  return scaled(Number(bytes ?? 0), 1024, ['B', 'KB', 'MB', 'GB', 'TB', 'PB']);
}

/** Bits per second in decimal steps, the way bandwidth is sold. */
export function bandwidthAmount(bps: number | string | undefined): Amount {
  return scaled(Number(bps ?? 0), 1000, [
    'bps',
    'Kbps',
    'Mbps',
    'Gbps',
    'Tbps',
  ]);
}

export function amountText(amount: Amount): string {
  return `${amount.value} ${amount.unit}`;
}

/** A decimal amount from the server without trailing zeros. */
export function moneyText(value: string | undefined): string {
  if (!value) return '0';
  return value.includes('.') ? value.replace(/\.?0+$/, '') : value;
}

export type Change =
  { kind: 'down' | 'up'; percent: string } | { kind: 'flat' | 'new' };

/** How a figure moved against the comparison window. Growth from nothing is "new". */
export function change(
  current: number | string | undefined,
  previous: number | string | undefined,
): Change {
  const now = Number(current ?? 0);
  const before = Number(previous ?? 0);
  if (now === before) return { kind: 'flat' };
  if (before === 0) return { kind: 'new' };
  const percent = (Math.abs(now - before) / before) * 100;
  return {
    kind: now > before ? 'up' : 'down',
    percent: `${percent >= 100 ? Math.round(percent) : percent.toFixed(1)}%`,
  };
}

/** Axis label of a point in the site's time zone: the time within a day, the date across days. */
export function pointLabel(
  time: string,
  stepSeconds: number,
  timeZone: string,
): string {
  const options: Intl.DateTimeFormatOptions =
    stepSeconds >= 86_400
      ? { day: '2-digit', month: '2-digit' }
      : {
          day: '2-digit',
          hour: '2-digit',
          hour12: false,
          minute: '2-digit',
          month: '2-digit',
        };
  return new Intl.DateTimeFormat('zh-CN', { ...options, timeZone }).format(
    new Date(time),
  );
}

/** A moment in the site's time zone, to the second; empty when there is none. */
export function dateTimeText(time: string | undefined, timeZone?: string) {
  if (!time) return '';
  return new Intl.DateTimeFormat('sv-SE', {
    dateStyle: 'short',
    timeStyle: 'medium',
    timeZone: timeZone || 'Asia/Shanghai',
  }).format(new Date(time));
}

export interface OverviewTrendPoint {
  bandwidthBps?: string;
  bannedIps?: string;
  bytes?: string;
  requests?: string;
  time?: string;
}

const trendValue = (point: OverviewTrendPoint, metric: OverviewMetric) =>
  Number(
    {
      bandwidth: point.bandwidthBps,
      bannedIps: point.bannedIps,
      bytes: point.bytes,
      requests: point.requests,
    }[metric] ?? 0,
  );

export function metricText(value: number, metric: OverviewMetric): string {
  if (metric === 'bandwidth') return amountText(bandwidthAmount(value));
  if (metric === 'bytes') return amountText(byteAmount(value));
  return String(Math.round(value));
}

/** The area chart of one metric over a window. */
export function trendOption(
  points: OverviewTrendPoint[],
  metric: OverviewMetric,
  stepSeconds: number,
  timeZone: string,
  name: string,
) {
  return {
    color: ['#1677ff'],
    // 右侧留白：最后一个时间标签以末点居中，containLabel 不为它留位。
    grid: { bottom: 4, containLabel: true, left: 8, right: 40, top: 16 },
    series: [
      {
        areaStyle: { opacity: 0.12 },
        data: points.map((point) => trendValue(point, metric)),
        name,
        showSymbol: false,
        smooth: true,
        smoothMonotone: 'x' as const,
        type: 'line' as const,
      },
    ],
    tooltip: {
      trigger: 'axis' as const,
      valueFormatter: (value: unknown) => metricText(Number(value), metric),
    },
    xAxis: {
      boundaryGap: false,
      data: points.map((point) =>
        pointLabel(point.time ?? '', stepSeconds, timeZone),
      ),
      type: 'category' as const,
    },
    yAxis: {
      axisLabel: {
        formatter: (value: number) => metricText(value, metric),
      },
      minInterval: metric === 'requests' || metric === 'bannedIps' ? 1 : 0,
      type: 'value' as const,
    },
  };
}

/** A small daily line, used for the operations figures. */
export function dailyOption(
  dates: string[],
  values: number[],
  color: string,
  name: string,
) {
  return {
    color: [color],
    grid: { bottom: 0, containLabel: true, left: 4, right: 8, top: 12 },
    series: [
      {
        areaStyle: { opacity: 0.08 },
        data: values,
        name,
        smooth: true,
        smoothMonotone: 'x' as const,
        symbolSize: 6,
        type: 'line' as const,
      },
    ],
    tooltip: { trigger: 'axis' as const },
    xAxis: {
      data: dates.map((date) => date.slice(5)),
      type: 'category' as const,
    },
    yAxis: { minInterval: 1, splitNumber: 3, type: 'value' as const },
  };
}
