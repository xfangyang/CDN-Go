interface NodeOperationSnapshot {
  id?: string;
  status?: string;
}

/** M3-07: an older operation must not complete a newly accepted action in the UI. */
export function nodeOperationIsCurrent(
  operation: NodeOperationSnapshot | undefined,
  expectedOperationId = '',
) {
  return !expectedOperationId || operation?.id === expectedOperationId;
}
export function nodeOperationNeedsRefresh(
  operation: NodeOperationSnapshot | undefined,
  expectedOperationId = '',
) {
  return (
    !nodeOperationIsCurrent(operation, expectedOperationId) ||
    operation?.status !== 'DONE'
  );
}

/** Proto JSON may emit the uint64 zero placeholder for an absent relation/operation. */
export function nodeOperationOptionalId(id?: string) {
  return id && id !== '0' ? id : undefined;
}
