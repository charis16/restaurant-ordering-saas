ALTER TABLE orders
    DROP CONSTRAINT orders_customer_email_length,
    DROP CONSTRAINT orders_customer_phone_length,
    DROP CONSTRAINT orders_customer_name_length,
    DROP COLUMN customer_email,
    DROP COLUMN customer_phone,
    DROP COLUMN customer_name;
