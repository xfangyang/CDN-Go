-- Modify "cdn_line_group" table
ALTER TABLE "cdn_line_group" ADD CONSTRAINT "cdn_line_group_cdn_area_area" FOREIGN KEY ("area_id") REFERENCES "cdn_area" ("id") ON UPDATE NO ACTION ON DELETE NO ACTION;
-- Create index "linegroup_area_id" to table: "cdn_line_group"
CREATE INDEX "linegroup_area_id" ON "cdn_line_group" ("area_id");
-- Modify "cdn_line_member" table
ALTER TABLE "cdn_line_member" ADD CONSTRAINT "cdn_line_member_cdn_line_group_group" FOREIGN KEY ("line_group_id") REFERENCES "cdn_line_group" ("id") ON UPDATE NO ACTION ON DELETE NO ACTION, ADD CONSTRAINT "cdn_line_member_cdn_node_node" FOREIGN KEY ("node_id") REFERENCES "cdn_node" ("id") ON UPDATE NO ACTION ON DELETE NO ACTION;
