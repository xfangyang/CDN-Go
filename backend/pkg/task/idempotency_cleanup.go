package task

// IdempotencyCleanupTaskType 定期删除超过 24 小时保留期的结果。 / Periodically delete expired idempotency results.
const IdempotencyCleanupTaskType = "idempotency_cleanup"
const IdempotencyCleanupCronSpec = "0 * * * *"

type IdempotencyCleanupTaskData struct{}
