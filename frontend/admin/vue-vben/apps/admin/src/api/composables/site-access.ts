// M7-05: the ACLs and CC rule groups a site may pick, for the site editor. A site can use
// system objects and its owner's own; the admin portal lists the two separately.
import { cdnApiClient } from '#/api/cdn-client';

export type SiteAccessChoice = { label: string; value: string };

/** Enabled ACLs and rule groups: system ones first, then the owner's own (when the owner is known). */
export async function fetchSiteAccessChoices(
  userId: string | undefined,
  systemLabel: string,
) {
  const owner = userId && /^[1-9]\d*$/.test(userId) ? userId : undefined;
  const [systemAcls, ownAcls, systemGroups, ownGroups] = await Promise.all([
    cdnApiClient.aclService.List({}),
    owner ? cdnApiClient.aclService.List({ userId: owner }) : undefined,
    cdnApiClient.ccService.ListRuleGroups({}),
    owner
      ? cdnApiClient.ccService.ListRuleGroups({ userId: owner })
      : undefined,
  ]);
  const pick = (
    rows: { enabled?: boolean; id?: string; name?: string }[] | undefined,
    system: boolean,
  ): SiteAccessChoice[] =>
    (rows ?? [])
      .filter((row) => row.enabled && row.id)
      .map((row) => ({
        label: system
          ? `${row.name} (${systemLabel})`
          : (row.name ?? row.id ?? ''),
        value: row.id ?? '',
      }));
  return {
    acls: [...pick(systemAcls.items, true), ...pick(ownAcls?.items, false)],
    ccGroups: [
      ...pick(systemGroups.items, true),
      ...pick(ownGroups?.items, false),
    ],
  };
}
