-- Modify "cdn_certificate" table
ALTER TABLE "cdn_certificate" ADD COLUMN "auto_site_id" bigint NOT NULL DEFAULT 0;
-- Create index "certificate_auto_site_id" to table: "cdn_certificate"
CREATE INDEX "certificate_auto_site_id" ON "cdn_certificate" ("auto_site_id");
