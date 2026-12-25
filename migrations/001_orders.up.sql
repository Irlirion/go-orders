BEGIN;
CREATE TYPE order_status AS ENUM ('new', 'processing', 'completed', 'cancelled');

CREATE TABLE orders (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    total_price bigint NOT NULL CHECK (total_price > 0),
    status order_status NOT NULL DEFAULT 'new',
    created_at timestamptz NOT NULL
);

CREATE TABLE order_items (
    order_id bigint NOT NULL REFERENCES orders ON DELETE CASCADE,
    position integer NOT NULL CHECK (position > 0),
    name text NOT NULL CHECK (name ~ '[^[:space:]]'),
    quantity bigint NOT NULL CHECK (quantity > 0),
    price bigint NOT NULL CHECK (price > 0),
    PRIMARY KEY (order_id, position)
);

CREATE TABLE order_history (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    order_id bigint NOT NULL REFERENCES orders ON DELETE CASCADE,
    status order_status NOT NULL,
    changed_at timestamptz NOT NULL
);
CREATE INDEX order_history_order_id_id ON order_history (order_id, id);
COMMIT;
