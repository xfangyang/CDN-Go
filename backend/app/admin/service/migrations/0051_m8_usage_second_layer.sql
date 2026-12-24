-- Modify "cdn_usage_minute" table
ALTER TABLE "cdn_usage_minute" ADD COLUMN "second_layer" boolean NOT NULL DEFAULT false;
-- Rows stored before this column existed keep the previous behaviour: the node's layer today decides.
UPDATE "cdn_usage_minute" SET "second_layer" = true WHERE "resource_type" = 'site' AND "node_id" IN (SELECT "id" FROM "cdn_node" WHERE "type" = 'L2');
