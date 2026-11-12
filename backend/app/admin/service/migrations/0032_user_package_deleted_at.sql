-- Modify "cdn_user_package" table
ALTER TABLE "cdn_user_package" ADD CONSTRAINT "cdn_user_package_deleted_at_status" CHECK ((deleted_at IS NULL) OR ((status)::text = 'DELETED'::text)), ADD COLUMN "deleted_at" timestamptz NULL;
