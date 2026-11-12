import type {
  cdnservicev1_ApplyPackageChangeRequest as ApplyRequest,
  cdnservicev1_PackageChangeResult as ChangeResult,
  cdnservicev1_PackageChangeQuote as Quote,
  cdnservicev1_PackageChangeViolation as Violation,
} from './generated/admin/cdn/admin/service/v1/index';

export type { ChangeResult, Violation as PackageChangeViolation };

export const changeQuoteChanged = 'PACKAGE_CHANGE_QUOTE_CHANGED';
export const changeResourcesUnsupported =
  'PACKAGE_CHANGE_RESOURCES_UNSUPPORTED';

const moneyFields = [
  'chargedAmount',
  'difference',
  'newCost',
  'refundedAmount',
  'remainingValue',
  'termAmount',
] as const;
type MoneyField = (typeof moneyFields)[number];
type ChangeSelection = { id: string; targetPlanId: string; waive: boolean };
type ExecutableQuote = ChangeSelection &
  Required<
    Pick<Quote, 'confirmation' | 'cycle' | 'mode' | 'revision' | MoneyField>
  >;
export type PackageChangeReview = {
  quote: ExecutableQuote;
  targetName: string;
};

const cycles = new Set([
  'PACKAGE_BILLING_PERIOD_MONTH',
  'PACKAGE_BILLING_PERIOD_QUARTER',
  'PACKAGE_BILLING_PERIOD_YEAR',
]);
const modes = new Set(['BACKUP', 'NONE', 'PRIMARY']);
const exactDecimal = /^-?\d+(?:\.\d{1,6})?$/;

function record(value: unknown) {
  return value && typeof value === 'object'
    ? (value as Record<string, unknown>)
    : undefined;
}

function isCentAmount(value: unknown, signed: boolean) {
  return (
    typeof value === 'string' &&
    exactDecimal.test(value) &&
    (signed || !value.startsWith('-')) &&
    !/[1-9]/.test((value.split('.')[1] ?? '').slice(2))
  );
}

export function formatPackageChangeAmount(value?: string) {
  if (typeof value !== 'string' || !exactDecimal.test(value)) return '—';
  const [whole = '0', fraction = ''] = value.replace(/^-/, '').split('.');
  const padded = fraction.padEnd(3, '0');
  const cents =
    BigInt(whole) * 100n +
    BigInt(padded.slice(0, 2)) +
    (padded.charAt(2) >= '5' ? 1n : 0n);
  const sign = value.startsWith('-') && cents > 0n ? '-' : '';
  return `${sign}${cents / 100n}.${String(cents % 100n).padStart(2, '0')} USDT`;
}

function checkedViolations(value: unknown): Violation[] {
  if (value === undefined) return [];
  if (!Array.isArray(value))
    throw new Error('INVALID_PACKAGE_CHANGE_VIOLATIONS');
  return value.map((item: unknown) => {
    const violation = record(item);
    if (
      !violation ||
      typeof violation.code !== 'string' ||
      !violation.code ||
      (violation.used !== undefined &&
        (typeof violation.used !== 'string' ||
          !/^\d+$/.test(violation.used))) ||
      (violation.limit !== undefined &&
        (typeof violation.limit !== 'number' ||
          !Number.isInteger(violation.limit) ||
          violation.limit < 0))
    ) {
      throw new Error('INVALID_PACKAGE_CHANGE_VIOLATIONS');
    }
    return violation as Violation;
  });
}

export function checkedPackageChangeQuote(
  value: unknown,
  selection: ChangeSelection,
): { quote?: ExecutableQuote; violations: Violation[] } {
  const quote = record(value);
  if (
    !quote ||
    quote.id !== selection.id ||
    quote.targetPlanId !== selection.targetPlanId ||
    typeof quote.revision !== 'string' ||
    !/^[1-9]\d*$/.test(quote.revision) ||
    typeof quote.mode !== 'string' ||
    !modes.has(quote.mode)
  ) {
    throw new Error('INVALID_PACKAGE_CHANGE_QUOTE');
  }
  const violations = checkedViolations(quote.violations);
  if (violations.length > 0) return { violations };
  if (
    (quote.waive ?? false) !== selection.waive ||
    typeof quote.cycle !== 'string' ||
    !cycles.has(quote.cycle) ||
    typeof quote.confirmation !== 'string' ||
    !quote.confirmation ||
    moneyFields.some(
      (field) => !isCentAmount(quote[field], field === 'difference'),
    )
  ) {
    throw new Error('INVALID_PACKAGE_CHANGE_QUOTE');
  }
  return {
    quote: { ...quote, waive: selection.waive } as ExecutableQuote,
    violations,
  };
}

export function packageChangeFailure(error: unknown) {
  const body = record(error);
  const status = body?.status ?? body?.code;
  const reason = body?.reason;
  const metadata = record(body?.metadata);
  return {
    metadata,
    reason: typeof reason === 'string' ? reason : undefined,
    status: typeof status === 'number' ? status : undefined,
  };
}

