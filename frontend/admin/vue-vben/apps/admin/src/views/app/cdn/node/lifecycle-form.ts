/** M3-07 / U-045: optional, explicit, one-to-one additional-IP mappings. */
export function replacementMappings(
  values: Record<string, unknown>,
  oldIpIds: string[],
  newIpIds: string[],
) {
  const mappings: { newNodeIpId: string; oldNodeIpId: string }[] = [];
  const targets = new Set<string>();
  for (const id of oldIpIds) {
    const target = values[`ip_${id}`];
    if (target === undefined || target === null || target === '') continue;
    if (
      typeof target !== 'string' ||
      !newIpIds.includes(target) ||
      targets.has(target)
    ) {
      throw new Error('NODE_REPLACEMENT_IP_MAPPING_INVALID');
    }
    targets.add(target);
    mappings.push({ oldNodeIpId: id, newNodeIpId: target });
  }
  return mappings;
}

/** M3-07: only a stopped background task can resume its original unfinished operation. */
export function canResumeNodeOperation(operation?: {
  id?: string;
  status?: string;
  taskStatus?: string;
}) {
  return (
    !!operation?.id &&
    operation.status !== 'DONE' &&
    ['CANCELLED', 'FAILED'].includes(operation.taskStatus ?? '')
  );
}
