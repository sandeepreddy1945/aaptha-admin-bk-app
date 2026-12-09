-- +goose Up
CREATE SEQUENCE workflow_item_tracking_number_seq AS bigint START WITH 1 MINVALUE 1 NO CYCLE;

ALTER TABLE workflow_items ADD COLUMN tracking_number bigint;

WITH numbered_items AS (
    SELECT workflow_item_id, ROW_NUMBER() OVER (ORDER BY created_at, workflow_item_id) AS number
    FROM workflow_items
)
UPDATE workflow_items AS item
SET tracking_number = numbered_items.number
FROM numbered_items
WHERE item.workflow_item_id = numbered_items.workflow_item_id;

SELECT setval(
    'workflow_item_tracking_number_seq',
    COALESCE((SELECT MAX(tracking_number) FROM workflow_items), 0) + 1,
    false
);

ALTER TABLE workflow_items
    ALTER COLUMN tracking_number SET DEFAULT nextval('workflow_item_tracking_number_seq'::regclass),
    ALTER COLUMN tracking_number SET NOT NULL;

CREATE UNIQUE INDEX workflow_items_tracking_number_idx ON workflow_items (tracking_number);

-- +goose Down
DROP INDEX IF EXISTS workflow_items_tracking_number_idx;
ALTER TABLE workflow_items DROP COLUMN IF EXISTS tracking_number;
DROP SEQUENCE IF EXISTS workflow_item_tracking_number_seq;
