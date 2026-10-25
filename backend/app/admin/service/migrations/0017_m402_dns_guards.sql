-- Modify "cdn_dns_record_state" table
ALTER TABLE "cdn_dns_record_state" ADD CONSTRAINT "cdn_dns_record_state_generations_valid" CHECK ((desired_generation > 0) AND (written_generation >= 0) AND (readback_generation >= 0) AND (written_generation <= desired_generation) AND (readback_generation <= desired_generation) AND (intent_generation >= 0) AND (intent_generation <= desired_generation));
-- Create index "dnsrecordstate_provider_zone_id_provider_record_id" to table: "cdn_dns_record_state"
CREATE UNIQUE INDEX "dnsrecordstate_provider_zone_id_provider_record_id" ON "cdn_dns_record_state" ("provider", "zone_id", "provider_record_id") WHERE ((provider_record_id)::text <> ''::text);
-- Drop index "cdn_dns_record_task_outbox_id_key" from table: "cdn_dns_record_task"
DROP INDEX "cdn_dns_record_task_outbox_id_key";
-- Modify "cdn_dns_record_task" table
ALTER TABLE "cdn_dns_record_task" ADD CONSTRAINT "cdn_dns_record_task_generation_positive" CHECK (generation > 0), ADD CONSTRAINT "cdn_dns_record_task_cdn_dns_record_state_state" FOREIGN KEY ("state_id") REFERENCES "cdn_dns_record_state" ("id") ON UPDATE NO ACTION ON DELETE NO ACTION, ADD CONSTRAINT "cdn_dns_record_task_cdn_outbox_outbox" FOREIGN KEY ("outbox_id") REFERENCES "cdn_outbox" ("id") ON UPDATE NO ACTION ON DELETE NO ACTION;
-- Modify "cdn_dns_account" table
ALTER TABLE "cdn_dns_account" ADD CONSTRAINT "cdn_dns_account_revision_positive" CHECK ((revision > 0) AND (credential_revision > 0)), ADD CONSTRAINT "cdn_dns_account_ttl_valid" CHECK ((ttl > 0) AND (ttl <= '4294967295'::bigint));
-- Modify "cdn_root_domain" table
ALTER TABLE "cdn_root_domain" ADD CONSTRAINT "cdn_root_domain_revision_positive" CHECK (revision > 0), ADD CONSTRAINT "cdn_root_domain_zone_present" CHECK (length((zone_id)::text) > 0), ADD CONSTRAINT "cdn_root_domain_cdn_dns_account_account" FOREIGN KEY ("dns_account_id") REFERENCES "cdn_dns_account" ("id") ON UPDATE NO ACTION ON DELETE NO ACTION;
