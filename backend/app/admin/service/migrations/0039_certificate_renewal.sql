-- Modify "cdn_certificate" table
ALTER TABLE "cdn_certificate" ADD COLUMN "candidate_targets" jsonb NULL, ADD COLUMN "candidate_since" timestamptz NULL, ADD COLUMN "renew_retry_at" timestamptz NULL, ADD COLUMN "expiry_notified_for" timestamptz NULL;
