import { systemMessageTypes } from '../../../../utils/notification-types';

export const systemSectionKeys: Record<string, string[]> = {
  site: ['name', 'logo', 'adminDomain', 'userDomain', 'timeZone'],
  retention: [
    'accessLogDays',
    'wafLogDays',
    'banHistoryDays',
    'nodeMonitorDays',
    'minuteStatsDays',
  ],
  sms: ['provider', 'sender'],
  acme: ['email', 'zerosslEabKid'],
  misc: ['arrearsStopEnabled', 'attackQpsThreshold'],
};
// Sections that store one write-only secret (the ACME one is the ZeroSSL EAB HMAC).
export const secretSections = new Set(['acme', 'sms']);
export function systemFormValues(
  section: string,
  values: Record<string, unknown>,
) {
  if (section !== 'notification') return { ...values, secret: '' };
  const templates = (values.templates || {}) as Record<
    string,
    Record<string, string>
  >;
  return Object.fromEntries(
    systemMessageTypes.flatMap((type) =>
      ['subject', 'content', 'smsTemplateId'].map((field) => [
        `${type}_${field}`,
        templates[type]?.[field] || '',
      ]),
    ),
  );
}
export function changedSystemValues(
  section: string,
  current: Record<string, unknown>,
  previous: Record<string, unknown>,
) {
  if (section === 'notification') {
    const templates = Object.fromEntries(
      systemMessageTypes.map((type) => [
        type,
        Object.fromEntries(
          ['subject', 'content', 'smsTemplateId'].map((field) => [
            field,
            String(current[`${type}_${field}`] || ''),
          ]),
        ),
      ]),
    );
    return JSON.stringify(templates) ===
      JSON.stringify(previous.templates || {})
      ? {}
      : { templates };
  }
  return Object.fromEntries(
    (systemSectionKeys[section] || [])
      .filter(
        (key) =>
          !(
            section === 'site' && ['adminDomain', 'userDomain'].includes(key)
          ) &&
          current[key] !== undefined &&
          current[key] !== null &&
          JSON.stringify(current[key]) !== JSON.stringify(previous[key]),
      )
      .map((key) => [key, current[key]]),
  );
}
