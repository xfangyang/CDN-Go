import type {
  MarketingCategory,
  MarketingFields,
  MarketingKind,
} from '#/api/composables/marketing';

import { dateInputToUTC, formatDateTime } from '@vben/utils';

export const anyPeriod = 'PACKAGE_BILLING_PERIOD_UNSPECIFIED';

export function supportsBillingPeriod(category?: MarketingCategory) {
  return (
    category === 'MARKETING_CATEGORY_NEW' ||
    category === 'MARKETING_CATEGORY_RENEW'
  );
}

function editableFields(
  kind: MarketingKind,
  fields: MarketingFields = {},
): MarketingFields {
  const common = {
    discountType: fields.discountType,
    discountValue: fields.discountValue?.trim() ?? '',
    startsAt: fields.startsAt,
    endsAt: fields.endsAt,
  };
  return kind === 'rules'
    ? {
        ...common,
        name: fields.name?.trim() ?? '',
        category: fields.category,
        duration: supportsBillingPeriod(fields.category)
          ? (fields.duration ?? anyPeriod)
          : anyPeriod,
        priority: fields.priority ?? 0,
        userGroupIds: (fields.userGroupIds ?? []).map((id) => id.trim()).sort(),
      }
    : {
        ...common,
        code: fields.code ?? '',
        minAmount: fields.minAmount?.trim() || '0',
        totalLimit: fields.totalLimit?.trim() || '0',
        perUserLimit: fields.perUserLimit?.trim() || '0',
        categories: [...(fields.categories ?? [])].sort(),
        planIds: [...(fields.planIds ?? [])].sort(),
      };
}

export function marketingFormValues(
  kind: MarketingKind,
  original?: MarketingFields,
) {
  const fields = editableFields(kind, original);
  return {
    ...fields,
    startsAt: fields.startsAt ? formatDateTime(fields.startsAt) : undefined,
    endsAt: fields.endsAt ? formatDateTime(fields.endsAt) : undefined,
  };
}

function toTimestamp(value?: string, original?: string) {
  if (!value) return undefined;
  // Preserve the exact stored instant when the picker value stays the same.
  if (original && value === formatDateTime(original)) return original;
  return dateInputToUTC(value);
}

export function marketingSaveValues(
  kind: MarketingKind,
  form: MarketingFields,
  original?: MarketingFields,
): MarketingFields {
  const next = editableFields(kind, form);
  next.startsAt = toTimestamp(next.startsAt, original?.startsAt);
  next.endsAt = toTimestamp(next.endsAt, original?.endsAt);
  if (!original) return next;

  const before = editableFields(kind, original);
  return Object.fromEntries(
    Object.entries(next).filter(([key, value]) => {
      const previous = before[key as keyof MarketingFields];
      return Array.isArray(previous) && Array.isArray(value)
        ? previous.join(',') !== value.join(',')
        : previous !== value;
    }),
  );
}
