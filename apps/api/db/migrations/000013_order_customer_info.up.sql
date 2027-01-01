-- Customer information captured on the Payment step.
--
-- A guest checkout records who placed the order so staff can identify and call
-- the customer, and so a receipt can optionally be emailed. These are
-- contact details only: they never grant any capability and never change the
-- order's fulfilment or payment lifecycle.
--
-- All three columns are nullable at the database level so orders created before
-- this phase keep a valid, factual state (they simply have no customer info).
-- The API requires `customer_name` for a new checkout; phone and email are
-- optional. Values are bounded here to the same limits enforced at the edge.

ALTER TABLE orders
    ADD COLUMN customer_name text,
    ADD COLUMN customer_phone text,
    ADD COLUMN customer_email text;

ALTER TABLE orders
    ADD CONSTRAINT orders_customer_name_length CHECK (
        customer_name IS NULL OR char_length(customer_name) <= 120
    ),
    ADD CONSTRAINT orders_customer_phone_length CHECK (
        customer_phone IS NULL OR char_length(customer_phone) <= 32
    ),
    ADD CONSTRAINT orders_customer_email_length CHECK (
        customer_email IS NULL OR char_length(customer_email) <= 254
    );
