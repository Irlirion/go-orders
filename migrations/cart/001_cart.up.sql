BEGIN;
CREATE TABLE carts (
    owner_id text PRIMARY KEY CHECK (owner_id <> ''),
    revision uuid NOT NULL DEFAULT gen_random_uuid()
);
CREATE TABLE cart_items (
    owner_id text NOT NULL REFERENCES carts ON DELETE CASCADE,
    product_id bigint NOT NULL CHECK (product_id > 0),
    quantity bigint NOT NULL CHECK (quantity BETWEEN 1 AND 1000),
    PRIMARY KEY (owner_id, product_id)
);
COMMIT;
