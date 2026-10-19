-- Modify "cdn_system_task" table
ALTER TABLE "cdn_system_task" ADD COLUMN "license_wait_started_at" timestamptz NULL, ADD COLUMN "license_wait_nanoseconds" bigint NOT NULL DEFAULT 0;