const labelValues = {
  cycle: cycles,
  mode: modes,
  resource: new Set([
    'CERTIFICATES',
    'CUSTOM_CC',
    'DOMAINS',
    'HTTP3',
    'L2',
    'NONSTD_PORTS',
    'ROOT_DOMAINS',
    'STREAM_PORTS',
    'WAF',
    'WEBSITES',
    'WEBSOCKET',
  ]),
  source: new Set([
    'USER_PACKAGE_TERM_SOURCE_ADMIN',
    'USER_PACKAGE_TERM_SOURCE_CHANGE',
    'USER_PACKAGE_TERM_SOURCE_NEW',
    'USER_PACKAGE_TERM_SOURCE_RENEW',
  ]),
  status: new Set([
    'CANCELLED',
    'COMPLETED',
    'DRAINING',
    'FAILED',
    'PUBLISHING',
    'SWITCHING_DNS',
  ]),
};

export function packageChangeLabel(
  group: keyof typeof labelValues,
  value?: string,
) {
  return value && labelValues[group].has(value)
    ? `packageChange.${group}.${value}`
    : 'packageChange.unknown';
}

export function packageCanChange(
  status?: string,
  reasons: readonly string[] = [],
) {
  const exhausted = 'USER_PACKAGE_DISABLE_REASON_TRAFFIC_EXHAUSTED';
  if (reasons.some((reason) => reason !== exhausted)) return false;
  return (
    status === 'USER_PACKAGE_STATUS_ACTIVE' ||
    (status === 'USER_PACKAGE_STATUS_DISABLED' && reasons.includes(exhausted))
  );
}

export function packageChangeErrorKey(
  error: unknown,
  fallback: 'apply' | 'quote',
) {
  const { reason, status } = packageChangeFailure(error);
  const known = {
    FINANCE_ERROR_REASON_INSUFFICIENT_BALANCE: 'balance',
    PACKAGE_CHANGE_IN_PROGRESS: 'inProgress',
    PACKAGE_CHANGE_SOURCE_UNAVAILABLE: 'source',
    PACKAGE_CHANGE_SWITCH_UNAVAILABLE: 'target',
    PACKAGE_CHANGE_TARGET_UNAVAILABLE: 'target',
    PACKAGE_CHANGE_TARGET_UNPRICED: 'target',
  };
  if (status === 401 || status === 403) return 'packageChange.errors.denied';
  const key =
    reason && Object.hasOwn(known, reason)
      ? known[reason as keyof typeof known]
      : fallback;
  return `packageChange.errors.${key}`;
}

// Metadata is kept out of logged errors because a replacement quote contains
// a new confirmation token.
function parseChangeMetadata(value: unknown): unknown {
  if (typeof value !== 'string')
    throw new Error('INVALID_PACKAGE_CHANGE_METADATA');
  try {
    return JSON.parse(value);
  } catch {
    throw new Error('INVALID_PACKAGE_CHANGE_METADATA');
  }
}

export function replacementPackageChangeQuote(
  error: unknown,
  review: PackageChangeReview,
) {
  const { metadata, reason, status } = packageChangeFailure(error);
  if (status !== 409 || reason !== changeQuoteChanged) return undefined;
  return checkedPackageChangeQuote(
    parseChangeMetadata(metadata?.quote),
    review.quote,
  );
}

export function changedPackageViolations(error: unknown) {
  const { metadata, reason, status } = packageChangeFailure(error);
  if (status !== 409 || reason !== changeResourcesUnsupported) return undefined;
  return checkedViolations(parseChangeMetadata(metadata?.violations));
}

type Attempt = {
  inFlight: boolean;
  key: string;
  request: ApplyRequest;
  review: PackageChangeReview;
  uncertain: boolean;
};

function definitiveFailure(error: unknown, uncertain: boolean) {
  const { reason, status } = packageChangeFailure(error);
  if (status === undefined || status < 400 || status >= 500 || status === 408)
    return false;
  if (uncertain && [401, 403, 404].includes(status)) return false;
  return !reason || !/IDEMPOTENCY_(?:CONFLICT|IN_PROGRESS)$/.test(reason);
}

export function createPackageChangeAttempts() {
  const attempts = new Map<string, Attempt>();
  return {
    pending(scope: string) {
      return attempts.get(scope)?.review;
    },
    async submit(
      scope: string,
      review: PackageChangeReview,
      send: (request: ApplyRequest, key: string) => Promise<ChangeResult>,
    ) {
      const previous = attempts.get(scope);
      if (previous && (previous.inFlight || previous.review !== review)) {
        throw new Error('PACKAGE_CHANGE_RESULT_UNCERTAIN');
      }
      const { confirmation, id, revision, targetPlanId, waive } = review.quote;
      const attempt = previous ?? {
        inFlight: false,
        key: crypto.randomUUID(),
        request: { confirmation, id, revision, targetPlanId, waive },
        review,
        uncertain: false,
      };
      attempt.inFlight = true;
      attempts.set(scope, attempt);
      try {
        const result = await send(attempt.request, attempt.key);
        if (
          !result.orderId ||
          !result.term?.id ||
          !result.change?.id ||
          result.change.toPlanId !== targetPlanId
        ) {
          throw new Error('PACKAGE_CHANGE_RESULT_MISSING');
        }
        attempts.delete(scope);
        return result;
      } catch (error) {
        if (definitiveFailure(error, attempt.uncertain)) attempts.delete(scope);
        else attempt.uncertain = true;
        throw error;
      } finally {
        attempt.inFlight = false;
      }
    },
  };
}
