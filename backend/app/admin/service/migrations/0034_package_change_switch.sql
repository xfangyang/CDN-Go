-- Modify "cdn_package_change" table
ALTER TABLE "cdn_package_change" ADD CONSTRAINT "cdn_package_change_cleanup" CHECK ((NOT cleanup_pending) OR ((status)::text = 'CANCELLED'::text)), ADD COLUMN "switch_generation" bigint NOT NULL DEFAULT 0, ADD COLUMN "switch_job_id" bigint NOT NULL DEFAULT 0, ADD COLUMN "switch_paused_at" timestamptz NULL, ADD COLUMN "switch_state_json" jsonb NOT NULL DEFAULT '{}', ADD COLUMN "cleanup_pending" boolean NOT NULL DEFAULT false;
-- Expand the lifecycle constraint for cancelled switches.
ALTER TABLE "cdn_package_change"
    DROP CONSTRAINT "cdn_package_change_status",
    ADD CONSTRAINT "cdn_package_change_status" CHECK ("status" IN ('PUBLISHING', 'SWITCHING_DNS', 'DRAINING', 'COMPLETED', 'FAILED', 'CANCELLED'));
