-- Modify "cdn_site" table
ALTER TABLE "cdn_site" ADD COLUMN "cc_key_ciphertext" character varying NULL, ADD COLUMN "cc_group_id" bigint NULL, ADD COLUMN "cc_switch_group_id" bigint NULL, ADD CONSTRAINT "cdn_site_cdn_cc_rule_group_cc_group" FOREIGN KEY ("cc_group_id") REFERENCES "cdn_cc_rule_group" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT, ADD CONSTRAINT "cdn_site_cdn_cc_rule_group_cc_switch_group" FOREIGN KEY ("cc_switch_group_id") REFERENCES "cdn_cc_rule_group" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT;
-- Create index "site_cc_group_id" to table: "cdn_site"
CREATE INDEX "site_cc_group_id" ON "cdn_site" ("cc_group_id") WHERE (cc_group_id IS NOT NULL);
-- Create index "site_cc_switch_group_id" to table: "cdn_site"
CREATE INDEX "site_cc_switch_group_id" ON "cdn_site" ("cc_switch_group_id") WHERE (cc_switch_group_id IS NOT NULL);
