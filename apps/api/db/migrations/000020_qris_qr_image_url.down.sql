-- Reverts 000020: drop the hosted QR image url column.
ALTER TABLE payments
    DROP COLUMN provider_qr_image_url;
