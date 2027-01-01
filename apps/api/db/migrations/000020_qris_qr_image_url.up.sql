-- Hosted QR image url on an online QRIS collection (ADR-047).
--
-- A Midtrans charge response carries an `actions[]` entry named
-- `generate-qr-code` whose `url` is a hosted QR image. The sandbox QRIS
-- simulator takes that image url, so it is recorded to be returned to
-- developers testing there. The column is written only in sandbox (the adapter
-- leaves the value empty in production), and it holds no secret: the url needs
-- no credential. Nullable, so every existing row and every CASH row stays valid
-- untouched.
ALTER TABLE payments
    ADD COLUMN provider_qr_image_url text;
